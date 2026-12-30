package runtime

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/store"
)

// doneSearchMax bir aramada dönen en çok mesajdır.
const doneSearchMax = 300

// LoungeDoneSkip ayrılmayan bir mesaj ve sebebidir.
type LoungeDoneSkip struct {
	ID     int64  `json:"id"`
	Reason string `json:"reason"`
}

// LoungeDoneResult "bakıldı" isteğinin sonucudur.
type LoungeDoneResult struct {
	Done    []int64          `json:"done"`
	Skipped []LoungeDoneSkip `json:"skipped,omitempty"`
}

// MarkLoungeDone verilen mesajların konuşmalarını "bakıldı" diye ayırır ya da undo ile akışa geri alır. byUser isteğin panelden geldiğini söyler.
func (m *Manager) MarkLoungeDone(ctx context.Context, ids []int64, undo bool, sessionID string, byUser bool) (LoungeDoneResult, error) {
	result, at, by := LoungeDoneResult{Done: []int64{}}, time.Now(), "Sen"
	if undo {
		at = time.Time{}
	}
	if !byUser {
		by = m.loungeAuthor(ctx, sessionID)
	}
	for _, id := range ids {
		talk, err := m.store.LoungeThread(ctx, id)
		if err != nil {
			return result, err
		}
		reason := ""
		if len(talk) == 0 {
			reason = "mesaj yok ya da otomatik satır"
		} else if !undo {
			reason = keepsTalk(talk, m.store.UserSeen(ctx), byUser)
		}
		if reason != "" {
			result.Skipped = append(result.Skipped, LoungeDoneSkip{ID: id, Reason: reason})
			continue
		}
		if err = m.store.SetLoungeDone(ctx, id, at, by); err != nil {
			return result, err
		}
		result.Done = append(result.Done, id)
	}
	if len(result.Done) > 0 {
		m.publishLounge(0)
	}
	return result, nil
}

// keepsTalk konuşmanın neden akışta kalması gerektiğidir; ayrılabiliyorsa boş. Ajan kullanıcıdan bir şey saklayamasın diye ajana daha sıkıdır.
func keepsTalk(talk []domain.LoungeMessage, seen domain.UserSeen, byUser bool) string {
	unanswered, asked := false, false
	for _, msg := range talk {
		if msg.Question != nil && msg.Question.Status == domain.QuestionOpen {
			return "kullanıcının cevabını bekleyen soru var"
		}
		unanswered = msg.Kind == domain.LoungeKindUser || unanswered && msg.Kind != domain.LoungeKindAgent
		asked = asked || msg.Kind == domain.LoungeKindUser
		// Kullanıcının yazdığı konuşmada ajanın kendi satırının altına eklediği sonuç da cevaptır.
		if !byUser && asked && msg.Kind == domain.LoungeKindAgent && seen.UpTo > 0 && seen.Unseen(msg.ID) {
			return "kullanıcı cevabı daha görmedi"
		}
	}
	if unanswered && !byUser {
		return "kullanıcının mesajı daha cevaplanmadı"
	}
	return ""
}

// SearchLoungeDone "bakıldı" diye ayrılan konuşmalarda arar: ajan adı, madde ya da metinde query geçen son konuşmalar, bütün mesajlarıyla, eskiden yeniye.
func (m *Manager) SearchLoungeDone(ctx context.Context, query string) ([]domain.LoungeMessage, error) {
	all, err := m.LoungeFeed(ctx, 0, store.LoungeRetention, true)
	if err != nil {
		return nil, err
	}
	wanted, root, hits := domain.FoldNickname(query), map[int64]int64{}, map[int64]bool{}
	for _, msg := range all { // cevaplanan mesaj her zaman daha eskidir
		top, known := root[msg.ReplyTo]
		if !known {
			top = msg.ID
		}
		root[msg.ID] = top
		hits[top] = hits[top] || strings.Contains(domain.FoldNickname(msg.Nickname+" "+msg.WorkItem+" "+msg.Text), wanted)
	}
	found := slices.DeleteFunc(all, func(msg domain.LoungeMessage) bool { return !hits[root[msg.ID]] })
	return found[max(0, len(found)-doneSearchMax):], nil
}

// loungeAuthor sohbetin Meydan'daki adıdır; bilinmiyorsa "Ajan".
func (m *Manager) loungeAuthor(ctx context.Context, sessionID string) string {
	if sessionID != "" {
		if names, err := m.store.LoungeNames(ctx, []string{sessionID}); err == nil && names[sessionID] != "" {
			return names[sessionID]
		}
	}
	return "Ajan"
}
