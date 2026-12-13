// Package web は、表紙を選ぶ画面と、その操作を受ける。
package web

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/yuki-untitled/narou-cover/internal/imgutil"
	"github.com/yuki-untitled/narou-cover/internal/narou"
	"github.com/yuki-untitled/narou-cover/internal/search"
	"github.com/yuki-untitled/narou-cover/internal/settings"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

// Converter は、小説を変換し直す（テストでは偽物に差し替える）。
type Converter interface {
	Convert(ctx context.Context, ids ...int) error
}

type Server struct {
	Root      string // narou.rb の作業フォルダ
	Converter Converter
	Searcher  *search.Searcher
	// Fetch は、許可した取得元から画像を取ってくる（テストでは差し替える）。
	Fetch func(ctx context.Context, rawURL string) (io.ReadCloser, string, error)
	// FetchPublic は、貼り付けられた URL から画像を取ってくる（インターネット上の先だけ）。
	FetchPublic func(ctx context.Context, rawURL string) (io.ReadCloser, string, error)
	// Settings は、画面で変えられる設定（表紙の縦の上限など）。
	Settings *settings.Store

	tmpl *template.Template
}

func New(root string, conv Converter, s *search.Searcher) *Server {
	srv := &Server{Root: root, Converter: conv, Searcher: s, Fetch: fetchAllowed, FetchPublic: fetchPublic}
	srv.Settings, _ = settings.Open("", settings.Settings{NDL: true}) // main で、ファイルに保存するものに差し替える
	// 国立国会図書館サーチは、画面の設定で止められる
	s.Skip = func(p search.Provider) bool {
		_, isNDL := p.(search.NDL)
		return isNDL && !srv.Settings.Get().NDL
	}
	srv.tmpl = template.Must(template.New("").Funcs(template.FuncMap{
		"proxy": func(u string) string { return "/proxy?u=" + url.QueryEscape(u) },
	}).ParseFS(templateFS, "templates/*.html"))
	return srv
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	static, _ := fs.Sub(staticFS, "static")
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))
	mux.HandleFunc("GET /{$}", s.list)
	mux.HandleFunc("GET /cover/{id}", s.cover)
	mux.HandleFunc("GET /novels/{id}", s.detail)
	mux.HandleFunc("GET /novels/{id}/candidates", s.candidates)
	mux.HandleFunc("POST /novels/{id}/cover", s.setCover)
	mux.HandleFunc("GET /proxy", s.proxy)
	mux.HandleFunc("GET /settings", s.settingsPage)
	mux.HandleFunc("POST /settings", s.saveSettings)
	return sameOrigin(mux)
}

// sameOrigin は、別のサイトのページから送られた書き込みの要求を断る（CSRF 対策）。
func sameOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if o := r.Header.Get("Origin"); o != "" {
				u, err := url.Parse(o)
				if err != nil || u.Host != r.Host {
					http.Error(w, "別のサイトからの要求は受け付けません", http.StatusForbidden)
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

// --- データ ---------------------------------------------------------------

type item struct {
	narou.Novel
	HasCover bool
	DupCount int // 同じ作品と見られるものの数（自分を含む）。1 なら重複なし
	Version  int64
}

func (s *Server) load() ([]item, error) {
	novels, err := narou.Load(s.Root)
	if err != nil {
		return nil, err
	}
	count := map[string]int{}
	for _, n := range novels {
		count[search.Key(n.Title)]++
	}
	items := make([]item, len(novels))
	for i, n := range novels {
		it := item{Novel: n, DupCount: count[search.Key(n.Title)]}
		if p := narou.CoverPath(n); p != "" {
			it.HasCover = true
			if st, err := os.Stat(p); err == nil {
				it.Version = st.ModTime().Unix()
			}
		}
		items[i] = it
	}
	return items, nil
}

func (s *Server) find(r *http.Request) (item, []item, error) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		return item{}, nil, errNotFound
	}
	items, err := s.load()
	if err != nil {
		return item{}, nil, err
	}
	for _, it := range items {
		if it.ID == id {
			return it, items, nil
		}
	}
	return item{}, nil, errNotFound
}

var errNotFound = errors.New("小説が見つかりません")

func (s *Server) fail(w http.ResponseWriter, err error) {
	code := http.StatusInternalServerError
	if errors.Is(err, errNotFound) {
		code = http.StatusNotFound
	}
	log.Printf("error: %v", err)
	http.Error(w, err.Error(), code)
}

func (s *Server) render(w http.ResponseWriter, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := s.tmpl.ExecuteTemplate(w, name, data); err != nil {
		log.Printf("template %s: %v", name, err)
	}
}

// --- 画面 ---------------------------------------------------------------

func (s *Server) list(w http.ResponseWriter, r *http.Request) {
	items, err := s.load()
	if err != nil {
		s.fail(w, err)
		return
	}
	filter := r.URL.Query().Get("filter")
	if filter == "" {
		filter = "nocover"
	}
	var shown []item
	var total, covered, dups int
	for _, it := range items {
		total++
		if it.HasCover {
			covered++
		}
		if it.DupCount > 1 {
			dups++
		}
		switch {
		case filter == "nocover" && it.HasCover,
			filter == "cover" && !it.HasCover,
			filter == "dup" && it.DupCount == 1:
			continue
		}
		shown = append(shown, it)
	}
	if filter == "dup" {
		sort.SliceStable(shown, func(a, b int) bool {
			return search.Key(shown[a].Title) < search.Key(shown[b].Title)
		})
	}
	s.render(w, "list.html", map[string]any{
		"Items": shown, "Filter": filter,
		"Total": total, "Covered": covered, "NoCover": total - covered, "Dups": dups,
	})
}

func (s *Server) cover(w http.ResponseWriter, r *http.Request) {
	it, _, err := s.find(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	p := narou.CoverPath(it.Novel)
	if p == "" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFile(w, r, p)
}

func (s *Server) detail(w http.ResponseWriter, r *http.Request) {
	it, items, err := s.find(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	// 同じ作者の、表紙がある小説（番外編に本編の表紙を使うため）
	author := search.CleanAuthor(it.Author)
	var siblings []item
	for _, o := range items {
		if o.ID != it.ID && o.HasCover && search.CleanAuthor(o.Author) == author {
			siblings = append(siblings, o)
		}
	}
	s.render(w, "detail.html", map[string]any{
		"Item": it, "Siblings": siblings,
		"Query":  search.CleanTitle(it.Title),
		"Author": author,
		"Google": s.hasGoogle(),
	})
}

func (s *Server) candidates(w http.ResponseWriter, r *http.Request) {
	it, _, err := s.find(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	if s.Searcher.Active() == 0 {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, `<p class="note">自動で探す先がありません。<a href="/settings">設定</a>で国立国会図書館サーチを使うようにするか、サーバーの .env に GOOGLE_BOOKS_API_KEY を書いてください。</p>`)
		return
	}
	title := strings.TrimSpace(r.URL.Query().Get("title"))
	author := strings.TrimSpace(r.URL.Query().Get("author"))
	if title == "" {
		title = search.CleanTitle(it.Title)
	}
	// 見つからなければ、条件をゆるめて探し直す（作者名なし → 副題なし）
	tries := [][2]string{{title, author}}
	if author != "" {
		tries = append(tries, [2]string{title, ""})
	}
	if m := search.MainTitle(title); m != title {
		tries = append(tries, [2]string{m, author}, [2]string{m, ""})
	}
	var res search.Result
	var used [2]string
	for _, t := range tries {
		used = t
		res = s.Searcher.Search(r.Context(), t[0], t[1])
		if len(res.Candidates) > 0 {
			break
		}
	}
	search.Rank(res.Candidates, used[0])
	s.render(w, "candidates.html", map[string]any{
		"Item": it, "Result": res, "UsedTitle": used[0], "UsedAuthor": used[1],
	})
}

// setCover は、選んだ表紙を cover.jpg にして、narou に変換し直してもらう。
// 表紙の元は 3 通り: url（検索の候補）、from（ほかの小説の表紙）、file（手元の画像）。
func (s *Server) setCover(w http.ResponseWriter, r *http.Request) {
	it, items, err := s.find(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, imgutil.MaxBytes+1<<20)
	if err := r.ParseMultipartForm(1 << 20); err != nil && !errors.Is(err, http.ErrNotMultipart) {
		s.result(w, it, fmt.Errorf("送られた内容を読めません: %w", err))
		return
	}
	cover, err := s.sourceImage(r, items)
	if err != nil {
		s.result(w, it, err)
		return
	}
	if err := narou.SaveCover(it.Novel, cover.JPEG); err != nil {
		s.result(w, it, fmt.Errorf("表紙を保存できません: %w", err))
		return
	}
	size := fmt.Sprintf("%d×%d", cover.Width, cover.Height)
	log.Printf("cover saved: %d %s (%s)", it.ID, it.Title, size)
	if err := s.Converter.Convert(r.Context(), it.ID); err != nil {
		s.result(w, it, fmt.Errorf("表紙は保存しましたが、変換を頼めませんでした（narou の画面から変換してください）: %w", err))
		return
	}
	s.render(w, "result.html", map[string]any{"Item": it, "Size": size, "Now": time.Now().Unix()})
}

func (s *Server) sourceImage(r *http.Request, items []item) (*imgutil.Cover, error) {
	if u := r.FormValue("url"); u != "" {
		body, _, err := s.Fetch(r.Context(), u)
		if err != nil {
			return nil, err
		}
		defer body.Close()
		return imgutil.Decode(body, s.Settings.Get().MaxHeight)
	}
	if u := strings.TrimSpace(r.FormValue("image_url")); u != "" {
		body, _, err := s.FetchPublic(r.Context(), u)
		if err != nil {
			return nil, err
		}
		defer body.Close()
		return imgutil.Decode(body, s.Settings.Get().MaxHeight)
	}
	if from := r.FormValue("from"); from != "" {
		id, _ := strconv.Atoi(from)
		for _, o := range items {
			if o.ID == id {
				p := narou.CoverPath(o.Novel)
				if p == "" {
					return nil, errors.New("選んだ小説に表紙がありません")
				}
				f, err := os.Open(p)
				if err != nil {
					return nil, err
				}
				defer f.Close()
				return imgutil.Decode(f, s.Settings.Get().MaxHeight)
			}
		}
		return nil, errNotFound
	}
	if r.MultipartForm != nil {
		if fh := r.MultipartForm.File["file"]; len(fh) > 0 {
			f, err := fh[0].Open()
			if err != nil {
				return nil, err
			}
			defer f.Close()
			return imgutil.Decode(f, s.Settings.Get().MaxHeight)
		}
	}
	return nil, errors.New("表紙にする画像が選ばれていません")
}

func (s *Server) result(w http.ResponseWriter, it item, err error) {
	if err != nil {
		log.Printf("set cover %d: %v", it.ID, err)
	}
	s.render(w, "result.html", map[string]any{"Item": it, "Err": err, "Now": time.Now().Unix()})
}

// --- 画像の取得 ---------------------------------------------------------

// proxy は、候補の画像をサーバーが取ってきて見せる（国立国会図書館の書影は Referer が要るため）。
func (s *Server) proxy(w http.ResponseWriter, r *http.Request) {
	body, ctype, err := s.Fetch(r.Context(), r.URL.Query().Get("u"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer body.Close()
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Cache-Control", "public, max-age=86400")
	io.Copy(w, io.LimitReader(body, imgutil.MaxBytes))
}

// allowedHosts は、検索の候補の画像を取ってきてよい先（それ以外の URL は取らない。SSRF 対策）。
// Open Library の書影は archive.org（ia800000.us.archive.org など）へ転送される。
var allowedHosts = []string{
	"covers.openlibrary.org",
	"archive.org",
	"*.archive.org",
	"cover.openbd.jp",
	"books.google.com",
	"books.googleusercontent.com",
}

func hostAllowed(host string) bool {
	for _, h := range allowedHosts {
		if h == host || strings.HasPrefix(h, "*.") && strings.HasSuffix(host, h[1:]) {
			return true
		}
	}
	return false
}

var imageClient = &http.Client{
	Timeout: 20 * time.Second,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if !hostAllowed(req.URL.Hostname()) || req.URL.Scheme != "https" {
			return errors.New("許可していない先への転送です")
		}
		if len(via) > 5 {
			return errors.New("転送が多すぎます")
		}
		return nil
	},
}

func fetchAllowed(ctx context.Context, raw string) (io.ReadCloser, string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" {
		return nil, "", errors.New("画像の URL が不正です")
	}
	if !hostAllowed(u.Hostname()) {
		return nil, "", fmt.Errorf("許可していない取得元です: %s", u.Hostname())
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (narou-cover)")
	res, err := imageClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	ctype := res.Header.Get("Content-Type")
	if res.StatusCode != http.StatusOK || !strings.HasPrefix(ctype, "image/") {
		res.Body.Close()
		return nil, "", fmt.Errorf("画像を取れません（HTTP %d）", res.StatusCode)
	}
	return res.Body, ctype, nil
}

func (s *Server) hasGoogle() bool {
	for _, p := range s.Searcher.Providers {
		if _, ok := p.(search.Google); ok {
			return true
		}
	}
	return false
}

// --- 設定 ---------------------------------------------------------------

func (s *Server) settingsPage(w http.ResponseWriter, r *http.Request) {
	s.render(w, "settings.html", map[string]any{"S": s.Settings.Get(), "Google": s.hasGoogle(), "Saved": r.URL.Query().Has("saved")})
}

func (s *Server) saveSettings(w http.ResponseWriter, r *http.Request) {
	cur := s.Settings.Get()
	next := cur
	h := strings.TrimSpace(r.FormValue("max_height"))
	if r.FormValue("limit") != "on" || h == "" {
		next.MaxHeight = 0
	} else {
		n, err := strconv.Atoi(h)
		if err != nil {
			s.renderSettingsError(w, cur, errors.New("縦の上限は数字で入れてください"))
			return
		}
		next.MaxHeight = n
	}
	next.NDL = r.FormValue("ndl") == "on"
	if err := s.Settings.Set(next); err != nil {
		s.renderSettingsError(w, next, err)
		return
	}
	log.Printf("settings: %+v", next)
	http.Redirect(w, r, "/settings?saved", http.StatusSeeOther)
}

func (s *Server) renderSettingsError(w http.ResponseWriter, cur settings.Settings, err error) {
	w.WriteHeader(http.StatusBadRequest)
	s.render(w, "settings.html", map[string]any{"S": cur, "Google": s.hasGoogle(), "Err": err})
}
