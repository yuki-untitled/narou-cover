// Package imgutil は、表紙の画像を読み、扱いやすい大きさにそろえる。
package imgutil

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// MaxBytes は、受け付ける画像の大きさの上限。
const MaxBytes = 15 << 20

// MaxHeight より縦に大きい画像は縮める（大きい電子書籍リーダーの画面でも十分な大きさ）。
const MaxHeight = 2400

// MinHeight より縦に小さい画像は、表紙には小さすぎるとして断る。
const MinHeight = 200

// Decode は、画像を読み、縦が MaxHeight を超えれば縮める。
func Decode(r io.Reader) (image.Image, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxBytes {
		return nil, errors.New("画像が大きすぎます（15MB まで）")
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, errors.New("画像として読めません（JPEG・PNG・WebP・GIF に対応）")
	}
	if cfg.Width*cfg.Height > 40_000_000 {
		return nil, errors.New("画像の画素数が大きすぎます")
	}
	if cfg.Height < MinHeight {
		return nil, fmt.Errorf("画像が小さすぎます（縦 %dpx。%dpx 以上が要ります）", cfg.Height, MinHeight)
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return Fit(img), nil
}

// Fit は、縦が MaxHeight を超える画像を、縦横比を保って縮める。
func Fit(img image.Image) image.Image {
	b := img.Bounds()
	if b.Dy() <= MaxHeight {
		return img
	}
	w := b.Dx() * MaxHeight / b.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, w, MaxHeight))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Over, nil)
	return dst
}
