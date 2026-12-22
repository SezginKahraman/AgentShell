package lessons

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sample = "# Bilinen hatalar\n\n- Hata: `başlıksız satır okunmaz`\n\n```\n## Örnek\n- Hata: `kod blogu okunmaz`\n- Çözüm: yok\n```\n\n" +
	"## redis-master çözülmüyor\n- Hata: `lookup redis-master: no such host`\n- Çözüm: /etc/hosts'a ekle.\n  Sonra ikisini de yeniden başlat.\n- Ders: [ders](vault.md)\n\n" +
	"## Vault mühürlü\n- **Hata:** `Vault is sealed`\n- Hata: `Vault hala muhurlu`\n- Hata: `EOF`\n- Çözüm: Arayüzden aç.\n\n" +
	"## Çözümü yok\n- Hata: `yarım kayıt hatası`\n"

func TestParseReadsOnlyCompleteLessons(t *testing.T) {
	got := Parse(sample, "/kb/lessons")
	if len(got) != 2 {
		t.Fatalf("ders sayısı=%d: %+v", len(got), got)
	}
	if got[0].Doc != "/kb/lessons/vault.md" || got[0].Fix != "/etc/hosts'a ekle.\nSonra ikisini de yeniden başlat." {
		t.Fatalf("ilk ders: %+v", got[0])
	}
	if len(got[1].Signatures) != 2 {
		t.Fatalf("kısa imza yok sayılmalı: %+v", got[1].Signatures)
	}
}

func TestFindPrefersTheLastErrorAndIgnoresCaseColourAndSpacing(t *testing.T) {
	all := Parse(sample, "/kb")
	got := Find("vault IS  sealed\nara satır\n\x1b[31mdial tcp: lookup redis-master:\x1b[0m no such host\nson", all)
	if len(got) != 2 || got[0].Title != "redis-master çözülmüyor" || got[1].Title != "Vault mühürlü" {
		t.Fatalf("eşleşme: %+v", got)
	}
	if got[0].Line != "dial tcp: lookup redis-master: no such host" {
		t.Fatalf("satır=%q", got[0].Line)
	}
	for _, clean := range []string{"", "connection refused", "Exception: EOF"} {
		if m := Find(clean, all); m != nil {
			t.Fatalf("%q eşleşmemeli: %+v", clean, m)
		}
	}
}

func TestFilesWalksUpFromTheWorkingFolder(t *testing.T) {
	root := t.TempDir()
	deep := filepath.Join(root, "gateway", "cmd")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, SignatureFile)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(sample), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := Files(deep); len(got) != 1 || got[0] != path {
		t.Fatalf("dosyalar=%v", got)
	}
	if Files("") != nil || Files("gateway") != nil {
		t.Fatal("göreli klasör aranmamalı")
	}
	if got := Load(Files(deep)); len(got) != 2 || !strings.HasPrefix(got[0].Doc, filepath.Dir(path)) {
		t.Fatalf("dersler=%+v", got)
	}
}
