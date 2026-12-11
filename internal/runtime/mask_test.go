package runtime

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agentshell/agentshell/internal/domain"
)

func TestMaskWriterEmitsImmediatelyAndHoldsOnlyAPatternPrefix(t *testing.T) {
	var out bytes.Buffer
	w := newMaskWriter(&out, maskPatterns([]string{"s3cr3tpw"}))
	// Gizli değerin öneki olmayan çıktı gecikmeden yazılır (sunucu "dinliyor" deyip susar: günlükte görünmeli).
	_, _ = w.Write([]byte("listening on :8080\n"))
	if out.String() != "listening on :8080\n" {
		t.Fatalf("gecikmesiz yazılmalı: %q", out.String())
	}
	// Sonu kalıp önekiyle biten çıktıda yalnız o önek tutulur.
	_, _ = w.Write([]byte("pw is s3c"))
	if out.String() != "listening on :8080\npw is " {
		t.Fatalf("yalnız önek tutulmalı: %q", out.String())
	}
	_, _ = w.Write([]byte("r3tpw!\n"))
	if out.String() != "listening on :8080\npw is •••!\n" {
		t.Fatalf("bölünmüş değer maskelenmeli: %q", out.String())
	}
	// Akış kalıp önekiyle biterse Close tutulan soneki olduğu gibi bırakır (gizli değer değil).
	_, _ = w.Write([]byte("tail s3c"))
	_ = w.Close()
	if !strings.HasSuffix(out.String(), "tail s3c") {
		t.Errorf("Close tutulanı bırakmalı: %q", out.String())
	}
}

func TestMaskOverlappingSecretsLeaveNoPartialRemainder(t *testing.T) {
	patterns := maskPatterns([]string{"abcd1234", "12345678"})
	if got := string(maskBytes([]byte("x abcd12345678 y"), patterns)); got != "x ••• y" {
		t.Errorf("kesişen değerler tek maskeye birleşmeli: %q", got)
	}
	// Uzun kalıp önce: kısa olan onun içinde kalırsa artık kalmaz.
	nested := maskPatterns([]string{"secretvalue", "cretva"})
	if got := string(maskBytes([]byte("a secretvalue b"), nested)); got != "a ••• b" {
		t.Errorf("%q", got)
	}
	if got := string(maskBytes([]byte("nothing here"), patterns)); got != "nothing here" {
		t.Errorf("%q", got)
	}
}

func TestDockerRunWriterMasksContainerLogLines(t *testing.T) {
	dir := t.TempDir()
	run := runForWriter(dir)
	out, err := openDockerRunWriter(run)
	if err != nil {
		t.Fatal(err)
	}
	out.masks = maskPatterns([]string{"s3cr3tpw"})
	_, _ = out.Write([]byte("[db] password=s3cr3tpw ready\n"))
	out.close()
	data := readFile(t, run.CombinedPath)
	if strings.Contains(data, "s3cr3tpw") || !strings.Contains(data, "password=••• ready") {
		t.Errorf("konteyner günlüğü maskelenmeli: %q", data)
	}
}

func runForWriter(dir string) *domain.Run {
	return &domain.Run{StdoutPath: filepath.Join(dir, "stdout.log"), StderrPath: filepath.Join(dir, "stderr.log"), CombinedPath: filepath.Join(dir, "combined.log")}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestMaskDefersAShortSecretThatIsAPrefixOfALongerOne(t *testing.T) {
	// "abcd1234" tek başına bir gizli değer ve "abcd1234wxyz"nin öz öneki: tamponun sonunda biterse hemen maskelenmez, uzun değer sonraki yazmada tamamlanabilir.
	patterns := maskPatterns([]string{"abcd1234", "abcd1234wxyz"})
	var out bytes.Buffer
	w := newMaskWriter(&out, patterns)
	_, _ = w.Write([]byte("x abcd1234"))
	if out.String() != "x " {
		t.Fatalf("kısa eşleşme ertelenmeli: %q", out.String())
	}
	_, _ = w.Write([]byte("wxyz!"))
	if out.String() != "x •••!" {
		t.Fatalf("uzun değer tamamen maskelenmeli, kuyruk açıkta kalmamalı: %q", out.String())
	}
	// Uzun değer gelmezse kısa olan devam eden yazmada maskelenir.
	out.Reset()
	w = newMaskWriter(&out, patterns)
	_, _ = w.Write([]byte("a abcd1234"))
	_, _ = w.Write([]byte(" b\n"))
	if out.String() != "a ••• b\n" {
		t.Fatalf("%q", out.String())
	}
	// Akış kısa değerle biterse Close maskeler.
	out.Reset()
	w = newMaskWriter(&out, patterns)
	_, _ = w.Write([]byte("end abcd1234"))
	_ = w.Close()
	if out.String() != "end •••" {
		t.Fatalf("%q", out.String())
	}
	// Başka bir kalıbın öneki olmayan kısa değer gecikmeden maskelenir.
	out.Reset()
	w = newMaskWriter(&out, maskPatterns([]string{"s3cr3tpw"}))
	_, _ = w.Write([]byte("pw=s3cr3tpw"))
	if out.String() != "pw=•••" {
		t.Fatalf("%q", out.String())
	}
}

func TestMaskMergesOverlappingMatchesButKeepsAdjacentOnesSeparate(t *testing.T) {
	patterns := maskPatterns([]string{"abcd1234", "wxyz5678"})
	if got := string(maskBytes([]byte("abcd1234wxyz5678"), patterns)); got != "••••••" {
		t.Errorf("bitişik ama üst üste binmeyen eşleşmeler ayrı maskelenir: %q", got)
	}
	overlap := maskPatterns([]string{"abcd1234", "12345678"})
	if got := string(maskBytes([]byte("abcd12345678"), overlap)); got != "•••" {
		t.Errorf("üst üste binenler birleşir: %q", got)
	}
}

func TestMaskCutsBackToTheMatchStartSoASecondSecretsPrefixSurvives(t *testing.T) {
	// "abcd1234" ve "34wxyz99": ikincinin öz öneki "34", birincinin İÇİNDE başlıyor. Kesim eşleşmenin başına çekilir; sonraki yazma ikisini tek maskede birleştirir.
	patterns := maskPatterns([]string{"abcd1234", "34wxyz99"})
	var out bytes.Buffer
	w := newMaskWriter(&out, patterns)
	_, _ = w.Write([]byte("x abcd1234"))
	if out.String() != "x " {
		t.Fatalf("eşleşme tamamen tutulmalı: %q", out.String())
	}
	_, _ = w.Write([]byte("wxyz99!"))
	if out.String() != "x •••!" {
		t.Fatalf("ikinci değerin kuyruğu açıkta kalmamalı: %q", out.String())
	}
	// Tamamlanmazsa ilk değer sonraki yazmada maskelenir.
	out.Reset()
	w = newMaskWriter(&out, patterns)
	_, _ = w.Write([]byte("x abcd1234"))
	_, _ = w.Write([]byte(" y\n"))
	if out.String() != "x ••• y\n" {
		t.Fatalf("%q", out.String())
	}
}

func TestMaskCoversJSONAndHTMLEscapedFormsAndTheTruncatedTail(t *testing.T) {
	secret := `pa"ss\w<d>&x`
	patterns := maskPatterns([]string{secret})
	jsonForm := `{"echo":"pa\"ss\\w<d>&x","escaped":"pa\"ss\\w<d>&x"}`
	if got := string(maskBytes([]byte(jsonForm), patterns)); strings.Contains(got, `ss\\w`) || strings.Count(got, "•••") != 2 {
		t.Errorf("JSON kaçışlı biçimler maskelenmeli: %s", got)
	}
	if got := string(maskBytes([]byte("<p>pa&#34;ss\\w&lt;d&gt;&amp;x</p>"), patterns)); !strings.Contains(got, "•••") {
		t.Errorf("HTML kaçışlı biçim maskelenmeli: %s", got)
	}
	// Gövde sınırda bir değeri ortadan böldüyse kuyruk maskelenir (kısa rastlantılar değil: en az 4 bayt).
	plain := maskPatterns([]string{"s3cr3tpw-long"})
	if got := maskTruncatedTail("body ... s3cr3tpw", plain); got != "body ... "+maskText {
		t.Errorf("kesik kuyruk maskelenmeli: %q", got)
	}
	if got := maskTruncatedTail("body ends s3c", plain); got != "body ends s3c" {
		t.Errorf("3 baytlık rastlantı maskelenmemeli: %q", got)
	}
	if got := maskTruncatedTail("nothing here", plain); got != "nothing here" {
		t.Errorf("%q", got)
	}
}

func TestMaskTruncatedTailMasksDownToOneByteForShortSecrets(t *testing.T) {
	short := maskPatterns([]string{"ab12cd"}) // 6 karakter: 8'den kısa
	if got := maskTruncatedTail("hello a", short); got != "hello "+maskText {
		t.Errorf("kısa değerde 1 baytlık kuyruk maskelenmeli: %q", got)
	}
	if got := maskTruncatedTail("hello ab12c", short); got != "hello "+maskText {
		t.Errorf("%q", got)
	}
	long := maskPatterns([]string{"ab12cdef34"}) // 10 karakter: en az 4 bayt aranır
	if got := maskTruncatedTail("hello a", long); got != "hello a" {
		t.Errorf("uzun değerde 1 baytlık rastlantı maskelenmemeli: %q", got)
	}
	if got := maskTruncatedTail("hello ab12", long); got != "hello "+maskText {
		t.Errorf("uzun değerde 4+ bayt maskelenir: %q", got)
	}
}
