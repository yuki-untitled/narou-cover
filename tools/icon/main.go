//go:build ignore

// icon.svg と同じ形を PNG に描く（iPhone のホーム画面用。SVG を受け付けないため）。
// 作った PNG はリポジトリに入れてあるので、形を変えたときだけ使う。
// golang.org/x/image/vector が golang.org/x/sys を要るので、このモジュールの外で動かす:
//
//	mkdir /tmp/icon && cp tools/icon/main.go /tmp/icon/ && cd /tmp/icon
//	go mod init icon && go get golang.org/x/image/vector && mkdir -p internal/web/static && go run .
//	cp internal/web/static/*.png <このリポジトリ>/internal/web/static/
package main

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"log"
	"math"
	"os"

	"golang.org/x/image/vector"
)

func hex(s string) color.RGBA {
	var r, g, b uint8
	for i, p := range []*uint8{&r, &g, &b} {
		var v uint8
		for _, c := range s[1+i*2 : 3+i*2] {
			v *= 16
			switch {
			case c >= '0' && c <= '9':
				v += uint8(c - '0')
			case c >= 'A' && c <= 'F':
				v += uint8(c-'A') + 10
			}
		}
		*p = v
	}
	return color.RGBA{r, g, b, 255}
}

type canvas struct {
	img   *image.RGBA
	scale float32
}

func (c *canvas) fill(build func(z *vector.Rasterizer, s float32), col color.RGBA) {
	b := c.img.Bounds()
	z := vector.NewRasterizer(b.Dx(), b.Dy())
	build(z, c.scale)
	z.Draw(c.img, b, image.NewUniform(col), image.Point{})
}

func roundRect(x, y, w, h, r float32) func(*vector.Rasterizer, float32) {
	return func(z *vector.Rasterizer, s float32) {
		x, y, w, h, r := x*s, y*s, w*s, h*s, r*s
		z.MoveTo(x+r, y)
		z.LineTo(x+w-r, y)
		z.QuadTo(x+w, y, x+w, y+r)
		z.LineTo(x+w, y+h-r)
		z.QuadTo(x+w, y+h, x+w-r, y+h)
		z.LineTo(x+r, y+h)
		z.QuadTo(x, y+h, x, y+h-r)
		z.LineTo(x, y+r)
		z.QuadTo(x, y, x+r, y)
		z.ClosePath()
	}
}

func circle(cx, cy, r float32) func(*vector.Rasterizer, float32) {
	return func(z *vector.Rasterizer, s float32) {
		const n = 48
		for i := 0; i <= n; i++ {
			a := 2 * math.Pi * float64(i) / n
			px, py := (cx+r*float32(math.Cos(a)))*s, (cy+r*float32(math.Sin(a)))*s
			if i == 0 {
				z.MoveTo(px, py)
			} else {
				z.LineTo(px, py)
			}
		}
		z.ClosePath()
	}
}

func draw1(size int, path string) {
	c := &canvas{img: image.NewRGBA(image.Rect(0, 0, size, size)), scale: float32(size) / 64}
	draw.Draw(c.img, c.img.Bounds(), image.Transparent, image.Point{}, draw.Src)
	dark, amber, spine, light := hex("#121417"), hex("#F5A524"), hex("#C47A0A"), hex("#E8E6E3")
	c.fill(roundRect(0, 0, 64, 64, 14), dark)
	c.fill(roundRect(16, 10, 34, 44, 3), amber)
	c.fill(roundRect(16, 10, 6, 44, 2), spine)
	c.fill(roundRect(26, 17, 19, 23, 2), dark)
	c.fill(func(z *vector.Rasterizer, s float32) {
		z.MoveTo(28*s, 37*s)
		z.LineTo(34.5*s, 27*s)
		z.LineTo(41*s, 37*s)
		z.ClosePath()
	}, amber)
	c.fill(circle(40, 22.5, 2.6), light)
	c.fill(roundRect(26, 44, 14, 3.4, 1.7), dark)
	f, err := os.Create(path)
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, c.img); err != nil {
		log.Fatal(err)
	}
}

func main() {
	draw1(180, "internal/web/static/apple-touch-icon.png")
	draw1(512, "internal/web/static/icon-512.png")
}
