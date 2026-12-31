package domain

import (
	"math"
	"testing"
)

// Sayılar gerçek bir stream-json result satırının modelUsage alanının biçimindedir.
func TestPriceTableMatchesTheCostClaudeReports(t *testing.T) {
	got := ModelCost("claude-haiku-5-5", TokenCounts{Input: 1212, Output: 27, CacheRead: 18665, Write1h: 17808})
	if math.Abs(got-0.00388295) > 1e-12 {
		t.Fatalf("haiku = %.10f", got)
	}
	for model, want := range map[string]float64{
		"claude-sonnet-5-6":       2 + 10 + 2.5 + 4 + 0.10,
		"claude-opus-5-5":         4 + 20 + 5 + 8 + 0.20,
		"claude-fable-5-2":        8 + 40 + 10 + 16 + 0.20,
		"claude-bilinmeyen-9":     2 + 10 + 2.5 + 4 + 0.10,
		"claude-haiku-5-5-200000": (0.10 + 0.50 + 0.125 + 0.2 + 0.01) * 5,
	} {
		m := TokenCounts{Input: 1e6, Output: 1e6, Write5m: 1e6, Write1h: 1e6, CacheRead: 1e6}
		if got = ModelCost(model, m); math.Abs(got-want) > 1e-9 {
			t.Errorf("%s = %v, beklenen %v", model, got, want)
		}
	}
	if long, short := ModelCost("claude-haiku-5-5", TokenCounts{Input: 100_001}), ModelCost("claude-haiku-5-5", TokenCounts{Input: 100_000}); math.Abs(long/short-5) > 0.001 {
		t.Fatalf("100K üstü haiku = %v / %v", long, short)
	}
}

func TestModelNamesDropDateAndContextSuffixes(t *testing.T) {
	for id, want := range map[string]string{"claude-opus-5-6": "Opus 5.6", "claude-haiku-5-5-20260101": "Haiku 5.5", "claude-opus-5-5[1m]": "Opus 5.5", "gpt-x": "gpt-x"} {
		if got := ModelName(CanonicalModel(id)); got != want {
			t.Errorf("%s = %q, beklenen %q", id, got, want)
		}
	}
}

func TestSearchFoldsTurkishLettersAndMatchesWordStarts(t *testing.T) {
	for text, query := range map[string]string{"Ödeme alındı": "odeme ALINDI", "İnternal hata": "internal", "ışık Şube": "isik sube", "HOT-41583 açık": "hot 41583", "ödemeler": "Ödeme"} {
		q := NewSearchQuery(query)
		if !q.All(q.Match(text)) {
			t.Errorf("%q, %q içinde bulunamadı", query, text)
		}
	}
	q := NewSearchQuery("ödeme")
	if m := q.Match("ödemeler geldi"); !q.All(m) || q.AllExact(m) {
		t.Fatalf("sözcük başı = %+v", m)
	}
	if q.All(q.Match("yeniödeme")) {
		t.Fatal("sözcük ortası eşleşti")
	}
	if len(NewSearchQuery("a").Terms) != 0 || len(NewSearchQuery(" -- ").Terms) != 0 {
		t.Fatal("tek harflik ya da boş sorgu arandı")
	}
}
