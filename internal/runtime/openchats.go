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

// SetOpenChats açık sohbetlerin kaynağını verir (chat.OpenChats); verilmezse yalnız hook olayları bilinir.
func (m *Manager) SetOpenChats(list func() []domain.OpenChat) { m.openChats.Store(&list) }

func (m *Manager) listOpenChats() []domain.OpenChat {
	if list := m.openChats.Load(); list != nil {
		return (*list)()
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
		if !slices.ContainsFunc(members, func(member LoungeMember) bool { return member.SessionID == open.ID }) {
			out = append(out, open)
		}
	}
	slices.SortFunc(out, func(a, b domain.OpenChat) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// AddOpenChat açık bir sohbeti takibe alır ve hemen listeye koyar; sohbete /agentshell:track yazmak gerekmez.
func (m *Manager) AddOpenChat(ctx context.Context, id string) error {
	chats := m.listOpenChats()
	i := slices.IndexFunc(chats, func(c domain.OpenChat) bool { return c.ID == id })
	if i < 0 {
		return errors.Join(store.ErrNotFound, errors.New("sohbet artık açık değil"))
	}
	if err := m.reopenSession(ctx, chats[i], true); err != nil {
		return err
	}
	return m.SetAgentTracked(ctx, id, true)
}

// reopenSession açık sohbetin satırını listede görünecek hâle getirir. create satır yoksa oluşturur ve sohbeti şimdi hareket etmiş sayar.
func (m *Manager) reopenSession(ctx context.Context, open domain.OpenChat, create bool) error {
	m.stateMu.Lock()
	defer m.stateMu.Unlock()
	now := time.Now().UTC()
	session, err := m.store.AgentSession(ctx, open.ID)
	switch {
	case errors.Is(err, store.ErrNotFound) && create:
		session = domain.AgentSession{ID: open.ID, Client: chatClient, Title: capTitle(open.Name), Cwd: open.Cwd, StartedAt: open.StartedAt, LastEventAt: now, State: domain.AgentEnded}
	case err != nil:
		return err
	}
	if create {
		session.LastEventAt = now
	}
	if session.State == domain.AgentEnded {
		session.State, session.StateSince, session.EndedAt, session.EndReason = openChatState(open), open.StartedAt, nil, ""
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
