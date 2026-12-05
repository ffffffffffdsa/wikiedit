// Package wiki는 the seed(thetree) 엔진 위키를 일반 웹 폼으로 읽고 편집하는 클라이언트다.
package wiki

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"strings"
	"sync"

	"github.com/PuerkitoBio/goquery"
)

type Client struct {
	base       *url.URL
	http       *http.Client
	jar        *cookiejar.Jar
	cookieFile string
	apiToken   string // 있으면 문서 읽기·편집을 API로 (UseAPIToken)
	formsMu    sync.Mutex
	forms      map[string]url.Values // Read 시점의 편집 폼 값 (편집 충돌 감지용)
}

// New는 클라이언트를 만든다. cookieFile이 있으면 저장된 세션을 불러온다("" 이면 저장 안 함).
func New(baseURL, cookieFile string) (*Client, error) {
	u, err := url.Parse(strings.TrimRight(baseURL, "/"))
	if err != nil {
		return nil, err
	}
	jar, _ := cookiejar.New(nil)
	c := &Client{
		base:       u,
		jar:        jar,
		cookieFile: cookieFile,
		forms:      map[string]url.Values{},
		http:       &http.Client{Jar: jar, Transport: uaTransport{http.DefaultTransport}},
	}
	c.loadCookies()
	return c, nil
}

// Login은 이미 로그인돼 있으면 아무것도 하지 않는다.
// 새 기기라 PIN을 요구하면 pin()을 호출해 받은 값으로 인증하고, 이 기기를 신뢰로 등록한다.
func (c *Client) Login(email, password string, pin func() string) error {
	if c.LoggedIn() {
		return nil
	}
	doc, _, err := c.post("/member/login", url.Values{
		"email": {email}, "password": {password}, "autologin": {"Y"}, "redirect": {"/"},
	})
	if err != nil {
		return err
	}
	if doc.Find(`input[name="pin"]`).Length() > 0 || strings.Contains(doc.Text(), "PIN을 입력") {
		if pin == nil {
			return errors.New("wiki: PIN 인증이 필요함")
		}
		if doc, _, err = c.post("/member/login/pin", url.Values{
			"pin": {strings.TrimSpace(pin())}, "trust": {"Y"}, "autologin": {"Y"},
		}); err != nil {
			return err
		}
	}
	if !c.LoggedIn() {
		return fmt.Errorf("wiki: 로그인 실패: %s", pageMsg(doc))
	}
	return c.saveCookies()
}

// LoggedIn은 내 정보 페이지가 열리는지로 로그인 여부를 확인한다.
func (c *Client) LoggedIn() bool {
	res, err := c.http.Get(c.url("/member/mypage"))
	if err != nil {
		return false
	}
	res.Body.Close()
	return res.StatusCode == 200 && res.Request.URL.Path == "/member/mypage"
}

// Read는 문서 원문을 가져온다. 없는 문서면 빈 문자열.
func (c *Client) Read(doc string) (string, error) {
	form, text, err := c.editForm(doc)
	if err != nil {
		return "", err
	}
	c.setForm(doc, form)
	return text, nil
}

// Edit는 문서 전체를 text로 저장한다. 편집 요약(summary)은 생략 가능.
// 같은 문서를 먼저 Read 했다면 그 시점 리비전 기준으로 저장한다. 그 사이 다른 사람이
// 수정했으면 위키가 두 편집을 자동 병합하고, 같은 곳을 고쳐 병합이 안 될 때만 에러를 돌려준다.
func (c *Client) Edit(doc, text string, summary ...string) error {
	form, ok := c.takeForm(doc)
	if !ok {
		var err error
		if form, _, err = c.editForm(doc); err != nil {
			return err
		}
	}

	if tok := form.Get("apitoken"); tok != "" { // API 모드
		return c.apiEdit(doc, tok, text, strings.Join(summary, " "))
	}

	v := url.Values{"text": {text}, "log": {strings.Join(summary, " ")}, "agree": {"Y"}}
	for _, k := range []string{"baserev", "baseuuid", "section"} {
		v.Set(k, form.Get(k))
	}
	d, res, err := c.post(editPath(doc), v)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(res.Request.URL.Path, "/w/") {
		return fmt.Errorf("wiki: 저장 실패 (status %d): %s", res.StatusCode, pageMsg(d))
	}
	return nil
}

// Exists는 문서가 이미 있는지 확인한다.
func (c *Client) Exists(doc string) (bool, error) {
	form, _, err := c.editForm(doc)
	if err != nil {
		return false, err
	}
	return isExisting(form), nil
}

// Write는 존재하지 않는 문서를 새로 만든다. 이미 있으면 ErrExists를 돌려준다.
func (c *Client) Write(doc, text string, summary ...string) error {
	form, _, err := c.editForm(doc)
	if err != nil {
		return err
	}
	if isExisting(form) {
		return fmt.Errorf("%w: %s", ErrExists, doc)
	}
	c.setForm(doc, form)
	return c.Edit(doc, text, summary...)
}

// ErrExists는 Write 대상 문서가 이미 있을 때 돌려주는 에러다.
var ErrExists = errors.New("wiki: 문서가 이미 존재함")

// 없는 문서의 편집 폼은 baserev가 0이다.
func isExisting(form url.Values) bool {
	r := form.Get("baserev")
	return r != "" && r != "0"
}

// Append는 문서 끝에 한 줄을 덧붙인다.
func (c *Client) Append(doc, line string, summary ...string) error {
	text, err := c.Read(doc)
	if err != nil {
		return err
	}
	if text = strings.TrimRight(text, "\n"); text != "" {
		text += "\n"
	}
	return c.Edit(doc, text+line, summary...)
}

// --- 내부 ---

func (c *Client) setForm(doc string, f url.Values) {
	c.formsMu.Lock()
	c.forms[doc] = f
	c.formsMu.Unlock()
}

func (c *Client) takeForm(doc string) (url.Values, bool) {
	c.formsMu.Lock()
	defer c.formsMu.Unlock()
	f, ok := c.forms[doc]
	delete(c.forms, doc)
	return f, ok
}

func (c *Client) editForm(doc string) (url.Values, string, error) {
	if c.apiToken != "" {
		return c.apiEditForm(doc)
	}
	res, err := c.http.Get(c.url(editPath(doc)))
	if err != nil {
		return nil, "", err
	}
	defer res.Body.Close()
	d, err := goquery.NewDocumentFromReader(res.Body)
	if err != nil {
		return nil, "", err
	}
	form := d.Find("form").FilterFunction(func(_ int, s *goquery.Selection) bool {
		return s.Find(`textarea[name="text"]`).Length() > 0
	}).First()
	if form.Length() == 0 {
		return nil, "", fmt.Errorf("wiki: %q 편집 폼 없음 (권한?): %s", doc, pageMsg(d))
	}
	v := url.Values{}
	form.Find("input[name]").Each(func(_ int, s *goquery.Selection) {
		n, _ := s.Attr("name")
		val, _ := s.Attr("value")
		v.Set(n, val)
	})
	text := strings.ReplaceAll(form.Find(`textarea[name="text"]`).Text(), "\r\n", "\n")
	return v, text, nil
}

func (c *Client) post(path string, v url.Values) (*goquery.Document, *http.Response, error) {
	res, err := c.http.PostForm(c.url(path), v)
	if err != nil {
		return nil, nil, err
	}
	defer res.Body.Close()
	d, err := goquery.NewDocumentFromReader(res.Body)
	return d, res, err
}

func (c *Client) url(path string) string { return c.base.String() + path }

func editPath(doc string) string { return "/edit/" + url.PathEscape(doc) }

func goqueryDoc(r io.Reader) (*goquery.Document, error) { return goquery.NewDocumentFromReader(r) }

// pageMsg는 응답 HTML에서 화면에 보이는 문구만 짧게 뽑는다.
func pageMsg(d *goquery.Document) string {
	if d == nil {
		return ""
	}
	body := d.Find("body").Clone()
	body.Find("script, style, noscript").Remove()
	t := []rune(strings.Join(strings.Fields(body.Text()), " "))
	if len(t) > 200 {
		t = append(t[:200], '…')
	}
	return string(t)
}

// 기본 Go User-Agent 대신 브라우저 UA 사용
type uaTransport struct{ rt http.RoundTripper }

func (t uaTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0 Safari/537.36")
	return t.rt.RoundTrip(r)
}

type savedCookie struct{ Name, Value string }

func (c *Client) loadCookies() {
	b, err := os.ReadFile(c.cookieFile)
	if err != nil {
		return
	}
	var sc []savedCookie
	if json.Unmarshal(b, &sc) != nil {
		return
	}
	var cs []*http.Cookie
	for _, s := range sc {
		cs = append(cs, &http.Cookie{Name: s.Name, Value: s.Value, Path: "/"})
	}
	c.jar.SetCookies(c.base, cs)
}

func (c *Client) saveCookies() error {
	if c.cookieFile == "" {
		return nil
	}
	var sc []savedCookie
	for _, ck := range c.jar.Cookies(c.base) {
		sc = append(sc, savedCookie{ck.Name, ck.Value})
	}
	b, _ := json.MarshalIndent(sc, "", "  ")
	return os.WriteFile(c.cookieFile, b, 0600)
}

// StdinPIN은 터미널에서 PIN을 입력받는 기본 pin 함수다.
func StdinPIN() string {
	fmt.Print("이메일로 받은 PIN 입력: ")
	s, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	return s
}
