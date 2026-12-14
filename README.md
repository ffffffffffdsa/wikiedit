# wikiedit

디시인사이드 칭찬 갤러리(`compliment`, 말머리 60)와 비극사 갤러리(`detrip`, 말머리 20)의 문학 탭을 10초마다 확인해서, 새 글이 올라오면 캡처한 뒤 위키에 문서로 올리고 월별 목록(`칭갤문학/2026년/11월` 등)에 추가하는 크롤러입니다.

캡처는 폭 849px, 한 장당 최대 높이 30,000px로 저장합니다. 브라우저에서는 최대 15,000px씩 캡처한 뒤 이어 붙이며, 더 긴 글은 여러 장으로 나눕니다. 높이 제한은 `dcinside/capture.go`의 `PartHeight`에서 조정할 수 있습니다.

본문 이미지는 정상 로딩과 디코딩을 확인하고, GIF·영상형 움짤은 준비된 프레임을 정지 이미지로 고정해 캡처합니다. 미디어 준비에 실패하거나 30초를 넘기면 빈칸을 저장하지 않고 캡처 실패로 처리하며, 크롤러의 기존 재시도 절차를 따릅니다.

## 준비

- Go 1.27 이상
- Chrome (캡처할 때 headless로 띄웁니다)
- curl (연결 초기화 등 HTTP 통신 오류가 나면 목록·글 조회에 대신 사용합니다)
- 프로젝트 폴더에 `.env` 파일

```
WIKI_URL=위키 주소 (https://...)
WIKI_EMAIL=위키 계정 이메일
WIKI_PW=위키 비밀번호
WIKI_API_TOKEN=API 토큰 (없어도 됩니다)
```

처음 로그인할 때 이메일 PIN을 물어보면 메일함에서 읽은 뒤 터미널에 입력하세요. 로그인 세션은 `cookies.json`에 저장되어 다음 실행부터 다시 씁니다.

## 실행

프로젝트 폴더에서 실행합니다.

```sh
go run .                              # 지금 이후에 올라오는 글만
go run . -since "2026.11.01 17:00"    # 이 시각 이후 글부터
go run . -dir captures                # 캡처 저장 폴더 (갤러리별 captures/compliment, captures/detrip)
```

- `Ctrl+C`를 누르면 진행 중인 작업을 마무리한 뒤 종료합니다.
- 크롤러는 한 번에 하나만 실행됩니다. 이미 실행 중이면 `.crawler.lock`에 적힌 PID와 함께 에러가 나니, 그 프로세스를 먼저 끄세요.

## 따로 올리기

캡처에 실패한 글은 로그에 `캡처 포기 #글번호`로 남습니다. 이런 글은 직접 올릴 수 있습니다.

```sh
go run ./cmd/upload -id 196104
go run ./cmd/upload -gall detrip -id 글번호  # 비극사 글
go run ./cmd/upload -id 196104,196105    # 여러 개
go run ./cmd/upload -id 196104 -plus     # 문학플로 올리기
```

목록이나 캡처만 따로 확인할 때는 `cmd/dclist`를 씁니다.

```sh
go run ./cmd/dclist                            # 칭찬 문학 탭 1페이지 목록
go run ./cmd/dclist -gall detrip -head 20       # 비극사 문학 탭 1페이지 목록
go run ./cmd/dclist -since "2026.12.01 00:00"  # 이 시각 이후 글 전부
go run ./cmd/dclist -capture 236533            # 글 하나 캡처 (captures/에 저장)
```

## 문학플 수집

전체 탭에서 제목에 `문학`, `작가`, `봉투`, `13층` 중 하나가 들어간 글을 문학플로 가져오는 기능입니다. 지금은 꺼져 있습니다. 다시 켜려면 `main.go`의 `sources`에서 `문학플` 블록의 주석을 해제하세요.
