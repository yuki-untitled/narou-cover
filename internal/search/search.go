package search

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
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
	// MaxSize は、ImageURL で頼んだ大きさの上限（例: "1600×2400"）。元の画像がそれより小さいこともある。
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

	mu       sync.Mutex
	cache    map[string]cached    // 検索先・タイトル・作者ごとの結果
	cooldown map[string]time.Time // 429 を返した検索先を、この時刻まで休ませる
	now      func() time.Time     // テストで差し替える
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
	if until, hit := s.cooldown[name]; hit && now.Before(until) {
		return nil, fmt.Errorf("%w。あと %d 秒ほど休ませています", ErrRateLimited, int(until.Sub(now).Seconds())+1), true
	}
	return nil, nil, false
}

func (s *Searcher) remember(key, name string, cs []Candidate, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cache == nil {
		s.cache = map[string]cached{}
		s.cooldown = map[string]time.Time{}
	}
	switch {
	case err == nil:
		s.cache[key] = cached{cs: cs, exp: s.clock().Add(CacheTTL)}
	case errors.Is(err, ErrRateLimited):
		s.cooldown[name] = s.clock().Add(Cooldown)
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

var httpClient = &http.Client{Timeout: 15 * time.Second}

func getBody(ctx context.Context, u string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "narou-cover")
	res, err := httpClient.Do(req)
	if err != nil {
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
		img := googleImage(v.ImageLinks.Thumbnail, "w1600-h2400")
		if img == "" {
			continue
		}
		c := Candidate{Source: "google", Title: v.Title, Publisher: v.Publisher, ImageURL: img,
			ThumbURL: googleImage(v.ImageLinks.Thumbnail, "w300-h450"), MaxSize: "1600×2400"}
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

var firstNumber = regexp.MustCompile(`[0-9]+`)

// Rank は、探したタイトルに近い順に並べる（同じタイトルなら巻数の小さい順）。
// 完全に同じ → 先頭が同じ（「…1」「… 2」など）→ 含む → その他。
func Rank(cs []Candidate, title string) {
	key := Key(title)
	score := func(c Candidate) (int, int) {
		k := Key(c.Title)
		vol := 1 << 30
		rank := 3
		switch {
		case k == key:
			rank, vol = 0, 0
		case strings.HasPrefix(k, key):
			rank = 1
			if m := firstNumber.FindString(k[len(key):]); m != "" {
				vol, _ = strconv.Atoi(m)
			}
		case strings.Contains(k, key):
			rank = 2
		}
		return rank, vol
	}
	sort.SliceStable(cs, func(a, b int) bool {
		ra, va := score(cs[a])
		rb, vb := score(cs[b])
		if ra != rb {
			return ra < rb
		}
		return va < vb
	})
}
