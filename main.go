package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/joho/godotenv"

	"wikiedit/dcinside"
	"wikiedit/wiki"
)

func main() {
	since := flag.String("since", "", `이 시각 이후 글만 ("2026.11.01 17:00"). 비우면 지금부터`)
	dir := flag.String("dir", "captures", "캡처 저장 폴더")
	flag.Parse()

	minDate := time.Now().In(dcinside.KST).Truncate(time.Minute)
	if *since != "" {
		var err error
		if minDate, err = time.ParseInLocation(dcinside.DateLayout, *since, dcinside.KST); err != nil {
			log.Fatalf("since 형식 오류: %v", err)
		}
	}

	// 크롤러가 두 개 동시에 돌면 같은 글이 "제목"과 "제목(2026)"으로 두 번 올라가므로 막는다
	unlock, err := lockSingleInstance(".crawler.lock")
	if err != nil {
		log.Fatal(err)
	}
	defer unlock()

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

	// Ctrl+C: 폴링을 멈추고, 진행 중인 작업은 취소한 뒤 정리되면 종료
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	sources := literatureSources(w)
	var (
		mu   sync.Mutex
		seen = map[string]bool{}
		wg   sync.WaitGroup
		sem  = make(chan struct{}, 3) // 동시에 띄울 크롬 최대 3개
		// 업로드 순서 사슬: 캡처는 동시에 하지만, 위키 업로드는 발견한 순서(오래된 글부터)대로
		// 하나씩 한다. 글마다 앞 글의 done 채널이 닫힐 때까지 기다렸다가 올리고, 끝나면 자기 것을 닫는다.
		// 한 번에 하나씩만 올리므로 파일명이 겹칠 일도 없다. poll에서만 바꾼다.
		lastDone = closedChan()
	)

	// process는 글 하나를 캡처하고, prev(앞 글의 업로드)가 끝나길 기다렸다가 위키에 올린 뒤 done을 닫는다.
	process := func(src source, p dcinside.Post, prev <-chan struct{}, done chan<- struct{}) {
		defer wg.Done()
		defer close(done)

		// 1. 캡처. 사이트가 불안정할 때가 있어서 실패하면 10초, 30초, 1분, 2분 뒤에 다시 시도
		//    (최대 5번). 그래도 안 되면 포기하고, 나중에 cmd/upload로 직접 올린다.
		backoff := []time.Duration{10 * time.Second, 30 * time.Second, time.Minute, 2 * time.Minute}
		var files []string
		var err error
		for try := 0; ; try++ {
			sem <- struct{}{}
			cctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
			files, err = src.client.Capture(cctx, p.ID, filepath.Join(*dir, src.client.Gallery))
			cancel()
			<-sem
			if err == nil || ctx.Err() != nil || try == len(backoff) {
				break
			}
			log.Printf("캡처 실패 #%d %s (%d/%d): %v → %v 뒤 재시도", p.ID, p.Title, try+1, len(backoff)+1, err, backoff[try])
			select {
			case <-ctx.Done():
			case <-time.After(backoff[try]):
			}
		}
		<-prev // 앞 글의 업로드가 끝날 때까지 대기 (순서 유지)
		if err != nil {
			log.Printf("[%s] 캡처 포기 #%d %s: %v (go run ./cmd/upload -gall %s -id %d 로 직접 올릴 수 있음)", src.name, p.ID, p.Title, err, src.client.Gallery, p.ID)
			// 문서는 못 만들어도 목록에는 제목을 올려둔다 (나중에 cmd/upload로 같은 이름의 문서를 만들면 링크가 살아남)
			doc := src.opts(p).Prefix + wiki.CleanTitle(p.Title)
			list, lerr := src.addToList(doc, p.Time())
			if lerr != nil {
				log.Printf("목록(%s) 추가 실패 #%d: %v", list, p.ID, lerr)
			} else {
				log.Printf("목록 추가 #%d → %s (문서 없이 제목만)", p.ID, list)
			}
			return
		}
		log.Printf("저장 #%d %s → %v", p.ID, p.Title, files)

		// 2. 위키 업로드 (중복 업로드를 막기 위해 실패해도 재시도하지 않음)
		doc, uploaded, err := w.UploadLiterature(p.Title, files, src.opts(p))
		if err == nil {
			// 3. 월별 목록에 추가
			var list string
			if list, err = src.addToList(doc, p.Time()); err != nil {
				err = fmt.Errorf("목록(%s) 추가 실패: %w", list, err)
			} else {
				log.Printf("목록 추가 #%d → %s", p.ID, list)
			}
		}
		switch {
		case errors.Is(err, wiki.ErrExists):
			log.Printf("건너뜀 #%d: 위키에 이미 있음 (%v)", p.ID, err)
		case err != nil:
			log.Printf("업로드 실패 #%d %s: %v (올라간 파일: %v)", p.ID, p.Title, err, uploaded)
		default:
			log.Printf("업로드 #%d → %s %v", p.ID, doc, uploaded)
		}
	}

	// 소스별로 어디까지 확인했는지. 매번 minDate부터 다시 읽으면
	// 시간이 지날수록 읽을 페이지가 늘어나(전체 탭은 금방 10페이지 넘음) 시간 초과가 난다.
	// 그래서 마지막으로 본 가장 새 글 시각 - 5분부터만 읽는다 (중복은 seen이 거른다).
	cursors := map[string]time.Time{}

	poll := func(src source) {
		from, ok := cursors[src.name]
		if !ok {
			from = minDate
		}
		// 첫 조회(-since가 오래전이면 페이지가 많음)는 넉넉하게, 이후는 짧게
		timeout := 30 * time.Second
		if !ok {
			timeout = 5 * time.Minute
		}
		pctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		posts, err := src.client.Since(pctx, src.head, from)
		if err != nil {
			log.Printf("[%s] 목록 조회 실패: %v", src.name, err)
			return
		}
		next := from
		for _, p := range posts {
			if t := p.Time().Add(-5 * time.Minute); t.After(next) {
				next = t
			}
		}
		cursors[src.name] = next

		slices.Reverse(posts) // 오래된 글부터
		for _, p := range posts {
			if src.match != nil && !src.match(p) {
				continue
			}
			mu.Lock()
			key := src.client.ViewURL(p.ID)
			isNew := !seen[key]
			seen[key] = true
			mu.Unlock()
			if isNew {
				log.Printf("[%s] 새 글 #%d [%s] %s (%s)", src.name, p.ID, p.Tab, p.Title, p.Date)
				done := make(chan struct{})
				wg.Add(1)
				go process(src, p, lastDone, done)
				lastDone = done
			}
		}
	}

	names := []string{}
	for _, src := range sources {
		names = append(names, src.name)
	}
	log.Printf("%s 이후 글 폴링 시작 (수집: %v, 10초 간격)", minDate.Format(dcinside.DateLayout), names)
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		for _, src := range sources {
			poll(src)
		}
		select {
		case <-ctx.Done():
			log.Println("종료 중… 진행 중인 작업 정리")
			wg.Wait()
			return
		case <-ticker.C:
		}
	}
}

// source는 감시할 목록 하나와, 그 글을 위키에 올리는 방식이다.
type source struct {
	name   string
	client *dcinside.Client
	head   int                      // 말머리 (dcinside.HeadLit 등)
	match  func(dcinside.Post) bool // nil이면 말머리의 모든 글
	opts   func(dcinside.Post) wiki.LiteratureOptions
	// 월별/연도별 목록에 추가 (목록 문서 이름 반환)
	addToList func(doc string, t time.Time, summary ...string) (string, error)
}

// litPlusKeywords 중 하나라도 제목에 들어가면 문학플로 가져온다.
var litPlusKeywords = []string{"문학", "작가", "봉투", "13층"}

func containsAny(s string, words []string) bool {
	for _, w := range words {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

func closedChan() chan struct{} {
	c := make(chan struct{})
	close(c)
	return c
}

// literatureSources는 두 갤러리의 문학탭을 같은 위키 목록으로 수집한다.
func literatureSources(w *wiki.Client) []source {
	return []source{
		{
			name:   "칭찬 문학",
			client: dcinside.New(dcinside.BaseURL, dcinside.Gallery, true),
			head:   dcinside.HeadLit,
			opts: func(p dcinside.Post) wiki.LiteratureOptions {
				return wiki.LiteratureOptions{
					Category: fmt.Sprintf("칭갤문학/%d년", p.Time().Year()),
					Date:     p.Time(),
				}
			},
			addToList: w.AddToLiteratureList, // 칭갤문학/2026년/11월
		},
		{
			name:   "비극사 문학",
			client: dcinside.New(dcinside.BaseURL, dcinside.DetripGallery, true),
			head:   dcinside.DetripHeadLit,
			opts: func(p dcinside.Post) wiki.LiteratureOptions {
				return wiki.LiteratureOptions{
					Category: fmt.Sprintf("칭갤문학/%d년", p.Time().Year()),
					Date:     p.Time(),
				}
			},
			addToList: w.AddToLiteratureList,
		},
		// 문학플 수집: 지금은 꺼둠. 다시 켜려면 아래 블록의 주석을 해제
		// {
		// 	name: "문학플",
		// 	client: dcinside.New(dcinside.BaseURL, dcinside.Gallery, true),
		// 	head: dcinside.HeadAll,
		// 	match: func(p dcinside.Post) bool {
		// 		return p.Tab != "문학" && containsAny(p.Title, litPlusKeywords)
		// 	},
		// 	opts: func(p dcinside.Post) wiki.LiteratureOptions {
		// 		return wiki.LiteratureOptions{
		// 			Category:     "문학플",
		// 			FileCategory: "문학플",
		// 			Date:         p.Time(),
		// 		}
		// 	},
		// 	addToList: w.AddToLitPlusList, // 문학플/2026년
		// },
	}
}
