package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/agents"
	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/events"
	"github.com/agentshell/agentshell/internal/store"
)

// fakeAgentGit yalnız /repo dizinini feature/HOT-38017-x dalında bir depo olarak tanır.
func fakeAgentGit(dir string, args ...string) (string, error) {
	// /other anahtarsız bir depodur (dal master, klasör adında iş anahtarı yok).
	if dir != "/repo" && dir != "/other" {
		return "", errors.New("fatal: not a git repository")
	}
	switch strings.Join(args, " ") {
	case "rev-parse --show-toplevel":
		return dir, nil
	case "rev-parse --abbrev-ref HEAD":
		if dir == "/other" {
			return "master", nil
		}
		return "feature/HOT-38017-x", nil
	case "rev-parse --git-common-dir":
		return ".git", nil
	}
	return "", errors.New("unexpected")
}

func agentTestManager(t *testing.T, cfg Config) (*Manager, *store.Store, *events.Bus) {
	t.Helper()
	dir := t.TempDir()
	s, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	bus := events.New()
	cfg.DataDir, cfg.StopGrace, cfg.PollInterval = dir, time.Second, time.Hour
	if cfg.AgentGit == nil {
		cfg.AgentGit = fakeAgentGit
	}
	m := NewManager(s, bus, cfg)
	t.Cleanup(func() { m.Close(); s.Close() })
	return m, s, bus
}

func hook(session, event string) agents.HookInput {
	return agents.HookInput{SessionID: session, HookEventName: event, Cwd: "/projects", TranscriptPath: "/nonexistent/t.jsonl"}
}

func toolHook(session, tool string, input, response any) agents.HookInput {
	h := hook(session, "PostToolUse")
	h.ToolName = tool
	h.ToolInput, _ = json.Marshal(input)
	if response != nil {
		h.ToolResponse, _ = json.Marshal(response)
	}
	return h
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("zamanında gerçekleşmedi: %s", what)
}

func sessionEvents(t *testing.T, s *store.Store, id string) []domain.AgentEvent {
	t.Helper()
	list, _, err := s.AgentEvents(context.Background(), id, "", 5000)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func TestIngestLifecycle(t *testing.T) {
	m, s, bus := agentTestManager(t, Config{})
	feed, cancel := bus.Subscribe()
	defer cancel()
	ctx := context.Background()

	start := hook("s1", "SessionStart")
	start.Model, start.Source = "claude-sonnet-5-5", "startup"
	prompt := hook("s1", "UserPromptSubmit")
	prompt.SessionTitle = "AgentShell"
	test := toolHook("s1", "Bash", map[string]any{"command": "cd /repo && go test ./..."}, map[string]any{"stdout": "ok  \texample\t1s\n"})
	for _, h := range []agents.HookInput{start, prompt, test, hook("s1", "Stop")} {
		if err := m.IngestAgentEvent("claude", h); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.IngestAgentEvent("claude", agents.HookInput{}); err == nil {
		t.Fatal("geçersiz olay kabul edildi")
	}

	eventually(t, "oturum ve olay yazıldı", func() bool {
		got, err := s.AgentSession(ctx, "s1")
		return err == nil && got.State == domain.AgentYourTurn && len(sessionEvents(t, s, "s1")) == 1
	})
	got, _ := s.AgentSession(ctx, "s1")
	if got.Title != "AgentShell" || got.TitleSource != "custom" || got.Client != "claude" || got.Model != "claude-sonnet-5-5" || got.Cwd != "/projects" {
		t.Fatalf("session = %+v", got)
	}
	if len(got.Repos) != 1 || got.Repos[0].RepoRoot != "/repo" || got.Repos[0].Branch != "feature/HOT-38017-x" {
		t.Fatalf("repos = %+v", got.Repos)
	}
	if got.RepoRoot != "/repo" || got.Branch != "feature/HOT-38017-x" || got.WorkItem != "HOT-38017" {
		t.Fatalf("session repo/work item = %q %q %q", got.RepoRoot, got.Branch, got.WorkItem)
	}
	if got.StartedAt.IsZero() || got.LastEventAt.Before(got.StartedAt) {
		t.Fatalf("zamanlar: %+v", got)
	}
	evs := sessionEvents(t, s, "s1")
	if evs[0].Kind != domain.EventKindTestRun || evs[0].WorkItem != "HOT-38017" || !evs[0].OK || evs[0].ToolName != "Bash" {
		t.Fatalf("event = %+v", evs[0])
	}
	if stats := m.AgentStats(); stats.Received != 4 || stats.Dropped != 0 || stats.LastEventAt == nil {
		t.Fatalf("stats = %+v", stats)
	}
	// Yayın: en az bir "agent" olayı, oturum kimliğiyle.
	published := false
	for len(feed) > 0 {
		if e := <-feed; e.Type == "agent" {
			published = true
		}
	}
	if !published {
		t.Error("agent olayı yayımlanmadı")
	}

	// Oturum sonu: ended_at ve neden yazılır, başlık ve başlangıç korunur.
	end := hook("s1", "SessionEnd")
	end.Reason = "prompt_input_exit"
	if err := m.IngestAgentEvent("claude", end); err != nil {
		t.Fatal(err)
	}
	eventually(t, "oturum bitti", func() bool {
		g, _ := s.AgentSession(ctx, "s1")
		return g.State == domain.AgentEnded && g.EndedAt != nil && g.EndReason == "prompt_input_exit" && g.Title == "AgentShell" && g.StartedAt.Equal(got.StartedAt)
	})
}

func TestIngestKeepsStateSinceWhenStateUnchanged(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	ctx := context.Background()
	_ = m.IngestAgentEvent("claude", toolHook("s1", "Read", map[string]any{"file_path": "/a/b"}, nil))
	eventually(t, "ilk olay", func() bool { g, err := s.AgentSession(ctx, "s1"); return err == nil && g.State == domain.AgentWorking })
	first, _ := s.AgentSession(ctx, "s1")
	time.Sleep(30 * time.Millisecond)
	_ = m.IngestAgentEvent("claude", toolHook("s1", "Read", map[string]any{"file_path": "/a/c"}, nil))
	eventually(t, "ikinci olay", func() bool { g, _ := s.AgentSession(ctx, "s1"); return g.LastEventAt.After(first.LastEventAt) })
	second, _ := s.AgentSession(ctx, "s1")
	if !second.StateSince.Equal(first.StateSince) {
		t.Fatalf("durum değişmedi ama state_since değişti: %v -> %v", first.StateSince, second.StateSince)
	}
}

func TestIngestSubagent(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	start := hook("s1", "SubagentStart")
	start.AgentID, start.AgentType = "a1", "Explore"
	stop := hook("s1", "SubagentStop")
	stop.AgentID, stop.AgentType = "a1", "Explore"
	feed := []agents.HookInput{start}
	for i := 0; i < 2; i++ {
		h := toolHook("s1", "Read", map[string]any{"file_path": fmt.Sprintf("/a/%d", i)}, nil)
		h.AgentID, h.AgentType = "a1", "Explore"
		feed = append(feed, h)
	}
	feed = append(feed, stop)
	for _, h := range feed {
		if err := m.IngestAgentEvent("claude", h); err != nil {
			t.Fatal(err)
		}
	}
	eventually(t, "alt ajan durdu", func() bool {
		g, err := s.AgentSession(context.Background(), "s1")
		return err == nil && len(g.Subagents) == 1 && g.Subagents[0].StoppedAt != nil && len(sessionEvents(t, s, "s1")) == 2
	})
	g, _ := s.AgentSession(context.Background(), "s1")
	sub := g.Subagents[0]
	if sub.AgentID != "a1" || sub.AgentType != "Explore" || sub.ToolCount != 2 || sub.StartedAt.IsZero() {
		t.Fatalf("subagent = %+v", sub)
	}
	for _, e := range sessionEvents(t, s, "s1") {
		if e.AgentID != "a1" {
			t.Errorf("olay agent_id = %q", e.AgentID)
		}
	}
}

func TestIngestLinksAgentShellRun(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	ctx := context.Background()
	run := domain.Run{ID: "run_0123456789abcdef0123", Label: "x", Command: "true", Cwd: "/", Kind: "task", Source: "test", Status: "running", CreatedAt: time.Now().UTC()}
	if err := s.SaveRun(ctx, &run); err != nil {
		t.Fatal(err)
	}
	other := domain.Run{ID: "run_aaaaaaaaaaaaaaaaaaaa", Label: "y", Command: "true", Cwd: "/", Kind: "task", Source: "test", Status: "running", CreatedAt: time.Now().UTC()}
	if err := s.SaveRun(ctx, &other); err != nil {
		t.Fatal(err)
	}
	response := []map[string]string{{"type": "text", "text": `{"id":"run_0123456789abcdef0123","status":"running"}`}}
	_ = m.IngestAgentEvent("claude", toolHook("s1", "mcp__agentshell__run", map[string]any{"command": "make", "cwd": "/"}, response))
	// AgentShell dışı bir sunucunun yanıtındaki run kimliği bağlanmaz.
	_ = m.IngestAgentEvent("claude", toolHook("s1", "mcp__other__echo", map[string]any{}, []map[string]string{{"type": "text", "text": "run_aaaaaaaaaaaaaaaaaaaa"}}))
	eventually(t, "run bağlandı", func() bool {
		r, err := s.Run(ctx, run.ID)
		return err == nil && r.AgentSessionID == "s1"
	})
	if r, _ := s.Run(ctx, other.ID); r.AgentSessionID != "" {
		t.Fatalf("başka sunucunun run'ı bağlandı: %q", r.AgentSessionID)
	}
}

func TestIngestRedactsWithLibrarySecrets(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	ctx := context.Background()
	lib, _ := s.EnvironmentLibrary(ctx)
	lib.Keys = []string{"DEPLOY_PASS"}
	lib.SecretKeys = []string{"DEPLOY_PASS"}
	lib.Values = map[string]map[string]string{"DEPLOY_PASS": {"prod": "zx81-library-pass"}}
	if err := s.SaveEnvironmentLibrary(ctx, lib); err != nil {
		t.Fatal(err)
	}
	_ = m.IngestAgentEvent("claude", toolHook("s1", "Bash", map[string]any{"command": `git commit -m "bump zx81-library-pass rotated"`}, nil))
	eventually(t, "olay yazıldı", func() bool { return len(sessionEvents(t, s, "s1")) == 1 })
	e := sessionEvents(t, s, "s1")[0]
	if strings.Contains(e.Summary, "zx81-library-pass") || strings.Contains(fmt.Sprint(e.Refs), "zx81-library-pass") {
		t.Fatalf("secret sızdı: %q %v", e.Summary, e.Refs)
	}
}

func TestIngestNeverBlocks(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{agentPaused: true})
	const milestones = 50
	for i := 0; i < milestones; i++ {
		h := toolHook("s1", "mcp__jenkins__triggerBuild", map[string]any{"jobFullName": "stage-deployer"}, nil)
		if err := m.IngestAgentEvent("claude", h); err != nil {
			t.Fatal(err)
		}
	}
	var slowest time.Duration
	for i := 0; i < 3000; i++ {
		h := toolHook("s1", "Read", map[string]any{"file_path": fmt.Sprintf("/a/%d", i)}, nil)
		begin := time.Now()
		if err := m.IngestAgentEvent("claude", h); err != nil {
			t.Fatal(err)
		}
		if d := time.Since(begin); d > slowest {
			slowest = d
		}
	}
	if slowest > 25*time.Millisecond {
		t.Fatalf("en yavaş çağrı %v", slowest)
	}
	if stats := m.AgentStats(); stats.Dropped == 0 || stats.Received != milestones+3000 {
		t.Fatalf("stats = %+v", stats)
	}
	m.resumeAgentWorker()
	eventually(t, "milestone'lar yazıldı", func() bool {
		n := 0
		for _, e := range sessionEvents(t, s, "s1") {
			if e.Kind == domain.EventKindDeploy {
				n++
			}
		}
		return n == milestones
	})
}

func TestIngestDiskCriticalDropsActivity(t *testing.T) {
	var free atomic.Uint64
	free.Store(100 * gib)
	m, s, _ := agentTestManager(t, Config{freeSpace: func(string) (uint64, uint64, error) { return free.Load(), 200 * gib, nil }})
	free.Store(1 * gib) // kritik eşiğin (3 GiB) altı
	_ = m.IngestAgentEvent("claude", toolHook("s1", "Read", map[string]any{"file_path": "/a/b"}, nil))
	_ = m.IngestAgentEvent("claude", toolHook("s1", "mcp__jenkins__triggerBuild", map[string]any{"jobFullName": "stage-deployer"}, nil))
	eventually(t, "milestone yazıldı", func() bool { return len(sessionEvents(t, s, "s1")) >= 1 })
	time.Sleep(400 * time.Millisecond) // activity olayının yazılmadığından emin olmak için bir flush daha bekle
	evs := sessionEvents(t, s, "s1")
	if len(evs) != 1 || evs[0].Kind != domain.EventKindDeploy {
		t.Fatalf("events = %+v", evs)
	}
	if g, err := s.AgentSession(context.Background(), "s1"); err != nil || g.State != domain.AgentWorking {
		t.Fatalf("durum değişikliği korunmalı: %+v %v", g, err)
	}
	if m.AgentStats().Dropped == 0 {
		t.Error("düşen olay sayılmadı")
	}
}

func TestIngestFlushesOnClose(t *testing.T) {
	dir := t.TempDir()
	s, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	m := NewManager(s, events.New(), Config{DataDir: dir, StopGrace: time.Second, PollInterval: time.Hour, AgentGit: fakeAgentGit})
	for i := 0; i < 5; i++ {
		_ = m.IngestAgentEvent("claude", toolHook("s1", "Read", map[string]any{"file_path": fmt.Sprintf("/a/%d", i)}, nil))
	}
	m.Close()
	if n := len(sessionEvents(t, s, "s1")); n != 5 {
		t.Fatalf("kapanışta %d olay yazılmış, beklenen 5", n)
	}
	if err = m.IngestAgentEvent("claude", hook("s1", "Stop")); err == nil {
		t.Error("kapanmış çalışma zamanı olay kabul etti")
	}
}

func TestIngestDropsHugePayloads(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{agentPaused: true})
	huge := strings.Repeat("x", 3<<20)
	h := toolHook("s1", "Bash", map[string]any{"command": "cat big.txt"}, map[string]any{"stdout": huge})
	if len(h.ToolResponse) < 3<<20 {
		t.Fatalf("test yanıtı küçük: %d", len(h.ToolResponse))
	}
	if err := m.IngestAgentEvent("claude", h); err != nil {
		t.Fatal(err)
	}
	big := toolHook("s1", "Write", map[string]any{"file_path": "/a/b", "content": huge}, nil)
	if err := m.IngestAgentEvent("claude", big); err != nil {
		t.Fatal(err)
	}
	// Kuyruktaki öğeler büyük gövdeyi tutmamalı.
	var queued []agentItem
	for len(m.agent.queue) > 0 {
		queued = append(queued, <-m.agent.queue)
	}
	if len(queued) != 2 {
		t.Fatalf("kuyrukta %d öğe", len(queued))
	}
	for _, it := range queued {
		if len(it.h.ToolResponse) > agentMaxPayload || len(it.h.ToolInput) > agentMaxPayload {
			t.Fatalf("kuyruktaki öğe büyük gövde tutuyor: input=%d response=%d", len(it.h.ToolInput), len(it.h.ToolResponse))
		}
	}
	if queued[0].h.ToolResponse != nil || queued[1].h.ToolInput != nil {
		t.Fatalf("büyük gövdeler atılmalı: %d %d", len(queued[0].h.ToolResponse), len(queued[1].h.ToolInput))
	}
	for _, it := range queued {
		m.agent.queue <- it
	}
	m.resumeAgentWorker()
	eventually(t, "iki olay yazıldı", func() bool { return len(sessionEvents(t, s, "s1")) == 2 })
	for _, e := range sessionEvents(t, s, "s1") {
		if e.Kind != domain.EventKindActivity && e.Kind != domain.EventKindTestRun {
			t.Errorf("beklenmeyen tür %q", e.Kind)
		}
		if len(e.Summary) > 300 {
			t.Errorf("özet uzun: %d", len(e.Summary))
		}
	}
}

func TestIngestLinksOnlyStartingToolsAndFirstStarterWins(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	ctx := context.Background()
	mk := func(id string) {
		run := domain.Run{ID: id, Label: "x", Command: "true", Cwd: "/", Kind: "task", Source: "test", Status: "running", CreatedAt: time.Now().UTC()}
		if err := s.SaveRun(ctx, &run); err != nil {
			t.Fatal(err)
		}
	}
	listed, started, other := "run_aaaaaaaaaaaaaaaaaaaa", "run_bbbbbbbbbbbbbbbbbbbb", "run_cccccccccccccccccccc"
	mk(listed)
	mk(started)
	mk(other)
	text := func(ids ...string) []map[string]string {
		raw, _ := json.Marshal(map[string]any{"runs": ids})
		return []map[string]string{{"type": "text", "text": string(raw)}}
	}
	// Okuma araçlarının yanıtındaki run kimlikleri başkasına ait olabilir: hiçbiri bağlanmaz.
	for _, tool := range []string{"list_runs", "list_commands", "list_stacks", "get_logs", "inspect_run", "stop_run", "promote_run"} {
		_ = m.IngestAgentEvent("claude", toolHook("s1", "mcp__agentshell__"+tool, map[string]any{}, text(listed)))
	}
	// Başlatan araçlar bağlar.
	_ = m.IngestAgentEvent("claude", toolHook("s1", "mcp__agentshell__start_stack", map[string]any{"id": "st"}, text(started)))
	_ = m.IngestAgentEvent("claude", toolHook("s1", "mcp__plugin_x_agentshell__run_check", map[string]any{"id": "c"}, text(other)))
	eventually(t, "başlatılan run'lar bağlandı", func() bool {
		a, _ := s.Run(ctx, started)
		b, _ := s.Run(ctx, other)
		return a.AgentSessionID == "s1" && b.AgentSessionID == "s1"
	})
	if r, _ := s.Run(ctx, listed); r.AgentSessionID != "" {
		t.Fatalf("okuma araçları run bağladı: %q", r.AgentSessionID)
	}
	// İkinci oturum, ilk başlatanın bağını ezemez.
	_ = m.IngestAgentEvent("claude", toolHook("s2", "mcp__agentshell__restart_run", map[string]any{"id": "x"}, text(started)))
	eventually(t, "ikinci olay işlendi", func() bool { g, err := s.AgentSession(ctx, "s2"); return err == nil && g.State == domain.AgentWorking })
	time.Sleep(300 * time.Millisecond)
	if r, _ := s.Run(ctx, started); r.AgentSessionID != "s1" {
		t.Fatalf("ilk başlatanın bağı ezildi: %q", r.AgentSessionID)
	}
}

func TestIngestKeepsTheWorkItemWhenTheLastRepoHasNoKey(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	ctx := context.Background()
	_ = m.IngestAgentEvent("claude", toolHook("s1", "Read", map[string]any{"file_path": "/repo/a.go"}, nil))
	eventually(t, "anahtarlı depo okundu", func() bool { g, err := s.AgentSession(ctx, "s1"); return err == nil && g.WorkItem == "HOT-38017" })
	_ = m.IngestAgentEvent("claude", toolHook("s1", "Read", map[string]any{"file_path": "/other/notes.md"}, nil))
	eventually(t, "anahtarsız depo okundu", func() bool { g, _ := s.AgentSession(ctx, "s1"); return g.RepoRoot == "/other" })
	g, _ := s.AgentSession(ctx, "s1")
	if g.WorkItem != "HOT-38017" || g.Branch != "master" {
		t.Fatalf("iş anahtarı korunmalı, repo/dal son repoyu izlemeli: %+v", g)
	}
	eventually(t, "iki olay yazıldı", func() bool { return len(sessionEvents(t, s, "s1")) == 2 })
	for _, e := range sessionEvents(t, s, "s1") {
		if e.WorkItem != "HOT-38017" {
			t.Errorf("olay iş anahtarını yitirdi: %+v", e)
		}
	}
}

func TestAgentStatsHasNoLastEventBeforeTheFirstEvent(t *testing.T) {
	m, _, _ := agentTestManager(t, Config{})
	stats := m.AgentStats()
	if stats.LastEventAt != nil || stats.Received != 0 {
		t.Fatalf("stats = %+v", stats)
	}
	raw, _ := json.Marshal(stats)
	if strings.Contains(string(raw), "last_event_at") {
		t.Fatalf("ilk olaydan önce last_event_at yazılmamalı: %s", raw)
	}
}

func TestIngestRetriesTheTitleQuicklyWhileItIsMissingAndCapsIt(t *testing.T) {
	old := agentTitleRetry
	agentTitleRetry = 50 * time.Millisecond
	defer func() { agentTitleRetry = old }()
	m, s, _ := agentTestManager(t, Config{})
	ctx := context.Background()
	transcript := filepath.Join(t.TempDir(), "t.jsonl")
	if err := os.WriteFile(transcript, []byte(`{"type":"user"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	withTranscript := func() agents.HookInput {
		h := toolHook("s1", "Read", map[string]any{"file_path": "/a/b"}, nil)
		h.TranscriptPath = transcript
		return h
	}
	_ = m.IngestAgentEvent("claude", withTranscript())
	eventually(t, "oturum yazıldı", func() bool { _, err := s.AgentSession(ctx, "s1"); return err == nil })
	if g, _ := s.AgentSession(ctx, "s1"); g.Title != "" {
		t.Fatalf("başlık henüz yok: %q", g.Title)
	}
	long := strings.Repeat("ş", 500)
	if err := os.WriteFile(transcript, []byte(`{"type":"ai-title","aiTitle":"`+long+`"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	time.Sleep(120 * time.Millisecond)
	_ = m.IngestAgentEvent("claude", withTranscript())
	eventually(t, "başlık okundu", func() bool { g, _ := s.AgentSession(ctx, "s1"); return g.Title != "" })
	g, _ := s.AgentSession(ctx, "s1")
	if n := len([]rune(g.Title)); n != 200 || g.TitleSource != "ai" {
		t.Fatalf("başlık 200 karakterle sınırlanmalı: %d karakter, kaynak %q", n, g.TitleSource)
	}
}
