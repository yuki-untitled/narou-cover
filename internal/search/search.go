package search

import (
	"context"
	"encoding/json"
	"encoding/xml"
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
	Source    string // ndl / google
	Title     string
	Author    string
	Publisher string
	ISBN      string
	ImageURL  string // 画像の取得元（サーバーが取ってくる）
}

// Provider は、表紙の候補を探す先。
type Provider interface {
	Name() string
	Search(ctx context.Context, title, author string) ([]Candidate, error)
}

// Searcher は、いくつかの Provider に同時に問い合わせ、結果をまとめる。
type Searcher struct {
	Providers []Provider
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
			results[i], errs[i] = p.Search(ctx, title, author)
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

// NDL は、国立国会図書館サーチの OpenSearch で本を探し、ISBN から書影を引く。
// 書影は Referer を付けないと断られるので、サーバーが取ってくる（ImageURL を直接ブラウザに出さない）。
type NDL struct{}

func (NDL) Name() string { return "国立国会図書館サーチ" }

func (NDL) Search(ctx context.Context, title, author string) ([]Candidate, error) {
	q := url.Values{"title": {title}, "mediatype": {"books"}, "cnt": {"30"}}
	if author != "" {
		q.Set("creator", author)
	}
	body, err := getBody(ctx, "https://ndlsearch.ndl.go.jp/api/opensearch?"+q.Encode())
	if err != nil {
		return nil, err
	}
	return parseNDL(body)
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
		c := Candidate{Source: "ndl", Title: it.Title, ISBN: isbn,
			ImageURL: "https://ndlsearch.ndl.go.jp/thumbnail/" + isbn + ".jpg"}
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
		img := strings.Replace(v.ImageLinks.Thumbnail, "http://", "https://", 1)
		img = strings.Replace(img, "zoom=1", "zoom=3", 1) // 大きいほうを頼む（無ければ Google が小さいものを返す）
		c := Candidate{Source: "google", Title: v.Title, Publisher: v.Publisher, ImageURL: img}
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
