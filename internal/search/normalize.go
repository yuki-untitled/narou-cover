// Package search は、表紙の候補（書籍版の書影）を探す。
package search

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

const (
	open  = `【\[《〈「『〔(`
	close = `】\]》〉」』〕)`
)

var (
	// 括弧で囲んだ部分（NFKC のあとなので、全角の［］（）は半角になっている）
	bracketed = regexp.MustCompile(`[` + open + `][^` + close + `]*[` + close + `]`)
	// 括弧の中がこれを含むなら、宣伝・注記として取り除く
	promo = regexp.MustCompile(`(?i)書籍|発売|コミカライズ|アニメ|漫画|web版|外伝|特典|後日談|番外|短編|連載|更新|完結|文庫|ノベル|[0-9]+巻|[0-9]+/[0-9]+|クリスマス|20[0-9]{2}年`)
	// 「＠書籍発売中」「@書籍化！」など、作者名の後ろの宣伝
	atNote = regexp.MustCompile(`@.*$`)
	// 区切りの記号の後ろの副題（〜…〜、- … -、:…）
	subtitle = regexp.MustCompile(`\s*(?:[～〜~].*|\s-\s.*|:.*)$`)
	spaces   = regexp.MustCompile(`\s+`)
)

// CleanTitle は、検索に使えるよう、タイトルから宣伝・注記を取り除く。
// 全角の英数字・記号は半角にそろえる（NFKC）。
// 括弧は、宣伝らしい中身のときと、タイトルの先頭・末尾にあるときは中身ごと消す。
// タイトルの途中の括弧（例:「俺の【日記帳】を読んで」）は、括弧だけ外して中身を残す。
func CleanTitle(t string) string {
	t = norm.NFKC.String(t)
	t = strings.ReplaceAll(t, "_", " ")
	t = strings.TrimSpace(spaces.ReplaceAllString(t, " "))
	locs := bracketed.FindAllStringIndex(t, -1)
	var b strings.Builder
	last := 0
	for _, l := range locs {
		b.WriteString(t[last:l[0]])
		inner := t[l[0]:l[1]]
		_, sz := utf8.DecodeRuneInString(inner)
		_, ez := utf8.DecodeLastRuneInString(inner)
		inner = inner[sz : len(inner)-ez]
		atEdge := strings.TrimSpace(t[:l[0]]) == "" || strings.TrimSpace(t[l[1]:]) == ""
		if promo.MatchString(inner) || atEdge {
			b.WriteString(" ")
		} else {
			b.WriteString(inner)
		}
		last = l[1]
	}
	b.WriteString(t[last:])
	return strings.TrimSpace(spaces.ReplaceAllString(b.String(), " "))
}

// MainTitle は、副題を取り除いた主題（例:「無職転生 - 異世界行ったら本気だす -」→「無職転生」）。
// 副題があると見つからない作品のための、2 回目の検索に使う。
// 前の部分が短すぎるとき（例:「Re:ゼロから始める異世界生活」）は切らない。
func MainTitle(t string) string {
	t = CleanTitle(t)
	m := strings.TrimSpace(subtitle.ReplaceAllString(t, ""))
	if utf8.RuneCountInString(m) < 4 {
		return t
	}
	return m
}

// CleanAuthor は、作者名から宣伝を取り除く（例:「枩葉松@書籍発売中」→「枩葉松」）。
// 「鼠色猫／長月達平」のような併記は、最後の名前（書籍版の名義のことが多い）を使う。
func CleanAuthor(a string) string {
	a = norm.NFKC.String(a)
	a = atNote.ReplaceAllString(a, "")
	a = bracketed.ReplaceAllString(a, "")
	if i := strings.LastIndex(a, "/"); i >= 0 {
		a = a[i+1:]
	}
	return strings.TrimSpace(spaces.ReplaceAllString(a, " "))
}

// Key は、同じ作品かどうかを比べるための鍵（宣伝・空白を取り除いたタイトル）。
func Key(title string) string {
	return strings.ReplaceAll(CleanTitle(title), " ", "")
}
