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
