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
