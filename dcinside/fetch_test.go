package dcinside

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func fakeCurl(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	marker := filepath.Join(dir, "args")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$CURL_TEST_ARGS\"\nprintf '%s' '<table><tr class=\"ub-content us-post\"><td class=\"gall_num\">74</td><td class=\"gall_subject\">문학</td><td class=\"gall_tit\"><a>비극사 문학</a></td><td class=\"gall_date\" title=\"2026-12-07 20:59:00\"></td></tr></table>'\n"
	if err := os.WriteFile(filepath.Join(dir, "curl"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("CURL_TEST_ARGS", marker)
	return marker
}

func TestListFallsBackOnConnectionReset(t *testing.T) {
	marker := fakeCurl(t)
	c := New(BaseURL, DetripGallery, true)
	c.HTTP.Transport = transportFunc(func(*http.Request) (*http.Response, error) {
		return nil, &net.OpError{Op: "read", Net: "tcp", Err: syscall.ECONNRESET}
	})
	posts, err := c.List(context.Background(), DetripHeadLit, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(posts) != 1 || posts[0].ID != 74 || posts[0].Title != "비극사 문학" {
		t.Fatalf("잘못된 목록: %+v", posts)
	}
	args, err := os.ReadFile(marker)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(args), "https://gall.dcinside.com/mini/board/lists/?id=detrip&search_head=20\n") {
		t.Fatalf("잘못된 대체 조회 주소: %s", args)
	}
}

func TestFetchDoesNotFallbackOnHTTPErrorOrCancellation(t *testing.T) {
	for _, name := range []string{"404", "cancelled"} {
		t.Run(name, func(t *testing.T) {
			marker := fakeCurl(t)
			c := New(BaseURL, DetripGallery, true)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			c.HTTP.Transport = transportFunc(func(*http.Request) (*http.Response, error) {
				if name == "cancelled" {
					cancel()
					return nil, context.Canceled
				}
				return &http.Response{StatusCode: 404, Status: "404 Not Found", Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
			})
			_, err := c.List(ctx, DetripHeadLit, 1)
			if err == nil {
				t.Fatal("실패를 반환해야 함")
			}
			if _, statErr := os.Stat(marker); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("curl을 실행하면 안 됨: %v", statErr)
			}
		})
	}
}
