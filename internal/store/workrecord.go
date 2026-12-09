package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

// changeTextLimit changes JSON'daki önceki/sonraki değerlerin en fazla karakteri; saklanan alan değerleri kesilmez.
const changeTextLimit = 300

// recordFieldLabels özet satırındaki Türkçe alan adları ve sırasıdır. blocked ve blocked_reason tek "Blokaj" etiketini paylaşır.
var recordFieldLabels = []struct {
	label  string
	fields []string
}{
	{"Başlık", []string{"title"}},
	{"Durum", []string{"status_note"}},
	{"Sıradaki", []string{"next_step"}},
	{"Blokaj", []string{"blocked", "blocked_reason"}},
	{"Kim blokluyor", []string{"blocked_by"}},
	{"Açık konular", []string{"open_points"}},
	{"Ayrıntılar", []string{"details"}},
	{"Linkler", []string{"refs"}},
}

func cutText(text string) string {
	if runes := []rune(text); len(runes) > changeTextLimit {
		return string(runes[:changeTextLimit])
	}
	return text
}

func yesNo(v bool) string {
	if v {
		return "evet"
	}
	return "hayır"
}

func refCountText(n int) string { return fmt.Sprintf("%d link", n) }

// recordSummary değişen alan adlarından "<Alanlar> güncellendi" özetini kurar.
func recordSummary(changes []domain.WorkItemFieldChange) string {
	changed := map[string]bool{}
	for _, c := range changes {
		changed[c.Field] = true
	}
	var labels []string
	for _, entry := range recordFieldLabels {
		for _, field := range entry.fields {
			if changed[field] {
				labels = append(labels, entry.label)
				break
			}
		}
	}
	return strings.Join(labels, ", ") + " güncellendi"
}

type recordState struct {
	title, titleSource                 string
	statusNote, nextStep, blockedBy    string
	openPoints, details, blockedReason string
	blocked                            bool
}

// ApplyWorkItemRecord madde kaydına bir değişiklik uygular; tek işlemdir. Madde yoksa oluşturulur (kaynak manual, source "import" ise imported).
// Değişiklikler saklı değerlere göre hesaplanır; yalnız bir şey değiştiyse tek bir güncelleme satırı yazılır ve changed true döner
// (satır bilinmeyen alanları atlar; yeni oluşan madde için de ayarlanan alanlar listelenir). source "import" yalnız boş alanları doldurur ve
// yalnız henüz olmayan URL'li linkleri ekler; silmez, etiket/notu ezmez. blocked_by dolu verilirse (ve aynı yazımda blocked açıkça verilmediyse)
// madde bloklu olur; açık blocked=false ise (aynı yazımda verilmediyse) blocked_by ve blocked_reason temizlenir. Başlık değişirse title_source manual olur (içe aktarmada note). Boş metin alanı temizler.
func (s *Store) ApplyWorkItemRecord(ctx context.Context, key string, patch domain.WorkItemRecordPatch, source, sessionID string, at time.Time) (domain.WorkItemUpdate, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.WorkItemUpdate{}, false, err
	}
	defer tx.Rollback()
	importing := source == domain.UpdateSourceImport

	var cur recordState
	var blocked, inNotes int
	var itemSource string
	err = tx.QueryRowContext(ctx, `SELECT title,title_source,status_note,next_step,blocked,blocked_reason,blocked_by,open_points,details,source,in_notes FROM work_items WHERE key=?`, key).
		Scan(&cur.title, &cur.titleSource, &cur.statusNote, &cur.nextStep, &blocked, &cur.blockedReason, &cur.blockedBy, &cur.openPoints, &cur.details, &itemSource, &inNotes)
	switch {
	case err == sql.ErrNoRows:
		itemSource := domain.WorkItemSourceManual
		if importing {
			itemSource = domain.WorkItemSourceImported
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO work_items(key,source,updated_at) VALUES(?,?,?)`, key, itemSource, agentTS(at)); err != nil {
			return domain.WorkItemUpdate{}, false, err
		}
	case err != nil:
		return domain.WorkItemUpdate{}, false, err
	case importing && (itemSource == domain.WorkItemSourceNote || (itemSource == domain.WorkItemSourceObserved && inNotes != 0)):
		// Notlar yüzünden tahtada olan madde içe aktarmayla AgentShell'in kendi kaydı olur (notlar bırakılınca tahtadan düşmesin).
		if _, err = tx.ExecContext(ctx, `UPDATE work_items SET source=? WHERE key=?`, domain.WorkItemSourceImported, key); err != nil {
			return domain.WorkItemUpdate{}, false, err
		}
	}
	cur.blocked = blocked != 0
	next := cur

	var changes []domain.WorkItemFieldChange
	text := func(field string, current string, value *string, assign func(string)) {
		if value == nil {
			return
		}
		v := strings.TrimSpace(*value)
		if v == current || (importing && (current != "" || v == "")) {
			return
		}
		changes = append(changes, domain.WorkItemFieldChange{Field: field, Before: cutText(current), After: cutText(v)})
		assign(v)
	}
	text("title", cur.title, patch.Title, func(v string) { next.title = v })
	text("status_note", cur.statusNote, patch.StatusNote, func(v string) { next.statusNote = v })
	text("next_step", cur.nextStep, patch.NextStep, func(v string) { next.nextStep = v })
	// Açık blocked=false aynı yazımda verilmediyse blocked_by'ı da temizler (kullanıcı artık kimsenin bloklamadığını söylüyor).
	blockedBy := patch.BlockedBy
	if blockedBy == nil && !importing && patch.Blocked != nil && !*patch.Blocked && cur.blockedBy != "" {
		empty := ""
		blockedBy = &empty
	}
	text("blocked_by", cur.blockedBy, blockedBy, func(v string) { next.blockedBy = v })
	text("open_points", cur.openPoints, patch.OpenPoints, func(v string) { next.openPoints = v })
	text("details", cur.details, patch.Details, func(v string) { next.details = v })

	// blocked: açık değer, yoksa dolu blocked_by'dan türer; kapanınca (neden verilmediyse) neden temizlenir.
	wantBlocked := cur.blocked
	switch {
	case patch.Blocked != nil:
		wantBlocked = *patch.Blocked
	case patch.BlockedBy != nil && next.blockedBy != "" && next.blockedBy != cur.blockedBy:
		wantBlocked = true
	}
	if importing && cur.blocked {
		wantBlocked = true // doluyu içe aktarma değiştirmez
	}
	if wantBlocked != cur.blocked {
		changes = append(changes, domain.WorkItemFieldChange{Field: "blocked", Before: yesNo(cur.blocked), After: yesNo(wantBlocked)})
		next.blocked = wantBlocked
	}
	reason := patch.BlockedReason
	if reason == nil && !wantBlocked && cur.blocked && cur.blockedReason != "" && !importing {
		empty := ""
		reason = &empty
	}
	text("blocked_reason", cur.blockedReason, reason, func(v string) { next.blockedReason = v })

	// Linkler.
	refs, err := txRefs(ctx, tx, key)
	if err != nil {
		return domain.WorkItemUpdate{}, false, err
	}
	before := len(refs)
	refsChanged := false
	byURL := map[string]domain.WorkItemRef{}
	for _, r := range refs {
		byURL[r.URL] = r
	}
	for _, add := range patch.AddRefs {
		url := strings.TrimSpace(add.URL)
		if url == "" {
			continue
		}
		kind := add.Kind
		if !slices.Contains(domain.WorkItemRefKinds, kind) {
			kind = domain.RefKindOther
		}
		label, note := strings.TrimSpace(add.Label), strings.TrimSpace(add.Note)
		if existing, ok := byURL[url]; ok {
			if importing || (existing.Label == label && existing.Kind == kind && existing.Note == note) {
				continue
			}
			if _, err = tx.ExecContext(ctx, `UPDATE work_item_refs SET label=?,kind=?,note=? WHERE key=? AND url=?`, label, kind, note, key, url); err != nil {
				return domain.WorkItemUpdate{}, false, err
			}
			existing.Label, existing.Kind, existing.Note = label, kind, note
			byURL[url] = existing
		} else {
			if _, err = tx.ExecContext(ctx, `INSERT INTO work_item_refs(key,url,label,kind,note,added_at,session_id) VALUES(?,?,?,?,?,?,?)`, key, url, label, kind, note, agentTS(at), sessionID); err != nil {
				return domain.WorkItemUpdate{}, false, err
			}
			byURL[url] = domain.WorkItemRef{Key: key, URL: url}
		}
		refsChanged = true
	}
	if !importing {
		for _, remove := range patch.RemoveRefs {
			url := strings.TrimSpace(remove)
			if _, ok := byURL[url]; !ok {
				continue
			}
			if _, err = tx.ExecContext(ctx, `DELETE FROM work_item_refs WHERE key=? AND url=?`, key, url); err != nil {
				return domain.WorkItemUpdate{}, false, err
			}
			delete(byURL, url)
			refsChanged = true
		}
	}
	if refsChanged {
		changes = append(changes, domain.WorkItemFieldChange{Field: "refs", Before: refCountText(before), After: refCountText(len(byURL))})
	}

	if len(changes) == 0 {
		return domain.WorkItemUpdate{}, false, tx.Commit()
	}
	titleSource := cur.titleSource
	if next.title != cur.title {
		switch {
		case next.title == "":
			titleSource = ""
		case importing:
			titleSource = domain.WorkItemTitleNote
		default:
			titleSource = domain.WorkItemTitleManual
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE work_items SET title=?,title_source=?,status_note=?,next_step=?,blocked=?,blocked_reason=?,blocked_by=?,open_points=?,details=?,updated_at=? WHERE key=?`,
		next.title, titleSource, next.statusNote, next.nextStep, boolInt(next.blocked), next.blockedReason, next.blockedBy, next.openPoints, next.details, agentTS(at), key); err != nil {
		return domain.WorkItemUpdate{}, false, err
	}
	raw, err := json.Marshal(changes)
	if err != nil {
		return domain.WorkItemUpdate{}, false, err
	}
	update := domain.WorkItemUpdate{Key: key, At: at.UTC(), SessionID: sessionID, Source: source, Changes: changes, Summary: recordSummary(changes)}
	res, err := tx.ExecContext(ctx, `INSERT INTO work_item_updates(key,at,session_id,source,changes,summary) VALUES(?,?,?,?,?,?)`, key, agentTS(at), sessionID, source, string(raw), update.Summary)
	if err != nil {
		return domain.WorkItemUpdate{}, false, err
	}
	if update.ID, err = res.LastInsertId(); err != nil {
		return domain.WorkItemUpdate{}, false, err
	}
	return update, true, tx.Commit()
}

type refQueryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func txRefs(ctx context.Context, q refQueryer, key string) ([]domain.WorkItemRef, error) {
	rows, err := q.QueryContext(ctx, `SELECT key,url,label,kind,note,added_at,session_id FROM work_item_refs WHERE key=? ORDER BY added_at, rowid`, key)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.WorkItemRef{}
	for rows.Next() {
		var r domain.WorkItemRef
		var added string
		if err = rows.Scan(&r.Key, &r.URL, &r.Label, &r.Kind, &r.Note, &added, &r.SessionID); err != nil {
			return nil, err
		}
		r.AddedAt = parseTime(added)
		out = append(out, r)
	}
	return out, rows.Err()
}

// WorkItemRefs maddenin linklerini eklenme sırasıyla döner; yoksa boş dizi.
func (s *Store) WorkItemRefs(ctx context.Context, key string) ([]domain.WorkItemRef, error) {
	return txRefs(ctx, s.db, key)
}

// WorkItemUpdates maddenin güncelleme satırlarını yeniden eskiye döner. before sıfırdan farklıysa yalnız o andan önceki satırlar gelir;
// limit <= 0 ise 50, en çok 200.
func (s *Store) WorkItemUpdates(ctx context.Context, key string, before time.Time, limit int) ([]domain.WorkItemUpdate, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	query := `SELECT id,key,at,session_id,source,changes,summary FROM work_item_updates WHERE key=?`
	args := []any{key}
	if !before.IsZero() {
		query += ` AND at<?`
		args = append(args, agentTS(before))
	}
	rows, err := s.db.QueryContext(ctx, query+` ORDER BY at DESC, id DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.WorkItemUpdate{}
	for rows.Next() {
		u, scanErr := scanWorkItemUpdate(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func scanWorkItemUpdate(row scanner) (domain.WorkItemUpdate, error) {
	var u domain.WorkItemUpdate
	var at, changes string
	if err := row.Scan(&u.ID, &u.Key, &at, &u.SessionID, &u.Source, &changes, &u.Summary); err != nil {
		return u, err
	}
	u.At = parseTime(at)
	if json.Unmarshal([]byte(changes), &u.Changes) != nil || u.Changes == nil {
		u.Changes = []domain.WorkItemFieldChange{}
	}
	return u, nil
}

// SetWorkItemUpdateSession güncelleme satırının konuşmasını yazar; yalnız satırın konuşması boşsa (ilk yazan kazanır). Satır yoksa ErrNotFound döner.
func (s *Store) SetWorkItemUpdateSession(ctx context.Context, id int64, sessionID string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE work_item_updates SET session_id=? WHERE id=? AND session_id=''`, sessionID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return nil
	}
	var exists int
	if err = s.db.QueryRowContext(ctx, `SELECT 1 FROM work_item_updates WHERE id=?`, id).Scan(&exists); err == sql.ErrNoRows {
		return ErrNotFound
	}
	return err
}
