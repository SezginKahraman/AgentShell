package agents

import "regexp"

// DefaultKeyPattern Jira iş anahtarını yakalar (ör. HOT-38017). Küçük harfli dal adları (hotel-wt-38017) eşleşmez.
var DefaultKeyPattern = regexp.MustCompile(`[A-Z][A-Z0-9]+-\d+`)

// ExtractKey metindeki ilk iş anahtarını döner, yoksa boş. pattern nil ise DefaultKeyPattern kullanılır.
func ExtractKey(text string, pattern *regexp.Regexp) string {
	if pattern == nil {
		pattern = DefaultKeyPattern
	}
	return pattern.FindString(text)
}

// ExtractValidKey metindeki anahtarlar arasında valid'den geçen ilkini döner (valid nil ise ilk anahtar); geçersiz adaylar atlanır, yoksa boş.
func ExtractValidKey(text string, valid func(string) bool) string {
	for _, key := range DefaultKeyPattern.FindAllString(text, -1) {
		if valid == nil || valid(key) {
			return key
		}
	}
	return ""
}
