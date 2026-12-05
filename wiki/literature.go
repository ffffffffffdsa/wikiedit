package wiki

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// LiteratureOptions는 UploadLiterature의 선택 옵션이다. 모두 비워도 된다.
type LiteratureOptions struct {
	Prefix       string    // 문서 제목 앞부분. 기본 ""
	Category     string    // 문서 분류. 기본 "칭갤문학/<Date의 연도>년"
	FileCategory string    // 이미지 파일 분류. 기본 "문학-칭갤문학"
	Summary      string    // 편집 요약
	Date         time.Time // 글 작성 시각. 이름이 겹칠 때 "(2026)", "(2026-11-01)"에 쓰임. 기본 지금
}

// UploadLiterature는 캡처 이미지들을 올리고, 그 이미지들을 넣은 문학 문서
// "<Prefix><title>"을 새로 만든다. 제목의 '#'은 뺀다 (CleanTitle). 문서명과 올라간 파일 문서명들을 돌려준다.
//
//	[[분류:칭갤문학/2026년]]
//	[[파일:그무죄16_part01.png]]
//	[[파일:그무죄16_part02.png]]
//
// 같은 이름의 문서가 있으면 "고백(2026)", 그것도 있으면 "고백(2026-11-01)"을 쓴다
// (날짜는 opt.Date 기준). 셋 다 있으면 파일을 올리기 전에 ErrExists를 돌려준다.
func (c *Client) UploadLiterature(title string, files []string, opt LiteratureOptions) (string, []string, error) {
	if opt.Date.IsZero() {
		opt.Date = time.Now()
	}
	date := opt.Date.In(kst)
	if opt.Category == "" {
		opt.Category = fmt.Sprintf("칭갤문학/%d년", date.Year())
	}
	if opt.FileCategory == "" {
		opt.FileCategory = "문학-칭갤문학"
	}
	if len(files) == 0 {
		return "", nil, fmt.Errorf("wiki: 올릴 파일 없음")
	}

	base := opt.Prefix + CleanTitle(title)
	candidates := []string{
		base,
		base + date.Format("(2006)"),
		base + date.Format("(2006-01-02)"),
	}
	// 아직 없는 첫 이름부터 사용
	for len(candidates) > 0 {
		exists, err := c.Exists(candidates[0])
		if err != nil {
			return "", nil, err
		}
		if !exists {
			break
		}
		candidates = candidates[1:]
	}
	if len(candidates) == 0 {
		return "", nil, fmt.Errorf("%w: %s", ErrExists, base)
	}

	var uploaded []string
	lines := []string{"[[분류:" + opt.Category + "]]"}
	for _, f := range files {
		fdoc, err := c.Upload(f, UploadOptions{Category: opt.FileCategory, Summary: opt.Summary})
		if err != nil {
			return "", uploaded, fmt.Errorf("파일 업로드 실패 (%s): %w", f, err)
		}
		uploaded = append(uploaded, fdoc)
		lines = append(lines, "[["+fdoc+"]]")
	}

	// 이미지를 올리는 사이 누가 같은 이름으로 만들었으면 다음 이름으로
	text := strings.Join(lines, "\n")
	var err error
	for _, doc := range candidates {
		if err = c.Write(doc, text, opt.Summary); err == nil {
			return doc, uploaded, nil
		}
		if !errors.Is(err, ErrExists) {
			break
		}
	}
	return "", uploaded, fmt.Errorf("문서 생성 실패 (이미지는 올라감): %w", err)
}
