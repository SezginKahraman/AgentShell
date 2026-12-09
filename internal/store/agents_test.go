package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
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
