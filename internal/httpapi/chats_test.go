package httpapi

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/chat"
	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/events"
	runtimepkg "github.com/agentshell/agentshell/internal/runtime"
	"github.com/agentshell/agentshell/internal/store"
)

// chatServer gerçek Manager ve sahte claude betiğiyle (chat/testdata) bir sunucu kurar; gerçek claude hiç çalışmaz.
func chatServer(t *testing.T, tune ...func(*chat.Config)) (*httptest.Server, *runtimepkg.Manager, string) {
	t.Helper()
	script, err := filepath.Abs(filepath.Join("..", "chat", "testdata", "fake-claude.sh"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	m := runtimepkg.NewManager(st, events.New(), runtimepkg.Config{DataDir: dir, StopGrace: 100 * time.Millisecond, PollInterval: time.Hour})
	cfg := chat.Config{
		Sessions: m,
		CLI:      func(context.Context) (string, string, error) { return script, chat.SourceSetting, nil },
		Env:      []string{"FAKE_LOG=" + filepath.Join(dir, "fake.log")},
	}
	for _, fn := range tune {
		fn(&cfg)
	}
	runner := chat.NewRunner(cfg)
	srv := httptest.NewServer(New(m, nil, WithChats(runner)))
	t.Cleanup(func() { srv.Close(); runner.Close(); m.Close(); st.Close() })
	cwd, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return srv, m, cwd
}

func panelDo(t *testing.T, srv *httptest.Server, method, path string, body any, headers map[string]string) (int, []byte) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req, err := http.NewRequest(method, srv.URL+path, &buf)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if headers == nil {
		headers = map[string]string{"Origin": srv.URL}
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out bytes.Buffer
	_, _ = out.ReadFrom(resp.Body)
	return resp.StatusCode, out.Bytes()
}

func TestChatEndpointsGuards(t *testing.T) {
	srv, m, cwd := chatServer(t)
	seedAgent(t, m, domain.AgentSession{ID: "plain", Client: "claude-code", Title: "Hook oturumu"})
	if err := m.Store().SetAgentTracking(context.Background(), "plain", false, time.Now()); err != nil {
		t.Fatal(err)
	}
	start := map[string]any{"cwd": cwd, "prompt": "merhaba"}

	// Panel dışından gelen her istek 403 alır; hiçbir sohbet başlamaz.
	for name, headers := range map[string]map[string]string{
		"cross origin":     {"Origin": "https://evil.example.com"},
		"other port":       {"Origin": "http://127.0.0.1:1"},
		"mcp header":       {"Origin": srv.URL, "X-AgentShell-MCP-Client": "Claude Code"},
		"mcp header only":  {"X-AgentShell-MCP-Client": "Cursor"},
		"no headers":       {},
		"cross-site fetch": {"Sec-Fetch-Site": "cross-site"},
	} {
		for _, route := range []struct{ method, path string }{
			{http.MethodPost, "/api/chats"}, {http.MethodPost, "/api/chats/plain/messages"}, {http.MethodPost, "/api/chats/plain/interrupt"},
			{http.MethodPost, "/api/chats/plain/approvals/r1"}, {http.MethodGet, "/api/chats/plain"}, {http.MethodGet, "/api/chats/plain/events"},
		} {
			if status, _ := panelDo(t, srv, route.method, route.path, start, headersOrEmpty(headers)); status != http.StatusForbidden {
				t.Errorf("%s %s %s: %d, 403 beklenirdi", name, route.method, route.path, status)
			}
		}
	}
	if sessions := allChatSessions(t, m); len(sessions) != 1 {
		t.Fatalf("reddedilen istekler oturum yarattı: %d", len(sessions))
	}

	// Takipsiz ve bilinmeyen oturum 404.
	for _, id := range []string{"plain", "ghost"} {
		if status, _ := panelDo(t, srv, http.MethodPost, "/api/chats/"+id+"/messages", map[string]string{"text": "x"}, nil); status != http.StatusNotFound {
			t.Errorf("%s mesaj: %d", id, status)
		}
		if status, _ := panelDo(t, srv, http.MethodGet, "/api/chats/"+id+"/events", nil, nil); status != http.StatusNotFound {
			t.Errorf("%s olaylar: %d", id, status)
		}
		if status, _ := panelDo(t, srv, http.MethodPost, "/api/chats/"+id+"/interrupt", nil, nil); status != http.StatusNotFound {
			t.Errorf("%s interrupt: %d", id, status)
		}
	}
	// Yanlış yöntem 405; geçersiz girdi 400.
	if status, _ := panelDo(t, srv, http.MethodGet, "/api/chats", nil, nil); status != http.StatusMethodNotAllowed {
		t.Errorf("GET /api/chats: %d", status)
	}
	for name, body := range map[string]map[string]any{
		"bypass kipi":     {"cwd": cwd, "prompt": "x", "permission_mode": "bypassPermissions"},
		"geçersiz madde":  {"cwd": cwd, "prompt": "x", "work_item": "hot 5"},
		"göreli klasör":   {"cwd": "relative", "prompt": "x"},
		"boş istem":       {"cwd": cwd, "prompt": " "},
		"bilinmeyen alan": {"cwd": cwd, "prompt": "x", "dangerously_skip_permissions": true},
	} {
		if status, _ := panelDo(t, srv, http.MethodPost, "/api/chats", body, nil); status != http.StatusBadRequest {
			t.Errorf("%s: %d, 400 beklenirdi", name, status)
		}
	}
	if sessions := allChatSessions(t, m); len(sessions) != 1 {
		t.Errorf("geçersiz istekler oturum yarattı: %d", len(sessions))
	}
}

func headersOrEmpty(h map[string]string) map[string]string {
	if h == nil {
		return map[string]string{}
	}
	return h
}

func allChatSessions(t *testing.T, m *runtimepkg.Manager) []domain.AgentSession {
	t.Helper()
	list, err := m.Store().AgentSessions(context.Background(), store.AgentSessionFilter{IncludeEnded: true, IncludeUntracked: true, Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	return list
}

// sseReader sunucu gönderimli akıştan (event, data) çiftlerini okur.
type sseReader struct {
	events chan [2]string
	cancel context.CancelFunc
}

func openStream(t *testing.T, srv *httptest.Server, path string) *sseReader {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+path, nil)
	req.Header.Set("Origin", srv.URL)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		cancel()
		t.Fatalf("akış: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	r := &sseReader{events: make(chan [2]string, 64), cancel: cancel}
	go func() {
		defer resp.Body.Close()
		defer close(r.events)
		scanner := bufio.NewScanner(resp.Body)
		scanner.Buffer(make([]byte, 1<<20), 1<<20)
		var name string
		for scanner.Scan() {
			line := scanner.Text()
			switch {
			case strings.HasPrefix(line, "event: "):
				name = strings.TrimPrefix(line, "event: ")
			case strings.HasPrefix(line, "data: "):
				r.events <- [2]string{name, strings.TrimPrefix(line, "data: ")}
			}
		}
	}()
	t.Cleanup(cancel)
	return r
}

func (r *sseReader) waitFor(t *testing.T, name string) string {
	t.Helper()
	deadline := time.After(8 * time.Second)
	for {
		select {
		case e, ok := <-r.events:
			if !ok {
				t.Fatalf("akış kapandı, %q gelmedi", name)
			}
			if e[0] == name {
				return e[1]
			}
		case <-deadline:
			t.Fatalf("zamanında gelmedi: %s", name)
		}
	}
}

func TestChatLifecycleOverHTTP(t *testing.T) {
	srv, m, cwd := chatServer(t)
	var started struct {
		ID      string `json:"id"`
		Session struct {
			Title   string `json:"title"`
			Tracked bool   `json:"tracked"`
			WebRun  bool   `json:"web_run"`
		} `json:"session"`
	}
	status, body := panelDo(t, srv, http.MethodPost, "/api/chats", map[string]any{"cwd": cwd, "prompt": "NEEDAPPROVAL ilk satır\nikinci", "work_item": "HOT-7"}, nil)
	if status != http.StatusCreated {
		t.Fatalf("başlat: %d %s", status, body)
	}
	if err := json.Unmarshal(body, &started); err != nil || started.ID == "" || !started.Session.Tracked || started.Session.Title != "NEEDAPPROVAL ilk satır" {
		t.Fatalf("yanıt: %s", body)
	}
	session, err := m.Store().AgentSession(context.Background(), started.ID)
	if err != nil || session.WorkItem != "HOT-7" || !session.WebRun {
		t.Fatalf("session = %+v err=%v", session, err)
	}

	// Akış anlık durumla başlar ve bekleyen onayı taşır (abonelik onaydan sonra açılmış olsa bile durum onu söyler).
	stream := openStream(t, srv, "/api/chats/"+started.ID+"/events")
	var initial chat.Event
	if err = json.Unmarshal([]byte(stream.waitFor(t, "state")), &initial); err != nil || initial.State == nil || !initial.State.Running {
		t.Fatalf("ilk olay: %+v %v", initial, err)
	}
	deadline := time.Now().Add(8 * time.Second)
	var state struct {
		State chat.State `json:"state"`
	}
	for len(state.State.PendingApprovals) == 0 && time.Now().Before(deadline) {
		_, raw := panelDo(t, srv, http.MethodGet, "/api/chats/"+started.ID, nil, nil)
		_ = json.Unmarshal(raw, &state)
		time.Sleep(20 * time.Millisecond)
	}
	if len(state.State.PendingApprovals) != 1 || state.State.PendingApprovals[0].RequestID != "req-approval-1" {
		t.Fatalf("bekleyen onay: %+v", state)
	}
	if status, body = panelDo(t, srv, http.MethodPost, "/api/chats/"+started.ID+"/approvals/yok", map[string]string{"behavior": "allow"}, nil); status != http.StatusNotFound {
		t.Errorf("olmayan onay: %d %s", status, body)
	}
	if status, body = panelDo(t, srv, http.MethodPost, "/api/chats/"+started.ID+"/approvals/req-approval-1", map[string]string{"behavior": "belki"}, nil); status != http.StatusBadRequest {
		t.Errorf("geçersiz karar: %d %s", status, body)
	}
	if status, body = panelDo(t, srv, http.MethodPost, "/api/chats/"+started.ID+"/approvals/req-approval-1", map[string]string{"behavior": "allow"}, nil); status != http.StatusOK {
		t.Fatalf("onay: %d %s", status, body)
	}
	var result chat.Event
	if err = json.Unmarshal([]byte(stream.waitFor(t, "result")), &result); err != nil || result.CostUSD <= 0 || result.IsError {
		t.Fatalf("result: %+v %v", result, err)
	}

	// Mesaj gönderme tur başlatır; yeni sonuç aynı akışa gelir.
	if status, body = panelDo(t, srv, http.MethodPost, "/api/chats/"+started.ID+"/messages", map[string]string{"text": "devam"}, nil); status != http.StatusAccepted {
		t.Fatalf("mesaj: %d %s", status, body)
	}
	stream.waitFor(t, "result")
	if status, _ = panelDo(t, srv, http.MethodPost, "/api/chats/"+started.ID+"/messages", map[string]string{"text": "  "}, nil); status != http.StatusBadRequest {
		t.Errorf("boş mesaj: %d", status)
	}
	// Süreç açıkken Interrupt kabul edilir.
	if status, body = panelDo(t, srv, http.MethodPost, "/api/chats/"+started.ID+"/interrupt", nil, nil); status != http.StatusAccepted {
		t.Errorf("interrupt: %d %s", status, body)
	}
	// Konuşma dosyası okunabilirliği: web_run oturumu takipsiz de olsa mesaj ucu 404 vermez (dosya yoksa 409).
	if status, _ = panelDo(t, srv, http.MethodGet, "/api/agents/"+started.ID+"/messages", nil, nil); status != http.StatusOK && status != http.StatusConflict {
		t.Errorf("mesaj sayfası: %d", status)
	}
}

func TestSettingsClaudeCLIPath(t *testing.T) {
	srv, _, _ := chatServer(t)
	script, _ := filepath.Abs(filepath.Join("..", "chat", "testdata", "fake-claude.sh"))
	notExec := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(notExec, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	put := func(path string) (int, map[string]any) {
		status, raw := panelDo(t, srv, http.MethodPut, "/api/settings", map[string]any{"claude_cli_path": path}, nil)
		var out map[string]any
		_ = json.Unmarshal(raw, &out)
		return status, out
	}
	if status, out := put(script); status != http.StatusOK || out["claude_cli_path"] != script {
		t.Fatalf("geçerli yol: %d %v", status, out)
	}
	for name, bad := range map[string]string{"göreli": "claude", "çalıştırılamaz": notExec, "olmayan": "/yok/claude", "klasör": t.TempDir()} {
		if status, _ := put(bad); status != http.StatusBadRequest {
			t.Errorf("%s: %d, 400 beklenirdi", name, status)
		}
	}
	if status, out := put(""); status != http.StatusOK || out["claude_cli_path"] != "" {
		t.Errorf("temizleme: %d %v", status, out)
	}
}

func TestChatFoldersListsRecentRepoRootsAndProjectsSubfolders(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, dir := range []string{"projects/hotel", "projects/agentshell", "projects/.hidden"} {
		if err := os.MkdirAll(filepath.Join(home, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(home, "projects", "notes.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	srv, m, _ := chatServer(t)
	seedAgent(t, m, domain.AgentSession{ID: "r1", Client: "claude-code", RepoRoot: "/Users/dev/projects/hotel-next-js", Cwd: "/Users/dev/projects"})
	seedAgent(t, m, domain.AgentSession{ID: "r2", Client: "claude-code", Cwd: "/Users/dev/scratch", LastEventAt: time.Now().Add(-time.Hour)})
	seedAgent(t, m, domain.AgentSession{ID: "r3", Client: "claude-code", RepoRoot: "/Users/dev/projects/hotel-next-js", LastEventAt: time.Now().Add(-2 * time.Hour)})
	for _, id := range []string{"r1", "r2", "r3"} {
		if err := m.Store().SetAgentTracking(context.Background(), id, true, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	status, body := panelDo(t, srv, http.MethodGet, "/api/chats/folders", nil, nil)
	if status != http.StatusOK {
		t.Fatalf("%d %s", status, body)
	}
	var out struct {
		Recent   []folderChoice `json:"recent"`
		Projects []folderChoice `json:"projects"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Recent) != 2 || out.Recent[0].Path != "/Users/dev/projects/hotel-next-js" || out.Recent[0].Name != "hotel-next-js" || out.Recent[1].Path != "/Users/dev/scratch" {
		t.Errorf("recent = %+v", out.Recent)
	}
	if len(out.Projects) != 2 || out.Projects[0].Name != "agentshell" || out.Projects[1].Path != filepath.Join(home, "projects", "hotel") {
		t.Errorf("projects = %+v", out.Projects)
	}
	if status, _ = panelDo(t, srv, http.MethodGet, "/api/chats/folders", nil, map[string]string{"Origin": "https://evil.example.com"}); status != http.StatusForbidden {
		t.Errorf("guard: %d", status)
	}
}

// Eşzamanlı süreç sınırı dolunca başlatma 429 ve Türkçe mesaj döner; satır yazılmaz.
func TestChatStartReturns429WhenTheProcessCapIsReached(t *testing.T) {
	srv, m, cwd := chatServer(t, func(c *chat.Config) { c.MaxProcesses = 1 })
	if status, body := panelDo(t, srv, http.MethodPost, "/api/chats", map[string]any{"cwd": cwd, "prompt": "SLOW bir"}, nil); status != http.StatusCreated {
		t.Fatalf("ilk: %d %s", status, body)
	}
	status, body := panelDo(t, srv, http.MethodPost, "/api/chats", map[string]any{"cwd": cwd, "prompt": "SLOW iki"}, nil)
	if status != http.StatusTooManyRequests || !strings.Contains(string(body), "en çok 8 sohbet süreci") {
		t.Fatalf("ikinci: %d %s", status, body)
	}
	if n := len(allChatSessions(t, m)); n != 1 {
		t.Errorf("oturum sayısı = %d", n)
	}
}

// claude_cli_path yalnız panelden değiştirilebilir; panel dışı istek 403 alır ve ayar değişmez. Başka ayarlar etkilenmez.
func TestSettingsClaudeCLIPathIsDashboardOnly(t *testing.T) {
	srv, _, _ := chatServer(t)
	script, _ := filepath.Abs(filepath.Join("..", "chat", "testdata", "fake-claude.sh"))
	for name, headers := range map[string]map[string]string{
		"cross origin": {"Origin": "https://evil.example.com"}, "mcp header": {"Origin": srv.URL, "X-AgentShell-MCP-Client": "Claude Code"}, "no headers": {},
	} {
		if status, _ := panelDo(t, srv, http.MethodPut, "/api/settings", map[string]any{"claude_cli_path": script}, headersOrEmpty(headers)); status != http.StatusForbidden {
			t.Errorf("%s: %d, 403 beklenirdi", name, status)
		}
	}
	status, raw := panelDo(t, srv, http.MethodGet, "/api/settings", nil, nil)
	var settings map[string]any
	_ = json.Unmarshal(raw, &settings)
	if status != http.StatusOK || settings["claude_cli_path"] != "" {
		t.Errorf("ayar değişmemeli: %d %v", status, settings)
	}
	// Başka bir ayar başlıksız istemciyle (CLI, betik) yazılmaya devam eder.
	if status, _ = panelDo(t, srv, http.MethodPut, "/api/settings", map[string]any{"http_history_limit": 3}, map[string]string{}); status != http.StatusOK {
		t.Errorf("http_history_limit: %d", status)
	}
}
