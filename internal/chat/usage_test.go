package chat

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Satırlar gerçek stream-json çıktısının biçimindedir; kimlikler uydurmadır.
const sampleStream = `{"type":"system","subtype":"init","session_id":"s1"}
{"type":"rate_limit_event","rate_limit_info":{"status":"allowed_warning","resetsAt":1798894800,"rateLimitType":"seven_day","utilization":0.94,"unifiedWindows":{"five_hour":{"utilization":0.16,"resetsAt":1798735800},"seven_day":{"utilization":0.94,"resetsAt":1798894800}}},"session_id":"s1"}
{"type":"assistant","message":{"content":[{"type":"text","text":"a \"rate_limit_event\" and \"type\":\"result\""}]},"session_id":"s1"}
{"type":"result","subtype":"success","is_error":false,"total_cost_usd":0.0038829500000000005,"structured_output":{"ok":true},"modelUsage":{"claude-haiku-5-5":{"inputTokens":1212,"outputTokens":27,"cacheReadInputTokens":18665,"cacheCreationInputTokens":17808,"costUSD":0.0038829500000000005,"cacheCreationEphemeral5mInputTokens":0,"cacheCreationEphemeral1hInputTokens":17808}}}`

func fakeClaude(t *testing.T, dir, output string) string {
	t.Helper()
	path := filepath.Join(dir, "claude")
	_ = os.WriteFile(filepath.Join(dir, "reply"), []byte(output), 0o644)
	if err := os.WriteFile(path, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > '"+dir+"/args'\nenv > '"+dir+"/env'\ncat > /dev/null\ncat '"+dir+"/reply'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCheckReportsUsageAndLimitsEvenWhenTheCallFails(t *testing.T) {
	dir := t.TempDir()
	path := fakeClaude(t, dir, sampleStream)
	checker := &Checker{Self: "/agentshell", CLI: func(context.Context) (string, string, error) { return path, "", nil }}
	var used RunUsage
	check := func() (string, error) {
		out, err := checker.Check(context.Background(), CheckSpec{SessionID: newUUID(), Cwd: dir, Schema: "{}", Report: func(u RunUsage) { used = u }})
		return string(out), err
	}
	out, err := check()
	if err != nil || out != `{"ok":true}` {
		t.Fatalf("%s %v", out, err)
	}
	model := used.Models["claude-haiku-5-5"]
	if model.CacheWrite != 17808 || model.Output != 27 || math.Abs(model.Cost-0.00388295) > 1e-12 || used.Limits == nil || used.Limits.FiveHour.Used != 0.16 || used.Limits.SevenDay.ResetsAt.Unix() != 1798894800 {
		t.Fatalf("kullanım = %+v %+v", model, used.Limits)
	}
	args, _ := os.ReadFile(filepath.Join(dir, "args"))
	if !strings.Contains(string(args), "--output-format=stream-json\n--verbose") {
		t.Fatalf("args = %s", args)
	}
	fakeClaude(t, dir, strings.Split(sampleStream, "\n")[1]+"\n"+`{"type":"result","is_error":true,"result":"You've hit your session limit · resets 2:20pm (Europe/Istanbul)"}`+"\n")
	used = RunUsage{}
	if _, err = check(); err == nil || !strings.Contains(err.Error(), "hit your session limit · resets 2:20pm") || used.Limits == nil {
		t.Fatalf("limit hatası = %v %+v", err, used)
	}
}

func TestProbeAsksWithoutToolsInTheAccountFolder(t *testing.T) {
	dir, account, home := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "/baska")
	path := fakeClaude(t, dir, strings.Split(sampleStream, "\n")[1]) // sonuç satırı olmadan da limit okunur
	limits, err := Probe(context.Background(), path, account, dir)
	if err != nil || limits.SevenDay.Used != 0.94 {
		t.Fatalf("%+v %v", limits, err)
	}
	args, _ := os.ReadFile(filepath.Join(dir, "args"))
	env, _ := os.ReadFile(filepath.Join(dir, "env"))
	for _, want := range []string{"--model=haiku", "--tools\n\n", "--strict-mcp-config", "--no-session-persistence", "--setting-sources=project"} {
		if !strings.Contains(string(args), want) {
			t.Errorf("eksik %q: %s", want, args)
		}
	}
	if !strings.Contains(string(env), "CLAUDE_CONFIG_DIR="+account+"\n") {
		t.Fatal("hesap klasörü verilmedi")
	}
	if _, err = Probe(context.Background(), path, filepath.Join(home, ".claude"), dir); err != nil {
		t.Fatal(err)
	}
	if env, _ = os.ReadFile(filepath.Join(dir, "env")); strings.Contains(string(env), "CLAUDE_CONFIG_DIR=") {
		t.Fatal("varsayılan hesapta değişken verildi")
	}
}

func TestAccountNameIsTheEmailUserPartOnly(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	other := filepath.Join(home, ".claude-2")
	if err := os.MkdirAll(other, 0o700); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(home, ".claude.json"), []byte(`{"oauthAccount":{"emailAddress":"ilk@ornek.test"}}`), 0o600)
	_ = os.WriteFile(filepath.Join(other, ".claude.json"), []byte(`{"oauthAccount":{"emailAddress":"ikinci@ornek.test"}}`), 0o600)
	if got := AccountName(filepath.Join(home, ".claude")); got != "ilk" {
		t.Errorf("varsayılan = %q", got)
	}
	if got := AccountName(other); got != "ikinci" {
		t.Errorf("ikinci = %q", got)
	}
	if got := AccountName(filepath.Join(home, ".claude-3")); got != "claude-3" {
		t.Errorf("okunamayan = %q", got)
	}
}
