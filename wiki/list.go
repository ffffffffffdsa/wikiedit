package wiki

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ListBase는 월별 문학 목록 문서의 앞부분이다 ("칭갤문학/2026년/11월").
const ListBase = "칭갤문학"

var weekdays = []string{"일", "월", "화", "수", "목", "금", "토"}

// ListDocName은 t가 속한 달의 목록 문서 이름을 돌려준다.
func ListDocName(t time.Time) string {
	t = t.In(kst)
	return fmt.Sprintf("%s/%d년/%d월", ListBase, t.Year(), int(t.Month()))
}

// AddToLiteratureList는 문학 문서 doc을 t(글 작성 시각) 기준 월 목록 문서의
// "=== D일 요일 ===" 칸 끝에 " * [[doc]]" 로 추가하고, 목록 문서 이름을 돌려준다.
// 목록 문서가 없으면 새로 만들고, 이미 목록에 있으면 아무것도 하지 않는다.
// 다른 사람과 동시에 편집해 충돌하면 다시 읽어서 최대 3번 시도한다.
func (c *Client) AddToLiteratureList(doc string, t time.Time, summary ...string) (string, error) {
	t = t.In(kst)
	list := ListDocName(t)
	return list, c.updateList(list, func(text string) (string, bool) {
		return InsertListEntry(text, t.Day(), weekdays[t.Weekday()], doc)
	}, summary)
}

// LitPlusListDocName은 t가 속한 해의 문학플 목록 문서 이름을 돌려준다 ("문학플/2026년").
func LitPlusListDocName(t time.Time) string {
	return fmt.Sprintf("문학플/%d년", t.In(kst).Year())
}

// AddToLitPlusList는 doc을 문학플 연도 목록 문서("문학플/2026년")의
// "== M월 ==" 칸 끝에 " * M.D [[doc]]" 로 추가하고, 목록 문서 이름을 돌려준다.
// 목록 문서가 없으면 새로 만들고, 이미 목록에 있으면 아무것도 하지 않는다.
func (c *Client) AddToLitPlusList(doc string, t time.Time, summary ...string) (string, error) {
	t = t.In(kst)
	list := LitPlusListDocName(t)
	return list, c.updateList(list, func(text string) (string, bool) {
		return InsertMonthEntry(text, int(t.Month()), t.Day(), doc)
	}, summary)
}

// updateList는 목록 문서를 읽어 edit을 적용해 저장한다.
// 다른 사람과 동시에 편집해 충돌하면 다시 읽어서 최대 3번 시도한다.
func (c *Client) updateList(list string, edit func(string) (string, bool), summary []string) error {
	var err error
	for try := 0; try < 3; try++ {
		var text string
		if text, err = c.Read(list); err != nil {
			return err
		}
		newText, changed := edit(text)
		if !changed {
			return nil
		}
		if err = c.Edit(list, newText, summary...); err == nil {
			return nil
		}
	}
	return err
}

var monthHeading = regexp.MustCompile(`^==\s*(\d+)월\s*==$`)

// InsertMonthEntry는 문학플 연도 목록 원문 text의 "== month월 ==" 칸 끝에
// " * month.day [[doc]]"를 넣은 결과를 돌려준다. 칸이 없으면 월 순서에 맞게 만든다.
// text가 비어 있으면 새 목록 문서 틀을 만든다. 이미 [[doc]]이 있으면 changed=false.
func InsertMonthEntry(text string, month, day int, doc string) (result string, changed bool) {
	if strings.Contains(text, "[["+doc+"]]") {
		return text, false
	}
	if strings.TrimSpace(text) == "" {
		text = "[[분류:목록]]\n * 상위 항목 : [[문학플]]\n[목차]"
	}
	entry := fmt.Sprintf(" * %d.%d [[%s]]", month, day, doc)
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")

	type sec struct{ month, start int }
	var secs []sec
	for i, l := range lines {
		if m := monthHeading.FindStringSubmatch(strings.TrimSpace(l)); m != nil {
			n, _ := strconv.Atoi(m[1])
			secs = append(secs, sec{n, i})
		}
	}
	for _, s := range secs {
		if s.month == month {
			lines = insertLines(lines, sectionEnd(lines, s.start), entry)
			return strings.Join(lines, "\n") + "\n", true
		}
	}
	at := len(lines)
	for _, s := range secs {
		if s.month > month {
			at = s.start
			break
		}
	}
	lines = insertLines(lines, at, fmt.Sprintf("== %d월 ==", month), entry)
	return strings.Join(lines, "\n") + "\n", true
}

// sectionEnd는 start 줄 제목의 칸이 끝나는 위치(다음 제목 줄 직전, 뒤쪽 빈 줄 제외)를 돌려준다.
func sectionEnd(lines []string, start int) int {
	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		if strings.HasPrefix(strings.TrimSpace(lines[i]), "=") {
			end = i
			break
		}
	}
	for end > start+1 && strings.TrimSpace(lines[end-1]) == "" {
		end--
	}
	return end
}

func insertLines(lines []string, at int, add ...string) []string {
	return append(lines[:at], append(add, lines[at:]...)...)
}

var dayHeading = regexp.MustCompile(`^===\s*(\d+)일.*===\s*$`)

// InsertListEntry는 목록 원문 text의 day일 칸 끝에 " * [[doc]]"를 넣은 결과를 돌려준다.
// 칸이 없으면 날짜 순서에 맞게 "=== day일 weekday ===" 칸을 만든다.
// text가 비어 있으면 새 목록 문서 틀을 만든다. 이미 [[doc]]이 있으면 changed=false.
func InsertListEntry(text string, day int, weekday, doc string) (result string, changed bool) {
	entry := " * [[" + doc + "]]"
	if strings.Contains(text, "[["+doc+"]]") {
		return text, false
	}
	if strings.TrimSpace(text) == "" {
		text = "[[분류:목록]]\n[목차]"
	}
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")

	// 각 날짜 칸의 시작 줄 찾기
	type sec struct{ day, start int }
	var secs []sec
	for i, l := range lines {
		if m := dayHeading.FindStringSubmatch(strings.TrimSpace(l)); m != nil {
			d, _ := strconv.Atoi(m[1])
			secs = append(secs, sec{d, i})
		}
	}
	for _, s := range secs {
		if s.day == day {
			lines = insertLines(lines, sectionEnd(lines, s.start), entry)
			return strings.Join(lines, "\n") + "\n", true
		}
	}
	// 칸이 없으면: day보다 큰 첫 칸 앞에, 없으면 맨 끝에 새 칸 추가
	heading := fmt.Sprintf("=== %d일 %s ===", day, weekday)
	at := len(lines)
	for _, s := range secs {
		if s.day > day {
			at = s.start
			break
		}
	}
	lines = insertLines(lines, at, heading, entry)
	return strings.Join(lines, "\n") + "\n", true
}
