// analyzer는 도란도란:도란도란1 ~ 도란도란:도란도란100 문서에서
// "[[파일:" 로 시작하는 줄의 짤 이름을 모아 중복 없이 보여준다.
//
//	go run ./cmd/analyzer            (프로젝트 폴더에서 실행: .env, cookies.json 사용)
//	go run ./cmd/analyzer -from 1 -to 50
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"regexp"
	"sort"
	"strings"

	"github.com/joho/godotenv"

	"wikiedit/wiki"
)

// [[파일:이름.png]] 또는 [[파일:이름.png|width=100]] 에서 "이름.png"
var fileLink = regexp.MustCompile(`\[\[파일:\s*([^\]|]+)`)

func main() {
	from := flag.Int("from", 1, "시작 번호")
	to := flag.Int("to", 100, "끝 번호")
	flag.Parse()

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
	if os.Getenv("WIKI_API_TOKEN") == "" { // 토큰이 있으면 읽기만 하니 로그인 불필요
		if err := w.Login(os.Getenv("WIKI_EMAIL"), os.Getenv("WIKI_PW"), wiki.StdinPIN); err != nil {
			log.Fatal(err)
		}
	}

	set := map[string]struct{}{}
	for i := *from; i <= *to; i++ {
		doc := fmt.Sprintf("도란도란:도란도란%d", i)
		text, err := w.Read(doc)
		if err != nil {
			log.Printf("%s 읽기 실패: %v", doc, err)
			continue
		}
		if text == "" {
			log.Printf("%s: 문서 없음", doc)
			continue
		}
		n := 0
		for _, line := range strings.Split(text, "\n") {
			line = strings.TrimSpace(line)
			if !strings.HasPrefix(line, "[[파일:") {
				continue
			}
			for _, m := range fileLink.FindAllStringSubmatch(line, -1) {
				set[strings.TrimSpace(m[1])] = struct{}{}
				n++
			}
		}
		log.Printf("%s: 짤 %d개", doc, n)
	}

	names := make([]string, 0, len(set))
	for name := range set {
		names = append(names, name)
	}
	sort.Strings(names)

	fmt.Printf("\n도란도란%d ~ 도란도란%d 에 쓰인 짤: %d개 (중복 제거)\n", *from, *to, len(names))
	for _, name := range names {
		fmt.Println(name)
	}
}
