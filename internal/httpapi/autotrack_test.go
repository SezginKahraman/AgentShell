package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

// Takip komutu yazılmadan gelen ilk olay, ayar açıkken sohbeti takibe alır; takipten çıkarma aynı istekte geri alınmaz.
func TestAutoTrackOverHTTP(t *testing.T) {
	srv, m, _ := chatServer(t)
	if err := m.SetAutoTrack(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "s.jsonl")
	if err := os.WriteFile(path, []byte(`{"type":"attachment","entrypoint":"claude-vscode"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	send := func(prompt string) {
		body := fmt.Sprintf(`{"session_id":"a1","hook_event_name":"UserPromptSubmit","cwd":"/p","transcript_path":%q,"prompt":%q}`, path, prompt)
		if code := postRaw(t, srv.URL+"/api/agent-events/claude-code", body); code != http.StatusNoContent && code != http.StatusOK {
			t.Fatalf("kanca = %d", code)
		}
	}
	send("merhaba")
	if m.AgentStats().Tracked != 1 {
		t.Fatal("sohbet takibe girmedi")
	}
	send("/agentshell:untrack")
	send("devam")
	if m.AgentStats().Tracked != 0 {
		t.Fatal("takipten çıkarılan sohbet geri alındı")
	}
	send("/agentshell:track")
	if m.AgentStats().Tracked != 1 {
		t.Fatal("yeniden takip çalışmadı")
	}
}
