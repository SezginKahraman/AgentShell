package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

// agentTS ajan tablolarında zamanı sabit genişlikte yazar: sıralama ve karşılaştırma metin
// üzerinden yapılır, ts() ise sondaki sıfırları kırptığı için kesirli saniyelerde sözlük
// sırasıyla uyuşmaz.
func agentTS(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format("2006-01-02T15:04:05.000000000Z")
}

func agentTSP(t *time.Time) any {
	if t == nil {
		return nil
	}
	return agentTS(*t)
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

// agentSessionWriteCols UpsertAgentSession'ın yazdığı sütunlardır; takip sütunlarını yalnız SetAgentTracking değiştirir.
const agentSessionWriteCols = `id,client,title,title_source,cwd,repo_root,branch,worktree,model,state,state_since,started_at,last_event_at,ended_at,end_reason,transcript_path,work_item`
const agentSessionCols = agentSessionWriteCols + `,tracked,tracked_at,untracked_at,web_run,permission_mode`

// UpsertAgentSession oturumu id'ye göre yazar. Gelen Title boşsa saklı başlık korunur.
func (s *Store) UpsertAgentSession(ctx context.Context, v *domain.AgentSession) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO agent_sessions (`+agentSessionWriteCols+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(id) DO UPDATE SET client=excluded.client,
title=CASE WHEN excluded.title<>'' THEN excluded.title ELSE agent_sessions.title END,
title_source=CASE WHEN excluded.title<>'' THEN excluded.title_source ELSE agent_sessions.title_source END,
cwd=excluded.cwd,repo_root=excluded.repo_root,branch=excluded.branch,worktree=excluded.worktree,model=excluded.model,
state=excluded.state,state_since=excluded.state_since,started_at=excluded.started_at,last_event_at=excluded.last_event_at,
ended_at=excluded.ended_at,end_reason=excluded.end_reason,transcript_path=excluded.transcript_path,work_item=excluded.work_item`,
		v.ID, v.Client, v.Title, v.TitleSource, v.Cwd, v.RepoRoot, v.Branch, boolInt(v.Worktree), v.Model, v.State, agentTS(v.StateSince),
		agentTS(v.StartedAt), agentTS(v.LastEventAt), agentTSP(v.EndedAt), v.EndReason, v.TranscriptPath, v.WorkItem)
	return err
}

func scanAgentSession(row scanner) (domain.AgentSession, error) {
	var v domain.AgentSession
	var worktree int
	var stateSince, started, last string
	var ended, trackedAt, untrackedAt sql.NullString
	var tracked, webRun int
	err := row.Scan(&v.ID, &v.Client, &v.Title, &v.TitleSource, &v.Cwd, &v.RepoRoot, &v.Branch, &worktree, &v.Model, &v.State,
		&stateSince, &started, &last, &ended, &v.EndReason, &v.TranscriptPath, &v.WorkItem, &tracked, &trackedAt, &untrackedAt, &webRun, &v.PermissionMode)
	if errors.Is(err, sql.ErrNoRows) {
		return v, ErrNotFound
	}
	if err != nil {
		return v, err
	}
	v.Worktree, v.Tracked, v.WebRun = worktree != 0, tracked != 0, webRun != 0
	v.TrackedAt, v.UntrackedAt = parseTimePtr(trackedAt), parseTimePtr(untrackedAt)
	v.StateSince, v.StartedAt, v.LastEventAt, v.EndedAt = parseTime(stateSince), parseTime(started), parseTime(last), parseTimePtr(ended)
	return v, nil
}

// AgentSession oturumu repo ve alt ajan listeleriyle döner.
func (s *Store) AgentSession(ctx context.Context, id string) (domain.AgentSession, error) {
	v, err := scanAgentSession(s.db.QueryRowContext(ctx, `SELECT `+agentSessionCols+` FROM agent_sessions WHERE id=?`, id))
	if err != nil {
		return v, err
	}
	if v.Repos, err = s.agentSessionRepos(ctx, id); err != nil {
		return v, err
	}
	v.Subagents, err = s.agentSubagents(ctx, id)
	return v, err
}

func (s *Store) agentSessionRepos(ctx context.Context, sessionID string) ([]domain.AgentSessionRepo, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT repo_root,branch,worktree,last_seen_at,wrote_at FROM agent_session_repos WHERE session_id=? ORDER BY last_seen_at DESC, repo_root`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.AgentSessionRepo
	for rows.Next() {
		var r domain.AgentSessionRepo
		var worktree int
		var seen string
		var wrote sql.NullString
		if err = rows.Scan(&r.RepoRoot, &r.Branch, &worktree, &seen, &wrote); err != nil {
			return nil, err
		}
		r.Worktree, r.LastSeenAt, r.WroteAt = worktree != 0, parseTime(seen), parseTimePtr(wrote)
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) agentSubagents(ctx context.Context, sessionID string) ([]domain.AgentSubagent, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT agent_id,agent_type,started_at,stopped_at,tool_count FROM agent_subagents WHERE session_id=? ORDER BY started_at, agent_id`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.AgentSubagent
	for rows.Next() {
		var a domain.AgentSubagent
		var started string
		var stopped sql.NullString
		if err = rows.Scan(&a.AgentID, &a.AgentType, &started, &stopped, &a.ToolCount); err != nil {
			return nil, err
		}
		a.StartedAt, a.StoppedAt = parseTime(started), parseTimePtr(stopped)
		out = append(out, a)
	}
	return out, rows.Err()
}

// AgentSessionFilter oturum listesini daraltır. Limit <= 0 ise 200 kullanılır.
type AgentSessionFilter struct {
	IncludeEnded bool
	// IncludeUntracked takipten çıkarılmış oturumları da listeler; varsayılan olarak yalnız takipteki oturumlar gelir.
	IncludeUntracked bool
	Limit            int
}

// AgentSessions oturumları son olay zamanına göre yeniden eskiye döner; liste öğelerinde Repos ve Subagents yüklenmez.
func (s *Store) AgentSessions(ctx context.Context, f AgentSessionFilter) ([]domain.AgentSession, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = 200
	}
	query := `SELECT ` + agentSessionCols + ` FROM agent_sessions WHERE 1=1`
	if !f.IncludeEnded {
		query += ` AND state<>'` + domain.AgentEnded + `'`
	}
	if !f.IncludeUntracked {
		query += ` AND tracked=1`
	}
	rows, err := s.db.QueryContext(ctx, query+` ORDER BY last_event_at DESC, id LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.AgentSession{}
	for rows.Next() {
		v, scanErr := scanAgentSession(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// UpsertAgentSessionRepo oturumun dokunduğu repoyu (session_id, repo_root) anahtarıyla yazar.
func (s *Store) UpsertAgentSessionRepo(ctx context.Context, sessionID string, r domain.AgentSessionRepo) error {
	// wrote_at yalnız verildiğinde ilerler: sonraki bir okuma yazma zamanını silmez.
	_, err := s.db.ExecContext(ctx, `INSERT INTO agent_session_repos(session_id,repo_root,branch,worktree,last_seen_at,wrote_at) VALUES(?,?,?,?,?,?)
ON CONFLICT(session_id,repo_root) DO UPDATE SET branch=excluded.branch,worktree=excluded.worktree,last_seen_at=excluded.last_seen_at,
wrote_at=COALESCE(excluded.wrote_at, agent_session_repos.wrote_at)`,
		sessionID, r.RepoRoot, r.Branch, boolInt(r.Worktree), agentTS(r.LastSeenAt), agentTSP(r.WroteAt))
	return err
}

// SetAgentSessionWorkItem oturumun work_item sütununu yazar (bağ çözücü açık bağı buraya yansıtır); oturum yoksa ErrNotFound.
func (s *Store) SetAgentSessionWorkItem(ctx context.Context, sessionID, key string) error {
	return affected(s.db.ExecContext(ctx, `UPDATE agent_sessions SET work_item=? WHERE id=?`, key, sessionID))
}

// ReattributeEmptyAgentEvents oturumun iş maddesi boş olan olaylarını key'e taşır ve taşınan sayıyı döner; başka anahtarlı olaylar
// ve diğer oturumlar etkilenmez (açık bağlantı geriye de uzanır).
func (s *Store) ReattributeEmptyAgentEvents(ctx context.Context, sessionID, key string) (int64, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE agent_events SET work_item=? WHERE session_id=? AND work_item=''`, key, sessionID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// UpsertAgentSubagent alt ajanı (session_id, agent_id) anahtarıyla yazar.
func (s *Store) UpsertAgentSubagent(ctx context.Context, sessionID string, a domain.AgentSubagent) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO agent_subagents(session_id,agent_id,agent_type,started_at,stopped_at,tool_count) VALUES(?,?,?,?,?,?)
ON CONFLICT(session_id,agent_id) DO UPDATE SET agent_type=excluded.agent_type,started_at=excluded.started_at,stopped_at=excluded.stopped_at,tool_count=excluded.tool_count`,
		sessionID, a.AgentID, a.AgentType, agentTS(a.StartedAt), agentTSP(a.StoppedAt), a.ToolCount)
	return err
}

// InsertAgentEvents olayları tek işlemde ekler; aynı id'li olay yeniden gönderilirse yok sayılır.
func (s *Store) InsertAgentEvents(ctx context.Context, events []domain.AgentEvent) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, e := range events {
		refs := e.Refs
		if refs == nil {
			refs = map[string]any{}
		}
		if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO agent_events(id,session_id,agent_id,at,hook_event,tool_name,mcp_server,ok,duration_ms,kind,summary,refs,work_item) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			e.ID, e.SessionID, e.AgentID, agentTS(e.At), e.HookEvent, e.ToolName, e.MCPServer, boolInt(e.OK), e.DurationMS, e.Kind, e.Summary, js(refs), e.WorkItem); err != nil {
			return err
		}
	}
	return tx.Commit()
}

const agentEventCols = `id,session_id,agent_id,at,hook_event,tool_name,mcp_server,ok,duration_ms,kind,summary,refs,work_item`

func scanAgentEvent(row scanner) (domain.AgentEvent, error) {
	var e domain.AgentEvent
	var at, refs string
	var ok int
	if err := row.Scan(&e.ID, &e.SessionID, &e.AgentID, &at, &e.HookEvent, &e.ToolName, &e.MCPServer, &ok, &e.DurationMS, &e.Kind, &e.Summary, &refs, &e.WorkItem); err != nil {
		return e, err
	}
	e.At, e.OK = parseTime(at), ok != 0
	_ = json.Unmarshal([]byte(refs), &e.Refs)
	if len(e.Refs) == 0 {
		e.Refs = nil
	}
	return e, nil
}

// AgentEvent oturuma ait tek bir olayı döner; başka oturumun olayı bulunamamış sayılır.
func (s *Store) AgentEvent(ctx context.Context, sessionID, eventID string) (domain.AgentEvent, error) {
	e, err := scanAgentEvent(s.db.QueryRowContext(ctx, `SELECT `+agentEventCols+` FROM agent_events WHERE id=? AND session_id=?`, eventID, sessionID))
	if errors.Is(err, sql.ErrNoRows) {
		return e, ErrNotFound
	}
	return e, err
}

// AgentEvents oturumun olaylarını yeniden eskiye döner. cursor önceki sayfanın son olay id'sidir;
// dönen ikinci değer sonraki sayfa varsa o sayfanın cursor'ı, yoksa boştur.
func (s *Store) AgentEvents(ctx context.Context, sessionID, cursor string, limit int) ([]domain.AgentEvent, string, error) {
	if limit <= 0 {
		limit = 100
	}
	query := `SELECT ` + agentEventCols + ` FROM agent_events WHERE session_id=?`
	args := []any{sessionID}
	if cursor != "" {
		var at string
		err := s.db.QueryRowContext(ctx, `SELECT at FROM agent_events WHERE id=? AND session_id=?`, cursor, sessionID).Scan(&at)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, "", ErrNotFound
		}
		if err != nil {
			return nil, "", err
		}
		query += ` AND (at<? OR (at=? AND id<?))`
		args = append(args, at, at, cursor)
	}
	// Bir fazla satır çekilir: sonraki sayfanın var olup olmadığı buradan anlaşılır.
	rows, err := s.db.QueryContext(ctx, query+` ORDER BY at DESC, id DESC LIMIT ?`, append(args, limit+1)...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	out := []domain.AgentEvent{}
	for rows.Next() {
		e, scanErr := scanAgentEvent(rows)
		if scanErr != nil {
			return nil, "", scanErr
		}
		out = append(out, e)
	}
	if err = rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(out) > limit {
		out = out[:limit]
		next = out[limit-1].ID
	}
	return out, next, nil
}

// LinkRunToAgentSession run'ı onu başlatan ajan oturumuna bağlar. İlk başlatan kazanır: zaten bağlı bir
// run'ın bağı değişmez ve bu hata sayılmaz. Run yoksa ErrNotFound döner.
func (s *Store) LinkRunToAgentSession(ctx context.Context, runID, sessionID string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE runs SET agent_session_id=? WHERE id=? AND agent_session_id=''`, sessionID, runID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return nil
	}
	var exists int
	if err = s.db.QueryRowContext(ctx, `SELECT 1 FROM runs WHERE id=?`, runID).Scan(&exists); errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// PruneAgentEvents verilen andan önceki olayları siler ve silinen sayıyı döner.
func (s *Store) PruneAgentEvents(ctx context.Context, before time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM agent_events WHERE at<?`, agentTS(before))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

const (
	agentRetentionSettingKey  = "agent_event_retention_days"
	defaultAgentRetentionDays = 90
	minAgentRetentionDays     = 1
	maxAgentRetentionDays     = 3650
)

// AgentEventRetentionDays agent_event_retention_days ayarını gün olarak döner; yazılmamış, sayı olmayan
// ya da 1..3650 dışındaysa varsayılan 90'dır.
func (s *Store) AgentEventRetentionDays(ctx context.Context) int {
	var raw string
	if err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=?`, agentRetentionSettingKey).Scan(&raw); err != nil {
		return defaultAgentRetentionDays
	}
	days, err := strconv.Atoi(raw)
	if err != nil || days < minAgentRetentionDays || days > maxAgentRetentionDays {
		return defaultAgentRetentionDays
	}
	return days
}

// SetAgentTracking oturumun takip bayrağını değiştirir. Takibe alma tracked_at'i, bırakma untracked_at'i yazar;
// karşı zaman damgası geçmiş olarak kalır. Oturum satırı yoksa ErrNotFound döner.
func (s *Store) SetAgentTracking(ctx context.Context, sessionID string, tracked bool, at time.Time) error {
	if tracked {
		return affected(s.db.ExecContext(ctx, `UPDATE agent_sessions SET tracked=1,tracked_at=? WHERE id=?`, agentTS(at), sessionID))
	}
	return affected(s.db.ExecContext(ctx, `UPDATE agent_sessions SET tracked=0,untracked_at=? WHERE id=?`, agentTS(at), sessionID))
}

// TrackedAgentSessionIDs takipteki oturumların kimliklerini döner (çalışma zamanı açılışta bellek kümesini bundan kurar).
func (s *Store) TrackedAgentSessionIDs(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM agent_sessions WHERE tracked=1 ORDER BY id`)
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

const claudePluginRepairKey = "claude_plugin_repair"

// ClaudePluginRepair claude_plugin_repair ayarını döner: eklenti girdisi settings.json'dan silinirse yeniden
// etkinleştirilsin mi. Yazılmamışsa ya da anlaşılmıyorsa kapalıdır.
func (s *Store) ClaudePluginRepair(ctx context.Context) bool {
	var raw string
	if err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=?`, claudePluginRepairKey).Scan(&raw); err != nil {
		return false
	}
	return raw == "true"
}

// SetClaudePluginRepair claude_plugin_repair ayarını yazar.
func (s *Store) SetClaudePluginRepair(ctx context.Context, on bool) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, claudePluginRepairKey, strconv.FormatBool(on))
	return err
}

// SetAgentWebRun oturumu AgentShell'in çalıştırdığı bir sohbet olarak işaretler (kalıcıdır: yeniden başlatmadan sonra da konuşma dosyası okunur); oturum yoksa ErrNotFound.
func (s *Store) SetAgentWebRun(ctx context.Context, sessionID string, webRun bool) error {
	return affected(s.db.ExecContext(ctx, `UPDATE agent_sessions SET web_run=? WHERE id=?`, boolInt(webRun), sessionID))
}

// SetAgentPermissionMode sohbetin izin kipini kalıcı yazar (sonraki süreç başlatma bunu --permission-mode olarak geçer); oturum yoksa ErrNotFound.
func (s *Store) SetAgentPermissionMode(ctx context.Context, sessionID, mode string) error {
	return affected(s.db.ExecContext(ctx, `UPDATE agent_sessions SET permission_mode=? WHERE id=?`, mode, sessionID))
}

// SetAgentSessionState yalnız oturumun durumunu ve durum zamanını yazar (satırın diğer alanlarına dokunmaz); sohbet çalıştırıcısı onay beklerken ve tur
// bitince bunu kullanır. Oturum yoksa ErrNotFound.
func (s *Store) SetAgentSessionState(ctx context.Context, sessionID, state string, since time.Time) error {
	return affected(s.db.ExecContext(ctx, `UPDATE agent_sessions SET state=?, state_since=?, last_event_at=CASE WHEN last_event_at<? THEN ? ELSE last_event_at END WHERE id=?`, state, agentTS(since), agentTS(since), agentTS(since), sessionID))
}

// SessionCommitMessage oturumun en son (boş olmayan iletili) commit olayının iletisini döner; yoksa "". Bağ çözücünün bellek kanıtını açılışta yeniden kurar.
func (s *Store) SessionCommitMessage(ctx context.Context, sessionID string) (string, error) {
	var message sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT json_extract(refs,'$.message') FROM agent_events WHERE session_id=? AND kind=? AND COALESCE(json_extract(refs,'$.message'),'')<>'' ORDER BY at DESC, id DESC LIMIT 1`, sessionID, domain.EventKindCommit).Scan(&message)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return message.String, err
}

// SessionJiraRead oturumun bir Jira anahtarını okuduğu ya da geçiş yaptığı bir olaydır (refs.jira_key).
type SessionJiraRead struct {
	Key string
	At  time.Time
}

// SessionJiraReads oturumun since anından bu yana yazılmış Jira okuma olaylarını eskiden yeniye döner.
func (s *Store) SessionJiraReads(ctx context.Context, sessionID string, since time.Time) ([]SessionJiraRead, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT at, json_extract(refs,'$.jira_key') FROM agent_events WHERE session_id=? AND at>=? AND COALESCE(json_extract(refs,'$.jira_key'),'')<>'' ORDER BY at, id`, sessionID, agentTS(since))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SessionJiraRead{}
	for rows.Next() {
		var at, key string
		if err = rows.Scan(&at, &key); err != nil {
			return nil, err
		}
		out = append(out, SessionJiraRead{Key: key, At: parseTime(at)})
	}
	return out, rows.Err()
}
