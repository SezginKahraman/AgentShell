package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/workitems"
)

// WorkBoardSnapshot tahtayı kurmak için gereken her şeyi sabit sayıda sorguyla (madde sayısından bağımsız) toplar.
// Oturumlar ve bağlar yalnız takipteki konuşmalardır; son milestone ve sonuçlar kayıtlı bütün olaylardan gelir (takip bayrağı kaydı kapatır, geçmişi gizlemez).
type WorkBoardSnapshot struct {
	Items  []domain.WorkItem
	Active map[string]bool
	// Sessions takipteki, bitmemiş ya da açık bağı olan oturumlardır; Repos dolu, Subagents boştur.
	Sessions []domain.AgentSession
	// OpenLinks takipteki oturumların açık bağlarıdır (oturum başına en çok bir).
	OpenLinks []domain.WorkItemLink
	// LastMilestones madde anahtarına göre en son milestone olayını (kind activity dışı) tutar.
	LastMilestones map[string]domain.AgentEvent
	// LastResults madde anahtarı -> kind (deploy, test_run) -> o türün en son olayı.
	LastResults map[string]map[string]domain.AgentEvent
	// Refs madde anahtarına göre MR ve bloklayan linkleridir.
	Refs map[string][]domain.WorkItemRef
	// URLTemplate work_item_url_template ayarıdır (boş olabilir).
	URLTemplate string
}

// WorkBoardSnapshot tahta verisini dokuz sorguyla okur: maddeler, aktif anahtarlar, oturumlar, oturum repoları, açık bağlar,
// son milestone'lar, son deploy/test sonuçları ve bağlantı şablonu. Madde ya da oturum başına sorgu yoktur.
func (s *Store) WorkBoardSnapshot(ctx context.Context, now time.Time) (WorkBoardSnapshot, error) {
	var snap WorkBoardSnapshot
	var err error
	if snap.Items, err = s.WorkItems(ctx, WorkItemFilter{}); err != nil {
		return snap, err
	}
	if snap.Active, err = s.ActiveLinkedWorkItemKeys(ctx, now); err != nil {
		return snap, err
	}
	if snap.Sessions, err = s.boardSessions(ctx); err != nil {
		return snap, err
	}
	if snap.OpenLinks, err = s.openTrackedLinks(ctx); err != nil {
		return snap, err
	}
	if snap.LastMilestones, err = s.lastMilestones(ctx); err != nil {
		return snap, err
	}
	if snap.LastResults, err = s.WorkItemLastResults(ctx, nil); err != nil {
		return snap, err
	}
	if snap.Refs, err = s.WaitRefs(ctx); err != nil {
		return snap, err
	}
	snap.URLTemplate = s.WorkItemURLTemplate(ctx)
	return snap, nil
}

// boardSessions takipteki oturumları (bitmemişler ve açık bağı olanlar) repolarıyla birlikte iki sorguda okur.
func (s *Store) boardSessions(ctx context.Context) ([]domain.AgentSession, error) {
	const scope = ` FROM agent_sessions WHERE tracked=1 AND (state<>'` + domain.AgentEnded + `' OR id IN (SELECT session_id FROM work_item_links WHERE to_at IS NULL))`
	rows, err := s.db.QueryContext(ctx, `SELECT `+agentSessionCols+scope+` ORDER BY last_event_at DESC, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.AgentSession{}
	byID := map[string]int{}
	for rows.Next() {
		v, scanErr := scanAgentSession(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		byID[v.ID] = len(out)
		out = append(out, v)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	repoRows, err := s.db.QueryContext(ctx, `SELECT session_id,repo_root,branch,worktree,last_seen_at,wrote_at FROM agent_session_repos WHERE session_id IN (SELECT id`+scope+`) ORDER BY last_seen_at DESC, repo_root`)
	if err != nil {
		return nil, err
	}
	defer repoRows.Close()
	for repoRows.Next() {
		var sessionID, seen string
		var r domain.AgentSessionRepo
		var worktree int
		var wrote sql.NullString
		if err = repoRows.Scan(&sessionID, &r.RepoRoot, &r.Branch, &worktree, &seen, &wrote); err != nil {
			return nil, err
		}
		r.Worktree, r.LastSeenAt, r.WroteAt = worktree != 0, parseTime(seen), parseTimePtr(wrote)
		if i, ok := byID[sessionID]; ok {
			out[i].Repos = append(out[i].Repos, r)
		}
	}
	return out, repoRows.Err()
}

func (s *Store) openTrackedLinks(ctx context.Context) ([]domain.WorkItemLink, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT l.id,l.session_id,l.key,l.source,l.from_at,l.to_at FROM work_item_links l JOIN agent_sessions s ON s.id=l.session_id
WHERE l.to_at IS NULL AND s.tracked=1 ORDER BY l.from_at, l.id`)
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

// lastMilestones her maddenin en son milestone olayını (activity dışı) tek pencere sorgusuyla okur.
func (s *Store) lastMilestones(ctx context.Context) (map[string]domain.AgentEvent, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+agentEventCols+` FROM (SELECT `+agentEventCols+`, ROW_NUMBER() OVER (PARTITION BY work_item ORDER BY at DESC, id DESC) AS rn
FROM agent_events WHERE kind<>'`+domain.EventKindActivity+`' AND work_item<>'') WHERE rn=1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]domain.AgentEvent{}
	for rows.Next() {
		e, scanErr := scanAgentEvent(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out[e.WorkItem] = e
	}
	return out, rows.Err()
}

// WorkItemLastResults madde anahtarı -> kind (deploy, test_run) -> o türün en son olayını tek pencere sorgusuyla okur; keys boşsa bütün maddeler gelir.
func (s *Store) WorkItemLastResults(ctx context.Context, keys []string) (map[string]map[string]domain.AgentEvent, error) {
	scope := ""
	var args []any
	if len(keys) > 0 {
		scope = ` AND work_item IN (?` + strings.Repeat(`,?`, len(keys)-1) + `)`
		for _, k := range keys {
			args = append(args, k)
		}
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+agentEventCols+` FROM (SELECT `+agentEventCols+`, ROW_NUMBER() OVER (PARTITION BY work_item, kind ORDER BY at DESC, id DESC) AS rn
FROM agent_events WHERE kind IN ('`+domain.EventKindDeploy+`','`+domain.EventKindTestRun+`') AND work_item<>''`+scope+`) WHERE rn=1`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]map[string]domain.AgentEvent{}
	for rows.Next() {
		e, scanErr := scanAgentEvent(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		if out[e.WorkItem] == nil {
			out[e.WorkItem] = map[string]domain.AgentEvent{}
		}
		out[e.WorkItem][e.Kind] = e
	}
	return out, rows.Err()
}

const workItemURLTemplateKey = "work_item_url_template"

// WorkItemURLTemplate work_item_url_template ayarını döner (ör. https://jira.example.com/browse/{key}); yazılmamışsa boştur.
func (s *Store) WorkItemURLTemplate(ctx context.Context) string {
	var raw string
	if err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=?`, workItemURLTemplateKey).Scan(&raw); err != nil {
		return ""
	}
	return strings.TrimSpace(raw)
}

// SetWorkItemURLTemplate work_item_url_template ayarını yazar; boş değer şablonu kaldırır.
func (s *Store) SetWorkItemURLTemplate(ctx context.Context, template string) error {
	if err := domain.ValidateWorkItemURLTemplate(template); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, workItemURLTemplateKey, strings.TrimSpace(template))
	return err
}

const workItemPhaseMapKey = "work_item_phase_map"

// WorkItemPhaseEntries durum adı -> faz eşlemesini (ad kullanıcının yazdığı biçimde) döner; hiç yazılmamışsa yerleşik adlarla tohumlanmıştır.
// Bozuk saklı değer yerleşik eşlemeye düşer.
func (s *Store) WorkItemPhaseEntries(ctx context.Context) map[string]string {
	out := map[string]string{}
	var raw string
	if err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=?`, workItemPhaseMapKey).Scan(&raw); err == nil {
		if json.Unmarshal([]byte(raw), &out) == nil {
			return out
		}
		out = map[string]string{}
	}
	for _, entry := range workitems.DefaultPhaseEntries {
		out[entry.Name] = string(entry.Phase)
	}
	return out
}

// WorkItemPhaseMap tahtanın ve madde sayfasının kullandığı durum eşlemesidir (bkz. WorkItemPhaseEntries).
func (s *Store) WorkItemPhaseMap(ctx context.Context) workitems.PhaseMap {
	entries := []workitems.PhaseEntry{}
	for name, phase := range s.WorkItemPhaseEntries(ctx) {
		if parsed, ok := workitems.ParsePhase(phase); ok && parsed != "" {
			entries = append(entries, workitems.PhaseEntry{Name: name, Phase: parsed})
		}
	}
	return workitems.NewPhaseMap(entries)
}

// SetWorkItemPhaseMap eşlemeyi tümüyle değiştirir: ad boş olamaz (en çok 80 karakter), aynı ad (büyük küçük harf önemsiz) iki kez yazılamaz,
// faz todo, development, review, testing, uat ya da live olmalıdır. Eşlemeden çıkarılan ad "bilinmeyen statü" olur.
func (s *Store) SetWorkItemPhaseMap(ctx context.Context, entries map[string]string) error {
	seen := map[string]bool{}
	clean := make(map[string]string, len(entries))
	for name, phase := range entries {
		trimmed := strings.TrimSpace(name)
		key := strings.ToLower(trimmed)
		parsed, ok := workitems.ParsePhase(phase)
		switch {
		case trimmed == "" || len([]rune(trimmed)) > 80:
			return fmt.Errorf("%w: durum adı boş olamaz ve en çok 80 karakter olabilir", domain.ErrWorkItemPhaseMap)
		case seen[key]:
			return fmt.Errorf("%w: %q iki kez yazılmış", domain.ErrWorkItemPhaseMap, trimmed)
		case !ok || parsed == "":
			return fmt.Errorf("%w: %q için faz todo, development, review, testing, uat ya da live olmalı", domain.ErrWorkItemPhaseMap, trimmed)
		}
		seen[key] = true
		clean[trimmed] = string(parsed)
	}
	raw, err := json.Marshal(clean)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, workItemPhaseMapKey, string(raw))
	return err
}

const workSprintsKey = "work_sprints"

// WorkSprintOverrides work_sprints ayarını (kimlik -> değişiklik) döner; yazılmamışsa ya da bozuksa boş harita.
func (s *Store) WorkSprintOverrides(ctx context.Context) map[string]domain.SprintOverride {
	out := map[string]domain.SprintOverride{}
	var raw string
	if err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=?`, workSprintsKey).Scan(&raw); err != nil || json.Unmarshal([]byte(raw), &out) != nil || out == nil {
		return map[string]domain.SprintOverride{}
	}
	return out
}

// SetWorkSprintOverrides sprint değişikliklerini tümüyle değiştirir (boş harita hepsini varsayılana döndürür); geçersiz giriş ErrWorkSprints döner.
func (s *Store) SetWorkSprintOverrides(ctx context.Context, overrides map[string]domain.SprintOverride) error {
	if err := workitems.ValidateSprintOverrides(overrides, time.Local); err != nil {
		return fmt.Errorf("%w: %v", domain.ErrWorkSprints, err)
	}
	raw, err := json.Marshal(overrides)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, workSprintsKey, string(raw))
	return err
}

const claudeCLIPathKey = "claude_cli_path"

// ClaudeCLIPath claude_cli_path ayarını döner; yazılmamışsa boştur.
func (s *Store) ClaudeCLIPath(ctx context.Context) string {
	var raw string
	if err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=?`, claudeCLIPathKey).Scan(&raw); err != nil {
		return ""
	}
	return strings.TrimSpace(raw)
}

// SetClaudeCLIPath claude_cli_path ayarını yazar; boş değer ayarı kaldırır (çözümleme VS Code eklentisine, PATH'e ve Claude Desktop'a döner).
// Dolu değer mutlak bir yol olmalıdır; dosyanın çalıştırılabilirliği çağıran katmanda denetlenir.
func (s *Store) SetClaudeCLIPath(ctx context.Context, path string) error {
	path = strings.TrimSpace(path)
	if path != "" && !filepath.IsAbs(path) {
		return domain.ErrClaudeCLIPath
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, claudeCLIPathKey, path)
	return err
}

const claudeAppKey = "claude_app"

// ClaudeApp kapalı sohbetlerin açılacağı uygulamadır; seçilmemişse boştur.
func (s *Store) ClaudeApp(ctx context.Context) string {
	return s.setting(ctx, claudeAppKey)
}

func (s *Store) SetClaudeApp(ctx context.Context, app string) error {
	if err := domain.ValidateClaudeApp(app); err != nil {
		return err
	}
	return s.setSetting(ctx, claudeAppKey, app)
}

// WorkItemJourneyEvents maddenin ve çocuklarının MR, pipeline ve deploy olaylarından en yenileri yeniden eskiye (en çok limit); Yolculuk paneli bunlardan
// son MR'ı, son pipeline'ı ve ortam başına son deploy'u seçer.
func (s *Store) WorkItemJourneyEvents(ctx context.Context, keys []string, limit int) ([]domain.AgentEvent, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	args := []any{}
	for _, k := range keys {
		args = append(args, k)
	}
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, `SELECT `+agentEventCols+` FROM agent_events WHERE kind IN ('mr','pipeline','deploy') AND work_item IN (?`+strings.Repeat(`,?`, len(keys)-1)+`) ORDER BY at DESC, id DESC LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.AgentEvent
	for rows.Next() {
		e, scanErr := scanAgentEvent(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
