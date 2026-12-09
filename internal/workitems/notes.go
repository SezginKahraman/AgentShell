package workitems

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/agentshell/agentshell/internal/agents"
)

// noteReadLimit bir notun başından en çok okunan bayttır: yalnız YAML başlığı ve ilk "# " satırı aranır.
const noteReadLimit = 4096

// NoteItem not klasöründeki bir dosyadan çıkan maddedir. Name dosya adıdır (.md olmadan).
type NoteItem struct {
	Key   string
	Title string
	Name  string
}

// ScanNotes dir içindeki "<ANAHTAR> <sözcükler>.md" dosyalarını tarar (alt klasörler, ör. arsiv, atlanır). Anahtar dosya adının
// başındaki agents.DefaultKeyPattern eşleşmesidir; anahtarsız dosyalar yok sayılır. Başlık, YAML başlığı atlandıktan sonraki ilk
// "# " satırıdır (baştaki anahtar ve "·" gibi bir ayırıcı atılır); yoksa dosya adındaki sözcükler. Her dosyanın yalnız ilk 4 KiB'ı
// okunur. Klasör yoksa boş küme ve hata yoktur. Aynı anahtar birden çok dosyada geçerse adı alfabetik ilk olan seçilir.
func ScanNotes(dir string) (map[string]NoteItem, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]NoteItem{}, nil
	}
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".md") {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	notes := map[string]NoteItem{}
	for _, file := range names {
		name := strings.TrimSuffix(file, ".md")
		loc := agents.DefaultKeyPattern.FindStringIndex(name)
		if loc == nil || loc[0] != 0 {
			continue
		}
		key := name[:loc[1]]
		if _, taken := notes[key]; taken {
			continue
		}
		title := headingTitle(filepath.Join(dir, file), key)
		if title == "" {
			title = strings.TrimSpace(name[loc[1]:])
		}
		notes[key] = NoteItem{Key: key, Title: title, Name: name}
	}
	return notes, nil
}

// headingTitle dosyanın ilk 4 KiB'ında YAML başlığını atlayıp ilk "# " satırını bulur ve baştaki anahtarı ile ayırıcıyı atar.
func headingTitle(path, key string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	head, _ := io.ReadAll(io.LimitReader(f, noteReadLimit))
	text := string(head)
	if strings.HasPrefix(text, "---\n") || strings.HasPrefix(text, "---\r\n") {
		end := bytes.Index(head[3:], []byte("\n---"))
		if end < 0 {
			return "" // YAML başlığı 4 KiB içinde kapanmıyor
		}
		text = string(head[3+end+len("\n---"):])
	}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, "\r")
		if !strings.HasPrefix(line, "# ") {
			continue
		}
		title := strings.TrimSpace(strings.TrimPrefix(line, "# "))
		if strings.HasPrefix(title, key) {
			title = strings.TrimLeft(strings.TrimSpace(strings.TrimPrefix(title, key)), "\u00b7-:\u2013\u2014/ ")
			title = strings.TrimSpace(title)
		}
		return title
	}
	return ""
}
