package runtime

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/agents"
	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/events"
	"github.com/agentshell/agentshell/internal/store"
)

// FlowChatSpec bir akışın açacağı sohbettir.
type FlowChatSpec struct{ Folder, Model, Title, WorkItem, Prompt string }

// ChatSources bu makinedeki sohbetlerin kaynaklarıdır (chat.OpenChats ve chat.PastChats). Open ucuzdur, sık çağrılır; Past dosyaları okur. Running ve Release
// arka planda sürdürülen sohbetler içindir (chat.Runner).
type ChatSources struct {
	Open, Past func() []domain.OpenChat
	Running    func(sessionID string) bool
	Release    func(sessionID string) bool
	// Start akışın sonucu için yeni bir sohbet açar.
	Start func(ctx context.Context, spec FlowChatSpec) (string, error)
	// Asks arka planda sürdürülen sohbetin bekleyen izinleridir, Answer birini cevaplar.
	Asks   func(sessionID string) []domain.ChatAsk
	Answer func(ctx context.Context, sessionID, requestID string, allow bool) error
	// DefaultApp nereden açıldığı bilinmeyen sohbetin açılacağı uygulamadır.
	DefaultApp func() string
}

// SetChatSources verilmezse yalnız hook olaylarıyla tanınan sohbetler bilinir.
func (m *Manager) SetChatSources(sources ChatSources) { m.chatSources.Store(&sources) }

func (m *Manager) listOpenChats() []domain.OpenChat {
	if sources := m.chatSources.Load(); sources != nil {
		return sources.Open()
	}
	return nil
}

// ChatApps sohbetin uygulamasını söyleyen işlevi döner. Açık sohbette bu, penceresinin bulunduğu uygulamadır (panelin ve arka planın sohbetinde boş); ayar onu
// değiştirmez, yoksa aynı sohbet iki uygulamada birden açılırdı. Kapalı sohbette önce ayar, sonra son açıldığı uygulama geçerlidir.
func (m *Manager) ChatApps(ctx context.Context) func(session domain.AgentSession) string {
	open, closedApp, now := m.listOpenChats(), m.closedApp(ctx), time.Now()
	return func(session domain.AgentSession) string {
		if i := slices.IndexFunc(open, func(c domain.OpenChat) bool { return c.ID == session.ID }); i >= 0 {
			return open[i].App
		}
		if state := domain.EffectiveAgentState(session, now); state == domain.AgentEnded || state == domain.AgentDormant {
			return closedApp(agents.ReadApp(session.TranscriptPath))
		}
		if m.runsInPanel(session) {
			return ""
		}
		return agents.ReadApp(session.TranscriptPath)
	}
}

// runsInPanel sohbetin bir pencerede değil, panelde ya da AgentShell'in arka planında sürdüğünü söyler.
func (m *Manager) runsInPanel(session domain.AgentSession) bool {
	sources := m.chatSources.Load()
	return session.WebRun || sources != nil && sources.Running != nil && sources.Running(session.ID)
}

func (m *Manager) closedApp(ctx context.Context) func(last string) string {
	setting := m.store.ClaudeApp(ctx)
	return func(last string) string {
		if setting != "" {
			return setting
		}
		if last == domain.AppVSCode || last == domain.AppDesktop {
			return last
		}
		if sources := m.chatSources.Load(); sources != nil && sources.DefaultApp != nil {
			return sources.DefaultApp()
		}
		return domain.AppVSCode
	}
}

func openChatState(c domain.OpenChat) string {
	if c.Busy {
		return domain.AgentWorking
	}
	return domain.AgentYourTurn
}

// MissingChats açık olup Meydan'daki listede olmayan sohbetlerdir: hiç takibe girmemiş, takipten çıkarılmış ya da uzun süredir sessiz olanlar.
func (m *Manager) MissingChats(members []LoungeMember) []domain.OpenChat {
	out := []domain.OpenChat{}
	for _, open := range m.listOpenChats() {
		if !listed(members, open.ID) {
			out = append(out, open)
		}
	}
	slices.SortFunc(out, func(a, b domain.OpenChat) int { return strings.Compare(a.Name, b.Name) })
	return out
}

func listed(members []LoungeMember, id string) bool {
	return slices.ContainsFunc(members, func(member LoungeMember) bool { return member.SessionID == id })
}

// ChatChoices listeye eklenebilecek bütün sohbetlerdir: önce açık olanlar, sonra en son yazılan üstte olmak üzere kapalılar.
func (m *Manager) ChatChoices(ctx context.Context) ([]domain.OpenChat, error) {
	members, err := m.LoungeMembers(ctx)
	if err != nil {
		return nil, err
	}
	out := m.MissingChats(members)
	sources := m.chatSources.Load()
	if sources == nil || sources.Past == nil {
		return out, nil
	}
	past := slices.DeleteFunc(sources.Past(), func(c domain.OpenChat) bool {
		return listed(members, c.ID) || slices.ContainsFunc(out, func(open domain.OpenChat) bool { return open.ID == c.ID })
	})
	closedApp := m.closedApp(ctx)
	for i := range past {
		past[i].App = closedApp(past[i].App)
		if session, loadErr := m.store.AgentSession(ctx, past[i].ID); loadErr == nil && session.Title != "" {
			past[i].Name = session.Title // kullanıcının verdiği ad dosyanın sonunda olmayabilir
		}
	}
	slices.SortFunc(past, func(a, b domain.OpenChat) int { return b.LastAt.Compare(a.LastAt) })
	return append(out, past...), nil
}

// AddChat sohbeti takibe alır; sohbete /agentshell:track yazmak gerekmez. Açık sohbet hemen listeye girer. Kapalı sohbet bitmiş olarak yazılır ve uygulamasında
// açılınca listeye gelir (reviveOpenChats); opened hangisi olduğunu söyler.
func (m *Manager) AddChat(ctx context.Context, id string) (opened bool, err error) {
	same := func(c domain.OpenChat) bool { return c.ID == id }
	chats := m.listOpenChats()
	i := slices.IndexFunc(chats, same)
	if opened = i >= 0; !opened {
		if sources := m.chatSources.Load(); sources != nil && sources.Past != nil {
			chats = sources.Past()
			i = slices.IndexFunc(chats, same)
		}
	}
	if i < 0 {
		return false, errors.Join(store.ErrNotFound, errors.New("sohbet bu makinede bulunamadı"))
	}
	if err = m.reopenSession(ctx, chats[i], true); err != nil {
		return opened, err
	}
	return opened, m.SetAgentTracked(ctx, id, true)
}

// reopenSession sohbetin satırını açık sohbet için listede görünecek, kapalı sohbet için açılmayı bekleyen hâle getirir. create satır yoksa oluşturur.
func (m *Manager) reopenSession(ctx context.Context, chat domain.OpenChat, create bool) error {
	m.stateMu.Lock()
	defer m.stateMu.Unlock()
	now := time.Now().UTC()
	session, err := m.store.AgentSession(ctx, chat.ID)
	switch {
	case errors.Is(err, store.ErrNotFound) && create:
		started := chat.StartedAt
		if chat.Closed {
			started = chat.LastAt
		}
		session = domain.AgentSession{ID: chat.ID, Client: chatClient, Title: capTitle(chat.Name), Cwd: chat.Cwd, StartedAt: started, LastEventAt: started, State: domain.AgentEnded}
	case err != nil:
		return err
	}
	if session.TranscriptPath == "" {
		session.TranscriptPath = chat.Transcript
	}
	if chat.Closed {
		session.State, session.StateSince, session.EndedAt = domain.AgentEnded, now, &now
		return m.store.UpsertAgentSession(ctx, &session)
	}
	if session.State == domain.AgentEnded {
		session.State, session.StateSince, session.EndedAt, session.EndReason = openChatState(chat), chat.StartedAt, nil, ""
	}
	// Uzun süredir sessiz sohbet uykuda sayılıp listeden düşer: açılması ve elle eklenmesi harekettir.
	if session.LastEventAt.Before(chat.StartedAt) {
		session.LastEventAt = chat.StartedAt
	}
	if create {
		session.LastEventAt = now
	}
	return m.store.UpsertAgentSession(ctx, &session)
}

// closedChatAge kapalı sohbetin Meydan listesinde kaldığı süredir.
const closedChatAge = 30 * 24 * time.Hour

// ClosedChats takipte olup hiçbir yerde açık olmayan sohbetlerdir, en son çalışan önce. Kullanıcı @adıyla seslenince arka planda sürdürülürler. Takip saatinin
// kendi denetim sohbetleri yer almaz.
func (m *Manager) ClosedChats(ctx context.Context) ([]LoungeMember, error) {
	sessions, err := m.store.AgentSessions(ctx, store.AgentSessionFilter{IncludeEnded: true, Limit: loungeMemberLimit})
	if err != nil {
		return nil, err
	}
	followUps, err := m.FollowUps(ctx, "")
	if err != nil {
		return nil, err
	}
	open, closedApp, now, out := m.listOpenChats(), m.closedApp(ctx), time.Now(), []LoungeMember{}
	for _, session := range sessions {
		state := domain.EffectiveAgentState(session, now)
		if (state != domain.AgentEnded && state != domain.AgentDormant) || now.Sub(session.LastEventAt) > closedChatAge || !canResume(session) ||
			slices.ContainsFunc(open, func(c domain.OpenChat) bool { return c.ID == session.ID }) ||
			slices.ContainsFunc(followUps, func(f domain.FollowUp) bool { return f.RunSession == session.ID }) {
			continue
		}
		names, nameErr := m.store.LoungeNames(ctx, []string{session.ID})
		if nameErr != nil {
			return nil, nameErr
		}
		if names[session.ID] == "" {
			continue // adı olmayana seslenilemez
		}
		out = append(out, LoungeMember{SessionID: session.ID, Nickname: names[session.ID], Title: session.Title, WorkItem: session.WorkItem, State: domain.AgentEnded, StateSince: session.LastEventAt, LastEventAt: session.LastEventAt, App: closedApp(agents.ReadApp(session.TranscriptPath))})
	}
	return out, nil
}

// reviveOpenChats bitti görünen ama bitişinden sonra yeniden açılmış takipteki sohbetleri listeye döndürür: VS Code penceresi yenilenince bütün sohbetler
// biter, yeniden açılır ve bir şey yazılana kadar olay göndermez.
func (m *Manager) reviveOpenChats() {
	ctx := context.Background()
	var ids []string
	for _, open := range m.listOpenChats() {
		if !m.agent.isTracked(open.ID) {
			continue
		}
		session, err := m.store.AgentSession(ctx, open.ID)
		// Arka planda sürdürülen sohbet VS Code'da açıldı: konuşmayı iki süreç yazmasın, izinleri de artık orada verilir.
		if release := m.chatSources.Load().Release; err == nil && session.WebRun && release != nil && release(open.ID) {
			_ = m.store.SetAgentWebRun(ctx, open.ID, false)
			_ = m.store.SetAgentPermissionMode(ctx, open.ID, "") // kip bundan sonra yine VS Code'daki seçimdir
		}
		if err != nil || session.State != domain.AgentEnded || session.EndedAt == nil || !open.StartedAt.After(*session.EndedAt) {
			continue
		}
		if m.reopenSession(ctx, open, false) == nil {
			ids = append(ids, open.ID)
		}
	}
	if len(ids) > 0 && m.bus != nil {
		m.bus.Publish(events.Event{Type: "agent", Data: map[string]any{"session_ids": ids}})
	}
}
