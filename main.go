// narou-cover: narou.rb の小説に表紙を付けるための Web アプリ。
package main

import (
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/yuki-untitled/narou-cover/internal/narou"
	"github.com/yuki-untitled/narou-cover/internal/search"
	"github.com/yuki-untitled/narou-cover/internal/settings"
	"github.com/yuki-untitled/narou-cover/internal/web"
)

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func main() {
	root := env("NAROU_ROOT", "/narou")
	narouURL := env("NAROU_URL", "http://narou:33000")
	addr := env("LISTEN", ":8080")
	dataDir := env("DATA_DIR", "/data")

	// 画面の設定の最初の値（画面で一度も保存していないときに使う）
	defaults := settings.Settings{NDL: true}
	switch strings.ToLower(os.Getenv("NDL_SEARCH")) {
	case "off", "false", "0", "no":
		defaults.NDL = false
	}
	if v := os.Getenv("COVER_MAX_HEIGHT"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			log.Fatalf("COVER_MAX_HEIGHT は整数にしてください（0 なら縮めない）: %q", v)
		}
		defaults.MaxHeight = n
	}
	if err := defaults.Validate(); err != nil {
		log.Fatalf("COVER_MAX_HEIGHT: %v", err)
	}
	store, err := settings.Open(filepath.Join(dataDir, "settings.json"), defaults)
	if err != nil {
		log.Fatal(err)
	}

	if _, err := narou.Load(root); err != nil {
		log.Fatalf("narou のデータベースを読めません（NAROU_ROOT=%s）: %v", root, err)
	}

	providers := []search.Provider{search.NDL{}} // 使うかは画面の設定で決める
	if key := os.Getenv("GOOGLE_BOOKS_API_KEY"); key != "" {
		providers = append(providers, search.Google{APIKey: key})
	}

	srv := web.New(root, narou.NewClient(narouURL), &search.Searcher{Providers: providers})
	srv.Settings = store
	log.Printf("narou-cover: root=%s narou=%s listen=%s data=%s 設定=%+v Google Books=%v",
		root, narouURL, addr, dataDir, store.Get(), len(providers) > 1)

	hs := &http.Server{
		Addr:              addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Fatal(hs.ListenAndServe())
}
