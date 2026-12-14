package dcinside

import (
	"context"
	_ "embed"
	"fmt"
	"strings"

	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
)

//go:embed media.js
var prepareMediaJS string

// prepareMedia는 실제 디코딩이 끝난 이미지·영상 프레임을 canvas로 고정한다.
// 화면 밖 GIF/영상이 스크린샷에서 비거나 여러 구간에 걸쳐 프레임이 바뀌는 것을 막는다.
func prepareMedia(ctx context.Context) error {
	var result struct {
		Errors []string `json:"errors"`
	}
	if err := chromedp.Run(ctx, chromedp.Evaluate(prepareMediaJS, &result,
		func(p *runtime.EvaluateParams) *runtime.EvaluateParams { return p.WithAwaitPromise(true) },
	)); err != nil {
		return err
	}
	if len(result.Errors) > 0 {
		return fmt.Errorf("%d개 미디어를 불러오지 못함: %s", len(result.Errors), strings.Join(result.Errors, "; "))
	}
	return nil
}
