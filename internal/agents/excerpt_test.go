package agents

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestPlainExcerptStripsMarkdown(t *testing.T) {
	for name, tc := range map[string]struct{ in, want string }{
		"kalın ve italik":  {"Bu **kalın** ve *italik* ve __altçizgili__ metin", "Bu kalın ve italik ve altçizgili metin"},
		"satır içi kod":    {"`go test` komutunu çalıştır", "go test komutunu çalıştır"},
		"başlık":           {"## Özet\n\nİş bitti.", "Özet İş bitti."},
		"liste":            {"- bir\n- iki\n1. üç", "bir iki üç"},
		"bağlantı":         {"[HOT-1](https://jira/HOT-1) açık ve ![şema](x.png) var", "HOT-1 açık ve şema var"},
		"çit kod bloğu":    {"Önce:\n```go\nfmt.Println(1)\n```\nSonra bitti.", "Önce: Sonra bitti."},
		"alıntı ve tablo":  {"> not\n\n| a | b |\n|---|---|\n| 1 | 2 |", "not a b 1 2"},
		"html":             {"<b>kalın</b> metin<br/>devam", "kalın metin devam"},
		"boşluk toplanır":  {"  çok   boşluk \n\n\n var  ", "çok boşluk var"},
		"kelime içi alt _": {"snake_case_name kalır", "snake_case_name kalır"},
		"yalnız kod":       {"```\nx\n```", ""},
	} {
		if got := PlainExcerpt(tc.in, 220); got != tc.want {
			t.Errorf("%s: %q, beklenen %q", name, got, tc.want)
		}
	}
}

func TestPlainExcerptTruncatesOnWordBoundaryWithEllipsis(t *testing.T) {
	long := strings.Repeat("kelime ", 100)
	got := PlainExcerpt(long, 220)
	if utf8.RuneCountInString(got) > 221 || !strings.HasSuffix(got, "…") || strings.HasSuffix(strings.TrimSuffix(got, "…"), " ") {
		t.Fatalf("kesim: %q (%d)", got, utf8.RuneCountInString(got))
	}
	if strings.Contains(got, "kelim…") {
		t.Fatalf("kelime ortasından kesilmemeli: %q", got)
	}
	// Çok baytlı karakterler bölünmez.
	turkish := strings.Repeat("şğüöçı ", 80)
	if got := PlainExcerpt(turkish, 50); !utf8.ValidString(got) || utf8.RuneCountInString(got) > 51 {
		t.Fatalf("çok baytlı: %q", got)
	}
	// Kısa metin olduğu gibi kalır.
	if got := PlainExcerpt("kısa", 220); got != "kısa" {
		t.Fatalf("kısa: %q", got)
	}
	// Boşluksuz dev kelime yine de kesilir.
	if got := PlainExcerpt(strings.Repeat("a", 500), 220); utf8.RuneCountInString(got) != 221 {
		t.Fatalf("dev kelime: %d", utf8.RuneCountInString(got))
	}
}
