package store

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"time"
)

const (
	runRetentionSettingKey  = "run_retention_days"
	defaultRunRetentionDays = 30
)

// RunRetentionChoices biten çalıştırma kaydının kaç gün saklanabileceğidir; 0 hiç silme demektir.
var RunRetentionChoices = []int{0, 7, 14, 30, 90}

// ErrRunRetention gün sayısı seçeneklerden biri değilse döner.
var ErrRunRetention = errors.New("çalıştırma kayıtları 7, 14, 30 ya da 90 gün saklanabilir, 0 hiç silmez")

// RunRetentionDays biten çalıştırma kayıtlarının saklanacağı gün sayısıdır; yazılmamış ya da bozuksa 30.
func (s *Store) RunRetentionDays(ctx context.Context) int {
	var raw string
	if err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=?`, runRetentionSettingKey).Scan(&raw); err != nil {
		return defaultRunRetentionDays
	}
	days, err := strconv.Atoi(raw)
	if err != nil || !slices.Contains(RunRetentionChoices, days) {
		return defaultRunRetentionDays
	}
	return days
}

// SetRunRetentionDays saklama süresini yazar.
func (s *Store) SetRunRetentionDays(ctx context.Context, days int) error {
	if !slices.Contains(RunRetentionChoices, days) {
		return ErrRunRetention
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, runRetentionSettingKey, strconv.Itoa(days))
	return err
}

// ExpiredRuns before'dan önce bitmiş çalıştırmalardır, eskiden yeniye. Kayıtlı komutun ve kontrolün son çalıştırması ne kadar eski olursa olsun kalır:
// sayfalar son durumu ondan gösterir. Bir kontrolün bağlı olduğu ve süreci hâlâ yaşıyor olabilecek (unknown) çalıştırma da kalır.
func (s *Store) ExpiredRuns(ctx context.Context, before time.Time, limit int) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM runs WHERE status NOT IN ('starting','running','stopping') AND NOT (status='unknown' AND COALESCE(ended_at,'')='') AND created_at<? AND COALESCE(NULLIF(ended_at,''),created_at)<?
AND id NOT IN (SELECT id FROM (SELECT id, ROW_NUMBER() OVER (PARTITION BY command_definition_id, worktree<>'' ORDER BY created_at DESC) AS place FROM runs WHERE command_definition_id<>'') WHERE place=1)
AND id NOT IN (SELECT owner_id FROM checks WHERE owner_type='run')
AND id NOT IN (SELECT id FROM (SELECT id, ROW_NUMBER() OVER (PARTITION BY check_definition_id ORDER BY created_at DESC) AS place FROM runs WHERE check_definition_id<>'') WHERE place=1)
ORDER BY created_at LIMIT ?`, ts(before), ts(before), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// DeleteFinishedRun bitmiş bir çalıştırmanın satırını siler; bu arada yeniden etkinleşmişse dokunmaz.
func (s *Store) DeleteFinishedRun(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM runs WHERE id=? AND status NOT IN ('starting','running','stopping')`, id)
	return err
}
