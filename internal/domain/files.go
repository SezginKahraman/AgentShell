package domain

import (
	"path/filepath"
	"regexp"
	"strings"
)

// FileLinePrefix mesaja eklenen dosyanın satır başıdır. Satır dosyanın tam yolunu taşır: ajan onu Read ile açar, panel küçük resim olarak gösterir.
const FileLinePrefix = "Ekli dosya: "

// MaxFileLines bir mesajdaki en çok dosyadır.
const MaxFileLines = 10

var (
	fileIDPattern   = regexp.MustCompile(`^[a-f0-9]{8}$`)
	fileNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,79}$`)
	fileNameJunk    = regexp.MustCompile(`[^a-z0-9._-]+`)
	fileNameMarks   = regexp.MustCompile(`\p{Mn}+`) // macOS "ü" harfini u ve ayrı bir işaret olarak yazar
)

// ValidFileRef adresteki kimlik ve adın bizim verdiğimiz biçimde olduğunu söyler; yol ayıracı ve ".." geçemez.
func ValidFileRef(id, name string) bool {
	return fileIDPattern.MatchString(id) && fileNamePattern.MatchString(name)
}

// CleanFileName dosya adını yolda boşluksuz durabilen kısa bir ada çevirir ve uzantısını korur. Ad küçük harflidir: büyük küçük harf ve rakam karışan uzun
// ad gizli değer sanılıp mesajda "***" olurdu (agents.RedactText).
func CleanFileName(name string) string {
	name = fileNameJunk.ReplaceAllString(strings.ToLower(turkishASCII.Replace(fileNameMarks.ReplaceAllString(filepath.Base(name), ""))), "-")
	ext := filepath.Ext(name)
	if len(ext) > 12 {
		ext = ""
	}
	base := strings.Trim(strings.TrimSuffix(name, ext), "-._")
	if len(base) > 60 {
		base = strings.TrimRight(base[:60], "-._")
	}
	if base == "" {
		base = "dosya"
	}
	return base + strings.TrimRight(ext, "-._")
}

// SplitFileLines metnin sonundaki, dir altına yüklenmiş dosyaları gösteren satırları ayırır; uzunluk sınırı yalnız kullanıcının yazdığı kısma uygulanır.
func SplitFileLines(text, dir string) (string, []string) {
	lines := strings.Split(text, "\n")
	at := len(lines)
	for at > 0 && isFileLine(lines[at-1], dir) {
		at--
	}
	return strings.TrimSpace(strings.Join(lines[:at], "\n")), lines[at:]
}

// TextWithFileNames mesajı başlık olarak okunur kılar: dosya satırlarının yerine yalnız adları kalır.
func TextWithFileNames(text, dir string) string {
	written, files := SplitFileLines(text, dir)
	for _, line := range files {
		written += "\n" + filepath.Base(line)
	}
	return strings.TrimSpace(written)
}

func isFileLine(line, dir string) bool {
	path, ok := strings.CutPrefix(line, FileLinePrefix)
	if !ok {
		return false
	}
	folder, name := filepath.Split(path)
	id := filepath.Base(folder)
	return ValidFileRef(id, name) && path == filepath.Join(dir, id, name)
}
