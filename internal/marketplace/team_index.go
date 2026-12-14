package marketplace

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"path"
	"strings"
	"sync"
	"unicode"
)

//go:embed index.schema.json
var indexSchemaJSON []byte

// IndexSchemaJSON gömülü dizin şemasını döner.
func IndexSchemaJSON() []byte { return append([]byte(nil), indexSchemaJSON...) }

var (
	indexSchemaOnce sync.Once
	indexSchemaRoot map[string]any
	indexSchemaErr  error
)

// maxIndexBytes index.yaml dosyasının üst sınırıdır; maxIndexEntries dizindeki en çok paket girdisidir.
const (
	maxIndexBytes   = 1 << 20
	maxIndexEntries = 500
)

// IndexEntry dizindeki bir paket girdisidir.
type IndexEntry struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Path    string `json:"path"`
	Digest  string `json:"digest"`
}

// Index bir ekip kayıt defterinin index.yaml içeriğidir.
type Index struct {
	Registry string       `json:"registry"`
	Packages []IndexEntry `json:"packages"`
}

// ParseIndex index.yaml metnini KATI ayrıştırır: bilinmeyen alan, yanlış tür ve geçersiz değer alan yolu ("packages[1].digest") ile sorun olur; en çok 500 girdi; yol depo içinde göreli ve
// temiz olmalı; aynı ad ve sürüm iki kez olamaz. Sorun varsa Index nil döner.
func ParseIndex(data []byte) (*Index, []Problem) {
	if len(data) > maxIndexBytes {
		return nil, []Problem{{Message: fmt.Sprintf("index.yaml en çok %d KiB olabilir", maxIndexBytes>>10)}}
	}
	doc, err := decodeGeneric(data)
	if err != nil {
		return nil, []Problem{{Message: strings.Replace(err.Error(), "bildirim", "index.yaml", 1)}}
	}
	indexSchemaOnce.Do(func() { indexSchemaErr = json.Unmarshal(indexSchemaJSON, &indexSchemaRoot) })
	if indexSchemaErr != nil {
		return nil, []Problem{{Message: "gömülü dizin şeması okunamadı: " + indexSchemaErr.Error()}}
	}
	checker := &checker{root: indexSchemaRoot}
	checker.check(indexSchemaRoot, doc, "")
	if len(checker.problems) > 0 {
		return nil, checker.problems
	}
	encoded, _ := json.Marshal(doc)
	var index Index
	if err = strictDecode(encoded, &index); err != nil {
		return nil, []Problem{{Message: "index.yaml okunamadı: " + err.Error()}}
	}
	var problems []Problem
	seen := map[string]int{}
	for i, entry := range index.Packages {
		pathField := fmt.Sprintf("packages[%d].path", i)
		if why := badIndexPath(entry.Path); why != "" {
			problems = append(problems, Problem{Path: pathField, Message: why})
		}
		key := entry.Name + "@" + entry.Version
		if first, dup := seen[key]; dup {
			problems = append(problems, Problem{Path: fmt.Sprintf("packages[%d]", i), Message: fmt.Sprintf("yinelenen girdi: %s %s (packages[%d] ile aynı)", entry.Name, entry.Version, first)})
		}
		seen[key] = i
	}
	if len(problems) > 0 {
		return nil, problems
	}
	return &index, nil
}

// badIndexPath bir dizin yolunun depo içinde kalmayan ya da güvenli olmayan bir yol olup olmadığını söyler (boş: geçerli).
func badIndexPath(p string) string {
	switch {
	case strings.ContainsFunc(p, func(r rune) bool { return unicode.IsControl(r) || r == '\\' }):
		return "yol denetim karakteri ya da ters bölü içeremez"
	case strings.HasPrefix(p, "/"):
		return "yol göreli olmalı (depo köküne göre)"
	}
	clean := path.Clean(p)
	switch {
	case clean == "." || clean == "":
		return "yol bir alt klasör olmalı (depo kökü paket olamaz)"
	case clean == ".." || strings.HasPrefix(clean, "../"):
		return "yol depo dışına çıkıyor"
	case clean != p:
		return fmt.Sprintf("yol temiz olmalı (%q yerine %q)", p, clean)
	}
	for _, part := range strings.Split(clean, "/") {
		if part == ".git" || part == "" {
			return "yol .git klasörüne değinemez"
		}
	}
	return ""
}
