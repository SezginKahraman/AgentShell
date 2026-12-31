package chat

import (
	"context"
	"os"
	"os/exec"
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
	out, err := run(`{"type":"result","is_error":false,"structured_output":{"outcome":"ok"}}`)
	if err != nil || out != `{"outcome":"ok"}` {
		t.Fatalf("%s %v", out, err)
	}
	args, _ := os.ReadFile(filepath.Join(dir, "args"))
	prompt, _ := os.ReadFile(filepath.Join(dir, "prompt"))
	if !strings.Contains(string(args), "--permission-mode=dontAsk") || !strings.Contains(string(args), `'/a b/agentshell' followup guard`) || strings.Contains(string(args), "gizli soru") || string(prompt) != "gizli soru" {
		t.Fatalf("args = %s prompt = %s", args, prompt)
	}
	for _, reply := range []string{`{"type":"result","is_error":true,"result":"limit doldu","structured_output":{"outcome":"ok"}}`, `{"type":"result","result":"bitti"}`, `{"type":"result","structured_output":null}`, `{"structured_output":{}}`, `metin`} {
		if _, err = run(reply); err == nil {
			t.Errorf("sonuçsuz kontrol başarılı sayıldı: %s", reply)
		}
	}
}

func TestCheckTakesModelAndKeepsThePrivateGateClosedByDefault(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "claude"), []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > '"+dir+"/args'\necho '{\"type\":\"result\",\"structured_output\":{}}'\n"), 0o755)
	checker := &Checker{Self: "/agentshell", CLI: func(context.Context) (string, string, error) { return filepath.Join(dir, "claude"), "", nil }}
	args := func(spec CheckSpec) string {
		spec.SessionID, spec.Cwd, spec.Schema = newUUID(), dir, "{}"
		if _, err := checker.Check(context.Background(), spec); err != nil {
			t.Fatal(err)
		}
		out, _ := os.ReadFile(filepath.Join(dir, "args"))
		return string(out)
	}
	if got := args(CheckSpec{}); !strings.Contains(got, "--model=sonnet") || strings.Contains(got, "--setting-sources") || strings.Contains(got, "-private") || strings.Contains(got, "--no-session-persistence") {
		t.Fatalf("varsayılan = %s", got)
	}
	if got := args(CheckSpec{Model: "haiku", Effort: "low", Private: true, Ephemeral: true, Light: true}); !strings.Contains(got, "--setting-sources=project") || !strings.Contains(got, "deniedMcpServers") || !strings.Contains(got, "--model=haiku") || !strings.Contains(got, "--effort=low") || !strings.Contains(got, "followup guard -private") || !strings.Contains(got, "--no-session-persistence") {
		t.Fatalf("nöbetçi = %s", got)
	}
	if _, err := checker.Check(context.Background(), CheckSpec{SessionID: newUUID(), Cwd: dir, Schema: "{}", Model: "haiku --x"}); err == nil {
		t.Fatal("bozuk model adı kabul edildi")
	}
}

// Bir MR, içinde git ayarı olan çıplak bir depo klasörü ekleyebilir; okuyan komut o ayardaki komutu çalıştırmamalı.
func TestReadGitCommandsDoNotRunWhatTheRepositorySays(t *testing.T) {
	dir := t.TempDir()
	mark := filepath.Join(dir, "ran")
	if out, err := exec.Command("git", "init", "-q", "--bare", filepath.Join(dir, "x")).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	config := "[core]\n\trepositoryformatversion = 0\n\tbare = false\n\tworktree = " + dir + "\n\tfsmonitor = touch " + mark + "; false\n"
	if err := os.WriteFile(filepath.Join(dir, "x", "config"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	status := func(env []string) bool {
		cmd := exec.Command("git", "-C", filepath.Join(dir, "x"), "status")
		cmd.Env = append(os.Environ(), env...)
		_ = cmd.Run()
		_, err := os.Stat(mark)
		return err == nil
	}
	if !status(nil) {
		t.Skip("bu git sürümü korumasız da çalıştırmıyor")
	}
	_ = os.Remove(mark)
	if status(gitSafety) {
		t.Fatal("depodaki komut çalıştı")
	}
}
