package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"wikiedit/dcinside"
	"wikiedit/wiki"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// 같은 글 번호가 두 갤러리에 있어도 각 갤러리에서 읽고 캡처해야 한다.
func TestLiteratureSources(t *testing.T) {
	sources := literatureSources(&wiki.Client{})
	if len(sources) != 2 {
		t.Fatalf("수집 대상 수 = %d, want 2", len(sources))
	}
	want := []struct {
		gallery string
		head    int
	}{{"compliment", 60}, {"detrip", 20}}
	urls := map[string]bool{}
	for i, src := range sources {
		t.Run(want[i].gallery, func(t *testing.T) {
			src.client.HTTP = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.URL.Path != "/mini/board/lists/" || r.URL.Query().Get("id") != want[i].gallery || r.URL.Query().Get("search_head") != fmt.Sprint(want[i].head) {
					t.Errorf("잘못된 목록 URL: %s", r.URL)
				}
				html := `<table><tr class="ub-content us-post"><td class="gall_num">123</td><td class="gall_subject">문학</td><td class="gall_tit"><a>테스트 문학</a></td><td class="gall_date" title="2026-12-07 12:30:00"></td></tr></table>`
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(html)), Header: make(http.Header)}, nil
			})}
			posts, err := src.client.List(context.Background(), src.head, 1)
			if err != nil {
				t.Fatal(err)
			}
			if len(posts) != 1 {
				t.Fatalf("목록 글 수 = %d, want 1", len(posts))
			}
			p := posts[0]
			key := src.client.ViewURL(p.ID)
			if urls[key] {
				t.Fatalf("다른 갤러리의 글이 중복으로 처리됨: %s", key)
			}
			urls[key] = true
			if got, wantURL := src.client.MobileViewURL(p.ID), "https://m.dcinside.com/mini/"+want[i].gallery+"/123"; got != wantURL {
				t.Errorf("캡처 URL = %s, want %s", got, wantURL)
			}
			opt := src.opts(p)
			if opt.Category != "칭갤문학/2026년" || !opt.Date.Equal(time.Date(2026, 12, 7, 12, 30, 0, 0, dcinside.KST)) {
				t.Errorf("잘못된 위키 옵션: %+v", opt)
			}
			if src.addToList == nil {
				t.Fatal("목록 추가 함수 없음")
			}
		})
	}
}
