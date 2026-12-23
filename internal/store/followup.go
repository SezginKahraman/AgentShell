package store

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

// ErrFollowUpExists aynı maddede aynı soru zaten açıktır.
var ErrFollowUpExists = errors.New("bu maddede aynı takip zaten var")

const followUpCols = `id,key,question,condition,met,due_at,next_at,status,source,session_id,created_at,updated_at,checked_at,attempts,fails,result,evidence,run_session,replaced,forced,dir`

func optionalTime(raw string) *time.Time {
	if at := parseTime(raw); !at.IsZero() {
		return &at
	}
	return nil
}

func optionalTS(at *time.Time) string {
	if at == nil {
		return ""
	}
	return agentTS(*at)
}

func scanFollowUp(row scanner) (domain.FollowUp, error) {
	var f domain.FollowUp
	var due, next, created, updated, checked string
	err := row.Scan(&f.ID, &f.Key, &f.Question, &f.Condition, &f.Met, &due, &next, &f.Status, &f.Source, &f.SessionID, &created, &updated, &checked, &f.Attempts, &f.Fails, &f.Result, &f.Evidence, &f.RunSession, &f.Replaced, &f.Forced, &f.Dir)
	if errors.Is(err, sql.ErrNoRows) {
		return f, ErrNotFound
	}
	f.DueAt, f.NextAt, f.CreatedAt, f.UpdatedAt, f.CheckedAt = optionalTime(due), parseTime(next), parseTime(created), parseTime(updated), optionalTime(checked)
	return f, err
}

// AddFollowUp takibi yazar; aynı maddede aynı soru açıksa ErrFollowUpExists döner.
func (s *Store) AddFollowUp(ctx context.Context, f *domain.FollowUp) error {
	result, err := s.db.ExecContext(ctx, `INSERT INTO follow_ups(key,question,condition,due_at,next_at,status,source,session_id,dir,created_at,updated_at)
SELECT ?,?,?,?,?,?,?,?,?,?,? WHERE NOT EXISTS(SELECT 1 FROM follow_ups WHERE key=? AND question=? AND status IN ('waiting','running'))`,
		f.Key, f.Question, f.Condition, optionalTS(f.DueAt), agentTS(f.NextAt), f.Status, f.Source, f.SessionID, f.Dir, agentTS(f.CreatedAt), agentTS(f.UpdatedAt), f.Key, f.Question)
	if err != nil {
		return err
	}
	if n, countErr := result.RowsAffected(); countErr != nil || n == 0 {
		return errors.Join(ErrFollowUpExists, countErr)
	}
	f.ID, err = result.LastInsertId()
	return err
}

func (s *Store) FollowUp(ctx context.Context, id int64) (domain.FollowUp, error) {
	return scanFollowUp(s.db.QueryRowContext(ctx, `SELECT `+followUpCols+` FROM follow_ups WHERE id=?`, id))
}

// FollowUps açık takipleri (sıradaki önce) ve since'ten sonra kapananları döner; key doluysa yalnız o maddeninkileri.
func (s *Store) FollowUps(ctx context.Context, key string, since time.Time) ([]domain.FollowUp, error) {
	return s.followUps(ctx, `WHERE (?='' OR key=?) AND (status IN ('waiting','running','needs_user') OR updated_at>=?)
ORDER BY CASE status WHEN 'needs_user' THEN 0 WHEN 'running' THEN 1 WHEN 'waiting' THEN 2 ELSE 3 END, CASE WHEN status IN ('done','cancelled') THEN '' ELSE next_at END, updated_at DESC LIMIT 200`, key, key, agentTS(since))
}

// DueFollowUps zamanı gelmiş takiplerdir, en eskisi önce.
func (s *Store) DueFollowUps(ctx context.Context, now time.Time) ([]domain.FollowUp, error) {
	return s.followUps(ctx, `WHERE status='waiting' AND next_at<=? ORDER BY next_at,id LIMIT 50`, agentTS(now))
}

func (s *Store) followUps(ctx context.Context, where string, args ...any) ([]domain.FollowUp, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+followUpCols+` FROM follow_ups `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.FollowUp{}
	for rows.Next() {
		f, scanErr := scanFollowUp(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// MoveFollowUp takibi yalnız durumu hâlâ from ise f'nin durumuna taşır; değilse false döner (bu arada vazgeçilmiş ya da bakılmış olabilir).
func (s *Store) MoveFollowUp(ctx context.Context, f domain.FollowUp, from string) (bool, error) {
	result, err := s.db.ExecContext(ctx, `UPDATE follow_ups SET status=?,met=?,next_at=?,updated_at=?,checked_at=?,attempts=?,fails=?,result=?,evidence=?,run_session=?,replaced=?,forced=? WHERE id=? AND status=?`,
		f.Status, boolInt(f.Met), agentTS(f.NextAt), agentTS(time.Now()), optionalTS(f.CheckedAt), f.Attempts, f.Fails, f.Result, f.Evidence, f.RunSession, f.Replaced, boolInt(f.Forced), f.ID, from)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n > 0, err
}

// ReviveFollowUps AgentShell kapanırken yarım kalan bakışları yeniden sıraya koyar.
func (s *Store) ReviveFollowUps(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `UPDATE follow_ups SET status='waiting' WHERE status='running'`)
	return err
}

// OpenFollowUpCount açık takiplerin sayısıdır.
func (s *Store) OpenFollowUpCount(ctx context.Context) (n int, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT count(*) FROM follow_ups WHERE status IN ('waiting','running')`).Scan(&n)
	return n, err
}

const (
	followUpsPausedKey = "follow_ups_paused"
	followUpSummaryKey = "follow_ups_summary_day"
)

func (s *Store) setting(ctx context.Context, key string) string {
	var raw string
	_ = s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=?`, key).Scan(&raw)
	return raw
}

func (s *Store) setSetting(ctx context.Context, key, value string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}

// FollowUpsPaused kullanıcının takip saatini durdurup durdurmadığıdır.
func (s *Store) FollowUpsPaused(ctx context.Context) bool {
	return s.setting(ctx, followUpsPausedKey) == "true"
}

func (s *Store) SetFollowUpsPaused(ctx context.Context, paused bool) error {
	return s.setSetting(ctx, followUpsPausedKey, strconv.FormatBool(paused))
}

// FollowUpSummaryDay sabah özetinin en son yazıldığı gündür (2026-12-23).
func (s *Store) FollowUpSummaryDay(ctx context.Context) string {
	return s.setting(ctx, followUpSummaryKey)
}

func (s *Store) SetFollowUpSummaryDay(ctx context.Context, day string) error {
	return s.setSetting(ctx, followUpSummaryKey, day)
}
