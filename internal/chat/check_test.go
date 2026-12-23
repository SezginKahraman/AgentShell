package chat

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckIsReadOnlyAndNeedsAStructuredResult(t *testing.T) {
	dir := t.TempDir()
	run := func(reply string) (string, error) {
		_ = os.WriteFile(filepath.Join(dir, "reply"), []byte(reply), 0o644)
		_ = os.WriteFile(filepath.Join(dir, "claude"), []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > '"+dir+"/args'\ncat > '"+dir+"/prompt'\ncat '"+dir+"/reply'\n"), 0o755)
		checker := &Checker{Self: "/a b/agentshell", CLI: func(context.Context) (string, string, error) { return filepath.Join(dir, "claude"), "", nil }}
		pid := 0
		out, err := checker.Check(context.Background(), CheckSpec{SessionID: newUUID(), Cwd: dir, Title: "Takip", Prompt: "gizli soru", Schema: "{}", Started: func(p int) { pid = p }})
		if pid == 0 {
			t.Error("pid bildirilmedi")
		}
		return string(out), err
	}
	out, err := run(`{"is_error":false,"structured_output":{"outcome":"ok"}}`)
	if err != nil || out != `{"outcome":"ok"}` {
		t.Fatalf("%s %v", out, err)
	}
	args, _ := os.ReadFile(filepath.Join(dir, "args"))
	prompt, _ := os.ReadFile(filepath.Join(dir, "prompt"))
	if !strings.Contains(string(args), "--permission-mode=dontAsk") || !strings.Contains(string(args), `'/a b/agentshell' followup guard`) || strings.Contains(string(args), "gizli soru") || string(prompt) != "gizli soru" {
		t.Fatalf("args = %s prompt = %s", args, prompt)
	}
	for _, reply := range []string{`{"is_error":true,"result":"limit doldu","structured_output":{"outcome":"ok"}}`, `{"result":"bitti"}`, `{"structured_output":null}`, `metin`} {
		if _, err = run(reply); err == nil {
			t.Errorf("sonuçsuz kontrol başarılı sayıldı: %s", reply)
		}
	}
}
