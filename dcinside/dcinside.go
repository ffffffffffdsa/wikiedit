// Package dcinside는 디시인사이드 갤러리의 말머리 탭 글 목록을 읽는 클라이언트다.
// 목록은 서버 렌더링 HTML이라 일반 HTTP로 읽는다.
package dcinside

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
)

// BaseURL은 디시인사이드 갤러리 주소.
const BaseURL = "https://gall.dcinside.com"

// 칭찬 갤러리(미니 갤러리 compliment)의 말머리 번호 (목록 URL의 search_head).
const (
	Gallery = "compliment"
	HeadAll = 0  // 말머리 없이 전체
	HeadLit = 60 // 문학
)

// 비극사 갤러리의 문학 말머리 번호.
const (
	DetripGallery = "detrip"
	DetripHeadLit = 20
)

// KST는 사이트 날짜 기준 시간대.
var KST = time.FixedZone("KST", 9*60*60)

// DateLayout은 Post.Date 형식이다 ("2026.11.01 17:33").
const DateLayout = "2006.01.02 15:04"

type Post struct {
	ID         int
	Title      string
	Tab        string // 말머리 ("문학")
	Author     string
	Date       string // "2026.11.01 17:33"
	Views      int
	Recommends int
	Comments   int
	Kind       string // 목록 아이콘 종류 ("icon_pic", "icon_txt", "icon_recomimg" 등)
}

// Time은 Date를 time.Time으로 바꾼다 (파싱 실패 시 zero time).
func (p Post) Time() time.Time {
	t, _ := time.ParseInLocation(DateLayout, p.Date, KST)
	return t
}

type Client struct {
	Base    string // 예: https://gall.dcinside.com
	Gallery string // 갤러리 id ("compliment")
	Mini    bool   // 미니 갤러리면 true (/mini/board/...)
	HTTP    *http.Client
	// ExecPath는 Chrome 실행 파일 경로. 비우면 chromedp가 자동으로 찾는다.
	ExecPath string
}

func New(base, gallery string, mini bool) *Client {
	return &Client{
		Base: strings.TrimRight(base, "/"), Gallery: gallery, Mini: mini,
		HTTP: &http.Client{Timeout: 30 * time.Second},
	}
}

func (c *Client) boardPath() string {
	if c.Mini {
		return "/mini/board"
	}
	return "/board"
}

// ViewURL은 글 id의 페이지 주소다.
func (c *Client) ViewURL(id int) string {
	return fmt.Sprintf("%s%s/view/?id=%s&no=%d", c.Base, c.boardPath(), url.QueryEscape(c.Gallery), id)
}

// List는 말머리 head(HeadLit 등, HeadAll이면 전체)의 page번째 목록을 읽는다. 공지·광고·설문은 뺀다.
func (c *Client) List(ctx context.Context, head, page int) ([]Post, error) {
	q := url.Values{"id": {c.Gallery}}
	if head != HeadAll {
		q.Set("search_head", strconv.Itoa(head))
	}
	if page > 1 {
		q.Set("page", strconv.Itoa(page))
	}
	d, err := c.fetch(ctx, c.Base+c.boardPath()+"/lists/?"+q.Encode())
	if err != nil {
		return nil, fmt.Errorf("dcinside: 목록 요청 실패: %w", err)
	}
	return parseList(d), nil
}

// Get은 글 하나의 정보(제목, 말머리, 작성자, 날짜 등)를 글 페이지에서 읽는다.
func (c *Client) Get(ctx context.Context, id int) (Post, error) {
	d, err := c.fetch(ctx, c.ViewURL(id))
	if err != nil {
		return Post{}, fmt.Errorf("dcinside: 글 %d 요청 실패: %w", id, err)
	}
	head := d.Find(".gallview_head").First()
	if head.Length() == 0 {
		return Post{}, fmt.Errorf("dcinside: 글 %d 없음 (삭제됐을 수 있음)", id)
	}
	created, err := time.ParseInLocation("2006-01-02 15:04:05", head.Find(".gall_date").AttrOr("title", ""), KST)
	if err != nil {
		return Post{}, fmt.Errorf("dcinside: 글 %d 날짜 읽기 실패: %w", id, err)
	}
	return Post{
		ID:         id,
		Title:      strings.TrimSpace(head.Find(".title_subject").Text()),
		Tab:        strings.Trim(strings.TrimSpace(head.Find(".title_headtext").Text()), "[]"),
		Author:     strings.TrimSpace(head.Find(".gall_writer").AttrOr("data-nick", "")),
		Date:       created.Format(DateLayout),
		Views:      num(strings.TrimPrefix(strings.TrimSpace(head.Find(".gall_count").Text()), "조회")),
		Recommends: num(strings.TrimPrefix(strings.TrimSpace(head.Find(".gall_reply_num").Text()), "추천")),
		Comments:   num(strings.TrimPrefix(strings.TrimSpace(head.Find(".gall_comment").Text()), "댓글")),
	}, nil
}

// fetch는 Go HTTP 전송이 끊어질 때 별도 TLS 구현을 쓰는 curl로 GET을 재시도한다.
// HTTP 오류 응답(404 등)과 취소된 요청은 재시도하지 않는다.
func (c *Client) fetch(ctx context.Context, u string) (*goquery.Document, error) {
	d, err := c.fetchHTTP(ctx, u)
	if err == nil || ctx.Err() != nil {
		return d, err
	}
	var networkErr net.Error
	if !errors.As(err, &networkErr) && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, err
	}
	fallbackCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(fallbackCtx, "curl",
		"--silent", "--show-error", "--fail", "--location",
		"--connect-timeout", "5", "--max-time", "20",
		"--user-agent", userAgent, "--referer", c.Base+"/", "--url", u)
	body, fallbackErr := cmd.Output()
	if fallbackErr != nil {
		if fallbackCtx.Err() != nil {
			fallbackErr = fallbackCtx.Err()
		}
		return nil, fmt.Errorf("HTTP 요청 실패: %w; curl 대체 조회 실패: %v", err, fallbackErr)
	}
	d, fallbackErr = goquery.NewDocumentFromReader(strings.NewReader(string(body)))
	if fallbackErr != nil {
		return nil, fmt.Errorf("curl 응답 읽기 실패: %w", fallbackErr)
	}
	return d, nil
}

func (c *Client) fetchHTTP(ctx context.Context, u string) (*goquery.Document, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("%s", res.Status)
	}
	return goquery.NewDocumentFromReader(res.Body)
}

func parseList(d *goquery.Document) []Post {
	var posts []Post
	d.Find("tr.ub-content.us-post").Each(func(_ int, row *goquery.Selection) {
		// 번호 칸이 숫자가 아닌 줄(광고 등)은 뺀다
		id, err := strconv.Atoi(strings.TrimSpace(row.Find("td.gall_num").Text()))
		if err != nil {
			return
		}
		// 공지·설문·광고는 번호가 붙어 있어도 말머리 칸으로 거른다 (오래된 공지가 Since를 일찍 멈추게 함)
		switch strings.TrimSpace(row.Find("td.gall_subject").Text()) {
		case "공지", "설문", "AD":
			return
		}
		tit := row.Find("td.gall_tit a").First()
		kind, _ := tit.Find("em.icon_img").Attr("class")
		created, err := time.ParseInLocation("2006-01-02 15:04:05", row.Find("td.gall_date").AttrOr("title", ""), KST)
		if err != nil {
			return
		}
		posts = append(posts, Post{
			ID:         id,
			Title:      strings.TrimSpace(tit.Text()),
			Tab:        strings.TrimSpace(row.Find("td.gall_subject").Text()),
			Author:     strings.TrimSpace(row.Find("td.gall_writer").AttrOr("data-nick", "")),
			Date:       created.Format(DateLayout),
			Views:      num(row.Find("td.gall_count").Text()),
			Recommends: num(row.Find("td.gall_recommend").Text()),
			Comments:   num(row.Find(".reply_num").Text()),
			Kind:       strings.TrimSpace(strings.TrimPrefix(kind, "icon_img")),
		})
	})
	return posts
}

// Since는 말머리 head(HeadAll이면 전체)에서 t 이후(포함)에 올라온 글을 최신순으로 모두 가져온다.
func (c *Client) Since(ctx context.Context, head int, t time.Time) ([]Post, error) {
	var posts []Post
	seen := map[int]bool{}
	for p := 1; p <= 50; p++ { // 안전장치: 최대 50페이지
		got, err := c.List(ctx, head, p)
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

const userAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36"

func num(s string) int {
	s = strings.Trim(strings.ReplaceAll(strings.TrimSpace(s), ",", ""), "[]")
	n, _ := strconv.Atoi(s)
	return n
}
