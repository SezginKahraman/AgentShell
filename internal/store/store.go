package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
	_ "modernc.org/sqlite"
)

var ErrNotFound = errors.New("not found")
var ErrConflict = errors.New("conflict")

type Store struct{ db *sql.DB }

func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	// Bağlantı başına PRAGMA'lar DSN'de: sürücü iptal edilen sorgudan sonra
	// bağlantıyı yeniler, migrate'teki PRAGMA'lar yalnız ilk bağlantıya uygulanır.
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate() error {
	_, err := s.db.Exec(`
PRAGMA journal_mode=WAL;
PRAGMA foreign_keys=ON;
PRAGMA busy_timeout=5000;
PRAGMA synchronous=NORMAL;
CREATE TABLE IF NOT EXISTS runs (
 id TEXT PRIMARY KEY, label TEXT NOT NULL, command TEXT NOT NULL, cwd TEXT NOT NULL,
 shell TEXT NOT NULL, kind TEXT NOT NULL, source TEXT NOT NULL, status TEXT NOT NULL,
 readiness TEXT NOT NULL, root_pid INTEGER NOT NULL DEFAULT 0, pgid INTEGER NOT NULL DEFAULT 0,
 process_start_token TEXT NOT NULL DEFAULT '', exit_code INTEGER, stop_reason TEXT NOT NULL DEFAULT '',
 created_at TEXT NOT NULL, started_at TEXT, ended_at TEXT, expected_ports TEXT NOT NULL DEFAULT '[]',
 processes TEXT NOT NULL DEFAULT '[]', listeners TEXT NOT NULL DEFAULT '[]', cpu_percent REAL NOT NULL DEFAULT 0,
 memory_bytes INTEGER NOT NULL DEFAULT 0, stdout_path TEXT NOT NULL DEFAULT '', stderr_path TEXT NOT NULL DEFAULT '',
 combined_path TEXT NOT NULL DEFAULT '', env TEXT NOT NULL DEFAULT '{}', command_definition_id TEXT NOT NULL DEFAULT '',
 stack_run_id TEXT NOT NULL DEFAULT '', restart_of_run_id TEXT NOT NULL DEFAULT '', project_id TEXT NOT NULL DEFAULT '',
	 lifecycle_action TEXT NOT NULL DEFAULT '', port_verifications TEXT NOT NULL DEFAULT '[]',
	 check_definition_id TEXT NOT NULL DEFAULT '', check_owner_type TEXT NOT NULL DEFAULT '', check_owner_id TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS runs_status_idx ON runs(status);
CREATE INDEX IF NOT EXISTS runs_command_idx ON runs(command_definition_id);
CREATE TABLE IF NOT EXISTS projects (
 id TEXT PRIMARY KEY, name TEXT NOT NULL, root_path TEXT NOT NULL, kind TEXT NOT NULL DEFAULT 'product',
 archive_at TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS commands (
 id TEXT PRIMARY KEY, project_id TEXT NOT NULL DEFAULT '', name TEXT NOT NULL, command TEXT NOT NULL, cwd TEXT NOT NULL,
 shell TEXT NOT NULL DEFAULT '', kind TEXT NOT NULL, concurrency_policy TEXT NOT NULL, env TEXT NOT NULL DEFAULT '{}',
	 expected_ports TEXT NOT NULL DEFAULT '[]', tags TEXT NOT NULL DEFAULT '[]', favorite INTEGER NOT NULL DEFAULT 0,
	 collection_id TEXT NOT NULL DEFAULT '', description TEXT NOT NULL DEFAULT '', created_by TEXT NOT NULL DEFAULT '',
	 created_from_run_id TEXT NOT NULL DEFAULT '', discovery_source TEXT NOT NULL DEFAULT '', fingerprint TEXT NOT NULL DEFAULT '', stable_key TEXT NOT NULL DEFAULT '',
	 lifecycle_mode TEXT NOT NULL DEFAULT 'managed', stop_command TEXT NOT NULL DEFAULT '', restart_command TEXT NOT NULL DEFAULT '',
	 parameters TEXT NOT NULL DEFAULT '[]', visible_in TEXT NOT NULL DEFAULT '[]',
 created_at TEXT NOT NULL, updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS stacks (
 id TEXT PRIMARY KEY, name TEXT NOT NULL, description TEXT NOT NULL DEFAULT '', start_strategy TEXT NOT NULL,
 failure_policy TEXT NOT NULL, favorite INTEGER NOT NULL DEFAULT 0, members TEXT NOT NULL DEFAULT '[]',
	 depends_on_stacks TEXT NOT NULL DEFAULT '[]',
	 environment TEXT NOT NULL DEFAULT 'local', env TEXT NOT NULL DEFAULT '{}',
	 project_id TEXT NOT NULL DEFAULT '', collection_id TEXT NOT NULL DEFAULT '', stable_key TEXT NOT NULL DEFAULT '',
	 visible_in TEXT NOT NULL DEFAULT '[]',
 created_at TEXT NOT NULL, updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS environment_library (
 id TEXT PRIMARY KEY, names TEXT NOT NULL DEFAULT '["local"]', keys TEXT NOT NULL DEFAULT '[]', value_json TEXT NOT NULL DEFAULT '{}'
);
CREATE TABLE IF NOT EXISTS collections (
 id TEXT PRIMARY KEY, project_id TEXT NOT NULL DEFAULT '', name TEXT NOT NULL, parent_id TEXT NOT NULL DEFAULT '',
 sort_order INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL, updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS checks (
 id TEXT PRIMARY KEY, owner_type TEXT NOT NULL, owner_id TEXT NOT NULL, name TEXT NOT NULL,
 description TEXT NOT NULL DEFAULT '', kind TEXT NOT NULL, command_id TEXT NOT NULL DEFAULT '',
 http_method TEXT NOT NULL DEFAULT '', http_url TEXT NOT NULL DEFAULT '', http_headers TEXT NOT NULL DEFAULT '{}',
 http_body TEXT NOT NULL DEFAULT '', expected_status TEXT NOT NULL DEFAULT '[]', body_contains TEXT NOT NULL DEFAULT '',
 timeout_ms INTEGER NOT NULL DEFAULT 10000, trigger TEXT NOT NULL DEFAULT 'manual', tags TEXT NOT NULL DEFAULT '[]',
	 created_by TEXT NOT NULL DEFAULT '', http_scope TEXT NOT NULL DEFAULT 'local', visible_in TEXT NOT NULL DEFAULT '[]',
	 created_at TEXT NOT NULL, updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS http_collections (
 id TEXT PRIMARY KEY, name TEXT NOT NULL, description TEXT NOT NULL DEFAULT '', stack_id TEXT NOT NULL DEFAULT '',
 project_id TEXT NOT NULL DEFAULT '', environment TEXT NOT NULL DEFAULT '', sort_order INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL, updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS http_folders (
 id TEXT PRIMARY KEY, name TEXT NOT NULL, project_id TEXT NOT NULL DEFAULT '', parent_id TEXT NOT NULL DEFAULT '',
 sort_order INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL, updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS http_requests (
 id TEXT PRIMARY KEY, collection_id TEXT NOT NULL, name TEXT NOT NULL, method TEXT NOT NULL DEFAULT 'GET',
 url TEXT NOT NULL, headers TEXT NOT NULL DEFAULT '{}', body TEXT NOT NULL DEFAULT '', timeout_ms INTEGER NOT NULL DEFAULT 10000,
 sort_order INTEGER NOT NULL DEFAULT 0, last_result TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS http_request_history (
 id TEXT PRIMARY KEY, request_id TEXT NOT NULL REFERENCES http_requests(id) ON DELETE CASCADE, created_at TEXT NOT NULL,
 environment TEXT NOT NULL DEFAULT '', method TEXT NOT NULL DEFAULT '', url TEXT NOT NULL DEFAULT '',
 status INTEGER NOT NULL DEFAULT 0, duration_ms INTEGER NOT NULL DEFAULT 0, headers TEXT NOT NULL DEFAULT '{}',
 body TEXT NOT NULL DEFAULT '', truncated INTEGER NOT NULL DEFAULT 0, error TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS agent_sessions (
 id TEXT PRIMARY KEY, client TEXT NOT NULL DEFAULT '', title TEXT NOT NULL DEFAULT '', title_source TEXT NOT NULL DEFAULT '',
 cwd TEXT NOT NULL DEFAULT '', repo_root TEXT NOT NULL DEFAULT '', branch TEXT NOT NULL DEFAULT '', worktree INTEGER NOT NULL DEFAULT 0,
 model TEXT NOT NULL DEFAULT '', state TEXT NOT NULL DEFAULT '', state_since TEXT NOT NULL DEFAULT '', started_at TEXT NOT NULL DEFAULT '',
 last_event_at TEXT NOT NULL DEFAULT '', ended_at TEXT, end_reason TEXT NOT NULL DEFAULT '', transcript_path TEXT NOT NULL DEFAULT '',
 work_item TEXT NOT NULL DEFAULT '', tracked INTEGER NOT NULL DEFAULT 0, tracked_at TEXT, untracked_at TEXT
);
CREATE TABLE IF NOT EXISTS agent_session_repos (
 session_id TEXT NOT NULL REFERENCES agent_sessions(id) ON DELETE CASCADE, repo_root TEXT NOT NULL, branch TEXT NOT NULL DEFAULT '',
 worktree INTEGER NOT NULL DEFAULT 0, last_seen_at TEXT NOT NULL DEFAULT '', wrote_at TEXT, PRIMARY KEY(session_id, repo_root)
);
CREATE TABLE IF NOT EXISTS agent_subagents (
 session_id TEXT NOT NULL REFERENCES agent_sessions(id) ON DELETE CASCADE, agent_id TEXT NOT NULL, agent_type TEXT NOT NULL DEFAULT '',
 started_at TEXT NOT NULL DEFAULT '', stopped_at TEXT, tool_count INTEGER NOT NULL DEFAULT 0, PRIMARY KEY(session_id, agent_id)
);
CREATE TABLE IF NOT EXISTS agent_events (
 id TEXT PRIMARY KEY, session_id TEXT NOT NULL, agent_id TEXT NOT NULL DEFAULT '', at TEXT NOT NULL, hook_event TEXT NOT NULL DEFAULT '',
 tool_name TEXT NOT NULL DEFAULT '', mcp_server TEXT NOT NULL DEFAULT '', ok INTEGER NOT NULL DEFAULT 1, duration_ms INTEGER NOT NULL DEFAULT 0,
 kind TEXT NOT NULL DEFAULT 'activity', summary TEXT NOT NULL DEFAULT '', refs TEXT NOT NULL DEFAULT '{}', work_item TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS work_items (
 key TEXT PRIMARY KEY, title TEXT NOT NULL DEFAULT '', title_source TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT '',
 status_category TEXT NOT NULL DEFAULT '', issue_type TEXT NOT NULL DEFAULT '', parent_key TEXT NOT NULL DEFAULT '',
 priority TEXT NOT NULL DEFAULT '', blocked INTEGER NOT NULL DEFAULT 0, blocked_reason TEXT NOT NULL DEFAULT '',
 hidden INTEGER NOT NULL DEFAULT 0, in_notes INTEGER NOT NULL DEFAULT 0, note_name TEXT NOT NULL DEFAULT '',
 source TEXT NOT NULL DEFAULT 'observed', status_changed_at TEXT NOT NULL DEFAULT '', updated_at TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS jira_issue_types (key TEXT PRIMARY KEY, issue_type TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS work_item_links (
 id INTEGER PRIMARY KEY AUTOINCREMENT, session_id TEXT NOT NULL, key TEXT NOT NULL, source TEXT NOT NULL,
 from_at TEXT NOT NULL, to_at TEXT
);
CREATE TABLE IF NOT EXISTS work_item_transitions (
 id INTEGER PRIMARY KEY AUTOINCREMENT, key TEXT NOT NULL, at TEXT NOT NULL, from_status TEXT NOT NULL DEFAULT '',
 to_status TEXT NOT NULL DEFAULT '', actor TEXT NOT NULL DEFAULT '', source TEXT NOT NULL DEFAULT 'observed'
);
CREATE TABLE IF NOT EXISTS work_item_refs (
 key TEXT NOT NULL, url TEXT NOT NULL, label TEXT NOT NULL DEFAULT '', kind TEXT NOT NULL DEFAULT 'other', note TEXT NOT NULL DEFAULT '',
 added_at TEXT NOT NULL DEFAULT '', session_id TEXT NOT NULL DEFAULT '', PRIMARY KEY(key, url)
);
CREATE TABLE IF NOT EXISTS work_item_steps (
 key TEXT NOT NULL, id TEXT NOT NULL, position INTEGER NOT NULL, title TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'todo',
 url TEXT NOT NULL DEFAULT '', note TEXT NOT NULL DEFAULT '', done_at TEXT NOT NULL DEFAULT '', PRIMARY KEY(key, id)
);
CREATE TABLE IF NOT EXISTS work_item_ref_deps (
 key TEXT NOT NULL, ref_id TEXT NOT NULL, depends_on_ref_id TEXT NOT NULL, PRIMARY KEY(key, ref_id, depends_on_ref_id)
);
CREATE TABLE IF NOT EXISTS work_item_updates (
 id INTEGER PRIMARY KEY AUTOINCREMENT, key TEXT NOT NULL, at TEXT NOT NULL, session_id TEXT NOT NULL DEFAULT '', source TEXT NOT NULL,
 changes TEXT NOT NULL DEFAULT '[]', summary TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS agent_opt_outs (session_id TEXT PRIMARY KEY);
CREATE TABLE IF NOT EXISTS lounge_nicks (session_id TEXT PRIMARY KEY, nickname TEXT NOT NULL, fold TEXT NOT NULL UNIQUE);
CREATE TABLE IF NOT EXISTS lounge_replies (
 id INTEGER PRIMARY KEY AUTOINCREMENT, created_at TEXT NOT NULL, updated_at TEXT NOT NULL, status TEXT NOT NULL,
 source TEXT NOT NULL DEFAULT 'slack', channel TEXT NOT NULL DEFAULT '', channel_id TEXT NOT NULL, thread_ts TEXT NOT NULL DEFAULT '', message_ts TEXT NOT NULL,
 person TEXT NOT NULL DEFAULT '', message TEXT NOT NULL, draft TEXT NOT NULL DEFAULT '', note TEXT NOT NULL DEFAULT '', work_item TEXT NOT NULL DEFAULT '',
 session_id TEXT NOT NULL DEFAULT '', handed INTEGER NOT NULL DEFAULT 0, UNIQUE(source, channel_id, message_ts)
);
CREATE TABLE IF NOT EXISTS slack_sends (
 id INTEGER PRIMARY KEY AUTOINCREMENT, key TEXT NOT NULL UNIQUE, at TEXT NOT NULL, target TEXT NOT NULL, channel TEXT NOT NULL DEFAULT '', thread_ts TEXT NOT NULL DEFAULT '',
 text TEXT NOT NULL, session_id TEXT NOT NULL DEFAULT '', status TEXT NOT NULL, question_id INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS lounge_questions (message_id INTEGER PRIMARY KEY, options TEXT NOT NULL, status TEXT NOT NULL, answer TEXT NOT NULL DEFAULT '', answer_id INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS lounge_names (session_id TEXT PRIMARY KEY, name TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS lounge_seen (message_id INTEGER NOT NULL, session_id TEXT NOT NULL, PRIMARY KEY(message_id, session_id));
CREATE TABLE IF NOT EXISTS follow_ups (
 id INTEGER PRIMARY KEY AUTOINCREMENT, key TEXT NOT NULL, question TEXT NOT NULL, condition TEXT NOT NULL DEFAULT '', met INTEGER NOT NULL DEFAULT 0,
 due_at TEXT NOT NULL DEFAULT '', next_at TEXT NOT NULL, status TEXT NOT NULL, source TEXT NOT NULL, session_id TEXT NOT NULL DEFAULT '',
 created_at TEXT NOT NULL, updated_at TEXT NOT NULL, checked_at TEXT NOT NULL DEFAULT '', attempts INTEGER NOT NULL DEFAULT 0, fails INTEGER NOT NULL DEFAULT 0,
 result TEXT NOT NULL DEFAULT '', evidence TEXT NOT NULL DEFAULT '', run_session TEXT NOT NULL DEFAULT '', replaced TEXT NOT NULL DEFAULT '',
 forced INTEGER NOT NULL DEFAULT 0, dir TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS follow_ups_due ON follow_ups(status, next_at);
CREATE TABLE IF NOT EXISTS reminders (id INTEGER PRIMARY KEY AUTOINCREMENT, text TEXT NOT NULL, at TEXT NOT NULL, work_item TEXT NOT NULL DEFAULT '', status TEXT NOT NULL);
CREATE INDEX IF NOT EXISTS reminders_due ON reminders(status, at);
CREATE TABLE IF NOT EXISTS reviews (
 url TEXT PRIMARY KEY, ref TEXT NOT NULL, title TEXT NOT NULL, author TEXT NOT NULL, sha TEXT NOT NULL, score TEXT NOT NULL, note TEXT NOT NULL,
 approvals INTEGER NOT NULL, conflict INTEGER NOT NULL, at TEXT NOT NULL, checked_at TEXT NOT NULL, seen_sha TEXT NOT NULL DEFAULT '',
 listed INTEGER NOT NULL DEFAULT 1, ready INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS flows (name TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS trusted_browsers (key TEXT PRIMARY KEY, at TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS lounge_wakes (message_id INTEGER NOT NULL, session_id TEXT NOT NULL, state TEXT NOT NULL, PRIMARY KEY(message_id, session_id));
CREATE TABLE IF NOT EXISTS lounge_messages (
 id INTEGER PRIMARY KEY AUTOINCREMENT, at TEXT NOT NULL, kind TEXT NOT NULL, session_id TEXT NOT NULL DEFAULT '', nickname TEXT NOT NULL DEFAULT '',
 text TEXT NOT NULL, work_item TEXT NOT NULL DEFAULT '', reply_to INTEGER NOT NULL DEFAULT 0, event_kind TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS lounge_pages (
 id INTEGER PRIMARY KEY AUTOINCREMENT, title TEXT NOT NULL, work_item TEXT NOT NULL DEFAULT '', version INTEGER NOT NULL,
 diagrams INTEGER NOT NULL DEFAULT 0, preview TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS lounge_page_versions (
 page_id INTEGER NOT NULL, version INTEGER NOT NULL, at TEXT NOT NULL, session_id TEXT NOT NULL DEFAULT '', nickname TEXT NOT NULL DEFAULT '',
 content TEXT NOT NULL, PRIMARY KEY(page_id, version)
);
CREATE TABLE IF NOT EXISTS settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS package_instances (
 id TEXT PRIMARY KEY, short_id TEXT NOT NULL UNIQUE, name TEXT NOT NULL, version TEXT NOT NULL, source TEXT NOT NULL, digest TEXT NOT NULL,
 params TEXT NOT NULL DEFAULT '{}', secret_names TEXT NOT NULL DEFAULT '[]', status TEXT NOT NULL, status_reason TEXT NOT NULL DEFAULT '',
 outputs TEXT NOT NULL DEFAULT '{}', ports TEXT NOT NULL DEFAULT '{}', created_at TEXT NOT NULL, updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS package_installs (
 id TEXT PRIMARY KEY, name TEXT NOT NULL, version TEXT NOT NULL, source TEXT NOT NULL, digest TEXT NOT NULL, params TEXT NOT NULL DEFAULT '{}',
 requested_by TEXT NOT NULL, status TEXT NOT NULL, reason TEXT NOT NULL DEFAULT '', instance_id TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, decided_at TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS connectors (
 id TEXT PRIMARY KEY, instance_id TEXT NOT NULL, capability_id TEXT NOT NULL, alias TEXT NOT NULL UNIQUE, config TEXT NOT NULL DEFAULT '{}', created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS connector_calls (
 id INTEGER PRIMARY KEY AUTOINCREMENT, at TEXT NOT NULL, alias TEXT NOT NULL, connector_id TEXT NOT NULL DEFAULT '', instance_id TEXT NOT NULL, tool TEXT NOT NULL, real_tool TEXT NOT NULL, caller TEXT NOT NULL,
 duration_ms INTEGER NOT NULL DEFAULT 0, status TEXT NOT NULL, is_error INTEGER NOT NULL DEFAULT 0, result_bytes INTEGER NOT NULL DEFAULT 0, args TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS connector_settings (connector_id TEXT PRIMARY KEY, write_approval INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS team_registries (
 id TEXT PRIMARY KEY, name TEXT NOT NULL DEFAULT '', url TEXT NOT NULL, ref TEXT NOT NULL DEFAULT '', auth TEXT NOT NULL DEFAULT 'system', auto_approve INTEGER NOT NULL DEFAULT 0,
 status TEXT NOT NULL DEFAULT 'pending', error TEXT NOT NULL DEFAULT '', last_fetch_at TEXT NOT NULL DEFAULT '', last_attempt_at TEXT NOT NULL DEFAULT '', package_count INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS authoring_approvals (
 id TEXT PRIMARY KEY, kind TEXT NOT NULL, name TEXT NOT NULL, version TEXT NOT NULL DEFAULT '', digest TEXT NOT NULL, params_hash TEXT NOT NULL DEFAULT '', params TEXT NOT NULL DEFAULT '{}',
 summary TEXT NOT NULL DEFAULT '[]', secret_names TEXT NOT NULL DEFAULT '[]', requested_by TEXT NOT NULL, status TEXT NOT NULL, created_at TEXT NOT NULL, decided_at TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS authoring_approvals_digest ON authoring_approvals(digest);
CREATE TABLE IF NOT EXISTS package_objects (
 instance_id TEXT NOT NULL, kind TEXT NOT NULL, object_id TEXT NOT NULL, position INTEGER NOT NULL, PRIMARY KEY (instance_id, kind, object_id)
);`)
	if err != nil {
		return err
	}
	columns := map[string][]string{
		"package_instances":   {"secret_outputs TEXT NOT NULL DEFAULT '[]'", "files TEXT NOT NULL DEFAULT '[]'", "history TEXT NOT NULL DEFAULT '[]'", "update_error TEXT NOT NULL DEFAULT ''", "update_marker TEXT NOT NULL DEFAULT ''", "test INTEGER NOT NULL DEFAULT 0"},
		"package_installs":    {"decided_by TEXT NOT NULL DEFAULT ''"},
		"runs":                {"project_id TEXT NOT NULL DEFAULT ''", "lifecycle_action TEXT NOT NULL DEFAULT ''", "port_verifications TEXT NOT NULL DEFAULT '[]'", "check_definition_id TEXT NOT NULL DEFAULT ''", "check_owner_type TEXT NOT NULL DEFAULT ''", "check_owner_id TEXT NOT NULL DEFAULT ''", "containers TEXT NOT NULL DEFAULT '[]'", "docker_note TEXT NOT NULL DEFAULT ''", "agent_session_id TEXT NOT NULL DEFAULT ''", "argv TEXT NOT NULL DEFAULT '[]'", "test INTEGER NOT NULL DEFAULT 0", "worktree TEXT NOT NULL DEFAULT ''"},
		"projects":            {"kind TEXT NOT NULL DEFAULT 'product'", "archive_at TEXT NOT NULL DEFAULT ''"},
		"commands":            {"collection_id TEXT NOT NULL DEFAULT ''", "description TEXT NOT NULL DEFAULT ''", "created_by TEXT NOT NULL DEFAULT ''", "created_from_run_id TEXT NOT NULL DEFAULT ''", "discovery_source TEXT NOT NULL DEFAULT ''", "fingerprint TEXT NOT NULL DEFAULT ''", "stable_key TEXT NOT NULL DEFAULT ''", "lifecycle_mode TEXT NOT NULL DEFAULT 'managed'", "stop_command TEXT NOT NULL DEFAULT ''", "restart_command TEXT NOT NULL DEFAULT ''", "parameters TEXT NOT NULL DEFAULT '[]'", "visible_in TEXT NOT NULL DEFAULT '[]'", "driver TEXT NOT NULL DEFAULT ''", "docker TEXT NOT NULL DEFAULT ''", "package_env TEXT NOT NULL DEFAULT '[]'", "worktree TEXT NOT NULL DEFAULT ''"},
		"stacks":              {"project_id TEXT NOT NULL DEFAULT ''", "collection_id TEXT NOT NULL DEFAULT ''", "stable_key TEXT NOT NULL DEFAULT ''", "depends_on_stacks TEXT NOT NULL DEFAULT '[]'", "environment TEXT NOT NULL DEFAULT 'local'", "env TEXT NOT NULL DEFAULT '{}'", "visible_in TEXT NOT NULL DEFAULT '[]'"},
		"checks":              {"http_scope TEXT NOT NULL DEFAULT 'local'", "visible_in TEXT NOT NULL DEFAULT '[]'", "http_request_id TEXT NOT NULL DEFAULT ''", "assertions TEXT NOT NULL DEFAULT '[]'"},
		"http_requests":       {"body_templates TEXT NOT NULL DEFAULT '[]'", "active_body_id TEXT NOT NULL DEFAULT ''", "pre_script TEXT NOT NULL DEFAULT ''", "post_script TEXT NOT NULL DEFAULT ''", "package_env TEXT NOT NULL DEFAULT '[]'"},
		"http_collections":    {"project_id TEXT NOT NULL DEFAULT ''", "folder_id TEXT NOT NULL DEFAULT ''"},
		"http_folders":        {"parent_id TEXT NOT NULL DEFAULT ''"},
		"environment_library": {"secret_keys TEXT NOT NULL DEFAULT '[]'"},
		"agent_session_repos": {"wrote_at TEXT"},
		// Madde kaydı (Phase 2b): konuşmaların ve kullanıcının yazdığı alanlar.
		// Linkler ağı (Task 33): ilişki, sahip, bekleme başlangıcı, dış durum, başlık ve kararlı kimlik.
		"work_item_refs":  {"ref_id TEXT NOT NULL DEFAULT ''", "relation TEXT NOT NULL DEFAULT ''", "owner TEXT NOT NULL DEFAULT ''", "since TEXT NOT NULL DEFAULT ''", "status TEXT NOT NULL DEFAULT ''", "title TEXT NOT NULL DEFAULT ''", "parent TEXT NOT NULL DEFAULT ''", "type TEXT NOT NULL DEFAULT ''", "color TEXT NOT NULL DEFAULT ''", "icon TEXT NOT NULL DEFAULT ''"},
		"work_item_steps": {"ref TEXT NOT NULL DEFAULT ''"},
		"work_items":      {"phase TEXT NOT NULL DEFAULT ''", "started_at TEXT NOT NULL DEFAULT ''", "done_at TEXT NOT NULL DEFAULT ''", "live_at TEXT NOT NULL DEFAULT ''", "status_note TEXT NOT NULL DEFAULT ''", "next_step TEXT NOT NULL DEFAULT ''", "blocked_by TEXT NOT NULL DEFAULT ''", "open_points TEXT NOT NULL DEFAULT ''", "details TEXT NOT NULL DEFAULT ''", "waiting_on TEXT NOT NULL DEFAULT ''", "waiting_since TEXT NOT NULL DEFAULT ''"},
		// Eski veritabanlarına eklenen sütun SQLite kuralı gereği DEFAULT 1 alır; takip öncesi satırları aşağıdaki tek seferlik
		// geçiş takipten çıkarır. Yeni satırların takip durumunu çalışma zamanı açıkça yazar (SetAgentTracking).
		// connector_calls.connector_id sonradan eklendi: önceki sürümde oluşmuş tablolar açılışta eksiksiz olsun (dizin kolondan SONRA kurulur).
		"connector_calls":  {"connector_id TEXT NOT NULL DEFAULT ''"},
		"lounge_replies":   {"priority TEXT NOT NULL DEFAULT ''", "priority_user INTEGER NOT NULL DEFAULT 0", "forced INTEGER NOT NULL DEFAULT 0"},
		"lounge_questions": {"say_in_chat TEXT NOT NULL DEFAULT ''"},
		"reviews":          {"ready INTEGER NOT NULL DEFAULT 0"},
		"lounge_messages":  {"targets TEXT NOT NULL DEFAULT ''", "page_id INTEGER NOT NULL DEFAULT 0", "page_version INTEGER NOT NULL DEFAULT 0", "done_at TEXT NOT NULL DEFAULT ''", "done_by TEXT NOT NULL DEFAULT ''"},
		"agent_sessions":   {"tracked INTEGER NOT NULL DEFAULT 1", "tracked_at TEXT", "untracked_at TEXT", "web_run INTEGER NOT NULL DEFAULT 0", "permission_mode TEXT NOT NULL DEFAULT ''"},
	}
	for table, defs := range columns {
		for _, def := range defs {
			if err = s.ensureColumn(table, def); err != nil {
				return err
			}
		}
	}
	if _, err = s.db.Exec(`CREATE INDEX IF NOT EXISTS connector_calls_connector ON connector_calls(connector_id, id)`); err != nil {
		return err
	}
	_, err = s.db.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS commands_fingerprint_idx ON commands(fingerprint) WHERE fingerprint <> '';
CREATE UNIQUE INDEX IF NOT EXISTS commands_stable_key_idx ON commands(project_id,stable_key) WHERE stable_key <> '';
CREATE UNIQUE INDEX IF NOT EXISTS stacks_stable_key_idx ON stacks(project_id,stable_key) WHERE stable_key <> '';
CREATE INDEX IF NOT EXISTS collections_project_idx ON collections(project_id,sort_order,name);
CREATE INDEX IF NOT EXISTS commands_collection_idx ON commands(collection_id);
CREATE INDEX IF NOT EXISTS stacks_collection_idx ON stacks(collection_id);
CREATE INDEX IF NOT EXISTS checks_owner_idx ON checks(owner_type,owner_id,name);
CREATE INDEX IF NOT EXISTS checks_command_idx ON checks(command_id);
CREATE INDEX IF NOT EXISTS runs_check_idx ON runs(check_definition_id,created_at);
CREATE INDEX IF NOT EXISTS http_collections_sort_idx ON http_collections(sort_order,name);
CREATE INDEX IF NOT EXISTS http_requests_collection_idx ON http_requests(collection_id,sort_order,name);
CREATE INDEX IF NOT EXISTS http_request_history_request_idx ON http_request_history(request_id,created_at);
CREATE INDEX IF NOT EXISTS agent_events_session_idx ON agent_events(session_id,at);
CREATE INDEX IF NOT EXISTS agent_events_session_kind_idx ON agent_events(session_id,kind,at);
CREATE INDEX IF NOT EXISTS agent_events_work_item_idx ON agent_events(work_item,at);
CREATE INDEX IF NOT EXISTS agent_events_at_idx ON agent_events(at,session_id,work_item);
CREATE INDEX IF NOT EXISTS agent_sessions_last_event_idx ON agent_sessions(last_event_at);
CREATE UNIQUE INDEX IF NOT EXISTS work_item_links_open_idx ON work_item_links(session_id) WHERE to_at IS NULL;
CREATE INDEX IF NOT EXISTS work_item_links_key_idx ON work_item_links(key, from_at);
CREATE INDEX IF NOT EXISTS work_item_transitions_key_idx ON work_item_transitions(key, at);
CREATE INDEX IF NOT EXISTS work_item_updates_key_idx ON work_item_updates(key, at);
INSERT OR IGNORE INTO environment_library(id, names, keys, value_json) VALUES('workspace', '["local","prod","stage","test"]', '[]', '{}');`)
	if err != nil {
		return err
	}
	if _, err = s.db.Exec(usageSchema); err != nil {
		return err
	}
	if err = s.migrateLegacyAgentTracking(); err != nil {
		return err
	}
	if err = s.migrateWorkItemRefRelations(); err != nil {
		return err
	}
	// Kaydı yazılmış ama kaynağı eski not içe aktarmasında kalmış maddeler panoya girmiyordu; kayıt yazılmış her madde manual'dır.
	if _, err = s.db.Exec(`UPDATE work_items SET source='manual' WHERE source NOT IN ('manual','observed') AND key IN (SELECT key FROM work_item_updates)`); err != nil {
		return err
	}
	if err = s.backfillHTTPCollectionProjects(); err != nil {
		return err
	}
	return s.ensureSeededEnvironmentNames()
}

// migrateWorkItemRefRelations ilişkisi boş eski linkleri bir kez sınıflar: yerel yola (/ ya da ~ ile başlayan) giden doküman kaynak, geri kalanı ilişkili olur;
// ref_id boşsa türetir. İlişki dolduktan sonra satırlar bir daha seçilmez, geçiş tekrar çalıştığında hiçbir şeye dokunmaz.
func (s *Store) migrateWorkItemRefRelations() error {
	rows, err := s.db.Query(`SELECT key,url,label,kind FROM work_item_refs WHERE relation='' OR ref_id=''`)
	if err != nil {
		return err
	}
	type row struct{ key, url, label, kind string }
	var pending []row
	for rows.Next() {
		var r row
		if err = rows.Scan(&r.key, &r.url, &r.label, &r.kind); err != nil {
			rows.Close()
			return err
		}
		pending = append(pending, r)
	}
	rows.Close()
	if len(pending) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, r := range pending {
		relation := domain.RelationRelated
		if r.kind == domain.RefKindDoc && (strings.HasPrefix(r.url, "/") || strings.HasPrefix(r.url, "~")) {
			relation = domain.RelationSource
		}
		url := r.url
		if strings.HasPrefix(url, domain.RefURLPrefix) {
			url = ""
		}
		if _, err = tx.Exec(`UPDATE work_item_refs SET relation=CASE WHEN relation='' THEN ? ELSE relation END, ref_id=CASE WHEN ref_id='' THEN ? ELSE ref_id END WHERE key=? AND url=?`,
			relation, domain.RefID(r.key, domain.RefIdentity(url, r.label)), r.key, r.url); err != nil {
			return err
		}
	}
	return tx.Commit()
}

const legacyAgentTrackingKey = "agent_tracking_migrated"

// migrateLegacyAgentTracking takip kapısından önce kaydedilmiş oturumları (tracked_at boş) bir kez takipten çıkarır:
// kimse onları /agentshell:track ile seçmedi. Geçmişleri silinmez, yalnız listeden gizlenir ve tek tıkla yeniden takibe alınabilir.
// Geçiş settings tablosundaki bir işaretle korunur; sonraki açılışlar satırlara bir daha dokunmaz.
func (s *Store) migrateLegacyAgentTracking() error {
	var done string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key=?`, legacyAgentTrackingKey).Scan(&done)
	if err == nil {
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec(`UPDATE agent_sessions SET tracked=0, untracked_at=? WHERE tracked_at IS NULL AND tracked=1`, agentTS(time.Now())); err != nil {
		return err
	}
	if _, err = tx.Exec(`INSERT INTO settings(key,value) VALUES(?,?)`, legacyAgentTrackingKey, "1"); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) backfillHTTPCollectionProjects() error {
	_, err := s.db.Exec(`UPDATE http_collections
SET project_id = COALESCE((
  SELECT project_id FROM stacks WHERE id = http_collections.stack_id AND project_id <> ''
), project_id)
WHERE project_id = '' AND stack_id <> ''`)
	return err
}

func (s *Store) ensureSeededEnvironmentNames() error {
	ctx := context.Background()
	lib, err := s.EnvironmentLibrary(ctx)
	if err != nil {
		return err
	}
	next := domain.EnsureSeededEnvironmentNames(lib.Names)
	if len(next) == len(lib.Names) {
		same := true
		for i := range next {
			if next[i] != lib.Names[i] {
				same = false
				break
			}
		}
		if same {
			return nil
		}
	}
	lib.Names = next
	return s.SaveEnvironmentLibrary(ctx, lib)
}

func (s *Store) ensureColumn(table, definition string) error {
	name := definition[:strings.IndexByte(definition, ' ')]
	rows, err := s.db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return err
	}
	found := false
	for rows.Next() {
		var cid int
		var n, typ string
		var notnull, pk int
		var dflt any
		if err = rows.Scan(&cid, &n, &typ, &notnull, &dflt, &pk); err != nil {
			rows.Close()
			return err
		}
		if n == name {
			found = true
		}
	}
	if err = rows.Close(); err != nil {
		return err
	}
	if found {
		return nil
	}
	_, err = s.db.Exec(`ALTER TABLE ` + table + ` ADD COLUMN ` + definition)
	return err
}

func js(v any) string { b, _ := json.Marshal(v); return string(b) }
func decodeStringSlice(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "null" {
		return nil
	}
	var ids []string
	_ = json.Unmarshal([]byte(raw), &ids)
	return ids
}
func ts(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}
func tsp(t *time.Time) any {
	if t == nil {
		return nil
	}
	return ts(*t)
}
func parseTime(v string) time.Time { t, _ := time.Parse(time.RFC3339Nano, v); return t }
func parseTimePtr(v sql.NullString) *time.Time {
	if !v.Valid {
		return nil
	}
	t := parseTime(v.String)
	return &t
}

func (s *Store) SaveRun(ctx context.Context, r *domain.Run) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO runs (`+runCols+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(id) DO UPDATE SET label=excluded.label,command=excluded.command,cwd=excluded.cwd,shell=excluded.shell,
kind=excluded.kind,source=excluded.source,status=excluded.status,readiness=excluded.readiness,root_pid=excluded.root_pid,
pgid=excluded.pgid,process_start_token=excluded.process_start_token,exit_code=excluded.exit_code,stop_reason=excluded.stop_reason,
started_at=excluded.started_at,ended_at=excluded.ended_at,expected_ports=excluded.expected_ports,processes=excluded.processes,
listeners=excluded.listeners,cpu_percent=excluded.cpu_percent,memory_bytes=excluded.memory_bytes,stdout_path=excluded.stdout_path,
stderr_path=excluded.stderr_path,combined_path=excluded.combined_path,env=excluded.env,command_definition_id=excluded.command_definition_id,
stack_run_id=excluded.stack_run_id,restart_of_run_id=excluded.restart_of_run_id,project_id=excluded.project_id,lifecycle_action=excluded.lifecycle_action,
port_verifications=excluded.port_verifications,check_definition_id=excluded.check_definition_id,check_owner_type=excluded.check_owner_type,
check_owner_id=excluded.check_owner_id,containers=excluded.containers,docker_note=excluded.docker_note,argv=excluded.argv,test=MAX(runs.test,excluded.test),worktree=excluded.worktree,
agent_session_id=CASE WHEN excluded.agent_session_id<>'' THEN excluded.agent_session_id ELSE runs.agent_session_id END`,
		r.ID, r.Label, r.Command, r.Cwd, r.Shell, r.Kind, r.Source, r.Status, r.Readiness, r.RootPID, r.ProcessGroupID,
		r.ProcessStartToken, nullableInt(r.ExitCode), r.StopReason, ts(r.CreatedAt), tsp(r.StartedAt), tsp(r.EndedAt), js(r.ExpectedPorts),
		js(r.Processes), js(r.Listeners), r.CPUPercent, r.MemoryBytes, r.StdoutPath, r.StderrPath, r.CombinedPath, js(r.Env),
		r.CommandDefinitionID, r.StackRunID, r.RestartOfRunID, r.ProjectID, r.LifecycleAction, js(r.PortVerifications),
		r.CheckDefinitionID, r.CheckOwnerType, r.CheckOwnerID, js(r.Containers), r.DockerNote, r.AgentSessionID, js(nonNilList(r.Argv)), boolInt(r.Test), jsonOrEmpty(r.Worktree))
	return err
}

func nullableInt(v *int) any {
	if v == nil {
		return nil
	}
	return *v
}

const runCols = `id,label,command,cwd,shell,kind,source,status,readiness,root_pid,pgid,process_start_token,
exit_code,stop_reason,created_at,started_at,ended_at,expected_ports,processes,listeners,cpu_percent,memory_bytes,
stdout_path,stderr_path,combined_path,env,command_definition_id,stack_run_id,restart_of_run_id,project_id,lifecycle_action,port_verifications,
check_definition_id,check_owner_type,check_owner_id,containers,docker_note,agent_session_id,argv,test,worktree`

type scanner interface{ Scan(...any) error }

func scanRun(row scanner) (*domain.Run, error) {
	var r domain.Run
	var status, ready, created, ports, procs, listeners, env, portVerifications, containers, argv, worktree string
	var test int
	var started, ended sql.NullString
	var exit sql.NullInt64
	err := row.Scan(&r.ID, &r.Label, &r.Command, &r.Cwd, &r.Shell, &r.Kind, &r.Source, &status, &ready, &r.RootPID,
		&r.ProcessGroupID, &r.ProcessStartToken, &exit, &r.StopReason, &created, &started, &ended, &ports, &procs, &listeners,
		&r.CPUPercent, &r.MemoryBytes, &r.StdoutPath, &r.StderrPath, &r.CombinedPath, &env, &r.CommandDefinitionID, &r.StackRunID, &r.RestartOfRunID, &r.ProjectID, &r.LifecycleAction, &portVerifications,
		&r.CheckDefinitionID, &r.CheckOwnerType, &r.CheckOwnerID, &containers, &r.DockerNote, &r.AgentSessionID, &argv, &test, &worktree)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	r.Status, r.Readiness, r.CreatedAt = domain.RunStatus(status), domain.Readiness(ready), parseTime(created)
	r.StartedAt, r.EndedAt = parseTimePtr(started), parseTimePtr(ended)
	if exit.Valid {
		v := int(exit.Int64)
		r.ExitCode = &v
	}
	_ = json.Unmarshal([]byte(ports), &r.ExpectedPorts)
	_ = json.Unmarshal([]byte(procs), &r.Processes)
	_ = json.Unmarshal([]byte(listeners), &r.Listeners)
	_ = json.Unmarshal([]byte(env), &r.Env)
	_ = json.Unmarshal([]byte(portVerifications), &r.PortVerifications)
	_ = json.Unmarshal([]byte(containers), &r.Containers)
	_ = json.Unmarshal([]byte(argv), &r.Argv)
	r.Test = test != 0
	r.Worktree = decodeJSONPtr[domain.WorktreeRun](worktree)
	return &r, nil
}

func (s *Store) Run(ctx context.Context, id string) (*domain.Run, error) {
	return scanRun(s.db.QueryRowContext(ctx, `SELECT `+runCols+` FROM runs WHERE id=?`, id))
}

func (s *Store) Runs(ctx context.Context, limit int) ([]domain.Run, error) {
	return s.RunsFiltered(ctx, limit, true)
}

// RunsFiltered Run'ları en yeni önce döner; includeTest false ise deneme kurulumlarından doğan (test işaretli) Run'lar SORGUDA elenir (limit görünenler üzerinden uygulanır).
// limit yalnız geçmiş penceresidir: hâlâ aktif (starting/running/stopping) Run'lar ne kadar eski olursa olsun eklenir,
// yoksa çok çalışma birikince eski ama çalışan süreçler listeden ve onu sayan ekranlardan düşer.
func (s *Store) RunsFiltered(ctx context.Context, limit int, includeTest bool) ([]domain.Run, error) {
	if limit <= 0 {
		limit = 200
	}
	visible := `1=1`
	if !includeTest {
		visible = `test=0`
	}
	query := `SELECT ` + runCols + ` FROM runs WHERE ` + visible + ` AND (id IN (SELECT id FROM runs WHERE ` + visible + ` ORDER BY created_at DESC LIMIT ?) OR status IN ('starting','running','stopping')) ORDER BY created_at DESC`
	rows, err := s.db.QueryContext(ctx, query, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.Run, 0)
	for rows.Next() {
		r, e := scanRun(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

// ActiveRunsForCommand launcher'ın etkin ANA çalışmalarını döner; worktree çalışmaları başlatma, durdurma ve yığın yollarına görünmez.
func (s *Store) ActiveRunsForCommand(ctx context.Context, id string) ([]domain.Run, error) {
	return s.queryRuns(ctx, `SELECT `+runCols+` FROM runs WHERE command_definition_id=? AND worktree='' AND status IN ('starting','running','stopping') ORDER BY created_at DESC`, id)
}

// ActiveWorktreeRuns etkin worktree çalışmalarını döner; commandID boşsa bütün launcher'larınkini.
func (s *Store) ActiveWorktreeRuns(ctx context.Context, commandID string) ([]domain.Run, error) {
	return s.queryRuns(ctx, `SELECT `+runCols+` FROM runs WHERE worktree<>'' AND (?='' OR command_definition_id=?) AND status IN ('starting','running','stopping') ORDER BY created_at DESC`, commandID, commandID)
}

func (s *Store) queryRuns(ctx context.Context, query string, args ...any) ([]domain.Run, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.Run, 0)
	for rows.Next() {
		r, e := scanRun(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

func (s *Store) RunsForCommand(ctx context.Context, id string, limit int) ([]domain.Run, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+runCols+` FROM runs WHERE command_definition_id=? ORDER BY created_at DESC LIMIT ?`, id, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.Run, 0)
	for rows.Next() {
		r, e := scanRun(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

func (s *Store) RunsForCheck(ctx context.Context, id string, limit int) ([]domain.Run, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+runCols+` FROM runs WHERE check_definition_id=? ORDER BY created_at DESC LIMIT ?`, id, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.Run, 0)
	for rows.Next() {
		r, scanErr := scanRun(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

// UpdateRunObservation updates telemetry only, so a stale poll cannot overwrite
// a concurrent lifecycle transition such as running -> stopping.
func (s *Store) UpdateRunObservation(ctx context.Context, r *domain.Run) error {
	_, err := s.db.ExecContext(ctx, `UPDATE runs SET readiness=?,processes=?,listeners=?,cpu_percent=?,memory_bytes=?,containers=?,docker_note=? WHERE id=?`,
		r.Readiness, js(r.Processes), js(r.Listeners), r.CPUPercent, r.MemoryBytes, js(r.Containers), r.DockerNote, r.ID)
	return err
}

// UpdateRunPortVerifications changes only external port evidence. Keeping this
// separate prevents a verifier from overwriting a concurrent lifecycle update.
func (s *Store) UpdateRunPortVerifications(ctx context.Context, id string, expected []domain.ExpectedPort, verifications []domain.PortVerification) error {
	_, err := s.db.ExecContext(ctx, `UPDATE runs SET expected_ports=?,port_verifications=?,readiness='unknown' WHERE id=?`, js(expected), js(verifications), id)
	return err
}

func (s *Store) SaveProject(ctx context.Context, p *domain.Project) error {
	p.Kind = domain.NormalizeProjectKind(p.Kind)
	archive := ""
	if p.ArchiveAt != nil && !p.ArchiveAt.IsZero() {
		archive = ts(*p.ArchiveAt)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO projects(id,name,root_path,kind,archive_at,created_at,updated_at) VALUES(?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name,root_path=excluded.root_path,kind=excluded.kind,archive_at=excluded.archive_at,updated_at=excluded.updated_at`, p.ID, p.Name, p.RootPath, p.Kind, archive, ts(p.CreatedAt), ts(p.UpdatedAt))
	return err
}
func (s *Store) Project(ctx context.Context, id string) (domain.Project, error) {
	return scanProject(s.db.QueryRowContext(ctx, `SELECT id,name,root_path,kind,archive_at,created_at,updated_at FROM projects WHERE id=?`, id))
}
func scanProject(row scanner) (domain.Project, error) {
	var p domain.Project
	var c, u, archive string
	err := row.Scan(&p.ID, &p.Name, &p.RootPath, &p.Kind, &archive, &c, &u)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	if err != nil {
		return p, err
	}
	p.Kind = domain.NormalizeProjectKind(p.Kind)
	p.CreatedAt = parseTime(c)
	p.UpdatedAt = parseTime(u)
	if archive != "" {
		t := parseTime(archive)
		p.ArchiveAt = &t
	}
	return p, nil
}
func (s *Store) Projects(ctx context.Context) ([]domain.Project, error) {
	rows, e := s.db.QueryContext(ctx, `SELECT id,name,root_path,kind,archive_at,created_at,updated_at FROM projects ORDER BY name`)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := make([]domain.Project, 0)
	for rows.Next() {
		p, e := scanProject(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// ProjectHoldsObjects projeye bağlı komut, koleksiyon, yığın, HTTP koleksiyonu ya da klasörü olup olmadığını söyler (pazar yeri kaldırması yalnız boş projeyi siler).
func (s *Store) ProjectHoldsObjects(ctx context.Context, id string) (bool, error) {
	for _, table := range []string{"commands", "collections", "stacks", "http_collections", "http_folders"} {
		var count int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table+` WHERE project_id=?`, id).Scan(&count); err != nil {
			return false, err
		}
		if count > 0 {
			return true, nil
		}
	}
	return false, nil
}

func (s *Store) DeleteProject(ctx context.Context, id string) error {
	if e := s.stripVisibleIn(ctx, id); e != nil {
		return e
	}
	if _, e := s.db.ExecContext(ctx, `UPDATE http_collections SET project_id='' WHERE project_id=?`, id); e != nil {
		return e
	}
	if _, e := s.db.ExecContext(ctx, `UPDATE http_folders SET project_id='' WHERE project_id=?`, id); e != nil {
		return e
	}
	r, e := s.db.ExecContext(ctx, `DELETE FROM projects WHERE id=?`, id)
	return affected(r, e)
}

func (s *Store) stripVisibleIn(ctx context.Context, workspaceID string) error {
	stacks, err := s.Stacks(ctx)
	if err != nil {
		return err
	}
	for i := range stacks {
		next := domain.NormalizeVisibleIn(stacks[i].ProjectID, stacks[i].VisibleIn)
		filtered := next[:0]
		for _, id := range next {
			if id != workspaceID {
				filtered = append(filtered, id)
			}
		}
		if len(filtered) != len(stacks[i].VisibleIn) {
			stacks[i].VisibleIn = filtered
			if e := s.SaveStack(ctx, &stacks[i]); e != nil {
				return e
			}
		}
	}
	commands, err := s.Commands(ctx)
	if err != nil {
		return err
	}
	for i := range commands {
		next := domain.NormalizeVisibleIn(commands[i].ProjectID, commands[i].VisibleIn)
		filtered := next[:0]
		for _, id := range next {
			if id != workspaceID {
				filtered = append(filtered, id)
			}
		}
		if len(filtered) != len(commands[i].VisibleIn) {
			commands[i].VisibleIn = filtered
			if e := s.SaveCommand(ctx, &commands[i]); e != nil {
				return e
			}
		}
	}
	checks, err := s.Checks(ctx, nil, nil)
	if err != nil {
		return err
	}
	for i := range checks {
		next := domain.NormalizeVisibleIn("", checks[i].VisibleIn)
		filtered := next[:0]
		for _, id := range next {
			if id != workspaceID {
				filtered = append(filtered, id)
			}
		}
		if len(filtered) != len(checks[i].VisibleIn) {
			checks[i].VisibleIn = filtered
			if e := s.SaveCheck(ctx, &checks[i]); e != nil {
				return e
			}
		}
	}
	return nil
}

func (s *Store) SaveCollection(ctx context.Context, v *domain.Collection) error {
	_, e := s.db.ExecContext(ctx, `INSERT INTO collections(id,project_id,name,parent_id,sort_order,created_at,updated_at) VALUES(?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET project_id=excluded.project_id,name=excluded.name,parent_id=excluded.parent_id,sort_order=excluded.sort_order,updated_at=excluded.updated_at`, v.ID, v.ProjectID, v.Name, v.ParentID, v.SortOrder, ts(v.CreatedAt), ts(v.UpdatedAt))
	return e
}
func scanCollection(row scanner) (domain.Collection, error) {
	var v domain.Collection
	var c, u string
	e := row.Scan(&v.ID, &v.ProjectID, &v.Name, &v.ParentID, &v.SortOrder, &c, &u)
	if errors.Is(e, sql.ErrNoRows) {
		return v, ErrNotFound
	}
	if e != nil {
		return v, e
	}
	v.CreatedAt = parseTime(c)
	v.UpdatedAt = parseTime(u)
	return v, nil
}

const collectionCols = `id,project_id,name,parent_id,sort_order,created_at,updated_at`

func (s *Store) Collection(ctx context.Context, id string) (domain.Collection, error) {
	return scanCollection(s.db.QueryRowContext(ctx, `SELECT `+collectionCols+` FROM collections WHERE id=?`, id))
}
func (s *Store) Collections(ctx context.Context, projectID *string) ([]domain.Collection, error) {
	query := `SELECT ` + collectionCols + ` FROM collections`
	var args []any
	if projectID != nil {
		query += ` WHERE project_id=?`
		args = append(args, *projectID)
	}
	query += ` ORDER BY sort_order,name,id`
	rows, e := s.db.QueryContext(ctx, query, args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []domain.Collection{}
	for rows.Next() {
		v, e := scanCollection(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func (s *Store) DeleteCollection(ctx context.Context, id string) error {
	var refs int
	if e := s.db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM collections WHERE parent_id=?)+(SELECT count(*) FROM commands WHERE collection_id=?)+(SELECT count(*) FROM stacks WHERE collection_id=?)`, id, id, id).Scan(&refs); e != nil {
		return e
	}
	if refs > 0 {
		return fmt.Errorf("%w: collection is referenced by %d catalog entries", ErrConflict, refs)
	}
	r, e := s.db.ExecContext(ctx, `DELETE FROM collections WHERE id=?`, id)
	return affected(r, e)
}

func (s *Store) SaveCommand(ctx context.Context, c *domain.CommandDefinition) error {
	if c.Fingerprint == "" {
		c.Fingerprint = domain.CommandFingerprint(*c)
	}
	c.VisibleIn = domain.NormalizeVisibleIn(c.ProjectID, c.VisibleIn)
	_, e := s.db.ExecContext(ctx, `INSERT INTO commands(`+commandCols+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET project_id=excluded.project_id,collection_id=excluded.collection_id,name=excluded.name,description=excluded.description,command=excluded.command,cwd=excluded.cwd,shell=excluded.shell,kind=excluded.kind,concurrency_policy=excluded.concurrency_policy,env=excluded.env,expected_ports=excluded.expected_ports,tags=excluded.tags,favorite=excluded.favorite,created_by=excluded.created_by,created_from_run_id=excluded.created_from_run_id,discovery_source=excluded.discovery_source,fingerprint=excluded.fingerprint,stable_key=excluded.stable_key,lifecycle_mode=excluded.lifecycle_mode,stop_command=excluded.stop_command,restart_command=excluded.restart_command,parameters=excluded.parameters,visible_in=excluded.visible_in,driver=excluded.driver,docker=excluded.docker,package_env=excluded.package_env,worktree=excluded.worktree,updated_at=excluded.updated_at`, c.ID, c.ProjectID, c.CollectionID, c.Name, c.Description, c.Command, c.Cwd, c.Shell, c.Kind, c.ConcurrencyPolicy, js(c.Env), js(c.ExpectedPorts), js(c.Tags), c.Favorite, c.CreatedBy, c.CreatedFromRunID, c.DiscoverySource, c.Fingerprint, c.StableKey, c.LifecycleMode, c.StopCommand, c.RestartCommand, js(c.Parameters), js(c.VisibleIn), ts(c.CreatedAt), ts(c.UpdatedAt), c.Driver, dockerJSON(c.Docker), js(nonNilList(c.PackageEnv)), jsonOrEmpty(c.Worktree))
	if e != nil && strings.Contains(strings.ToLower(e.Error()), "unique constraint") {
		return fmt.Errorf("%w: equivalent command or stable key already exists", ErrConflict)
	}
	return e
}
func scanCommand(row scanner) (domain.CommandDefinition, error) {
	var c domain.CommandDefinition
	var env, ports, tags, parameters, visible, created, updated, docker, packageEnv, worktree string
	var fav int
	err := row.Scan(&c.ID, &c.ProjectID, &c.CollectionID, &c.Name, &c.Description, &c.Command, &c.Cwd, &c.Shell, &c.Kind, &c.ConcurrencyPolicy, &env, &ports, &tags, &fav, &c.CreatedBy, &c.CreatedFromRunID, &c.DiscoverySource, &c.Fingerprint, &c.StableKey, &c.LifecycleMode, &c.StopCommand, &c.RestartCommand, &parameters, &visible, &created, &updated, &c.Driver, &docker, &packageEnv, &worktree)
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNotFound
	}
	if err != nil {
		return c, err
	}
	c.Favorite = fav != 0
	c.CreatedAt = parseTime(created)
	c.UpdatedAt = parseTime(updated)
	_ = json.Unmarshal([]byte(env), &c.Env)
	_ = json.Unmarshal([]byte(ports), &c.ExpectedPorts)
	_ = json.Unmarshal([]byte(tags), &c.Tags)
	_ = json.Unmarshal([]byte(parameters), &c.Parameters)
	c.VisibleIn = domain.NormalizeVisibleIn(c.ProjectID, decodeStringSlice(visible))
	c.Docker = decodeDockerSpec(docker)
	c.Worktree = decodeJSONPtr[domain.WorktreeSpec](worktree)
	_ = json.Unmarshal([]byte(packageEnv), &c.PackageEnv)
	if len(c.PackageEnv) == 0 {
		c.PackageEnv = nil // boş liste ile nil katalog karşılaştırmasında fark sayılmasın
	}
	return c, nil
}

// dockerJSON docker bloğunu saklanacak metne çevirir; nil blok boş metindir.
func dockerJSON(spec *domain.DockerSpec) string {
	if spec == nil {
		return ""
	}
	return js(spec)
}

func decodeDockerSpec(raw string) *domain.DockerSpec {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "null" {
		return nil
	}
	var spec domain.DockerSpec
	if json.Unmarshal([]byte(raw), &spec) != nil {
		return nil
	}
	return &spec
}

// jsonOrEmpty isteğe bağlı bir bloğu saklanacak metne çevirir; nil blok boş metindir.
func jsonOrEmpty[T any](v *T) string {
	if v == nil {
		return ""
	}
	return js(v)
}

func decodeJSONPtr[T any](raw string) *T {
	if raw == "" {
		return nil
	}
	var v T
	if json.Unmarshal([]byte(raw), &v) != nil {
		return nil
	}
	return &v
}

const commandCols = `id,project_id,collection_id,name,description,command,cwd,shell,kind,concurrency_policy,env,expected_ports,tags,favorite,created_by,created_from_run_id,discovery_source,fingerprint,stable_key,lifecycle_mode,stop_command,restart_command,parameters,visible_in,created_at,updated_at,driver,docker,package_env,worktree`

func (s *Store) Command(ctx context.Context, id string) (domain.CommandDefinition, error) {
	return scanCommand(s.db.QueryRowContext(ctx, `SELECT `+commandCols+` FROM commands WHERE id=?`, id))
}
func (s *Store) Commands(ctx context.Context) ([]domain.CommandDefinition, error) {
	return s.CommandsFiltered(ctx, nil, nil)
}
func (s *Store) CommandsFiltered(ctx context.Context, projectID, collectionID *string) ([]domain.CommandDefinition, error) {
	query := `SELECT ` + commandCols + ` FROM commands`
	var where []string
	var args []any
	if projectID != nil {
		where = append(where, "project_id=?")
		args = append(args, *projectID)
	}
	if collectionID != nil {
		where = append(where, "collection_id=?")
		args = append(args, *collectionID)
	}
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += ` ORDER BY favorite DESC,name`
	rows, e := s.db.QueryContext(ctx, query, args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := make([]domain.CommandDefinition, 0)
	for rows.Next() {
		c, e := scanCommand(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
func (s *Store) CommandByFingerprint(ctx context.Context, fingerprint string) (domain.CommandDefinition, error) {
	return scanCommand(s.db.QueryRowContext(ctx, `SELECT `+commandCols+` FROM commands WHERE fingerprint=?`, fingerprint))
}
func (s *Store) FindEquivalentCommand(ctx context.Context, c domain.CommandDefinition) (domain.CommandDefinition, error) {
	fingerprint := domain.CommandFingerprint(c)
	found, e := s.CommandByFingerprint(ctx, fingerprint)
	if e == nil {
		return found, nil
	}
	if !errors.Is(e, ErrNotFound) {
		return found, e
	}
	project := c.ProjectID
	commands, e := s.CommandsFiltered(ctx, &project, nil)
	if e != nil {
		return found, e
	}
	for _, candidate := range commands {
		if domain.CommandFingerprint(candidate) == fingerprint {
			return candidate, nil
		}
	}
	return found, ErrNotFound
}
func (s *Store) CommandByStableKey(ctx context.Context, projectID, key string) (domain.CommandDefinition, error) {
	return scanCommand(s.db.QueryRowContext(ctx, `SELECT `+commandCols+` FROM commands WHERE project_id=? AND stable_key=?`, projectID, key))
}
func (s *Store) DeleteCommand(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var checkName string
	err = tx.QueryRowContext(ctx, `SELECT name FROM checks WHERE (owner_type='command' AND owner_id=?) OR command_id=? LIMIT 1`, id, id).Scan(&checkName)
	if err == nil {
		return fmt.Errorf("%w: launcher is used by check %q", ErrConflict, checkName)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT name,members FROM stacks`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var name, raw string
		if err = rows.Scan(&name, &raw); err != nil {
			rows.Close()
			return err
		}
		var members []domain.StackMember
		if err = json.Unmarshal([]byte(raw), &members); err != nil {
			rows.Close()
			return err
		}
		for _, member := range members {
			if member.CommandID == id {
				rows.Close()
				return fmt.Errorf("%w: launcher is used by stack %q", ErrConflict, name)
			}
		}
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err = rows.Close(); err != nil {
		return err
	}
	r, err := tx.ExecContext(ctx, `DELETE FROM commands WHERE id=?`, id)
	if err = affected(r, err); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) SaveStack(ctx context.Context, v *domain.Stack) error {
	envName := strings.TrimSpace(v.Environment)
	if envName == "" {
		envName = domain.DefaultEnvironmentName
	}
	v.VisibleIn = domain.NormalizeVisibleIn(v.ProjectID, v.VisibleIn)
	_, e := s.db.ExecContext(ctx, `INSERT INTO stacks(`+stackCols+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET project_id=excluded.project_id,collection_id=excluded.collection_id,stable_key=excluded.stable_key,name=excluded.name,description=excluded.description,start_strategy=excluded.start_strategy,failure_policy=excluded.failure_policy,favorite=excluded.favorite,members=excluded.members,depends_on_stacks=excluded.depends_on_stacks,environment=excluded.environment,env=excluded.env,visible_in=excluded.visible_in,updated_at=excluded.updated_at`, v.ID, v.ProjectID, v.CollectionID, v.StableKey, v.Name, v.Description, v.StartStrategy, v.FailurePolicy, v.Favorite, js(v.Members), js(v.DependsOnStacks), envName, js(v.Env), js(v.VisibleIn), ts(v.CreatedAt), ts(v.UpdatedAt))
	if e != nil && strings.Contains(strings.ToLower(e.Error()), "unique constraint") {
		return fmt.Errorf("%w: stack stable key already exists", ErrConflict)
	}
	return e
}
func scanStack(row scanner) (domain.Stack, error) {
	var v domain.Stack
	var members, prereqs, envJSON, visible, c, u string
	var fav int
	e := row.Scan(&v.ID, &v.ProjectID, &v.CollectionID, &v.StableKey, &v.Name, &v.Description, &v.StartStrategy, &v.FailurePolicy, &fav, &members, &prereqs, &v.Environment, &envJSON, &visible, &c, &u)
	if errors.Is(e, sql.ErrNoRows) {
		return v, ErrNotFound
	}
	if e != nil {
		return v, e
	}
	v.Favorite = fav != 0
	v.CreatedAt = parseTime(c)
	v.UpdatedAt = parseTime(u)
	_ = json.Unmarshal([]byte(members), &v.Members)
	_ = json.Unmarshal([]byte(prereqs), &v.DependsOnStacks)
	_ = json.Unmarshal([]byte(envJSON), &v.Env)
	v.VisibleIn = domain.NormalizeVisibleIn(v.ProjectID, decodeStringSlice(visible))
	if strings.TrimSpace(v.Environment) == "" {
		v.Environment = domain.DefaultEnvironmentName
	}
	v.ResolvedEnvironment = domain.StackResolvedEnvironment(v.Environment, v.Members)
	return v, nil
}

const stackCols = `id,project_id,collection_id,stable_key,name,description,start_strategy,failure_policy,favorite,members,depends_on_stacks,environment,env,visible_in,created_at,updated_at`

func (s *Store) EnvironmentLibrary(ctx context.Context) (domain.EnvironmentLibrary, error) {
	var names, keys, values, secretKeys string
	err := s.db.QueryRowContext(ctx, `SELECT names,keys,value_json,secret_keys FROM environment_library WHERE id=?`, domain.WorkspaceLibraryID).Scan(&names, &keys, &values, &secretKeys)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.EnvironmentLibrary{Names: append([]string{}, domain.SeededEnvironmentNames...)}, nil
	}
	if err != nil {
		return domain.EnvironmentLibrary{}, err
	}
	var lib domain.EnvironmentLibrary
	_ = json.Unmarshal([]byte(names), &lib.Names)
	_ = json.Unmarshal([]byte(keys), &lib.Keys)
	_ = json.Unmarshal([]byte(values), &lib.Values)
	_ = json.Unmarshal([]byte(secretKeys), &lib.SecretKeys)
	return lib, nil
}

func (s *Store) SaveEnvironmentLibrary(ctx context.Context, lib domain.EnvironmentLibrary) error {
	normalized, err := domain.NormalizeEnvironmentLibrary(lib)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO environment_library(id,names,keys,value_json,secret_keys) VALUES(?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET names=excluded.names,keys=excluded.keys,value_json=excluded.value_json,secret_keys=excluded.secret_keys`, domain.WorkspaceLibraryID, js(normalized.Names), js(normalized.Keys), js(normalized.Values), js(normalized.SecretKeys))
	return err
}

func (s *Store) Stack(ctx context.Context, id string) (domain.Stack, error) {
	return scanStack(s.db.QueryRowContext(ctx, `SELECT `+stackCols+` FROM stacks WHERE id=?`, id))
}
func (s *Store) Stacks(ctx context.Context) ([]domain.Stack, error) {
	return s.StacksFiltered(ctx, nil, nil)
}
func (s *Store) StacksFiltered(ctx context.Context, projectID, collectionID *string) ([]domain.Stack, error) {
	query := `SELECT ` + stackCols + ` FROM stacks`
	var where []string
	var args []any
	if projectID != nil {
		where = append(where, "project_id=?")
		args = append(args, *projectID)
	}
	if collectionID != nil {
		where = append(where, "collection_id=?")
		args = append(args, *collectionID)
	}
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += ` ORDER BY favorite DESC,name`
	rows, e := s.db.QueryContext(ctx, query, args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := make([]domain.Stack, 0)
	for rows.Next() {
		v, e := scanStack(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func (s *Store) StackByStableKey(ctx context.Context, projectID, key string) (domain.Stack, error) {
	return scanStack(s.db.QueryRowContext(ctx, `SELECT `+stackCols+` FROM stacks WHERE project_id=? AND stable_key=?`, projectID, key))
}
func (s *Store) DeleteStack(ctx context.Context, id string) error {
	var refs int
	if e := s.db.QueryRowContext(ctx, `SELECT count(*) FROM checks WHERE owner_type='stack' AND owner_id=?`, id).Scan(&refs); e != nil {
		return e
	}
	if refs > 0 {
		return fmt.Errorf("%w: stack has %d attached checks", ErrConflict, refs)
	}
	if _, e := s.db.ExecContext(ctx, `UPDATE http_collections SET stack_id='' WHERE stack_id=?`, id); e != nil {
		return e
	}
	r, e := s.db.ExecContext(ctx, `DELETE FROM stacks WHERE id=?`, id)
	return affected(r, e)
}

const checkCols = `id,owner_type,owner_id,name,description,kind,command_id,http_method,http_url,http_scope,http_headers,http_body,expected_status,body_contains,http_request_id,assertions,timeout_ms,trigger,tags,created_by,visible_in,created_at,updated_at`

func (s *Store) SaveCheck(ctx context.Context, v *domain.CheckDefinition) error {
	v.VisibleIn = domain.NormalizeVisibleIn("", v.VisibleIn)
	_, err := s.db.ExecContext(ctx, `INSERT INTO checks(`+checkCols+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(id) DO UPDATE SET owner_type=excluded.owner_type,owner_id=excluded.owner_id,name=excluded.name,
description=excluded.description,kind=excluded.kind,command_id=excluded.command_id,http_method=excluded.http_method,
http_url=excluded.http_url,http_scope=excluded.http_scope,http_headers=excluded.http_headers,http_body=excluded.http_body,expected_status=excluded.expected_status,
body_contains=excluded.body_contains,http_request_id=excluded.http_request_id,assertions=excluded.assertions,timeout_ms=excluded.timeout_ms,trigger=excluded.trigger,tags=excluded.tags,
created_by=excluded.created_by,visible_in=excluded.visible_in,updated_at=excluded.updated_at`, v.ID, v.OwnerType, v.OwnerID, v.Name, v.Description,
		v.Kind, v.CommandID, v.HTTPMethod, v.HTTPURL, v.HTTPScope, js(v.HTTPHeaders), v.HTTPBody, js(v.ExpectedStatus), v.BodyContains, v.HTTPRequestID, js(v.Assertions),
		v.TimeoutMS, v.Trigger, js(v.Tags), v.CreatedBy, js(v.VisibleIn), ts(v.CreatedAt), ts(v.UpdatedAt))
	return err
}

func scanCheck(row scanner) (domain.CheckDefinition, error) {
	var v domain.CheckDefinition
	var headers, statuses, assertions, tags, visible, created, updated string
	err := row.Scan(&v.ID, &v.OwnerType, &v.OwnerID, &v.Name, &v.Description, &v.Kind, &v.CommandID,
		&v.HTTPMethod, &v.HTTPURL, &v.HTTPScope, &headers, &v.HTTPBody, &statuses, &v.BodyContains, &v.HTTPRequestID, &assertions, &v.TimeoutMS,
		&v.Trigger, &tags, &v.CreatedBy, &visible, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return v, ErrNotFound
	}
	if err != nil {
		return v, err
	}
	v.CreatedAt = parseTime(created)
	v.UpdatedAt = parseTime(updated)
	_ = json.Unmarshal([]byte(headers), &v.HTTPHeaders)
	_ = json.Unmarshal([]byte(statuses), &v.ExpectedStatus)
	_ = json.Unmarshal([]byte(assertions), &v.Assertions)
	_ = json.Unmarshal([]byte(tags), &v.Tags)
	v.VisibleIn = domain.NormalizeVisibleIn("", decodeStringSlice(visible))
	return v, nil
}

func (s *Store) Check(ctx context.Context, id string) (domain.CheckDefinition, error) {
	return scanCheck(s.db.QueryRowContext(ctx, `SELECT `+checkCols+` FROM checks WHERE id=?`, id))
}

func (s *Store) Checks(ctx context.Context, ownerType, ownerID *string) ([]domain.CheckDefinition, error) {
	query := `SELECT ` + checkCols + ` FROM checks`
	where := make([]string, 0, 2)
	args := make([]any, 0, 2)
	if ownerType != nil {
		where = append(where, `owner_type=?`)
		args = append(args, *ownerType)
	}
	if ownerID != nil {
		where = append(where, `owner_id=?`)
		args = append(args, *ownerID)
	}
	if len(where) > 0 {
		query += ` WHERE ` + strings.Join(where, ` AND `)
	}
	query += ` ORDER BY name,id`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.CheckDefinition, 0)
	for rows.Next() {
		v, scanErr := scanCheck(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) DeleteCheck(ctx context.Context, id string) error {
	var active int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM runs WHERE check_definition_id=? AND status IN ('starting','running','stopping')`, id).Scan(&active); err != nil {
		return err
	}
	if active > 0 {
		return fmt.Errorf("%w: check has %d active Runs", ErrConflict, active)
	}
	r, err := s.db.ExecContext(ctx, `DELETE FROM checks WHERE id=?`, id)
	return affected(r, err)
}

const httpCollectionCols = `id,name,description,stack_id,project_id,environment,sort_order,created_at,updated_at,folder_id`
const httpRequestCols = `id,collection_id,name,method,url,headers,body,body_templates,active_body_id,timeout_ms,sort_order,last_result,created_at,updated_at,pre_script,post_script,package_env`

func (s *Store) SaveHTTPCollection(ctx context.Context, v *domain.HTTPCollection) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO http_collections(`+httpCollectionCols+`) VALUES(?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(id) DO UPDATE SET name=excluded.name,description=excluded.description,stack_id=excluded.stack_id,
project_id=excluded.project_id,environment=excluded.environment,sort_order=excluded.sort_order,updated_at=excluded.updated_at,
folder_id=excluded.folder_id`,
		v.ID, v.Name, v.Description, v.StackID, v.ProjectID, v.Environment, v.SortOrder, ts(v.CreatedAt), ts(v.UpdatedAt), v.FolderID)
	return err
}

func scanHTTPCollection(row scanner) (domain.HTTPCollection, error) {
	var v domain.HTTPCollection
	var created, updated string
	err := row.Scan(&v.ID, &v.Name, &v.Description, &v.StackID, &v.ProjectID, &v.Environment, &v.SortOrder, &created, &updated, &v.FolderID)
	if errors.Is(err, sql.ErrNoRows) {
		return v, ErrNotFound
	}
	if err != nil {
		return v, err
	}
	v.CreatedAt = parseTime(created)
	v.UpdatedAt = parseTime(updated)
	return v, nil
}

func (s *Store) HTTPCollection(ctx context.Context, id string) (domain.HTTPCollection, error) {
	v, err := scanHTTPCollection(s.db.QueryRowContext(ctx, `SELECT `+httpCollectionCols+` FROM http_collections WHERE id=?`, id))
	if err != nil {
		return v, err
	}
	requests, err := s.HTTPRequests(ctx, v.ID)
	if err != nil {
		return v, err
	}
	v.Requests = requests
	return v, nil
}

func (s *Store) HTTPCollections(ctx context.Context) ([]domain.HTTPCollection, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+httpCollectionCols+` FROM http_collections ORDER BY sort_order,name,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.HTTPCollection, 0)
	for rows.Next() {
		v, scanErr := scanHTTPCollection(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, v)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	requests, err := s.HTTPRequests(ctx, "")
	if err != nil {
		return nil, err
	}
	byCollection := map[string][]domain.HTTPRequest{}
	for _, request := range requests {
		byCollection[request.CollectionID] = append(byCollection[request.CollectionID], request)
	}
	for i := range out {
		list := byCollection[out[i].ID]
		if list == nil {
			list = []domain.HTTPRequest{}
		}
		out[i].Requests = list
	}
	return out, nil
}

func (s *Store) DeleteHTTPCollection(ctx context.Context, id string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM http_requests WHERE collection_id=?`, id); err != nil {
		return err
	}
	r, err := s.db.ExecContext(ctx, `DELETE FROM http_collections WHERE id=?`, id)
	return affected(r, err)
}

func (s *Store) SaveHTTPFolder(ctx context.Context, v *domain.HTTPFolder) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO http_folders(id,name,project_id,parent_id,sort_order,created_at,updated_at) VALUES(?,?,?,?,?,?,?)
ON CONFLICT(id) DO UPDATE SET name=excluded.name,project_id=excluded.project_id,parent_id=excluded.parent_id,sort_order=excluded.sort_order,updated_at=excluded.updated_at`,
		v.ID, v.Name, v.ProjectID, v.ParentID, v.SortOrder, ts(v.CreatedAt), ts(v.UpdatedAt))
	return err
}

func (s *Store) HTTPFolders(ctx context.Context) ([]domain.HTTPFolder, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,name,project_id,parent_id,sort_order,created_at,updated_at FROM http_folders ORDER BY sort_order,name,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.HTTPFolder, 0)
	for rows.Next() {
		var v domain.HTTPFolder
		var created, updated string
		if err = rows.Scan(&v.ID, &v.Name, &v.ProjectID, &v.ParentID, &v.SortOrder, &created, &updated); err != nil {
			return nil, err
		}
		v.CreatedAt = parseTime(created)
		v.UpdatedAt = parseTime(updated)
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) HTTPFolder(ctx context.Context, id string) (domain.HTTPFolder, error) {
	var v domain.HTTPFolder
	var created, updated string
	err := s.db.QueryRowContext(ctx, `SELECT id,name,project_id,parent_id,sort_order,created_at,updated_at FROM http_folders WHERE id=?`, id).Scan(&v.ID, &v.Name, &v.ProjectID, &v.ParentID, &v.SortOrder, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return v, ErrNotFound
	}
	if err != nil {
		return v, err
	}
	v.CreatedAt = parseTime(created)
	v.UpdatedAt = parseTime(updated)
	return v, nil
}

func (s *Store) DeleteHTTPFolder(ctx context.Context, id string) error {
	folder, err := s.HTTPFolder(ctx, id)
	if err != nil {
		return err
	}
	if _, err = s.db.ExecContext(ctx, `UPDATE http_folders SET parent_id=? WHERE parent_id=?`, folder.ParentID, id); err != nil {
		return err
	}
	if _, err = s.db.ExecContext(ctx, `UPDATE http_collections SET folder_id='' WHERE folder_id=?`, id); err != nil {
		return err
	}
	r, err := s.db.ExecContext(ctx, `DELETE FROM http_folders WHERE id=?`, id)
	return affected(r, err)
}

func (s *Store) SaveHTTPRequest(ctx context.Context, v *domain.HTTPRequest) error {
	last := ""
	if v.LastResult != nil {
		last = js(v.LastResult)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO http_requests(`+httpRequestCols+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(id) DO UPDATE SET collection_id=excluded.collection_id,name=excluded.name,method=excluded.method,url=excluded.url,
headers=excluded.headers,body=excluded.body,body_templates=excluded.body_templates,active_body_id=excluded.active_body_id,
timeout_ms=excluded.timeout_ms,sort_order=excluded.sort_order,last_result=excluded.last_result,updated_at=excluded.updated_at,
pre_script=excluded.pre_script,post_script=excluded.post_script,package_env=excluded.package_env`,
		v.ID, v.CollectionID, v.Name, v.Method, v.URL, js(v.Headers), v.Body, js(v.BodyTemplates), v.ActiveBodyID, v.TimeoutMS, v.SortOrder, last, ts(v.CreatedAt), ts(v.UpdatedAt), v.PreScript, v.PostScript, js(nonNilList(v.PackageEnv)))
	return err
}

func scanHTTPRequest(row scanner) (domain.HTTPRequest, error) {
	var v domain.HTTPRequest
	var headers, templates, last, created, updated, packageEnv string
	err := row.Scan(&v.ID, &v.CollectionID, &v.Name, &v.Method, &v.URL, &headers, &v.Body, &templates, &v.ActiveBodyID, &v.TimeoutMS, &v.SortOrder, &last, &created, &updated, &v.PreScript, &v.PostScript, &packageEnv)
	if errors.Is(err, sql.ErrNoRows) {
		return v, ErrNotFound
	}
	if err != nil {
		return v, err
	}
	v.CreatedAt = parseTime(created)
	v.UpdatedAt = parseTime(updated)
	_ = json.Unmarshal([]byte(headers), &v.Headers)
	_ = json.Unmarshal([]byte(templates), &v.BodyTemplates)
	_ = json.Unmarshal([]byte(packageEnv), &v.PackageEnv)
	if len(v.PackageEnv) == 0 {
		v.PackageEnv = nil
	}
	v.Body, v.BodyTemplates, v.ActiveBodyID = domain.NormalizeHTTPBodyTemplates(v.Body, v.BodyTemplates, v.ActiveBodyID)
	if strings.TrimSpace(last) != "" && last != "null" {
		var result domain.HTTPResult
		if json.Unmarshal([]byte(last), &result) == nil {
			v.LastResult = &result
		}
	}
	return v, nil
}

func (s *Store) HTTPRequest(ctx context.Context, id string) (domain.HTTPRequest, error) {
	return scanHTTPRequest(s.db.QueryRowContext(ctx, `SELECT `+httpRequestCols+` FROM http_requests WHERE id=?`, id))
}

func (s *Store) HTTPRequests(ctx context.Context, collectionID string) ([]domain.HTTPRequest, error) {
	query := `SELECT ` + httpRequestCols + ` FROM http_requests`
	args := []any{}
	if collectionID != "" {
		query += ` WHERE collection_id=?`
		args = append(args, collectionID)
	}
	query += ` ORDER BY sort_order,name,id`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.HTTPRequest, 0)
	for rows.Next() {
		v, scanErr := scanHTTPRequest(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) DeleteHTTPRequest(ctx context.Context, id string) error {
	r, err := s.db.ExecContext(ctx, `DELETE FROM http_requests WHERE id=?`, id)
	return affected(r, err)
}

func affected(r sql.Result, e error) error {
	if e != nil {
		return e
	}
	n, e := r.RowsAffected()
	if e == nil && n == 0 {
		return ErrNotFound
	}
	return e
}

func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }
func (s *Store) String() string                 { return fmt.Sprintf("Store(%p)", s) }
