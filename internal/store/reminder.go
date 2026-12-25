package store

import (
	"context"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

const reminderCols = `id,text,at,work_item,status`

func (s *Store) reminders(ctx context.Context, query string, args ...any) ([]domain.Reminder, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Reminder{}
	for rows.Next() {
		var r domain.Reminder
		var at string
		if err = rows.Scan(&r.ID, &r.Text, &at, &r.WorkItem, &r.Status); err != nil {
			return nil, err
		}
		r.At = parseTime(at)
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) AddReminder(ctx context.Context, r *domain.Reminder) error {
	result, err := s.db.ExecContext(ctx, `INSERT INTO reminders(text,at,work_item,status) VALUES(?,?,?,?)`, r.Text, agentTS(r.At), r.WorkItem, r.Status)
	if err != nil {
		return err
	}
	r.ID, err = result.LastInsertId()
	return err
}

// Reminders açık hatırlatmaları (bekleyen ve çalıp kapatılmamış) zaman sırasıyla döner.
func (s *Store) Reminders(ctx context.Context) ([]domain.Reminder, error) {
	return s.reminders(ctx, `SELECT `+reminderCols+` FROM reminders WHERE status IN (?,?) ORDER BY at,id`, domain.ReminderWaiting, domain.ReminderDue)
}

// RingReminders zamanı gelenleri çalmış sayar ve onları döner; aynı hatırlatma iki kez dönmez.
func (s *Store) RingReminders(ctx context.Context, now time.Time) ([]domain.Reminder, error) {
	return s.reminders(ctx, `UPDATE reminders SET status=? WHERE status=? AND at<=? RETURNING `+reminderCols, domain.ReminderDue, domain.ReminderWaiting, agentTS(now))
}

// MoveReminder açık hatırlatmayı kapatır ya da yeni zamana kurar; açık değilse ErrNotFound döner.
func (s *Store) MoveReminder(ctx context.Context, id int64, status string, at time.Time) error {
	result, err := s.db.ExecContext(ctx, `UPDATE reminders SET status=?, at=COALESCE(NULLIF(?,''),at) WHERE id=? AND status<>?`, status, agentTS(at), id, domain.ReminderDone)
	if err != nil {
		return err
	}
	if n, countErr := result.RowsAffected(); countErr != nil || n == 0 {
		return ErrNotFound
	}
	return nil
}
