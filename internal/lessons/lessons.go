// Package lessons bilinen hataları (.claude/lessons/error-signatures.md) okur ve bir hata çıktısıyla eşleştirir.
package lessons

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// SignatureFile çalışma klasöründen yukarı doğru her klasörde aranan dosyadır.
const SignatureFile = ".claude/lessons/error-signatures.md"

const (
	minSignature = 8 // daha kısa metin (ör. "EOF") her çıktıda geçer, yok sayılır
	maxMatches   = 3
	maxFix       = 600
	maxLine      = 300
	maxFileBytes = 1 << 20
)

// Lesson dosyadaki bir başlıktır: Signatures'tan herhangi biri çıktıda geçerse hata bilinen bir hatadır.
type Lesson struct {
	Title      string
	Signatures []string
	Fix        string
	Doc        string // dersin tam yolu; boş olabilir
}

// Match çıktıda bulunan bir derstir. Line imzanın geçtiği son satırdır.
type Match struct {
	Title string `json:"title"`
	Fix   string `json:"fix"`
	Doc   string `json:"doc,omitempty"`
	Line  string `json:"line"`
}

// Files cwd'den köke doğru var olan ders dosyalarını, yakın olan önde olmak üzere döner.
func Files(cwd string) []string {
	if !filepath.IsAbs(cwd) {
		return nil
	}
	var files []string
	for dir := filepath.Clean(cwd); ; dir = filepath.Dir(dir) {
		path := filepath.Join(dir, SignatureFile)
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Size() <= maxFileBytes {
			files = append(files, path)
		}
		if dir == filepath.Dir(dir) {
			return files
		}
	}
}

// Load dosyaları okur; okunamayan dosya atlanır.
func Load(files []string) []Lesson {
	var all []Lesson
	for _, path := range files {
		if data, err := os.ReadFile(path); err == nil {
			all = append(all, Parse(string(data), filepath.Dir(path))...)
		}
	}
	return all
}

var field = regexp.MustCompile(`^[-*]\s+\**(Hata|Error|Çözüm|Fix|Ders|Lesson)\**:\**\s*(.*)$`)
var link = regexp.MustCompile(`^\[[^\]]*\]\(([^)]+)\)$`)

// Parse "## başlık" altındaki "- Hata:", "- Çözüm:" ve "- Ders:" satırlarını okur. Hata birden çok olabilir.
// İmzası ya da çözümü olmayan başlık atlanır. Kod bloğunun içi okunmaz.
func Parse(text, dir string) []Lesson {
	var out []Lesson
	var current *Lesson
	inFix, fenced := false, false
	flush := func() {
		if current != nil && len(current.Signatures) > 0 && current.Fix != "" {
			current.Fix = clip(current.Fix, maxFix)
			out = append(out, *current)
		}
		current = nil
	}
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "```") {
			fenced, inFix = !fenced, false
			continue
		}
		if fenced {
			continue
		}
		if strings.HasPrefix(line, "#") {
			flush()
			inFix = false
			if title, ok := strings.CutPrefix(line, "## "); ok {
				current = &Lesson{Title: strings.TrimSpace(title)}
			}
			continue
		}
		if current == nil {
			continue
		}
		m := field.FindStringSubmatch(line)
		if m == nil {
			if inFix && line != "" && raw != strings.TrimLeft(raw, " \t") {
				current.Fix += "\n" + line // girintili devam satırı
			} else {
				inFix = false
			}
			continue
		}
		inFix = false
		value := strings.TrimSpace(m[2])
		switch m[1] {
		case "Hata", "Error":
			if len(value) > 1 && strings.HasPrefix(value, "`") && strings.HasSuffix(value, "`") {
				value = strings.TrimSpace(strings.Trim(value, "`"))
			}
			if utf8.RuneCountInString(value) >= minSignature {
				current.Signatures = append(current.Signatures, value)
			}
		case "Çözüm", "Fix":
			current.Fix, inFix = value, true
		case "Ders", "Lesson":
			value = strings.Trim(value, "`")
			if l := link.FindStringSubmatch(value); l != nil {
				value = l[1]
			}
			if value != "" && !filepath.IsAbs(value) {
				value = filepath.Join(dir, value)
			}
			current.Doc = value
		}
	}
	flush()
	return out
}

var ansi = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)

// Find çıktıda geçen dersleri döner: çıktının sonuna en yakın olan önde, en çok üç tane.
func Find(output string, all []Lesson) []Match {
	if len(all) == 0 || strings.TrimSpace(output) == "" {
		return nil
	}
	lines := strings.Split(ansi.ReplaceAllString(output, ""), "\n")
	folded := make([]string, len(lines))
	for i, line := range lines {
		folded[i] = fold(line)
	}
	type hit struct {
		at    int
		match Match
	}
	var hits []hit
	for _, lesson := range all {
		at := -1
		for _, signature := range lesson.Signatures {
			want := fold(signature)
			for i := len(folded) - 1; i > at; i-- {
				if strings.Contains(folded[i], want) {
					at = i
				}
			}
		}
		if at < 0 || slices.ContainsFunc(hits, func(h hit) bool { return h.match.Title == lesson.Title }) {
			continue
		}
		hits = append(hits, hit{at, Match{Title: lesson.Title, Fix: lesson.Fix, Doc: lesson.Doc, Line: clip(strings.TrimSpace(lines[at]), maxLine)}})
	}
	slices.SortStableFunc(hits, func(a, b hit) int { return b.at - a.at })
	var out []Match
	for _, h := range hits[:min(len(hits), maxMatches)] {
		out = append(out, h.match)
	}
	return out
}

// fold büyük/küçük harf ve boşluk farkını siler.
func fold(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
