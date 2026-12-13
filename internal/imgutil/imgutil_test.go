package imgutil

import (
	"bytes"
	"image"
	"image/png"
	"strings"
	"testing"
)

func encode(w, h int) *bytes.Reader {
	var b bytes.Buffer
	png.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h)))
	return bytes.NewReader(b.Bytes())
}

func TestDecode(t *testing.T) {
	img, err := Decode(encode(1000, 3000))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dy() != MaxHeight || b.Dx() != 1000*MaxHeight/3000 {
		t.Errorf("縦 %d に縮めるはず: %v", MaxHeight, b)
	}
	img, err = Decode(encode(400, 600))
	if err != nil || img.Bounds().Dy() != 600 {
		t.Errorf("小さい画像はそのまま: %v %v", err, img)
	}
	if _, err := Decode(encode(100, 150)); err == nil || !strings.Contains(err.Error(), "小さすぎます") {
		t.Errorf("小さすぎる画像は断るはず: %v", err)
	}
	if _, err := Decode(strings.NewReader("not an image")); err == nil {
		t.Error("画像でないものは断るはず")
	}
}
