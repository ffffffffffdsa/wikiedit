package wiki

import (
	"bytes"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// UploadOptions는 Upload의 선택 옵션이다. 모두 비워도 된다.
type UploadOptions struct {
	Name     string // 올릴 파일 이름 ("제드개.png"). 비우면 ShortName(원본 파일명)
	Category string // 분류 (예: "아이돌-IVE"). 업로드 화면의 분류 목록 중 하나
	Text     string // 파일 문서 본문
	Summary  string // 편집 요약
}

// License는 업로드 라이선스로, 항상 "제한적 이용"을 쓴다.
const License = "제한적 이용"

var kst = time.FixedZone("KST", 9*60*60)

// Upload는 로컬 파일을 위키에 올리고 실제로 만들어진 문서명("파일:제드개.png")을 돌려준다.
// 같은 이름이 이미 있으면 "제드개_20261101.png", 그것도 있으면 "제드개_20261101_2.png" … 로 바꾼다.
func (c *Client) Upload(path string, opt UploadOptions) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	name := opt.Name
	if name == "" {
		name = ShortName(filepath.Base(path))
	}
	doc, err := c.freeFileName(name)
	if err != nil {
		return "", err
	}

	// 브라우저와 같은 필드 순서로 multipart 본문 작성
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	ctype := mime.TypeByExtension(strings.ToLower(filepath.Ext(name)))
	if ctype == "" {
		ctype = http.DetectContentType(data)
	}
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename=%q`, strings.TrimPrefix(doc, "파일:")))
	h.Set("Content-Type", ctype)
	fw, err := mw.CreatePart(h)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(fw, bytes.NewReader(data)); err != nil {
		return "", err
	}
	for _, kv := range [][2]string{
		{"document", doc}, {"text", opt.Text}, {"license", License},
		{"category", opt.Category}, {"log", opt.Summary},
	} {
		mw.WriteField(kv[0], kv[1])
	}
	mw.Close()

	res, err := c.http.Post(c.url("/Upload"), mw.FormDataContentType(), &body)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if !strings.HasPrefix(res.Request.URL.Path, "/w/") {
		d, _ := goqueryDoc(res.Body)
		return "", fmt.Errorf("wiki: 업로드 실패 (status %d): %s", res.StatusCode, pageMsg(d))
	}
	return doc, nil
}

// freeFileName은 아직 없는 "파일:<이름>" 문서명을 찾는다.
func (c *Client) freeFileName(name string) (string, error) {
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	date := time.Now().In(kst).Format("20060102")

	candidates := []string{name, stem + "_" + date + ext}
	for i := 2; i <= 50; i++ {
		candidates = append(candidates, stem+"_"+date+"_"+strconv.Itoa(i)+ext)
	}
	for _, n := range candidates {
		ok, err := c.Exists("파일:" + n)
		if err != nil {
			return "", err
		}
		if !ok {
			return "파일:" + n, nil
		}
	}
	return "", fmt.Errorf("wiki: 쓸 수 있는 파일 이름을 못 찾음: %s", name)
}
