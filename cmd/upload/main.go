// upload는 디시 갤러리 글 하나(또는 여러 개)를 직접 캡처해서 위키에 문학으로 올리고 목록에 추가한다.
// 크롤러가 캡처를 포기한 글을 나중에 올릴 때 쓴다.
//
//	go run ./cmd/upload -id 196104
//	go run ./cmd/upload -id 196104,196105
//	go run ./cmd/upload -id 196104 -plus     (문학플로 올리기)
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"

	"wikiedit/dcinside"
	"wikiedit/wiki"
)

func main() {
	gallery := flag.String("gall", dcinside.Gallery, "갤러리 id (compliment, detrip)")
	ids := flag.String("id", "", "글 번호 (쉼표로 여러 개)")
	plus := flag.Bool("plus", false, "문학플로 올리기 (기본: 칭갤문학)")
	dir := flag.String("dir", "captures", "캡처 저장 폴더")
	flag.Parse()
	if *ids == "" {
		flag.Usage()
		os.Exit(2)
	}

	_ = godotenv.Load()
	wikiURL := os.Getenv("WIKI_URL")
	if wikiURL == "" {
		log.Fatal(".env에 WIKI_URL이 없습니다")
	}
	w, err := wiki.New(wikiURL, "cookies.json")
	if err != nil {
		log.Fatal(err)
	}
	if tok := os.Getenv("WIKI_API_TOKEN"); tok != "" {
		w.UseAPIToken(tok)
		if err := w.CheckAPI(); err != nil {
			log.Fatalf("API 토큰 확인 실패: %v", err)
		}
		log.Println("문서 읽기·편집은 API 토큰으로 처리")
	}
	if err := w.Login(os.Getenv("WIKI_EMAIL"), os.Getenv("WIKI_PW"), wiki.StdinPIN); err != nil {
		log.Fatal(err)
	}
	fc := dcinside.New(dcinside.BaseURL, *gallery, true)

	for _, s := range strings.Split(*ids, ",") {
		id, err := strconv.Atoi(strings.TrimSpace(s))
		if err != nil {
			log.Printf("잘못된 글 번호 %q", s)
			continue
		}
		if err := upload(w, fc, id, *plus, *dir); err != nil {
			log.Printf("#%d 실패: %v", id, err)
		}
	}
}

func upload(w *wiki.Client, fc *dcinside.Client, id int, plus bool, dir string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	p, err := fc.Get(ctx, id)
	if err != nil {
		return err
	}
	log.Printf("#%d [%s] %s (%s)", p.ID, p.Tab, p.Title, p.Date)

	files, err := fc.Capture(ctx, id, filepath.Join(dir, fc.Gallery))
	if err != nil {
		return fmt.Errorf("캡처: %w", err)
	}
	log.Printf("저장 → %v", files)

	opt := wiki.LiteratureOptions{Category: fmt.Sprintf("칭갤문학/%d년", p.Time().Year()), Date: p.Time()}
	addToList := w.AddToLiteratureList
	if plus {
		opt = wiki.LiteratureOptions{Category: "문학플", FileCategory: "문학플", Date: p.Time()}
		addToList = w.AddToLitPlusList
	}

	doc, uploaded, err := w.UploadLiterature(p.Title, files, opt)
	if err != nil {
		return fmt.Errorf("업로드: %w (올라간 파일: %v)", err, uploaded)
	}
	log.Printf("업로드 → %s %v", doc, uploaded)

	list, err := addToList(doc, p.Time())
	if err != nil {
		return fmt.Errorf("목록(%s) 추가: %w", list, err)
	}
	log.Printf("목록 추가 → %s", list)
	return nil
}
