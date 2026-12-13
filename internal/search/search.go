package search

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Candidate は、表紙の候補 1 件。
type Candidate struct {
	Source    string // openlibrary / openbd / google
	Title     string
	Author    string
	Publisher string
	ISBN      string
	ImageURL  string // 表紙にする画像の取得元（サーバーが取ってくる）
	// ThumbURL は、候補の一覧に出す小さい画像（空なら ImageURL をそのまま出す）。
	// Google Books の大きい画像は 1 枚 1MB 近くあるので、一覧には小さいものを出す。
	ThumbURL string
	// MaxSize は、一覧に出す画像が小さいときに、保存する画像の大きさを伝える文（例: "原寸で保存"）。
	MaxSize string
}

// Thumb は、一覧に出す画像の URL。
func (c Candidate) Thumb() string {
	if c.ThumbURL != "" {
		return c.ThumbURL
	}
	return c.ImageURL
}

// googleImage は、Google Books の画像の URL を、決めた大きさの枠に収まる画像の URL にする。
// zoom=3 などは小さいうえに下が切れる。zoom=1 と fife=w…-h… を一緒に頼むと、縦横比を保ったまま全体が返る
// （zoom を付けずに fife だけだと、3:4 に切られた画像になる）。edge=curl（ページがめくれた飾り）も外す。
func googleImage(raw, fife string) string {
	u, err := url.Parse(strings.Replace(raw, "http://", "https://", 1))
	if err != nil {
		return ""
	}
	q := u.Query()
	q.Set("zoom", "1")
	q.Del("edge")
	q.Set("fife", fife)
	u.RawQuery = q.Encode()
	return u.String()
}

// Provider は、表紙の候補を探す先。
type Provider interface {
	Name() string
	Search(ctx context.Context, title, author string) ([]Candidate, error)
}

// Searcher は、いくつかの Provider に同時に問い合わせ、結果をまとめる。
type Searcher struct {
	Providers []Provider
	// Skip が true を返す検索先は使わない（画面の設定で止めたものなど）。
	Skip func(Provider) bool

	mu       sync.Mutex
	cache    map[string]cached  // 検索先・タイトル・作者ごとの結果
	cooldown map[string]cooling // 429・時間切れの検索先を、しばらく休ませる
	now      func() time.Time   // テストで差し替える
}

type cooling struct {
	until  time.Time
	reason error
}

type cached struct {
	cs  []Candidate
	exp time.Time
}

const (
	// CacheTTL のあいだは、同じ検索を検索先に送らない（小説を開き直すたびに送らないように）。
	CacheTTL = 6 * time.Hour
	// Cooldown は、429（要求が多すぎる）を返した検索先を休ませる長さ。
	Cooldown = 2 * time.Minute
)

// ErrRateLimited は、検索先が 429 を返したことを表す。
var ErrRateLimited = errors.New("要求が多すぎると断られました（HTTP 429）")

// ErrTimeout は、検索先が時間内に答えなかったことを表す。
var ErrTimeout = errors.New("応答がありませんでした（時間切れ）")

func (s *Searcher) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// lookup は、覚えている結果か、休ませている理由を返す。どちらでもなければ ok=false。
func (s *Searcher) lookup(key, name string) (cs []Candidate, err error, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.clock()
	if c, hit := s.cache[key]; hit && now.Before(c.exp) {
		return c.cs, nil, true
	}
	if c, hit := s.cooldown[name]; hit && now.Before(c.until) {
		return nil, fmt.Errorf("%w。あと %d 秒ほど休ませています", c.reason, int(c.until.Sub(now).Seconds())+1), true
	}
	return nil, nil, false
}

func (s *Searcher) remember(key, name string, cs []Candidate, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cache == nil {
		s.cache = map[string]cached{}
		s.cooldown = map[string]cooling{}
	}
	switch {
	case err == nil:
		s.cache[key] = cached{cs: cs, exp: s.clock().Add(CacheTTL)}
	case errors.Is(err, ErrRateLimited):
		s.cooldown[name] = cooling{s.clock().Add(Cooldown), ErrRateLimited}
	case errors.Is(err, ErrTimeout):
		s.cooldown[name] = cooling{s.clock().Add(Cooldown), ErrTimeout}
	}
}

// Result は、検索の結果と、失敗した取得元の一覧。
type Result struct {
	Candidates []Candidate
	Errors     []string
}

func (s *Searcher) Search(ctx context.Context, title, author string) Result {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	results := make([][]Candidate, len(s.Providers))
	errs := make([]error, len(s.Providers))
	var wg sync.WaitGroup
	for i, p := range s.Providers {
		if s.Skip != nil && s.Skip(p) {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			key := p.Name() + "\x00" + title + "\x00" + author
			if cs, err, ok := s.lookup(key, p.Name()); ok {
				results[i], errs[i] = cs, err
				return
			}
			results[i], errs[i] = p.Search(ctx, title, author)
			s.remember(key, p.Name(), results[i], errs[i])
		}()
	}
	wg.Wait()
	var out Result
	seen := map[string]bool{}
	for i, cs := range results {
		if errs[i] != nil {
			out.Errors = append(out.Errors, fmt.Sprintf("%s: %v", s.Providers[i].Name(), errs[i]))
		}
		for _, c := range cs {
			key := c.Source + "|" + c.ISBN + "|" + c.ImageURL
			if c.ImageURL == "" || seen[key] {
				continue
			}
			seen[key] = true
			out.Candidates = append(out.Candidates, c)
		}
	}
	return out
}

// httpClient は、検索の API を呼ぶ。答えが遅い検索先で、ほかの検索先の結果まで待たせないよう短めにする。
var httpClient = &http.Client{Timeout: 8 * time.Second}

func getBody(ctx context.Context, u string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "narou-cover")
	res, err := httpClient.Do(req)
	if err != nil {
		// 長い URL を画面に出さないよう、中身だけを返す
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() || errors.Is(err, context.DeadlineExceeded) {
			return nil, ErrTimeout
		}
		var ue *url.Error
		if errors.As(err, &ue) {
			return nil, fmt.Errorf("繋がりません: %w", ue.Err)
		}
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusTooManyRequests {
		return nil, ErrRateLimited
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", res.StatusCode)
	}
	return io.ReadAll(io.LimitReader(res.Body, 5<<20))
}

func digits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' || r == 'X' || r == 'x' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// --- 国立国会図書館サーチ（キー不要）-------------------------------------

// NDL は、国立国会図書館サーチの OpenSearch で本を探して ISBN を集め、
// その ISBN で Open Library と openBD の書影を引く。
// 国立国会図書館サーチの書影 API（/thumbnail/）は 2026-03-31 に終了したので使わない。
type NDL struct{}

func (NDL) Name() string {
	return "国立国会図書館サーチ（書影は Open Library・openBD）"
}

func (NDL) Search(ctx context.Context, title, author string) ([]Candidate, error) {
	q := url.Values{"title": {title}, "mediatype": {"books"}, "cnt": {"30"}}
	if author != "" {
		q.Set("creator", author)
	}
	body, err := getBody(ctx, "https://ndlsearch.ndl.go.jp/api/opensearch?"+q.Encode())
	if err != nil {
		return nil, err
	}
	cs, err := parseNDL(body)
	if err != nil {
		return nil, err
	}
	return withCovers(ctx, cs), nil
}

// withCovers は、ISBN ごとに Open Library の書影を候補にし、openBD に書影があればそれも足す。
// Open Library に無い ISBN は、画面で画像が読めなかったときに候補から消える。
func withCovers(ctx context.Context, cs []Candidate) []Candidate {
	var out []Candidate
	var isbns []string
	for _, c := range cs {
		c.Source = "openlibrary"
		c.ImageURL = "https://covers.openlibrary.org/b/isbn/" + c.ISBN + "-L.jpg?default=false"
		out = append(out, c)
		isbns = append(isbns, c.ISBN)
	}
	covers, err := openBDCovers(ctx, isbns)
	if err != nil {
		return out // openBD が使えなくても、Open Library の候補は返す
	}
	for _, c := range cs {
		if u := covers[c.ISBN]; u != "" {
			c.Source = "openbd"
			c.ImageURL = u
			out = append(out, c)
		}
	}
	return out
}

// openBDCovers は、openBD に ISBN をまとめて問い合わせ、書影の URL を返す（出版社が許諾したものだけ）。
func openBDCovers(ctx context.Context, isbns []string) (map[string]string, error) {
	if len(isbns) == 0 {
		return map[string]string{}, nil
	}
	body, err := getBody(ctx, "https://api.openbd.jp/v1/get?isbn="+url.QueryEscape(strings.Join(isbns, ",")))
	if err != nil {
		return nil, err
	}
	return parseOpenBD(body)
}

func parseOpenBD(body []byte) (map[string]string, error) {
	var res []*struct {
		Summary struct {
			ISBN  string `json:"isbn"`
			Cover string `json:"cover"`
		} `json:"summary"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, r := range res {
		if r != nil && strings.HasPrefix(r.Summary.Cover, "https://") {
			out[r.Summary.ISBN] = r.Summary.Cover
		}
	}
	return out, nil
}

func parseNDL(body []byte) ([]Candidate, error) {
	var rss struct {
		Items []struct {
			Title       string   `xml:"title"`
			Creator     []string `xml:"http://purl.org/dc/elements/1.1/ creator"`
			Publisher   []string `xml:"http://purl.org/dc/elements/1.1/ publisher"`
			Identifiers []struct {
				Type  string `xml:"http://www.w3.org/2001/XMLSchema-instance type,attr"`
				Value string `xml:",chardata"`
			} `xml:"http://purl.org/dc/elements/1.1/ identifier"`
		} `xml:"channel>item"`
	}
	if err := xml.Unmarshal(body, &rss); err != nil {
		return nil, err
	}
	var out []Candidate
	for _, it := range rss.Items {
		isbn := ""
		for _, id := range it.Identifiers {
			if strings.HasSuffix(id.Type, "ISBN") {
				isbn = digits(id.Value)
				break
			}
		}
		if len(isbn) != 13 {
			continue // 書影は 13 桁の ISBN で引く
		}
		c := Candidate{Source: "ndl", Title: it.Title, ISBN: isbn}
		if len(it.Creator) > 0 {
			c.Author = it.Creator[0]
		}
		if len(it.Publisher) > 0 {
			c.Publisher = it.Publisher[0]
		}
		out = append(out, c)
	}
	return out, nil
}

// --- Google Books（API キーが要る。キー無しはすぐ制限される）--------------

type Google struct{ APIKey string }

func (Google) Name() string { return "Google Books" }

func (g Google) Search(ctx context.Context, title, author string) ([]Candidate, error) {
	query := "intitle:" + title
	if author != "" {
		query += " inauthor:" + author
	}
	q := url.Values{"q": {query}, "maxResults": {"20"}, "key": {g.APIKey}}
	body, err := getBody(ctx, "https://www.googleapis.com/books/v1/volumes?"+q.Encode())
	if err != nil {
		return nil, err
	}
	var res struct {
		Items []struct {
			VolumeInfo struct {
				Title               string   `json:"title"`
				Subtitle            string   `json:"subtitle"`
				Authors             []string `json:"authors"`
				Publisher           string   `json:"publisher"`
				IndustryIdentifiers []struct {
					Type       string `json:"type"`
					Identifier string `json:"identifier"`
				} `json:"industryIdentifiers"`
				ImageLinks struct {
					Thumbnail string `json:"thumbnail"`
				} `json:"imageLinks"`
			} `json:"volumeInfo"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		return nil, err
	}
	var out []Candidate
	for _, it := range res.Items {
		v := it.VolumeInfo
		if v.ImageLinks.Thumbnail == "" {
			continue
		}
		img := googleImage(v.ImageLinks.Thumbnail, "w6000-h9000") // 元の大きさ（Google が持っている一番大きいもの）
		if img == "" {
			continue
		}
		c := Candidate{Source: "google", Title: strings.TrimSpace(v.Title + " " + v.Subtitle), Publisher: v.Publisher, ImageURL: img,
			ThumbURL: googleImage(v.ImageLinks.Thumbnail, "w300-h450"), MaxSize: "原寸で保存"}
		if len(v.Authors) > 0 {
			c.Author = v.Authors[0]
		}
		for _, id := range v.IndustryIdentifiers {
			if id.Type == "ISBN_13" {
				c.ISBN = id.Identifier
			}
		}
		out = append(out, c)
	}
	return out, nil
}

var numberRe = regexp.MustCompile(`[0-9]+`)

// bare は、文字と数字だけを残したもの（記号・空白・括弧の違いを無視して比べるため）。
func bare(s string) string {
	s = norm.NFKC.String(s)
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Volume は、候補のタイトルの巻数（探したタイトルの後ろにある最初の数字）。無ければ 0。
// 「1~4巻」のような合本は、最初の数字（1）になる。
func Volume(candidate, query string) int {
	// 記号は空白にして残す（「1~4」を「14」と読まないように）
	spaced := []rune(strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			return r
		}
		return ' '
	}, norm.NFKC.String(candidate)))
	k, q := []rune(bare(candidate)), []rune(bare(query))
	rest := string(spaced)
	if i := strings.Index(string(k), string(q)); len(q) > 0 && i >= 0 {
		// 文字と数字だけで数えて、探したタイトルの終わりの位置を spaced の中で探す
		need := len([]rune(string(k)[:i])) + len(q)
		for j, r := range spaced {
			if need == 0 {
				rest = string(spaced[j:])
				break
			}
			if r != ' ' {
				need--
			}
			if need == 0 && j == len(spaced)-1 {
				rest = ""
			}
		}
	}
	m := numberRe.FindString(rest)
	if m == "" {
		return 0
	}
	n, err := strconv.Atoi(m)
	if err != nil || n > 9999 {
		return 0
	}
	return n
}

// Rank は、探した作品の候補を先に、その中は巻数の小さい順（巻数の無いもの → 1 → 2 → …）に並べる。
// 同じ巻なら、通常版（タイトル + 巻数だけ）を、特装版・副題付きより先にする。
// 探したタイトルを含まないもの（別の作品・タイトルの違う版）は後ろに回す。
func Rank(cs []Candidate, title string) {
	q := bare(title)
	type score struct{ series, vol, extra int }
	scoreOf := func(c Candidate) score {
		k := bare(c.Title)
		if q == "" || !strings.Contains(k, q) {
			return score{1, Volume(c.Title, title), 1}
		}
		extra := 1
		if strings.TrimRight(strings.TrimSuffix(k, "巻"), "0123456789") == q {
			extra = 0
		}
		return score{0, Volume(c.Title, title), extra}
	}
	sort.SliceStable(cs, func(a, b int) bool {
		x, y := scoreOf(cs[a]), scoreOf(cs[b])
		if x.series != y.series {
			return x.series < y.series
		}
		if x.vol != y.vol {
			return x.vol < y.vol
		}
		return x.extra < y.extra
	})
}

// Active は、今使う検索先の数（Skip で止めたものを除く）。
func (s *Searcher) Active() int {
	n := 0
	for _, p := range s.Providers {
		if s.Skip == nil || !s.Skip(p) {
			n++
		}
	}
	return n
}
