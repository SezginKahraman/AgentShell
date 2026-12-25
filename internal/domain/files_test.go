package domain

import (
	"strings"
	"testing"
)

func TestCleanFileNameIsSafeInAPath(t *testing.T) {
	for given, want := range map[string]string{
		"Ekran Görüntüsü 2026-12-25 10.41.png": "ekran-goruntusu-2026-12-25-10.41.png",
		"../../etc/passwd":                     "passwd",
		".env":                                 "dosya.env",
		"go\u0308ru\u0308ntu\u0308.png":        "goruntu.png",
		"ŞEMA İ.PDF":                           "sema-i.pdf",
		"日本.txt":                               "dosya.txt",
		"":                                     "dosya",
		"..":                                   "dosya",
		strings.Repeat("a", 200) + ".csv":      strings.Repeat("a", 60) + ".csv",
	} {
		got := CleanFileName(given)
		if got != want {
			t.Errorf("CleanFileName(%q) = %q, want %q", given, got, want)
		}
		if !ValidFileRef("0a1b2c3d", got) {
			t.Errorf("%q adreste kullanılamıyor", got)
		}
	}
	for _, bad := range [][2]string{{"..", "a.png"}, {"0a1b2c3d", "../a.png"}, {"0a1b2c3d", ".."}, {"0A1B2C3D", "a.png"}, {"0a1b2c3d", ""}} {
		if ValidFileRef(bad[0], bad[1]) {
			t.Errorf("%v kabul edildi", bad)
		}
	}
}

func TestTextWithFileNames(t *testing.T) {
	if got := TextWithFileNames(FileLinePrefix+"/d/0a1b2c3d/ekran.png", "/d"); got != "ekran.png" {
		t.Fatalf("%q", got)
	}
}

func TestSplitFileLinesTakesOnlyOurFilesAtTheEnd(t *testing.T) {
	png, pdf := FileLinePrefix+"/data/files/0a1b2c3d/b.png", FileLinePrefix+"/data/files/0a1b2c3e/c.pdf"
	for given, want := range map[string]struct {
		text  string
		files int
	}{
		"Şuna bak\n" + png + "\nsonra\n\n" + png + "\n" + pdf: {"Şuna bak\n" + png + "\nsonra", 2},
		png:                            {"", 1},
		FileLinePrefix + "/etc/passwd": {FileLinePrefix + "/etc/passwd", 0},
		FileLinePrefix + "/data/files/0a1b2c3d/../x/b.png":      {FileLinePrefix + "/data/files/0a1b2c3d/../x/b.png", 0},
		FileLinePrefix + "/data/files/0a1b2c3d/b.png uzun yazı": {FileLinePrefix + "/data/files/0a1b2c3d/b.png uzun yazı", 0},
	} {
		if text, files := SplitFileLines(given, "/data/files"); text != want.text || len(files) != want.files {
			t.Errorf("%q: %q %q", given, text, files)
		}
	}
}
