// dclist는 디시 갤러리 말머리 탭의 글 목록을 가져와 보여준다 (목록 읽기 확인용).
//
//	go run ./cmd/dclist                          (문학탭 1페이지)
//	go run ./cmd/dclist -since "2026.12.01 00:00"
//	go run ./cmd/dclist -capture 236533    (글 하나 캡처)
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"time"

	"wikiedit/dcinside"
)

func main() {
	gallery := flag.String("gall", dcinside.Gallery, "갤러리 id")
	mini := flag.Bool("mini", true, "미니 갤러리 여부")
	head := flag.Int("head", dcinside.HeadLit, "말머리 번호 (문학 = 60, 전체 = 0)")
	page := flag.Int("page", 1, "페이지 (-since가 없을 때)")
	since := flag.String("since", "", `이 시각 이후 글 전부 ("2026.12.01 00:00")`)
	capture := flag.Int("capture", 0, "이 글 번호를 캡처해서 -dir에 저장 (목록 대신)")
	dir := flag.String("dir", "captures", "캡처 저장 폴더")
	flag.Parse()

	c := dcinside.New(dcinside.BaseURL, *gallery, *mini)
	ctx := context.Background()

	if *capture != 0 {
		files, err := c.Capture(ctx, *capture, *dir)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(files)
		return
	}

	var posts []dcinside.Post
	var err error
	if *since != "" {
		t, perr := time.ParseInLocation(dcinside.DateLayout, *since, dcinside.KST)
		if perr != nil {
			log.Fatalf("since 형식 오류: %v", perr)
		}
		posts, err = c.Since(ctx, *head, t)
	} else {
		posts, err = c.List(ctx, *head, *page)
	}
	if err != nil {
		log.Fatal(err)
	}
	for _, p := range posts {
		fmt.Printf("#%d [%s] %s | %s | %s | 조회 %d 추천 %d 댓글 %d %s\n",
			p.ID, p.Tab, p.Title, p.Author, p.Date, p.Views, p.Recommends, p.Comments, p.Kind)
	}
	fmt.Printf("총 %d개\n", len(posts))
}
