package domain

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	// similarEnough iki uzun metnin aynı mesaj sayıldığı orandır. Gerçek mesajlarla ölçüldü (Aralık 2026): düzeltilip yeniden yazılan mesaj 0,76, aynı
	// kişiye giden ilgisiz mesajlar en çok 0,57.
	similarEnough = 0.65
	// similarMinRunes bundan kısa metinler ("eline sağlık abi") yalnız birebir aynıysa eşleşir.
	similarMinRunes = 40
)

var similarNoise = regexp.MustCompile(`<[^>]*>|[^\p{L}\p{N}\s]`)

func similarNormal(text string) string {
	return strings.Join(strings.Fields(similarNoise.ReplaceAllString(FoldNickname(text), " ")), " ")
}

func trigrams(text string) map[string]bool {
	runes, out := []rune(text), map[string]bool{}
	for i := 0; i+3 <= len(runes); i++ {
		out[string(runes[i:i+3])] = true
	}
	return out
}

// SimilarText iki mesajın aynı şeyi söyleyen kopyalar olup olmadığını harf üçlülerinin örtüşmesiyle söyler.
func SimilarText(a, b string) bool {
	a, b = similarNormal(a), similarNormal(b)
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	if utf8.RuneCountInString(a) < similarMinRunes || utf8.RuneCountInString(b) < similarMinRunes {
		return false
	}
	left, right := trigrams(a), trigrams(b)
	both := 0
	for gram := range left {
		if right[gram] {
			both++
		}
	}
	return float64(2*both)/float64(len(left)+len(right)) >= similarEnough
}
