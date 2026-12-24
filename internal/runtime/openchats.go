package runtime

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/events"
	"github.com/agentshell/agentshell/internal/store"
)

// ChatSources bu makinedeki sohbetlerin kaynaklarıdır (chat.OpenChats ve chat.PastChats). Open ucuzdur, sık çağrılır; Past dosyaları okur.
type ChatSources struct {
	Open, Past func() []domain.OpenChat
}

// SetChatSources verilmezse yalnız hook olaylarıyla tanınan sohbetler bilinir.
func (m *Manager) SetChatSources(sources ChatSources) { m.chatSources.Store(&sources) }

func (m *Manager) listOpenChats() []domain.OpenChat {
	if sources := m.chatSources.Load(); sources != nil {
		return sources.Open()
	}
	return nil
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
	for i := range past {
		if session, loadErr := m.store.AgentSession(ctx, past[i].ID); loadErr == nil && session.Title != "" {
			past[i].Name = session.Title // kullanıcının verdiği ad dosyanın sonunda olmayabilir
		}
	}
	slices.SortFunc(past, func(a, b domain.OpenChat) int { return b.LastAt.Compare(a.LastAt) })
	return append(out, past...), nil
}

// AddChat sohbeti takibe alır; sohbete /agentshell:track yazmak gerekmez. Açık sohbet hemen listeye girer. Kapalı sohbet bitmiş olarak yazılır ve VS Code'da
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
