package narou

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Client は、narou.rb の Web UI の API を呼ぶ。
type Client struct {
	BaseURL string // 例: http://narou:33000
	HTTP    *http.Client
}

func NewClient(base string) *Client {
	return &Client{BaseURL: strings.TrimRight(base, "/"), HTTP: &http.Client{Timeout: 30 * time.Second}}
}

// Convert は、小説を変換し直す（narou の Web UI の「変換」ボタンと同じ API）。
// narou の Web UI は Rack::Protection で、別の場所からの書き込みの要求を断る。
// 自分の画面から送ったのと同じに見えるよう、Referer と Origin を narou 自身にする。
// 変換は narou の中の順番待ちに入るだけで、この呼び出しは変換の終わりを待たない。
func (c *Client) Convert(ctx context.Context, ids ...int) error {
	form := url.Values{}
	for _, id := range ids {
		form.Add("ids[]", strconv.Itoa(id))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/api/convert", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Referer", c.BaseURL+"/")
	req.Header.Set("Origin", c.BaseURL)
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	res, err := c.HTTP.Do(req)
	if err != nil {
		// narou の設定で「同時実行」がオンだと、/api/convert は変換コマンドの終了コード（成功なら 0）を
		// そのまま返し、Sinatra がそれを HTTP のステータスにするので「HTTP/1.1 0」という応答になる。
		// 受け付けられているので、成功として扱う。
		if strings.Contains(err.Error(), `malformed HTTP status code "0"`) {
			return nil
		}
		return fmt.Errorf("narou に繋がりません: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(res.Body, 300))
		return fmt.Errorf("narou が変換を断りました（%d）: %s", res.StatusCode, strings.TrimSpace(string(b)))
	}
	return nil
}
