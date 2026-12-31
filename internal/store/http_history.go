package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"

	"github.com/agentshell/agentshell/internal/domain"
)

const httpHistorySettingKey = "http_history_limit"

// AddHTTPHistory bir yanıtı isteğin geçmişine ekler ve aynı işlemde isteğin satırlarını limit kadar yeniye indirir
// (en eskiden başlayarak). Sıralama rowid iledir: ekleme sırası zaman sırasıdır ve zaman damgası metni
// kesirli saniyelerde sözlük sırasıyla uyuşmaz.
func (s *Store) AddHTTPHistory(ctx context.Context, entry domain.HTTPHistoryEntry, limit int) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	truncated := 0
	if entry.Truncated {
		truncated = 1
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO http_request_history(id,request_id,created_at,environment,method,url,status,duration_ms,headers,body,truncated,error) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
		entry.ID, entry.RequestID, ts(entry.CreatedAt), entry.Environment, entry.Method, entry.URL, entry.Status, entry.DurationMS, js(entry.Headers), entry.Body, truncated, entry.Error); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM http_request_history WHERE request_id=? AND rowid NOT IN (SELECT rowid FROM http_request_history WHERE request_id=? ORDER BY rowid DESC LIMIT ?)`, entry.RequestID, entry.RequestID, limit); err != nil {
		return err
	}
	return tx.Commit()
}

// HTTPHistory isteğin geçmişini yeniden eskiye özet olarak döner; başlık ve gövde yüklenmez.
func (s *Store) HTTPHistory(ctx context.Context, requestID string) ([]domain.HTTPHistoryEntry, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,request_id,created_at,environment,method,url,status,duration_ms,truncated,error FROM http_request_history WHERE request_id=? ORDER BY rowid DESC`, requestID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.HTTPHistoryEntry{}
	for rows.Next() {
		var e domain.HTTPHistoryEntry
		var created string
		var truncated int
		if err = rows.Scan(&e.ID, &e.RequestID, &created, &e.Environment, &e.Method, &e.URL, &e.Status, &e.DurationMS, &truncated, &e.Error); err != nil {
			return nil, err
		}
		e.CreatedAt, e.Truncated = parseTime(created), truncated != 0
		out = append(out, e)
	}
	return out, rows.Err()
}

// HTTPHistoryEntry tek bir girişi tam hâliyle döner. Başka bir isteğe ait giriş bulunamamış sayılır.
func (s *Store) HTTPHistoryEntry(ctx context.Context, requestID, entryID string) (domain.HTTPHistoryEntry, error) {
	var e domain.HTTPHistoryEntry
	var created, headers string
	var truncated int
	err := s.db.QueryRowContext(ctx, `SELECT id,request_id,created_at,environment,method,url,status,duration_ms,headers,body,truncated,error FROM http_request_history WHERE id=? AND request_id=?`, entryID, requestID).
		Scan(&e.ID, &e.RequestID, &created, &e.Environment, &e.Method, &e.URL, &e.Status, &e.DurationMS, &headers, &e.Body, &truncated, &e.Error)
	if errors.Is(err, sql.ErrNoRows) {
		return e, ErrNotFound
	}
	if err != nil {
		return e, err
	}
	e.CreatedAt, e.Truncated = parseTime(created), truncated != 0
	_ = json.Unmarshal([]byte(headers), &e.Headers)
	if len(e.Headers) == 0 {
		e.Headers = nil
	}
	return e, nil
}

// HTTPHistoryLimit http_history_limit ayarını döner; hiç yazılmamışsa varsayılan 5'tir.
func (s *Store) HTTPHistoryLimit(ctx context.Context) (int, error) {
	var raw string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=?`, httpHistorySettingKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.DefaultHTTPHistoryLimit, nil
	}
	if err != nil {
		return 0, err
	}
	limit, convErr := strconv.Atoi(raw)
	if convErr != nil || domain.ValidateHTTPHistoryLimit(limit) != nil {
		return domain.DefaultHTTPHistoryLimit, nil
	}
	return limit, nil
}

// SetHTTPHistoryLimit sınırı 1..50 aralığında doğrulayıp yazar. Mevcut satırlar hemen silinmez:
// budama her isteğin sonraki gönderiminde olur.
func (s *Store) SetHTTPHistoryLimit(ctx context.Context, limit int) error {
	if err := domain.ValidateHTTPHistoryLimit(limit); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, httpHistorySettingKey, strconv.Itoa(limit))
	return err
}

// Settings çalışma alanı ayarlarının güncel değerlerini döner.
func (s *Store) Settings(ctx context.Context) (domain.Settings, error) {
	limit, err := s.HTTPHistoryLimit(ctx)
	return domain.Settings{HTTPHistoryLimit: limit, RunRetentionDays: s.RunRetentionDays(ctx), WorkItemURLTemplate: s.WorkItemURLTemplate(ctx), ClaudeCLIPath: s.ClaudeCLIPath(ctx), ClaudeApp: s.ClaudeApp(ctx), WorkItemPhaseMap: s.WorkItemPhaseEntries(ctx), WorkSprints: s.WorkSprintOverrides(ctx)}, err
}
