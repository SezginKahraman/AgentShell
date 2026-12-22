package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

// LoungeRetention Meydan'da saklanan en çok mesaj sayısıdır.
const LoungeRetention = 5000

const loungeCols = `m.id,m.at,m.kind,m.session_id,COALESCE(n.nickname,m.nickname),m.text,m.work_item,m.reply_to,m.event_kind`
const loungeFrom = ` FROM lounge_messages m LEFT JOIN lounge_nicks n ON n.session_id=m.session_id AND m.session_id<>''`

// AddLoungeMessage mesajı yazar, kimliğini doldurur ve eski satırları budar.
func (s *Store) AddLoungeMessage(ctx context.Context, m *domain.LoungeMessage) error {
	result, err := s.db.ExecContext(ctx, `INSERT INTO lounge_messages(at,kind,session_id,nickname,text,work_item,reply_to,event_kind) VALUES(?,?,?,?,?,?,?,?)`,
		agentTS(m.At), m.Kind, m.SessionID, m.Nickname, m.Text, m.WorkItem, m.ReplyTo, m.EventKind)
	if err != nil {
		return err
	}
	if m.ID, err = result.LastInsertId(); err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `DELETE FROM lounge_messages WHERE id<=?`, m.ID-LoungeRetention)
	return err
}

// LoungeMessages mesajları eskiden yeniye verir; before doluysa yalnız ondan eskiler.
func (s *Store) LoungeMessages(ctx context.Context, before int64, limit int) ([]domain.LoungeMessage, error) {
	query, args := `SELECT `+loungeCols+loungeFrom, []any{}
	if before > 0 {
		query += ` WHERE m.id<?`
		args = append(args, before)
	}
	rows, err := s.db.QueryContext(ctx, query+` ORDER BY m.id DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.LoungeMessage{}
	for rows.Next() {
		var m domain.LoungeMessage
		var at string
		if err = rows.Scan(&m.ID, &at, &m.Kind, &m.SessionID, &m.Nickname, &m.Text, &m.WorkItem, &m.ReplyTo, &m.EventKind); err != nil {
			return nil, err
		}
		m.At, m.Verified = parseTime(at), m.Kind != domain.LoungeKindAgent || m.SessionID != ""
		out = append(out, m)
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, rows.Err()
}

// DropRepeatedLoungePost sohbetin aynı metni since'ten sonra daha önce de yazdığı durumda yeni satırı siler ve true döner.
func (s *Store) DropRepeatedLoungePost(ctx context.Context, id int64, sessionID string, since time.Time) (bool, error) {
	result, err := s.db.ExecContext(ctx, `DELETE FROM lounge_messages WHERE id=? AND session_id=? AND EXISTS (
 SELECT 1 FROM lounge_messages old WHERE old.id<? AND old.session_id=? AND old.kind=? AND old.at>=? AND old.text=lounge_messages.text)`,
		id, sessionID, id, sessionID, domain.LoungeKindAgent, agentTS(since))
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n > 0, err
}

// LoungeEventExists sohbetin since'ten sonra aynı olay satırını yazıp yazmadığını söyler.
func (s *Store) LoungeEventExists(ctx context.Context, sessionID, eventKind, text string, since time.Time) (bool, error) {
	var found bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM lounge_messages WHERE session_id=? AND event_kind=? AND text=? AND at>=?)`,
		sessionID, eventKind, text, agentTS(since)).Scan(&found)
	return found, err
}

// LastLoungeDeploy sohbetin bu iş (job) için yazdığı son deploy satırını ve zamanını verir; yoksa metin boştur.
func (s *Store) LastLoungeDeploy(ctx context.Context, sessionID, job string, since time.Time) (text string, at time.Time, err error) {
	var stamp string
	err = s.db.QueryRowContext(ctx, `SELECT text,at FROM lounge_messages WHERE session_id=? AND event_kind='deploy' AND (text LIKE '%: '||? OR instr(text,': '||?||' ')>0) AND at>=? ORDER BY id DESC LIMIT 1`,
		sessionID, job, job, agentTS(since)).Scan(&text, &stamp)
	if errors.Is(err, sql.ErrNoRows) {
		return "", time.Time{}, nil
	}
	return text, parseTime(stamp), err
}

// LoungePostCount since'ten sonraki ajan mesajı sayısıdır (hız sınırı).
func (s *Store) LoungePostCount(ctx context.Context, since time.Time) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM lounge_messages WHERE kind=? AND at>=?`, domain.LoungeKindAgent, agentTS(since)).Scan(&n)
	return n, err
}

// BindLoungeMessage sahipsiz bir ajan mesajını sohbetine bağlar (ilk bağlayan kazanır); maddesi boşsa verilen madde yazılır.
func (s *Store) BindLoungeMessage(ctx context.Context, id int64, sessionID, workItem string) error {
	return affected(s.db.ExecContext(ctx, `UPDATE lounge_messages SET session_id=?, work_item=CASE WHEN work_item='' THEN ? ELSE work_item END WHERE id=? AND kind=? AND session_id=''`,
		sessionID, workItem, id, domain.LoungeKindAgent))
}

// LoungeNickname sohbetin takma adını döner ve yoksa oluşturur. wanted geçerli ve boştaysa sohbetin yeni adı olur; başkasınınsa mevcut ad (yoksa üretilen) kalır.
func (s *Store) LoungeNickname(ctx context.Context, sessionID, wanted string) (string, error) {
	if wanted != "" && domain.ValidateNickname(wanted) == nil {
		// fold tekildir: ad başka bir sohbetinse satır değişmez.
		if _, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO lounge_nicks(session_id,nickname,fold) VALUES(?,?,?)`, sessionID, wanted, domain.FoldNickname(wanted)); err != nil {
			return "", err
		}
		if _, err := s.db.ExecContext(ctx, `UPDATE OR IGNORE lounge_nicks SET nickname=?, fold=? WHERE session_id=?`, wanted, domain.FoldNickname(wanted), sessionID); err != nil {
			return "", err
		}
	}
	for attempt := range 1000 {
		var nick string
		err := s.db.QueryRowContext(ctx, `SELECT nickname FROM lounge_nicks WHERE session_id=?`, sessionID).Scan(&nick)
		if err == nil || !errors.Is(err, sql.ErrNoRows) {
			return nick, err
		}
		nick = domain.GeneratedNickname(sessionID, attempt)
		if _, err = s.db.ExecContext(ctx, `INSERT OR IGNORE INTO lounge_nicks(session_id,nickname,fold) VALUES(?,?,?)`, sessionID, nick, domain.FoldNickname(nick)); err != nil {
			return "", err
		}
	}
	return "", errors.New("boş takma ad bulunamadı")
}
