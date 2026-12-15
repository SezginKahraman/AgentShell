package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

// `agentshell pkg` AGENTSHELL_URL ile verilen daemon'a ince bir istemcidir: çıkış kodları 0-4 ana programa aynen taşınır.
func TestPkgCommandUsesTheDaemonURLAndExitCodes(t *testing.T) {
	var paths []string
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		_, _ = io.WriteString(w, `{"name":"acme/x","version":"0.1.0","valid":true,"problems":[]}`)
	}))
	t.Setenv("AGENTSHELL_URL", daemon.URL)
	stdout := captureStdout(t, func() {
		if code := pkgCommand([]string{"validate", "acme/x", "--json"}); code != 0 {
			t.Errorf("çıkış 0 beklenir: %d", code)
		}
	})
	if len(paths) != 1 || paths[0] != "/api/marketplace/authoring/validate" || stdout == "" {
		t.Errorf("%v %q", paths, stdout)
	}
	if code := pkgCommand([]string{"validate"}); code != 2 {
		t.Errorf("kullanım hatası 2: %d", code)
	}
	daemon.Close()
	if code := pkgCommand([]string{"validate", "acme/x"}); code != 3 {
		t.Errorf("sunucu yokken 3: %d", code)
	}
}

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	original := os.Stdout
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = writer
	fn()
	_ = writer.Close()
	os.Stdout = original
	data, _ := io.ReadAll(reader)
	return string(data)
}
