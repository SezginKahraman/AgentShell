package agents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadAppTakesTheLastWindowAndSkipsTheBackground(t *testing.T) {
	line := func(entrypoint string) string { return `{"type":"user","entrypoint":"` + entrypoint + `"}` + "\n" }
	filler := strings.Repeat(`{"type":"user","message":{"content":"\"entrypoint\":\"claude-desktop\""}}`+"\n", 2000)
	for name, test := range map[string]struct{ body, want string }{
		"tek":                 {line("claude-desktop"), "desktop"},
		"sonradan taşınan":    {line("claude-vscode") + line("claude-desktop"), "desktop"},
		"arka planda sürülen": {line("claude-vscode") + line("sdk-cli"), "vscode"},
		"alan yalnız başta":   {line("claude-vscode") + filler, "vscode"},
		"terminal":            {line("cli"), "terminal"},
		"panel":               {line("sdk-cli"), ""},
	} {
		path := filepath.Join(t.TempDir(), "x.jsonl")
		if err := os.WriteFile(path, []byte(test.body), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := ReadApp(path); got != test.want {
			t.Errorf("%s: %q, beklenen %q", name, got, test.want)
		}
	}
	// Sohbet başka uygulamada sürünce saklanan sonuç kullanılmaz.
	path := filepath.Join(t.TempDir(), "x.jsonl")
	for _, body := range []string{line("claude-vscode"), line("claude-vscode") + line("claude-desktop")} {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := ReadApp(path); got != map[bool]string{true: "desktop", false: "vscode"}[strings.Contains(body, "desktop")] {
			t.Errorf("değişen dosya: %q", got)
		}
	}
	if got := ReadApp("/yok.jsonl"); got != "" {
		t.Errorf("olmayan dosya: %q", got)
	}
}
