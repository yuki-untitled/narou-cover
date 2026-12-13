package imgutil

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
)

func encodePNG(w, h int) *bytes.Reader {
	var b bytes.Buffer
	png.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h)))
	return bytes.NewReader(b.Bytes())
}

func TestDecode(t *testing.T) {
	// 大きい画像も縮めない
	c, err := Decode(encodePNG(2000, 3000), 0)
	if err != nil {
		t.Fatal(err)
	}
	if c.Width != 2000 || c.Height != 3000 {
		t.Errorf("大きさを変えないはず: %dx%d", c.Width, c.Height)
	}
	if cfg, format, err := image.DecodeConfig(bytes.NewReader(c.JPEG)); err != nil || format != "jpeg" || cfg.Height != 3000 {
		t.Errorf("PNG は JPEG にするはず: %v %s %+v", err, format, cfg)
	}
	if _, err := Decode(encodePNG(100, 150), 0); err == nil || !strings.Contains(err.Error(), "小さすぎます") {
		t.Errorf("小さすぎる画像は断るはず: %v", err)
	}
	if _, err := Decode(strings.NewReader("not an image"), 0); err == nil {
		t.Error("画像でないものは断るはず")
	}
}

func TestDecodeKeepsJPEGBytes(t *testing.T) {
	var b bytes.Buffer
	jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 300, 450)), &jpeg.Options{Quality: 70})
	orig := b.Bytes()
	c, err := Decode(bytes.NewReader(orig), 0)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(c.JPEG, orig) {
		t.Error("JPEG は作り直さず、そのままのデータを使うはず")
	}
	if _, err := Decode(bytes.NewReader(orig[:len(orig)/2]), 0); err == nil {
		t.Error("途中で切れた JPEG は断るはず")
	}
}

func TestDecodeMaxHeight(t *testing.T) {
	c, err := Decode(encodePNG(1758, 2500), 1600)
	if err != nil {
		t.Fatal(err)
	}
	if c.Height != 1600 || c.Width != 1758*1600/2500 {
		t.Errorf("縦 1600 に縮めるはず: %dx%d", c.Width, c.Height)
	}
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(c.JPEG)); err != nil || cfg.Height != 1600 {
		t.Errorf("保存するデータも縮めるはず: %v %+v", err, cfg)
	}
	// 上限より小さい JPEG は、そのまま
	var b bytes.Buffer
	jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 300, 450)), nil)
	c, err = Decode(bytes.NewReader(b.Bytes()), 1600)
	if err != nil || !bytes.Equal(c.JPEG, b.Bytes()) {
		t.Errorf("上限より小さい JPEG は作り直さないはず: %v", err)
	}
}
