package dcinside

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
)

// 캡처는 모바일 페이지(m.dcinside.com)를 폭 MobileWidth, 2배율로 찍는다.
// PC 화면보다 글씨가 크다 (예전 fangall 캡처와 같은 모양).
// 결과 이미지 폭은 항상 ImageWidth(849px, 예전 fangall 캡처와 같은 폭)로 맞춘다:
// 화면 폭 425px × 2배 = 850px에서 오른쪽 여백 1px을 잘라낸다.
const (
	MobileWidth = 425
	mobileScale = 2
	ImageWidth  = 849
)

// PartHeight는 캡처 한 장의 최대 높이(이미지 px). 이보다 긴 글은 _part01, _part02 …로 나눈다.
const PartHeight = 30000

const mobileUserAgent = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1"

// MobileViewURL은 글 id의 모바일 페이지 주소다.
func (c *Client) MobileViewURL(id int) string {
	if c.Mini {
		return fmt.Sprintf("https://m.dcinside.com/mini/%s/%d", c.Gallery, id)
	}
	return fmt.Sprintf("https://m.dcinside.com/board/%s/%d", c.Gallery, id)
}

// Capture는 글 id의 모바일 페이지를 헤드리스 Chrome으로 열어 제목 영역과 본문만 남긴 채 찍고,
// PNG들을 dir에 저장한 뒤 경로를 돌려준다. 파일명은 "<제목>_아카이브_<id>[_partNN].png"
// (wiki.ShortName이 이 형식을 기대한다). Chrome 설치 필요.
func (c *Client) Capture(ctx context.Context, id int, dir string) ([]string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}

	opts := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.WindowSize(MobileWidth, 900),
		chromedp.UserAgent(mobileUserAgent), // 기본 UA엔 "HeadlessChrome"이 들어가 막힐 수 있음
	)
	if c.ExecPath != "" {
		opts = append(opts, chromedp.ExecPath(c.ExecPath))
	}
	actx, cancel := chromedp.NewExecAllocator(ctx, opts...)
	defer cancel()
	bctx, cancel := chromedp.NewContext(actx)
	defer cancel()

	var title string
	var ok bool
	err := chromedp.Run(bctx,
		emulation.SetDeviceMetricsOverride(MobileWidth, 900, mobileScale, true),
		emulation.SetUserAgentOverride(mobileUserAgent),
		chromedp.Navigate(c.MobileViewURL(id)),
		chromedp.WaitReady(".thum-txt"),
		chromedp.Evaluate(prepareJS, &ok),
		chromedp.Evaluate(`document.querySelector(".gallview-tit-box .tit")?.dataset.capTitle ?? ""`, &title),
	)
	if err != nil {
		return nil, fmt.Errorf("dcinside: 글 %d 열기 실패: %w", id, err)
	}
	if !ok {
		return nil, fmt.Errorf("dcinside: 글 %d 본문을 찾지 못함 (삭제됐거나 성인 인증 글일 수 있음)", id)
	}

	if err := prepareMedia(bctx); err != nil {
		return nil, fmt.Errorf("dcinside: 글 %d 미디어 준비 실패: %w", id, err)
	}
	waitCommentImages(bctx)

	var r struct{ X, Y, W, H float64 } // CSS px
	if err := chromedp.Run(bctx,
		chromedp.Sleep(500*time.Millisecond), // 이미지 로드 후 레이아웃 정리
		chromedp.Evaluate(rectJS, &r),
	); err != nil {
		return nil, err
	}
	if r.W <= 0 || r.H <= 0 {
		return nil, errors.New("dcinside: 캡처할 영역 크기가 0")
	}

	base := fileTitle(title) + fmt.Sprintf("_아카이브_%d", id)
	// 저장 이미지 높이와 Chrome에 한 번에 요청하는 높이를 구분한다.
	totalHeight := int(math.Ceil(r.H * mobileScale))
	n := (totalHeight + PartHeight - 1) / PartHeight
	var paths []string
	for i := 0; i < n; i++ {
		height := min(PartHeight, totalHeight-i*PartHeight)
		buf, err := stitchCapture(height, func(offset, tileHeight int) ([]byte, error) {
			var tile []byte
			err := chromedp.Run(bctx, chromedp.ActionFunc(func(ctx context.Context) error {
				var err error
				tile, err = page.CaptureScreenshot().
					WithFormat(page.CaptureScreenshotFormatPng).
					WithCaptureBeyondViewport(true).
					WithClip(&page.Viewport{
						X: 0, Y: r.Y + float64(i*PartHeight+offset)/mobileScale,
						Width:  float64(ImageWidth) / mobileScale,
						Height: float64(tileHeight) / mobileScale, Scale: 1,
					}).Do(ctx)
				return err
			}))
			return tile, err
		})
		if err != nil {
			return paths, fmt.Errorf("dcinside: 스크린샷 실패: %w", err)
		}

		name := base
		if n > 1 {
			name += fmt.Sprintf("_part%02d", i+1)
		}
		path := filepath.Join(dir, name+".png")
		if err := os.WriteFile(path, buf, 0o644); err != nil {
			return paths, err
		}
		paths = append(paths, path)
	}
	return paths, nil
}

// waitCommentImages는 댓글의 디시콘 이미지가 로딩·디코딩될 때까지 최대 20초 기다린다.
// 큰 GIF는 로딩이 끝나도 화면 밖에서 빈칸으로 찍힐 수 있어, decode()까지 기다린 뒤 canvas로 고정한다.
// 본문과 달리 댓글 이미지는 못 불러와도 캡처를 실패로 치지 않는다 (빈칸으로 남음).
func waitCommentImages(bctx context.Context) {
	var done bool
	_ = chromedp.Run(bctx, chromedp.Evaluate(waitCommentImagesJS, &done,
		func(p *runtime.EvaluateParams) *runtime.EvaluateParams { return p.WithAwaitPromise(true) },
	))
}

const waitCommentImagesJS = `(async () => {
  const imgs = [...document.querySelectorAll("#comment_box img")].filter(i => i.getClientRects().length);
  const ready = i => new Promise(res => {
    const go = () => i.decode().then(res, res);
    if (i.complete && i.naturalWidth) go(); else { i.addEventListener("load", go, {once: true}); i.addEventListener("error", res, {once: true}); }
  });
  await Promise.race([Promise.all(imgs.map(ready)), new Promise(r => setTimeout(r, 20000))]);
  // 움직이는 GIF는 화면 밖에 있으면 스크린샷에 안 그려질 때가 있어 정지 그림(canvas)으로 바꿔 고정한다
  for (const i of imgs) {
    if (!i.complete || !i.naturalWidth) continue;
    const b = i.getBoundingClientRect();
    const c = document.createElement("canvas");
    c.width = Math.round(b.width * devicePixelRatio);
    c.height = Math.round(b.height * devicePixelRatio);
    c.className = i.className;
    c.style.cssText = "width:" + b.width + "px;height:" + b.height + "px;vertical-align:" + getComputedStyle(i).verticalAlign;
    try { c.getContext("2d").drawImage(i, 0, 0, c.width, c.height); i.replaceWith(c); } catch (e) {}
  }
  await new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)));
  return true;
})()`

// Chrome에는 기존에 사용하던 15,000px 이하로 요청한다.
// 큰 스크린샷에서 본문이 반복되는 현상을 피하면서 저장 장수는 줄인다.
const captureTileHeight = 15000

func stitchCapture(height int, capture func(offset, height int) ([]byte, error)) ([]byte, error) {
	if height <= 0 {
		return nil, errors.New("캡처 높이가 0 이하")
	}
	dst := image.NewRGBA(image.Rect(0, 0, ImageWidth, height))
	for offset := 0; offset < height; offset += captureTileHeight {
		tileHeight := min(captureTileHeight, height-offset)
		data, err := capture(offset, tileHeight)
		if err != nil {
			return nil, err
		}
		tile, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("캡처 PNG 읽기 실패: %w", err)
		}
		if tile.Bounds().Dx() != ImageWidth || tile.Bounds().Dy() != tileHeight {
			return nil, fmt.Errorf("캡처 크기 불일치: %v (예상 %dx%d)", tile.Bounds().Size(), ImageWidth, tileHeight)
		}
		draw.Draw(dst, image.Rect(0, offset, ImageWidth, offset+tileHeight), tile, tile.Bounds().Min, draw.Src)
	}
	var out bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := encoder.Encode(&out, dst); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// fileTitle은 제목을 파일 이름용으로 바꾼다: 공백은 _, 파일 이름에 못 쓰는 문자는 뺀다.
func fileTitle(title string) string {
	title = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\:*?"<>|`, r) {
			return -1
		}
		return r
	}, title)
	return strings.Join(strings.Fields(title), "_")
}

// prepareJS는 제목 영역(.gallview-tit-box), 조회·추천 줄, 본문(.thum-txt), 개념글 추천 버튼(.reco-area),
// 댓글 목록(#comment_box)만 남기고 나머지를 숨긴다.
// 요소를 옮기지 않고 숨기기만 해서 사이트 CSS가 그대로 적용된다.
// 제목(말머리 뺀 것)은 .tit의 data-cap-title에 넣어 둔다.
const prepareJS = `(() => {
  const keep = [
    document.querySelector(".gallview-tit-box"),
    document.querySelector(".gall-thum-btm .ginfo2"),
    document.querySelector(".thum-txt"),
    document.querySelector(".reco-area"),   // 개념글 추천 버튼 (추천 수, 고정닉 추천 수)
    document.querySelector("#comment_box"), // 댓글 목록 (첫 페이지)
  ];
  if (!keep[0] || !keep[2]) return false;
  const kept = keep.filter(Boolean);
  kept.forEach(k => { k.dataset.capKeep = "1"; });
  const path = new Set();
  for (const k of kept) for (let e = k; e && e !== document.documentElement; e = e.parentElement) path.add(e);
  const hide = e => e.style.setProperty("display", "none", "important");
  for (const e of path) {
    if (!e.parentElement) continue;
    for (const s of e.parentElement.children) if (!path.has(s) && !kept.some(k => k.contains(s))) hide(s);
  }
  // 스크랩 버튼, 이미지 위 "댓글" 버튼·이미지 댓글 창·번호표·안내 말풍선, 본문 안 광고.
  // 이것들은 페이지 스크립트가 나중에 붙이므로 요소를 숨기는 대신 CSS 규칙으로 막는다.
  const st = document.createElement("style");
  // 광고: 본문 끝의 파워플레이스(.adv-groupin, #ppSlot, .ppl), 파워링크(.power-lst), 카카오·텍스트 광고
  st.textContent = ".btn-scrap, .btn-imgcomment, .img-comment, .imgwrap > .num, .tip_box2, .thum-txt [class*=adrop], .thum-txt [id*=adrop], .thum-txt iframe, " +
    ".adv-group, .adv-groupin, #ppSlot, .ppl, .ppl-layer, .power-lst, .kakao_ad_area, .text_ad, [id^=kakao_backup_slot], [id^=ad_middle], " +
    // 추천 영역의 보안코드 칸·펌/공유/스크랩/신고 줄, 댓글의 새로고침·정렬·삭제 버튼과 아래쪽 바
    ".reco-area .capcha-code-box, .reco-area .reco-icon-box, #comment_box .sp-reload, #comment_box .all-comment-tit .rt, " +
    "#comment_box .comment-del, #comment_box .update-re, #comment_box .blockCommentId, " +
    // 댓글 사이에 끼워 넣는 "념글돌이" 추천글 위젯
    "#comment_box li:has(> .dori-box) { display: none !important; }";
  document.head.append(st);
  // 고정(fixed/sticky) 헤더·버튼이 캡처에 겹치지 않게
  for (const e of document.querySelectorAll("body *")) {
    const p = getComputedStyle(e).position;
    if ((p === "fixed" || p === "sticky") && !kept.some(k => k.contains(e) || e.contains(k))) hide(e);
  }
  const tit = keep[0].querySelector(".tit");
  if (tit) {
    const t = tit.cloneNode(true);
    t.querySelectorAll("span").forEach(s => s.remove());
    tit.dataset.capTitle = t.textContent.trim().replace(/^\[[^\]]+\]\s*/, "");
  }
  // 댓글 디시콘은 로딩 그림에 실제 주소를 data-gif로 넣어 둔다. 바로 불러오게 바꾼다.
  document.querySelectorAll("#comment_box img").forEach(i => {
    const real = i.dataset.gif || (i.dataset.original && !/loading/.test(i.dataset.original) ? i.dataset.original : "");
    if (real && i.getAttribute("src") !== real) i.setAttribute("src", real);
    i.classList.remove("lazy");
    i.loading = "eager";
  });
  document.documentElement.style.background = document.body.style.background = "#fff";
  return true;
})()`

// rectJS는 제목 영역부터 댓글 목록 끝까지의 페이지 좌표(CSS px)를 돌려준다. 폭은 화면 전체.
const rectJS = `(() => {
  const a = document.querySelector(".gallview-tit-box").getBoundingClientRect();
  // 남긴 요소(본문, 추천 버튼, 댓글) 중 가장 아래 끝까지
  const bottom = Math.max(...[...document.querySelectorAll("[data-cap-keep]")].map(e => e.getBoundingClientRect().bottom));
  return { X: 0, Y: Math.max(0, a.top + scrollY), W: document.documentElement.clientWidth, H: bottom - a.top + 16 };
})()`
