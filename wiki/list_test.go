package wiki

import (
	"testing"
	"time"
)

func TestInsertListEntry(t *testing.T) {
	base := "[[분류:목록]]\n[목차]\n=== 1일 일 ===\n * [[가]]\n * [[나]]\n=== 3일 화 ===\n * [[다]]\n"

	cases := []struct {
		name, text string
		day        int
		wd, doc    string
		want       string
		changed    bool
	}{
		{"기존 칸 끝", base, 1, "일", "새글",
			"[[분류:목록]]\n[목차]\n=== 1일 일 ===\n * [[가]]\n * [[나]]\n * [[새글]]\n=== 3일 화 ===\n * [[다]]\n", true},
		{"마지막 칸 끝", base, 3, "화", "새글",
			"[[분류:목록]]\n[목차]\n=== 1일 일 ===\n * [[가]]\n * [[나]]\n=== 3일 화 ===\n * [[다]]\n * [[새글]]\n", true},
		{"사이에 새 칸", base, 2, "월", "새글",
			"[[분류:목록]]\n[목차]\n=== 1일 일 ===\n * [[가]]\n * [[나]]\n=== 2일 월 ===\n * [[새글]]\n=== 3일 화 ===\n * [[다]]\n", true},
		{"맨 끝에 새 칸", base, 4, "수", "새글",
			"[[분류:목록]]\n[목차]\n=== 1일 일 ===\n * [[가]]\n * [[나]]\n=== 3일 화 ===\n * [[다]]\n=== 4일 수 ===\n * [[새글]]\n", true},
		{"새 문서", "", 1, "일", "새글",
			"[[분류:목록]]\n[목차]\n=== 1일 일 ===\n * [[새글]]\n", true},
		{"이미 있음", base, 1, "일", "나", base, false},
		{"삭제 표시 줄도 중복", "=== 1일 일 ===\n * [[가]] - 삭제\n", 1, "일", "가", "=== 1일 일 ===\n * [[가]] - 삭제\n", false},
	}
	for _, c := range cases {
		got, ch := InsertListEntry(c.text, c.day, c.wd, c.doc)
		if got != c.want || ch != c.changed {
			t.Errorf("%s:\n got %q (%v)\nwant %q (%v)", c.name, got, ch, c.want, c.changed)
		}
	}
}

func TestListDocName(t *testing.T) {
	tm := time.Date(2026, 11, 1, 16, 13, 0, 0, kst)
	if got := ListDocName(tm); got != "칭갤문학/2026년/11월" {
		t.Fatal(got)
	}
	if weekdays[tm.Weekday()] != "일" {
		t.Fatal(weekdays[tm.Weekday()])
	}
}

func TestInsertMonthEntry(t *testing.T) {
	base := "[[분류:목록]]\n * 상위 항목 : [[문학플]]\n[목차]\n== 1월 ==\n * 1.2 [[가]] - 일반\n== 3월 ==\n * 3.1 [[다]]\n"
	cases := []struct {
		name, text  string
		month, day  int
		doc, want   string
		wantChanged bool
	}{
		{"기존 월 끝", base, 1, 5, "새글",
			"[[분류:목록]]\n * 상위 항목 : [[문학플]]\n[목차]\n== 1월 ==\n * 1.2 [[가]] - 일반\n * 1.5 [[새글]]\n== 3월 ==\n * 3.1 [[다]]\n", true},
		{"사이에 새 월", base, 2, 14, "새글",
			"[[분류:목록]]\n * 상위 항목 : [[문학플]]\n[목차]\n== 1월 ==\n * 1.2 [[가]] - 일반\n== 2월 ==\n * 2.14 [[새글]]\n== 3월 ==\n * 3.1 [[다]]\n", true},
		{"맨 끝에 새 월", base, 11, 5, "새글",
			"[[분류:목록]]\n * 상위 항목 : [[문학플]]\n[목차]\n== 1월 ==\n * 1.2 [[가]] - 일반\n== 3월 ==\n * 3.1 [[다]]\n== 11월 ==\n * 11.5 [[새글]]\n", true},
		{"새 문서", "", 11, 5, "새글",
			"[[분류:목록]]\n * 상위 항목 : [[문학플]]\n[목차]\n== 11월 ==\n * 11.5 [[새글]]\n", true},
		{"이미 있음", base, 1, 2, "가", base, false},
	}
	for _, c := range cases {
		got, ch := InsertMonthEntry(c.text, c.month, c.day, c.doc)
		if got != c.want || ch != c.wantChanged {
			t.Errorf("%s:\n got %q (%v)\nwant %q (%v)", c.name, got, ch, c.want, c.wantChanged)
		}
	}
}
