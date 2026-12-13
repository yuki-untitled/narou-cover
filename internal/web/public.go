package web

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
)

// 貼り付けられた URL は、だれでも書けるので、サーバーの中や LAN の機器を指していないかを確かめる（SSRF 対策）。
// 名前を引いたあと、実際につなぐ相手の IP で確かめる（DNS で途中から LAN を指させる手口にも効く）。

var blockedPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"), // CGNAT・Tailscale
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b::/96"), // NAT64
}

func isPublic(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast() || ip.IsMulticast() {
		return false
	}
	for _, p := range blockedPrefixes {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}

var errNotPublic = errors.New("インターネット上の画像の URL だけを受け付けます（LAN の中やこのサーバーは指せません）")

var publicClient = &http.Client{
	Timeout: 20 * time.Second,
	Transport: &http.Transport{
		Proxy: nil, // 環境変数のプロキシは使わない（つなぐ相手の IP を確かめるため）
		DialContext: (&net.Dialer{
			Timeout: 10 * time.Second,
			Control: func(network, address string, _ syscall.RawConn) error {
				ap, err := netip.ParseAddrPort(address)
				if err != nil || !isPublic(ap.Addr()) {
					return errNotPublic
				}
				return nil
			},
		}).DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second,
	},
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" && req.URL.Scheme != "http" {
			return errNotPublic
		}
		if len(via) > 5 {
			return errors.New("転送が多すぎます")
		}
		return nil
	},
}

func fetchPublic(ctx context.Context, raw string) (io.ReadCloser, string, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, "", errors.New("画像の URL が不正です（http:// か https:// で始まる URL を貼ってください）")
	}
	if ip, err := netip.ParseAddr(strings.Trim(u.Hostname(), "[]")); err == nil && !isPublic(ip) {
		return nil, "", errNotPublic
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (narou-cover)")
	res, err := publicClient.Do(req)
	if err != nil {
		if errors.Is(err, errNotPublic) {
			return nil, "", errNotPublic
		}
		return nil, "", fmt.Errorf("画像を取れません: %w", err)
	}
	ctype := res.Header.Get("Content-Type")
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, "", fmt.Errorf("画像を取れません（HTTP %d）", res.StatusCode)
	}
	if !strings.HasPrefix(ctype, "image/") {
		res.Body.Close()
		return nil, "", errors.New("その URL は画像ではありません（ページの URL ではなく、画像そのものの URL を貼ってください）")
	}
	return res.Body, ctype, nil
}
