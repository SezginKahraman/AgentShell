package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/workitems"
)

// changeTextLimit changes JSON'daki önceki/sonraki değerlerin en fazla karakteri; saklanan alan değerleri kesilmez.
const changeTextLimit = 300

// recordFieldLabels özet satırındaki Türkçe alan adları ve sırasıdır. blocked ve blocked_reason tek "Blokaj" etiketini paylaşır.
var recordFieldLabels = []struct {
	label  string
	fields []string
}{
	{"Başlık", []string{"title"}},
	{"Faz", []string{"phase"}},
	{"Başlangıç", []string{"started_at"}},
	{"Canlıya çıkış", []string{"live_at"}},
	{"Jira Done", []string{"done_at"}},
	{"Durum", []string{"status_note"}},
	{"Sıradaki", []string{"next_step"}},
	{"Blokaj", []string{"blocked", "blocked_reason"}},
	{"Kim blokluyor", []string{"blocked_by"}},
	{"Sıra kimde", []string{"waiting_on"}},
	{"Açık konular", []string{"open_points"}},
	{"Ayrıntılar", []string{"details"}},
	{"Adımlar", []string{"steps"}},
	{"Linkler", []string{"refs"}},
}

// displayDay saklı RFC3339 anını güncelleme satırı için yerel gün olarak yazar; boş değer boş kalır.
func displayDay(stored string) string {
	t, err := time.Parse(time.RFC3339, stored)
	if err != nil {
		return ""
	}
	return t.In(time.Local).Format("2006-01-02")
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
	phase                              string
	startedAt, doneAt, liveAt          string
	waitingOn, waitingSince            string
	blocked                            bool
}

// ApplyWorkItemRecord madde kaydına bir değişiklik uygular; tek işlemdir. source "agent" (bir sohbet) ya da "user"dır. Madde yoksa kaynak manual ile
// oluşturulur; yalnız Jira gözleminden gelen (observed) madde bir değişiklik yazılınca manual olur (yazılan madde panoda kalır).
// Değişiklikler saklı değerlere göre hesaplanır; yalnız bir şey değiştiyse tek bir güncelleme satırı yazılır ve changed true döner
// (yeni oluşan madde için de ayarlanan alanlar listelenir). blocked_by dolu verilirse (ve aynı yazımda blocked açıkça verilmediyse)
// madde bloklu olur; açık blocked=false ise (aynı yazımda verilmediyse) blocked_by ve blocked_reason temizlenir. Başlık değişirse title_source manual olur.
// Boş metin alanı temizler.
func (s *Store) ApplyWorkItemRecord(ctx context.Context, key string, patch domain.WorkItemRecordPatch, source, sessionID string, at time.Time) (domain.WorkItemUpdate, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.WorkItemUpdate{}, false, err
	}
	defer tx.Rollback()

	var cur recordState
	var blocked int
	var itemSource string
	err = tx.QueryRowContext(ctx, `SELECT title,title_source,status_note,next_step,blocked,blocked_reason,blocked_by,open_points,details,source,phase,started_at,done_at,live_at,waiting_on,waiting_since FROM work_items WHERE key=?`, key).
		Scan(&cur.title, &cur.titleSource, &cur.statusNote, &cur.nextStep, &blocked, &cur.blockedReason, &cur.blockedBy, &cur.openPoints, &cur.details, &itemSource, &cur.phase, &cur.startedAt, &cur.doneAt, &cur.liveAt, &cur.waitingOn, &cur.waitingSince)
	switch {
	case err == sql.ErrNoRows:
		itemSource = domain.WorkItemSourceManual
		if _, err = tx.ExecContext(ctx, `INSERT INTO work_items(key,source,updated_at) VALUES(?,?,?)`, key, itemSource, agentTS(at)); err != nil {
			return domain.WorkItemUpdate{}, false, err
		}
	case err != nil:
		return domain.WorkItemUpdate{}, false, err
	}
	cur.blocked = blocked != 0
	next := cur

	var changes []domain.WorkItemFieldChange
	text := func(field string, current string, value *string, assign func(string)) {
		if value == nil {
			return
		}
		v := strings.TrimSpace(*value)
		if v == current {
			return
		}
		changes = append(changes, domain.WorkItemFieldChange{Field: field, Before: cutText(current), After: cutText(v)})
		assign(v)
	}
	text("title", cur.title, patch.Title, func(v string) { next.title = v })
	// Açık başlangıç ve bitiş: boş metin kaldırır (türetilene döner), dolu değer gün ya da RFC3339 olarak okunur ve RFC3339 saklanır; satırda yerel gün yazılır.
	explicit := func(field, current string, value *string, assign func(string)) error {
		if value == nil {
			return nil
		}
		stored := ""
		if v := strings.TrimSpace(*value); v != "" {
			parsed, ok := workitems.ParseExplicitDate(v, time.Local)
			if !ok {
				return fmt.Errorf("%w: %s 2026-12-03 ya da RFC3339 olmalı", domain.ErrWorkItemDate, field)
			}
			stored = parsed.UTC().Format(time.RFC3339)
		}
		if stored == current {
			return nil
		}
		changes = append(changes, domain.WorkItemFieldChange{Field: field, Before: displayDay(current), After: displayDay(stored)})
		assign(stored)
		return nil
	}
	if err = explicit("started_at", cur.startedAt, patch.StartedAt, func(v string) { next.startedAt = v }); err != nil {
		return domain.WorkItemUpdate{}, false, err
	}
	if err = explicit("live_at", cur.liveAt, patch.LiveAt, func(v string) { next.liveAt = v }); err != nil {
		return domain.WorkItemUpdate{}, false, err
	}
	if err = explicit("done_at", cur.doneAt, patch.DoneAt, func(v string) { next.doneAt = v }); err != nil {
		return domain.WorkItemUpdate{}, false, err
	}
	if patch.Phase != nil {
		phase, ok := workitems.ParsePhase(*patch.Phase)
		if !ok {
			return domain.WorkItemUpdate{}, false, fmt.Errorf("%w: %q", domain.ErrWorkItemPhase, *patch.Phase)
		}
		value := string(phase)
		text("phase", cur.phase, &value, func(v string) { next.phase = v })
	}
	text("status_note", cur.statusNote, patch.StatusNote, func(v string) { next.statusNote = v })
	text("next_step", cur.nextStep, patch.NextStep, func(v string) { next.nextStep = v })
	// Açık blocked=false aynı yazımda verilmediyse blocked_by'ı da temizler (kullanıcı artık kimsenin bloklamadığını söylüyor).
	blockedBy := patch.BlockedBy
	if blockedBy == nil && patch.Blocked != nil && !*patch.Blocked && cur.blockedBy != "" {
		empty := ""
		blockedBy = &empty
	}
	text("blocked_by", cur.blockedBy, blockedBy, func(v string) { next.blockedBy = v })
	text("open_points", cur.openPoints, patch.OpenPoints, func(v string) { next.openPoints = v })
	text("waiting_on", cur.waitingOn, patch.WaitingOn, func(v string) {
		next.waitingOn, next.waitingSince = v, ""
		if v != "" {
			next.waitingSince = agentTS(at)
		}
	})
	text("details", cur.details, patch.Details, func(v string) { next.details = v })

	// blocked: açık değer, yoksa dolu blocked_by'dan türer; kapanınca (neden verilmediyse) neden temizlenir.
	wantBlocked := cur.blocked
	switch {
	case patch.Blocked != nil:
		wantBlocked = *patch.Blocked
	case patch.BlockedBy != nil && next.blockedBy != "" && next.blockedBy != cur.blockedBy:
		wantBlocked = true
	}
	if wantBlocked != cur.blocked {
		changes = append(changes, domain.WorkItemFieldChange{Field: "blocked", Before: yesNo(cur.blocked), After: yesNo(wantBlocked)})
		next.blocked = wantBlocked
	}
	reason := patch.BlockedReason
	if reason == nil && !wantBlocked && cur.blocked && cur.blockedReason != "" {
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
	byID := map[string]domain.WorkItemRef{}
	for _, r := range refs {
		byID[r.RefID] = r
	}
	var blockers []domain.WorkItemRef
	pendingParents := map[string]string{}
	pendingDeps := map[string][]string{}
	for _, add := range patch.AddRefs {
		// Adresi boş (external olmayan) girdi eskiden olduğu gibi sessizce atlanır; geçersiz girdiyi HTTP/MCP katmanı reddeder.
		if strings.TrimSpace(add.URL) == "" && add.Kind != domain.RefKindExternal {
			continue
		}
		explicitRelation := strings.TrimSpace(add.Relation) != ""
		add.Key = key
		norm, nerr := domain.NormalizeRef(add)
		if nerr != nil {
			return domain.WorkItemUpdate{}, false, fmt.Errorf("%w: %v", domain.ErrWorkItemRef, nerr)
		}
		if raw := strings.TrimSpace(add.ParentRaw); raw != "" {
			pendingParents[norm.RefID] = raw
		}
		if add.SetDependsOn {
			pendingDeps[norm.RefID] = add.DependsOnRaw
		}
		storedURL := norm.URL
		if storedURL == "" {
			storedURL = domain.RefURLPrefix + norm.RefID
		}
		if existing, ok := byID[norm.RefID]; ok {
			merged := norm
			if !explicitRelation {
				merged.Relation = existing.Relation
			}
			// Verilmeyen alan mevcut değeri korur (adresle güncellemede yalnız söylenen değişir); bir alanı boşaltmanın yolu ClearFields'tır.
			keep := func(incoming, current string) string {
				if incoming == "" {
					return current
				}
				return incoming
			}
			merged.Label, merged.Note = keep(norm.Label, existing.Label), keep(norm.Note, existing.Note)
			if strings.TrimSpace(add.Kind) == "" {
				merged.Kind = existing.Kind
			}
			merged.Owner, merged.Since = keep(norm.Owner, existing.Owner), keep(norm.Since, existing.Since)
			merged.Status, merged.Title = keep(norm.Status, existing.Status), keep(norm.Title, existing.Title)
			// Tür, renk ve simge: boş değer mevcut değeri korur, "none" kaldırır.
			style := func(incoming, current string) string {
				switch incoming {
				case "":
					return current
				case domain.RefStyleClear:
					return ""
				}
				return incoming
			}
			merged.Type, merged.Color, merged.Icon = style(norm.Type, existing.Type), style(norm.Color, existing.Color), style(norm.Icon, existing.Icon)
			for _, field := range add.ClearFields {
				switch field {
				case "note":
					merged.Note = ""
				case "owner":
					merged.Owner = ""
				case "since":
					merged.Since = ""
				case "status":
					merged.Status = ""
				case "title":
					merged.Title = ""
				case "type":
					merged.Type = ""
				case "color":
					merged.Color = ""
				case "icon":
					merged.Icon = ""
				}
			}
			merged.AddedAt, merged.SessionID, merged.Parent, merged.DependsOn = existing.AddedAt, existing.SessionID, existing.Parent, existing.DependsOn
			if existing.Type == merged.Type && existing.Color == merged.Color && existing.Icon == merged.Icon && existing.Label == merged.Label && existing.Kind == merged.Kind && existing.Note == merged.Note && existing.Relation == merged.Relation &&
				existing.Owner == merged.Owner && existing.Since == merged.Since && existing.Status == merged.Status && existing.Title == merged.Title {
				continue
			}
			if _, err = tx.ExecContext(ctx, `UPDATE work_item_refs SET label=?,kind=?,note=?,relation=?,owner=?,since=?,status=?,title=?,type=?,color=?,icon=? WHERE key=? AND ref_id=?`,
				merged.Label, merged.Kind, merged.Note, merged.Relation, merged.Owner, merged.Since, merged.Status, merged.Title, merged.Type, merged.Color, merged.Icon, key, norm.RefID); err != nil {
				return domain.WorkItemUpdate{}, false, err
			}
			byID[norm.RefID] = merged
			if merged.Relation == domain.RelationBlockedBy && existing.Relation != domain.RelationBlockedBy {
				blockers = append(blockers, merged)
			}
		} else {
			if _, err = tx.ExecContext(ctx, `INSERT INTO work_item_refs(key,url,label,kind,note,added_at,session_id,ref_id,relation,owner,since,status,title,type,color,icon) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
				key, storedURL, norm.Label, norm.Kind, norm.Note, agentTS(at), sessionID, norm.RefID, norm.Relation, norm.Owner, norm.Since, norm.Status, norm.Title, clearStyle(norm.Type), clearStyle(norm.Color), clearStyle(norm.Icon)); err != nil {
				return domain.WorkItemUpdate{}, false, err
			}
			norm.Type, norm.Color, norm.Icon = clearStyle(norm.Type), clearStyle(norm.Color), clearStyle(norm.Icon)
			byID[norm.RefID] = norm
			if norm.Relation == domain.RelationBlockedBy {
				blockers = append(blockers, norm)
			}
		}
		refsChanged = true
	}
	for _, remove := range patch.RemoveRefs {
		id := strings.TrimSpace(remove)
		var target string
		for refID, r := range byID {
			if refID == id || (r.URL != "" && r.URL == id) {
				target = refID
				break
			}
		}
		if target == "" {
			continue
		}
		if _, err = tx.ExecContext(ctx, `DELETE FROM work_item_refs WHERE key=? AND ref_id=?`, key, target); err != nil {
			return domain.WorkItemUpdate{}, false, err
		}
		delete(byID, target)
		// Silinen linkin bağımlılık kenarları (iki yönde) ve ona bağlı adımların bağı da düşer.
		if _, err = tx.ExecContext(ctx, `DELETE FROM work_item_ref_deps WHERE key=? AND (ref_id=? OR depends_on_ref_id=?)`, key, target, target); err != nil {
			return domain.WorkItemUpdate{}, false, err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE work_item_steps SET ref='' WHERE key=? AND ref=?`, key, target); err != nil {
			return domain.WorkItemUpdate{}, false, err
		}
		for refID, r := range byID {
			if slices.Contains(r.DependsOn, target) {
				r.DependsOn = slices.DeleteFunc(slices.Clone(r.DependsOn), func(id string) bool { return id == target })
				byID[refID] = r
			}
		}
		// Silinen linkin altındakiler bir üst düzeye çıkmaz, doğrudan maddeye bağlanır.
		for refID, r := range byID {
			if r.Parent == target {
				r.Parent = ""
				byID[refID] = r
				if _, err = tx.ExecContext(ctx, `UPDATE work_item_refs SET parent='' WHERE key=? AND ref_id=?`, key, refID); err != nil {
					return domain.WorkItemUpdate{}, false, err
				}
			}
		}
		refsChanged = true
	}
	// Üst bağlar: ham değer (ref_id, etiket, adres, Jira anahtarı) bu maddenin linklerine çözülür, "none" bağı kaldırır; sonra ağaç doğrulanır (aynı madde, döngü yok, en çok üç düzey).
	parentChanged := false
	if len(pendingParents) > 0 {
		all := make([]domain.WorkItemRef, 0, len(byID))
		for _, r := range byID {
			all = append(all, r)
		}
		for refID, raw := range pendingParents {
			resolved := ""
			if strings.ToLower(raw) != "none" {
				if resolved, err = domain.ResolveRefParent(raw, refID, all); err != nil {
					return domain.WorkItemUpdate{}, false, fmt.Errorf("%w: %v", domain.ErrWorkItemRef, err)
				}
			}
			if r, ok := byID[refID]; ok && r.Parent != resolved {
				r.Parent = resolved
				byID[refID] = r
				parentChanged = true
				if _, err = tx.ExecContext(ctx, `UPDATE work_item_refs SET parent=? WHERE key=? AND ref_id=?`, resolved, key, refID); err != nil {
					return domain.WorkItemUpdate{}, false, err
				}
			}
		}
		tree := make([]domain.WorkItemRef, 0, len(byID))
		for _, r := range byID {
			tree = append(tree, r)
		}
		if err = domain.ValidateRefTree(tree); err != nil {
			return domain.WorkItemUpdate{}, false, fmt.Errorf("%w: %v", domain.ErrWorkItemRef, err)
		}
	}
	// Bağımlılıklar: her girdi liste olarak (boş liste temizler) çözülür, kenar tablosu yeniden yazılır; sonra döngü ve geçersiz hedef denetlenir.
	depsChanged := false
	if len(pendingDeps) > 0 {
		all := make([]domain.WorkItemRef, 0, len(byID))
		for _, r := range byID {
			all = append(all, r)
		}
		for refID, raws := range pendingDeps {
			resolved := []string{}
			for _, raw := range raws {
				id, derr := domain.ResolveRefDependency(raw, refID, all)
				if derr != nil {
					return domain.WorkItemUpdate{}, false, fmt.Errorf("%w: %v", domain.ErrWorkItemRef, derr)
				}
				if id != "" && !slices.Contains(resolved, id) {
					resolved = append(resolved, id)
				}
			}
			current := byID[refID]
			a, b := slices.Clone(current.DependsOn), slices.Clone(resolved)
			slices.Sort(a)
			slices.Sort(b)
			if slices.Equal(a, b) {
				continue
			}
			if _, err = tx.ExecContext(ctx, `DELETE FROM work_item_ref_deps WHERE key=? AND ref_id=?`, key, refID); err != nil {
				return domain.WorkItemUpdate{}, false, err
			}
			for _, dep := range resolved {
				if _, err = tx.ExecContext(ctx, `INSERT INTO work_item_ref_deps(key,ref_id,depends_on_ref_id) VALUES(?,?,?)`, key, refID, dep); err != nil {
					return domain.WorkItemUpdate{}, false, err
				}
			}
			current.DependsOn = resolved
			byID[refID] = current
			depsChanged = true
		}
		graph := make([]domain.WorkItemRef, 0, len(byID))
		for _, r := range byID {
			graph = append(graph, r)
		}
		if err = domain.ValidateRefDeps(graph); err != nil {
			return domain.WorkItemUpdate{}, false, fmt.Errorf("%w: %v", domain.ErrWorkItemRef, err)
		}
	}
	if refsChanged || parentChanged || depsChanged {
		after := refCountText(len(byID))
		switch {
		case depsChanged && !refsChanged && !parentChanged:
			after += " · bağımlılıklar değişti"
		case parentChanged && !refsChanged:
			after += " · iç içe düzeni değişti"
		}
		changes = append(changes, domain.WorkItemFieldChange{Field: "refs", Before: refCountText(before), After: after})
	}
	// Bloklayan bir bağ eklenince madde bloklu olur ve boş "kim blokluyor" metni bağın adıyla dolar; bağı silmek blokajı kendiliğinden kaldırmaz.
	// Aynı yazımda açık blocked=false verildiyse kullanıcının kararı korunur.
	if len(blockers) > 0 && !(patch.Blocked != nil && !*patch.Blocked) {
		if !next.blocked {
			changes = append(changes, domain.WorkItemFieldChange{Field: "blocked", Before: yesNo(false), After: yesNo(true)})
			next.blocked = true
		}
		if next.blockedBy == "" {
			name := blockers[0].Label
			if name == "" {
				name = blockers[0].Title
			}
			if name != "" && patch.BlockedBy == nil {
				changes = append(changes, domain.WorkItemFieldChange{Field: "blocked_by", Before: "", After: cutText(name)})
				next.blockedBy = name
			}
		}
	}

	// Adımlar: liste ya da tek adım değişikliği; yalnız bir şey değiştiyse yazılır ve satıra "Adımlar" düşer.
	if patch.SetSteps || patch.Step != nil {
		curSteps, stepErr := txSteps(ctx, tx, key)
		if stepErr != nil {
			return domain.WorkItemUpdate{}, false, stepErr
		}
		stepRefs := make([]domain.WorkItemRef, 0, len(byID))
		for _, r := range byID {
			stepRefs = append(stepRefs, r)
		}
		nextSteps, stepErr := applyStepPatch(curSteps, patch, stepRefs, at)
		if stepErr != nil {
			return domain.WorkItemUpdate{}, false, stepErr
		}
		if !sameSteps(curSteps, nextSteps) {
			if _, err = tx.ExecContext(ctx, `DELETE FROM work_item_steps WHERE key=?`, key); err != nil {
				return domain.WorkItemUpdate{}, false, err
			}
			for _, step := range nextSteps {
				doneAt := ""
				if step.DoneAt != nil {
					doneAt = agentTS(*step.DoneAt)
				}
				if _, err = tx.ExecContext(ctx, `INSERT INTO work_item_steps(`+stepCols+`) VALUES(?,?,?,?,?,?,?,?,?)`, key, step.ID, step.Position, step.Title, step.Status, step.URL, step.Note, doneAt, step.Ref); err != nil {
					return domain.WorkItemUpdate{}, false, err
				}
			}
			changes = append(changes, domain.WorkItemFieldChange{Field: "steps", Before: cutText(stepsText(curSteps)), After: cutText(stepsText(nextSteps))})
		}
	}

	if len(changes) == 0 {
		return domain.WorkItemUpdate{}, false, tx.Commit()
	}
	titleSource := cur.titleSource
	if next.title != cur.title {
		switch {
		case next.title == "":
			titleSource = ""
		default:
			titleSource = domain.WorkItemTitleManual
		}
	}
	// Kayıt yazılan madde AgentShell'in kendi kaydıdır: gözlenen ya da eski not içe aktarmasından kalan madde de panoya girer.
	if itemSource != domain.WorkItemSourceManual {
		itemSource = domain.WorkItemSourceManual
	}
	if _, err = tx.ExecContext(ctx, `UPDATE work_items SET phase=?,started_at=?,done_at=?,live_at=?,title=?,title_source=?,status_note=?,next_step=?,blocked=?,blocked_reason=?,blocked_by=?,open_points=?,details=?,waiting_on=?,waiting_since=?,source=?,updated_at=? WHERE key=?`,
		next.phase, next.startedAt, next.doneAt, next.liveAt, next.title, titleSource, next.statusNote, next.nextStep, boolInt(next.blocked), next.blockedReason, next.blockedBy, next.openPoints, next.details, next.waitingOn, next.waitingSince, itemSource, agentTS(at), key); err != nil {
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
	rows, err := q.QueryContext(ctx, `SELECT key,url,label,kind,note,added_at,session_id,ref_id,relation,owner,since,status,title,parent,type,color,icon FROM work_item_refs WHERE key=? ORDER BY added_at, rowid`, key)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.WorkItemRef{}
	for rows.Next() {
		var r domain.WorkItemRef
		var added string
		if err = rows.Scan(&r.Key, &r.URL, &r.Label, &r.Kind, &r.Note, &added, &r.SessionID, &r.RefID, &r.Relation, &r.Owner, &r.Since, &r.Status, &r.Title, &r.Parent, &r.Type, &r.Color, &r.Icon); err != nil {
			return nil, err
		}
		// Adressiz (external) link içeride sentetik bir adresle saklanır; dışarıya boş adres olarak çıkar.
		if strings.HasPrefix(r.URL, domain.RefURLPrefix) {
			r.URL = ""
		}
		if r.Relation == "" {
			r.Relation = domain.RelationRelated
		}
		if r.RefID == "" {
			r.RefID = domain.RefID(r.Key, domain.RefIdentity(r.URL, r.Label))
		}
		r.AddedAt = parseTime(added)
		out = append(out, r)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	// Bağımlılık kenarları: "ref_id, depends_on_ref_id'den sonra gelir".
	depRows, err := q.QueryContext(ctx, `SELECT ref_id, depends_on_ref_id FROM work_item_ref_deps WHERE key=? ORDER BY rowid`, key)
	if err != nil {
		return nil, err
	}
	defer depRows.Close()
	index := make(map[string]int, len(out))
	for i, r := range out {
		index[r.RefID] = i
	}
	for depRows.Next() {
		var id, dep string
		if err = depRows.Scan(&id, &dep); err != nil {
			return nil, err
		}
		if i, ok := index[id]; ok {
			out[i].DependsOn = append(out[i].DependsOn, dep)
		}
	}
	return out, depRows.Err()
}

// WorkItemRefs maddenin linklerini eklenme sırasıyla döner; yoksa boş dizi.
// WaitRefs kimin beklendiğini ve Jira farkını hesaplamak için bütün maddelerin MR ve bloklayan linkleridir.
func (s *Store) WaitRefs(ctx context.Context) (map[string][]domain.WorkItemRef, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT key,label,kind,added_at,relation,owner,since,status,title FROM work_item_refs WHERE kind='mr' OR relation='blocked_by' ORDER BY added_at, rowid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]domain.WorkItemRef{}
	for rows.Next() {
		var r domain.WorkItemRef
		var added string
		if err = rows.Scan(&r.Key, &r.Label, &r.Kind, &added, &r.Relation, &r.Owner, &r.Since, &r.Status, &r.Title); err != nil {
			return nil, err
		}
		r.AddedAt = parseTime(added)
		out[r.Key] = append(out[r.Key], r)
	}
	return out, rows.Err()
}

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

// WorkItemUpdate tek bir güncelleme satırını döner; yoksa ErrNotFound.
func (s *Store) WorkItemUpdate(ctx context.Context, id int64) (domain.WorkItemUpdate, error) {
	u, err := scanWorkItemUpdate(s.db.QueryRowContext(ctx, `SELECT id,key,at,session_id,source,changes,summary FROM work_item_updates WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return u, err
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

// clearStyle yazımdaki "none" (kaldır) değerini boş saklanan değere çevirir; yeni linkte kaldıracak bir şey yoktur.
func clearStyle(value string) string {
	if value == domain.RefStyleClear {
		return ""
	}
	return value
}
