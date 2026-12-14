package dcinside

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
)

// WIKIEDIT_CHROME_TESTS=1 go test ./dcinside -run TestPrepareMediaChrome
// 실제 Chrome으로 디코딩, canvas 픽셀, 레이아웃, 오류 감지를 검증한다.
func TestPrepareMediaChrome(t *testing.T) {
	if os.Getenv("WIKIEDIT_CHROME_TESTS") != "1" {
		t.Skip("Chrome 통합 테스트는 WIKIEDIT_CHROME_TESTS=1로 실행")
	}
	var animated bytes.Buffer
	palette := color.Palette{color.RGBA{R: 255, A: 255}, color.RGBA{B: 255, A: 255}}
	first := image.NewPaletted(image.Rect(0, 0, 32, 32), palette)
	second := image.NewPaletted(image.Rect(0, 0, 32, 32), palette)
	for i := range second.Pix {
		second.Pix[i] = 1
	}
	if err := gif.EncodeAll(&animated, &gif.GIF{Image: []*image.Paletted{first, second}, Delay: []int{5, 5}, LoopCount: 0}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/image.gif", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/gif")
		_, _ = w.Write(animated.Bytes())
	})
	mux.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
			return
		case <-time.After(time.Second):
		}
		_, _ = w.Write(animated.Bytes())
	})
	mux.HandleFunc("/bad", func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	mux.HandleFunc("/video", func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, "testdata/frame.webm") })
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		body := ""
		switch r.URL.Query().Get("case") {
		case "valid":
			body = `<img id="gif" width="32" height="32" loading="lazy" data-original="/image.gif"><div style="height:10000px"></div><video width="32" height="32" preload="none"><source data-src="/video" type="video/webm"></video>`
		case "broken":
			body = `<img width="32" height="32" data-src="/bad">`
		case "bad-video":
			body = `<video width="32" height="32" data-src="/bad"></video>`
		case "poster":
			body = `<video width="32" height="32" data-src="/bad" poster="/image.gif"></video>`
		case "poster-only":
			body = `<video width="32" height="32" poster="/image.gif"></video>`
		case "timeout", "cancelled":
			body = `<img width="32" height="32" data-src="/slow">`
		}
		_, _ = fmt.Fprintf(w, `<html><body><div class="thum-txt">%s</div></body></html>`, body)
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	alloc, cancel := chromedp.NewExecAllocator(context.Background(), chromedp.DefaultExecAllocatorOptions[:]...)
	defer cancel()
	browser, closeBrowser := chromedp.NewContext(alloc)
	defer closeBrowser()
	ctx, stop := context.WithTimeout(browser, 45*time.Second)
	defer stop()
	for _, name := range []string{"valid", "broken", "bad-video", "poster", "poster-only", "timeout", "cancelled"} {
		t.Run(name, func(t *testing.T) {
			if err := chromedp.Run(ctx, chromedp.Navigate(server.URL+"/?case="+name)); err != nil {
				t.Fatal(err)
			}
			if name == "cancelled" {
				shortCtx, shortCancel := context.WithTimeout(ctx, 100*time.Millisecond)
				defer shortCancel()
				if err := prepareMedia(shortCtx); !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("취소 누락: %v", err)
				}
				return
			}
			if name == "timeout" {
				var result struct{ Errors []string }
				err := chromedp.Run(ctx, chromedp.Evaluate(strings.Replace(prepareMediaJS, "30000", "150", 1), &result, func(p *runtime.EvaluateParams) *runtime.EvaluateParams { return p.WithAwaitPromise(true) }))
				if err != nil {
					t.Fatal(err)
				}
				if len(result.Errors) != 1 || !strings.Contains(result.Errors[0], "시간 초과") {
					t.Fatalf("시간 초과 누락: %+v", result)
				}
				return
			}
			err := prepareMedia(ctx)
			if name == "broken" || name == "bad-video" {
				if err == nil || !strings.Contains(err.Error(), "로딩 실패") {
					t.Fatalf("깨진 미디어를 성공 처리함: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var result struct {
				Count      int
				BadPixels  int
				VideoGreen bool
				Height     float64
				Stable     bool
			}
			err = chromedp.Run(ctx, chromedp.Evaluate(`(() => {
    const canvases=[...document.querySelectorAll('canvas')];
    const pixel=c=>[...c.getContext('2d').getImageData(16,16,1,1).data];
    const badPixels=canvases.filter(c=>pixel(c)[3]!==255 || Math.max(...pixel(c).slice(0,3))<50).length;
    const v=document.querySelector('[data-capture-media=video]');
    const videoGreen=!v || (pixel(v)[1]>80 && pixel(v)[0]<30 && pixel(v)[2]<30);
    return {count:canvases.length,badPixels,videoGreen,height:document.querySelector('.thum-txt').getBoundingClientRect().height};
   })()`, &result))
			if err != nil {
				t.Fatal(err)
			}
			want := 1
			if name == "valid" {
				want = 2
			}
			if result.Count != want || result.BadPixels != 0 || !result.VideoGreen {
				t.Fatalf("빈 프레임: %+v", result)
			}
			if name == "valid" && result.Height < 10064 {
				t.Fatalf("레이아웃 변형: %+v", result)
			}

			if name == "valid" {
				var box struct{ X, Y float64 }
				var screenshot []byte
				err := chromedp.Run(ctx,
					chromedp.Evaluate(`(() => {const r=document.querySelector('[data-capture-media=video]').getBoundingClientRect(); return {x:r.x,y:r.y+scrollY};})()`, &box),
					chromedp.ActionFunc(func(ctx context.Context) error {
						var err error
						screenshot, err = page.CaptureScreenshot().WithCaptureBeyondViewport(true).WithClip(&page.Viewport{X: box.X, Y: box.Y, Width: 32, Height: 32, Scale: 1}).Do(ctx)
						return err
					}))
				if err != nil {
					t.Fatal(err)
				}
				im, err := png.Decode(bytes.NewReader(screenshot))
				if err != nil {
					t.Fatal(err)
				}
				pixel := color.RGBAModel.Convert(im.At(16, 16)).(color.RGBA)
				if pixel.G < 80 || pixel.R > 30 || pixel.B > 30 {
					t.Fatalf("화면 밖 영상 캡처가 비었음: %v", pixel)
				}
			}
			var before, after string
			_ = chromedp.Run(ctx, chromedp.Evaluate(`document.querySelector('canvas').toDataURL()`, &before), chromedp.Sleep(150*time.Millisecond), chromedp.Evaluate(`document.querySelector('canvas').toDataURL()`, &after))
			if before == "" || before != after {
				t.Fatal("정지 화면이 유지되지 않음")
			}
		})
	}
}
