package runtime

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/agentshell/agentshell/internal/agents"
	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/events"
	"github.com/agentshell/agentshell/internal/platform"
	"github.com/agentshell/agentshell/internal/store"
)

// chatClient web sohbetlerinin oturum satırına yazılan istemci adıdır (hook'tan gelen oturumlarla aynı).
const chatClient = "claude-code"

// chatRunKind web sohbet sürecinin Run türüdür; çıktı günlüğü tutulmaz (mesaj metni AgentShell'de saklanmaz).
const chatRunKind = "chat"

// RegisterChat web'den başlayan bir sohbetin oturum satırını süreç başlamadan önce takipli ve web_run olarak yazar. Eklenti kancaları bu süreçte de
// çalışır ve aynı oturum kimliğiyle aynı satıra birleşir: kanca işleme takibi ve başlığı sıfırlamaz (UpsertAgentSession bu sütunlara dokunmaz).
// workItem doluysa konuşma o maddeye açıkça bağlanır; geçersiz anahtar ErrInvalidWorkItemKey döner ve satır yazılmaz.
func (m *Manager) RegisterChat(ctx context.Context, id, title, cwd, workItem string) error {
	workItem = normalizeWorkItemKey(workItem)
	if workItem != "" && !ValidWorkItemKey(workItem) {
		return ErrInvalidWorkItemKey
	}
	now := time.Now().UTC()
	session := domain.AgentSession{
		ID: id, Client: chatClient, Title: capTitle(title), TitleSource: "custom", Cwd: cwd,
		State: domain.AgentWorking, StateSince: now, StartedAt: now, LastEventAt: now,
	}
	if err := m.store.UpsertAgentSession(ctx, &session); err != nil {
		return err
	}
	if err := m.store.SetAgentTracking(ctx, id, true, now); err != nil {
		return err
	}
	if err := m.store.SetAgentWebRun(ctx, id, true); err != nil {
		return err
	}
	m.agent.setTracked(id, true)
	if workItem != "" {
		if err := m.SetExplicitWorkItem(ctx, id, workItem); err != nil {
			return err
		}
	}
	m.publishAgent(id)
	return nil
}

// ChatSession oturumun başladığı klasörü ve okunabilirlik bayraklarını döner.
func (m *Manager) ChatSession(ctx context.Context, id string) (cwd string, tracked, webRun bool, err error) {
	session, err := m.store.AgentSession(ctx, id)
	if err != nil {
		return "", false, false, err
	}
	return firstOf(agents.ReadStartDir(session.TranscriptPath), session.Cwd), session.Tracked, session.WebRun, nil
}

// ChatPermissionMode oturumda saklı izin kipini döner (boş: hiç seçilmemiş ya da oturum yok).
func (m *Manager) ChatPermissionMode(ctx context.Context, id string) string {
	session, err := m.store.AgentSession(ctx, id)
	if err != nil {
		return ""
	}
	return session.PermissionMode
}

// UserPermissionMode ilk kez arka planda sürdürülecek sohbete taşınacak izin kipidir: kullanıcının o sohbette son kullandığı. Bütün izinleri atlayan kip taşınmaz,
// yerine otomatik denetimli kip gelir. Panelde kip seçilmişse ya da sohbet zaten AgentShell'deyse boş döner.
func (m *Manager) UserPermissionMode(ctx context.Context, id string) string {
	session, err := m.store.AgentSession(ctx, id)
	if err != nil || session.WebRun || session.PermissionMode != "" {
		return ""
	}
	mode := agents.ReadPermissionMode(session.TranscriptPath)
	if mode == "bypassPermissions" {
		return "auto"
	}
	return mode
}

// SetChatPermissionMode izin kipini kalıcı yazar; announce açıksa zaman çizelgesine "İzin modu: <ad>" satırı eklenir (mesaj metni taşımaz). Sonraki süreç başlatma
// ya da resume bu kipi --permission-mode olarak geçer.
func (m *Manager) SetChatPermissionMode(ctx context.Context, id, mode string, announce bool) error {
	if err := m.store.SetAgentPermissionMode(ctx, id, mode); err != nil {
		return err
	}
	if announce {
		session, err := m.store.AgentSession(ctx, id)
		if err == nil && session.Tracked {
			now := time.Now().UTC()
			event := domain.AgentEvent{
				ID: fmt.Sprintf("ev_%016x_pm", now.UnixNano()), SessionID: id, At: now, HookEvent: "PermissionMode", OK: true,
				Kind: domain.EventKindPermissionMode, Summary: "İzin modu: " + domain.PermissionModeLabel(mode), WorkItem: session.WorkItem,
			}
			_ = m.store.InsertAgentEvents(ctx, []domain.AgentEvent{event})
		}
	}
	m.publishAgent(id)
	return nil
}

// MarkChatWebRun var olan bir oturumu panelden devam ettirilen (web_run) olarak işaretler; konuşma dosyası bundan sonra okunabilir.
func (m *Manager) MarkChatWebRun(ctx context.Context, id string) error {
	if err := m.store.SetAgentWebRun(ctx, id, true); err != nil {
		return err
	}
	m.publishAgent(id)
	return nil
}

// SetChatState sohbet durumunu (working, needs_approval, your_turn, ended) yazar; pano ve kenar çubuğu "sırada sen" hesabını bu durumdan türetir.
func (m *Manager) SetChatState(ctx context.Context, id, state string) {
	m.stateMu.Lock()
	if m.chatApproval == nil {
		m.chatApproval = map[string]bool{}
	}
	if state == domain.AgentNeedsApproval {
		m.chatApproval[id] = true
	} else {
		delete(m.chatApproval, id)
	}
	err := m.store.SetAgentSessionState(ctx, id, state, time.Now().UTC())
	m.stateMu.Unlock()
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return
	}
	m.publishAgent(id)
}

// ChatRunStarted sohbet süreci için chat türünde bir Run açar. Günlük dosyası yoktur; Run yalnız süreci görünür kılar.
func (m *Manager) ChatRunStarted(ctx context.Context, sessionID, cwd string, pid int) string {
	now := time.Now().UTC()
	run := &domain.Run{
		ID: NewID("run"), Label: "Claude sohbeti", Command: "claude (sohbet)", Cwd: cwd, Kind: chatRunKind, Source: RunSource(ctx, "AgentShell"),
		Status: domain.RunRunning, Readiness: domain.ReadinessUnknown, CreatedAt: now, StartedAt: &now,
		RootPID: pid, ProcessGroupID: pid, ProcessStartToken: platform.StartToken(ctx, pid), AgentSessionID: sessionID,
	}
	if err := m.store.SaveRun(ctx, run); err != nil {
		return ""
	}
	m.publish(*run)
	return run.ID
}

// ChatRunEnded sohbet sürecinin Run'ını kapatır: failure boşsa tamamlandı, doluysa başarısız (hata metni StopReason'a yazılır).
func (m *Manager) ChatRunEnded(ctx context.Context, runID, failure string) {
	if runID == "" {
		return
	}
	run, err := m.store.Run(ctx, runID)
	if err != nil {
		return
	}
	now := time.Now().UTC()
	run.EndedAt, run.Readiness = &now, domain.ReadinessUnknown
	if failure == "" {
		run.Status = domain.RunCompleted
	} else {
		run.Status, run.StopReason = domain.RunFailed, failure
	}
	if m.store.SaveRun(ctx, run) == nil {
		m.publish(*run)
	}
}

// LostChats AgentShell kapanırken tur ortasında (çalışıyor ya da onay bekliyor) kalmış web_run oturumlarını döner.
func (m *Manager) LostChats(ctx context.Context) []string {
	sessions, err := m.store.AgentSessions(ctx, store.AgentSessionFilter{IncludeUntracked: true, Limit: 1000})
	if err != nil {
		return nil
	}
	var ids []string
	for _, s := range sessions {
		if s.WebRun && (s.State == domain.AgentWorking || s.State == domain.AgentNeedsApproval) {
			ids = append(ids, s.ID)
		}
	}
	return ids
}

func (m *Manager) publishAgent(id string) {
	if m.bus != nil {
		m.bus.Publish(events.Event{Type: "agent", Data: map[string]any{"session_ids": []string{id}}})
	}
}
