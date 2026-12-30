package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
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

// AgentShell'in arka planda sürdürdüğü sohbetin izni kancadan değil süreçten gelir; yine aynı pencerede görünür ve oradan cevaplanır.
func TestPermissionOfABackgroundChatIsAnsweredInThePanel(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	ctx := context.Background()
	loungeSession(t, s, "arka", "Görsel", time.Now())
	m.agent.markTracked("arka")
	if err := s.SetAgentWebRun(ctx, "arka", true); err != nil {
		t.Fatal(err)
	}
	asks := []domain.ChatAsk{{ID: "req-1", Tool: "Bash", Input: json.RawMessage(`{"command":"rm -rf build","description":"Temizler"}`), At: time.Now()}}
	var answers []string
	m.SetChatSources(ChatSources{Open: func() []domain.OpenChat { return nil }, Running: func(string) bool { return true },
		Asks: func(id string) []domain.ChatAsk {
			if id != "arka" {
				return nil
			}
			return asks
		},
		Answer: func(_ context.Context, sessionID, requestID string, allow bool) error {
			answers, asks = append(answers, fmt.Sprint(sessionID, " ", requestID, " ", allow)), nil
			return nil
		}})
	waiting, err := m.UserAsks(ctx)
	if err != nil || len(waiting) != 1 || waiting[0].Kind != AskPermission || waiting[0].Permission.Text != "rm -rf build" || waiting[0].Permission.Note != "Temizler" {
		t.Fatalf("bekleyen = %+v %v", waiting, err)
	}
	id := waiting[0].Permission.ID
	if text, textErr := m.PermissionText(id); textErr != nil || text != "rm -rf build" {
		t.Fatalf("tam metin = %q %v", text, textErr)
	}
	if err = m.DecidePermission(ctx, id, true); err != nil || !slices.Equal(answers, []string{"arka req-1 true"}) {
		t.Fatalf("cevap = %v %v", answers, err)
	}
	// Çift tık ya da sohbetin sayfasından verilmiş cevap.
	if err = m.DecidePermission(ctx, id, true); !errors.Is(err, ErrPermissionGone) {
		t.Fatalf("kapanmış istek = %v", err)
	}
	if waiting, _ = m.UserAsks(ctx); len(waiting) != 0 {
		t.Fatalf("cevaplanan istek duruyor: %+v", waiting)
	}
}
