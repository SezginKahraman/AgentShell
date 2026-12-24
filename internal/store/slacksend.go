package store

import (
	"context"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

// SlackSendRetention gönderilen metnin saklanma süresidir. Metni silinen satır, kişinin DM kanalını tanımak için kalır.
const SlackSendRetention = 72 * time.Hour

// SaveSlackSend gönderimi yazar; aynı araç çağrısının satırı varsa günceller.
func (s *Store) SaveSlackSend(ctx context.Context, v *domain.SlackSend) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO slack_sends(key,at,target,channel,thread_ts,text,session_id,status,question_id) VALUES(?,?,?,?,?,?,?,?,?)
ON CONFLICT(key) DO UPDATE SET at=excluded.at,channel=excluded.channel,text=excluded.text,status=excluded.status,question_id=excluded.question_id`,
		v.Key, agentTS(v.At), v.Target, v.Channel, v.ThreadTS, v.Text, v.SessionID, v.Status, v.QuestionID)
	if err != nil {
		return err
	}
	return s.db.QueryRowContext(ctx, `SELECT id FROM slack_sends WHERE key=?`, v.Key).Scan(&v.ID)
}

func (s *Store) DeleteSlackSend(ctx context.Context, key string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM slack_sends WHERE key=?`, key)
	return err
}

// DropPendingSlackSends sohbetin sonucu gelmeyen gönderimlerini siler.
func (s *Store) DropPendingSlackSends(ctx context.Context, sessionID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM slack_sends WHERE session_id=? AND status=?`, sessionID, domain.SendPending)
	return err
}

// SlackSends since'ten sonraki gönderimleri eskiden yeniye, ajanların Meydan'daki adıyla verir.
func (s *Store) SlackSends(ctx context.Context, since time.Time) ([]domain.SlackSend, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT x.id,x.key,x.at,x.target,x.channel,x.thread_ts,x.text,x.session_id,x.status,x.question_id,`+loungeName+` FROM slack_sends x
LEFT JOIN lounge_names u ON u.session_id=x.session_id LEFT JOIN agent_sessions s ON s.id=x.session_id LEFT JOIN lounge_nicks n ON n.session_id=x.session_id
WHERE x.at>=? AND x.text<>'' ORDER BY x.at,x.id`, agentTS(since))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.SlackSend
	for rows.Next() {
		var v domain.SlackSend
		var at, given, title, nick string
		if err = rows.Scan(&v.ID, &v.Key, &at, &v.Target, &v.Channel, &v.ThreadTS, &v.Text, &v.SessionID, &v.Status, &v.QuestionID, &given, &title, &nick); err != nil {
			return nil, err
		}
		if v.At, v.By = parseTime(at), loungeDisplayName(given, title, nick); v.By == "" {
			v.By = "Bir ajan"
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// SlackDirectChannels kişilerin (U...) bilinen DM kanallarıdır (D...).
func (s *Store) SlackDirectChannels(ctx context.Context) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT target,channel FROM slack_sends WHERE channel<>'' AND target<>channel`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var target, channel string
		if err = rows.Scan(&target, &channel); err != nil {
			return nil, err
		}
		out[target] = channel
	}
	return out, rows.Err()
}

// PruneSlackSends saklama süresi dolan metinleri siler.
func (s *Store) PruneSlackSends(ctx context.Context, now time.Time) error {
	old := agentTS(now.Add(-SlackSendRetention))
	if _, err := s.db.ExecContext(ctx, `DELETE FROM slack_sends WHERE at<? AND (channel='' OR channel=target)`, old); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `UPDATE slack_sends SET text='' WHERE at<? AND text<>''`, old)
	return err
}

// SetReplyForced kullanıcının, benzer ya da yeni bir mesaj gittiğini görerek onayladığını yazar.
func (s *Store) SetReplyForced(ctx context.Context, id int64, forced bool) error {
	return affected(s.db.ExecContext(ctx, `UPDATE lounge_replies SET forced=? WHERE id=?`, forced, id))
}
