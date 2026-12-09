package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

// workItemReadCols okumalarda kullanılır: yazılan sütunlara madde kaydı alanları eklenir (onları yalnız ApplyWorkItemRecord yazar).
const workItemReadCols = workItemCols + `,status_note,next_step,blocked_by,open_points,details`

const workItemCols = `key,title,title_source,status,status_category,issue_type,parent_key,priority,blocked,blocked_reason,hidden,in_notes,note_name,source,status_changed_at,updated_at`

func scanWorkItem(row scanner) (domain.WorkItem, error) {
	var v domain.WorkItem
	var blocked, hidden, inNotes int
	var changed, updated string
	err := row.Scan(&v.Key, &v.Title, &v.TitleSource, &v.Status, &v.StatusCategory, &v.IssueType, &v.ParentKey, &v.Priority, &blocked, &v.BlockedReason,
		&hidden, &inNotes, &v.NoteName, &v.Source, &changed, &updated, &v.StatusNote, &v.NextStep, &v.BlockedBy, &v.OpenPoints, &v.Details)
	if errors.Is(err, sql.ErrNoRows) {
		return v, ErrNotFound
	}
	if err != nil {
		return v, err
	}
	v.Blocked, v.Hidden, v.InNotes = blocked != 0, hidden != 0, inNotes != 0
	v.StatusChangedAt, v.UpdatedAt = parseTime(changed), parseTime(updated)
	return v, nil
}

// UpsertWorkItem maddeyi anahtara göre yazar. in_notes ve note_name yalnız SetWorkItemNotes ile değişir (notlar tarayıcısı
// sahibidir), böylece Jira'dan gelen bir güncelleme maddenin not üyeliğini bozmaz. UpdatedAt sıfırsa şimdi yazılır.
func (s *Store) UpsertWorkItem(ctx context.Context, v *domain.WorkItem) error {
	if v.UpdatedAt.IsZero() {
		v.UpdatedAt = time.Now().UTC()
	}
	if v.Source == "" {
		v.Source = domain.WorkItemSourceObserved
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO work_items (`+workItemCols+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(key) DO UPDATE SET title=excluded.title,title_source=excluded.title_source,status=excluded.status,status_category=excluded.status_category,
issue_type=excluded.issue_type,parent_key=excluded.parent_key,priority=excluded.priority,blocked=excluded.blocked,blocked_reason=excluded.blocked_reason,
hidden=excluded.hidden,source=excluded.source,status_changed_at=excluded.status_changed_at,updated_at=excluded.updated_at`,
		v.Key, v.Title, v.TitleSource, v.Status, v.StatusCategory, v.IssueType, v.ParentKey, v.Priority, boolInt(v.Blocked), v.BlockedReason,
		boolInt(v.Hidden), boolInt(v.InNotes), v.NoteName, v.Source, agentTS(v.StatusChangedAt), agentTS(v.UpdatedAt))
	return err
}

// EnsureWorkItem madde satırı yoksa boş başlıkla oluşturur (bağ kurulan her anahtar tahtada bir madde olabilsin); var olan satıra dokunmaz.
func (s *Store) EnsureWorkItem(ctx context.Context, key, source string) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO work_items(key,source,updated_at) VALUES(?,?,?)`, key, source, agentTS(time.Now()))
	return err
}

// WorkItem tek bir maddeyi döner.
func (s *Store) WorkItem(ctx context.Context, key string) (domain.WorkItem, error) {
	return scanWorkItem(s.db.QueryRowContext(ctx, `SELECT `+workItemReadCols+` FROM work_items WHERE key=?`, key))
}

// WorkItemFilter madde listesini daraltır: Keys doluysa yalnız o anahtarlar, IncludeHidden kapalıysa gizlenmiş maddeler gelmez.
type WorkItemFilter struct {
	Keys          []string
	IncludeHidden bool
}

// WorkItems maddeleri anahtara göre sıralı döner.
func (s *Store) WorkItems(ctx context.Context, f WorkItemFilter) ([]domain.WorkItem, error) {
	query := `SELECT ` + workItemReadCols + ` FROM work_items WHERE 1=1`
	var args []any
	if !f.IncludeHidden {
		query += ` AND hidden=0`
	}
	if len(f.Keys) > 0 {
		query += ` AND key IN (?` + strings.Repeat(`,?`, len(f.Keys)-1) + `)`
		for _, k := range f.Keys {
			args = append(args, k)
		}
	}
	rows, err := s.db.QueryContext(ctx, query+` ORDER BY key`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.WorkItem{}
	for rows.Next() {
		v, scanErr := scanWorkItem(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// SetWorkItemNotes not klasöründeki anahtarları (anahtar -> not adı) bir işlemde uygular: verilenlerin in_notes'unu açar
// (satır yoksa not kaynaklı olarak oluşturur, var olanın başlığına ve kaynağına dokunmaz), listede olmayanların in_notes'unu
// temizler. Maddelerin kendisi ve bağları silinmez: notu arşive taşınan madde yalnız tahtadan çıkar.
func (s *Store) SetWorkItemNotes(ctx context.Context, keys map[string]string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := agentTS(time.Now())
	for key, name := range keys {
		if _, err = tx.ExecContext(ctx, `INSERT INTO work_items(key,source,in_notes,note_name,updated_at) VALUES(?,?,1,?,?)
ON CONFLICT(key) DO UPDATE SET in_notes=1,note_name=excluded.note_name`, key, domain.WorkItemSourceNote, name, now); err != nil {
			return err
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT key FROM work_items WHERE in_notes=1`)
	if err != nil {
		return err
	}
	var stale []string
	for rows.Next() {
		var key string
		if err = rows.Scan(&key); err != nil {
			rows.Close()
			return err
		}
		if _, kept := keys[key]; !kept {
			stale = append(stale, key)
		}
	}
	if err = rows.Close(); err != nil {
		return err
	}
	for _, key := range stale {
		if _, err = tx.ExecContext(ctx, `UPDATE work_items SET in_notes=0, note_name='' WHERE key=?`, key); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// InsertWorkItemTransition bir durum geçişini kaydeder ve t.ID'yi doldurur.
func (s *Store) InsertWorkItemTransition(ctx context.Context, t *domain.WorkItemTransition) error {
	if t.Source == "" {
		t.Source = domain.TransitionSourceObserved
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO work_item_transitions(key,at,from_status,to_status,actor,source) VALUES(?,?,?,?,?,?)`,
		t.Key, agentTS(t.At), t.FromStatus, t.ToStatus, t.Actor, t.Source)
	if err != nil {
		return err
	}
	t.ID, err = res.LastInsertId()
	return err
}

// WorkItemTransitions maddenin geçişlerini eskiden yeniye döner (faz çubuğu kronolojik okur); yoksa boş dizi.
func (s *Store) WorkItemTransitions(ctx context.Context, key string) ([]domain.WorkItemTransition, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,key,at,from_status,to_status,actor,source FROM work_item_transitions WHERE key=? ORDER BY at, id`, key)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.WorkItemTransition{}
	for rows.Next() {
		var t domain.WorkItemTransition
		var at string
		if err = rows.Scan(&t.ID, &t.Key, &at, &t.FromStatus, &t.ToStatus, &t.Actor, &t.Source); err != nil {
			return nil, err
		}
		t.At = parseTime(at)
		out = append(out, t)
	}
	return out, rows.Err()
}

func scanWorkItemLink(row scanner) (domain.WorkItemLink, error) {
	var l domain.WorkItemLink
	var from string
	var to sql.NullString
	err := row.Scan(&l.ID, &l.SessionID, &l.Key, &l.Source, &from, &to)
	if errors.Is(err, sql.ErrNoRows) {
		return l, ErrNotFound
	}
	if err != nil {
		return l, err
	}
	l.From, l.To = parseTime(from), parseTimePtr(to)
	return l, nil
}

const workItemLinkCols = `id,session_id,key,source,from_at,to_at`

// CurrentWorkItemLink oturumun açık bağını döner; yoksa ErrNotFound.
func (s *Store) CurrentWorkItemLink(ctx context.Context, sessionID string) (domain.WorkItemLink, error) {
	return scanWorkItemLink(s.db.QueryRowContext(ctx, `SELECT `+workItemLinkCols+` FROM work_item_links WHERE session_id=? AND to_at IS NULL`, sessionID))
}

// OpenWorkItemLink oturumu anahtara bağlar: önceki açık bağ at anında kapanır, yenisi açılır (oturum başına tek açık bağ).
// Aynı anahtar ve aynı kaynakla zaten açık bir bağ varsa değişiklik yapılmaz ve o bağ döner.
func (s *Store) OpenWorkItemLink(ctx context.Context, sessionID, key, source string, at time.Time) (domain.WorkItemLink, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.WorkItemLink{}, err
	}
	defer tx.Rollback()
	current, err := scanWorkItemLink(tx.QueryRowContext(ctx, `SELECT `+workItemLinkCols+` FROM work_item_links WHERE session_id=? AND to_at IS NULL`, sessionID))
	switch {
	case err == nil && current.Key == key && current.Source == source:
		return current, nil
	case err == nil:
		if _, err = tx.ExecContext(ctx, `UPDATE work_item_links SET to_at=? WHERE id=?`, agentTS(at), current.ID); err != nil {
			return domain.WorkItemLink{}, err
		}
	case !errors.Is(err, ErrNotFound):
		return domain.WorkItemLink{}, err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO work_item_links(session_id,key,source,from_at) VALUES(?,?,?,?)`, sessionID, key, source, agentTS(at))
	if err != nil {
		return domain.WorkItemLink{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return domain.WorkItemLink{}, err
	}
	if err = tx.Commit(); err != nil {
		return domain.WorkItemLink{}, err
	}
	return domain.WorkItemLink{ID: id, SessionID: sessionID, Key: key, Source: source, From: at.UTC()}, nil
}

// UpdateWorkItemLinkSource açık bir bağın kaynağını yerinde değiştirir (aynı anahtar, farklı kaynak: ör. başlık -> dal). Yeni aralık
// açılmaz; bağ yoksa ErrNotFound döner.
func (s *Store) UpdateWorkItemLinkSource(ctx context.Context, id int64, source string) error {
	return affected(s.db.ExecContext(ctx, `UPDATE work_item_links SET source=? WHERE id=? AND to_at IS NULL`, source, id))
}

// CloseWorkItemLink oturumun açık bağını (varsa) at anında kapatır ve yenisini açmaz ("bağ temizlendi"); açık bağ yoksa etkisizdir.
func (s *Store) CloseWorkItemLink(ctx context.Context, sessionID string, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE work_item_links SET to_at=? WHERE session_id=? AND to_at IS NULL`, agentTS(at), sessionID)
	return err
}

// WorkItemLinks bir anahtara ait bütün bağları (kapalılar dahil) başlangıç zamanına göre döner.
func (s *Store) WorkItemLinks(ctx context.Context, key string) ([]domain.WorkItemLink, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+workItemLinkCols+` FROM work_item_links WHERE key=? ORDER BY from_at, id`, key)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.WorkItemLink{}
	for rows.Next() {
		l, scanErr := scanWorkItemLink(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// ActiveLinkedWorkItemKeys takipte olan oturumların açık bağlarındaki anahtarları tek sorguda döner; tahta üyeliği bunu kullanır.
// Bitmemiş oturum son 24 saatte olay aldıysa (uykuda değilse), bitmiş oturum ended_at'ten sonraki 24 saat boyunca sayılır.
// SessionEnd bağı kapatmaz: geçmiş korunur, yalnız üyelik süresi dolar.
func (s *Store) ActiveLinkedWorkItemKeys(ctx context.Context, now time.Time) (map[string]bool, error) {
	cutoff := agentTS(now.Add(-domain.AgentDormantAfter))
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT l.key FROM work_item_links l JOIN agent_sessions s ON s.id=l.session_id
WHERE l.to_at IS NULL AND s.tracked=1 AND ((s.state=? AND COALESCE(s.ended_at, s.last_event_at)>?) OR (s.state<>? AND s.last_event_at>?))`,
		domain.AgentEnded, cutoff, domain.AgentEnded, cutoff)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var key string
		if err = rows.Scan(&key); err != nil {
			return nil, err
		}
		out[key] = true
	}
	return out, rows.Err()
}

const (
	workNotesDirKey     = "work_notes_dir"
	defaultWorkNotesDir = "~/notes/takip/maddeler"
)

func expandHome(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, strings.TrimPrefix(path, "~"))
		}
	}
	return path
}

// WorkNotesDir work_notes_dir ayarını (not klasörü) döner; yazılmamışsa ya da boşsa ~/notes/takip/maddeler. Baştaki "~" ev dizinine açılır.
func (s *Store) WorkNotesDir(ctx context.Context) string {
	var raw string
	if err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=?`, workNotesDirKey).Scan(&raw); err != nil || strings.TrimSpace(raw) == "" {
		raw = defaultWorkNotesDir
	}
	return expandHome(strings.TrimSpace(raw))
}

// SetWorkNotesDir work_notes_dir ayarını yazar; boş değer varsayılana döndürür.
func (s *Store) SetWorkNotesDir(ctx context.Context, dir string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, workNotesDirKey, strings.TrimSpace(dir))
	return err
}

// ErrInvalidCursor zaman çizelgesi imleci çözülemediğinde döner.
var ErrInvalidCursor = errors.New("invalid cursor")

// ErrInvalidWorkItemPatch boş başlık gibi geçersiz bir madde güncellemesinde döner.
var ErrInvalidWorkItemPatch = errors.New("invalid work item patch")

// WorkItemChildKeys üst anahtarı key olan maddelerin anahtarlarını sıralı döner.
func (s *Store) WorkItemChildKeys(ctx context.Context, key string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT key FROM work_items WHERE parent_key=? ORDER BY key`, key)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var child string
		if err = rows.Scan(&child); err != nil {
			return nil, err
		}
		out = append(out, child)
	}
	return out, rows.Err()
}

// WorkItemsLinks verilen anahtarların bütün bağlarını (kapalılar dahil) başlangıç zamanına göre döner.
func (s *Store) WorkItemsLinks(ctx context.Context, keys []string) ([]domain.WorkItemLink, error) {
	if len(keys) == 0 {
		return []domain.WorkItemLink{}, nil
	}
	args := make([]any, len(keys))
	for i, k := range keys {
		args[i] = k
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+workItemLinkCols+` FROM work_item_links WHERE key IN (?`+strings.Repeat(`,?`, len(keys)-1)+`) ORDER BY from_at, id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.WorkItemLink{}
	for rows.Next() {
		l, scanErr := scanWorkItemLink(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// WorkItemPatch panelden gelen elle düzenlemelerdir; nil alanlara dokunulmaz.
type WorkItemPatch struct {
	Blocked       *bool
	BlockedReason *string
	Hidden        *bool
	Title         *string
}

// PatchWorkItem maddeyi elle düzenler: başlık verilirse title_source manual olur (not ve Jira başlığı artık onu ezmez); blocked kapatılırsa
// (ve neden verilmediyse) neden temizlenir. Madde yoksa ErrNotFound, boş başlık ErrInvalidWorkItemPatch döner. Tek UPDATE'tir: aynı anda
// çalışan gözlem yazımlarıyla okuyup-yazma yarışı olmaz.
func (s *Store) PatchWorkItem(ctx context.Context, key string, p WorkItemPatch) error {
	sets := []string{"updated_at=?"}
	args := []any{agentTS(time.Now())}
	if p.Title != nil {
		title := strings.TrimSpace(*p.Title)
		if title == "" {
			return ErrInvalidWorkItemPatch
		}
		sets = append(sets, "title=?", "title_source=?")
		args = append(args, title, domain.WorkItemTitleManual)
	}
	if p.Blocked != nil {
		sets = append(sets, "blocked=?")
		args = append(args, boolInt(*p.Blocked))
		if !*p.Blocked && p.BlockedReason == nil {
			sets = append(sets, "blocked_reason=''")
		}
	}
	if p.BlockedReason != nil {
		sets = append(sets, "blocked_reason=?")
		args = append(args, strings.TrimSpace(*p.BlockedReason))
	}
	if p.Hidden != nil {
		sets = append(sets, "hidden=?")
		args = append(args, boolInt(*p.Hidden))
	}
	return affected(s.db.ExecContext(ctx, `UPDATE work_items SET `+strings.Join(sets, ",")+` WHERE key=?`, append(args, key)...))
}

// Zaman çizelgesi satır türleri.
const (
	TimelineEvent      = "event"
	TimelineTransition = "transition"
	TimelineUpdate     = "update"
)

// TimelineEntry zaman çizelgesinin bir satırıdır: bir olay, bir durum geçişi ya da madde kaydı güncellemesi.
type TimelineEntry struct {
	Type       string                     `json:"type"`
	ID         string                     `json:"id"`
	At         time.Time                  `json:"at"`
	Event      *domain.AgentEvent         `json:"event,omitempty"`
	Transition *domain.WorkItemTransition `json:"transition,omitempty"`
	Update     *domain.WorkItemUpdate     `json:"update,omitempty"`
}

// TimelineQuery zaman çizelgesi sorgusudur. Keys madde ve çocuklarının anahtarlarıdır; SessionID doluysa yalnız o konuşmanın olayları,
// onun yaptığı geçişler (actor = kısa kimlik) ve onun yazdığı güncellemeler gelir; MilestonesOnly activity olaylarını eler (geçişler ve
// güncellemeler her zaman kalır). Cursor önceki sayfanın next değeridir.
type TimelineQuery struct {
	Keys           []string
	SessionID      string
	MilestonesOnly bool
	Cursor         string
	Limit          int
}

// Satır kimliği öneki kaynağı belirler; aynı anda olan satırlar önek sırasıyla (e < t < u) ve kaynak içinde kimlikle sıralanır.
const (
	eventPrefix      = "e:"
	transitionPrefix = "t:"
	updatePrefix     = "u:"
)

func numericSortID(prefix string, id int64) string { return prefix + fmt.Sprintf("%020d", id) }
func transitionSortID(id int64) string             { return numericSortID(transitionPrefix, id) }
func updateSortID(id int64) string                 { return numericSortID(updatePrefix, id) }

// cursorClause imleçten sonraki (daha eski) satırları seçen koşulu kurar. Kaynağın öneki imleçle aynıysa (zaman, kimlik) çifti karşılaştırılır;
// kaynak imleçten önce geliyorsa ("e" < "t" < "u") aynı zamanlı bütün satırlar imleçten sonradır (at<=), sonra geliyorsa hiçbiri değildir (at<).
func cursorClause(prefix, cursorAt, cursorID string, numeric bool) (string, []any, error) {
	if cursorAt == "" {
		return "", nil, nil
	}
	cursorPrefix := cursorID[:2]
	switch {
	case cursorPrefix == prefix:
		raw := strings.TrimPrefix(cursorID, prefix)
		if numeric {
			id, err := strconv.ParseInt(raw, 10, 64)
			if err != nil {
				return "", nil, ErrInvalidCursor
			}
			return ` AND (at<? OR (at=? AND id<?))`, []any{cursorAt, cursorAt, id}, nil
		}
		return ` AND (at<? OR (at=? AND id<?))`, []any{cursorAt, cursorAt, raw}, nil
	case prefix < cursorPrefix:
		return ` AND at<=?`, []any{cursorAt}, nil
	}
	return ` AND at<?`, []any{cursorAt}, nil
}

// WorkItemTimeline maddenin zaman çizelgesini yeniden eskiye döner: anahtarların olayları (takip bayrağı yalnız kaydı kapatır, geçmişi gizlemez:
// takipten çıkmış konuşmanın kayıtlı olayları da gelir; başarılı jira_transition ve item_update olayları kendi satırlarıyla tekrarlanmasın diye
// çıkarılır), geçişleri ve madde kaydı güncellemeleri zamana göre birleşir. İmleç (zaman, satır kimliği) çiftidir; her anahtar için ayrı ve
// sınırlı sorgular çalışır, sorgu sayısı satır sayısından bağımsızdır. Dönen ikinci değer sonraki sayfanın imleci, yoksa boştur.
func (s *Store) WorkItemTimeline(ctx context.Context, q TimelineQuery) ([]TimelineEntry, string, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = 50
	}
	var cursorAt, cursorID string
	if q.Cursor != "" {
		var ok bool
		if cursorAt, cursorID, ok = strings.Cut(q.Cursor, "|"); !ok || cursorAt == "" || len(cursorID) < 2 ||
			(cursorID[:2] != eventPrefix && cursorID[:2] != transitionPrefix && cursorID[:2] != updatePrefix) {
			return nil, "", ErrInvalidCursor
		}
	}
	var all []TimelineEntry
	for _, key := range q.Keys {
		events, err := s.timelineEvents(ctx, key, q, cursorAt, cursorID, limit+1)
		if err != nil {
			return nil, "", err
		}
		all = append(all, events...)
		transitions, err := s.timelineTransitions(ctx, key, q, cursorAt, cursorID, limit+1)
		if err != nil {
			return nil, "", err
		}
		all = append(all, transitions...)
		updates, err := s.timelineUpdates(ctx, key, q, cursorAt, cursorID, limit+1)
		if err != nil {
			return nil, "", err
		}
		all = append(all, updates...)
	}
	sort.Slice(all, func(i, j int) bool {
		if !all[i].At.Equal(all[j].At) {
			return all[i].At.After(all[j].At)
		}
		return all[i].ID > all[j].ID
	})
	next := ""
	if len(all) > limit {
		all = all[:limit]
		last := all[limit-1]
		next = agentTS(last.At) + "|" + last.ID
	}
	if all == nil {
		all = []TimelineEntry{}
	}
	return all, next, nil
}

func (s *Store) timelineEvents(ctx context.Context, key string, q TimelineQuery, cursorAt, cursorID string, limit int) ([]TimelineEntry, error) {
	query := `SELECT ` + agentEventCols + ` FROM agent_events WHERE work_item=? AND NOT (ok=1 AND kind IN ('` + domain.EventKindJiraTransition + `','` + domain.EventKindItemUpdate + `'))`
	args := []any{key}
	if q.SessionID != "" {
		query += ` AND session_id=?`
		args = append(args, q.SessionID)
	}
	if q.MilestonesOnly {
		query += ` AND kind<>'` + domain.EventKindActivity + `'`
	}
	clause, clauseArgs, err := cursorClause(eventPrefix, cursorAt, cursorID, false)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, query+clause+` ORDER BY at DESC, id DESC LIMIT ?`, append(append(args, clauseArgs...), limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TimelineEntry
	for rows.Next() {
		e, scanErr := scanAgentEvent(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, TimelineEntry{Type: TimelineEvent, ID: eventPrefix + e.ID, At: e.At, Event: &e})
	}
	return out, rows.Err()
}

func (s *Store) timelineTransitions(ctx context.Context, key string, q TimelineQuery, cursorAt, cursorID string, limit int) ([]TimelineEntry, error) {
	query := `SELECT id,key,at,from_status,to_status,actor,source FROM work_item_transitions WHERE key=?`
	args := []any{key}
	if q.SessionID != "" {
		actor := q.SessionID
		if len(actor) > 8 {
			actor = actor[:8]
		}
		query += ` AND actor=?`
		args = append(args, actor)
	}
	clause, clauseArgs, err := cursorClause(transitionPrefix, cursorAt, cursorID, true)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, query+clause+` ORDER BY at DESC, id DESC LIMIT ?`, append(append(args, clauseArgs...), limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TimelineEntry
	for rows.Next() {
		var t domain.WorkItemTransition
		var at string
		if err = rows.Scan(&t.ID, &t.Key, &at, &t.FromStatus, &t.ToStatus, &t.Actor, &t.Source); err != nil {
			return nil, err
		}
		t.At = parseTime(at)
		out = append(out, TimelineEntry{Type: TimelineTransition, ID: transitionSortID(t.ID), At: t.At, Transition: &t})
	}
	return out, rows.Err()
}

func (s *Store) timelineUpdates(ctx context.Context, key string, q TimelineQuery, cursorAt, cursorID string, limit int) ([]TimelineEntry, error) {
	query := `SELECT id,key,at,session_id,source,changes,summary FROM work_item_updates WHERE key=?`
	args := []any{key}
	if q.SessionID != "" {
		query += ` AND session_id=?`
		args = append(args, q.SessionID)
	}
	clause, clauseArgs, err := cursorClause(updatePrefix, cursorAt, cursorID, true)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, query+clause+` ORDER BY at DESC, id DESC LIMIT ?`, append(append(args, clauseArgs...), limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TimelineEntry
	for rows.Next() {
		u, scanErr := scanWorkItemUpdate(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, TimelineEntry{Type: TimelineUpdate, ID: updateSortID(u.ID), At: u.At, Update: &u})
	}
	return out, rows.Err()
}

const workNotesImportDoneKey = "work_notes_import_done"

// WorkNotesImportDone notlardan içe aktarmanın tamamlanıp tamamlanmadığını söyler; tamamlanınca notlar tahtayı belirlemez ve tarayıcı durur.
func (s *Store) WorkNotesImportDone(ctx context.Context) bool {
	var raw string
	if err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=?`, workNotesImportDoneKey).Scan(&raw); err != nil {
		return false
	}
	return strings.TrimSpace(raw) == "1"
}

// SetWorkNotesImportDone work_notes_import_done ayarını yazar.
func (s *Store) SetWorkNotesImportDone(ctx context.Context, done bool) error {
	value := "0"
	if done {
		value = "1"
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, workNotesImportDoneKey, value)
	return err
}
