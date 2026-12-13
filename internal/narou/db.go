// Package narou は、narou.rb の保存フォルダ（小説データ）を読み書きする。
package narou

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Novel は、narou.rb のデータベース（.narou/database.yaml）の 1 件。
type Novel struct {
	ID        int
	Title     string
	Author    string
	Sitename  string
	FileTitle string
	TocURL    string
	UseSubdir bool
	// Dir は、小説のフォルダの絶対パス（root/小説データ/<サイト>/[<サブフォルダ>/]<file_title>）。
	Dir string
}

// ArchiveDirName は、narou.rb が小説を保存するフォルダの名前。
const ArchiveDirName = "小説データ"

// Load は、root（narou.rb の作業フォルダ）の .narou/database.yaml を読む。
// database.yaml は Ruby の YAML.dump で書かれ、キーは小説の ID（整数）。
func Load(root string) ([]Novel, error) {
	raw, err := os.ReadFile(filepath.Join(root, ".narou", "database.yaml"))
	if err != nil {
		return nil, err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("database.yaml を読めません: %w", err)
	}
	if len(doc.Content) == 0 {
		return nil, nil
	}
	top := doc.Content[0]
	if top.Kind != yaml.MappingNode {
		return nil, errors.New("database.yaml の形が想定と違います（マップではない）")
	}
	archive := filepath.Join(root, ArchiveDirName)
	var novels []Novel
	for i := 0; i+1 < len(top.Content); i += 2 {
		id, err := strconv.Atoi(top.Content[i].Value)
		if err != nil {
			continue
		}
		f := fields(top.Content[i+1])
		n := Novel{
			ID:        id,
			Title:     f["title"],
			Author:    f["author"],
			Sitename:  f["sitename"],
			FileTitle: f["file_title"],
			TocURL:    f["toc_url"],
			UseSubdir: f["use_subdirectory"] == "true",
		}
		if n.FileTitle == "" {
			n.FileTitle = n.Title // narou.rb の互換性のための扱いと同じ
		}
		if n.Sitename == "" || n.FileTitle == "" {
			continue
		}
		dir, err := novelDir(archive, n)
		if err != nil {
			continue
		}
		n.Dir = dir
		novels = append(novels, n)
	}
	sort.Slice(novels, func(a, b int) bool { return novels[a].ID < novels[b].ID })
	return novels, nil
}

// fields は、マップのうち文字列などのスカラーの値だけを取り出す。
func fields(m *yaml.Node) map[string]string {
	out := map[string]string{}
	if m.Kind != yaml.MappingNode {
		return out
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		k, v := m.Content[i], m.Content[i+1]
		if v.Kind == yaml.ScalarNode {
			out[k.Value] = v.Value
		}
	}
	return out
}

// subdirName は、narou.rb の Downloader.create_subdirecotry_name と同じ。
func subdirName(fileTitle string) string {
	r := []rune(fileTitle)
	if strings.HasPrefix(fileTitle, "n") {
		r = r[1:]
	}
	if len(r) > 2 {
		r = r[:2]
	}
	return strings.TrimSpace(string(r))
}

// novelDir は、小説のフォルダを組み立て、archive の外を指さないことを確かめる。
func novelDir(archive string, n Novel) (string, error) {
	parts := []string{archive, n.Sitename}
	if n.UseSubdir {
		parts = append(parts, subdirName(n.FileTitle))
	}
	parts = append(parts, n.FileTitle)
	dir := filepath.Join(parts...)
	rel, err := filepath.Rel(archive, dir)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return "", fmt.Errorf("保存フォルダの外を指しています: %s", dir)
	}
	return dir, nil
}
