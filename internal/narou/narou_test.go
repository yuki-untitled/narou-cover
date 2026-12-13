package narou

import (
	"bufio"
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

// Ruby の YAML.dump が書く形（キーは整数、時刻はタイムスタンプ、値の無い項目あり）
const databaseYAML = `---
0:
  id: 0
  author: 日向夏
  title: 薬屋のひとりごと
  file_title: n9636x 薬屋のひとりごと
  toc_url: https://ncode.syosetu.com/n9636x/
  sitename: 小説家になろう
  novel_type: 1
  end: false
  last_update: 2026-11-29 04:00:12.345678901 +09:00
  new_arrivals_date: 2026-11-29 04:00:12.345678901 +09:00
  use_subdirectory: false
  length:
  suspend: false
  tags:
  - end
5:
  id: 5
  author: しめさば
  title: ひげを剃る。そして女子高生を拾う。
  file_title: 1177354054882154317 ひげを剃る。そして女子高生を拾う。
  toc_url: https://kakuyomu.jp/works/1177354054882154317
  sitename: カクヨム
  use_subdirectory: true
12:
  id: 12
  author: 古い形
  title: file_title の無い古いデータ
  sitename: ハーメルン
13:
  id: 13
  title: 悪いデータ
  file_title: ../../etc
  sitename: ..
`

func setupRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, ".narou"), 0o755)
	if err := os.WriteFile(filepath.Join(root, ".narou", "database.yaml"), []byte(databaseYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestLoad(t *testing.T) {
	root := setupRoot(t)
	ns, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(ns) != 3 {
		t.Fatalf("3 件のはず（保存フォルダの外を指すものは外す）: %d 件 %+v", len(ns), ns)
	}
	archive := filepath.Join(root, ArchiveDirName)
	want := map[int]string{
		0:  filepath.Join(archive, "小説家になろう", "n9636x 薬屋のひとりごと"),
		5:  filepath.Join(archive, "カクヨム", "11", "1177354054882154317 ひげを剃る。そして女子高生を拾う。"),
		12: filepath.Join(archive, "ハーメルン", "file_title の無い古いデータ"),
	}
	for _, n := range ns {
		if n.Dir != want[n.ID] {
			t.Errorf("ID %d のフォルダ\n got  %s\n want %s", n.ID, n.Dir, want[n.ID])
		}
	}
	if ns[0].Title != "薬屋のひとりごと" || ns[0].Author != "日向夏" || ns[0].TocURL == "" {
		t.Errorf("項目が読めていない: %+v", ns[0])
	}
}

func TestSubdirName(t *testing.T) {
	cases := map[string]string{
		"n9636x 薬屋":        "96",
		"1177354054882154": "11",
		"薬屋のひとりごと":         "薬屋",
	}
	for in, want := range cases {
		if got := subdirName(in); got != want {
			t.Errorf("subdirName(%q) = %q, want %q", in, got, want)
		}
	}
}

func testImage() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 300, 450))
	for x := 0; x < 300; x++ {
		img.Set(x, 10, color.RGBA{255, 0, 0, 255})
	}
	var b bytes.Buffer
	jpeg.Encode(&b, img, nil)
	return b.Bytes()
}

func TestSaveCover(t *testing.T) {
	root := setupRoot(t)
	ns, _ := Load(root)
	n := ns[0]
	if err := SaveCover(n, testImage()); err == nil {
		t.Fatal("フォルダが無いときは失敗するはず")
	}
	os.MkdirAll(n.Dir, 0o755)
	os.WriteFile(filepath.Join(n.Dir, "cover.png"), []byte("old"), 0o644)
	if CoverPath(n) != filepath.Join(n.Dir, "cover.png") {
		t.Fatal("cover.png を見つけるはず")
	}
	if err := SaveCover(n, testImage()); err != nil {
		t.Fatal(err)
	}
	if CoverPath(n) != filepath.Join(n.Dir, "cover.jpg") {
		t.Error("cover.jpg になっていない")
	}
	if _, err := os.Stat(filepath.Join(n.Dir, "cover.png")); !os.IsNotExist(err) {
		t.Error("古い cover.png が残っている")
	}
	entries, _ := os.ReadDir(n.Dir)
	if len(entries) != 1 {
		t.Errorf("一時ファイルが残っている: %v", entries)
	}
	f, _ := os.Open(filepath.Join(n.Dir, "cover.jpg"))
	defer f.Close()
	cfg, format, err := image.DecodeConfig(f)
	if err != nil || format != "jpeg" || cfg.Width != 300 || cfg.Height != 450 {
		t.Errorf("JPEG として読めない: %v %s %+v", err, format, cfg)
	}
}

func TestConvert(t *testing.T) {
	var got url.Values
	var referer string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/convert" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		b, _ := io.ReadAll(r.Body)
		got, _ = url.ParseQuery(string(b))
		referer = r.Header.Get("Referer")
	}))
	defer ts.Close()
	c := NewClient(ts.URL + "/")
	if err := c.Convert(context.Background(), 0, 12); err != nil {
		t.Fatal(err)
	}
	if ids := got["ids[]"]; len(ids) != 2 || ids[0] != "0" || ids[1] != "12" {
		t.Errorf("ids[] が違う: %v", got)
	}
	if referer != ts.URL+"/" {
		t.Errorf("Referer が narou 自身になっていない: %q", referer)
	}

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "Forbidden", http.StatusForbidden)
	}))
	defer bad.Close()
	if err := NewClient(bad.URL).Convert(context.Background(), 0); err == nil {
		t.Error("403 のときは失敗を返すはず")
	}
}

// narou の「同時実行」がオンのとき、/api/convert は「HTTP/1.1 0」を返す。成功として扱う
func TestConvertStatusZero(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		bufio.NewReader(conn).ReadString('\n')
		conn.Write([]byte("HTTP/1.1 0 \r\nContent-Length: 0\r\nConnection: close\r\n\r\n"))
	}()
	if err := NewClient("http://"+ln.Addr().String()).Convert(context.Background(), 1); err != nil {
		t.Errorf("ステータス 0 は成功として扱うはず: %v", err)
	}
}
