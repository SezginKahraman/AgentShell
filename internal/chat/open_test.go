package chat

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestOpenChatsListsOnlyLivingConversations(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".claude", "sessions")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name string, pid int, extra string) {
		body := fmt.Sprintf(`{"pid":%d,"sessionId":%q,"name":"Ad","cwd":"/p","startedAt":1798113064366,"status":"busy",%s}`, pid, name, extra)
		if err := os.WriteFile(filepath.Join(dir, name+".json"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("acik", os.Getpid(), `"kind":"interactive","entrypoint":"claude-vscode"`)
	write("betik", os.Getpid(), `"kind":"interactive","entrypoint":"sdk-cli"`)
	write("kapanmis", 99999999, `"kind":"interactive","entrypoint":"cli"`)
	if err := os.WriteFile(filepath.Join(dir, "bozuk.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := OpenChats(home)
	if len(got) != 1 || got[0].ID != "acik" || got[0].Name != "Ad" || !got[0].Busy || got[0].StartedAt.UnixMilli() != 1798113064366 {
		t.Fatalf("%+v", got)
	}
}

func TestPastChatsReadNameAndFolderAndSkipScripts(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".claude", "projects", "-p")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, entrypoint := range map[string]string{"eski": "claude-vscode", "betik": "sdk-cli"} {
		body := fmt.Sprintf(`{"type":"user","entrypoint":%q,"cwd":"/proje \"a\"","message":{"role":"user","content":"x"}}`+"\n"+`{"type":"custom-title","customTitle":"Eski iş","sessionId":%q}`+"\n", entrypoint, name)
		if err := os.WriteFile(filepath.Join(dir, name+".jsonl"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got := PastChats(home)
	if len(got) != 1 || got[0].ID != "eski" || got[0].Name != "Eski iş" || got[0].Cwd != `/proje "a"` || !got[0].Closed || got[0].LastAt.IsZero() {
		t.Fatalf("%+v", got)
	}
}
