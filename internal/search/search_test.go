package search

import (
	"os"
	"testing"
)

func TestCleanTitle(t *testing.T) {
	cases := map[string]string{
		"家事代行のアルバイトを始めたら学園一の美少女の家族に気に入られちゃいました。【書籍化＆コミカライズ】": "家事代行のアルバイトを始めたら学園一の美少女の家族に気に入られちゃいました。",
		"転生王女と天才令嬢の魔法革命【Web版】":                                    "転生王女と天才令嬢の魔法革命",
		"異世界迷宮の最深部を目指そう 《外伝》":                                     "異世界迷宮の最深部を目指そう",
		"シャングリラ・フロンティア_クソゲーハンター、神ゲーに挑まんとす_":                       "シャングリラ・フロンティア クソゲーハンター、神ゲーに挑まんとす",
		"Ｒｅ：ゼロから始める異世界生活":                                         "Re:ゼロから始める異世界生活",
		"サンタクロースの正体　（2014年・無職転生クリスマス短編）":                          "サンタクロースの正体",
		"月の白さを知りてまどろむ【コミカライズ2巻発売中】":                               "月の白さを知りてまどろむ",
		"【9／13GA文庫発売】死亡エンドを回避したギャルゲーのヒロインたちが俺の【日記帳】を読んで秘密を知ったらしい": "死亡エンドを回避したギャルゲーのヒロインたちが俺の日記帳を読んで秘密を知ったらしい",
	}
	for in, want := range cases {
		if got := CleanTitle(in); got != want {
			t.Errorf("CleanTitle(%q)\n got  %q\n want %q", in, got, want)
		}
	}
}

func TestMainTitle(t *testing.T) {
	cases := map[string]string{
		"無職転生　- 異世界行ったら本気だす -": "無職転生",
		"オーク英雄物語　～忖度列伝～":       "オーク英雄物語",
		"ログ・ホライズン":             "ログ・ホライズン",
		"Ｒｅ：ゼロから始める異世界生活":      "Re:ゼロから始める異世界生活",
		"設定鍵インベントリア：シャンフロの諸々":  "設定鍵インベントリア",
	}
	for in, want := range cases {
		if got := MainTitle(in); got != want {
			t.Errorf("MainTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCleanAuthor(t *testing.T) {
	cases := map[string]string{
		"枩葉松@書籍発売中":           "枩葉松",
		"雲雀湯＠てんびん２０２６年アニメ化決定": "雲雀湯",
		"鼠色猫／長月達平":            "長月達平",
		"addict@書籍化！":         "addict",
		"月夜　涙（るい）":            "月夜 涙",
		"日向夏":                 "日向夏",
	}
	for in, want := range cases {
		if got := CleanAuthor(in); got != want {
			t.Errorf("CleanAuthor(%q) = %q, want %q", in, got, want)
		}
	}
}

// 作者の名前の変更や、タイトルの宣伝の書き換えで、別のファイルになった同じ作品を見分ける
func TestKeySameWork(t *testing.T) {
	same := []string{
		"転校先の清楚可憐な美少女が、昔男子と思って一緒に遊んだ幼馴染だった件【web版】",
		"転校先の清楚可憐な美少女が、昔男子と思って一緒に遊んだ幼馴染だった件【２０２６年アニメ化決定】",
	}
	if Key(same[0]) != Key(same[1]) {
		t.Errorf("同じ作品のはず: %q != %q", Key(same[0]), Key(same[1]))
	}
	if Key("ログ・ホライズン") == Key("ログ・ホライズン　資料集") {
		t.Error("別の作品のはず")
	}
}

func TestParseNDL(t *testing.T) {
	body, err := os.ReadFile("testdata/ndl_kusuriya.xml")
	if err != nil {
		t.Fatal(err)
	}
	cs, err := parseNDL(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) == 0 {
		t.Fatal("候補がありません")
	}
	found := false
	for _, c := range cs {
		if len(c.ISBN) != 13 || c.ImageURL != "" {
			t.Errorf("ISBN がおかしいか、終了した書影 API の URL が入っている: %+v", c)
		}
		if c.ISBN == "9784072981986" {
			found = true
			if c.Title != "薬屋のひとりごと" || c.Publisher != "主婦の友社" {
				t.Errorf("書誌が違う: %+v", c)
			}
		}
	}
	if !found {
		t.Error("主婦の友社の『薬屋のひとりごと』（978-4-07-298198-6）が見つかりません")
	}
}

func TestRank(t *testing.T) {
	cs := []Candidate{
		{Title: "薬屋のひとりごと外伝小蘭回想録"},
		{Title: "薬屋のひとりごと 10"},
		{Title: "合本版 薬屋のひとりごと 1~4巻"},
		{Title: "薬屋のひとりごと 2"},
		{Title: "薬屋のひとりごと"},
	}
	Rank(cs, "薬屋のひとりごと")
	want := []string{"薬屋のひとりごと", "薬屋のひとりごと 2", "薬屋のひとりごと 10", "薬屋のひとりごと外伝小蘭回想録", "合本版 薬屋のひとりごと 1~4巻"}
	for i, c := range cs {
		if c.Title != want[i] {
			t.Errorf("%d 番目: got %q want %q", i, c.Title, want[i])
		}
	}
}

func TestParseOpenBD(t *testing.T) {
	// 実際の応答（ライトノベル 4 冊。書影は空）と、無い ISBN の null
	body, err := os.ReadFile("testdata/openbd_empty_covers.json")
	if err != nil {
		t.Fatal(err)
	}
	covers, err := parseOpenBD(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(covers) != 0 {
		t.Errorf("書影は空のはず: %v", covers)
	}
	covers, err = parseOpenBD([]byte(`[{"summary":{"isbn":"9784000000001","cover":"https://cover.openbd.jp/9784000000001.jpg"}},null,{"summary":{"isbn":"9784000000002","cover":"http://example.com/x.jpg"}}]`))
	if err != nil {
		t.Fatal(err)
	}
	if len(covers) != 1 || covers["9784000000001"] != "https://cover.openbd.jp/9784000000001.jpg" {
		t.Errorf("https の書影だけを取るはず: %v", covers)
	}
}

func TestGoogleImage(t *testing.T) {
	in := "http://books.google.com/books/content?id=TT3EEAAAQBAJ&printsec=frontcover&img=1&zoom=1&edge=curl&source=gbs_api"
	got := googleImage(in, "w1600-h2400")
	want := "https://books.google.com/books/content?fife=w1600-h2400&id=TT3EEAAAQBAJ&img=1&printsec=frontcover&source=gbs_api"
	if got != want {
		t.Errorf("\n got  %s\n want %s", got, want)
	}
}
