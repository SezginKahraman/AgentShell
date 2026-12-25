package store

import (
	"context"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

// DayTransitions from (dahil) ile to (hariç) arasındaki durum geçişleridir, eskiden yeniye.
func (s *Store) DayTransitions(ctx context.Context, from, to time.Time) ([]domain.WorkItemTransition, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT key,at,to_status FROM work_item_transitions WHERE at>=? AND at<? ORDER BY at,id`, agentTS(from), agentTS(to))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.WorkItemTransition
	for rows.Next() {
		var t domain.WorkItemTransition
		var at string
		if err = rows.Scan(&t.Key, &at, &t.ToStatus); err != nil {
			return nil, err
		}
		t.At = parseTime(at)
		out = append(out, t)
	}
	return out, rows.Err()
}

// DoneCandidates bütün maddelerin, bitenleri seçmeye yeten alanlarıdır (kayıt metinleri okunmaz: takvim sık yenilenir).
func (s *Store) DoneCandidates(ctx context.Context) ([]domain.WorkItem, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT key,title,parent_key,hidden,source,live_at FROM work_items`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.WorkItem
	for rows.Next() {
		var item domain.WorkItem
		if err = rows.Scan(&item.Key, &item.Title, &item.ParentKey, &item.Hidden, &item.Source, &item.LiveAtExplicit); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

const digestSentKey = "digest_sent"

// DigestSent son gösterilen özetin adıdır ("2026-12-25 morning"): yeniden başlayan AgentShell aynı özeti ikinci kez bildirmez.
func (s *Store) DigestSent(ctx context.Context) string { return s.setting(ctx, digestSentKey) }

func (s *Store) SetDigestSent(ctx context.Context, name string) error {
	return s.setSetting(ctx, digestSentKey, name)
}
