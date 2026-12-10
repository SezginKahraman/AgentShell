package store

import (
	"context"
	"errors"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

// ObserveWorkItemStatus bir konuşmanın Jira'dan okuduğu durumu, hook'un gözlemlediği jira_get_issue gibi yazar: durum ve kategori, durum değiştiyse status_changed_at
// ve (önceki durum biliniyorsa) gözlenen bir geçiş satırı. Fazı (AgentShell fazı) ve madde kaydını değiştirmez. Madde yoksa gözlenen kaynakla oluşturulur.
// Dönen kimlik yazılan geçiş satırınındır (geçiş yazılmadıysa 0); actor boş kalır, konuşma bilindiğinde SetWorkItemTransitionActor yazar.
func (s *Store) ObserveWorkItemStatus(ctx context.Context, key, status, category string, at time.Time) (int64, error) {
	item, err := s.WorkItem(ctx, key)
	switch {
	case errors.Is(err, ErrNotFound):
		item = domain.WorkItem{Key: key, Source: domain.WorkItemSourceObserved}
	case err != nil:
		return 0, err
	}
	var transitionID int64
	switch {
	case status != item.Status:
		if item.Status != "" {
			tr := domain.WorkItemTransition{Key: key, At: at, FromStatus: item.Status, ToStatus: status, Source: domain.TransitionSourceObserved}
			if err = s.InsertWorkItemTransition(ctx, &tr); err != nil {
				return 0, err
			}
			transitionID = tr.ID
		}
		item.StatusChangedAt, item.StatusCategory = at, category
	case category != "":
		item.StatusCategory = category
	default:
		return 0, nil
	}
	item.Status = status
	item.UpdatedAt = time.Time{}
	return transitionID, s.UpsertWorkItem(ctx, &item)
}

// SetWorkItemTransitionActor geçiş satırının yapanını yazar; yalnız satırın yapanı boşsa (ilk yazan kazanır).
func (s *Store) SetWorkItemTransitionActor(ctx context.Context, id int64, actor string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE work_item_transitions SET actor=? WHERE id=? AND actor=''`, actor, id)
	return err
}
