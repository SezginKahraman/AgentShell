package store

import (
	"context"
	"strconv"
)

const agentAutoTrackKey = "agent_auto_track"

// AgentAutoTrack yeni sohbetlerin kendiliğinden takibe alınıp alınmayacağını döner; yazılmamışsa kapalıdır.
func (s *Store) AgentAutoTrack(ctx context.Context) bool {
	var raw string
	return s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=?`, agentAutoTrackKey).Scan(&raw) == nil && raw == "true"
}

// SetAgentAutoTrack agent_auto_track ayarını yazar.
func (s *Store) SetAgentAutoTrack(ctx context.Context, on bool) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, agentAutoTrackKey, strconv.FormatBool(on))
	return err
}

// SetAgentOptOut kullanıcının bir sohbeti takipten çıkardığını saklar (ya da siler); sohbetin kaydı olmasa da çalışır.
func (s *Store) SetAgentOptOut(ctx context.Context, sessionID string, out bool) error {
	query := `DELETE FROM agent_opt_outs WHERE session_id=?`
	if out {
		query = `INSERT OR IGNORE INTO agent_opt_outs(session_id) VALUES(?)`
	}
	_, err := s.db.ExecContext(ctx, query, sessionID)
	return err
}

// OptedOutAgentSessionIDs kullanıcının takipten çıkardığı sohbetlerdir: otomatik takip bunlara dokunmaz. tracked_at'i boş satır hiç takibe alınmamıştır
// (takip komutundan önceki kayıtlar toplu olarak takipsiz yapıldı); o bir kullanıcı kararı değildir.
func (s *Store) OptedOutAgentSessionIDs(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM agent_sessions WHERE tracked=0 AND COALESCE(tracked_at,'')<>'' UNION SELECT session_id FROM agent_opt_outs`)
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
