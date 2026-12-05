// Package fangall은 팬갤 아카이브의 글 목록을 읽고,
// 글 페이지의 "화면 캡처" 버튼으로 만들어지는 이미지를 받아오는 클라이언트다.
//
// 목록은 서버 렌더링 HTML이라 일반 HTTP로 읽는다.
// 캡처 이미지는 서버가 아니라 브라우저 안에서(html-to-image) 만들어지므로
// 헤드리스 Chrome(chromedp)으로 실제 버튼을 누른다. Chrome 설치 필요.
package fangall

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
)

// 탭(말머리) 이름. 목록 URL의 category 값으로 그대로 쓰인다.
const (
	TabAll    = "all"
	TabLit    = "문학"
	TabBubble = "버블"
	TabGroup  = "아무개그룹"
	TabVideo  = "영상"
	TabNormal = "일반"
	TabJjal   = "짤"
)

type Post struct {
	ID         int
	Title      string
	Tab        string
	Author     string
	Date       string // "2026.11.01 17:33"
	Views      int
	Recommends int
	Comments   int
	Kind       string // "이미지", "텍스트" 등 목록 아이콘
}

type Client struct {
	Base string
	HTTP *http.Client
	// ExecPath는 Chrome 실행 파일 경로. 비우면 chromedp가 자동으로 찾는다.
	ExecPath string
}

// New는 base 주소(예: https://example.com, 끝 슬래시 없이)의 아카이브를 읽는 클라이언트를 만든다.
func New(base string) *Client {
	return &Client{Base: strings.TrimRight(base, "/"), HTTP: &http.Client{Timeout: 30 * time.Second}}
}

// Recent는 tab의 최근 글 n개를 가져온다 (필요하면 여러 페이지를 읽는다).
func (c *Client) Recent(ctx context.Context, tab string, n int) ([]Post, error) {
	if tab == "" {
		tab = TabAll
	}
	var posts []Post
	seen := map[int]bool{}
	for p := 1; len(posts) < n; p++ {
		q := url.Values{"category": {tab}}
		if p > 1 {
			q.Set("page", strconv.Itoa(p))
		}
		got, err := c.list(ctx, "/?"+q.Encode())
		if err != nil {
			return nil, err
		}
		added := 0
		for _, post := range got {
			if !seen[post.ID] {
				seen[post.ID] = true
				posts = append(posts, post)
				added++
			}
		}
		if added == 0 {
			break // 더 이상 글 없음
		}
	}
	if len(posts) > n {
		posts = posts[:n]
	}
	return posts, nil
}

// Since는 tab에서 t 이후(포함)에 올라온 글을 최신순으로 모두 가져온다.
func (c *Client) Since(ctx context.Context, tab string, t time.Time) ([]Post, error) {
	if tab == "" {
		tab = TabAll
	}
	var posts []Post
	seen := map[int]bool{}
	for p := 1; p <= 50; p++ { // 안전장치: 최대 50페이지
		q := url.Values{"category": {tab}}
		if p > 1 {
			q.Set("page", strconv.Itoa(p))
		}
		got, err := c.list(ctx, "/?"+q.Encode())
		if err != nil {
			return nil, err
		}
		if len(got) == 0 {
			break
		}
		older := false
		for _, post := range got {
			if seen[post.ID] {
				continue
			}
			seen[post.ID] = true
			if post.Time().Before(t) {
				older = true
				continue
			}
			posts = append(posts, post)
		}
		if older {
			break
		}
	}
	return posts, nil
}

// KST는 사이트 날짜 기준 시간대.
var KST = time.FixedZone("KST", 9*60*60)

// DateLayout은 Post.Date 형식이다 ("2026.11.01 17:33").
const DateLayout = "2006.01.02 15:04"

// Time은 Date를 time.Time으로 바꾼다 (파싱 실패 시 zero time).
func (p Post) Time() time.Time {
	t, _ := time.ParseInLocation(DateLayout, p.Date, KST)
	return t
}

// Get은 글 하나의 정보(제목, 탭, 작성자, 날짜 등)를 가져온다.
func (c *Client) Get(ctx context.Context, id int) (Post, error) {
	req, _ := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf("%s/post/%d", c.Base, id), nil)
	req.Header.Set("User-Agent", "Mozilla/5.0")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return Post{}, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return Post{}, fmt.Errorf("fangall: 글 %d 요청 실패: %s", id, res.Status)
	}
	d, err := goquery.NewDocumentFromReader(res.Body)
	if err != nil {
		return Post{}, err
	}
	box := d.Find(".gallview-tit-box")
	if box.Length() == 0 {
		return Post{}, fmt.Errorf("fangall: 글 %d 없음", id)
	}
	p := Post{ID: id, Author: strings.TrimSpace(box.Find(".nick").First().Text())}
	tit := box.Find(".tit").First().Clone()
	tit.Find("span").Remove()
	t := strings.TrimSpace(tit.Text())
	if m := tabPrefix.FindStringSubmatch(t); m != nil { // "[문학] 제목"
		p.Tab, t = m[1], strings.TrimSpace(t[len(m[0]):])
	}
	p.Title = t
	box.Find(".ginfo2 li").Each(func(_ int, li *goquery.Selection) {
		if s := strings.TrimSpace(li.Text()); dateRe.MatchString(s) {
			p.Date = s
		}
	})
	d.Find(".gall-thum-btm .ginfo2 li").Each(func(_ int, li *goquery.Selection) {
		s := strings.TrimSpace(li.Text())
		switch {
		case strings.HasPrefix(s, "조회"):
			p.Views = num(s)
		case strings.HasPrefix(s, "추천"):
			p.Recommends = num(s)
		case strings.HasPrefix(s, "댓글"):
			p.Comments = num(s)
		}
	})
	return p, nil
}

var tabPrefix = regexp.MustCompile(`^\[([^\]]+)\]\s*`)

var postHref = regexp.MustCompile(`^/post/(\d+)$`)

func (c *Client) list(ctx context.Context, path string) ([]Post, error) {
	req, _ := http.NewRequestWithContext(ctx, "GET", c.Base+path, nil)
	req.Header.Set("User-Agent", "Mozilla/5.0")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("fangall: 목록 요청 실패: %s", res.Status)
	}
	d, err := goquery.NewDocumentFromReader(res.Body)
	if err != nil {
		return nil, err
	}

	var posts []Post
	d.Find(".gall-detail-lnktb").Each(func(_ int, row *goquery.Selection) {
		a := row.Find("a.lt")
		m := postHref.FindStringSubmatch(a.AttrOr("href", ""))
		if m == nil {
			return
		}
		p := Post{
			Title: strings.TrimSpace(a.Find(".subjectin").Text()),
			Kind:  strings.TrimSpace(a.Find(".sp-lst").Text()),
		}
		p.ID, _ = strconv.Atoi(m[1])
		p.Comments = num(row.Find("a.rt .ct").Text())

		info := a.Find("ul.ginfo li")
		p.Tab = strings.TrimSpace(info.Eq(0).Text())
		p.Author = strings.TrimSpace(row.Find(".list-nick").Text())
		info.Each(func(_ int, li *goquery.Selection) {
			t := strings.TrimSpace(li.Text())
			switch {
			case strings.HasPrefix(t, "조회"):
				p.Views = num(t)
			case strings.HasPrefix(t, "추천"):
				p.Recommends = num(t)
			case dateRe.MatchString(t):
				p.Date = t
			}
		})
		posts = append(posts, p)
	})
	return posts, nil
}

var (
	dateRe  = regexp.MustCompile(`^\d{4}\.\d{2}\.\d{2}`)
	digitRe = regexp.MustCompile(`\d+`)
)

func num(s string) int {
	n, _ := strconv.Atoi(digitRe.FindString(strings.ReplaceAll(s, ",", "")))
	return n
}

// Capture는 글 id의 페이지를 열어 "화면 캡처" 버튼을 누르고, 사이트가 만들어 준 PNG들을
// (긴 글은 _part01, _part02 …로 나뉨) 사이트가 정한 파일명 그대로 dir에 저장한 뒤 경로를 돌려준다.
func (c *Client) Capture(ctx context.Context, id int, dir string) ([]string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}

	opts := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.WindowSize(1280, 1000))
	if c.ExecPath != "" {
		opts = append(opts, chromedp.ExecPath(c.ExecPath))
	}
	actx, cancel := chromedp.NewExecAllocator(ctx, opts...)
	defer cancel()
	bctx, cancel := chromedp.NewContext(actx)
	defer cancel()

	const btn = "button.archive-capture-button"
	err := chromedp.Run(bctx,
		chromedp.ActionFunc(func(ctx context.Context) error {
			_, err := page.AddScriptToEvaluateOnNewDocument(hookJS).Do(ctx)
			return err
		}),
		chromedp.Navigate(fmt.Sprintf("%s/post/%d", c.Base, id)),
		chromedp.WaitVisible(btn),
		chromedp.Sleep(1500*time.Millisecond), // 본문 이미지 로딩 여유
		chromedp.Click(btn),
	)
	if err != nil {
		return nil, fmt.Errorf("fangall: 캡처 시작 실패: %w", err)
	}

	// 버튼이 "캡처 중..."(disabled)에서 풀릴 때까지 대기
	var st struct {
		Busy bool
		N    int
		Err  string
	}
	sawBusy := false
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
		if err := chromedp.Run(bctx, chromedp.Evaluate(`({
			Busy: document.querySelector("`+btn+`")?.disabled ?? false,
			N: window.__caps.length, Err: window.__capErr || ""})`, &st)); err != nil {
			return nil, err
		}
		if st.Err != "" {
			return nil, fmt.Errorf("fangall: 캡처 오류: %s", st.Err)
		}
		sawBusy = sawBusy || st.Busy
		if !st.Busy && (sawBusy || st.N > 0) {
			break
		}
	}

	var caps []struct{ Name, Data string }
	if err := chromedp.Run(bctx, chromedp.Evaluate(`window.__caps`, &caps)); err != nil {
		return nil, err
	}
	if len(caps) == 0 {
		return nil, errors.New("fangall: 캡처된 이미지 없음")
	}
	var paths []string
	for _, cp := range caps {
		_, b64, ok := strings.Cut(cp.Data, ",")
		if !ok {
			return paths, errors.New("fangall: 잘못된 data URL")
		}
		data, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			return paths, err
		}
		path := filepath.Join(dir, filepath.Base(cp.Name))
		if err := os.WriteFile(path, data, 0o644); err != nil {
			return paths, err
		}
		paths = append(paths, path)
	}
	return paths, nil
}

// 사이트는 <a download> 클릭으로 PNG를 내려받게 한다.
// 헤드리스에선 파일명이 사라지므로 클릭을 가로채 data URL과 파일명을 직접 모은다.
const hookJS = `
window.__caps = [];
const _click = HTMLAnchorElement.prototype.click;
HTMLAnchorElement.prototype.click = function () {
  if (this.download && this.href.startsWith("data:image/")) {
    window.__caps.push({ Name: this.download, Data: this.href });
    return;
  }
  return _click.call(this);
};
window.alert = (m) => { window.__capErr = String(m); };
`
