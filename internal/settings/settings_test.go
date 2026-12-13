package settings

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "settings.json")
	def := Settings{MaxHeight: 0, NDL: true}
	st, err := Open(path, def)
	if err != nil {
		t.Fatal(err)
	}
	if st.Get() != def {
		t.Errorf("ファイルが無いときは最初の値のはず: %+v", st.Get())
	}
	if err := st.Set(Settings{MaxHeight: 100}); err == nil {
		t.Error("200 より小さい上限は断るはず")
	}
	if err := st.Set(Settings{MaxHeight: 1600, NDL: false}); err != nil {
		t.Fatal(err)
	}
	// 開き直しても残る（.env の最初の値より、保存した値が優先）
	st2, err := Open(path, def)
	if err != nil {
		t.Fatal(err)
	}
	if got := st2.Get(); got.MaxHeight != 1600 || got.NDL {
		t.Errorf("保存した値が読めない: %+v", got)
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Errorf("一時ファイルが残っている: %v", entries)
	}
	os.WriteFile(path, []byte("{broken"), 0o644)
	if _, err := Open(path, def); err == nil {
		t.Error("壊れたファイルは失敗を返すはず")
	}
}
