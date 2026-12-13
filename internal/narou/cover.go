package narou

import (
	"errors"
	"os"
	"path/filepath"
)

// coverNames は、narou.rb が表紙として探すファイル名（この順に探す）。
var coverNames = []string{"cover.jpg", "cover.png", "cover.jpeg"}

// CoverPath は、今ある表紙のファイルのパスを返す。無ければ空。
func CoverPath(n Novel) string {
	for _, name := range coverNames {
		p := filepath.Join(n.Dir, name)
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
			return p
		}
	}
	return ""
}

// SaveCover は、JPEG のデータを cover.jpg として保存する。
// 書きかけのファイルを narou.rb に読ませないよう、一時ファイルに書いてから名前を変える。
// ほかの名前（cover.png など）の表紙は消す（どれが使われるか迷わないように）。
func SaveCover(n Novel, jpegData []byte) error {
	if n.Dir == "" {
		return errors.New("小説のフォルダが分かりません")
	}
	if st, err := os.Stat(n.Dir); err != nil || !st.IsDir() {
		return errors.New("小説のフォルダがありません: " + n.Dir)
	}
	tmp, err := os.CreateTemp(n.Dir, ".cover-*.jpg")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(jpegData); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), filepath.Join(n.Dir, "cover.jpg")); err != nil {
		return err
	}
	for _, name := range coverNames[1:] {
		os.Remove(filepath.Join(n.Dir, name))
	}
	return nil
}
