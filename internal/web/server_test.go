package web

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yuki-untitled/narou-cover/internal/narou"
	"github.com/yuki-untitled/narou-cover/internal/search"
)

const db = `---
0:
  id: 0
  author: 雲雀湯
  title: 転校先の清楚可憐な美少女が、昔男子と思って一緒に遊んだ幼馴染だった件【web版】
  file_title: n0000a 転校先【web版】
  sitename: 小説家になろう
1:
  id: 1
  author: 雲雀湯＠てんびん２０２６年アニメ化決定
  title: 転校先の清楚可憐な美少女が、昔男子と思って一緒に遊んだ幼馴染だった件【２０２６年アニメ化決定】
  file_title: n0000a 転校先【アニメ化】
  sitename: 小説家になろう
2:
  id: 2
  author: 理不尽な孫の手
  title: 無職転生　- 異世界行ったら本気だす -
  file_title: n9669bk 無職転生
  sitename: 小説家になろう
3:
  id: 3
  author: 理不尽な孫の手
  title: 古龍の昔話
  file_title: n1111a 古龍の昔話
  sitename: 小説家になろう
`

type fakeConv struct{ ids []int }

func (f *fakeConv) Convert(_ context.Context, ids ...int) error {
	f.ids = append(f.ids, ids...)
	return nil
}

func pngBytes(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(1, 1, color.RGBA{0, 0, 255, 255})
	var b bytes.Buffer
	png.Encode(&b, img)
	return b.Bytes()
}

type fakeProvider struct{ calls []string }

func (*fakeProvider) Name() string { return "fake" }
func (f *fakeProvider) Search(_ context.Context, title, author string) ([]search.Candidate, error) {
	f.calls = append(f.calls, title+"|"+author)
	if title == "無職転生" && author == "" {
		return []search.Candidate{{Source: "fake", Title: "無職転生 1", ISBN: "9784040000000", ImageURL: "https://covers.openlibrary.org/b/isbn/9784040000000-L.jpg"}}, nil
	}
	return nil, nil
}

func setup(t *testing.T) (*Server, *fakeConv, *fakeProvider, string) {
	t.Helper()
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, ".narou"), 0o755)
	os.WriteFile(filepath.Join(root, ".narou", "database.yaml"), []byte(db), 0o644)
	ns, err := narou.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range ns {
		os.MkdirAll(n.Dir, 0o755)
	}
	conv := &fakeConv{}
	prov := &fakeProvider{}
	s := New(root, conv, &search.Searcher{Providers: []search.Provider{prov}})
	s.Fetch = func(_ context.Context, raw string) (io.ReadCloser, string, error) {
		if !strings.HasPrefix(raw, "https://covers.openlibrary.org/") {
			return nil, "", errors.New("許可していない取得元です")
		}
		return io.NopCloser(bytes.NewReader(pngBytes(400, 600))), "image/png", nil
	}
	return s, conv, prov, root
}

func do(t *testing.T, h http.Handler, method, target string, form url.Values, origin string) *httptest.ResponseRecorder {
	t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req := httptest.NewRequest(method, target, body)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestListAndDuplicates(t *testing.T) {
	s, _, _, _ := setup(t)
	h := s.Handler()
	rec := do(t, h, "GET", "/", nil, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "古龍の昔話") {
		t.Fatalf("一覧が出ない: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(t, h, "GET", "/?filter=dup", nil, "")
	body := rec.Body.String()
	if !strings.Contains(body, "重複 2") || strings.Contains(body, "古龍の昔話") {
		t.Errorf("重複の絞り込みが違う:\n%s", body)
	}
}

func TestSearchFallsBackToMainTitle(t *testing.T) {
	s, _, prov, _ := setup(t)
	rec := do(t, s.Handler(), "GET", "/novels/2/candidates?title="+url.QueryEscape("無職転生 - 異世界行ったら本気だす -")+"&author="+url.QueryEscape("理不尽な孫の手"), nil, "")
	if !strings.Contains(rec.Body.String(), "無職転生 1") {
		t.Fatalf("副題を外した検索で見つかるはず: calls=%v\n%s", prov.calls, rec.Body.String())
	}
	if len(prov.calls) != 4 {
		t.Errorf("作者あり → 作者なし → 主題+作者 → 主題 の順に 4 回のはず: %v", prov.calls)
	}
	if !strings.Contains(rec.Body.String(), "/proxy?u=https%3A%2F%2Fcovers.openlibrary.org") {
		t.Error("画像はサーバー経由で出すはず")
	}
}

func TestSetCoverFromURLAndSibling(t *testing.T) {
	s, conv, _, _ := setup(t)
	h := s.Handler()
	rec := do(t, h, "POST", "/novels/2/cover", url.Values{"url": {"https://covers.openlibrary.org/b/isbn/9784040000000-L.jpg"}}, "")
	if !strings.Contains(rec.Body.String(), "変換を頼みました") {
		t.Fatalf("成功のはず: %s", rec.Body.String())
	}
	ns, _ := narou.Load(s.Root)
	if p := narou.CoverPath(ns[2]); filepath.Base(p) != "cover.jpg" {
		t.Errorf("cover.jpg が無い: %q", p)
	}
	// 番外編（古龍の昔話）に、本編（無職転生）の表紙を使う
	rec = do(t, h, "GET", "/novels/3", nil, "")
	if !strings.Contains(rec.Body.String(), `name="from" value="2"`) {
		t.Error("同じ作者の表紙が候補に出るはず")
	}
	rec = do(t, h, "POST", "/novels/3/cover", url.Values{"from": {"2"}}, "")
	if !strings.Contains(rec.Body.String(), "変換を頼みました") {
		t.Fatalf("成功のはず: %s", rec.Body.String())
	}
	if narou.CoverPath(ns[3]) == "" {
		t.Error("古龍の昔話に表紙が入っていない")
	}
	if len(conv.ids) != 2 || conv.ids[0] != 2 || conv.ids[1] != 3 {
		t.Errorf("変換を頼んだ ID が違う: %v", conv.ids)
	}
}

func TestSetCoverRejects(t *testing.T) {
	s, conv, _, _ := setup(t)
	h := s.Handler()
	// 許可していない取得元
	rec := do(t, h, "POST", "/novels/2/cover", url.Values{"url": {"http://10.0.0.1/secret"}}, "")
	if !strings.Contains(rec.Body.String(), "許可していない") {
		t.Errorf("断るはず: %s", rec.Body.String())
	}
	// 別のサイトからの書き込み
	rec = do(t, h, "POST", "/novels/2/cover", url.Values{"url": {"https://covers.openlibrary.org/x.jpg"}}, "https://evil.example")
	if rec.Code != http.StatusForbidden {
		t.Errorf("403 のはず: %d", rec.Code)
	}
	// 画像の指定なし
	rec = do(t, h, "POST", "/novels/2/cover", url.Values{}, "")
	if !strings.Contains(rec.Body.String(), "選ばれていません") {
		t.Errorf("断るはず: %s", rec.Body.String())
	}
	if len(conv.ids) != 0 {
		t.Errorf("失敗したときは変換を頼まないはず: %v", conv.ids)
	}
	// 存在しない小説
	if rec := do(t, h, "GET", "/novels/999", nil, ""); rec.Code != http.StatusNotFound {
		t.Errorf("404 のはず: %d", rec.Code)
	}
}

func TestFetchAllowed(t *testing.T) {
	for _, u := range []string{"http://covers.openlibrary.org/a.jpg", "https://example.com/a.jpg", "file:///etc/passwd", "https://127.0.0.1/a.jpg"} {
		if _, _, err := fetchAllowed(context.Background(), u); err == nil {
			t.Errorf("断るはず: %s", u)
		}
	}
}

func TestIsPublic(t *testing.T) {
	for _, s := range []string{"127.0.0.1", "10.0.0.251", "192.168.1.1", "172.20.0.2", "100.97.25.56", "169.254.169.254", "::1", "fd00::1", "::ffff:10.0.0.1", "0.0.0.0"} {
		if isPublic(netip.MustParseAddr(s)) {
			t.Errorf("%s は公開されていない先のはず", s)
		}
	}
	for _, s := range []string{"8.8.8.8", "133.130.1.1", "2001:4860:4860::8888"} {
		if !isPublic(netip.MustParseAddr(s)) {
			t.Errorf("%s は公開された先のはず", s)
		}
	}
}

func TestFetchPublicRejectsLocal(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write(pngBytes(300, 450))
	}))
	defer ts.Close()
	// 127.0.0.1 の画像サーバー: 中身は画像でも、つなぐ前に断るはず
	for _, u := range []string{ts.URL + "/a.png", "http://localhost:1/a.png", "file:///etc/passwd", "ftp://example.com/a.png", "not a url"} {
		if _, _, err := fetchPublic(context.Background(), u); err == nil {
			t.Errorf("断るはず: %s", u)
		}
	}
}

func TestSetCoverFromPastedURL(t *testing.T) {
	s, conv, _, _ := setup(t)
	var got string
	s.FetchPublic = func(_ context.Context, raw string) (io.ReadCloser, string, error) {
		got = raw
		return io.NopCloser(bytes.NewReader(pngBytes(500, 750))), "image/png", nil
	}
	rec := do(t, s.Handler(), "POST", "/novels/3/cover", url.Values{"image_url": {"  https://example.com/cover.png "}}, "")
	if !strings.Contains(rec.Body.String(), "変換を頼みました") {
		t.Fatalf("成功のはず: %s", rec.Body.String())
	}
	if got != "https://example.com/cover.png" {
		t.Errorf("前後の空白を取って取りに行くはず: %q", got)
	}
	if len(conv.ids) != 1 || conv.ids[0] != 3 {
		t.Errorf("変換を頼んだ ID が違う: %v", conv.ids)
	}
}

func TestHostAllowed(t *testing.T) {
	for _, h := range []string{"covers.openlibrary.org", "archive.org", "ia800505.us.archive.org", "cover.openbd.jp", "books.google.com"} {
		if !hostAllowed(h) {
			t.Errorf("許可するはず: %s", h)
		}
	}
	for _, h := range []string{"ndlsearch.ndl.go.jp", "archive.org.evil.example", "evilarchive.org", "openlibrary.org.example", "10.0.0.251", ""} {
		if hostAllowed(h) {
			t.Errorf("断るはず: %s", h)
		}
	}
}

func TestSettingsPage(t *testing.T) {
	s, _, prov, _ := setup(t)
	h := s.Handler()
	if rec := do(t, h, "GET", "/settings", nil, ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), "縦の上限") {
		t.Fatalf("設定の画面が出ない: %d", rec.Code)
	}
	rec := do(t, h, "POST", "/settings", url.Values{"limit": {"on"}, "max_height": {"1600"}}, "")
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("保存したら設定の画面に戻るはず: %d %s", rec.Code, rec.Body.String())
	}
	if got := s.Settings.Get(); got.MaxHeight != 1600 || got.NDL {
		t.Errorf("保存した値が違う（チェックの無い NDL は止めるはず）: %+v", got)
	}
	// 止めた検索先には問い合わせない（このテストの偽の検索先は NDL ではないので、呼ばれる）
	prov.calls = nil
	do(t, h, "GET", "/novels/2/candidates?title=x", nil, "")
	if len(prov.calls) == 0 {
		t.Error("NDL 以外の検索先は呼ばれるはず")
	}
	// 上限より大きい画像を縮めて保存する
	s.FetchPublic = func(_ context.Context, raw string) (io.ReadCloser, string, error) {
		return io.NopCloser(bytes.NewReader(pngBytes(1000, 2000))), "image/png", nil
	}
	rec = do(t, h, "POST", "/novels/3/cover", url.Values{"image_url": {"https://example.com/a.png"}}, "")
	if !strings.Contains(rec.Body.String(), "800×1600") {
		t.Errorf("縦 1600 に縮めて保存するはず: %s", rec.Body.String())
	}
	// 不正な値は断る
	rec = do(t, h, "POST", "/settings", url.Values{"limit": {"on"}, "max_height": {"50"}, "ndl": {"on"}}, "")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "200px 以上") {
		t.Errorf("小さすぎる上限は断るはず: %d", rec.Code)
	}
	if s.Settings.Get().MaxHeight != 1600 {
		t.Error("断ったときは前の設定のまま")
	}
	do(t, h, "POST", "/settings", url.Values{"limit": {"off"}, "max_height": {"1600"}, "ndl": {"on"}}, "")
	if got := s.Settings.Get(); got.MaxHeight != 0 || !got.NDL {
		t.Errorf("「縮めない」と NDL を戻せるはず: %+v", got)
	}
}
