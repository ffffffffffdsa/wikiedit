package wiki

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// UseAPIToken을 부르면 Read / Edit / Write / Exists / Append 를
// 웹 편집 화면 대신 공식 API(/api/edit)로 처리한다. 계정에 api_access 권한이 있어야 한다.
// 파일 업로드(Upload)는 API가 없어서 계속 로그인 세션을 쓴다.
func (c *Client) UseAPIToken(token string) { c.apiToken = token }

// CheckAPI는 토큰으로 API를 쓸 수 있는지(토큰이 맞고 계정에 api_access가 있는지) 확인한다.
// 문서별 편집 권한(ACL)과는 상관없다.
func (c *Client) CheckAPI() error {
	var r apiEditResp
	if err := c.apiDo("GET", "직갤위키:대문", nil, &r); err != nil {
		return err
	}
	if r.Status == apiAuthFailed {
		return fmt.Errorf("wiki: API 토큰이 거절됨 (토큰이 틀렸거나 계정에 직접 부여된 api_access 권한이 없음)")
	}
	return nil
}

// 토큰이 틀렸거나 api_access가 없을 때 API가 돌려주는 문구
const apiAuthFailed = "권한이 부족합니다."

type apiEditResp struct {
	Status string `json:"status"` // 실패할 때 오류 문구
	Text   string `json:"text"`
	Exists bool   `json:"exists"`
	Token  string `json:"token"`
	Rev    any    `json:"rev"`
}

// apiEditForm은 GET /api/edit/<doc>으로 본문과 편집 토큰을 받는다.
// 편집 토큰은 받은 시점의 리비전에 묶여 있어서, 그 사이 다른 편집이 있으면 저장이 거부된다.
// 웹 편집 폼과 같은 모양(url.Values)으로 돌려줘서 나머지 코드는 그대로 쓴다.
func (c *Client) apiEditForm(doc string) (url.Values, string, error) {
	var r apiEditResp
	if err := c.apiDo("GET", doc, nil, &r); err != nil {
		return nil, "", err
	}
	if r.Token == "" {
		return nil, "", fmt.Errorf("wiki: API %q 읽기 실패: %s", doc, r.Status)
	}
	rev := "0"
	if r.Exists {
		rev = "1"
	}
	return url.Values{"apitoken": {r.Token}, "baserev": {rev}}, strings.ReplaceAll(r.Text, "\r\n", "\n"), nil
}

// apiEdit는 POST /api/edit/<doc>으로 저장한다.
func (c *Client) apiEdit(doc, editToken, text, summary string) error {
	body := map[string]string{"text": text, "log": summary, "token": editToken}
	var r apiEditResp
	if err := c.apiDo("POST", doc, body, &r); err != nil {
		return err
	}
	if r.Status != "success" {
		return fmt.Errorf("wiki: API %q 저장 실패: %s", doc, r.Status)
	}
	return nil
}

func (c *Client) apiDo(method, doc string, body any, out any) error {
	var rd *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	req, err := http.NewRequest(method, c.url("/api/edit/"+url.PathEscape(doc)), rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.apiToken)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if err := json.NewDecoder(res.Body).Decode(out); err != nil {
		return fmt.Errorf("wiki: API 응답 해석 실패 (status %d): %w", res.StatusCode, err)
	}
	return nil
}
