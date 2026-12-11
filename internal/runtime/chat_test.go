package runtime

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/chat"
	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/store"
	"github.com/agentshell/agentshell/internal/workitems"
)

// chatRunner gerçek Manager ile sahte claude betiğini (chat/testdata) birleştirir; gerçek claude hiç çalışmaz.
func chatRunner(t *testing.T, m *Manager) (*chat.Runner, string) {
	t.Helper()
	script, err := filepath.Abs(filepath.Join("..", "chat", "testdata", "fake-claude.sh"))
	if err != nil {
		t.Fatal(err)
	}
	cwd, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	runner := chat.NewRunner(chat.Config{
		Sessions: m,
		CLI:      func(context.Context) (string, string, error) { return script, chat.SourceSetting, nil },
		Env:      []string{"FAKE_LOG=" + filepath.Join(t.TempDir(), "fake.log")},
	})
	t.Cleanup(runner.Close)
	return runner, cwd
}

func TestStartMarksTrackedAndLinks(t *testing.T) {
	m, s, _ := agentGateManager(t, Config{})
	runner, cwd := chatRunner(t, m)
	ctx := context.Background()

	id, err := runner.Start(ctx, chat.StartSpec{Cwd: cwd, Prompt: "HOT-5 üzerinde çalış\nikinci satır", WorkItem: "HOT-5"})
	if err != nil {
		t.Fatal(err)
	}
	session, err := s.AgentSession(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if !session.Tracked || !session.WebRun || session.Client != "claude-code" || session.Cwd != cwd || session.WorkItem != "HOT-5" ||
		session.Title != "HOT-5 üzerinde çalış" || session.TitleSource != "custom" {
		t.Fatalf("session = %+v", session)
	}
	link, err := s.CurrentWorkItemLink(ctx, id)
	if err != nil || link.Key != "HOT-5" || link.Source != domain.LinkSourceExplicit {
		t.Fatalf("link = %+v err=%v", link, err)
	}
	// Tur bitince durum sırada-sende olur ve Run chat türünde, günlüksüz, oturuma bağlı kaydedilir.
	eventually(t, "tur bitti", func() bool {
		cur, _ := s.AgentSession(ctx, id)
		return cur.State == domain.AgentYourTurn
	})
	runs, err := s.Runs(ctx, 50)
	if err != nil {
		t.Fatal(err)
	}
	var chatRuns []domain.Run
	for _, r := range runs {
		if r.Kind == "chat" {
			chatRuns = append(chatRuns, r)
		}
	}
	if len(chatRuns) != 1 || chatRuns[0].AgentSessionID != id || chatRuns[0].StdoutPath != "" || chatRuns[0].CombinedPath != "" || !chatRuns[0].Active() ||
		strings.Contains(chatRuns[0].Command, "çalış") {
		t.Fatalf("runs = %+v", chatRuns)
	}

	// Eklenti kancaları bu süreçte de çalışır: aynı kimliğe gelen olay takibi, web_run bayrağını ve başlığı sıfırlamaz.
	h := hook(id, "UserPromptSubmit")
	h.Cwd = cwd
	h.SessionTitle = ""
	if _, err = m.IngestAgentEvent("claude-code", h); err != nil {
		t.Fatal(err)
	}
	if _, err = m.IngestAgentEvent("claude-code", hook(id, "Stop")); err != nil {
		t.Fatal(err)
	}
	eventually(t, "kanca olayları işlendi", func() bool { return m.AgentStats().Received >= 2 && len(m.agent.queue) == 0 })
	time.Sleep(100 * time.Millisecond)
	after, err := s.AgentSession(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if !after.Tracked || !after.WebRun || after.Title != "HOT-5 üzerinde çalış" || after.TitleSource != "custom" || after.WorkItem != "HOT-5" {
		t.Fatalf("kanca satırı bozdu: %+v", after)
	}
	if n := len(allSessions(t, m)); n != 1 {
		t.Errorf("tek satır beklenirdi: %d", n)
	}

	// Geçersiz iş maddesi anahtarı satır yazmaz.
	if _, err = runner.Start(ctx, chat.StartSpec{Cwd: cwd, Prompt: "x", WorkItem: "hot 5"}); err == nil {
		t.Error("geçersiz anahtar reddedilmeli")
	}
	if n := len(allSessions(t, m)); n != 1 {
		t.Errorf("geçersiz anahtar satır bıraktı: %d", n)
	}
}

func TestChatApprovalShowsAsWaitingForYou(t *testing.T) {
	m, s, _ := agentGateManager(t, Config{})
	runner, cwd := chatRunner(t, m)
	ctx := context.Background()
	id, err := runner.Start(ctx, chat.StartSpec{Cwd: cwd, Prompt: "NEEDAPPROVAL dosya oluştur", WorkItem: "HOT-6"})
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "needs_approval yazıldı", func() bool {
		cur, _ := s.AgentSession(ctx, id)
		return cur.State == domain.AgentNeedsApproval
	})
	cur, _ := s.AgentSession(ctx, id)
	state := domain.EffectiveAgentState(cur, time.Now())
	if got := workitems.WaitingFor(workitems.WaitInput{Now: time.Now(), Conversations: []workitems.ConversationFact{{State: state, LastEventAt: cur.LastEventAt}}}); got.Reason != workitems.ReasonApproval {
		t.Fatalf("onay bekleyen sohbet 'sırada sen' sayılmalı: state=%s waiting=%+v", state, got)
	}
	if err = runner.Decide(ctx, id, "req-approval-1", chat.Decision{Behavior: "allow"}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "onaydan sonra tur bitti", func() bool {
		cur, _ = s.AgentSession(ctx, id)
		return cur.State == domain.AgentYourTurn
	})
}

func TestLostChatsAreWebRunTurnsInFlight(t *testing.T) {
	m, s, _ := agentGateManager(t, Config{})
	ctx := context.Background()
	for id, state := range map[string]string{"lost-working": domain.AgentWorking, "lost-approval": domain.AgentNeedsApproval, "done": domain.AgentYourTurn} {
		if err := m.RegisterChat(ctx, id, "t", os.TempDir(), ""); err != nil {
			t.Fatal(err)
		}
		m.SetChatState(ctx, id, state)
	}
	// Elle (hook ile) açılmış bir oturum web_run değildir: kaybolmuş sohbet sayılmaz.
	m.agent.markTracked("hooked")
	if _, err := m.IngestAgentEvent("claude-code", hook("hooked", "UserPromptSubmit")); err != nil {
		t.Fatal(err)
	}
	eventually(t, "hook satırı", func() bool { _, err := s.AgentSession(ctx, "hooked"); return err == nil })
	lost := m.LostChats(ctx)
	got := map[string]bool{}
	for _, id := range lost {
		got[id] = true
	}
	if len(lost) != 2 || !got["lost-working"] || !got["lost-approval"] {
		t.Fatalf("lost = %v", lost)
	}
}

// allSessions takipli ve takipsiz tüm oturum satırlarını döner.
func allSessions(t *testing.T, m *Manager) []domain.AgentSession {
	t.Helper()
	list, err := m.store.AgentSessions(context.Background(), storeFilterAll)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

var storeFilterAll = store.AgentSessionFilter{IncludeEnded: true, IncludeUntracked: true, Limit: 100}

// I3: runner bekleyen onay tutarken hook olayları needs_approval'ı ezmez; onay çözülünce hook durumları yeniden geçerli olur.
func TestHooksDoNotOverwriteNeedsApprovalWhileTheRunnerHoldsOne(t *testing.T) {
	m, s, _ := agentGateManager(t, Config{})
	runner, cwd := chatRunner(t, m)
	ctx := context.Background()
	id, err := runner.Start(ctx, chat.StartSpec{Cwd: cwd, Prompt: "NEEDAPPROVAL dosya"})
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "needs_approval", func() bool { cur, _ := s.AgentSession(ctx, id); return cur.State == domain.AgentNeedsApproval })
	// Paralel çalışan başka bir aracın PostToolUse'u normalde durumu working yapar.
	if _, err = m.IngestAgentEvent("claude-code", toolHook(id, "Read", map[string]any{"file_path": "/x"}, map[string]any{"ok": true})); err != nil {
		t.Fatal(err)
	}
	if _, err = m.IngestAgentEvent("claude-code", hook(id, "UserPromptSubmit")); err != nil {
		t.Fatal(err)
	}
	eventually(t, "hook olayları işlendi", func() bool { return m.AgentStats().Received >= 2 && len(m.agent.queue) == 0 })
	time.Sleep(150 * time.Millisecond)
	cur, _ := s.AgentSession(ctx, id)
	if cur.State != domain.AgentNeedsApproval {
		t.Fatalf("hook onay durumunu ezdi: %s", cur.State)
	}
	if err = runner.Decide(ctx, id, "req-approval-1", chat.Decision{Behavior: "allow"}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "tur bitti", func() bool { cur, _ = s.AgentSession(ctx, id); return cur.State == domain.AgentYourTurn })
	// Onay yokken hook durumu yine geçerlidir.
	if _, err = m.IngestAgentEvent("claude-code", hook(id, "UserPromptSubmit")); err != nil {
		t.Fatal(err)
	}
	eventually(t, "hook çalışıyor durumu", func() bool { cur, _ = s.AgentSession(ctx, id); return cur.State == domain.AgentWorking })
}

// I3: hook işçisinin bayat okuması, aradaki bir SetChatState yazımını ezmez (durum yazma noktasında yeniden okunur).
func TestHookStateIsReadAtWriteTime(t *testing.T) {
	m, s, _ := agentGateManager(t, Config{})
	ctx := context.Background()
	if err := m.RegisterChat(ctx, "11111111-1111-4111-8111-111111111111", "t", os.TempDir(), ""); err != nil {
		t.Fatal(err)
	}
	const id = "11111111-1111-4111-8111-111111111111"
	m.SetChatState(ctx, id, domain.AgentNeedsApproval)
	// Hook Stop olayı (your_turn) gelir; onay tutulduğu için durum değişmez.
	if _, err := m.IngestAgentEvent("claude-code", hook(id, "Stop")); err != nil {
		t.Fatal(err)
	}
	eventually(t, "hook işlendi", func() bool { return m.AgentStats().Received >= 1 && len(m.agent.queue) == 0 })
	time.Sleep(100 * time.Millisecond)
	cur, _ := s.AgentSession(ctx, id)
	if cur.State != domain.AgentNeedsApproval {
		t.Errorf("durum = %s", cur.State)
	}
	m.SetChatState(ctx, id, domain.AgentWorking)
	if _, err := m.IngestAgentEvent("claude-code", hook(id, "Stop")); err != nil {
		t.Fatal(err)
	}
	eventually(t, "Stop uygulandı", func() bool { cur, _ = s.AgentSession(ctx, id); return cur.State == domain.AgentYourTurn })
}

// Yeni sohbetin maddesi küçük harfle yazılsa da açık bağ HOT-5 olur; 32 karakteri aşan anahtar satır yazılmadan reddedilir.
func TestRegisterChatNormalisesTheWorkItemKey(t *testing.T) {
	m, s, _ := agentGateManager(t, Config{})
	ctx := context.Background()
	id := "22222222-2222-4222-8222-222222222222"
	if err := m.RegisterChat(ctx, id, "t", os.TempDir(), " hot-5 "); err != nil {
		t.Fatal(err)
	}
	if link, ok := currentLink(t, s, id); !ok || link.Key != "HOT-5" {
		t.Fatalf("bağ HOT-5 olmalı: %+v ok=%v", link, ok)
	}
	if err := m.RegisterChat(ctx, "33333333-3333-4333-8333-333333333333", "t", os.TempDir(), "HOT-"+strings.Repeat("9", 29)); !errors.Is(err, ErrInvalidWorkItemKey) {
		t.Fatalf("uzun anahtar reddedilmeli: %v", err)
	}
}
