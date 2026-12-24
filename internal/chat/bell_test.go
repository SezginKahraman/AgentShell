package chat

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// fakeBellCLI argümanlarını yazan ve hazır yanıt veren bir claude taklididir.
func fakeBellCLI(t *testing.T, reply string) (*Bell, string) {
	t.Helper()
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".claude", "sessions"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, text string, mode os.FileMode) string {
		path := filepath.Join(home, name)
		if err := os.WriteFile(path, []byte(text), mode); err != nil {
			t.Fatal(err)
		}
		return path
	}
	write(".claude/sessions/7.json", `{"sessionId":"s1","messagingSocketPath":"/tmp/x/7.sock"}`, 0o644)
	write(".claude/sessions/8.json", `{"sessionId":"baska","messagingSocketPath":"/tmp/x/8.sock"}`, 0o644)
	write("list.json", `[{"pid":7,"sessionId":"s1","status":"idle"},{"pid":8,"sessionId":"s2","status":"busy"},{"sessionId":"s3","state":"blocked"}]`, 0o644)
	write("reply.json", reply, 0o644)
	cli := write("claude", "#!/bin/sh\ncd \"$(dirname \"$0\")\"\nif [ \"$1\" = agents ]; then cat list.json; exit; fi\nprintf '%s\\n' \"$@\" > args\ncat reply.json\n", 0o755)
	return &Bell{Home: home, Dir: home, CLI: func(context.Context) (string, string, error) { return cli, SourceSetting, nil }}, home
}

func TestBellRingsTheAddressOfTheSession(t *testing.T) {
	ctx := context.Background()
	bell, home := fakeBellCLI(t, `[{"type":"assistant","message":{"content":[{"type":"text","text":"x"}]}},{"type":"user","message":{"content":[{"type":"tool_result","content":[{"type":"text","text":"{\"success\":true}"}]}]}}]`)
	live, err := bell.Live(ctx)
	if err != nil || len(live) != 2 || live["s1"] != "idle" || live["s2"] != "busy" {
		t.Fatalf("live = %v err=%v", live, err)
	}
	if err = bell.Ring(ctx, "s1", `bak "şuna"`); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(home, "args"))
	args := strings.Split(string(raw), "\n")
	if !strings.Contains(args[1], `{"message":"bak \"şuna\"","to":"uds:/tmp/x/7.sock"}`) || !slices.Contains(args, "SendMessage,ToolSearch") || !slices.Contains(args, "--strict-mcp-config") {
		t.Fatalf("args = %q", args)
	}
	if err = bell.Ring(ctx, "s3", "x"); !errors.Is(err, ErrSessionClosed) {
		t.Fatalf("süreci olmayan sohbet: %v", err)
	}
	// Dosya başka bir oturumun: süreç numarası yeniden kullanılmış, yanlış sohbete yazılmaz.
	if err = bell.Ring(ctx, "s2", "x"); err == nil {
		t.Fatal("başka oturumun adresi kullanıldı")
	}
}

func TestBellTrustsTheToolResultNotTheModel(t *testing.T) {
	for _, reply := range []string{
		`[{"type":"result","result":"gönderdim: \"success\":true"}]`,
		`[{"type":"user","message":{"content":[{"type":"tool_result","is_error":true,"content":"No session"}]}}]`,
		`değil`,
	} {
		bell, _ := fakeBellCLI(t, reply)
		if err := bell.Ring(context.Background(), "s1", "x"); err == nil {
			t.Errorf("ulaşmayan mesaj başarı sayıldı: %s", reply)
		}
	}
}

func TestCleanEnvDropsTheParentConversation(t *testing.T) {
	got := cleanEnv([]string{"PATH=/bin", "CLAUDECODE=1", "CLAUDE_CODE_SESSION_ID=x", "CLAUDE_CODE_ENTRYPOINT=y", "CLAUDE_CODE_USE_BEDROCK=1"})
	if !slices.Equal(got, []string{"PATH=/bin", "CLAUDE_CODE_USE_BEDROCK=1"}) {
		t.Fatalf("env = %v", got)
	}
}

func TestCleanEnvForgetsTheStartingConversation(t *testing.T) {
	got := cleanEnv([]string{"PATH=/bin", "CLAUDECODE=1", "CLAUDE_CODE_ENTRYPOINT=claude-vscode", "CLAUDE_CODE_SESSION_ID=a", "CLAUDE_CODE_MESSAGING_TOKEN=b", "CLAUDE_PID=1", "CLAUDE_CODE_USE_BEDROCK=1"})
	if strings.Join(got, " ") != "PATH=/bin CLAUDE_CODE_USE_BEDROCK=1" {
		t.Fatalf("%v", got)
	}
}
