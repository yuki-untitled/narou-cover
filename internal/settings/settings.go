// Package settings は、画面で変えられる設定を、ファイル（JSON）に保存する。
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// Settings は、画面で変えられる設定。
type Settings struct {
	// MaxHeight は、表紙の縦の上限（px）。これより大きい画像は縮める。0 なら縮めない。
	MaxHeight int `json:"max_height"`
	// NDL は、国立国会図書館サーチで ISBN を探すか。
	NDL bool `json:"ndl"`
}

// MinMaxHeight より小さい上限は付けられない（表紙として小さすぎるため）。
const MinMaxHeight = 200

func (s Settings) Validate() error {
	if s.MaxHeight != 0 && s.MaxHeight < MinMaxHeight {
		return fmt.Errorf("縦の上限は %dpx 以上にしてください（0 なら縮めません）", MinMaxHeight)
	}
	if s.MaxHeight > 20000 {
		return errors.New("縦の上限が大きすぎます")
	}
	return nil
}

// Store は、設定を読み書きする。path が空なら、ファイルには保存しない（メモリの中だけ）。
type Store struct {
	path string
	mu   sync.RWMutex
	cur  Settings
}

// Open は、path の設定を読む。ファイルが無ければ defaults を使う。
func Open(path string, defaults Settings) (*Store, error) {
	st := &Store{path: path, cur: defaults}
	if path == "" {
		return st, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return nil, err
	}
	s := defaults
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, fmt.Errorf("設定のファイルを読めません（%s）: %w", path, err)
	}
	if err := s.Validate(); err != nil {
		return nil, fmt.Errorf("設定のファイルの値が不正です（%s）: %w", path, err)
	}
	st.cur = s
	return st, nil
}

func (st *Store) Get() Settings {
	st.mu.RLock()
	defer st.mu.RUnlock()
	return st.cur
}

// Set は、設定を確かめてから保存する（書きかけのファイルを残さないよう、一時ファイルから名前を変える）。
func (st *Store) Set(s Settings) error {
	if err := s.Validate(); err != nil {
		return err
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.path != "" {
		data, err := json.MarshalIndent(s, "", "  ")
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(st.path), 0o755); err != nil {
			return err
		}
		tmp, err := os.CreateTemp(filepath.Dir(st.path), ".settings-*.json")
		if err != nil {
			return err
		}
		defer os.Remove(tmp.Name())
		if _, err := tmp.Write(append(data, '\n')); err != nil {
			tmp.Close()
			return err
		}
		if err := tmp.Close(); err != nil {
			return err
		}
		if err := os.Rename(tmp.Name(), st.path); err != nil {
			return err
		}
	}
	st.cur = s
	return nil
}
