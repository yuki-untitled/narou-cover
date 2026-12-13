// Package imgutil は、表紙の画像を読み、保存する形（JPEG）にする。
package imgutil

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// MaxBytes は、受け付ける画像のファイルの大きさの上限。
const MaxBytes = 30 << 20

// MaxPixels は、受け付ける画素数の上限（読み込みでメモリを使い切らないため。8000×8000 まで）。
const MaxPixels = 64_000_000

// MinHeight より縦に小さい画像は、表紙には小さすぎるとして断る。
const MinHeight = 200

// Cover は、保存する表紙。
type Cover struct {
	Width, Height int
	JPEG          []byte
}

// Decode は、画像を読んで表紙にする。maxHeight が 0 なら大きさは変えない。
// maxHeight より縦に大きいときは、縦横比を保って縮め、画質 95 の JPEG にする。
// 元が JPEG なら、作り直さずにそのままのデータを使う（作り直すと画質が落ちるため）。
// PNG・WebP・GIF は、画質 95 の JPEG にする。
func Decode(r io.Reader, maxHeight int) (*Cover, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxBytes {
		return nil, fmt.Errorf("画像が大きすぎます（%dMB まで）", MaxBytes>>20)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, errors.New("画像として読めません（JPEG・PNG・WebP・GIF に対応）")
	}
	if cfg.Width*cfg.Height > MaxPixels {
		return nil, errors.New("画像の画素数が大きすぎます")
	}
	if cfg.Height < MinHeight {
		return nil, fmt.Errorf("画像が小さすぎます（縦 %dpx。%dpx 以上が要ります）", cfg.Height, MinHeight)
	}
	// 壊れたファイルを表紙にしないよう、JPEG でも最後まで読めるか確かめる
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("画像が壊れています: %w", err)
	}
	c := &Cover{Width: cfg.Width, Height: cfg.Height}
	if maxHeight > 0 && cfg.Height > maxHeight {
		img = shrink(img, maxHeight)
		c.Width, c.Height = img.Bounds().Dx(), img.Bounds().Dy()
	} else if format == "jpeg" {
		c.JPEG = data
		return c, nil
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95}); err != nil {
		return nil, err
	}
	c.JPEG = buf.Bytes()
	return c, nil
}

// shrink は、縦が h になるよう、縦横比を保って縮める。
func shrink(img image.Image, h int) image.Image {
	b := img.Bounds()
	w := b.Dx() * h / b.Dy()
	if w < 1 {
		w = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Over, nil)
	return dst
}
