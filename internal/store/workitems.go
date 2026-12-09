package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

const workItemCols = `key,title,title_source,status,status_category,issue_type,parent_key,priority,blocked,blocked_reason,hidden,in_notes,note_name,source,status_changed_at,updated_at`

func scanWorkItem(row scanner) (domain.WorkItem, error) {
	var v domain.WorkItem
	var blocked, hidden, inNotes int
	var changed, updated string
	err := row.Scan(&v.Key, &v.Title, &v.TitleSource, &v.Status, &v.StatusCategory, &v.IssueType, &v.ParentKey, &v.Priority, &blocked, &v.BlockedReason,
		&hidden, &inNotes, &v.NoteName, &v.Source, &changed, &updated)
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
	return scanWorkItem(s.db.QueryRowContext(ctx, `SELECT `+workItemCols+` FROM work_items WHERE key=?`, key))
}

// WorkItemFilter madde listesini daraltır: Keys doluysa yalnız o anahtarlar, IncludeHidden kapalıysa gizlenmiş maddeler gelmez.
type WorkItemFilter struct {
	Keys          []string
	IncludeHidden bool
}

// WorkItems maddeleri anahtara göre sıralı döner.
func (s *Store) WorkItems(ctx context.Context, f WorkItemFilter) ([]domain.WorkItem, error) {
	query := `SELECT ` + workItemCols + ` FROM work_items WHERE 1=1`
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
