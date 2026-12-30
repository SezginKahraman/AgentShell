package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

// LoungeRetention Meydan'da saklanan en çok mesaj sayısıdır.
const LoungeRetention = 5000

// loungeName bir sohbetin Meydan'daki adıdır: kullanıcının verdiği ad, sohbetin başlığı, yoksa takma adı. Sorguda u, s ve n takma adlı tablolar bağlanır.
const loungeName = `COALESCE(u.name,''),COALESCE(s.title,''),COALESCE(n.nickname,'')`

// answersUser bkz. domain.LoungeMessage.AnswersUser.
const answersUser = `(m.kind='agent' AND q.message_id IS NULL AND COALESCE(r.kind,'')='user')`
const loungeCols = `m.id,m.at,m.kind,m.session_id,` + loungeName + `,m.nickname,m.text,m.work_item,m.reply_to,m.event_kind,m.targets,m.page_version,COALESCE(p.id,0),COALESCE(p.title,''),COALESCE(p.version,0),COALESCE(p.diagrams,0),COALESCE(p.preview,''),COALESCE(q.options,''),COALESCE(q.status,''),COALESCE(q.answer,''),COALESCE(q.say_in_chat,''),m.done_at,m.done_by,` + answersUser
const loungeFrom = ` FROM lounge_messages m LEFT JOIN lounge_names u ON u.session_id=m.session_id LEFT JOIN agent_sessions s ON s.id=m.session_id LEFT JOIN lounge_nicks n ON n.session_id=m.session_id LEFT JOIN lounge_pages p ON p.id=m.page_id LEFT JOIN lounge_questions q ON q.message_id=m.id LEFT JOIN lounge_messages r ON r.id=m.reply_to`

// loungeDisplayName sırayla kullanıcının verdiği adı, başlığın kısa hâlini ve takma adı dener.
func loungeDisplayName(given, title, nick string) string {
	if given != "" {
		return given
	}
	if short := domain.ShortLoungeName(title); short != "" {
		return short
	}
	return nick
}

// AddLoungeMessage mesajı yazar, kimliğini doldurur ve eski satırları budar.
func (s *Store) AddLoungeMessage(ctx context.Context, m *domain.LoungeMessage) error {
	page := domain.LoungePageRef{}
	if m.Page != nil {
		page = *m.Page
	}
	result, err := s.db.ExecContext(ctx, `INSERT INTO lounge_messages(at,kind,session_id,nickname,text,work_item,reply_to,event_kind,targets,page_id,page_version) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		agentTS(m.At), m.Kind, m.SessionID, m.Nickname, m.Text, m.WorkItem, m.ReplyTo, m.EventKind, strings.Join(m.Targets, " "), page.ID, page.Version)
	if err != nil {
		return err
	}
	if m.ID, err = result.LastInsertId(); err != nil {
		return err
	}
	if m.ReplyTo > 0 { // bakıldı diye ayrılmış konuşmaya yazılınca konuşma akışa döner
		if err = s.SetLoungeDone(ctx, m.ReplyTo, time.Time{}, ""); err != nil {
			return err
		}
	}
	if m.Question != nil {
		if err = s.addQuestion(ctx, m.ID, *m.Question); err != nil {
			return err
		}
	}
	if _, err = s.db.ExecContext(ctx, `DELETE FROM lounge_messages WHERE id<=?`, m.ID-LoungeRetention); err != nil {
		return err
	}
	for _, table := range []string{"lounge_seen", "lounge_wakes", "lounge_questions"} {
		if _, err = s.db.ExecContext(ctx, `DELETE FROM `+table+` WHERE message_id<=?`, m.ID-LoungeRetention); err != nil {
			return err
		}
	}
	return nil
}

// LoungeMessages mesajları eskiden yeniye verir; before doluysa yalnız ondan eskiler.
func (s *Store) LoungeMessages(ctx context.Context, before int64, limit int) ([]domain.LoungeMessage, error) {
	if before > 0 {
		return s.loungeMessages(ctx, `WHERE m.id<? ORDER BY m.id DESC LIMIT ?`, before, limit)
	}
	return s.loungeMessages(ctx, `ORDER BY m.id DESC LIMIT ?`, limit)
}

// loungeThread bir mesajın konuşmasındaki bütün kimlikleri veren sorgudur: önce en üstteki mesaja çıkar, sonra ona bağlı cevaplara iner.
const loungeThread = `WITH RECURSIVE up(id,reply_to) AS (
 SELECT id,reply_to FROM lounge_messages WHERE id=? AND kind<>'event'
 UNION SELECT p.id,p.reply_to FROM lounge_messages p JOIN up ON p.id=up.reply_to WHERE p.kind<>'event'
), down(id) AS (
 SELECT MIN(id) FROM up
 UNION SELECT c.id FROM lounge_messages c JOIN down ON c.reply_to=down.id
) `

// LoungeThread mesajın bulunduğu konuşmadır, eskiden yeniye. Mesaj yoksa ya da otomatik satırsa boştur.
func (s *Store) LoungeThread(ctx context.Context, id int64) ([]domain.LoungeMessage, error) {
	return s.loungeMessages(ctx, `WHERE m.id IN (`+loungeThread+`SELECT id FROM down) ORDER BY m.id DESC`, id)
}

// SetLoungeDone mesajın konuşmasını "bakıldı" diye ayırır; at sıfırsa akışa geri alır, by o zaman geri alandır.
func (s *Store) SetLoungeDone(ctx context.Context, id int64, at time.Time, by string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE lounge_messages SET done_at=?,done_by=? WHERE id IN (`+loungeThread+`SELECT id FROM down)`, agentTS(at), by, id)
	return err
}

// LoungeFeed akıştaki ya da done ile "bakıldı" diye ayrılmış mesajlardır, eskiden yeniye.
func (s *Store) LoungeFeed(ctx context.Context, before int64, limit int, done bool) ([]domain.LoungeMessage, error) {
	if before <= 0 {
		before = math.MaxInt64
	}
	return s.loungeMessages(ctx, `WHERE m.id<? AND (m.done_at<>'')=? ORDER BY m.id DESC LIMIT ?`, before, done, limit)
}

// LoungeDoneCount "bakıldı" diye ayrılmış konuşma sayısıdır.
func (s *Store) LoungeDoneCount(ctx context.Context) (n int, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM lounge_messages m WHERE m.done_at<>'' AND NOT EXISTS(SELECT 1 FROM lounge_messages p WHERE p.id=m.reply_to AND p.kind<>'event')`).Scan(&n)
	return n, err
}

// AnswersToUser kullanıcının mesajlarına verilmiş son cevapların kimlikleridir, yeniden eskiye.
func (s *Store) AnswersToUser(ctx context.Context, limit int) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT m.id`+loungeFrom+` WHERE `+answersUser+` AND m.done_at='' ORDER BY m.id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []int64{}
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// loungeMessages yeniden eskiye sıralayan bir sorgunun sonucunu eskiden yeniye verir.
func (s *Store) loungeMessages(ctx context.Context, tail string, args ...any) ([]domain.LoungeMessage, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+loungeCols+loungeFrom+` `+tail, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.LoungeMessage{}
	for rows.Next() {
		var m domain.LoungeMessage
		var page domain.LoungePageRef
		var at, targets, given, title, nick, options, doneAt string
		var question domain.LoungeQuestion
		if err = rows.Scan(&m.ID, &at, &m.Kind, &m.SessionID, &given, &title, &nick, &m.Nickname, &m.Text, &m.WorkItem, &m.ReplyTo, &m.EventKind, &targets,
			&page.Version, &page.ID, &page.Title, &page.Latest, &page.Diagrams, &page.Preview, &options, &question.Status, &question.Answer, &question.SayInChat, &doneAt, &m.DoneBy, &m.AnswersUser); err != nil {
			return nil, err
		}
		if page.ID != 0 { // silinen sayfanın mesajı kalır
			m.Page = &page
		}
		if question.Status != "" {
			question.Options = strings.Split(options, "\n")
			m.Question = &question
		}
		if doneAt != "" {
			done := parseTime(doneAt)
			m.DoneAt = &done
		}
		if name := loungeDisplayName(given, title, nick); name != "" {
			m.Nickname = name
		}
		m.Targets = strings.Fields(targets)
		m.At, m.Verified = parseTime(at), m.Kind != domain.LoungeKindAgent || m.SessionID != "" || m.Nickname == domain.LoungeSystemName
		out = append(out, m)
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, rows.Err()
}

// DropRepeatedLoungePost sohbetin aynı metni since'ten sonra daha önce de yazdığı durumda yeni satırı siler ve true döner. Sayfa taşıyan satır silinmez.
func (s *Store) DropRepeatedLoungePost(ctx context.Context, id int64, sessionID string, since time.Time) (bool, error) {
	result, err := s.db.ExecContext(ctx, `DELETE FROM lounge_messages WHERE id=? AND session_id=? AND page_id=0 AND EXISTS (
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

// BindLoungeMessage sahipsiz bir ajan mesajını ve taşıdığı sayfa sürümünü sohbetine bağlar (ilk bağlayan kazanır); maddesi boşsa verilen madde yazılır.
func (s *Store) BindLoungeMessage(ctx context.Context, id int64, sessionID, workItem string) error {
	if err := affected(s.db.ExecContext(ctx, `UPDATE lounge_messages SET session_id=?, work_item=CASE WHEN work_item='' THEN ? ELSE work_item END WHERE id=? AND kind=? AND session_id=''`,
		sessionID, workItem, id, domain.LoungeKindAgent)); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE lounge_page_versions SET session_id=? WHERE (page_id,version)=(SELECT page_id,page_version FROM lounge_messages WHERE id=?)`, sessionID, id); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `UPDATE lounge_pages SET work_item=(SELECT work_item FROM lounge_messages WHERE id=?) WHERE work_item='' AND id=(SELECT page_id FROM lounge_messages WHERE id=?)`, id, id)
	return err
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

// SetLoungeName kullanıcının sohbete verdiği adı yazar; boş ad siler (sohbetin başlığına dönülür).
func (s *Store) SetLoungeName(ctx context.Context, sessionID, name string) error {
	if name == "" {
		_, err := s.db.ExecContext(ctx, `DELETE FROM lounge_names WHERE session_id=?`, sessionID)
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO lounge_names(session_id,name) VALUES(?,?) ON CONFLICT(session_id) DO UPDATE SET name=excluded.name`, sessionID, name)
	return err
}

// LoungeNames verilen sohbetlerin Meydan'daki adlarıdır; adı bulunmayan sohbet sonuçta yer almaz.
func (s *Store) LoungeNames(ctx context.Context, sessionIDs []string) (map[string]string, error) {
	out := map[string]string{}
	for _, id := range sessionIDs {
		var given, title, nick string
		err := s.db.QueryRowContext(ctx, `SELECT `+loungeName+` FROM (SELECT ? AS id) x LEFT JOIN lounge_names u ON u.session_id=x.id LEFT JOIN agent_sessions s ON s.id=x.id LEFT JOIN lounge_nicks n ON n.session_id=x.id`, id).Scan(&given, &title, &nick)
		if err != nil {
			return nil, err
		}
		if name := loungeDisplayName(given, title, nick); name != "" {
			out[id] = name
		}
	}
	return out, nil
}

// LoungeUserMessages after'dan büyük kimlikli ve since'ten yeni kullanıcı mesajlarını eskiden yeniye verir. Soru kartının cevabı eskimez: soran sohbet
// onu alana kadar listede kalır.
func (s *Store) LoungeUserMessages(ctx context.Context, after int64, since time.Time) ([]domain.LoungeMessage, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT m.id,m.at,m.text,m.targets,COALESCE(a.text,'') FROM lounge_messages m LEFT JOIN lounge_questions q ON q.answer_id=m.id LEFT JOIN lounge_messages a ON a.id=q.message_id
WHERE m.kind=? AND m.id>? AND (m.at>=? OR (q.message_id IS NOT NULL AND NOT EXISTS(SELECT 1 FROM lounge_seen s WHERE s.message_id=m.id))) ORDER BY m.id`, domain.LoungeKindUser, after, agentTS(since))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.LoungeMessage
	for rows.Next() {
		m := domain.LoungeMessage{Kind: domain.LoungeKindUser}
		var at, targets string
		if err = rows.Scan(&m.ID, &at, &m.Text, &targets, &m.Asked); err != nil {
			return nil, err
		}
		m.At, m.Targets = parseTime(at), strings.Fields(targets)
		out = append(out, m)
	}
	return out, rows.Err()
}

// MarkLoungeSeen mesajın sohbete iletildiğini yazar; ilk kez yazıldıysa true döner (mesaj bir sohbete bir kez iletilir).
func (s *Store) MarkLoungeSeen(ctx context.Context, messageID int64, sessionID string) (bool, error) {
	result, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO lounge_seen(message_id,session_id) VALUES(?,?)`, messageID, sessionID)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n > 0, err
}

// UntakenNews since'ten beri yazılan ve hiçbir sohbetin almadığı nöbetçi haberleridir.
func (s *Store) UntakenNews(ctx context.Context, since time.Time) ([]domain.LoungeMessage, error) {
	return s.loungeMessages(ctx, `WHERE m.kind=? AND m.event_kind=? AND m.at>=? AND NOT EXISTS(SELECT 1 FROM lounge_seen x WHERE x.message_id=m.id) ORDER BY m.id DESC LIMIT 20`,
		domain.LoungeKindAgent, domain.EventKindNews, agentTS(since))
}

// LoungeSeen from ile to arasındaki mesajların iletildiği sohbetlerdir.
func (s *Store) LoungeSeen(ctx context.Context, from, to int64) (map[int64][]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT message_id,session_id FROM lounge_seen WHERE message_id BETWEEN ? AND ? ORDER BY rowid`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][]string{}
	for rows.Next() {
		var id int64
		var session string
		if err = rows.Scan(&id, &session); err != nil {
			return nil, err
		}
		out[id] = append(out[id], session)
	}
	return out, rows.Err()
}

// SetLoungeWake seslenilen sohbetin uyandırılma durumunu yazar.
func (s *Store) SetLoungeWake(ctx context.Context, messageID int64, sessionID, state string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO lounge_wakes(message_id,session_id,state) VALUES(?,?,?) ON CONFLICT(message_id,session_id) DO UPDATE SET state=excluded.state`, messageID, sessionID, state)
	return err
}

// LoungeWakes from ile to arasındaki mesajlarda, mesajı henüz almamış sohbetlerin uyandırılma durumudur (mesaj -> sohbet -> durum).
func (s *Store) LoungeWakes(ctx context.Context, from, to int64) (map[int64]map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT message_id,session_id,state FROM lounge_wakes w WHERE message_id BETWEEN ? AND ?
AND NOT EXISTS(SELECT 1 FROM lounge_seen s WHERE s.message_id=w.message_id AND s.session_id=w.session_id)`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]map[string]string{}
	for rows.Next() {
		var id int64
		var session, state string
		if err = rows.Scan(&id, &session, &state); err != nil {
			return nil, err
		}
		if out[id] == nil {
			out[id] = map[string]string{}
		}
		out[id][session] = state
	}
	return out, rows.Err()
}

// DeleteLoungeMessage satırı ve iletim kayıtlarını siler; yoksa ErrNotFound.
func (s *Store) DeleteLoungeMessage(ctx context.Context, id int64) error {
	if err := affected(s.db.ExecContext(ctx, `DELETE FROM lounge_messages WHERE id=?`, id)); err != nil {
		return err
	}
	for _, table := range []string{"lounge_seen", "lounge_questions"} {
		if _, err := s.db.ExecContext(ctx, `DELETE FROM `+table+` WHERE message_id=?`, id); err != nil {
			return err
		}
	}
	return nil
}

// ReplaceLoungeEvent sohbetin aynı maddeye since'ten sonra yazdığı aynı türdeki olay satırlarını siler: art arda güncellemeler tek satır kalır. Engel bildiren satır kalır.
func (s *Store) ReplaceLoungeEvent(ctx context.Context, sessionID, eventKind, workItem string, since time.Time) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM lounge_messages WHERE kind=? AND session_id=? AND event_kind=? AND work_item=? AND at>=? AND text NOT LIKE 'Engel%'`,
		domain.LoungeKindEvent, sessionID, eventKind, workItem, agentTS(since))
	return err
}

// LoungeMessage tek bir mesajı döner; yoksa ErrNotFound.
func (s *Store) LoungeMessage(ctx context.Context, id int64) (domain.LoungeMessage, error) {
	list, err := s.loungeMessages(ctx, `WHERE m.id=?`, id)
	if err != nil {
		return domain.LoungeMessage{}, err
	}
	if len(list) == 0 {
		return domain.LoungeMessage{}, ErrNotFound
	}
	return list[0], nil
}

const (
	macNotificationsKey = "mac_notifications"
	userSeenKey         = "lounge_user_seen"
)

// UserSeen kullanıcının Meydan'da neyi gördüğüdür; hiç bildirilmediyse boştur.
func (s *Store) UserSeen(ctx context.Context) (seen domain.UserSeen) {
	_ = json.Unmarshal([]byte(s.setting(ctx, userSeenKey)), &seen)
	return seen
}

// AddUserSeen bir pencerede görülenleri kayda ekler; kayıt değiştiyse true döner. Henüz yazılmamış bir mesajı görmüş görünen kayıt başka bir
// veritabanından kalmadır (yedekten dönüş, sıfırlama) ve atlanır: kabul edilse sonraki cevaplar hiç okunmamış görünmezdi.
func (s *Store) AddUserSeen(ctx context.Context, seen domain.UserSeen) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil) // iki pencere aynı anda bildirince biri diğerini ezmesin
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var newest int64
	if err = tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(seq),0) FROM sqlite_sequence WHERE name='lounge_messages'`).Scan(&newest); err != nil || seen.UpTo > newest {
		return false, err
	}
	var saved string
	if err = tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=?`, userSeenKey).Scan(&saved); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	var old domain.UserSeen
	_ = json.Unmarshal([]byte(saved), &old)
	seen = old.Merge(seen)
	if seen.UpTo == old.UpTo && len(seen.Missed) == len(old.Missed) { // birleşim Missed'e bir şey eklemez
		return false, nil
	}
	raw, err := json.Marshal(seen)
	if err != nil {
		return false, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, userSeenKey, string(raw)); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// MacNotifications Meydan'ın macOS bildirimi gönderip göndermeyeceğini döner; yazılmamışsa kapalıdır.
func (s *Store) MacNotifications(ctx context.Context) bool {
	var raw string
	return s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=?`, macNotificationsKey).Scan(&raw) == nil && raw == "true"
}

func (s *Store) SetMacNotifications(ctx context.Context, on bool) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, macNotificationsKey, strconv.FormatBool(on))
	return err
}
