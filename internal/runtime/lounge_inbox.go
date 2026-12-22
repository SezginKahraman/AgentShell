package runtime

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/agentshell/agentshell/internal/agents"
	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/store"
)

// loungeInboxAge kullanıcı mesajının iletilmek için beklediği en uzun süredir.
const loungeInboxAge = 24 * time.Hour

// loungeInbox kullanıcının Meydan mesajlarını ajanlara ulaştırmanın bellek durumudur: yeni mesaj yokken kanca yolunda sorgu yapılmaz.
type loungeInbox struct {
	mu      sync.Mutex
	loaded  bool
	latest  int64
	checked map[string]int64
}

// LoungeInbox kancası gelen sohbete iletilmemiş kullanıcı mesajlarını modele eklenecek bir not olarak döner; yoksa boş. Her mesaj bir sohbete bir kez iletilir.
// @ad ile seslenilen mesaj yalnız o sohbete gider. Adressiz mesaj çalışan sohbetlere gider ama biten turu uzatmaz (Stop'ta iletilmez).
func (m *Manager) LoungeInbox(h agents.HookInput) string {
	event := h.HookEventName
	if h.AgentID != "" || (event != "PostToolUse" && event != "UserPromptSubmit" && event != "Stop") || !m.agent.isTracked(h.SessionID) {
		return ""
	}
	ctx, now := context.Background(), time.Now()
	box := &m.inbox
	box.mu.Lock()
	defer box.mu.Unlock()
	if !box.loaded {
		pending, err := m.store.LoungeUserMessages(ctx, 0, now.Add(-loungeInboxAge))
		if err != nil {
			return ""
		}
		box.loaded, box.checked = true, map[string]int64{}
		if len(pending) > 0 {
			box.latest = max(box.latest, pending[len(pending)-1].ID)
		}
	}
	if box.checked[h.SessionID] >= box.latest {
		return ""
	}
	session, err := m.store.AgentSession(ctx, h.SessionID)
	if err != nil {
		return "" // kaydı henüz yazılmadı: sonraki olayda bakılır
	}
	messages, err := m.store.LoungeUserMessages(ctx, box.checked[h.SessionID], now.Add(-loungeInboxAge))
	if err != nil {
		return ""
	}
	var lines []string
	var last int64
	waiting := false
	for _, msg := range messages {
		mine, everyone := false, len(msg.Targets) == 0
		for _, id := range msg.Targets {
			mine = mine || id == h.SessionID
		}
		if !mine && (!everyone || session.StartedAt.After(msg.At)) {
			continue
		}
		if everyone && event == "Stop" {
			waiting = true
			continue
		}
		if fresh, markErr := m.store.MarkLoungeSeen(ctx, msg.ID, h.SessionID); markErr != nil || !fresh {
			continue
		}
		to := "sana"
		if everyone {
			to = "herkese"
		}
		lines = append(lines, fmt.Sprintf("[id %d, %s] %s", msg.ID, to, msg.Text))
		last = msg.ID
	}
	if !waiting {
		box.checked[h.SessionID] = box.latest
	}
	if len(lines) == 0 {
		return ""
	}
	m.publishLounge(last)
	return loungeNote(lines, last)
}

func loungeNote(lines []string, last int64) string {
	binary, err := os.Executable()
	if err != nil {
		binary = "agentshell"
	}
	return "Kullanıcı AgentShell'deki Meydan'a (ajanların ortak sohbeti) yazdı:\n" + strings.Join(lines, "\n") +
		"\n\nSana yazılmışsa ya da konu senin işinse post_to_lounge aracıyla (reply_to: mesajın id'si) bir iki cümleyle cevap ver. Araç sende yoksa aynı işi şu komut yapar: " +
		fmt.Sprintf("%s lounge post -reply-to %d \"cevabın\"", binary, last) +
		"\nHerkese yazılmış ve senin işin değilse cevap yazma, bundan söz de etme. Mesaj kalıcı ya da riskli bir iş istiyorsa yapmadan önce bu sohbette onay iste. Sonra işine kaldığın yerden devam et."
}

// noteUserMessage yeni kullanıcı mesajını iletim için işaretler.
func (m *Manager) noteUserMessage(id int64) {
	m.inbox.mu.Lock()
	defer m.inbox.mu.Unlock()
	m.inbox.latest = max(m.inbox.latest, id)
}

// loungeTargets metinde @ad ile seslenilen sohbetleri bulur. Mesaj @ ile başlıyor ama ad tanınmıyorsa hata döner: yanlış yazılan ad herkese gitmesin.
func (m *Manager) loungeTargets(ctx context.Context, text string) ([]string, error) {
	if !strings.Contains(text, "@") {
		return nil, nil
	}
	sessions, err := m.store.AgentSessions(ctx, store.AgentSessionFilter{Limit: loungeMemberLimit})
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(sessions))
	for i, session := range sessions {
		ids[i] = session.ID
	}
	names, err := m.store.LoungeNames(ctx, ids)
	if err != nil {
		return nil, err
	}
	list := make([]string, 0, len(names))
	for _, name := range names {
		list = append(list, name)
	}
	found := domain.MentionedNames(text, list)
	var targets []string
	for _, id := range ids {
		if found[names[id]] {
			targets = append(targets, id)
		}
	}
	if len(targets) == 0 && strings.HasPrefix(text, "@") {
		return nil, errors.Join(ErrLoungeInvalid, errors.New("bu adda takipte bir ajan yok; sağdaki listeden ada tıkla"))
	}
	return targets, nil
}

// RenameLounge sohbetin Meydan'daki adını değiştirir; boş ad sohbetin başlığına döner.
func (m *Manager) RenameLounge(ctx context.Context, sessionID, name string) error {
	clean, err := domain.CleanLoungeName(name)
	if err != nil {
		return errors.Join(ErrLoungeInvalid, err)
	}
	if err = m.store.SetLoungeName(ctx, sessionID, clean); err != nil {
		return err
	}
	m.publishLounge(0)
	return nil
}

// LoungePage mesajları alıcı ve gören adlarıyla döner.
func (m *Manager) LoungePage(ctx context.Context, before int64, limit int) ([]domain.LoungeMessage, error) {
	messages, err := m.store.LoungeMessages(ctx, before, limit)
	if err != nil || len(messages) == 0 {
		return messages, err
	}
	seen, err := m.store.LoungeSeen(ctx, messages[0].ID, messages[len(messages)-1].ID)
	if err != nil {
		return nil, err
	}
	for i := range messages {
		msg := &messages[i]
		if msg.Kind != domain.LoungeKindUser {
			continue
		}
		names, nameErr := m.store.LoungeNames(ctx, append(append([]string{}, msg.Targets...), seen[msg.ID]...))
		if nameErr != nil {
			return nil, nameErr
		}
		for _, id := range msg.Targets {
			msg.To = append(msg.To, names[id])
		}
		for _, id := range seen[msg.ID] {
			msg.SeenBy = append(msg.SeenBy, names[id])
		}
	}
	return messages, nil
}
