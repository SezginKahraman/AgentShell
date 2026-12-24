package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

// ReplyRetention kapanmış ya da unutulmuş cevap kartlarının saklanma süresidir: içlerinde başkasının mesajı vardır, gereğinden uzun durmaz.
const ReplyRetention = 30 * 24 * time.Hour

const replyCols = `id,created_at,updated_at,status,source,channel,channel_id,thread_ts,message_ts,person,message,draft,note,work_item,session_id,priority,forced`

func scanReply(row interface{ Scan(...any) error }) (domain.LoungeReply, error) {
	var r domain.LoungeReply
	var created, updated string
	err := row.Scan(&r.ID, &created, &updated, &r.Status, &r.Source, &r.Channel, &r.ChannelID, &r.ThreadTS, &r.MessageTS, &r.Person, &r.Message, &r.Draft, &r.Note, &r.WorkItem, &r.SessionID, &r.Priority, &r.Forced)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	r.CreatedAt, r.UpdatedAt = parseTime(created), parseTime(updated)
	return r, err
}

// AddReply kartı yazar. Aynı Slack mesajının kartı zaten varsa yenisi açılmaz; var olan döner (created false).
func (s *Store) AddReply(ctx context.Context, r domain.LoungeReply, now time.Time) (reply domain.LoungeReply, created bool, err error) {
	result, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO lounge_replies(created_at,updated_at,status,source,channel,channel_id,thread_ts,message_ts,person,message,draft,work_item,session_id,priority) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		agentTS(now), agentTS(now), r.Status, r.Source, r.Channel, r.ChannelID, r.ThreadTS, r.MessageTS, r.Person, r.Message, r.Draft, r.WorkItem, r.SessionID, r.Priority)
	if err != nil {
		return reply, false, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return reply, false, err
	}
	reply, err = scanReply(s.db.QueryRowContext(ctx, `SELECT `+replyCols+` FROM lounge_replies WHERE source=? AND channel_id=? AND message_ts=?`, r.Source, r.ChannelID, r.MessageTS))
	return reply, n > 0, err
}

// SetReplyPriority kartın önceliğini yazar. updated_at değişmez: kullanıcının o sırada verdiği karar geçersiz olmasın. Kullanıcının belirlediği önceliği
// ajan değiştiremez (ErrConflict).
func (s *Store) SetReplyPriority(ctx context.Context, id int64, priority string, byUser bool) (domain.LoungeReply, error) {
	result, err := s.db.ExecContext(ctx, `UPDATE lounge_replies SET priority=?,priority_user=? WHERE id=? AND (? OR priority_user=0)`, priority, byUser, id, byUser)
	if err != nil {
		return domain.LoungeReply{}, err
	}
	reply, err := s.Reply(ctx, id)
	if err != nil {
		return reply, err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return reply, fmt.Errorf("%w: bu kartın önceliğini kullanıcı belirledi (%s), değiştirme", ErrConflict, reply.Priority)
	}
	return reply, nil
}

// PruneReplies saklama süresi dolan kartları siler.
func (s *Store) PruneReplies(ctx context.Context, now time.Time) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM lounge_replies WHERE updated_at<?`, agentTS(now.Add(-ReplyRetention)))
	return err
}

func (s *Store) Reply(ctx context.Context, id int64) (domain.LoungeReply, error) {
	return scanReply(s.db.QueryRowContext(ctx, `SELECT `+replyCols+` FROM lounge_replies WHERE id=?`, id))
}

// Replies açık kartları ve since'ten sonra kapananları yeniden eskiye verir.
func (s *Store) Replies(ctx context.Context, since time.Time) ([]domain.LoungeReply, error) {
	return s.replies(ctx, `WHERE status NOT IN ('sent','rejected','withdrawn') OR updated_at>=? ORDER BY id DESC LIMIT 100`, agentTS(since))
}

func (s *Store) replies(ctx context.Context, where string, args ...any) ([]domain.LoungeReply, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+replyCols+` FROM lounge_replies `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.LoungeReply{}
	for rows.Next() {
		r, scanErr := scanReply(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// MoveReply kartı yalnız from durumlarından birindeyken to durumuna geçirir (iki pencereden gelen çift onay tek kez işler); değilse ErrConflict.
// nil metinlere dokunulmaz. seen doluysa kart o andan beri değişmemiş olmalıdır: kullanıcı yalnız gördüğü hâl için karar verir.
func (s *Store) MoveReply(ctx context.Context, id int64, from []string, to string, draft, note, sessionID *string, seen *time.Time, now time.Time) (domain.LoungeReply, error) {
	set, args := `status=?,updated_at=?,handed=0`, []any{to, agentTS(now)}
	for _, field := range []struct {
		name  string
		value *string
	}{{"draft", draft}, {"note", note}, {"session_id", sessionID}} {
		if field.value != nil {
			set += "," + field.name + "=?"
			args = append(args, *field.value)
		}
	}
	args = append(args, id)
	for _, status := range from {
		args = append(args, status)
	}
	where := ` WHERE id=? AND status IN (?` + strings.Repeat(",?", len(from)-1) + `)`
	if seen != nil {
		where += ` AND updated_at=?`
		args = append(args, agentTS(*seen))
	}
	result, err := s.db.ExecContext(ctx, `UPDATE lounge_replies SET `+set+where, args...)
	if err != nil {
		return domain.LoungeReply{}, err
	}
	reply, err := s.Reply(ctx, id)
	if err != nil {
		return reply, err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return reply, fmt.Errorf("%w: kart bu arada değişti (şu an: %s), son hâline bakıp yeniden karar ver", ErrConflict, reply.Status)
	}
	return reply, nil
}

// ReplyDecisions henüz teslim edilmemiş kararlardır (onay, düzeltme isteği ve ret).
func (s *Store) ReplyDecisions(ctx context.Context) ([]domain.LoungeReply, error) {
	return s.replies(ctx, `WHERE id IN (SELECT id FROM lounge_replies WHERE handed=0 AND status IN ('approved','revise','rejected'))`)
}

// HandReply kararı teslim edilmiş işaretler; onaylanan kart sending olur (gönderim en çok bir kez istenir). Başka bir bekleyen aldıysa false döner.
func (s *Store) HandReply(ctx context.Context, r domain.LoungeReply, now time.Time) (bool, error) {
	next := r.Status
	if r.Status == domain.ReplyApproved {
		next = domain.ReplySending
	}
	result, err := s.db.ExecContext(ctx, `UPDATE lounge_replies SET handed=1,status=?,updated_at=? WHERE id=? AND handed=0 AND status=? AND updated_at=?`, next, agentTS(now), r.ID, r.Status, agentTS(r.UpdatedAt))
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n > 0, err
}
