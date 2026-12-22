package runtime

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/agents"
	"github.com/agentshell/agentshell/internal/domain"
)

func transcriptFrom(t *testing.T, entrypoint string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "s.jsonl")
	body := `{"type":"user","message":{"content":"sahte \"entrypoint\":\"sdk-cli\" metni"}}` + "\n"
	if entrypoint != "" {
		body += `{"type":"attachment","entrypoint":"` + entrypoint + `"}` + "\n"
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAutoTrack(t *testing.T) {
	m, s, bus := agentGateManager(t, Config{})
	ctx := context.Background()
	vscode := transcriptFrom(t, "claude-vscode")
	m.AutoTrackAgent("kapali", "UserPromptSubmit", vscode)
	if m.agent.isTracked("kapali") {
		t.Fatal("ayar kapalıyken takibe alınmamalı")
	}
	if err := m.SetAutoTrack(ctx, true); err != nil {
		t.Fatal(err)
	}
	m.AutoTrackAgent("yeni", "UserPromptSubmit", filepath.Join(t.TempDir(), "yok.jsonl"))
	if m.agent.isTracked("yeni") {
		t.Fatal("kaynağı bilinmeyen sohbet beklemeli")
	}
	m.AutoTrackAgent("yeni", "PostToolUse", vscode)
	m.AutoTrackAgent("betik", "PostToolUse", transcriptFrom(t, "sdk-cli"))
	if !m.agent.isTracked("yeni") || m.agent.isTracked("betik") {
		t.Fatal("elle açılan sohbet takibe girmeli, betik girmemeli")
	}
	_, _ = m.IngestAgentEvent("claude", hook("yeni", "UserPromptSubmit"))
	eventually(t, "oturum satırı", func() bool { v, err := s.AgentSession(ctx, "yeni"); return err == nil && v.Tracked })

	// Kaydı olan ve olmayan sohbet takipten çıkınca, yeniden başlatmadan sonra da çıkmış kalır.
	command := func(session, prompt string) {
		h := hook(session, "UserPromptSubmit")
		h.Prompt = prompt
		if _, err := m.IngestAgentEvent("claude", h); err != nil {
			t.Fatal(err)
		}
	}
	command("yeni", "/agentshell:untrack")
	command("satirsiz", "/agentshell:untrack")
	// Hiç takibe alınmamış eski kayıt kullanıcı kararı değildir: otomatik takip onu alır.
	now := time.Now()
	old := domain.AgentSession{ID: "eski", State: domain.AgentWorking, StartedAt: now, StateSince: now, LastEventAt: now}
	if err := s.UpsertAgentSession(ctx, &old); err != nil {
		t.Fatal(err)
	}
	if err := s.SetAgentTracking(ctx, "eski", false, now); err != nil {
		t.Fatal(err)
	}
	second := NewManager(s, bus, Config{DataDir: t.TempDir(), AgentGit: fakeAgentGit})
	defer second.Close()
	for _, manager := range []*Manager{m, second} {
		if !manager.AutoTrack() {
			t.Fatal("ayar kalıcı olmalı")
		}
		for _, id := range []string{"yeni", "satirsiz"} {
			manager.AutoTrackAgent(id, "PostToolUse", vscode)
			if manager.agent.isTracked(id) {
				t.Fatalf("%s takipten çıkarılmış kalmalı", id)
			}
		}
	}
	second.AutoTrackAgent("eski", "PostToolUse", vscode)
	if !second.agent.isTracked("eski") {
		t.Fatal("eski kayıt takibe girmeli")
	}
	if v, err := s.AgentSession(ctx, "eski"); err != nil || !v.Tracked {
		t.Fatalf("eski kaydın bayrağı yazılmalı: %+v %v", v, err)
	}
	command("satirsiz", "/agentshell:track")
	eventually(t, "geri alınan sohbet", func() bool { v, err := s.AgentSession(ctx, "satirsiz"); return err == nil && v.Tracked })
	if ids, _ := s.OptedOutAgentSessionIDs(ctx); len(ids) != 1 || ids[0] != "yeni" {
		t.Fatalf("takip dışı = %v", ids)
	}
	if v, _ := s.AgentSession(ctx, "yeni"); domain.EffectiveAgentState(v, v.LastEventAt) == "" {
		t.Fatal("geçmiş korunmalı")
	}
}

func TestReadEntrypointIgnoresMessageText(t *testing.T) {
	if got := agents.ReadEntrypoint(transcriptFrom(t, "")); got != "" {
		t.Fatalf("mesaj metni kaynak sayıldı: %q", got)
	}
}
