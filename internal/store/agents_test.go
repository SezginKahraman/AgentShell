package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

func agentStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "agents.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestAgentSessionUpsertKeepsTitle(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	if err := s.UpsertAgentSession(ctx, &domain.AgentSession{ID: "s1", Client: "claude", Title: "AgentShell", TitleSource: "manual", State: domain.AgentWorking, StartedAt: now, LastEventAt: now, StateSince: now}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertAgentSession(ctx, &domain.AgentSession{ID: "s1", Client: "claude", State: "idle", StartedAt: now, LastEventAt: now.Add(time.Minute), StateSince: now.Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	got, err := s.AgentSession(ctx, "s1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "AgentShell" || got.State != "idle" {
		t.Fatalf("title=%q state=%q", got.Title, got.State)
	}
	if _, err = s.AgentSession(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing session: %v", err)
	}
}

func TestAgentSessionReposAndSubagents(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	if err := s.UpsertAgentSession(ctx, &domain.AgentSession{ID: "s1", Client: "claude", State: domain.AgentWorking, StartedAt: now, LastEventAt: now, StateSince: now}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertAgentSessionRepo(ctx, "s1", domain.AgentSessionRepo{RepoRoot: "/a", Branch: "master", LastSeenAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertAgentSessionRepo(ctx, "s1", domain.AgentSessionRepo{RepoRoot: "/b", Branch: "feature/x", Worktree: true, LastSeenAt: now.Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	// Aynı anahtar yeniden yazılınca satır çoğalmaz, alanlar güncellenir.
	if err := s.UpsertAgentSessionRepo(ctx, "s1", domain.AgentSessionRepo{RepoRoot: "/a", Branch: "feature/y", LastSeenAt: now.Add(2 * time.Minute)}); err != nil {
		t.Fatal(err)
	}
	stopped := now.Add(5 * time.Minute)
	if err := s.UpsertAgentSubagent(ctx, "s1", domain.AgentSubagent{AgentID: "a1", AgentType: "Explore", StartedAt: now, ToolCount: 1}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertAgentSubagent(ctx, "s1", domain.AgentSubagent{AgentID: "a1", AgentType: "Explore", StartedAt: now, StoppedAt: &stopped, ToolCount: 4}); err != nil {
		t.Fatal(err)
	}
	got, err := s.AgentSession(ctx, "s1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Repos) != 2 || got.Repos[0].RepoRoot != "/a" || got.Repos[0].Branch != "feature/y" || got.Repos[1].RepoRoot != "/b" || !got.Repos[1].Worktree {
		t.Fatalf("repos = %+v", got.Repos)
	}
	if len(got.Subagents) != 1 || got.Subagents[0].ToolCount != 4 || got.Subagents[0].StoppedAt == nil || !got.Subagents[0].StoppedAt.Equal(stopped) {
		t.Fatalf("subagents = %+v", got.Subagents)
	}
}

func TestAgentSessionsListFiltersEndedAndOrders(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	ended := now.Add(-time.Hour)
	sessions := []domain.AgentSession{
		{ID: "old", State: domain.AgentYourTurn, StartedAt: now, LastEventAt: now.Add(-2 * time.Hour), StateSince: now},
		{ID: "new", State: domain.AgentWorking, StartedAt: now, LastEventAt: now, StateSince: now},
		{ID: "done", State: domain.AgentEnded, EndedAt: &ended, EndReason: "exit", StartedAt: now, LastEventAt: now.Add(-time.Hour), StateSince: now},
	}
	for i := range sessions {
		if err := s.UpsertAgentSession(ctx, &sessions[i]); err != nil {
			t.Fatal(err)
		}
		if err := s.SetAgentTracking(ctx, sessions[i].ID, true, now); err != nil {
			t.Fatal(err)
		}
	}
	active, err := s.AgentSessions(ctx, AgentSessionFilter{})
	if err != nil || len(active) != 2 || active[0].ID != "new" || active[1].ID != "old" {
		t.Fatalf("active = %+v, err=%v", active, err)
	}
	all, err := s.AgentSessions(ctx, AgentSessionFilter{IncludeEnded: true})
	if err != nil || len(all) != 3 || all[1].ID != "done" || all[1].EndedAt == nil {
		t.Fatalf("all = %+v, err=%v", all, err)
	}
	limited, err := s.AgentSessions(ctx, AgentSessionFilter{IncludeEnded: true, Limit: 1})
	if err != nil || len(limited) != 1 {
		t.Fatalf("limited = %+v, err=%v", limited, err)
	}
}

func agentEvents(n int, base time.Time) []domain.AgentEvent {
	out := make([]domain.AgentEvent, n)
	for i := range out {
		out[i] = domain.AgentEvent{
			ID: fmt.Sprintf("e%02d", i+1), SessionID: "s1", At: base.Add(time.Duration(i) * time.Minute),
			HookEvent: "PostToolUse", ToolName: "Bash", OK: true, DurationMS: int64(i), Kind: domain.EventKindActivity,
			Summary: fmt.Sprintf("olay %d", i+1), Refs: map[string]any{"n": float64(i + 1)}, WorkItem: "HOT-1",
		}
	}
	return out
}

func TestAgentEventsPagination(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	base := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	if err := s.InsertAgentEvents(ctx, agentEvents(5, base)); err != nil {
		t.Fatal(err)
	}
	first, cursor, err := s.AgentEvents(ctx, "s1", "", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 2 || first[0].ID != "e05" || first[1].ID != "e04" || cursor != "e04" {
		t.Fatalf("first = %+v cursor=%q", first, cursor)
	}
	if first[0].Refs["n"] != float64(5) || !first[0].OK || first[0].WorkItem != "HOT-1" {
		t.Fatalf("alanlar tam gelmedi: %+v", first[0])
	}
	second, cursor, err := s.AgentEvents(ctx, "s1", cursor, 2)
	if err != nil || len(second) != 2 || second[0].ID != "e03" || second[1].ID != "e02" || cursor != "e02" {
		t.Fatalf("second = %+v cursor=%q err=%v", second, cursor, err)
	}
	last, cursor, err := s.AgentEvents(ctx, "s1", cursor, 2)
	if err != nil || len(last) != 1 || last[0].ID != "e01" || cursor != "" {
		t.Fatalf("last = %+v cursor=%q err=%v", last, cursor, err)
	}
}

func TestLinkRunToAgentSession(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	run := domain.Run{ID: "r1", Label: "x", Command: "true", Cwd: "/", Kind: "task", Source: "test", Status: domain.RunStatus("running"), CreatedAt: time.Now().UTC()}
	if err := s.SaveRun(ctx, &run); err != nil {
		t.Fatal(err)
	}
	if err := s.LinkRunToAgentSession(ctx, "r1", "s1"); err != nil {
		t.Fatal(err)
	}
	got, err := s.Run(ctx, "r1")
	if err != nil || got.AgentSessionID != "s1" {
		t.Fatalf("run = %+v err=%v", got, err)
	}
	// Çalıştırıcı run'ı yeniden kaydedince bağ kaybolmamalı.
	if err = s.SaveRun(ctx, &run); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.Run(ctx, "r1"); got.AgentSessionID != "s1" {
		t.Fatalf("SaveRun bağı sildi: %q", got.AgentSessionID)
	}
	if err = s.LinkRunToAgentSession(ctx, "missing", "s1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing run: %v", err)
	}
}

func TestPruneAgentEvents(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	events := agentEvents(2, now)
	events[0].At = now.Add(-100 * 24 * time.Hour)
	events[1].At = now.Add(-24 * time.Hour)
	if err := s.InsertAgentEvents(ctx, events); err != nil {
		t.Fatal(err)
	}
	n, err := s.PruneAgentEvents(ctx, now.Add(-90*24*time.Hour))
	if err != nil || n != 1 {
		t.Fatalf("pruned %d err=%v", n, err)
	}
	left, _, err := s.AgentEvents(ctx, "s1", "", 10)
	if err != nil || len(left) != 1 || left[0].ID != "e02" {
		t.Fatalf("left = %+v err=%v", left, err)
	}
}

func TestAgentEventRetentionDays(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	if got := s.AgentEventRetentionDays(ctx); got != 90 {
		t.Fatalf("varsayılan %d", got)
	}
	cases := map[string]int{"30": 30, "1": 1, "3650": 3650, "0": 90, "3651": 90, "abc": 90, "-5": 90}
	for raw, want := range cases {
		if _, err := s.db.ExecContext(ctx, `INSERT INTO settings(key,value) VALUES('agent_event_retention_days',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, raw); err != nil {
			t.Fatal(err)
		}
		if got := s.AgentEventRetentionDays(ctx); got != want {
			t.Errorf("%q: %d, want %d", raw, got, want)
		}
	}
}

func TestAgentEventLookupIsScopedToTheSession(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	if err := s.InsertAgentEvents(ctx, agentEvents(1, time.Now())); err != nil {
		t.Fatal(err)
	}
	got, err := s.AgentEvent(ctx, "s1", "e01")
	if err != nil || got.Refs["n"] != float64(1) {
		t.Fatalf("got %+v err=%v", got, err)
	}
	if _, err = s.AgentEvent(ctx, "other", "e01"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("başka oturum: %v", err)
	}
	if _, err = s.AgentEvent(ctx, "s1", "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("olmayan olay: %v", err)
	}
}

func TestLinkRunToAgentSessionFirstStarterWins(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	run := domain.Run{ID: "r1", Label: "x", Command: "true", Cwd: "/", Kind: "task", Source: "test", Status: domain.RunStatus("running"), CreatedAt: time.Now().UTC()}
	if err := s.SaveRun(ctx, &run); err != nil {
		t.Fatal(err)
	}
	if err := s.LinkRunToAgentSession(ctx, "r1", "s1"); err != nil {
		t.Fatal(err)
	}
	// İkinci oturum ilk bağı ezemez; hata da değildir (run var, yalnız zaten bağlı).
	if err := s.LinkRunToAgentSession(ctx, "r1", "s2"); err != nil {
		t.Fatalf("zaten bağlı run hata vermemeli: %v", err)
	}
	if got, _ := s.Run(ctx, "r1"); got.AgentSessionID != "s1" {
		t.Fatalf("ilk bağ ezildi: %q", got.AgentSessionID)
	}
	// Aynı oturum yeniden bağlarsa değişiklik yok, hata yok.
	if err := s.LinkRunToAgentSession(ctx, "r1", "s1"); err != nil {
		t.Fatal(err)
	}
	if err := s.LinkRunToAgentSession(ctx, "missing", "s1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("olmayan run: %v", err)
	}
}

func TestAgentTrackingFlagsAndTheLegacyMigration(t *testing.T) {
	ctx := context.Background()
	// Takip öncesi şemayla yazılmış bir veritabanı: yeni sütunlar eklenir ve tracked_at'i boş eski satırlar bir kez takipten çıkarılır.
	path := filepath.Join(t.TempDir(), "old.db")
	raw, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = raw.Exec(`CREATE TABLE agent_sessions (
 id TEXT PRIMARY KEY, client TEXT NOT NULL DEFAULT '', title TEXT NOT NULL DEFAULT '', title_source TEXT NOT NULL DEFAULT '',
 cwd TEXT NOT NULL DEFAULT '', repo_root TEXT NOT NULL DEFAULT '', branch TEXT NOT NULL DEFAULT '', worktree INTEGER NOT NULL DEFAULT 0,
 model TEXT NOT NULL DEFAULT '', state TEXT NOT NULL DEFAULT '', state_since TEXT NOT NULL DEFAULT '', started_at TEXT NOT NULL DEFAULT '',
 last_event_at TEXT NOT NULL DEFAULT '', ended_at TEXT, end_reason TEXT NOT NULL DEFAULT '', transcript_path TEXT NOT NULL DEFAULT '', work_item TEXT NOT NULL DEFAULT '');
INSERT INTO agent_sessions(id,client,state,title) VALUES('old1','claude-code','working','Eski sohbet');`); err != nil {
		t.Fatal(err)
	}
	raw.Close()
	before := time.Now().UTC().Add(-time.Second)
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.AgentSession(ctx, "old1")
	if err != nil || got.Tracked || got.UntrackedAt == nil || got.UntrackedAt.Before(before) || got.TrackedAt != nil || got.Title != "Eski sohbet" {
		t.Fatalf("eski satır takipten çıkarılmalı, geçmişi (başlık) kalmalı: %+v %v", got, err)
	}
	if ids, _ := s.TrackedAgentSessionIDs(ctx); len(ids) != 0 {
		t.Fatalf("takipte oturum kalmamalı: %v", ids)
	}

	// Komutla takibe alınan satır (tracked_at dolu) korunur; geçişi bir daha çalıştırmak hiçbir şeyi değiştirmez.
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	if err = s.UpsertAgentSession(ctx, &domain.AgentSession{ID: "new1", Client: "claude-code", State: domain.AgentWorking, StartedAt: now, LastEventAt: now, StateSince: now}); err != nil {
		t.Fatal(err)
	}
	if err = s.SetAgentTracking(ctx, "new1", true, now); err != nil {
		t.Fatal(err)
	}
	// Bir sonraki açılışta tracked_at'i boş bir satır (ör. elle düzeltilmiş) yeniden dokunulmaz: geçiş yalnız bir kez çalışır.
	if _, err = s.db.ExecContext(ctx, `UPDATE agent_sessions SET tracked=1, untracked_at=NULL WHERE id='old1'`); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if err = s.migrate(); err != nil { // doğrudan ikinci çağrı da etkisiz
		t.Fatal(err)
	}
	ids, _ := s.TrackedAgentSessionIDs(ctx)
	if len(ids) != 2 || ids[0] != "new1" || ids[1] != "old1" {
		t.Fatalf("geçiş ikinci kez çalıştı: %v", ids)
	}
	if got, _ = s.AgentSession(ctx, "new1"); !got.Tracked || got.TrackedAt == nil || !got.TrackedAt.Equal(now) {
		t.Fatalf("komutla takibe alınan satır korunmalı: %+v", got)
	}

	// Takip bayrakları: takibi bırakma ve yeniden takip.
	at := now.Add(time.Hour)
	if err = s.SetAgentTracking(ctx, "old1", false, at); err != nil {
		t.Fatal(err)
	}
	got, _ = s.AgentSession(ctx, "old1")
	if got.Tracked || got.UntrackedAt == nil || !got.UntrackedAt.Equal(at) {
		t.Fatalf("takipten çıkarılmış olmalı: %+v", got)
	}
	later := at.Add(time.Hour)
	if err = s.SetAgentTracking(ctx, "old1", true, later); err != nil {
		t.Fatal(err)
	}
	got, _ = s.AgentSession(ctx, "old1")
	if !got.Tracked || got.TrackedAt == nil || !got.TrackedAt.Equal(later) || got.UntrackedAt == nil || !got.UntrackedAt.Equal(at) {
		t.Fatalf("yeniden takip: tracked_at yazılmalı, untracked_at geçmişi kalmalı: %+v", got)
	}
	if err = s.SetAgentTracking(ctx, "missing", true, at); !errors.Is(err, ErrNotFound) {
		t.Fatalf("olmayan oturum: %v", err)
	}
	// Çalışanın oturum yazması takip bayrağını ezmez.
	if err = s.SetAgentTracking(ctx, "old1", false, later); err != nil {
		t.Fatal(err)
	}
	if err = s.UpsertAgentSession(ctx, &domain.AgentSession{ID: "old1", Client: "claude-code", State: domain.AgentWorking, StartedAt: at, LastEventAt: later, StateSince: at}); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.AgentSession(ctx, "old1"); got.Tracked {
		t.Fatal("UpsertAgentSession takipten çıkarılmış oturumu yeniden takibe aldı")
	}
}

func TestNewAgentSessionRowsAreUntrackedUntilTheyAreTrackedExplicitly(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	if err := s.UpsertAgentSession(ctx, &domain.AgentSession{ID: "fresh", State: domain.AgentWorking, StartedAt: now, LastEventAt: now, StateSince: now}); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.AgentSession(ctx, "fresh"); got.Tracked {
		t.Fatalf("yeni satır açıkça takibe alınana kadar takipsiz olmalı: %+v", got)
	}
	if err := s.SetAgentTracking(ctx, "fresh", true, now); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.AgentSession(ctx, "fresh"); !got.Tracked {
		t.Fatal("açıkça takibe alınan satır takipte olmalı")
	}
}

func TestClaudePluginRepairSettingDefaultsToOffAndPersists(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	if s.ClaudePluginRepair(ctx) {
		t.Fatal("varsayılan kapalı olmalı")
	}
	if err := s.SetClaudePluginRepair(ctx, true); err != nil {
		t.Fatal(err)
	}
	if !s.ClaudePluginRepair(ctx) {
		t.Fatal("açık yazıldı ama okunmadı")
	}
	if err := s.SetClaudePluginRepair(ctx, false); err != nil {
		t.Fatal(err)
	}
	if s.ClaudePluginRepair(ctx) {
		t.Fatal("kapatılamadı")
	}
	// Anlaşılmayan değer kapalı sayılır.
	if _, err := s.db.ExecContext(ctx, `UPDATE settings SET value='belki' WHERE key='claude_plugin_repair'`); err != nil {
		t.Fatal(err)
	}
	if s.ClaudePluginRepair(ctx) {
		t.Fatal("anlaşılmayan değer kapalı olmalı")
	}
}

func TestAgentSessionsHideUntrackedUnlessAsked(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	for _, id := range []string{"on", "off"} {
		if err := s.UpsertAgentSession(ctx, &domain.AgentSession{ID: id, State: domain.AgentWorking, StartedAt: now, LastEventAt: now, StateSince: now}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetAgentTracking(ctx, "on", true, now); err != nil {
		t.Fatal(err)
	}
	list, err := s.AgentSessions(ctx, AgentSessionFilter{})
	if err != nil || len(list) != 1 || list[0].ID != "on" {
		t.Fatalf("varsayılan liste yalnız takiptekini içermeli: %+v %v", list, err)
	}
	if list, _ = s.AgentSessions(ctx, AgentSessionFilter{IncludeUntracked: true}); len(list) != 2 {
		t.Fatalf("include_untracked ikisini de getirmeli: %+v", list)
	}
}

func TestAgentSessionRepoWroteAtIsKeptAndNeverCleared(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	if err := s.UpsertAgentSession(ctx, &domain.AgentSession{ID: "s1", State: domain.AgentWorking, StartedAt: now, LastEventAt: now, StateSince: now}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertAgentSessionRepo(ctx, "s1", domain.AgentSessionRepo{RepoRoot: "/a", Branch: "master", LastSeenAt: now}); err != nil {
		t.Fatal(err)
	}
	got, _ := s.AgentSession(ctx, "s1")
	if len(got.Repos) != 1 || got.Repos[0].WroteAt != nil {
		t.Fatalf("yalnız okunan repoda wrote_at boş olmalı: %+v", got.Repos)
	}
	wrote := now.Add(time.Minute)
	if err := s.UpsertAgentSessionRepo(ctx, "s1", domain.AgentSessionRepo{RepoRoot: "/a", Branch: "feature/x", LastSeenAt: wrote, WroteAt: &wrote}); err != nil {
		t.Fatal(err)
	}
	// Sonraki okuma (wrote_at verilmez) yazma zamanını silmez.
	if err := s.UpsertAgentSessionRepo(ctx, "s1", domain.AgentSessionRepo{RepoRoot: "/a", Branch: "feature/x", LastSeenAt: wrote.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	got, _ = s.AgentSession(ctx, "s1")
	if got.Repos[0].WroteAt == nil || !got.Repos[0].WroteAt.Equal(wrote) || got.Repos[0].Branch != "feature/x" {
		t.Fatalf("wrote_at korunmalı: %+v", got.Repos)
	}
}

func TestSetAgentSessionWorkItemAndReattributeEmptyEvents(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	for _, id := range []string{"s1", "s2"} {
		if err := s.UpsertAgentSession(ctx, &domain.AgentSession{ID: id, State: domain.AgentWorking, StartedAt: now, LastEventAt: now, StateSince: now}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetAgentSessionWorkItem(ctx, "s1", "HOT-1"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.AgentSession(ctx, "s1"); got.WorkItem != "HOT-1" {
		t.Fatalf("work_item = %q", got.WorkItem)
	}
	// Oturum yazımı work_item'ı çözücünün değerinden başka bir şeyle ezmez: Upsert gelen değeri yazar, çözücü ardından tekrar yazar.
	if err := s.SetAgentSessionWorkItem(ctx, "ghost", "X-1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("olmayan oturum: %v", err)
	}
	events := []domain.AgentEvent{
		{ID: "e1", SessionID: "s1", At: now, Kind: "activity", WorkItem: ""},
		{ID: "e2", SessionID: "s1", At: now.Add(time.Second), Kind: "activity", WorkItem: "HOT-9"},
		{ID: "e3", SessionID: "s1", At: now.Add(2 * time.Second), Kind: "activity", WorkItem: ""},
		{ID: "e4", SessionID: "s2", At: now, Kind: "activity", WorkItem: ""},
	}
	if err := s.InsertAgentEvents(ctx, events); err != nil {
		t.Fatal(err)
	}
	n, err := s.ReattributeEmptyAgentEvents(ctx, "s1", "HOT-1")
	if err != nil || n != 2 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	list, _, _ := s.AgentEvents(ctx, "s1", "", 10)
	got := map[string]string{}
	for _, e := range list {
		got[e.ID] = e.WorkItem
	}
	if got["e1"] != "HOT-1" || got["e3"] != "HOT-1" || got["e2"] != "HOT-9" {
		t.Fatalf("boş olanlar taşınmalı, başka anahtarlı kalmalı: %v", got)
	}
	other, _, _ := s.AgentEvents(ctx, "s2", "", 10)
	if other[0].WorkItem != "" {
		t.Fatalf("başka oturum etkilenmemeli: %+v", other)
	}
}

func TestEnsureWorkItemCreatesOnlyMissingRows(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	if err := s.UpsertWorkItem(ctx, &domain.WorkItem{Key: "HOT-1", Title: "Var olan", TitleSource: "manual", Source: "manual", Status: "Testing"}); err != nil {
		t.Fatal(err)
	}
	if err := s.EnsureWorkItem(ctx, "HOT-1", "observed"); err != nil {
		t.Fatal(err)
	}
	if err := s.EnsureWorkItem(ctx, "HOT-2", "observed"); err != nil {
		t.Fatal(err)
	}
	one, _ := s.WorkItem(ctx, "HOT-1")
	two, err := s.WorkItem(ctx, "HOT-2")
	if err != nil || one.Title != "Var olan" || one.Status != "Testing" || one.Source != "manual" || two.Source != "observed" || two.Title != "" {
		t.Fatalf("one=%+v two=%+v err=%v", one, two, err)
	}
}

func TestAgentWebRunStateAndClaudePathSetting(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	if err := s.UpsertAgentSession(ctx, &domain.AgentSession{ID: "w1", Client: "claude-code", Title: "Sohbet", State: domain.AgentWorking, StartedAt: now, LastEventAt: now, StateSince: now}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetAgentWebRun(ctx, "w1", true); err != nil {
		t.Fatal(err)
	}
	// Kanca satırı yeniden yazsa da web_run bayrağı ve takip kalır (Upsert bu sütunlara dokunmaz).
	if err := s.SetAgentTracking(ctx, "w1", true, now); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertAgentSession(ctx, &domain.AgentSession{ID: "w1", Client: "claude-code", State: domain.AgentYourTurn, StartedAt: now, LastEventAt: now, StateSince: now}); err != nil {
		t.Fatal(err)
	}
	later := now.Add(time.Hour)
	if err := s.SetAgentSessionState(ctx, "w1", domain.AgentNeedsApproval, later); err != nil {
		t.Fatal(err)
	}
	got, err := s.AgentSession(ctx, "w1")
	if err != nil || !got.WebRun || !got.Tracked || got.Title != "Sohbet" || got.State != domain.AgentNeedsApproval || !got.StateSince.Equal(later) || !got.LastEventAt.Equal(later) {
		t.Fatalf("got = %+v err=%v", got, err)
	}
	if err = s.SetAgentSessionState(ctx, "yok", domain.AgentYourTurn, later); !errors.Is(err, ErrNotFound) {
		t.Errorf("bilinmeyen oturum: %v", err)
	}

	if s.ClaudeCLIPath(ctx) != "" {
		t.Error("varsayılan ayar boş olmalı")
	}
	if err = s.SetClaudeCLIPath(ctx, "claude"); !errors.Is(err, domain.ErrClaudeCLIPath) {
		t.Errorf("göreli yol: %v", err)
	}
	if err = s.SetClaudeCLIPath(ctx, " /opt/claude "); err != nil || s.ClaudeCLIPath(ctx) != "/opt/claude" {
		t.Errorf("yazma: %v %q", err, s.ClaudeCLIPath(ctx))
	}
	if err = s.SetClaudeCLIPath(ctx, ""); err != nil || s.ClaudeCLIPath(ctx) != "" {
		t.Errorf("temizleme: %v", err)
	}
}

// İzin kipi oturumla kalıcıdır; hook/oturum yazımı (UpsertAgentSession) onu silmez; olmayan oturum ErrNotFound.
func TestAgentPermissionModeIsStoredPerSession(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	session := domain.AgentSession{ID: "pm1", Client: "claude-code", Title: "x", State: domain.AgentWorking, StateSince: time.Now(), StartedAt: time.Now(), LastEventAt: time.Now()}
	if err := s.UpsertAgentSession(ctx, &session); err != nil {
		t.Fatal(err)
	}
	got, _ := s.AgentSession(ctx, "pm1")
	if got.PermissionMode != "" {
		t.Fatalf("varsayılan boş olmalı: %q", got.PermissionMode)
	}
	if err := s.SetAgentPermissionMode(ctx, "pm1", "acceptEdits"); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertAgentSession(ctx, &session); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.AgentSession(ctx, "pm1"); got.PermissionMode != "acceptEdits" {
		t.Fatalf("kip korunmalı: %q", got.PermissionMode)
	}
	list, _ := s.AgentSessions(ctx, AgentSessionFilter{IncludeUntracked: true, IncludeEnded: true, Limit: 10})
	if len(list) != 1 || list[0].PermissionMode != "acceptEdits" {
		t.Fatalf("liste: %+v", list)
	}
	if err := s.SetAgentPermissionMode(ctx, "yok", "plan"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("olmayan oturum: %v", err)
	}
}

// Açılışta oturumun son commit iletisini ve Jira okumalarını okuyan sorgular (kanıt yeniden kurma) olay çok olsa da dizinden gider.
func TestSessionEvidenceQueriesUseTheSessionKindIndex(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	rows, err := s.db.Query(`EXPLAIN QUERY PLAN SELECT json_extract(refs,'$.message') FROM agent_events WHERE session_id=? AND kind=? AND COALESCE(json_extract(refs,'$.message'),'')<>'' ORDER BY at DESC, id DESC LIMIT 1`, "s", "commit")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	plan := ""
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err = rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		plan += detail + "\n"
	}
	if !strings.Contains(plan, "agent_events_session_kind_idx") {
		t.Fatalf("sorgu (session_id, kind, at) dizinini kullanmalı:\n%s", plan)
	}
}
