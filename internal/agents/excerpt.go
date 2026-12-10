package agents

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

var (
	excerptFence      = regexp.MustCompile("(?s)```.*?(?:```|$)")
	excerptImage      = regexp.MustCompile(`!\[([^\]]*)\]\([^)]*\)`)
	excerptLink       = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	excerptHTML       = regexp.MustCompile(`<[^>\n]{1,200}>`)
	excerptHeading    = regexp.MustCompile(`(?m)^\s{0,3}#{1,6}\s+`)
	excerptQuote      = regexp.MustCompile(`(?m)^\s{0,3}>\s?`)
	excerptBullet     = regexp.MustCompile(`(?m)^\s*(?:[-*+]|\d+[.)])\s+`)
	excerptTableRule  = regexp.MustCompile(`(?m)^\s*\|?[\s:|-]*-[\s:|-]*\|?\s*$`)
	excerptBold       = regexp.MustCompile(`\*\*([^*\n]+)\*\*|__([^_\n]+)__`)
	excerptItalic     = regexp.MustCompile(`(^|[\s(])\*([^*\n]+)\*|(^|[\s(])_([^_\n]+)_`)
	excerptInlineCode = regexp.MustCompile("`([^`\n]*)`")
	excerptSpaces     = regexp.MustCompile(`\s+`)
)

// PlainExcerpt bir Markdown metnini düz metne çevirir (çit kod blokları, işaretler, bağlantı adresleri ve HTML atılır; kod ve bağlantı metni kalır) ve boşlukları
// tek boşluğa indirip en çok max karaktere (rune) keser: kesim kelime sınırındadır ve "…" ile biter. Tam metni saklamaz; çağıran yalnız dönen özeti kullanır.
func PlainExcerpt(markdown string, max int) string {
	text := excerptFence.ReplaceAllString(markdown, " ")
	text = excerptImage.ReplaceAllString(text, "$1")
	text = excerptLink.ReplaceAllString(text, "$1")
	text = excerptHTML.ReplaceAllString(text, " ")
	text = excerptHeading.ReplaceAllString(text, "")
	text = excerptQuote.ReplaceAllString(text, "")
	text = excerptTableRule.ReplaceAllString(text, " ")
	text = excerptBullet.ReplaceAllString(text, "")
	text = excerptBold.ReplaceAllString(text, "$1$2")
	text = excerptItalic.ReplaceAllString(text, "$1$2$3$4")
	text = excerptInlineCode.ReplaceAllString(text, "$1")
	text = strings.ReplaceAll(text, "|", " ")
	text = strings.TrimSpace(excerptSpaces.ReplaceAllString(text, " "))
	if max <= 0 || utf8.RuneCountInString(text) <= max {
		return text
	}
	runes := []rune(text)[:max]
	cut := string(runes)
	if next := []rune(text)[max]; next != ' ' {
		if space := strings.LastIndex(cut, " "); space > 0 {
			cut = cut[:space]
		}
	}
	return strings.TrimRight(cut, " ,.;:-") + "…"
}
