package wiki

import "testing"

func TestShortName(t *testing.T) {
	for in, want := range map[string]string{
		"제육햄_드라마_개재밌네_아카이브_184947.png":                      "제드개.png",
		"긴글_제목_아카이브_184950_part02.png":                      "긴제_part02.png",
		"치치_노숭이_쩨쩨비_이런_캐릭터___원래_돌판에_있던거임___아카이브_184941.png": "치노쩨이캐원돌있.png",
		"역시_얜_공주보단_공짜,비치가_어울림_아카이브_184944.png":              "역얜공공어.png",
		"아카이브_아카이브_1.png":                                   "아.png",
		"captures/그게_무슨_죄냐고_16_아카이브_184719_part01.png": "그무죄16_part01.png",
		"제목_16화_2_아카이브_1.png": "제162.png",
		"#태그_제목_#3_아카이브_1.png": "태제3.png",
		"_정답은_하나뿐이라서__20_[완]_아카이브_1.png": "정하20완.png",
		"[공지]_*별표*_제목_아카이브_2_part01.png": "공별제_part01.png",
		"[]_**_아카이브_3.png": "무제.png",
		"정이안과_학교_축제_(3)_아카이브_196104_part01.png": "정학축3_part01.png",
		"깨지지_않은_유리__-_프롤로그_아카이브_184979_part01.png": "깨않유프_part01.png",
		"그냥파일.png":                                          "그냥파일.png",
	} {
		if got := ShortName(in); got != want {
			t.Errorf("%s → %s, want %s", in, got, want)
		}
	}
}

func TestCleanTitle(t *testing.T) {
	for in, want := range map[string]string{
		"#2 그게 무슨 죄냐고":  "2 그게 무슨 죄냐고",
		"제목 # 중간":        "제목 중간",
		"퍼플이 꼽 진짜..":    "퍼플이 꼽 진짜..",
		"  ##앞뒤 공백## ": "앞뒤 공백",
	} {
		if got := CleanTitle(in); got != want {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
	}
}
