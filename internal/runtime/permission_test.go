package runtime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPermissionTextShowsWhatWillRun(t *testing.T) {
	if note, text, extra := permissionText("Bash", map[string]any{"command": "rm -rf build", "description": "Temizler"}); note != "Temizler" || text != "rm -rf build" || extra != "" {
		t.Fatalf("komut = %q %q %q", note, text, extra)
	}
	// Komutun yanındaki her alan görünür, komut yine kendi satırlarıyla okunur.
	if _, text, extra := permissionText("Bash", toolInput([]byte(`{"command":"ls\npwd","timeout":300000,"dangerouslyDisableSandbox":true}`))); text != "ls\npwd" || extra != "dangerouslyDisableSandbox: true, timeout: 300000" {
		t.Fatalf("ek alanlar = %q %q", text, extra)
	}
	if _, text, _ := permissionText("Edit", map[string]any{"file_path": "/p/a.go", "new_string": "<x>"}); !strings.Contains(text, "/p/a.go") || !strings.Contains(text, "<x>") {
		t.Fatalf("düzenleme = %q", text)
	}
	// Komut olmayan araçta description yazılacak içeriktir.
	if note, text, _ := permissionText("mcp__weg-jira__jira_update_issue", map[string]any{"key": "HOT-1", "description": "yeni metin"}); note != "" || !strings.Contains(text, "yeni metin") {
		t.Fatalf("içerik notta kaldı: %q %q", note, text)
	}
}

func TestPermissionShowsHiddenCharactersAndExactNumbers(t *testing.T) {
	if got := visible("ls \u202e fr\r\n\tson"); got != "ls \\u202e fr\\u000d\n\tson" {
		t.Fatalf("görünmeyenler = %q", got)
	}
	if _, text, _ := permissionText("mcp__x__y", toolInput([]byte(`{"id":9007199254740993}`))); !strings.Contains(text, "9007199254740993") {
		t.Fatalf("sayı yuvarlandı: %q", text)
	}
}

func TestPermissionRefusedInItsOwnWindowLeavesThePanel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	call := `{"message":{"content":[{"type":"tool_use","id":"t1","name":"Bash","input":{}}]}}` + "\n"
	write := func(text string) {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	m := &Manager{}
	add := func(age time.Duration) *PermissionAsk {
		ask := &PermissionAsk{ID: "p", Tool: "Bash", sessionID: "s", transcript: path, at: time.Now().Add(-age), answer: make(chan bool, 1)}
		m.permissions.asks = []*PermissionAsk{ask}
		return ask
	}
	write(call)
	add(time.Minute)
	if got := m.permissionAsks("s"); len(got) != 1 {
		t.Fatalf("bekleyen istek düştü: %v", got)
	}
	write(call + `{"message":{"content":[{"type":"tool_result","tool_use_id":"t1"}]}}` + "\n")
	add(time.Second)
	if got := m.permissionAsks("s"); len(got) != 1 {
		t.Fatal("yeni istek, konuşma dosyası yazılmadan düştü")
	}
	ask := add(time.Minute)
	if got := m.permissionAsks("s"); len(got) != 0 {
		t.Fatalf("reddedilen istek kaldı: %v", got)
	}
	if _, open := <-ask.answer; open {
		t.Fatal("kanca kararsız bitmeliydi")
	}
}
