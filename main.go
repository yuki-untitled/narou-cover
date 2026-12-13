// narou-cover: narou.rb の小説に表紙を付けるための Web アプリ。
package main

import (
	"log"
	"net/http"
	"os"
	"time"

	"github.com/yuki-untitled/narou-cover/internal/narou"
	"github.com/yuki-untitled/narou-cover/internal/search"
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

	if _, err := narou.Load(root); err != nil {
		log.Fatalf("narou のデータベースを読めません（NAROU_ROOT=%s）: %v", root, err)
	}

	providers := []search.Provider{search.NDL{}}
	if key := os.Getenv("GOOGLE_BOOKS_API_KEY"); key != "" {
		providers = append(providers, search.Google{APIKey: key})
	}
	names := ""
	for _, p := range providers {
		names += " " + p.Name()
	}
	log.Printf("narou-cover: root=%s narou=%s listen=%s 検索先:%s", root, narouURL, addr, names)

	srv := web.New(root, narou.NewClient(narouURL), &search.Searcher{Providers: providers})
	hs := &http.Server{
		Addr:              addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Fatal(hs.ListenAndServe())
}
