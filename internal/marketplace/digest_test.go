package marketplace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDigestIsStableAndCoversPathsAndContents(t *testing.T) {
	a := writePackage(t, map[string]string{"a.txt": "1", "b/c.txt": "2"})
	b := writePackage(t, map[string]string{"b/c.txt": "2", "a.txt": "1"})
	da, err := Digest(a)
	if err != nil {
		t.Fatal(err)
	}
	db, _ := Digest(b)
	if da != db || !strings.HasPrefix(da, "sha256:") || len(da) != len("sha256:")+64 {
		t.Fatalf("özet: %s %s", da, db)
	}
	// İçerik, ad ve sınır değişikliği özeti değiştirir.
	for name, files := range map[string]map[string]string{
		"içerik":   {"a.txt": "1", "b/c.txt": "3"},
		"ad":       {"a.txt": "1", "b/d.txt": "2"},
		"sınır":    {"a.txt": "12", "b/c.txt": ""},
		"ek dosya": {"a.txt": "1", "b/c.txt": "2", "z": ""},
	} {
		other, _ := Digest(writePackage(t, files))
		if other == da {
			t.Errorf("%s değişikliği özeti değiştirmeli", name)
		}
	}
	// .git ve .DS_Store özete girmez.
	noisy := writePackage(t, map[string]string{"a.txt": "1", "b/c.txt": "2", ".DS_Store": "x", ".git/HEAD": "ref"})
	if got, _ := Digest(noisy); got != da {
		t.Errorf("artıklar özeti değiştirmemeli")
	}
}

func TestDigestRejectsSymlinksAndMissingDirs(t *testing.T) {
	dir := writePackage(t, map[string]string{"a.txt": "1"})
	if err := os.Symlink(filepath.Join(dir, "a.txt"), filepath.Join(dir, "l")); err != nil {
		t.Fatal(err)
	}
	if _, err := Digest(dir); err == nil || !strings.Contains(err.Error(), "sembolik bağ kabul edilmez: l") {
		t.Fatalf("bağ: %v", err)
	}
	if _, err := Digest(filepath.Join(dir, "yok")); err == nil {
		t.Fatal("olmayan klasör hata olmalı")
	}
}

func TestDigestCoversDotFilesByTheirRealNames(t *testing.T) {
	// Baştaki nokta düşmemeli: ".dockerignore" özete ".dockerignore" olarak girer ve okunabilir.
	dir := writePackage(t, map[string]string{"a.txt": "1", ".dockerignore": "x", "sub/.hidden": "y"})
	before, err := Digest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, ".dockerignore"), []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	if after, _ := Digest(dir); after == before {
		t.Error("nokta ile başlayan dosya özete girmeli")
	}
}
