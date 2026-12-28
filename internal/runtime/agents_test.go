package runtime

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/agents"
	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/events"
	"github.com/agentshell/agentshell/internal/store"
)

// fakeRepos testlerin tanıdığı repolar: dizin -> (dal, ortak git dizini). Ortak dizin ".git" dışındaysa depo bağlı bir worktree'dir.
var fakeRepos = map[string][2]string{
	"/repo":        {"feature/HOT-38017-x", ".git"},
	"/other":       {"master", ".git"},                           // anahtarsız depo
	"/shared":      {"feature/HOT-41156-encoin-payment", ".git"}, // başkasının maddesinde paylaşılan checkout
	"/wt/HOT-5-wt": {"master", "/main/.git"},                     // dalı anahtarsız, klasör adı anahtarlı worktree
}

// fakeAgentGit fakeRepos'taki dizinleri git deposu olarak tanır.
func fakeAgentGit(dir string, args ...string) (string, error) {
	// Gerçek git gibi alt dizinden de depo kökünü bulur.
	root := ""
	for candidate := range fakeRepos {
		if (dir == candidate || strings.HasPrefix(dir, candidate+"/")) && len(candidate) > len(root) {
			root = candidate
		}
	}
	repo, ok := fakeRepos[root]
	if !ok {
		return "", errors.New("fatal: not a git repository")
	}
	switch strings.Join(args, " ") {
	case "rev-parse --show-toplevel":
		return root, nil
	case "rev-parse --abbrev-ref HEAD":
		return repo[0], nil
	case "rev-parse --git-common-dir":
		return repo[1], nil
	}
	return "", errors.New("unexpected")
}

func agentTestManager(t *testing.T, cfg Config) (*Manager, *store.Store, *events.Bus) {
	t.Helper()
	m, s, bus := agentGateManager(t, cfg)
	m.agent.markTracked("s1")
	m.agent.markTracked("s2")
	return m, s, bus
}

func agentGateManager(t *testing.T, cfg Config) (*Manager, *store.Store, *events.Bus) {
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
		if _, err := m.IngestAgentEvent("claude", h); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := m.IngestAgentEvent("claude", agents.HookInput{}); err == nil {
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
	// go test bir yazma değildir: repo ve dal görünür ama iş maddesi bağı kurulmaz.
	if got.RepoRoot != "/repo" || got.Branch != "feature/HOT-38017-x" || got.WorkItem != "" {
		t.Fatalf("session repo/work item = %q %q %q", got.RepoRoot, got.Branch, got.WorkItem)
	}
	if got.StartedAt.IsZero() || got.LastEventAt.Before(got.StartedAt) {
		t.Fatalf("zamanlar: %+v", got)
	}
	evs := sessionEvents(t, s, "s1")
	if evs[0].Kind != domain.EventKindTestRun || evs[0].WorkItem != "" || !evs[0].OK || evs[0].ToolName != "Bash" {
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
	if _, err := m.IngestAgentEvent("claude", end); err != nil {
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
	_, _ = m.IngestAgentEvent("claude", toolHook("s1", "Read", map[string]any{"file_path": "/a/b"}, nil))
	eventually(t, "ilk olay", func() bool { g, err := s.AgentSession(ctx, "s1"); return err == nil && g.State == domain.AgentWorking })
	first, _ := s.AgentSession(ctx, "s1")
	time.Sleep(30 * time.Millisecond)
	_, _ = m.IngestAgentEvent("claude", toolHook("s1", "Read", map[string]any{"file_path": "/a/c"}, nil))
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
		if _, err := m.IngestAgentEvent("claude", h); err != nil {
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
	_, _ = m.IngestAgentEvent("claude", toolHook("s1", "mcp__agentshell__run", map[string]any{"command": "make", "cwd": "/"}, response))
	// AgentShell dışı bir sunucunun yanıtındaki run kimliği bağlanmaz.
	_, _ = m.IngestAgentEvent("claude", toolHook("s1", "mcp__other__echo", map[string]any{}, []map[string]string{{"type": "text", "text": "run_aaaaaaaaaaaaaaaaaaaa"}}))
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
	_, _ = m.IngestAgentEvent("claude", toolHook("s1", "Bash", map[string]any{"command": `git commit -m "bump zx81-library-pass rotated"`}, nil))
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
		if _, err := m.IngestAgentEvent("claude", h); err != nil {
			t.Fatal(err)
		}
	}
	var slowest time.Duration
	for i := 0; i < 3000; i++ {
		h := toolHook("s1", "Read", map[string]any{"file_path": fmt.Sprintf("/a/%d", i)}, nil)
		begin := time.Now()
		if _, err := m.IngestAgentEvent("claude", h); err != nil {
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
	_, _ = m.IngestAgentEvent("claude", toolHook("s1", "Read", map[string]any{"file_path": "/a/b"}, nil))
	_, _ = m.IngestAgentEvent("claude", toolHook("s1", "mcp__jenkins__triggerBuild", map[string]any{"jobFullName": "stage-deployer"}, nil))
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
	m.agent.markTracked("s1")
	for i := 0; i < 5; i++ {
		_, _ = m.IngestAgentEvent("claude", toolHook("s1", "Read", map[string]any{"file_path": fmt.Sprintf("/a/%d", i)}, nil))
	}
	m.Close()
	if n := len(sessionEvents(t, s, "s1")); n != 5 {
		t.Fatalf("kapanışta %d olay yazılmış, beklenen 5", n)
	}
	if _, err = m.IngestAgentEvent("claude", hook("s1", "Stop")); err == nil {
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
	if _, err := m.IngestAgentEvent("claude", h); err != nil {
		t.Fatal(err)
	}
	big := toolHook("s1", "Write", map[string]any{"file_path": "/a/b", "content": huge}, nil)
	if _, err := m.IngestAgentEvent("claude", big); err != nil {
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
		_, _ = m.IngestAgentEvent("claude", toolHook("s1", "mcp__agentshell__"+tool, map[string]any{}, text(listed)))
	}
	// Başlatan araçlar bağlar.
	_, _ = m.IngestAgentEvent("claude", toolHook("s1", "mcp__agentshell__start_stack", map[string]any{"id": "st"}, text(started)))
	_, _ = m.IngestAgentEvent("claude", toolHook("s1", "mcp__plugin_x_agentshell__run_check", map[string]any{"id": "c"}, text(other)))
	eventually(t, "başlatılan run'lar bağlandı", func() bool {
		a, _ := s.Run(ctx, started)
		b, _ := s.Run(ctx, other)
		return a.AgentSessionID == "s1" && b.AgentSessionID == "s1"
	})
	if r, _ := s.Run(ctx, listed); r.AgentSessionID != "" {
		t.Fatalf("okuma araçları run bağladı: %q", r.AgentSessionID)
	}
	// İkinci oturum, ilk başlatanın bağını ezemez.
	_, _ = m.IngestAgentEvent("claude", toolHook("s2", "mcp__agentshell__restart_run", map[string]any{"id": "x"}, text(started)))
	eventually(t, "ikinci olay işlendi", func() bool { g, err := s.AgentSession(ctx, "s2"); return err == nil && g.State == domain.AgentWorking })
	time.Sleep(300 * time.Millisecond)
	if r, _ := s.Run(ctx, started); r.AgentSessionID != "s1" {
		t.Fatalf("ilk başlatanın bağı ezildi: %q", r.AgentSessionID)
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
	_, _ = m.IngestAgentEvent("claude", withTranscript())
	eventually(t, "oturum yazıldı", func() bool { _, err := s.AgentSession(ctx, "s1"); return err == nil })
	if g, _ := s.AgentSession(ctx, "s1"); g.Title != "" {
		t.Fatalf("başlık henüz yok: %q", g.Title)
	}
	long := strings.Repeat("ş", 500)
	if err := os.WriteFile(transcript, []byte(`{"type":"ai-title","aiTitle":"`+long+`"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	time.Sleep(120 * time.Millisecond)
	_, _ = m.IngestAgentEvent("claude", withTranscript())
	eventually(t, "başlık okundu", func() bool { g, _ := s.AgentSession(ctx, "s1"); return g.Title != "" })
	g, _ := s.AgentSession(ctx, "s1")
	if n := len([]rune(g.Title)); n != 200 || g.TitleSource != "ai" {
		t.Fatalf("başlık 200 karakterle sınırlanmalı: %d karakter, kaynak %q", n, g.TitleSource)
	}
}

// trackPrompt /agentshell:track (ya da untrack) komutunu yazan UserPromptSubmit olayıdır.
func trackPrompt(session, command string) agents.HookInput {
	h := hook(session, "UserPromptSubmit")
	h.Prompt = command
	h.PromptID = "p-1"
	return h
}

func TestTrackCommandRepliesAndRegistersTheSession(t *testing.T) {
	m, s, _ := agentGateManager(t, Config{})
	ctx := context.Background()
	text, err := m.IngestAgentEvent("claude", trackPrompt("47aaa202-1601-444a-9538-af31a9bdd5da", "/agentshell:track"))
	if err != nil || text != "AgentShell: bu sohbet takibe alındı · 47aaa202" {
		t.Fatalf("text=%q err=%v", text, err)
	}
	// Satır aynı olaydan oluşur: cwd ve konuşma dosyası yolu elde.
	eventually(t, "satır oluştu", func() bool {
		g, err := s.AgentSession(ctx, "47aaa202-1601-444a-9538-af31a9bdd5da")
		return err == nil && g.Tracked
	})
	g, _ := s.AgentSession(ctx, "47aaa202-1601-444a-9538-af31a9bdd5da")
	if g.Cwd != "/projects" || g.TrackedAt == nil || g.State != domain.AgentWorking || g.Client != "claude" {
		t.Fatalf("session = %+v", g)
	}
	// Bellek kümesi hemen güncellenir: aynı oturumun sonraki aracı kuyruğa girer.
	_, _ = m.IngestAgentEvent("claude", toolHook("47aaa202-1601-444a-9538-af31a9bdd5da", "Read", map[string]any{"file_path": "/a/b"}, nil))
	eventually(t, "olay yazıldı", func() bool { return len(sessionEvents(t, s, "47aaa202-1601-444a-9538-af31a9bdd5da")) == 1 })
	// Komut dışındaki istemler yanıt metni vermez.
	other := hook("47aaa202-1601-444a-9538-af31a9bdd5da", "UserPromptSubmit")
	other.Prompt = "başka bir şey"
	if text, _ = m.IngestAgentEvent("claude", other); text != "" {
		t.Fatalf("normal istem metin döndürdü: %q", text)
	}
	if text, _ = m.IngestAgentEvent("claude", trackPrompt("47aaa202-1601-444a-9538-af31a9bdd5da", "/agentshell:untrack")); text != "AgentShell: bu sohbet takipten çıkarıldı · 47aaa202" {
		t.Fatalf("untrack text = %q", text)
	}
}

func TestUntrackedEventsStoreNothing(t *testing.T) {
	var gitCalls atomic.Int64
	m, s, bus := agentGateManager(t, Config{AgentGit: func(dir string, args ...string) (string, error) {
		gitCalls.Add(1)
		return fakeAgentGit(dir, args...)
	}})
	feed, cancel := bus.Subscribe()
	defer cancel()
	transcript := filepath.Join(t.TempDir(), "t.jsonl")
	if err := os.WriteFile(transcript, []byte(`{"type":"ai-title","aiTitle":"Okunmamalı"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	start := hook("stranger", "SessionStart")
	start.TranscriptPath = transcript
	tool := toolHook("stranger", "Bash", map[string]any{"command": "cd /repo && go test ./..."}, map[string]any{"stdout": "ok  \tx\t1s\n"})
	tool.TranscriptPath = transcript
	other := hook("stranger", "UserPromptSubmit")
	other.Prompt = "sıradan istem"
	for _, h := range []agents.HookInput{start, tool, other, hook("stranger", "Stop"), hook("stranger", "SessionEnd")} {
		text, err := m.IngestAgentEvent("claude", h)
		if err != nil || text != "" {
			t.Fatalf("%s: text=%q err=%v", h.HookEventName, text, err)
		}
	}
	time.Sleep(500 * time.Millisecond) // en az iki flush
	if _, err := s.AgentSession(context.Background(), "stranger"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("takipsiz oturum için satır oluştu: %v", err)
	}
	if n := len(sessionEvents(t, s, "stranger")); n != 0 {
		t.Fatalf("%d olay saklandı", n)
	}
	if list, _ := s.AgentSessions(context.Background(), store.AgentSessionFilter{IncludeEnded: true}); len(list) != 0 {
		t.Fatalf("oturum listesi boş olmalı: %+v", list)
	}
	if gitCalls.Load() != 0 {
		t.Fatalf("takipsiz olay git çağırdı: %d", gitCalls.Load())
	}
	for len(feed) > 0 {
		if e := <-feed; e.Type == "agent" {
			t.Fatalf("takipsiz olay SSE yayımladı: %+v", e)
		}
	}
	stats := m.AgentStats()
	if stats.Ignored != 5 || stats.Received != 0 || stats.Tracked != 0 || stats.LastEventAt != nil {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestTrackThenUntrackThenTrack(t *testing.T) {
	m, s, _ := agentGateManager(t, Config{})
	ctx := context.Background()
	read := func(name string) agents.HookInput {
		return toolHook("tt", "Read", map[string]any{"file_path": "/a/" + name}, nil)
	}
	count := func() int { return len(sessionEvents(t, s, "tt")) }
	_, _ = m.IngestAgentEvent("claude", read("before-track")) // takip öncesi: düşer
	_, _ = m.IngestAgentEvent("claude", trackPrompt("tt", "/agentshell:track"))
	_, _ = m.IngestAgentEvent("claude", read("tracked-1"))
	eventually(t, "ilk olay", func() bool { return count() == 1 })
	first, _ := s.AgentSession(ctx, "tt")

	_, _ = m.IngestAgentEvent("claude", trackPrompt("tt", "/agentshell:untrack"))
	_, _ = m.IngestAgentEvent("claude", read("while-untracked"))
	eventually(t, "takipten çıkarıldı", func() bool { g, _ := s.AgentSession(ctx, "tt"); return !g.Tracked })
	time.Sleep(400 * time.Millisecond)
	if count() != 1 {
		t.Fatalf("takipsiz aradaki olay saklandı: %d", count())
	}
	g, _ := s.AgentSession(ctx, "tt")
	if g.UntrackedAt == nil || g.Title != first.Title {
		t.Fatalf("geçmiş korunmalı: %+v", g)
	}

	_, _ = m.IngestAgentEvent("claude", trackPrompt("tt", "/agentshell:track"))
	_, _ = m.IngestAgentEvent("claude", read("tracked-2"))
	eventually(t, "yeniden takip", func() bool { g, _ := s.AgentSession(ctx, "tt"); return g.Tracked && count() == 2 })
	again, _ := s.AgentSession(ctx, "tt")
	if !again.StartedAt.Equal(first.StartedAt) {
		t.Fatalf("aynı satır sürmeli (started_at): %v != %v", again.StartedAt, first.StartedAt)
	}
	var names []string
	for _, e := range sessionEvents(t, s, "tt") {
		names = append(names, e.Summary)
	}
	if strings.Join(names, ",") != "Read · /a/tracked-2,Read · /a/tracked-1" {
		t.Fatalf("olaylar = %v", names)
	}
	if m.AgentStats().Ignored != 2 || m.AgentStats().Tracked != 1 {
		t.Fatalf("stats = %+v", m.AgentStats())
	}
}

func TestSubagentFollowsParentTracking(t *testing.T) {
	m, s, _ := agentGateManager(t, Config{})
	ctx := context.Background()
	sub := func(session string, event string) agents.HookInput {
		h := hook(session, event)
		h.AgentID, h.AgentType = "a1", "Explore"
		return h
	}
	subTool := func(session string) agents.HookInput {
		h := toolHook(session, "Read", map[string]any{"file_path": "/a/b"}, nil)
		h.AgentID, h.AgentType = "a1", "Explore"
		return h
	}
	// Takipsiz üst oturumun alt ajanı da düşer.
	for _, h := range []agents.HookInput{sub("parent-off", "SubagentStart"), subTool("parent-off"), sub("parent-off", "SubagentStop")} {
		_, _ = m.IngestAgentEvent("claude", h)
	}
	_, _ = m.IngestAgentEvent("claude", trackPrompt("parent-on", "/agentshell:track"))
	for _, h := range []agents.HookInput{sub("parent-on", "SubagentStart"), subTool("parent-on"), sub("parent-on", "SubagentStop")} {
		_, _ = m.IngestAgentEvent("claude", h)
	}
	eventually(t, "alt ajan yazıldı", func() bool {
		g, err := s.AgentSession(ctx, "parent-on")
		return err == nil && len(g.Subagents) == 1 && g.Subagents[0].StoppedAt != nil && g.Subagents[0].ToolCount == 1
	})
	if _, err := s.AgentSession(ctx, "parent-off"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("takipsiz üstün satırı oluştu: %v", err)
	}
	if len(sessionEvents(t, s, "parent-off")) != 0 {
		t.Fatal("takipsiz üstün alt ajan olayı saklandı")
	}
}

func TestTrackedSetIsLoadedFromTheStoreAtStart(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	now := time.Now().UTC()
	for _, id := range []string{"on", "off"} {
		if err = st.UpsertAgentSession(ctx, &domain.AgentSession{ID: id, Client: "claude", State: domain.AgentWorking, StartedAt: now, LastEventAt: now, StateSince: now}); err != nil {
			t.Fatal(err)
		}
	}
	if err = st.SetAgentTracking(ctx, "on", true, now); err != nil {
		t.Fatal(err)
	}
	if err = st.SetAgentTracking(ctx, "off", false, now); err != nil {
		t.Fatal(err)
	}
	m := NewManager(st, events.New(), Config{DataDir: dir, StopGrace: time.Second, PollInterval: time.Hour, AgentGit: fakeAgentGit})
	defer m.Close()
	if stats := m.AgentStats(); stats.Tracked != 1 {
		t.Fatalf("stats = %+v", stats)
	}
	_, _ = m.IngestAgentEvent("claude", toolHook("on", "Read", map[string]any{"file_path": "/a"}, nil))
	_, _ = m.IngestAgentEvent("claude", toolHook("off", "Read", map[string]any{"file_path": "/a"}, nil))
	eventually(t, "takipteki oturumun olayı", func() bool { return len(sessionEvents(t, st, "on")) == 1 })
	time.Sleep(300 * time.Millisecond)
	if len(sessionEvents(t, st, "off")) != 0 {
		t.Fatal("takipten çıkarılmış oturumun olayı saklandı")
	}
}

func TestSetAgentTrackedUpdatesTheGate(t *testing.T) {
	m, s, _ := agentGateManager(t, Config{})
	ctx := context.Background()
	if err := m.SetAgentTracked(ctx, "ghost", true); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bilinmeyen satır: %v", err)
	}
	_, _ = m.IngestAgentEvent("claude", trackPrompt("k1", "/agentshell:track"))
	eventually(t, "satır", func() bool { _, err := s.AgentSession(ctx, "k1"); return err == nil })
	if err := m.SetAgentTracked(ctx, "k1", false); err != nil {
		t.Fatal(err)
	}
	_, _ = m.IngestAgentEvent("claude", toolHook("k1", "Read", map[string]any{"file_path": "/a"}, nil))
	time.Sleep(300 * time.Millisecond)
	if len(sessionEvents(t, s, "k1")) != 0 {
		t.Fatal("takipten çıkarılan oturum olay yazdı")
	}
	if err := m.SetAgentTracked(ctx, "k1", true); err != nil {
		t.Fatal(err)
	}
	_, _ = m.IngestAgentEvent("claude", toolHook("k1", "Read", map[string]any{"file_path": "/a"}, nil))
	eventually(t, "yeniden takip", func() bool { return len(sessionEvents(t, s, "k1")) == 1 })
}

// dumpDatabase bütün tabloların bütün hücrelerini tek metne döker.
func dumpDatabase(t *testing.T, path string) string {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tables, err := db.Query(`SELECT name FROM sqlite_master WHERE type='table'`)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for tables.Next() {
		var name string
		_ = tables.Scan(&name)
		names = append(names, name)
	}
	tables.Close()
	var out strings.Builder
	for _, name := range names {
		rows, err := db.Query(`SELECT * FROM "` + name + `"`)
		if err != nil {
			t.Fatal(err)
		}
		columns, _ := rows.Columns()
		for rows.Next() {
			cells := make([]any, len(columns))
			pointers := make([]any, len(columns))
			for i := range cells {
				pointers[i] = &cells[i]
			}
			_ = rows.Scan(pointers...)
			out.WriteString(fmt.Sprintln(cells...))
		}
		rows.Close()
	}
	return out.String()
}

func TestPromptNeverStored(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	bus := events.New()
	feed, cancel := bus.Subscribe()
	defer cancel()
	m := NewManager(st, bus, Config{DataDir: dir, StopGrace: time.Second, PollInterval: time.Hour, AgentGit: fakeAgentGit, agentPaused: true})
	defer m.Close()
	const secret = "ÇOK-GİZLİ-İSTEM-METNİ-12345"
	_, _ = m.IngestAgentEvent("claude", trackPrompt("pp", "/agentshell:track"))
	normal := hook("pp", "UserPromptSubmit")
	normal.Prompt = secret
	normal.SessionTitle = "Başlık"
	command := trackPrompt("pp", "/agentshell:track "+secret)
	for _, h := range []agents.HookInput{normal, command} {
		if _, err = m.IngestAgentEvent("claude", h); err != nil {
			t.Fatal(err)
		}
	}
	// Kuyruktaki öğelerde istem hiç yoktur.
	var queued []agentItem
	for len(m.agent.queue) > 0 {
		queued = append(queued, <-m.agent.queue)
	}
	if len(queued) != 3 {
		t.Fatalf("kuyrukta %d öğe", len(queued))
	}
	for _, it := range queued {
		if it.h.Prompt != "" {
			t.Fatalf("kuyruk öğesi istemi taşıyor: %q", it.h.Prompt)
		}
		m.agent.queue <- it
	}
	m.resumeAgentWorker()
	eventually(t, "olaylar işlendi", func() bool {
		g, err := st.AgentSession(context.Background(), "pp")
		return err == nil && g.Title == "Başlık"
	})
	time.Sleep(500 * time.Millisecond)
	dump := dumpDatabase(t, filepath.Join(dir, "test.db"))
	if strings.Contains(dump, secret) || strings.Contains(dump, "/agentshell:track") {
		t.Fatalf("istem veritabanına yazılmış:\n%s", dump)
	}
	g, _ := st.AgentSession(context.Background(), "pp")
	raw, _ := json.Marshal(g)
	events2, _, _ := st.AgentEvents(context.Background(), "pp", "", 100)
	rawEvents, _ := json.Marshal(events2)
	if strings.Contains(string(raw)+string(rawEvents), secret) {
		t.Fatal("istem API biçiminde göründü")
	}
	for len(feed) > 0 {
		e := <-feed
		if b, _ := json.Marshal(e); strings.Contains(string(b), secret) {
			t.Fatalf("istem SSE'de: %s", b)
		}
	}
}

func TestIngestReadsTheModelFromTheTranscript(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	transcript := filepath.Join(t.TempDir(), "t.jsonl")
	lines := `{"type":"assistant","message":{"role":"assistant","model":"claude-sonnet-5-5","content":"x"}}` + "\n" + `{"type":"ai-title","aiTitle":"Başlık"}` + "\n"
	if err := os.WriteFile(transcript, []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	h := toolHook("s1", "Read", map[string]any{"file_path": "/a/b"}, nil)
	h.TranscriptPath = transcript
	_, _ = m.IngestAgentEvent("claude", h)
	eventually(t, "model okundu", func() bool {
		g, _ := s.AgentSession(context.Background(), "s1")
		return g.Model == "claude-sonnet-5-5" && g.Title == "Başlık"
	})
}

func appendLine(t *testing.T, path, line string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err = f.WriteString(line + "\n"); err != nil {
		t.Fatal(err)
	}
}

func sessionTitle(s *store.Store, id string) (string, string) {
	g, _ := s.AgentSession(context.Background(), id)
	return g.Title, g.TitleSource
}

func TestTitleWatcherPicksUpARenameWithoutAnyEventAndPublishesIt(t *testing.T) {
	m, s, bus := agentTestManager(t, Config{agentTitleWatch: 30 * time.Millisecond})
	feed, cancel := bus.Subscribe()
	defer cancel()
	transcript := filepath.Join(t.TempDir(), "t.jsonl")
	appendLine(t, transcript, `{"type":"custom-title","customTitle":"Birinci ad"}`)
	h := toolHook("s1", "Read", map[string]any{"file_path": "/a/b"}, nil)
	h.TranscriptPath = transcript
	_, _ = m.IngestAgentEvent("claude", h)
	eventually(t, "ilk başlık", func() bool { title, _ := sessionTitle(s, "s1"); return title == "Birinci ad" })
	for len(feed) > 0 {
		<-feed
	}

	// Kullanıcı Claude Code'da sohbeti yeniden adlandırır: hiçbir hook gelmez, yalnız konuşma dosyası değişir.
	appendLine(t, transcript, `{"type":"custom-title","customTitle":"İkinci ad"}`)
	eventually(t, "yeniden adlandırma izlendi", func() bool {
		title, source := sessionTitle(s, "s1")
		return title == "İkinci ad" && source == "custom"
	})
	published := false
	deadline := time.Now().Add(2 * time.Second)
	for !published && time.Now().Before(deadline) {
		select {
		case e := <-feed:
			if ids, ok := e.Data.(map[string]any)["session_ids"].([]string); e.Type == "agent" && ok && len(ids) == 1 && ids[0] == "s1" {
				published = true
			}
		case <-time.After(20 * time.Millisecond):
		}
	}
	if !published {
		t.Fatal("başlık değişimi agent olayı yayımlamadı")
	}

	// Üçüncü ad da yakalanır; sonradan gelen ai-title elle verilen adı ezmez.
	appendLine(t, transcript, `{"type":"custom-title","customTitle":"Üçüncü ad"}`)
	eventually(t, "ikinci yeniden adlandırma", func() bool { title, _ := sessionTitle(s, "s1"); return title == "Üçüncü ad" })
	appendLine(t, transcript, `{"type":"ai-title","aiTitle":"Yapay zeka başlığı"}`)
	time.Sleep(300 * time.Millisecond)
	if title, source := sessionTitle(s, "s1"); title != "Üçüncü ad" || source != "custom" {
		t.Fatalf("ai-title elle verilen adı ezdi: %q %q", title, source)
	}
}

func TestTitleWatcherAlsoFillsTheModelAndIgnoresUnchangedFiles(t *testing.T) {
	var reads atomic.Int64
	m, s, _ := agentTestManager(t, Config{agentTitleWatch: 20 * time.Millisecond, agentReadFacts: func(path string) (string, string, string) {
		reads.Add(1)
		return agents.ReadTranscriptFacts(path)
	}})
	transcript := filepath.Join(t.TempDir(), "t.jsonl")
	appendLine(t, transcript, `{"type":"ai-title","aiTitle":"Başlık"}`)
	h := toolHook("s1", "Read", map[string]any{"file_path": "/a/b"}, nil)
	h.TranscriptPath = transcript
	_, _ = m.IngestAgentEvent("claude", h)
	eventually(t, "başlık", func() bool { title, _ := sessionTitle(s, "s1"); return title == "Başlık" })
	appendLine(t, transcript, `{"type":"assistant","message":{"role":"assistant","model":"claude-sonnet-5-5","content":"x"}}`)
	eventually(t, "model izlendi", func() bool { g, _ := s.AgentSession(context.Background(), "s1"); return g.Model == "claude-sonnet-5-5" })
	// Dosya değişmedikçe yeniden okunmaz.
	time.Sleep(150 * time.Millisecond)
	settled := reads.Load()
	time.Sleep(300 * time.Millisecond)
	if reads.Load() != settled {
		t.Fatalf("değişmeyen dosya yeniden okundu: %d -> %d", settled, reads.Load())
	}
}

func TestTitleWatcherNeverReadsUntrackedEndedOrOldSessions(t *testing.T) {
	var mu sync.Mutex
	readPaths := map[string]int{}
	m, s, _ := agentGateManager(t, Config{agentTitleWatch: 20 * time.Millisecond, agentReadFacts: func(path string) (string, string, string) {
		mu.Lock()
		readPaths[filepath.Base(path)]++
		mu.Unlock()
		return agents.ReadTranscriptFacts(path)
	}})
	ctx := context.Background()
	dir := t.TempDir()
	now := time.Now().UTC()
	seed := func(id, state string, last time.Time) string {
		path := filepath.Join(dir, id+".jsonl")
		appendLine(t, path, `{"type":"custom-title","customTitle":"Ad `+id+`"}`)
		sess := domain.AgentSession{ID: id, Client: "claude", State: state, StartedAt: last, LastEventAt: last, StateSince: last, TranscriptPath: path}
		if state == domain.AgentEnded {
			sess.EndedAt = &last
		}
		if err := s.UpsertAgentSession(ctx, &sess); err != nil {
			t.Fatal(err)
		}
		if err := s.SetAgentTracking(ctx, id, true, now); err != nil {
			t.Fatal(err)
		}
		return path
	}
	seed("active", domain.AgentWorking, now)
	seed("untracked", domain.AgentWorking, now)
	seed("ended", domain.AgentEnded, now)
	seed("old", domain.AgentWorking, now.Add(-25*time.Hour))
	if err := s.SetAgentTracking(ctx, "untracked", false, now); err != nil {
		t.Fatal(err)
	}
	// Takipsiz oturumun konuşma dosyası bir FIFO: açılsaydı izleyici takılırdı; yoklanmamalı.
	fifo := filepath.Join(dir, "fifo.jsonl")
	if err := syscall.Mkfifo(fifo, 0o600); err == nil {
		fifoSession := domain.AgentSession{ID: "fifo-untracked", Client: "claude", State: domain.AgentWorking, StartedAt: now, LastEventAt: now, StateSince: now, TranscriptPath: fifo}
		if err = s.UpsertAgentSession(ctx, &fifoSession); err != nil {
			t.Fatal(err)
		}
		_ = s.SetAgentTracking(ctx, "fifo-untracked", false, now)
	}
	if err := s.SetAgentTracking(ctx, "active", true, now); err != nil {
		t.Fatal(err)
	}
	m.agent.markTracked("active")
	eventually(t, "etkin oturumun başlığı okundu", func() bool { title, _ := sessionTitle(s, "active"); return title == "Ad active" })
	time.Sleep(300 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	for _, name := range []string{"untracked.jsonl", "ended.jsonl", "old.jsonl", "fifo.jsonl"} {
		if readPaths[name] != 0 {
			t.Errorf("%s okundu (%d kez)", name, readPaths[name])
		}
	}
	if readPaths["active.jsonl"] == 0 {
		t.Error("takipteki etkin oturum okunmalıydı")
	}
	for _, id := range []string{"untracked", "ended", "old"} {
		if title, _ := sessionTitle(s, id); title != "" {
			t.Errorf("%s başlığı değişti: %q", id, title)
		}
	}
}

func TestTranscriptCustomTitleOverridesAStoredCustomOneButHookTitleStaysAuthoritative(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	transcript := filepath.Join(t.TempDir(), "t.jsonl")
	appendLine(t, transcript, `{"type":"custom-title","customTitle":"Dosyadaki ad"}`)
	// Hook session_title taşıyorsa o olayda hook'taki ad geçerlidir.
	prompt := hook("s1", "UserPromptSubmit")
	prompt.TranscriptPath, prompt.SessionTitle = transcript, "Hook'taki ad"
	_, _ = m.IngestAgentEvent("claude", prompt)
	eventually(t, "hook adı", func() bool { title, _ := sessionTitle(s, "s1"); return title == "Hook'taki ad" })
	// Hook adı yokken (sıradan olay) konuşma dosyasındaki elle verilmiş ad, saklanan elle verilmiş adın yerine geçer.
	appendLine(t, transcript, `{"type":"custom-title","customTitle":"Yeniden verilen ad"}`)
	read := toolHook("s1", "Read", map[string]any{"file_path": "/a/b"}, nil)
	read.TranscriptPath = transcript
	time.Sleep(20 * time.Millisecond)
	old := agentTitleRetry
	agentTitleRetry = time.Millisecond // model yok, bu yüzden kısa aralık geçerli
	defer func() { agentTitleRetry = old }()
	_, _ = m.IngestAgentEvent("claude", read)
	eventually(t, "dosyadaki ad", func() bool {
		title, source := sessionTitle(s, "s1")
		return title == "Yeniden verilen ad" && source == "custom"
	})
}

// fillQueue duraklatılmış işçinin kuyruğunu doldurur (agentTestManager ile agentPaused kullanılmalı).
func fillQueue(t *testing.T, m *Manager) {
	t.Helper()
	for i := 0; len(m.agent.queue) < cap(m.agent.queue); i++ {
		m.agent.queue <- agentItem{client: "claude", h: toolHook("s1", "Read", map[string]any{"file_path": fmt.Sprintf("/a/%d", i)}, nil), at: time.Now()}
	}
}

func TestUntrackIsWrittenSynchronouslyEvenWhenTheQueueIsFull(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{agentPaused: true})
	ctx := context.Background()
	now := time.Now().UTC()
	if err := s.UpsertAgentSession(ctx, &domain.AgentSession{ID: "s1", Client: "claude", State: domain.AgentWorking, StartedAt: now, LastEventAt: now, StateSince: now}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetAgentTracking(ctx, "s1", true, now); err != nil {
		t.Fatal(err)
	}
	fillQueue(t, m)
	begin := time.Now()
	text, err := m.IngestAgentEvent("claude", trackPrompt("s1", "/agentshell:untrack"))
	if err != nil || text != "AgentShell: bu sohbet takipten çıkarıldı · s1" {
		t.Fatalf("text=%q err=%v", text, err)
	}
	// İşçi hiç çalışmadan (kuyruk dolu, duraklatılmış) bayrak veritabanına yazılmış olmalı.
	if got, _ := s.AgentSession(ctx, "s1"); got.Tracked || got.UntrackedAt == nil {
		t.Fatalf("takipten çıkarma kuyruğa bağlı kalmamalı: %+v", got)
	}
	if d := time.Since(begin); d > 3*time.Second {
		t.Fatalf("istek %v sürdü", d)
	}
	// Yeniden takip de aynı şekilde eşzamanlı yazılır.
	if _, err = m.IngestAgentEvent("claude", trackPrompt("s1", "/agentshell:track")); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.AgentSession(ctx, "s1"); !got.Tracked {
		t.Fatalf("takip kuyruğa bağlı kalmamalı: %+v", got)
	}
}

func TestUntrackSurvivesARestart(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	m := NewManager(st, events.New(), Config{DataDir: dir, StopGrace: time.Second, PollInterval: time.Hour, AgentGit: fakeAgentGit, agentPaused: true})
	_, _ = m.IngestAgentEvent("claude", trackPrompt("rs", "/agentshell:track"))
	m.resumeAgentWorker()
	eventually(t, "satır oluştu", func() bool { g, err := st.AgentSession(ctx, "rs"); return err == nil && g.Tracked })
	// İşçi çalışmıyormuş gibi: yeni bir yönetici, eski olay kuyrukta kalmışken çıkarma yazılır.
	m.Close()
	m = NewManager(st, events.New(), Config{DataDir: dir, StopGrace: time.Second, PollInterval: time.Hour, AgentGit: fakeAgentGit, agentPaused: true})
	if _, err = m.IngestAgentEvent("claude", trackPrompt("rs", "/agentshell:untrack")); err != nil {
		t.Fatal(err)
	}
	m.Close() // işçi hiç çalışmadı; bayrak yalnız eşzamanlı yazımla kalıcı olabilir

	m = NewManager(st, events.New(), Config{DataDir: dir, StopGrace: time.Second, PollInterval: time.Hour, AgentGit: fakeAgentGit})
	defer m.Close()
	if stats := m.AgentStats(); stats.Tracked != 0 {
		t.Fatalf("yeniden başlatma takipten çıkarılmış oturumu geri getirdi: %+v", stats)
	}
	_, _ = m.IngestAgentEvent("claude", toolHook("rs", "Read", map[string]any{"file_path": "/a/b"}, nil))
	time.Sleep(400 * time.Millisecond)
	if n := len(sessionEvents(t, st, "rs")); n != 0 {
		t.Fatalf("takipten çıkarılmış oturumun olayı saklandı: %d", n)
	}
}

func TestTrackFollowedQuicklyByUntrackDoesNotLeaveATrackedRow(t *testing.T) {
	m, s, _ := agentGateManager(t, Config{agentPaused: true})
	_, _ = m.IngestAgentEvent("claude", trackPrompt("race", "/agentshell:track"))
	_, _ = m.IngestAgentEvent("claude", trackPrompt("race", "/agentshell:untrack"))
	m.resumeAgentWorker()
	time.Sleep(500 * time.Millisecond)
	if g, err := s.AgentSession(context.Background(), "race"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("takip sonra bırakma: satır oluşmamalı ya da takipsiz olmalı: %+v %v", g, err)
	}
	if ids, _ := s.TrackedAgentSessionIDs(context.Background()); len(ids) != 0 {
		t.Fatalf("takipte oturum kalmamalı: %v", ids)
	}
}

func TestATrackCommandWaitsForQueueSpaceInsteadOfBeingDropped(t *testing.T) {
	m, s, _ := agentGateManager(t, Config{agentPaused: true})
	fillQueue(t, m)
	done := make(chan struct{})
	go func() {
		_, _ = m.IngestAgentEvent("claude", trackPrompt("wait-1", "/agentshell:track"))
		close(done)
	}()
	select {
	case <-done:
		t.Fatal("kuyruk doluyken izleme komutu beklemeden döndü")
	case <-time.After(300 * time.Millisecond): // 20 ms'lik eski bekleme çoktan dolmuş olurdu
	}
	m.resumeAgentWorker() // işçi boşaltmaya başlar, komut kuyruğa girer
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("izleme komutu kuyruk boşalınca bile girmedi")
	}
	eventually(t, "satır oluştu", func() bool { g, err := s.AgentSession(context.Background(), "wait-1"); return err == nil && g.Tracked })
	if m.AgentStats().Dropped != 0 {
		t.Fatalf("izleme komutu düşürüldü: %+v", m.AgentStats())
	}
}

func TestDuplicateToolEventsAreStoredOnce(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	call := toolHook("s1", "Read", map[string]any{"file_path": "/a/b"}, nil)
	call.ToolUseID = "toolu_01ABC"
	sub := toolHook("s1", "Read", map[string]any{"file_path": "/a/c"}, nil)
	sub.ToolUseID, sub.AgentID, sub.AgentType = "toolu_01SUB", "a1", "Explore"
	other := toolHook("s1", "Read", map[string]any{"file_path": "/a/d"}, nil)
	other.ToolUseID = "toolu_01ABC" // aynı araç kimliği ama başka olay adı: ayrı olay
	other.HookEventName = "PostToolUseFailure"
	noID := toolHook("s1", "Read", map[string]any{"file_path": "/a/e"}, nil) // kimliksiz olaylar elenmez
	for _, h := range []agents.HookInput{call, call, sub, sub, other, noID, noID} {
		if _, err := m.IngestAgentEvent("claude", h); err != nil {
			t.Fatal(err)
		}
	}
	eventually(t, "olaylar yazıldı", func() bool { return len(sessionEvents(t, s, "s1")) >= 5 })
	time.Sleep(300 * time.Millisecond)
	if n := len(sessionEvents(t, s, "s1")); n != 5 {
		t.Fatalf("%d olay yazıldı, beklenen 5 (iki yinelenen elendi, kimliksizler korundu)", n)
	}
	if g, _ := s.AgentSession(context.Background(), "s1"); len(g.Subagents) != 1 || g.Subagents[0].ToolCount != 1 {
		t.Fatalf("yinelenen olay alt ajan sayacını şişirdi: %+v", g.Subagents)
	}
	// Başka oturumda aynı araç kimliği ayrı sayılır.
	again := call
	again.SessionID = "s2"
	_, _ = m.IngestAgentEvent("claude", again)
	eventually(t, "ikinci oturumun olayı", func() bool { return len(sessionEvents(t, s, "s2")) == 1 })
}

func TestAgentGateCountsIgnoredEventsAndLetsTrackedOnesAndCommandsThrough(t *testing.T) {
	m, _, _ := agentTestManager(t, Config{})
	if !m.AgentGate("s1", "PostToolUse", "") {
		t.Error("takipteki oturum geçmeli")
	}
	if !m.AgentGate("stranger", "UserPromptSubmit", "/agentshell:track") || !m.AgentGate("stranger", "UserPromptSubmit", " /agentshell:untrack bir şey") {
		t.Error("izleme komutu takipsiz oturumdan da geçmeli")
	}
	if m.AgentGate("stranger", "PostToolUse", "/agentshell:track") || m.AgentGate("stranger", "UserPromptSubmit", "sıradan istem") {
		t.Error("takipsiz oturumun diğer olayları geçmemeli (istem yalnız UserPromptSubmit'te komut sayılır)")
	}
	if stats := m.AgentStats(); stats.Ignored != 2 || stats.Received != 0 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestIngestSeparatesAgentShellsOwnBrowserTargetFromOtherLocalApps(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{AgentSelfAddr: "127.0.0.1:4242"})
	nav := func(url string) agents.HookInput {
		return toolHook("s1", "mcp__plugin_playwright_playwright__browser_navigate", map[string]any{"url": url}, nil)
	}
	_, _ = m.IngestAgentEvent("claude", nav("http://127.0.0.1:4242/api/agents"))
	_, _ = m.IngestAgentEvent("claude", nav("http://localhost:6006/otel"))
	eventually(t, "iki olay", func() bool { return len(sessionEvents(t, s, "s1")) == 2 })
	count := map[string]int{}
	for _, e := range sessionEvents(t, s, "s1") {
		count[e.Kind]++
	}
	if count[domain.EventKindActivity] != 1 || count[domain.EventKindBrowserTest] != 1 {
		t.Fatalf("türler = %v", count)
	}
}

// Bağ çözücü testleri

func editHook(session, path string) agents.HookInput {
	return toolHook(session, "Edit", map[string]any{"file_path": path, "old_string": "a", "new_string": "b"}, nil)
}

func currentLink(t *testing.T, s *store.Store, session string) (domain.WorkItemLink, bool) {
	t.Helper()
	link, err := s.CurrentWorkItemLink(context.Background(), session)
	if errors.Is(err, store.ErrNotFound) {
		return domain.WorkItemLink{}, false
	}
	if err != nil {
		t.Fatal(err)
	}
	return link, true
}

func sessionWorkItem(s *store.Store, id string) string {
	g, _ := s.AgentSession(context.Background(), id)
	return g.WorkItem
}

func TestSharedCheckoutReadDoesNotLink(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	ctx := context.Background()
	// Başkasının dalındaki paylaşılan checkout'ta yalnız okuma, arama ve cd: bağ kurulmaz.
	for _, h := range []agents.HookInput{
		toolHook("s1", "Read", map[string]any{"file_path": "/shared/src/a.go"}, nil),
		toolHook("s1", "Grep", map[string]any{"path": "/shared", "pattern": "x"}, nil),
		toolHook("s1", "Bash", map[string]any{"command": "cd /shared && git status && git log --oneline"}, nil),
	} {
		_, _ = m.IngestAgentEvent("claude", h)
	}
	eventually(t, "olaylar işlendi", func() bool { return len(sessionEvents(t, s, "s1")) == 3 })
	if link, ok := currentLink(t, s, "s1"); ok {
		t.Fatalf("okuma bağ kurmamalı: %+v", link)
	}
	if g, _ := s.AgentSession(ctx, "s1"); g.WorkItem != "" || g.RepoRoot != "/shared" || g.Branch != "feature/HOT-41156-encoin-payment" {
		t.Fatalf("repo görünür kalmalı, iş maddesi boş olmalı: %+v", g)
	}
	for _, e := range sessionEvents(t, s, "s1") {
		if e.WorkItem != "" {
			t.Errorf("olay iş maddesi taşımamalı: %+v", e)
		}
	}
	// Aynı repoda bir Edit bağ kurar.
	_, _ = m.IngestAgentEvent("claude", editHook("s1", "/shared/src/a.go"))
	eventually(t, "bağ kuruldu", func() bool { _, ok := currentLink(t, s, "s1"); return ok })
	link, _ := currentLink(t, s, "s1")
	if link.Key != "HOT-41156" || link.Source != "branch" || sessionWorkItem(s, "s1") != "HOT-41156" {
		t.Fatalf("yazma bağlamalı: %+v", link)
	}
	if item, err := s.WorkItem(ctx, "HOT-41156"); err != nil || item.Key != "HOT-41156" {
		t.Fatalf("bağlanan anahtar için madde satırı oluşmalı: %+v %v", item, err)
	}
	eventually(t, "yazan olay yazıldı", func() bool { return len(sessionEvents(t, s, "s1")) == 4 })
	if newest := sessionEvents(t, s, "s1")[0]; newest.WorkItem != "HOT-41156" {
		t.Fatalf("yeni olay açık bağı taşımalı: %+v", newest)
	}
}

func TestWriteDetectionCoversGitCommandsAndOtherWriteTools(t *testing.T) {
	cases := []struct {
		name string
		in   agents.HookInput
		link bool
	}{
		{"edit", editHook("w", "/repo/a.go"), true},
		{"write", toolHook("w", "Write", map[string]any{"file_path": "/repo/new.go", "content": "x"}, nil), true},
		{"notebook edit", toolHook("w", "NotebookEdit", map[string]any{"file_path": "/repo/n.ipynb"}, nil), true},
		{"git commit", toolHook("w", "Bash", map[string]any{"command": "cd /repo && git commit -m x"}, map[string]any{"stdout": "[feature/HOT-38017-x abc123d] x\n"}), true},
		{"git checkout", toolHook("w", "Bash", map[string]any{"command": "git -C /repo checkout feature/y"}, nil), true},
		{"agentshell run git push", toolHook("w", "mcp__agentshell__run", map[string]any{"command": "git push", "cwd": "/repo"}, nil), true},
		{"git worktree add", toolHook("w", "Bash", map[string]any{"command": "cd /repo && git worktree add ../x"}, nil), true},
		{"quoted git commit is not a write", toolHook("w", "Bash", map[string]any{"command": `cd /repo && echo "git commit"`}, nil), false},
		{"git status is not a write", toolHook("w", "Bash", map[string]any{"command": "cd /repo && git status"}, nil), false},
		{"write outside any repo", editHook("w", "/tmp/plain/a.go"), false},
		{"read", toolHook("w", "Read", map[string]any{"file_path": "/repo/a.go"}, nil), false},
	}
	for _, c := range cases {
		m, s, _ := agentGateManager(t, Config{})
		m.agent.markTracked("w")
		_, _ = m.IngestAgentEvent("claude", trackPrompt("w", "/agentshell:track"))
		_, _ = m.IngestAgentEvent("claude", c.in)
		eventually(t, c.name+": olay işlendi", func() bool { return len(sessionEvents(t, s, "w")) == 1 })
		link, ok := currentLink(t, s, "w")
		if ok != c.link || (ok && link.Key != "HOT-38017") {
			t.Errorf("%s: bağ=%v (%+v), beklenen %v", c.name, ok, link, c.link)
		}
	}
}

func TestTitleKeyWins(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	ctx := context.Background()
	// Yazılan repo başka bir maddede (HOT-38017) ama başlık HOT-40499 diyor: başlık kazanır.
	prompt := hook("s1", "UserPromptSubmit")
	prompt.SessionTitle = "HOT-40499 Misafir badge MR'ları"
	_, _ = m.IngestAgentEvent("claude", prompt)
	_, _ = m.IngestAgentEvent("claude", editHook("s1", "/repo/a.go"))
	eventually(t, "bağ kuruldu", func() bool { l, ok := currentLink(t, s, "s1"); return ok && l.Key == "HOT-40499" })
	link, _ := currentLink(t, s, "s1")
	if link.Source != "title" || sessionWorkItem(s, "s1") != "HOT-40499" {
		t.Fatalf("link = %+v", link)
	}
	eventually(t, "olay yazıldı", func() bool { return len(sessionEvents(t, s, "s1")) == 1 })
	if e := sessionEvents(t, s, "s1")[0]; e.WorkItem != "HOT-40499" {
		t.Fatalf("event = %+v", e)
	}
	_ = ctx
}

func TestLinkRangesAcrossChanges(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	ctx := context.Background()
	count := func() int { return len(sessionEvents(t, s, "s1")) }
	waitEvents := func(n int) { eventually(t, "olaylar", func() bool { return count() == n }) }

	// 1) Branş bağı: /repo yazılır.
	_, _ = m.IngestAgentEvent("claude", editHook("s1", "/repo/a.go"))
	waitEvents(1)
	// 2) Başlık anahtarı değişir: önceki bağ kapanır, başlık bağı açılır.
	title := hook("s1", "UserPromptSubmit")
	title.SessionTitle = "HOT-50 yeni başlık"
	_, _ = m.IngestAgentEvent("claude", title)
	_, _ = m.IngestAgentEvent("claude", toolHook("s1", "Read", map[string]any{"file_path": "/other/x"}, nil))
	waitEvents(2)
	// 3) Açık bağ: başlıktan da üstündür.
	if err := m.SetExplicitWorkItem(ctx, "s1", "HOT-60"); err != nil {
		t.Fatal(err)
	}
	_, _ = m.IngestAgentEvent("claude", toolHook("s1", "Read", map[string]any{"file_path": "/other/y"}, nil))
	waitEvents(3)
	// 4) Açık bağ temizlenir: çözücüye (başlık) geri dönülür.
	if err := m.SetExplicitWorkItem(ctx, "s1", ""); err != nil {
		t.Fatal(err)
	}
	_, _ = m.IngestAgentEvent("claude", toolHook("s1", "Read", map[string]any{"file_path": "/other/z"}, nil))
	waitEvents(4)

	var spans []string
	for _, key := range []string{"HOT-38017", "HOT-50", "HOT-60"} {
		links, _ := s.WorkItemLinks(ctx, key)
		for _, l := range links {
			state := "açık"
			if l.To != nil {
				state = "kapalı"
			}
			spans = append(spans, l.Key+"/"+l.Source+"/"+state)
		}
	}
	// HOT-50 başlık bağı iki ayrı aralıktır (açık bağdan önce ve sonra); en sonuncusu açıktır.
	want := []string{"HOT-38017/branch/kapalı", "HOT-50/title/kapalı", "HOT-50/title/açık", "HOT-60/explicit/kapalı"}
	if strings.Join(spans, ",") != strings.Join(want, ",") {
		t.Fatalf("bağ aralıkları = %v, beklenen %v", spans, want)
	}
	if cur, _ := currentLink(t, s, "s1"); cur.Key != "HOT-50" || cur.Source != "title" || sessionWorkItem(s, "s1") != "HOT-50" {
		t.Fatalf("güncel bağ = %+v", cur)
	}
	// Eski olaylar kendi maddesini korur.
	got := map[string]int{}
	for _, e := range sessionEvents(t, s, "s1") {
		got[e.WorkItem]++
	}
	if got["HOT-38017"] != 1 || got["HOT-50"] != 2 || got["HOT-60"] != 1 {
		t.Fatalf("olayların maddeleri = %v", got)
	}
}

func TestExplicitReattributesEmptyEvents(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	ctx := context.Background()
	// İki olay maddesiz (okuma), biri başka bir maddeye (yazma, HOT-38017) ait.
	_, _ = m.IngestAgentEvent("claude", toolHook("s1", "Read", map[string]any{"file_path": "/other/a"}, nil))
	_, _ = m.IngestAgentEvent("claude", toolHook("s1", "Read", map[string]any{"file_path": "/other/b"}, nil))
	eventually(t, "iki olay", func() bool { return len(sessionEvents(t, s, "s1")) == 2 })
	_, _ = m.IngestAgentEvent("claude", editHook("s1", "/repo/a.go"))
	eventually(t, "üçüncü olay", func() bool { return len(sessionEvents(t, s, "s1")) == 3 })
	if err := m.SetExplicitWorkItem(ctx, "s1", "HOT-77"); err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, e := range sessionEvents(t, s, "s1") {
		counts[e.WorkItem]++
	}
	if counts["HOT-77"] != 2 || counts["HOT-38017"] != 1 || counts[""] != 0 {
		t.Fatalf("boş olaylar HOT-77'ye taşınmalı, HOT-38017 kalmalı: %v", counts)
	}
	if link, ok := currentLink(t, s, "s1"); !ok || link.Key != "HOT-77" || link.Source != "explicit" || sessionWorkItem(s, "s1") != "HOT-77" {
		t.Fatalf("link = %+v", link)
	}
	if item, err := s.WorkItem(ctx, "HOT-77"); err != nil || item.Key != "HOT-77" {
		t.Fatalf("madde satırı oluşmalı: %+v %v", item, err)
	}
	// Açık bağ sonraki yazmalarla değişmez.
	_, _ = m.IngestAgentEvent("claude", editHook("s1", "/shared/x.go"))
	eventually(t, "dördüncü olay", func() bool { return len(sessionEvents(t, s, "s1")) == 4 })
	if link, _ := currentLink(t, s, "s1"); link.Key != "HOT-77" || link.Source != "explicit" {
		t.Fatalf("açık bağ kalmalı: %+v", link)
	}
	// Geçersiz anahtar ve bilinmeyen oturum reddedilir.
	if err := m.SetExplicitWorkItem(ctx, "s1", "bozuk anahtar"); !errors.Is(err, ErrInvalidWorkItemKey) {
		t.Fatalf("geçersiz anahtar: %v", err)
	}
	if err := m.SetExplicitWorkItem(ctx, "ghost", "HOT-1"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bilinmeyen oturum: %v", err)
	}
}

func TestLastCommitMessageAndWorktreeFolderLinkWhenBranchHasNoKey(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	// Dalı anahtarsız bir worktree'de yazma: klasör adındaki anahtar.
	_, _ = m.IngestAgentEvent("claude", editHook("s1", "/wt/HOT-5-wt/a.go"))
	eventually(t, "worktree bağı", func() bool { l, ok := currentLink(t, s, "s1"); return ok && l.Key == "HOT-5" && l.Source == "worktree" })
	// Anahtarsız repoda commit worktree bağını bozmaz (anahtarsız yazma atlanır).
	commit := toolHook("s1", "Bash", map[string]any{"command": "cd /other && git commit -F /tmp/msg.txt"}, map[string]any{"stdout": "[master a1b2c3d] HOT-1: fix\n 1 file changed\n"})
	_, _ = m.IngestAgentEvent("claude", commit)
	eventually(t, "iki olay", func() bool { return len(sessionEvents(t, s, "s1")) == 2 })
	if l, _ := currentLink(t, s, "s1"); l.Key != "HOT-5" || l.Source != "worktree" {
		t.Fatalf("worktree bağı kalmalı: %+v", l)
	}
	// Dal ya da worktree anahtarı veren yazılmış repo yokken commit mesajındaki anahtar commit bağı olur.
	_, _ = m.IngestAgentEvent("claude", toolHook("s2", "Bash", map[string]any{"command": "cd /other && git commit -F /tmp/msg.txt"}, map[string]any{"stdout": "[master a1b2c3d] HOT-1: fix\n 1 file changed\n"}))
	eventually(t, "commit bağı", func() bool { l, ok := currentLink(t, s, "s2"); return ok && l.Key == "HOT-1" && l.Source == "commit" })
}

func TestQuietCommitTakesItsSubjectFromTheRepo(t *testing.T) {
	age := time.Duration(0)
	m, s, _ := agentTestManager(t, Config{AgentGit: func(dir string, args ...string) (string, error) {
		if args[0] == "log" && dir == "/repo" {
			return fmt.Sprintf("%d HOT-1: konu", time.Now().Add(-age).Unix()), nil
		}
		return fakeAgentGit(dir, args...)
	}})
	command := "python3 - <<'PY'\nimport json\nPY\ncd /repo && git commit -q -F /tmp/m.txt"
	summary := func(session string) string {
		_, _ = m.IngestAgentEvent("claude", toolHook(session, "Bash", map[string]any{"command": command}, map[string]any{"stdout": ""}))
		eventually(t, "commit olayı", func() bool { return len(sessionEvents(t, s, session)) == 1 })
		return sessionEvents(t, s, session)[0].Summary
	}
	if got := summary("s1"); got != "Commit: HOT-1: konu" {
		t.Errorf("özet = %q", got)
	}
	age = time.Minute // komut commit atmadıysa önceki commit onun sayılmaz
	if got := summary("s2"); got != "Commit" {
		t.Errorf("eski commit: %q", got)
	}
}

func TestMentionLinkComesFromTheRuntimeOwnedSeam(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	// Görev 18 Jira okumalarını bu tohumdan besler; yazma ya da başka kaynak yoksa mention bağı kurulur ("tahmini").
	m.agent.recordJiraRead("s1", "HOT-8", time.Now())
	m.agent.recordJiraRead("s1", "HOT-8", time.Now())
	m.agent.recordJiraRead("s1", "HOT-9", time.Now())
	_, _ = m.IngestAgentEvent("claude", toolHook("s1", "Read", map[string]any{"file_path": "/other/a"}, nil))
	eventually(t, "mention bağı", func() bool { l, ok := currentLink(t, s, "s1"); return ok && l.Key == "HOT-8" && l.Source == "mention" })
	// Daha güçlü bir kaynak (yazılan reponun dalı) gelince mention'ın yerini alır.
	_, _ = m.IngestAgentEvent("claude", editHook("s1", "/repo/a.go"))
	eventually(t, "dal bağı", func() bool {
		l, ok := currentLink(t, s, "s1")
		return ok && l.Key == "HOT-38017" && l.Source == "branch"
	})
	// Bir saatten eski okumalar sayılmaz.
	old := time.Now().Add(-2 * time.Hour)
	m.agent.recordJiraRead("s2", "HOT-5", old)
	_, _ = m.IngestAgentEvent("claude", toolHook("s2", "Read", map[string]any{"file_path": "/other/a"}, nil))
	eventually(t, "s2 olayı", func() bool { return len(sessionEvents(t, s, "s2")) == 1 })
	if _, ok := currentLink(t, s, "s2"); ok {
		t.Fatal("bir saatten eski okuma bağ kurmamalı")
	}
}

func TestStartupRecomputesLinksForTrackedSessionsUnderTheNewRules(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	now := time.Now().UTC()
	// Eski kurallarla yanlış bağlanmış oturum: yalnız okuma, başlığında anahtar yok, work_item paylaşılan checkout'un dalından gelmiş.
	mislinked := domain.AgentSession{ID: "aee19268", Client: "claude", Title: "wingie sms whatsapp AgentShell sohbet takibi", State: domain.AgentWorking, StartedAt: now, LastEventAt: now, StateSince: now, WorkItem: "HOT-41156"}
	if err = st.UpsertAgentSession(ctx, &mislinked); err != nil {
		t.Fatal(err)
	}
	if err = st.SetAgentTracking(ctx, "aee19268", true, now); err != nil {
		t.Fatal(err)
	}
	if err = st.UpsertAgentSessionRepo(ctx, "aee19268", domain.AgentSessionRepo{RepoRoot: "/shared", Branch: "feature/HOT-41156-encoin-payment", LastSeenAt: now}); err != nil {
		t.Fatal(err)
	}
	// Başlığında anahtar olan oturum açılışta başlık bağını alır; takipsiz oturuma dokunulmaz.
	titled := domain.AgentSession{ID: "titled", Client: "claude", Title: "HOT-38017 yatak", State: domain.AgentWorking, StartedAt: now, LastEventAt: now, StateSince: now}
	if err = st.UpsertAgentSession(ctx, &titled); err != nil {
		t.Fatal(err)
	}
	if err = st.SetAgentTracking(ctx, "titled", true, now); err != nil {
		t.Fatal(err)
	}
	untracked := domain.AgentSession{ID: "off", Client: "claude", Title: "HOT-1 izlenmeyen", State: domain.AgentWorking, StartedAt: now, LastEventAt: now, StateSince: now, WorkItem: "OLD-1"}
	if err = st.UpsertAgentSession(ctx, &untracked); err != nil {
		t.Fatal(err)
	}
	m := NewManager(st, events.New(), Config{DataDir: dir, StopGrace: time.Second, PollInterval: time.Hour, AgentGit: fakeAgentGit})
	defer m.Close()
	eventually(t, "açılış yeniden hesabı", func() bool {
		return sessionWorkItem(st, "titled") == "HOT-38017" && sessionWorkItem(st, "aee19268") == ""
	})
	if link, ok := currentLink(t, st, "aee19268"); ok {
		t.Fatalf("paylaşılan checkout'u okuyan oturumun dal bağı olmamalı: %+v", link)
	}
	if link, _ := currentLink(t, st, "titled"); link.Key != "HOT-38017" || link.Source != "title" {
		t.Fatalf("titled = %+v", link)
	}
	if got := sessionWorkItem(st, "off"); got != "OLD-1" {
		t.Fatalf("takipsiz oturuma dokunulmamalı: %q", got)
	}
	if _, ok := currentLink(t, st, "off"); ok {
		t.Fatal("takipsiz oturum için bağ açıldı")
	}
}

// Commit iletisi ve Jira okumaları süreç belleğindedir; yeniden başlatınca kalıcı olaylardan yeniden kurulur. Çözücü tek doğruluk kaynağı kalır: açılıştan sonra gelen ilk araç olayı da
// commit ve mention bağlarını kapatmaz; bir saatten eski okuma ise yeniden başlatma olmasa da kapanacağı gibi kapanır. Kalıcı kanıtı olmayan dal bağı da kapanır.
func TestRestartRebuildsLinkEvidenceFromPersistedEvents(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	now := time.Now().UTC()
	seq := 0
	seed := func(id, key, source string) {
		t.Helper()
		session := domain.AgentSession{ID: id, Client: "claude", Title: "anahtarsız " + id, State: domain.AgentWorking, StartedAt: now.Add(-3 * time.Hour), LastEventAt: now, StateSince: now, WorkItem: key}
		if err = st.UpsertAgentSession(ctx, &session); err != nil {
			t.Fatal(err)
		}
		if err = st.SetAgentTracking(ctx, id, true, now.Add(-3*time.Hour)); err != nil {
			t.Fatal(err)
		}
		if _, err = st.OpenWorkItemLink(ctx, id, key, source, now.Add(-2*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	persist := func(id string, at time.Time, kind, tool string, refs map[string]any) {
		t.Helper()
		seq++
		if err = st.InsertAgentEvents(ctx, []domain.AgentEvent{{ID: fmt.Sprintf("seed-%03d", seq), SessionID: id, At: at, HookEvent: "PostToolUse", ToolName: tool, OK: true, Kind: kind, Summary: kind, Refs: refs, WorkItem: ""}}); err != nil {
			t.Fatal(err)
		}
	}
	seed("by-commit", "HOT-1", domain.LinkSourceCommit)
	persist("by-commit", now.Add(-30*time.Minute), domain.EventKindCommit, "Bash", map[string]any{"message": "HOT-1 yatak kolonları"})
	seed("by-mention", "HOT-2", domain.LinkSourceMention)
	persist("by-mention", now.Add(-10*time.Minute), domain.EventKindActivity, "mcp__weg-jira__jira_get_issue", map[string]any{"jira_key": "HOT-2"})
	seed("old-mention", "HOT-3", domain.LinkSourceMention)
	persist("old-mention", now.Add(-2*time.Hour), domain.EventKindActivity, "mcp__weg-jira__jira_get_issue", map[string]any{"jira_key": "HOT-3"})
	seed("by-branch", "HOT-4", domain.LinkSourceBranch) // dalı anahtar vermiyor, başka kanıt yok

	m := NewManager(st, events.New(), Config{DataDir: dir, StopGrace: time.Second, PollInterval: time.Hour, AgentGit: fakeAgentGit})
	defer m.Close()
	// Açılış geçişi bitti: kanıtsız bağlar kapandı.
	eventually(t, "açılış geçişi", func() bool { _, open := currentLink(t, st, "by-branch"); _, oldOpen := currentLink(t, st, "old-mention"); return !open && !oldOpen })
	// Her oturum yeni bir araç olayı alır (olay, bağı yeniden hesaplatır).
	for _, id := range []string{"by-commit", "by-mention", "old-mention", "by-branch"} {
		_, _ = m.IngestAgentEvent("claude", toolHook(id, "Read", map[string]any{"file_path": "/other/a"}, nil))
	}
	for id, want := range map[string]int{"by-commit": 2, "by-mention": 2, "old-mention": 2, "by-branch": 1} { // tohumlanan olay + yeni araç olayı
		eventually(t, id+" olayı", func() bool { return len(sessionEvents(t, st, id)) >= want })
	}
	for id, key := range map[string]string{"by-commit": "HOT-1", "by-mention": "HOT-2"} {
		if link, ok := currentLink(t, st, id); !ok || link.Key != key {
			t.Errorf("%s: açılış ve sonraki olaydan sonra bağ açık kalmalı: %+v ok=%v", id, link, ok)
		}
		if got := sessionWorkItem(st, id); got != key {
			t.Errorf("%s: session.work_item %q, beklenen %q", id, got, key)
		}
	}
	for _, id := range []string{"old-mention", "by-branch"} {
		if link, ok := currentLink(t, st, id); ok {
			t.Errorf("%s: kanıtı olmayan ya da süresi dolmuş bağ kapanmalı: %+v", id, link)
		}
	}
}

// Okuma kanıtı yeniden başlatmada olaylardan kurulabilsin diye okunan anahtar olayın refs'ine yazılır.
func TestJiraReadEventCarriesTheKeyForEvidenceRebuild(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	_, _ = m.IngestAgentEvent("claude", jiraFixture(t, "post_tool_use_jira_get_issue.json"))
	eventually(t, "olay", func() bool { return len(sessionEvents(t, s, "s1")) == 1 })
	if got := sessionEvents(t, s, "s1")[0].Refs["jira_key"]; got != "HOT-40968" {
		t.Fatalf("refs.jira_key = %v", got)
	}
	reads, err := s.SessionJiraReads(context.Background(), "s1", time.Now().Add(-time.Hour))
	if err != nil || len(reads) != 1 || reads[0].Key != "HOT-40968" {
		t.Fatalf("reads = %+v err=%v", reads, err)
	}
}

// Kanıt okuması veritabanına gider; olayı çok olan bir oturumun okuması linkMu'yu tutmamalı (bağ hesabı ve SetExplicitWorkItem beklemesin).
func TestEvidenceReadDoesNotHoldTheLinkLock(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	now := time.Now().UTC()
	session := domain.AgentSession{ID: "busy", Client: "claude", Title: "anahtarsız", State: domain.AgentWorking, StartedAt: now.Add(-time.Hour), LastEventAt: now, StateSince: now}
	if err = st.UpsertAgentSession(ctx, &session); err != nil {
		t.Fatal(err)
	}
	batch := make([]domain.AgentEvent, 0, 3000)
	for i := 0; i < 3000; i++ {
		batch = append(batch, domain.AgentEvent{ID: fmt.Sprintf("noise-%05d", i), SessionID: "busy", At: now.Add(-time.Duration(i) * time.Second), HookEvent: "PostToolUse", ToolName: "Read", OK: true, Kind: domain.EventKindActivity, Summary: "Read"})
	}
	batch = append(batch,
		domain.AgentEvent{ID: "commit-1", SessionID: "busy", At: now.Add(-4 * time.Hour), HookEvent: "PostToolUse", ToolName: "Bash", OK: true, Kind: domain.EventKindCommit, Summary: "Commit", Refs: map[string]any{"message": "HOT-8 eski commit"}},
		domain.AgentEvent{ID: "read-1", SessionID: "busy", At: now.Add(-5 * time.Minute), HookEvent: "PostToolUse", ToolName: "mcp__weg-jira__jira_get_issue", OK: true, Kind: domain.EventKindActivity, Summary: "jira_get_issue", Refs: map[string]any{"jira_key": "HOT-9"}})
	if err = st.InsertAgentEvents(ctx, batch); err != nil {
		t.Fatal(err)
	}
	m := NewManager(st, events.New(), Config{DataDir: dir, StopGrace: time.Second, PollInterval: time.Hour, AgentGit: fakeAgentGit, agentPaused: true})
	defer m.Close()
	a := m.agent
	lockFreeDuringRead := false
	a.evidenceReadHook = func() error {
		if a.linkMu.TryLock() {
			lockFreeDuringRead = true
			a.linkMu.Unlock()
		}
		return nil
	}
	a.ensureEvidence(ctx, "busy", now)
	a.ensureEvidence(ctx, "busy", now) // idempotent: ikinci çağrı yeniden okumaz, bir şeyi ikilemez
	if !lockFreeDuringRead {
		t.Fatal("kanıt okunurken linkMu tutulmamalı")
	}
	a.linkMu.Lock()
	defer a.linkMu.Unlock()
	if a.commitMsg["busy"] != "HOT-8 eski commit" || len(a.jiraReads["busy"]["HOT-9"]) != 1 || !a.evidenceLoaded["busy"] {
		t.Fatalf("kanıt kurulmadı: commit=%q reads=%v", a.commitMsg["busy"], a.jiraReads["busy"])
	}
}

// Jira anahtarı olarak gelen bozuk (dev) değer kalıcı olaya yazılmaz ve kanıt sayılmaz.
func TestGarbageJiraKeyIsNeitherPersistedNorUsedAsEvidence(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	garbage := strings.Repeat("x", 10*1024)
	h := jiraFixture(t, "post_tool_use_jira_transition_issue.json")
	h.ToolInput, _ = json.Marshal(map[string]any{"issue_key": garbage, "transition_id": "31"})
	_, _ = m.IngestAgentEvent("claude", h)
	eventually(t, "olay", func() bool { return len(sessionEvents(t, s, "s1")) == 1 })
	event := sessionEvents(t, s, "s1")[0]
	if _, ok := event.Refs["jira_key"]; ok {
		t.Fatalf("bozuk anahtar olaya yazıldı: %d bayt", len(fmt.Sprint(event.Refs["jira_key"])))
	}
	m.agent.linkMu.Lock()
	reads := len(m.agent.jiraReads["s1"])
	m.agent.linkMu.Unlock()
	if reads != 0 {
		t.Fatalf("bozuk anahtar kanıt sayıldı: %d", reads)
	}
	if _, ok := currentLink(t, s, "s1"); ok {
		t.Fatal("bozuk anahtar mention bağı kurmamalı")
	}
	// Madde ve geçiş satırı da oluşmaz.
	if _, err := s.WorkItem(context.Background(), garbage); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bozuk anahtarla madde oluştu (err=%v)", err)
	}
	if tr, err := s.WorkItemTransitions(context.Background(), garbage); err != nil || len(tr) != 0 {
		t.Fatalf("bozuk anahtarla geçiş satırı oluştu: %d err=%v", len(tr), err)
	}
	// jira_get_issue yanıtındaki bozuk anahtar (ve üst anahtar) da madde yaratmaz.
	body, _ := json.Marshal(map[string]any{"key": garbage, "fields": map[string]any{"summary": "x", "status": map[string]any{"name": "Done"}, "parent": map[string]any{"key": garbage + "2"}}})
	issue := withResponse(jiraFixture(t, "post_tool_use_jira_get_issue.json"), jiraBlocks(string(body)))
	issue.ToolUseID = "toolu_garbage_issue"
	_, _ = m.IngestAgentEvent("claude", issue)
	eventually(t, "ikinci olay", func() bool { return len(sessionEvents(t, s, "s1")) == 2 })
	for _, key := range []string{garbage, garbage + "2"} {
		if _, err := s.WorkItem(context.Background(), key); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("get_issue bozuk anahtarla madde oluşturdu (err=%v)", err)
		}
	}
	// Doğrudan çağrı da aynı kuralı uygular.
	cls := agents.Classification{Refs: map[string]any{}}
	setJiraKey(&cls, garbage)
	setJiraKey(&cls, "HOT-1")
	if cls.Refs["jira_key"] != "HOT-1" {
		t.Fatalf("refs = %v", cls.Refs)
	}
	m.agent.recordJiraRead("s1", garbage, time.Now())
	m.agent.linkMu.Lock()
	defer m.agent.linkMu.Unlock()
	if len(m.agent.jiraReads["s1"]) != 0 {
		t.Fatal("recordJiraRead bozuk anahtarı reddetmeli")
	}
}

func TestValidWorkItemKeyIsCappedAt32Characters(t *testing.T) {
	for _, key := range []string{"HOT-41708", "CNT-10156", "DEV-1", "AIHOT-912", "WSU-1127", "HOT-" + strings.Repeat("9", 28)} {
		if !ValidWorkItemKey(key) {
			t.Errorf("%q geçerli olmalı", key)
		}
	}
	for _, key := range []string{"", "hot-1", "HOT-", "HOT-1 ", "H-1", "HOT-" + strings.Repeat("9", 29), "HOT-" + strings.Repeat("9", 10*1024), strings.Repeat("A", 40) + "-1"} {
		if ValidWorkItemKey(key) {
			t.Errorf("%.40q (uzunluk %d) geçersiz olmalı", key, len(key))
		}
	}
	// Açık bağ ve çözücü yolu aynı sınırı uygular.
	m, _, _ := agentTestManager(t, Config{})
	if err := m.SetExplicitWorkItem(context.Background(), "s1", "HOT-"+strings.Repeat("9", 10*1024)); !errors.Is(err, ErrInvalidWorkItemKey) {
		t.Fatalf("uzun açık anahtar reddedilmeli: %v", err)
	}
}

// Kanıt okuması hata verirse bellek kanıtlı (commit, mention) açık bağ kapatılmaz ("kanıt yok" ile "kanıt okunamadı" ayrı şeydir); yükleme bir sonraki hesapta yeniden denenir.
func TestFailedEvidenceReadKeepsVolatileLinksAndRetries(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	now := time.Now().UTC()
	session := domain.AgentSession{ID: "c1", Client: "claude", Title: "anahtarsız", State: domain.AgentWorking, StartedAt: now.Add(-time.Hour), LastEventAt: now, StateSince: now, WorkItem: "HOT-1"}
	if err = st.UpsertAgentSession(ctx, &session); err != nil {
		t.Fatal(err)
	}
	if err = st.SetAgentTracking(ctx, "c1", true, now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err = st.OpenWorkItemLink(ctx, "c1", "HOT-1", domain.LinkSourceCommit, now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err = st.InsertAgentEvents(ctx, []domain.AgentEvent{{ID: "commit-1", SessionID: "c1", At: now.Add(-30 * time.Minute), HookEvent: "PostToolUse", ToolName: "Bash", OK: true, Kind: domain.EventKindCommit, Summary: "Commit", Refs: map[string]any{"message": "HOT-1 yatak"}}}); err != nil {
		t.Fatal(err)
	}
	m := NewManager(st, events.New(), Config{DataDir: dir, StopGrace: time.Second, PollInterval: time.Hour, AgentGit: fakeAgentGit, agentPaused: true})
	defer m.Close()
	a := m.agent
	reads := 0
	a.evidenceReadHook = func() error {
		reads++
		if reads == 1 {
			return errors.New("okuma hatası")
		}
		return nil
	}
	loaded := domain.AgentSession{ID: "c1", Title: "anahtarsız", WorkItem: "HOT-1"}
	a.recompute(ctx, &loaded, now)
	if link, ok := currentLink(t, st, "c1"); !ok || link.Key != "HOT-1" || link.Source != domain.LinkSourceCommit {
		t.Fatalf("okuma hatasında commit bağı korunmalı: %+v ok=%v", link, ok)
	}
	a.linkMu.Lock()
	stillUnloaded := !a.evidenceLoaded["c1"]
	a.linkMu.Unlock()
	if !stillUnloaded {
		t.Fatal("başarısız okuma yüklenmiş sayılmamalı")
	}
	a.recompute(ctx, &loaded, now) // yeniden dener, kanıtı bulur, bağ yine açık
	if reads != 2 {
		t.Fatalf("yükleme yeniden denenmeli: %d okuma", reads)
	}
	if link, ok := currentLink(t, st, "c1"); !ok || link.Key != "HOT-1" {
		t.Fatalf("kanıt yüklenince bağ açık kalmalı: %+v ok=%v", link, ok)
	}
	a.linkMu.Lock()
	defer a.linkMu.Unlock()
	if a.commitMsg["c1"] != "HOT-1 yatak" {
		t.Fatalf("commit kanıtı yüklenmeli: %q", a.commitMsg["c1"])
	}
}

// Çözücünün başlık, dal, worktree ve commit iletisinden çıkardığı anahtar da ValidWorkItemKey'den geçmeden madde ya da bağ yaratmaz.
func TestResolverKeysMustBeValidBeforeItemOrLinkCreation(t *testing.T) {
	long := "HOT-" + strings.Repeat("7", 300)
	fakeRepos["/repo-long"] = [2]string{"feature/" + long + "-x", ".git"}
	defer delete(fakeRepos, "/repo-long")
	m, s, _ := agentTestManager(t, Config{})
	_, _ = m.IngestAgentEvent("claude", editHook("s1", "/repo-long/a.go"))
	title := hook("s2", "UserPromptSubmit")
	title.SessionTitle = long + " yatak"
	_, _ = m.IngestAgentEvent("claude", title)
	eventually(t, "olaylar", func() bool { return len(sessionEvents(t, s, "s1")) == 1 })
	eventually(t, "başlık oturumu", func() bool { _, err := s.AgentSession(context.Background(), "s2"); return err == nil })
	time.Sleep(100 * time.Millisecond)
	for _, id := range []string{"s1", "s2"} {
		if link, ok := currentLink(t, s, id); ok {
			t.Errorf("%s: uzun anahtar bağ kurmamalı: %.30s", id, link.Key)
		}
	}
	for key := range workItems(t, s) {
		if len(key) > maxWorkItemKeyLength {
			t.Errorf("uzun anahtar madde oldu: %.30s", key)
		}
	}
}

// Aynı oturum için iki goroutine kanıt yüklerken (araya daha yeni bir bellek kanıtı girse de) hiçbir şey ikilenmez ve daha yeni değer kazanır. -race ile koşulur.
func TestConcurrentEvidenceLoadMergesWithoutDuplicatesAndKeepsTheNewerCommit(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	now := time.Now().UTC()
	readAt := now.Add(-5 * time.Minute)
	session := domain.AgentSession{ID: "race", Client: "claude", Title: "anahtarsız", State: domain.AgentWorking, StartedAt: now.Add(-time.Hour), LastEventAt: now, StateSince: now}
	if err = st.UpsertAgentSession(ctx, &session); err != nil {
		t.Fatal(err)
	}
	if err = st.InsertAgentEvents(ctx, []domain.AgentEvent{
		{ID: "c-old", SessionID: "race", At: now.Add(-time.Hour), HookEvent: "PostToolUse", ToolName: "Bash", OK: true, Kind: domain.EventKindCommit, Summary: "Commit", Refs: map[string]any{"message": "HOT-1 eski"}},
		{ID: "r-1", SessionID: "race", At: readAt, HookEvent: "PostToolUse", ToolName: "mcp__weg-jira__jira_get_issue", OK: true, Kind: domain.EventKindActivity, Summary: "jira_get_issue", Refs: map[string]any{"jira_key": "HOT-9"}},
	}); err != nil {
		t.Fatal(err)
	}
	m := NewManager(st, events.New(), Config{DataDir: dir, StopGrace: time.Second, PollInterval: time.Hour, AgentGit: fakeAgentGit, agentPaused: true})
	defer m.Close()
	a := m.agent
	var arrived sync.WaitGroup
	arrived.Add(2)
	var once sync.Once
	a.evidenceReadHook = func() error {
		arrived.Done()
		arrived.Wait() // iki goroutine de okumaya girmeden ilerlemez: yarış garanti
		once.Do(func() {
			a.linkMu.Lock()
			a.commitMsg["race"] = "HOT-2 yeni"
			a.jiraReads["race"] = map[string][]time.Time{"HOT-9": {readAt}} // aynı okuma zaten bellekte
			a.linkMu.Unlock()
		})
		return nil
	}
	var done sync.WaitGroup
	for i := 0; i < 2; i++ {
		done.Add(1)
		go func() { defer done.Done(); a.ensureEvidence(ctx, "race", now) }()
	}
	done.Wait()
	a.linkMu.Lock()
	defer a.linkMu.Unlock()
	if a.commitMsg["race"] != "HOT-2 yeni" {
		t.Errorf("daha yeni bellek kanıtı kazanmalı: %q", a.commitMsg["race"])
	}
	if got := a.jiraReads["race"]["HOT-9"]; len(got) != 1 {
		t.Errorf("okuma ikilenmemeli: %v", got)
	}
	if !a.evidenceLoaded["race"] {
		t.Error("kanıt yüklenmiş sayılmalı")
	}
}

// Anahtarlar doğrulamadan önce büyük harfe çevrilir: "hot-123" ajanın yazım biçimidir, HOT-123 olarak işlenir.
func TestLowerCaseJiraKeysAreNormalisedBeforeValidation(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	ctx := context.Background()
	h := jiraFixture(t, "post_tool_use_jira_transition_issue.json")
	h.ToolInput, _ = json.Marshal(map[string]any{"issue_key": " hot-123 ", "transition_id": "31"})
	_, _ = m.IngestAgentEvent("claude", h)
	eventually(t, "olay", func() bool { return len(sessionEvents(t, s, "s1")) == 1 })
	if _, err := s.WorkItem(ctx, "HOT-123"); err != nil {
		t.Fatalf("hot-123 HOT-123 maddesi olmalı: %v", err)
	}
	if tr, err := s.WorkItemTransitions(ctx, "HOT-123"); err != nil || len(tr) != 1 {
		t.Fatalf("geçiş HOT-123'e yazılmalı: %d err=%v", len(tr), err)
	}
	if got := sessionEvents(t, s, "s1")[0].Refs["jira_key"]; got != "HOT-123" {
		t.Fatalf("refs.jira_key = %v", got)
	}
	m.agent.recordJiraRead("s1", "hot-7", time.Now())
	cls := agents.Classification{}
	setJiraKey(&cls, "hot-8")
	m.agent.linkMu.Lock()
	defer m.agent.linkMu.Unlock()
	if len(m.agent.jiraReads["s1"]["HOT-7"]) != 1 || cls.Refs["jira_key"] != "HOT-8" {
		t.Fatalf("okuma/refs normalleşmeli: %v %v", m.agent.jiraReads["s1"], cls.Refs)
	}
}

// Büyük harfe çevirme yalnız ASCII'dir: Türkçe harfler (ı, İ, ş) anahtarı başka bir anahtara dönüştürmez, geçersiz bırakır.
func TestNormalizeWorkItemKeyUpperCasesAsciiOnly(t *testing.T) {
	for in, want := range map[string]string{"hot-123": "HOT-123", " hot-123 ": "HOT-123", "HOT-123": "HOT-123", "cnt-10156": "CNT-10156"} {
		if got := normalizeWorkItemKey(in); got != want || !ValidWorkItemKey(got) {
			t.Errorf("%q -> %q (beklenen %q), geçerli=%v", in, got, want, ValidWorkItemKey(got))
		}
	}
	for _, in := range []string{"hoıt-1", "hİt-1", "şot-1", "hot-1ş", "HOİT-1", "ıot-5"} {
		got := normalizeWorkItemKey(in)
		if ValidWorkItemKey(got) {
			t.Errorf("%q anahtar sayılmamalı, normalleşince %q oldu", in, got)
		}
	}
	if got := normalizeWorkItemKey("hoıt-1"); got == "HOIT-1" {
		t.Errorf("ı, I'ya çevrildi: %q", got)
	}
}

// Ajanın küçük harfle yazdığı anahtar her yolda çalışır: açık bağ (SetExplicitWorkItem), link_work_item ve update_work_item sahiplenmesi.
func TestLowerCaseKeysWorkInExplicitLinkLinkToolAndItemUpdate(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	ctx := context.Background()
	_, _ = m.IngestAgentEvent("claude", toolHook("s1", "Read", map[string]any{"file_path": "/other/a"}, nil))
	eventually(t, "oturum", func() bool { _, err := s.AgentSession(ctx, "s1"); return err == nil })
	if err := m.SetExplicitWorkItem(ctx, "s1", "hot-123"); err != nil {
		t.Fatalf("SetExplicitWorkItem küçük harfi kabul etmeli: %v", err)
	}
	if link, ok := currentLink(t, s, "s1"); !ok || link.Key != "HOT-123" || link.Source != domain.LinkSourceExplicit {
		t.Fatalf("açık bağ HOT-123 olmalı: %+v ok=%v", link, ok)
	}
	if err := m.SetExplicitWorkItem(ctx, "s1", "hoıt-1"); !errors.Is(err, ErrInvalidWorkItemKey) {
		t.Fatalf("Türkçe harfli anahtar reddedilmeli: %v", err)
	}
	_, _ = m.IngestAgentEvent("claude", linkHook("s2", "mcp__agentshell__link_work_item", " hot-77 "))
	eventually(t, "link_work_item", func() bool { link, ok := currentLink(t, s, "s2"); return ok && link.Key == "HOT-77" })
	_, _ = m.IngestAgentEvent("claude", linkHook("s2", "mcp__agentshell__link_work_item", "hoıt-9"))
	// update_work_item: konuşmanın maddesi yoksa çağrının anahtarına bağlanır (küçük harf dahil), olay HOT-55'e yazılır.
	m.agent.markTracked("s3")
	_, _ = m.IngestAgentEvent("claude", updateHook("s3", "hot-55", 0, nil))
	eventually(t, "update_work_item", func() bool { link, ok := currentLink(t, s, "s3"); return ok && link.Key == "HOT-55" })
	if link, _ := currentLink(t, s, "s2"); link.Key != "HOT-77" {
		t.Fatalf("geçersiz ikinci çağrı bağı değiştirmemeli: %+v", link)
	}
}

// Çözücü adayları toplarken doğrular: geçersiz yüksek öncelikli anahtar atlanır, sıradaki geçerli (dal) kazanır.
func TestResolverSkipsAnInvalidHigherPriorityKeyAndUsesTheBranch(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	title := hook("s1", "UserPromptSubmit")
	title.SessionTitle = "HOT-" + strings.Repeat("7", 300) + " yatak"
	_, _ = m.IngestAgentEvent("claude", title)
	_, _ = m.IngestAgentEvent("claude", editHook("s1", "/repo/a.go")) // dal feature/HOT-38017-x
	eventually(t, "dal bağı", func() bool { link, ok := currentLink(t, s, "s1"); return ok && link.Key == "HOT-38017" })
	if link, _ := currentLink(t, s, "s1"); link.Source != domain.LinkSourceBranch {
		t.Fatalf("bağ dal kaynaklı olmalı: %+v", link)
	}
	for key := range workItems(t, s) {
		if len(key) > maxWorkItemKeyLength {
			t.Errorf("uzun anahtar madde oldu: %.30s", key)
		}
	}
}

func TestWritingInAKeylessRepoKeepsTheBranchLink(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	_, _ = m.IngestAgentEvent("claude", editHook("s1", "/repo/a.go"))
	eventually(t, "dal bağı", func() bool { l, ok := currentLink(t, s, "s1"); return ok && l.Key == "HOT-38017" })
	first, _ := currentLink(t, s, "s1")
	// Anahtarsız (master) bir repoya yazmak bağı silmez.
	_, _ = m.IngestAgentEvent("claude", editHook("s1", "/other/notes.md"))
	eventually(t, "iki olay", func() bool { return len(sessionEvents(t, s, "s1")) == 2 })
	if cur, ok := currentLink(t, s, "s1"); !ok || cur.ID != first.ID || cur.Key != "HOT-38017" || cur.Source != "branch" || sessionWorkItem(s, "s1") != "HOT-38017" {
		t.Fatalf("anahtarsız yazma dal bağını korumalı: %+v", cur)
	}
	for _, e := range sessionEvents(t, s, "s1") {
		if e.WorkItem != "HOT-38017" {
			t.Errorf("olay maddesini yitirmemeli: %+v", e)
		}
	}
}

func TestSameKeyDifferentSourceUpdatesTheOpenLinkInPlace(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	ctx := context.Background()
	// Önce başlık HOT-38017 der (başlık bağı), sonra aynı anahtarlı dalda yazılır: kaynak dala geçmez (başlık önceliklidir)...
	title := hook("s1", "UserPromptSubmit")
	title.SessionTitle = "HOT-38017 yatak tipi"
	_, _ = m.IngestAgentEvent("claude", title)
	_, _ = m.IngestAgentEvent("claude", editHook("s1", "/repo/a.go"))
	eventually(t, "başlık bağı", func() bool {
		l, ok := currentLink(t, s, "s1")
		return ok && l.Key == "HOT-38017" && l.Source == "title"
	})
	first, _ := currentLink(t, s, "s1")
	// ...başlık anahtarı kalkınca (başka bir başlık) aynı anahtar dal kaynağından sürer: aralık yerinde güncellenir.
	plain := hook("s1", "UserPromptSubmit")
	plain.SessionTitle = "anahtarsız yeni başlık"
	_, _ = m.IngestAgentEvent("claude", plain)
	eventually(t, "kaynak dala geçti", func() bool { l, ok := currentLink(t, s, "s1"); return ok && l.Source == "branch" })
	links, _ := s.WorkItemLinks(ctx, "HOT-38017")
	if len(links) != 1 || links[0].ID != first.ID || links[0].Source != "branch" || links[0].To != nil {
		t.Fatalf("tek aralık, kaynağı branch olmalı: %+v", links)
	}
}

// Gözlenen Jira verisi

func jiraFixture(t *testing.T, name string) agents.HookInput {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "agents", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	var h agents.HookInput
	if err = json.Unmarshal(raw, &h); err != nil {
		t.Fatal(err)
	}
	h.SessionID = "s1" // testlerin takibe aldığı oturum
	return h
}

func withResponse(h agents.HookInput, response string) agents.HookInput {
	h.ToolResponse = json.RawMessage(response)
	return h
}

// jiraBlocks bir JSON metnini içerik blokları biçimine sarar.
func jiraBlocks(text string) string {
	b, _ := json.Marshal([]map[string]string{{"type": "text", "text": text}})
	return string(b)
}

func workItems(t *testing.T, s *store.Store) map[string]domain.WorkItem {
	t.Helper()
	list, err := s.WorkItems(context.Background(), store.WorkItemFilter{IncludeHidden: true})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]domain.WorkItem{}
	for _, it := range list {
		out[it.Key] = it
	}
	return out
}

func TestJiraGetIssueUpsertsTheItemAndItsParentAndFeedsTheMentionSeam(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	ctx := context.Background()
	_, _ = m.IngestAgentEvent("claude", jiraFixture(t, "post_tool_use_jira_get_issue.json"))
	eventually(t, "madde oluştu", func() bool { _, err := s.WorkItem(ctx, "HOT-40968"); return err == nil })
	issue, _ := s.WorkItem(ctx, "HOT-40968")
	if issue.Title != "BE · Yatak tipi ve adedi · Wegsuite yatak verisinin modele alınması ve rezervasyona iletilmesi" || issue.TitleSource != "observed" || issue.Source != "observed" ||
		issue.Status != "Done" || issue.IssueType != "BE Technical Task" || issue.ParentKey != "HOT-38017" || issue.StatusChangedAt.IsZero() {
		t.Fatalf("issue = %+v", issue)
	}
	parent, err := s.WorkItem(ctx, "HOT-38017")
	if err != nil || parent.Title != "Otelde Yatak Tipi ve Adedi Seçimi- wegsuite" || parent.Status != "UAT" || parent.StatusCategory != "in_progress" || parent.IssueType != "Epic" || parent.Source != "observed" {
		t.Fatalf("parent = %+v err=%v", parent, err)
	}
	// İlk gözlemde geçiş yazılmaz (önceki durum bilinmiyor).
	if tr, _ := s.WorkItemTransitions(ctx, "HOT-40968"); len(tr) != 0 {
		t.Fatalf("ilk gözlemde geçiş olmamalı: %+v", tr)
	}
	// Okuma, mention tohumunu besler: başka kaynak yokken konuşma bu maddeye "tahmini" bağlanır.
	eventually(t, "mention bağı", func() bool {
		l, ok := currentLink(t, s, "s1")
		return ok && l.Key == "HOT-40968" && l.Source == "mention"
	})

	// Durum değişmiş yeni bir okuma: gözlenen geçiş yazılır (actor boş), madde güncellenir.
	changed := strings.Replace(`{"key": "HOT-40968", "id": "1", "fields": {"summary": "BE · Yatak tipi", "status": "Testing", "issuetype": "BE Technical Task"}}`, "BE · Yatak tipi", "Yeni özet", 1)
	again := withResponse(jiraFixture(t, "post_tool_use_jira_get_issue.json"), jiraBlocks(changed))
	again.ToolUseID = "toolu_second_read" // aynı kimlik yinelenen olay sayılırdı
	_, _ = m.IngestAgentEvent("claude", again)
	eventually(t, "geçiş yazıldı", func() bool { tr, _ := s.WorkItemTransitions(ctx, "HOT-40968"); return len(tr) == 1 })
	tr, _ := s.WorkItemTransitions(ctx, "HOT-40968")
	if tr[0].FromStatus != "Done" || tr[0].ToStatus != "Testing" || tr[0].Actor != "" || tr[0].Source != "observed" {
		t.Fatalf("transition = %+v", tr[0])
	}
	if issue, _ = s.WorkItem(ctx, "HOT-40968"); issue.Status != "Testing" || issue.Title != "Yeni özet" || issue.ParentKey != "HOT-38017" {
		t.Fatalf("issue = %+v (üst madde bu yanıtta yok: eski değer korunmalı)", issue)
	}
}

func TestObservedTitlesNeverOverwriteManualTitles(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	ctx := context.Background()
	// HOT-40968: eski veritabanından kalan "note" başlığı (elle değil), HOT-38017: elle yazılmış başlık.
	for key, src := range map[string]string{"HOT-40968": "note", "HOT-38017": "manual"} {
		it := domain.WorkItem{Key: key, Title: "Başlık " + src, TitleSource: src, Source: "manual"}
		if err := s.UpsertWorkItem(ctx, &it); err != nil {
			t.Fatal(err)
		}
	}
	_, _ = m.IngestAgentEvent("claude", jiraFixture(t, "post_tool_use_jira_get_issue.json"))
	eventually(t, "durum yazıldı", func() bool { it, _ := s.WorkItem(ctx, "HOT-40968"); return it.Status == "Done" })
	note, _ := s.WorkItem(ctx, "HOT-40968")
	manual, _ := s.WorkItem(ctx, "HOT-38017")
	if note.Title == "Başlık note" || note.TitleSource != "observed" || manual.Title != "Başlık manual" || manual.TitleSource != "manual" || manual.Source != "manual" {
		t.Fatalf("gözlenen başlık not başlığının yerine geçer, elle başlık korunur: %+v %+v", note, manual)
	}
	if manual.Status != "UAT" || manual.IssueType != "Epic" {
		t.Fatalf("durum ve tür yine de işlenmeli: %+v", manual)
	}
}

func TestTransitionUsesRememberedMap(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	ctx := context.Background()
	if err := s.UpsertWorkItem(ctx, &domain.WorkItem{Key: "HOT-40968", Title: "Madde", Status: "Testing", StatusCategory: "in_progress", Source: "observed"}); err != nil {
		t.Fatal(err)
	}
	// Üç yanıt biçiminde de çalışır: blok dizisi (fixture), JSON metni ve nesne.
	transitions := jiraFixture(t, "post_tool_use_jira_get_transitions.json")
	_, _ = m.IngestAgentEvent("claude", transitions)
	_, _ = m.IngestAgentEvent("claude", jiraFixture(t, "post_tool_use_jira_transition_issue.json"))
	eventually(t, "geçiş yazıldı", func() bool { tr, _ := s.WorkItemTransitions(ctx, "HOT-40968"); return len(tr) == 1 })
	tr, _ := s.WorkItemTransitions(ctx, "HOT-40968")
	if tr[0].FromStatus != "Testing" || tr[0].ToStatus != "Done" || tr[0].Actor != "s1" || tr[0].Source != "observed" {
		t.Fatalf("transition = %+v", tr[0])
	}
	item, _ := s.WorkItem(ctx, "HOT-40968")
	if item.Status != "Done" || item.StatusCategory != "done" || item.StatusChangedAt.IsZero() {
		t.Fatalf("durum güncellenmeli: %+v", item)
	}
	eventually(t, "olaylar yazıldı", func() bool { return len(sessionEvents(t, s, "s1")) == 2 })
	var transitionEvent domain.AgentEvent
	for _, e := range sessionEvents(t, s, "s1") {
		if e.Kind == domain.EventKindJiraTransition {
			transitionEvent = e
		}
	}
	if transitionEvent.Summary != "Jira: Testing → Done" || !transitionEvent.OK || transitionEvent.Refs["to"] != "Done" || transitionEvent.Refs["key"] != "HOT-40968" {
		t.Fatalf("event = %+v", transitionEvent)
	}
}

func TestTransitionMapWorksInEveryResponseShape(t *testing.T) {
	text := `{"transitions": [{"id": "241", "name": "Resolve", "to": {"name": "Done", "statusCategory": {"key": "done"}}}]}`
	asString, _ := json.Marshal(text)
	for name, resp := range map[string]string{"blocks": jiraBlocks(text), "string": string(asString), "object": text} {
		m, s, _ := agentTestManager(t, Config{})
		ctx := context.Background()
		_, _ = m.IngestAgentEvent("claude", withResponse(jiraFixture(t, "post_tool_use_jira_get_transitions.json"), resp))
		_, _ = m.IngestAgentEvent("claude", jiraFixture(t, "post_tool_use_jira_transition_issue.json"))
		eventually(t, name+": geçiş", func() bool { tr, _ := s.WorkItemTransitions(ctx, "HOT-40968"); return len(tr) == 1 })
		if tr, _ := s.WorkItemTransitions(ctx, "HOT-40968"); tr[0].ToStatus != "Done" {
			t.Errorf("%s: %+v", name, tr[0])
		}
	}
}

func TestTransitionWithoutMapIsUnknown(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	ctx := context.Background()
	if err := s.UpsertWorkItem(ctx, &domain.WorkItem{Key: "HOT-40968", Title: "Madde", Status: "Testing", StatusCategory: "in_progress", Source: "observed"}); err != nil {
		t.Fatal(err)
	}
	_, _ = m.IngestAgentEvent("claude", jiraFixture(t, "post_tool_use_jira_transition_issue.json"))
	eventually(t, "geçiş yazıldı", func() bool { tr, _ := s.WorkItemTransitions(ctx, "HOT-40968"); return len(tr) == 1 })
	tr, _ := s.WorkItemTransitions(ctx, "HOT-40968")
	if tr[0].ToStatus != "" || tr[0].Actor != "s1" || tr[0].FromStatus != "Testing" {
		t.Fatalf("bilinmeyen hedefle kaydedilmeli: %+v", tr[0])
	}
	if item, _ := s.WorkItem(ctx, "HOT-40968"); item.Status != "Testing" {
		t.Fatalf("hedef bilinmeden durum değişmemeli: %+v", item)
	}
	eventually(t, "olay yazıldı", func() bool { return len(sessionEvents(t, s, "s1")) == 1 })
	if e := sessionEvents(t, s, "s1")[0]; e.Kind != domain.EventKindJiraTransition || e.Summary != "Jira geçişi yapıldı" {
		t.Fatalf("event = %+v", e)
	}
	// Başka bir madde için hatırlanan eşleme kullanılmaz; bir saatten eski eşleme de kullanılmaz.
	_, _ = m.IngestAgentEvent("claude", withResponse(jiraFixture(t, "post_tool_use_jira_get_transitions.json"), jiraBlocks(`{"transitions":[{"id":"241","to":{"name":"Done"}}]}`)))
	if _, ok := m.agent.lookupTransition("s1", "HOT-1", "241", time.Now()); ok {
		t.Error("başka maddenin eşlemesi kullanılmamalı")
	}
	eventually(t, "eşleme hatırlandı", func() bool { _, ok := m.agent.lookupTransition("s1", "HOT-40968", "241", time.Now()); return ok })
	if _, ok := m.agent.lookupTransition("s1", "HOT-40968", "241", time.Now().Add(61*time.Minute)); ok {
		t.Error("bir saatten eski eşleme kullanılmamalı")
	}
	if _, ok := m.agent.lookupTransition("s1", "HOT-40968", "241", time.Now().Add(59*time.Minute)); !ok {
		t.Error("bir saatten genç eşleme kullanılmalı")
	}
}

func TestFailedTransitionStoresNothing(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	ctx := context.Background()
	_, _ = m.IngestAgentEvent("claude", jiraFixture(t, "post_tool_use_jira_get_transitions.json"))
	failed := jiraFixture(t, "post_tool_use_jira_transition_issue.json")
	for i, resp := range []string{`{"error": "transition not allowed"}`, jiraBlocks(`{"error": "nope"}`), jiraBlocks("Error: 400 bad request")} {
		h := withResponse(failed, resp)
		h.ToolUseID = fmt.Sprintf("toolu_failed_%d", i)
		_, _ = m.IngestAgentEvent("claude", h)
	}
	failure := failed
	failure.HookEventName, failure.ToolResponse, failure.Error = "PostToolUseFailure", nil, "Jira API 500"
	failure.ToolUseID = "toolu_failure"
	_, _ = m.IngestAgentEvent("claude", failure)
	eventually(t, "olaylar yazıldı", func() bool { return len(sessionEvents(t, s, "s1")) == 5 })
	if tr, _ := s.WorkItemTransitions(ctx, "HOT-40968"); len(tr) != 0 {
		t.Fatalf("başarısız geçiş saklanmamalı: %+v", tr)
	}
	for _, e := range sessionEvents(t, s, "s1") {
		if e.Kind == domain.EventKindJiraTransition && e.OK {
			t.Errorf("başarısız olay OK olmamalı: %+v", e)
		}
	}
}

func TestJiraGarbageStoresNothing(t *testing.T) {
	garbage := []string{
		`"düz metin yanıt"`, `"{kesik json"`, `{"error": "issue not found"}`, jiraBlocks(`{"key": "HOT-1", "fields": {"summ`), jiraBlocks("Error: 404"),
		`[]`, `null`, `[{"type":"text"}]`, `{"key": 5}`, `12`,
	}
	m, s, _ := agentTestManager(t, Config{})
	n := 0
	for i, resp := range garbage {
		for _, fixture := range []string{"post_tool_use_jira_get_issue.json", "post_tool_use_jira_get_transitions.json"} {
			h := withResponse(jiraFixture(t, fixture), resp)
			h.ToolUseID = fmt.Sprintf("toolu_%d_%s", i, fixture)
			_, _ = m.IngestAgentEvent("claude", h)
			n++
		}
	}
	eventually(t, "olaylar işlendi", func() bool { return len(sessionEvents(t, s, "s1")) == n })
	if items := workItems(t, s); len(items) != 0 {
		t.Fatalf("çöp yanıttan madde oluşmamalı: %+v", items)
	}
	if _, ok := currentLink(t, s, "s1"); ok {
		t.Fatal("çöp yanıt mention bağı kurmamalı")
	}
	if _, ok := m.agent.lookupTransition("s1", "HOT-40968", "241", time.Now()); ok {
		t.Fatal("çöp yanıttan geçiş eşlemesi hatırlanmamalı")
	}
}

func TestNoPersonalFieldsStored(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	m := NewManager(st, events.New(), Config{DataDir: dir, StopGrace: time.Second, PollInterval: time.Hour, AgentGit: fakeAgentGit})
	defer m.Close()
	m.agent.markTracked("s1")
	// Gerçek yanıt biçiminde ama kişisel alanlarla: bunların hiçbiri veritabanına girmemeli.
	personal := `{"key": "HOT-40968", "id": "559717", "fields": {"summary": "Özet", "status": "Testing", "issuetype": "BE Technical Task",
"assignee": "Ayşe Yılmazoğlu", "reporter": "Kerem Demirtaş", "creator": "Selin Karaca", "watchers": ["Mert Arslan"], "labels": ["gizli-etiket"],
"comments": [{"author": "Burak Şahin", "body": "müşteri 05551234567 aradı"}], "description": "açıklama-metni-xyz",
"parent": {"key": "HOT-38017", "fields": {"summary": "Epik", "status": {"name": "UAT", "statusCategory": {"key": "indeterminate"}}, "issuetype": {"name": "Epic"}, "assignee": {"displayName": "Deniz Kılıç"}}}}}`
	_, _ = m.IngestAgentEvent("claude", withResponse(jiraFixture(t, "post_tool_use_jira_get_issue.json"), jiraBlocks(personal)))
	transitionBody := `{"transitions": [{"id": "241", "name": "Resolve", "to": {"name": "Done", "statusCategory": {"key": "done"}}, "assignee": "Cem Aksoy"}]}`
	_, _ = m.IngestAgentEvent("claude", withResponse(jiraFixture(t, "post_tool_use_jira_get_transitions.json"), jiraBlocks(transitionBody)))
	comment := jiraFixture(t, "post_tool_use_jira_transition_issue.json")
	comment.ToolInput = json.RawMessage(`{"issue_key": "HOT-40968", "transition_id": "241", "comment": "yorum-metni-gizli Zeynep Polat"}`)
	_, _ = m.IngestAgentEvent("claude", comment)
	eventually(t, "geçiş yazıldı", func() bool { tr, _ := st.WorkItemTransitions(context.Background(), "HOT-40968"); return len(tr) == 1 })
	eventually(t, "üç olay yazıldı", func() bool { return len(sessionEvents(t, st, "s1")) == 3 })
	time.Sleep(300 * time.Millisecond)
	dump := dumpDatabase(t, filepath.Join(dir, "test.db"))
	for _, secret := range []string{"Ayşe", "Yılmazoğlu", "Kerem", "Demirtaş", "Selin", "Karaca", "Mert", "Arslan", "gizli-etiket", "Burak", "Şahin", "05551234567", "açıklama-metni-xyz", "Deniz", "Kılıç", "Cem", "Aksoy", "yorum-metni-gizli", "Zeynep", "Polat"} {
		if strings.Contains(dump, secret) {
			t.Errorf("kişisel/yorum verisi %q veritabanına yazılmış", secret)
		}
	}
	if !strings.Contains(dump, "HOT-40968") || !strings.Contains(dump, "Özet") {
		t.Fatal("izin verilen alanlar yazılmalıydı (test geçersiz)")
	}
}

func linkHook(session, tool, key string) agents.HookInput {
	return toolHook(session, tool, map[string]any{"key": key}, map[string]any{"message": "Bağlantı isteği alındı"})
}

func TestLinkWorkItemFromPostToolUse(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	ctx := context.Background()
	// Takipteki konuşmanın çağrısı, aynı çağrının PostToolUse olayından açık bağ kurar; olayın kendisi yeni maddeye yazılır.
	_, _ = m.IngestAgentEvent("claude", linkHook("s1", "mcp__agentshell__link_work_item", "HOT-77"))
	eventually(t, "açık bağ", func() bool { link, ok := currentLink(t, s, "s1"); return ok && link.Key == "HOT-77" })
	if link, _ := currentLink(t, s, "s1"); link.Source != domain.LinkSourceExplicit || sessionWorkItem(s, "s1") != "HOT-77" {
		t.Fatalf("link = %+v", link)
	}
	if item, err := s.WorkItem(ctx, "HOT-77"); err != nil || item.Key != "HOT-77" {
		t.Fatalf("madde satırı oluşmalı: %+v %v", item, err)
	}
	eventually(t, "olay yazıldı", func() bool { return len(sessionEvents(t, s, "s1")) == 1 })
	if got := sessionEvents(t, s, "s1")[0].WorkItem; got != "HOT-77" {
		t.Errorf("çağrının kendi olayı yeni maddeye yazılmalı: %q", got)
	}

	// Eklenti öneki olan AgentShell sunucu adı da kabul edilir; başka sunucunun aynı adlı aracı, geçersiz anahtar ve başarısız çağrı bağı değiştirmez.
	_, _ = m.IngestAgentEvent("claude", linkHook("s1", "mcp__plugin_agentshell_agentshell__link_work_item", "HOT-88"))
	eventually(t, "HOT-88", func() bool { link, _ := currentLink(t, s, "s1"); return link.Key == "HOT-88" })
	_, _ = m.IngestAgentEvent("claude", linkHook("s1", "mcp__other__link_work_item", "HOT-99"))
	_, _ = m.IngestAgentEvent("claude", linkHook("s1", "mcp__agentshell__link_work_item", "bozuk anahtar"))
	_, _ = m.IngestAgentEvent("claude", linkHook("s1", "mcp__agentshell__list_work_items", "HOT-99"))
	failed := linkHook("s1", "mcp__agentshell__link_work_item", "HOT-99")
	failed.HookEventName = "PostToolUseFailure"
	_, _ = m.IngestAgentEvent("claude", failed)
	eventually(t, "dört olay daha", func() bool { return len(sessionEvents(t, s, "s1")) >= 6 })
	if link, _ := currentLink(t, s, "s1"); link.Key != "HOT-88" || link.Source != domain.LinkSourceExplicit {
		t.Fatalf("bağ değişmemeli: %+v", link)
	}
	if _, err := s.WorkItem(ctx, "HOT-99"); err == nil {
		t.Error("reddedilen çağrılar madde oluşturmamalı")
	}

	// Boş anahtar açık bağı temizler (çözücüde başka kaynak yoksa bağ kapanır).
	_, _ = m.IngestAgentEvent("claude", linkHook("s1", "mcp__agentshell__link_work_item", ""))
	eventually(t, "bağ temizlendi", func() bool { _, ok := currentLink(t, s, "s1"); return !ok })
	if sessionWorkItem(s, "s1") != "" {
		t.Errorf("session.work_item boşalmalı: %q", sessionWorkItem(s, "s1"))
	}
}

func TestLinkWorkItemFromPostToolUseIgnoresUntrackedConversations(t *testing.T) {
	m, s, _ := agentGateManager(t, Config{})
	_, _ = m.IngestAgentEvent("claude", linkHook("s9", "mcp__agentshell__link_work_item", "HOT-77"))
	time.Sleep(200 * time.Millisecond)
	if _, ok := currentLink(t, s, "s9"); ok {
		t.Error("takipsiz konuşma bağlanmamalı")
	}
	if _, err := s.WorkItem(context.Background(), "HOT-77"); err == nil {
		t.Error("takipsiz konuşma madde oluşturmamalı")
	}
	if _, err := s.AgentSession(context.Background(), "s9"); err == nil {
		t.Error("takipsiz konuşma satır oluşturmamalı")
	}
}

// TestRetrackLinksTitleKeyAtOnce: takipten çıkıp yeniden takibe alınan konuşma, başlığındaki anahtara hiçbir araç çağrısını beklemeden bağlanır.
func TestRetrackLinksTitleKeyAtOnce(t *testing.T) {
	m, s, _ := agentGateManager(t, Config{})
	ctx := context.Background()
	now := time.Now().UTC()
	// Satır var, başlığında anahtar var, takipsiz ve bağsız (canlıda görülen durum).
	if err := s.UpsertAgentSession(ctx, &domain.AgentSession{ID: "rt", Client: "claude-code", Title: "HOT-38017 x", TitleSource: "custom", State: domain.AgentYourTurn, StartedAt: now.Add(-time.Hour), StateSince: now, LastEventAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetAgentTracking(ctx, "rt", false, now); err != nil {
		t.Fatal(err)
	}
	if sessionWorkItem(s, "rt") != "" {
		t.Fatal("başlangıçta bağ olmamalı")
	}
	_, _ = m.IngestAgentEvent("claude", trackPrompt("rt", "/agentshell:track"))
	eventually(t, "başlık anahtarı bağlandı", func() bool { return sessionWorkItem(s, "rt") == "HOT-38017" })
	link, ok := currentLink(t, s, "rt")
	if !ok || link.Key != "HOT-38017" || link.Source != domain.LinkSourceTitle {
		t.Fatalf("link = %+v ok=%v", link, ok)
	}
	if g, _ := s.AgentSession(ctx, "rt"); !g.Tracked {
		t.Fatal("takipte olmalı")
	}
	// Çıkıp yeniden takibe alınca (bağ zaten varken) bağ değişmez.
	_, _ = m.IngestAgentEvent("claude", trackPrompt("rt", "/agentshell:untrack"))
	_, _ = m.IngestAgentEvent("claude", trackPrompt("rt", "/agentshell:track"))
	time.Sleep(300 * time.Millisecond)
	if link2, _ := currentLink(t, s, "rt"); link2.ID != link.ID {
		t.Fatalf("aynı bağ sürmeli: %+v != %+v", link2, link)
	}
}

// updateHook update_work_item'ın PostToolUse olayıdır; yanıt verilen biçimde gelir.
func updateHook(session, key string, updateID int64, response any) agents.HookInput {
	if response == nil {
		response = map[string]any{"key": key, "update_id": updateID, "summary": "Durum güncellendi"}
	}
	return toolHook(session, "mcp__agentshell__update_work_item", map[string]any{"key": key, "status_note": "x"}, response)
}

func writeUpdateRow(t *testing.T, s *store.Store, key string) int64 {
	t.Helper()
	text := "Testte"
	update, changed, err := s.ApplyWorkItemRecord(context.Background(), key, domain.WorkItemRecordPatch{StatusNote: &text}, domain.UpdateSourceAgent, "", time.Now())
	if err != nil || !changed {
		t.Fatalf("güncelleme satırı: %v %v", changed, err)
	}
	return update.ID
}

func updateRowSession(t *testing.T, s *store.Store, key string, id int64) string {
	t.Helper()
	rows, err := s.WorkItemUpdates(context.Background(), key, time.Time{}, 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.ID == id {
			return r.SessionID
		}
	}
	t.Fatalf("satır yok: %d", id)
	return ""
}

func TestUpdateEventAttributesSession(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	id := writeUpdateRow(t, s, "HOT-77")
	_, _ = m.IngestAgentEvent("claude", toolHook("s1", "Read", map[string]any{"file_path": "/x/a"}, nil)) // satırı oluşturur
	eventually(t, "oturum satırı", func() bool { _, err := s.AgentSession(context.Background(), "s1"); return err == nil })
	if err := m.SetExplicitWorkItem(context.Background(), "s1", "HOT-10"); err != nil { // konuşmanın zaten bir maddesi var: bağ değişmez
		t.Fatal(err)
	}
	_, _ = m.IngestAgentEvent("claude", updateHook("s1", "HOT-77", id, nil))
	eventually(t, "satırın konuşması yazıldı", func() bool { return updateRowSession(t, s, "HOT-77", id) == "s1" })
	eventually(t, "olay yazıldı", func() bool { return len(sessionEvents(t, s, "s1")) == 2 })
	var event domain.AgentEvent
	for _, e := range sessionEvents(t, s, "s1") {
		if e.Kind == domain.EventKindItemUpdate {
			event = e
		}
	}
	if event.Kind != domain.EventKindItemUpdate || event.WorkItem != "HOT-77" || !strings.Contains(event.Summary, "Durum güncellendi") {
		t.Fatalf("event = %+v", event)
	}
	if link, _ := currentLink(t, s, "s1"); link.Key != "HOT-10" {
		t.Fatalf("maddesi olan konuşma yeniden bağlanmamalı: %+v", link)
	}
	// İkinci çağrı ilk yazanı değiştirmez (başka konuşmadan gelen aynı id).
	m.agent.markTracked("s2")
	_, _ = m.IngestAgentEvent("claude", updateHook("s2", "HOT-77", id, nil))
	eventually(t, "s2 olayı", func() bool { return len(sessionEvents(t, s, "s2")) == 1 })
	if got := updateRowSession(t, s, "HOT-77", id); got != "s1" {
		t.Fatalf("ilk yazan kalmalı: %q", got)
	}
}

func TestUpdateEventLinksUnlinkedSession(t *testing.T) {
	for name, response := range map[string]func(id int64) any{
		"object": func(id int64) any {
			return map[string]any{"key": "HOT-77", "update_id": id, "summary": "Durum güncellendi"}
		},
		"string": func(id int64) any {
			return fmt.Sprintf(`{"key":"HOT-77","update_id":%d,"summary":"Durum güncellendi"}`, id)
		},
		"blocks": func(id int64) any {
			return []map[string]string{{"type": "text", "text": fmt.Sprintf(`{"key":"HOT-77","update_id":%d,"summary":"Durum güncellendi"}`, id)}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			m, s, _ := agentTestManager(t, Config{})
			id := writeUpdateRow(t, s, "HOT-77")
			if sessionWorkItem(s, "s1") != "" {
				t.Fatal("başlangıçta maddesiz")
			}
			_, _ = m.IngestAgentEvent("claude", updateHook("s1", "HOT-77", id, response(id)))
			eventually(t, "açık bağ", func() bool { link, ok := currentLink(t, s, "s1"); return ok && link.Key == "HOT-77" })
			if link, _ := currentLink(t, s, "s1"); link.Source != domain.LinkSourceExplicit || sessionWorkItem(s, "s1") != "HOT-77" {
				t.Fatalf("link = %+v", link)
			}
			eventually(t, "konuşma yazıldı", func() bool { return updateRowSession(t, s, "HOT-77", id) == "s1" })
		})
	}
	// Geçersiz anahtar bağ kurmaz ama satırın konuşmasını yine yazar.
	m, s, _ := agentTestManager(t, Config{})
	id := writeUpdateRow(t, s, "HOT-77")
	h := updateHook("s1", "HOT-77", id, nil)
	h.ToolInput = json.RawMessage(`{"key":"bozuk anahtar"}`)
	_, _ = m.IngestAgentEvent("claude", h)
	eventually(t, "olay", func() bool { return len(sessionEvents(t, s, "s1")) == 1 })
	if _, ok := currentLink(t, s, "s1"); ok {
		t.Error("geçersiz anahtar bağ kurmamalı")
	}
}

func TestUpdateEventUntrackedIgnored(t *testing.T) {
	m, s, _ := agentGateManager(t, Config{}) // hiçbir oturum takipte değil
	id := writeUpdateRow(t, s, "HOT-77")
	_, _ = m.IngestAgentEvent("claude", updateHook("s9", "HOT-77", id, nil))
	time.Sleep(250 * time.Millisecond)
	if got := updateRowSession(t, s, "HOT-77", id); got != "" {
		t.Errorf("takipsiz konuşma satırı sahiplenmemeli: %q", got)
	}
	if _, ok := currentLink(t, s, "s9"); ok {
		t.Error("takipsiz konuşma bağlanmamalı")
	}
	if _, err := s.AgentSession(context.Background(), "s9"); err == nil {
		t.Error("takipsiz konuşma satır oluşturmamalı")
	}
}

// TestUpdateEventWithoutChangeStillLinks: değişiklik olmayan (update_id 0) başarılı çağrı da maddesiz konuşmayı bağlar; olay activity kalabilir.
func TestUpdateEventWithoutChangeStillLinks(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	_, _ = m.IngestAgentEvent("claude", updateHook("s1", "HOT-77", 0, nil))
	eventually(t, "olay", func() bool { return len(sessionEvents(t, s, "s1")) == 1 })
	if e := sessionEvents(t, s, "s1")[0]; e.Kind != domain.EventKindActivity {
		t.Errorf("değişiklik olmayan çağrı milestone değil: %+v", e)
	}
	eventually(t, "açık bağ", func() bool { link, ok := currentLink(t, s, "s1"); return ok && link.Key == "HOT-77" })
	if link, _ := currentLink(t, s, "s1"); link.Source != domain.LinkSourceExplicit {
		t.Fatalf("link = %+v", link)
	}
	// Maddesi olan konuşma yeniden bağlanmaz; hatalı yanıt ve başarısız çağrı bağ kurmaz.
	_, _ = m.IngestAgentEvent("claude", updateHook("s1", "HOT-88", 0, nil))
	m.agent.markTracked("s2")
	_, _ = m.IngestAgentEvent("claude", updateHook("s2", "HOT-99", 0, map[string]any{"error": "x"}))
	failed := updateHook("s2", "HOT-98", 0, nil)
	failed.HookEventName = "PostToolUseFailure"
	_, _ = m.IngestAgentEvent("claude", failed)
	eventually(t, "s2 olayları", func() bool { return len(sessionEvents(t, s, "s2")) == 2 })
	time.Sleep(200 * time.Millisecond)
	if link, _ := currentLink(t, s, "s1"); link.Key != "HOT-77" {
		t.Errorf("bağ korunmalı: %+v", link)
	}
	if _, ok := currentLink(t, s, "s2"); ok {
		t.Error("hatalı yanıt ve başarısız çağrı bağ kurmaz")
	}
}

// Canlıda görülen vaka (HOT-40093, DEV-21545): konuşma MCP aracı yerine Bash ile (curl, betik) agent-update ucuna yazdı; güncelleme satırı sahipsiz kalıyor ve
// çizelgede "Bir sohbet" görünüyordu. Çıktıdaki update_id'ler konuşmaya bağlanır.
func TestBashAgentUpdateCallsAttributeTheRowsToTheSession(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	first := writeUpdateRow(t, s, "HOT-77")
	second := writeUpdateRow(t, s, "HOT-78")
	other := writeUpdateRow(t, s, "HOT-79")
	curl := func(ids ...int64) agents.HookInput {
		var out string
		for _, id := range ids {
			out += fmt.Sprintf(`{"key":"HOT-77","phase":"development","record":{"status_note":"x"},"refs":[],"summary":"Durum güncellendi","title":"","update_id":%d}`+"\n", id)
		}
		return toolHook("s1", "Bash", map[string]any{"command": "curl -s -X POST http://127.0.0.1:4242/api/work-items/HOT-77/agent-update -d @/tmp/body.json"}, map[string]any{"stdout": out, "stderr": ""})
	}
	_, _ = m.IngestAgentEvent("claude", curl(first, second))
	eventually(t, "iki satır da konuşmaya bağlandı", func() bool {
		return updateRowSession(t, s, "HOT-77", first) == "s1" && updateRowSession(t, s, "HOT-78", second) == "s1"
	})
	if got := updateRowSession(t, s, "HOT-79", other); got != "" {
		t.Errorf("çıktıda olmayan satıra dokunulmamalı: %q", got)
	}
	// Olay sıradan bir Bash olayıdır (milestone değil); başka çıktı ya da başarısız komut satır sahiplenmez.
	for _, e := range sessionEvents(t, s, "s1") {
		if e.Kind == domain.EventKindItemUpdate {
			t.Errorf("Bash olayı item_update olmamalı: %+v", e)
		}
	}
	for name, h := range map[string]agents.HookInput{
		"update_id var, kayıt yok": toolHook("s1", "Bash", map[string]any{"command": "echo"}, map[string]any{"stdout": fmt.Sprintf(`{"update_id":%d}`, other)}),
		"başarısız komut": func() agents.HookInput {
			h := toolHook("s1", "Bash", map[string]any{"command": "curl"}, map[string]any{"stdout": fmt.Sprintf(`{"record":{},"update_id":%d}`, other)})
			h.HookEventName = "PostToolUseFailure"
			return h
		}(),
	} {
		_, _ = m.IngestAgentEvent("claude", h)
		time.Sleep(150 * time.Millisecond)
		if got := updateRowSession(t, s, "HOT-79", other); got != "" {
			t.Errorf("%s: satır sahiplenilmemeli: %q", name, got)
		}
	}
}

// MCP aracının gerçek yanıt biçimleri: JSON bloğu ve ardından "Uyarı:" satırı (iki metin bloğu), sarmalayıcı nesne, JSON metni; update_id sayı ya da metin olabilir.
func TestUpdateEventAttributesInTheRealMCPResponseShapes(t *testing.T) {
	body := func(id string) string {
		return `{"key":"HOT-77","phase":"todo","record":{"status_note":"x"},"refs":[],"summary":"Durum güncellendi","update_id":` + id + `,"warning":"Jira durumu bilinmiyor, jira_get_issue(HOT-77) çağır"}`
	}
	shapes := map[string]func(id int64) any{
		"iki metin bloğu (JSON + uyarı)": func(id int64) any {
			return []map[string]string{{"type": "text", "text": body(fmt.Sprint(id))}, {"type": "text", "text": "Uyarı: Jira durumu bilinmiyor, jira_get_issue(HOT-77) çağır"}}
		},
		"content sarmalayıcısı": func(id int64) any {
			return map[string]any{"content": []map[string]string{{"type": "text", "text": body(fmt.Sprint(id))}}}
		},
		"structuredContent ile": func(id int64) any {
			return map[string]any{"content": []map[string]string{{"type": "text", "text": body(fmt.Sprint(id))}}, "structuredContent": map[string]any{"key": "HOT-77", "update_id": id}}
		},
		"update_id metin": func(id int64) any {
			return map[string]any{"key": "HOT-77", "update_id": fmt.Sprint(id), "summary": "Durum güncellendi"}
		},
		"JSON metni ve uyarı satırı": func(id int64) any { return body(fmt.Sprint(id)) + "\nUyarı: Jira durumu bilinmiyor" },
	}
	for name, shape := range shapes {
		t.Run(name, func(t *testing.T) {
			m, s, _ := agentTestManager(t, Config{})
			id := writeUpdateRow(t, s, "HOT-77")
			_, _ = m.IngestAgentEvent("claude", updateHook("s1", "HOT-77", id, shape(id)))
			eventually(t, "satırın konuşması yazıldı", func() bool { return updateRowSession(t, s, "HOT-77", id) == "s1" })
		})
	}
}

// jira_status ile yazılan geçiş satırının yapanı, çağrıyı yapan takipli konuşmanın kısa kimliğidir; konuşma bilinmiyorsa boş kalır.
func TestUpdateEventAttributesTheObservedJiraTransitionToTheSession(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	ctx := context.Background()
	if err := s.UpsertWorkItem(ctx, &domain.WorkItem{Key: "HOT-77", Status: "Backlog", Source: domain.WorkItemSourceManual}); err != nil {
		t.Fatal(err)
	}
	transitionID, err := s.ObserveWorkItemStatus(ctx, "HOT-77", "In Development", "in_progress", time.Now())
	if err != nil || transitionID == 0 {
		t.Fatalf("geçiş: %d %v", transitionID, err)
	}
	response := map[string]any{"key": "HOT-77", "update_id": 0, "summary": "", "jira_status": "In Development", "jira_transition_id": transitionID}
	m.agent.markTracked("sess-with-long-id")
	_, _ = m.IngestAgentEvent("claude", updateHook("sess-with-long-id", "HOT-77", 0, response))
	eventually(t, "geçişin yapanı", func() bool {
		transitions, _ := s.WorkItemTransitions(ctx, "HOT-77")
		return len(transitions) == 1 && transitions[0].Actor == "sess-wit"
	})
	// İlk yazan kazanır: başka konuşma yapanı değiştirmez.
	m.agent.markTracked("other-session")
	_, _ = m.IngestAgentEvent("claude", updateHook("other-session", "HOT-77", 0, response))
	time.Sleep(200 * time.Millisecond)
	if transitions, _ := s.WorkItemTransitions(ctx, "HOT-77"); transitions[0].Actor != "sess-wit" {
		t.Errorf("yapan değişmemeli: %q", transitions[0].Actor)
	}
}

// Aramada görülen işin türü öğrenilir ama panoya madde açılmaz; bozuk anahtar saklanmaz, tür içermeyen sonraki yanıt bilineni silmez.
func TestJiraSearchTeachesIssueTypesWithoutOpeningItems(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	ctx := context.Background()
	search := func(text string) {
		h := jiraFixture(t, "post_tool_use_jira_get_issue.json")
		h.ToolName = "mcp__weg-jira__jira_search"
		h.ToolUseID = text // aynı kimlikli olay ikinci kez işlenmez
		h.ToolResponse, _ = json.Marshal([]any{map[string]any{"type": "text", "text": text}})
		_, _ = m.IngestAgentEvent("claude", h)
	}
	types := func() map[string]string {
		got, err := s.JiraIssueTypes(ctx, []string{"DEV-7", "HOT-8", "x"})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	search(`{"issues":[{"key":"DEV-7","issuetype":"SQL Request"},{"key":"HOT-8","issuetype":"Epic"},{"key":"x","issuetype":"Bug"}]}`)
	eventually(t, "türler öğrenildi", func() bool { return len(types()) == 2 })
	if got := types(); got["DEV-7"] != "SQL Request" || got["HOT-8"] != "Epic" {
		t.Fatalf("types = %v", got)
	}
	if _, err := s.WorkItem(ctx, "HOT-8"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("arama madde açmamalı: %v", err)
	}
	search(`{"issues":[{"key":"HOT-8","summary":"S"},{"key":"DEV-7","issuetype":"Task"}]}`)
	eventually(t, "tür güncellendi", func() bool { return types()["DEV-7"] == "Task" })
	if got := types(); got["HOT-8"] != "Epic" {
		t.Fatalf("türsüz yanıt bilineni sildi: %v", got)
	}
}

// Claude Code tur bittikten sonra kendi yardımcısını kapatır; sohbet yine de boşta kalmalı ve alt ajan listesi şişmemelidir.
func TestHelperStopAfterTurnKeepsSessionIdle(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	stop := hook("s1", "SubagentStop")
	stop.AgentID = "helper"
	// s2 sıradaki son olaydır: o yazıldıysa yardımcının olayı da işlenmiştir.
	for _, h := range []agents.HookInput{hook("s1", "UserPromptSubmit"), hook("s1", "Stop"), stop, hook("s2", "Stop")} {
		if _, err := m.IngestAgentEvent("claude", h); err != nil {
			t.Fatal(err)
		}
	}
	eventually(t, "son olay", func() bool { _, err := s.AgentSession(context.Background(), "s2"); return err == nil })
	got, _ := s.AgentSession(context.Background(), "s1")
	if got.State != domain.AgentYourTurn || len(got.Subagents) != 0 {
		t.Fatalf("durum = %q, alt ajanlar = %+v", got.State, got.Subagents)
	}
}
