package wiki

import (
	"path/filepath"
	"strings"
	"unicode"
)

// ShortName은 캡처 파일명의 "_아카이브" 앞부분을 단어(_ 구분)별 첫 글자로 줄인다.
//
//	"제육햄_드라마_개재밌네_아카이브_184947.png"        → "제드개.png"
//	"그게_무슨_죄냐고_16_아카이브_184719.png"           → "그무죄16.png"  (숫자는 그대로)
//	"긴글_제목_아카이브_184950_part02.png"              → "긴제_part02.png"
//	"정이안과_학교_축제_(3)_아카이브_196104_part01.png"   → "정학축3_part01.png"  (앞쪽 기호는 건너뜀)
//	"_정답은_하나뿐이라서__20_[완]_아카이브_1.png"      → "정하20완.png"  ([ ] # * 는 빼고 셈)
//
// 분할 캡처의 _partNN 은 서로 덮어쓰지 않도록 유지한다.
// "_아카이브"가 없으면 원래 이름을 그대로 돌려준다.
func ShortName(name string) string {
	name = filepath.Base(name)        // "captures/xxx.png" 같은 경로도 허용
	name = badFileChars.Replace(name) // 파일 이름에 못 쓰는 [ ] # * 제거
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)

	i := strings.LastIndex(base, "_아카이브")
	if i < 0 {
		return name
	}
	title, rest := base[:i], base[i+len("_아카이브"):]

	var b strings.Builder
	for _, w := range strings.Split(title, "_") {
		// 앞쪽 기호는 건너뜀: "(2)" → "2", "-" → (없음)
		w = strings.TrimLeftFunc(w, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
		for i, r := range w {
			if i == 0 && !unicode.IsDigit(r) {
				b.WriteRune(r) // 첫 글자만
				break
			}
			if !unicode.IsDigit(r) {
				break // 숫자로 시작하면 앞쪽 숫자 전체 ("16화" → "16")
			}
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		b.WriteString("무제")
	}
	if j := strings.LastIndex(rest, "_part"); j >= 0 {
		b.WriteString(rest[j:])
	}
	return b.String() + ext
}

// badFileChars는 위키 파일 이름에 쓸 수 없는 문자들을 지운다.
var badFileChars = strings.NewReplacer("[", "", "]", "", "#", "", "*", "")

// CleanTitle은 위키 문서 제목에 쓸 수 없는 '#'을 빼고 공백을 정리한다.
//
//	"#2 그게 무슨 죄냐고" → "2 그게 무슨 죄냐고"
func CleanTitle(title string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(title, "#", "")), " ")
}
