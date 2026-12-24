package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/agents"
	"github.com/agentshell/agentshell/internal/claudeplugin"
	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/events"
	runtimepkg "github.com/agentshell/agentshell/internal/runtime"
	"github.com/agentshell/agentshell/internal/store"
)

type agentListResponse struct {
	Agents []struct {
		domain.AgentSession
		EffectiveState string `json:"effective_state"`
		Color          int    `json:"color"`
	} `json:"agents"`
}

func postRaw(t *testing.T, url, body string) int {
	t.Helper()
	resp, err := http.Post(url, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode
}

// trackOverHTTP konuşmayı gerçek hook yoluyla (/agentshell:track istemi) takibe alır.
func trackOverHTTP(t *testing.T, base, session string) {
	t.Helper()
	body := fmt.Sprintf(`{"session_id":%q,"hook_event_name":"UserPromptSubmit","cwd":"/p","prompt":"/agentshell:track"}`, session)
	resp, err := http.Post(base+"/api/agent-events/claude-code", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("track %s: %d", session, resp.StatusCode)
	}
}

func seedAgent(t *testing.T, m *runtimepkg.Manager, s domain.AgentSession, repos ...string) {
	t.Helper()
	ctx := context.Background()
	if s.StartedAt.IsZero() {
		s.StartedAt = time.Now().UTC().Add(-time.Hour)
	}
	if s.LastEventAt.IsZero() {
		s.LastEventAt = time.Now().UTC()
	}
	if s.State == "" {
		s.State = domain.AgentWorking
	}
	s.StateSince = s.StartedAt
	if err := m.Store().UpsertAgentSession(ctx, &s); err != nil {
		t.Fatal(err)
	}
	// Yeni satırlar açıkça takibe alınana kadar takipsizdir.
	if err := m.Store().SetAgentTracking(ctx, s.ID, true, s.StartedAt); err != nil {
		t.Fatal(err)
	}
	for _, root := range repos {
		if err := m.Store().UpsertAgentSessionRepo(ctx, s.ID, domain.AgentSessionRepo{RepoRoot: root, Branch: "master", LastSeenAt: time.Now().UTC()}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAgentEventEndpointAccepts(t *testing.T) {
	srv, _ := testServer(t)
	trackOverHTTP(t, srv.URL, "s1")
	body := `{"session_id":"s1","hook_event_name":"SessionStart","cwd":"/projects","source":"startup","model":"claude-sonnet-5-5","brand_new_field":{"a":1}}`
	if status := postRaw(t, srv.URL+"/api/agent-events/claude-code", body); status != http.StatusNoContent {
		t.Fatalf("status %d", status)
	}
	var list agentListResponse
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		list = agentListResponse{}
		request(t, srv.Client(), "GET", srv.URL+"/api/agents", nil, &list)
		// Satır /track ile hemen oluşur; SessionStart'ın işlendiği model alanından anlaşılır.
		if len(list.Agents) == 1 && list.Agents[0].Model != "" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(list.Agents) != 1 {
		t.Fatal("oturum listede görünmedi")
	}
	a := list.Agents[0]
	if a.ID != "s1" || a.Client != "claude-code" || a.EffectiveState != domain.AgentYourTurn || a.Color < 0 || a.Color > 7 || a.Model != "claude-sonnet-5-5" {
		t.Fatalf("agent = %+v", a)
	}
}

func TestAgentEventEndpointLargeBody(t *testing.T) {
	srv, m := testServer(t)
	trackOverHTTP(t, srv.URL, "s1")
	huge := strings.Repeat("x", 5<<20)
	body := fmt.Sprintf(`{"session_id":"s1","hook_event_name":"PostToolUse","cwd":"/p","tool_name":"Bash","tool_input":{"command":"cat big"},"tool_response":{"stdout":%q}}`, huge)
	if status := postRaw(t, srv.URL+"/api/agent-events/claude-code", body); status != http.StatusNoContent {
		t.Fatalf("status %d", status)
	}
	var events []domain.AgentEvent
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && len(events) == 0 {
		events, _, _ = m.Store().AgentEvents(context.Background(), "s1", "", 10)
		time.Sleep(20 * time.Millisecond)
	}
	if len(events) != 1 {
		t.Fatalf("%d olay yazıldı", len(events))
	}
	e := events[0]
	for name, value := range map[string]string{"summary": e.Summary, "tool_name": e.ToolName, "work_item": e.WorkItem, "kind": e.Kind, "refs": fmt.Sprint(e.Refs)} {
		if len(value) > 300 {
			t.Errorf("%s %d karakter", name, len(value))
		}
	}
}

func TestAgentEventEndpointRejects(t *testing.T) {
	srv, _ := testServer(t)
	url := srv.URL + "/api/agent-events/claude-code"
	if status := postRaw(t, url, `{"hook_event_name":"Stop"}`); status != http.StatusBadRequest {
		t.Errorf("session_id yok: %d", status)
	}
	if status := postRaw(t, url, `{"session_id":"s"}`); status != http.StatusBadRequest {
		t.Errorf("hook_event_name yok: %d", status)
	}
	if status := postRaw(t, url, `{not json`); status != http.StatusBadRequest {
		t.Errorf("bozuk JSON: %d", status)
	}
	tooBig := `{"session_id":"s","hook_event_name":"Stop","pad":"` + strings.Repeat("x", 17<<20) + `"}`
	if status := postRaw(t, url, tooBig); status != http.StatusRequestEntityTooLarge {
		t.Errorf("17 MiB: %d", status)
	}
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("GET: %d", resp.StatusCode)
	}
	if status := postRaw(t, srv.URL+"/api/agent-events/unknown-client", `{}`); status != http.StatusNotFound {
		t.Errorf("bilinmeyen istemci: %d", status)
	}
}

func TestAgentsListAndEvents(t *testing.T) {
	srv, m := testServer(t)
	ended := time.Now().UTC().Add(-time.Hour)
	seedAgent(t, m, domain.AgentSession{ID: "s1", Client: "claude-code", Title: "Biri", State: domain.AgentWorking, LastEventAt: time.Now().UTC().Add(-2 * time.Hour)}, "/work/a")
	seedAgent(t, m, domain.AgentSession{ID: "s2", Client: "claude-code", State: domain.AgentEnded, EndedAt: &ended, EndReason: "exit", LastEventAt: ended})
	base := time.Now().UTC().Add(-time.Hour)
	var events []domain.AgentEvent
	for i := 1; i <= 5; i++ {
		events = append(events, domain.AgentEvent{ID: fmt.Sprintf("e%d", i), SessionID: "s1", At: base.Add(time.Duration(i) * time.Minute), Kind: domain.EventKindActivity, OK: true, Summary: fmt.Sprintf("olay %d", i)})
	}
	if err := m.Store().InsertAgentEvents(context.Background(), events); err != nil {
		t.Fatal(err)
	}

	var list agentListResponse
	request(t, srv.Client(), "GET", srv.URL+"/api/agents", nil, &list)
	if len(list.Agents) != 1 || list.Agents[0].ID != "s1" {
		t.Fatalf("bitmiş oturum gizli olmalı: %+v", list.Agents)
	}
	// 2 saattir sessiz çalışan oturum takılmış görünür; renk kimlikten kararlı türetilir.
	if list.Agents[0].EffectiveState != domain.AgentStale || len(list.Agents[0].Repos) != 1 {
		t.Fatalf("agent = %+v", list.Agents[0])
	}
	first := list.Agents[0].Color
	list = agentListResponse{}
	request(t, srv.Client(), "GET", srv.URL+"/api/agents?include_ended=true", nil, &list)
	// Son olay zamanına göre yeniden eskiye: bitmiş s2 (1 saat önce) s1'den (2 saat önce) önce gelir.
	if len(list.Agents) != 2 || list.Agents[0].ID != "s2" || list.Agents[0].EffectiveState != domain.AgentEnded || list.Agents[1].Color != first {
		t.Fatalf("include_ended: %+v", list.Agents)
	}
	list = agentListResponse{}
	request(t, srv.Client(), "GET", srv.URL+"/api/agents?include_ended=true&limit=1", nil, &list)
	if len(list.Agents) != 1 {
		t.Fatalf("limit: %d", len(list.Agents))
	}

	var one struct {
		domain.AgentSession
		EffectiveState string `json:"effective_state"`
	}
	if status := request(t, srv.Client(), "GET", srv.URL+"/api/agents/s1", nil, &one); status != 200 || one.ID != "s1" || len(one.Repos) != 1 {
		t.Fatalf("tek oturum: %d %+v", status, one)
	}
	if status := request(t, srv.Client(), "GET", srv.URL+"/api/agents/missing", nil, nil); status != 404 {
		t.Fatalf("olmayan oturum: %d", status)
	}

	type page struct {
		Events     []domain.AgentEvent `json:"events"`
		NextCursor string              `json:"next_cursor"`
	}
	var p1, p2, p3 page
	request(t, srv.Client(), "GET", srv.URL+"/api/agents/s1/events?limit=2", nil, &p1)
	if len(p1.Events) != 2 || p1.Events[0].ID != "e5" || p1.NextCursor != "e4" {
		t.Fatalf("sayfa 1: %+v", p1)
	}
	request(t, srv.Client(), "GET", srv.URL+"/api/agents/s1/events?limit=2&cursor="+p1.NextCursor, nil, &p2)
	if len(p2.Events) != 2 || p2.Events[0].ID != "e3" || p2.NextCursor != "e2" {
		t.Fatalf("sayfa 2: %+v", p2)
	}
	request(t, srv.Client(), "GET", srv.URL+"/api/agents/s1/events?limit=2&cursor="+p2.NextCursor, nil, &p3)
	if len(p3.Events) != 1 || p3.NextCursor != "" {
		t.Fatalf("sayfa 3: %+v", p3)
	}
	var def page
	request(t, srv.Client(), "GET", srv.URL+"/api/agents/s1/events", nil, &def)
	if len(def.Events) != 5 {
		t.Fatalf("varsayılan limit: %d", len(def.Events))
	}
	var empty page
	request(t, srv.Client(), "GET", srv.URL+"/api/agents/s2/events", nil, &empty)
	if empty.Events == nil {
		t.Error("olaysız oturumda events null döndü")
	}
}

func TestAgentsProjectFilter(t *testing.T) {
	srv, m := testServer(t)
	ctx := context.Background()
	now := time.Now().UTC()
	if err := m.Store().SaveProject(ctx, &domain.Project{ID: "p1", Name: "Proje", RootPath: "/work/proj", Kind: "product", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	seedAgent(t, m, domain.AgentSession{ID: "in-repo"}, "/work/proj/hotel")
	seedAgent(t, m, domain.AgentSession{ID: "prefix-trap"}, "/work/projx")
	seedAgent(t, m, domain.AgentSession{ID: "cwd-only", Cwd: "/work/proj/sub"})
	seedAgent(t, m, domain.AgentSession{ID: "root-itself"}, "/work/proj")
	seedAgent(t, m, domain.AgentSession{ID: "elsewhere", Cwd: "/work/proj/ignored-because-repo"}, "/other/repo")
	seedAgent(t, m, domain.AgentSession{ID: "nowhere"})

	var list agentListResponse
	if status := request(t, srv.Client(), "GET", srv.URL+"/api/agents?project_id=p1", nil, &list); status != 200 {
		t.Fatalf("status %d", status)
	}
	got := map[string]bool{}
	for _, a := range list.Agents {
		got[a.ID] = true
	}
	want := map[string]bool{"in-repo": true, "cwd-only": true, "root-itself": true}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for id := range want {
		if !got[id] {
			t.Errorf("%s eksik: %v", id, got)
		}
	}
	if status := request(t, srv.Client(), "GET", srv.URL+"/api/agents?project_id=missing", nil, nil); status != 404 {
		t.Errorf("olmayan proje: %d", status)
	}
}

func TestAgentScreenshotOnlyServesRecordedPath(t *testing.T) {
	srv, m := testServer(t)
	ctx := context.Background()
	dir := t.TempDir()
	png := append([]byte("\x89PNG\r\n\x1a\n"), []byte("fake image body")...)
	shot := filepath.Join(dir, "shot.png")
	if err := os.WriteFile(shot, png, 0o600); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(secret, []byte("gizli"), 0o600); err != nil {
		t.Fatal(err)
	}
	seedAgent(t, m, domain.AgentSession{ID: "s1"})
	seedAgent(t, m, domain.AgentSession{ID: "s2"})
	at := time.Now().UTC()
	events := []domain.AgentEvent{
		{ID: "ok", SessionID: "s1", At: at, Kind: domain.EventKindBrowserTest, Refs: map[string]any{"screenshot": shot}},
		{ID: "text", SessionID: "s1", At: at, Kind: domain.EventKindBrowserTest, Refs: map[string]any{"screenshot": secret}},
		{ID: "relative", SessionID: "s1", At: at, Kind: domain.EventKindBrowserTest, Refs: map[string]any{"screenshot": "shot.png"}},
		{ID: "gone", SessionID: "s1", At: at, Kind: domain.EventKindBrowserTest, Refs: map[string]any{"screenshot": filepath.Join(dir, "gone.png")}},
		{ID: "dir", SessionID: "s1", At: at, Kind: domain.EventKindBrowserTest, Refs: map[string]any{"screenshot": dir + ".png"}},
		{ID: "none", SessionID: "s1", At: at, Kind: domain.EventKindActivity},
	}
	if err := m.Store().InsertAgentEvents(ctx, events); err != nil {
		t.Fatal(err)
	}
	get := func(path string) (*http.Response, []byte) {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp, body
	}
	resp, body := get("/api/agents/s1/events/ok/screenshot")
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/png" || !bytes.Equal(body, png) {
		t.Fatalf("status %d type %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	for _, path := range []string{
		"/api/agents/s1/events/missing/screenshot",
		"/api/agents/s2/events/ok/screenshot", // başka oturumun olayı
		"/api/agents/s1/events/text/screenshot",
		"/api/agents/s1/events/relative/screenshot",
		"/api/agents/s1/events/gone/screenshot",
		"/api/agents/s1/events/dir/screenshot",
		"/api/agents/s1/events/none/screenshot",
		"/api/agents/s1/events/ok/screenshot?path=" + secret,
	} {
		if resp, _ := get(path); resp.StatusCode != 404 {
			t.Errorf("%s: %d, beklenen 404", path, resp.StatusCode)
		}
	}
	// Yalnız GET.
	if status := postRaw(t, srv.URL+"/api/agents/s1/events/ok/screenshot", "{}"); status != http.StatusMethodNotAllowed {
		t.Errorf("POST: %d", status)
	}
}

// httpFakeCLI eklenti komutlarını kaydeder; failOn doluysa o komut hata verir.
type httpFakeCLI struct {
	mu     sync.Mutex
	calls  []string
	failOn string
}

func (f *httpFakeCLI) Run(_ context.Context, args ...string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	line := strings.Join(args, " ")
	f.calls = append(f.calls, line)
	if f.failOn != "" && strings.Contains(line, f.failOn) {
		return "komut çıktısı", errors.New("exit 1")
	}
	return "ok", nil
}

func (f *httpFakeCLI) lines() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

type integrationEnv struct {
	srv      *httptest.Server
	cli      *httpFakeCLI
	m        *runtimepkg.Manager
	home     string
	settings string
	repair   *claudeplugin.Repair
}

func newIntegration(t *testing.T, settingsPath, listenAddr string, withPlugin bool) *integrationEnv {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	m := runtimepkg.NewManager(st, events.New(), runtimepkg.Config{DataDir: dir, StopGrace: 100 * time.Millisecond, PollInterval: time.Hour})
	env := &integrationEnv{cli: &httpFakeCLI{}, m: m, home: t.TempDir()}
	// "@home": ayar dosyası eklenti servisinin okuduğu ~/.claude/settings.json ile aynı yerde olsun.
	if settingsPath == "@home" {
		settingsPath = filepath.Join(env.home, ".claude", "settings.json")
		if err = os.MkdirAll(filepath.Dir(settingsPath), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	env.settings = settingsPath
	options := []Option{WithListenAddr(listenAddr), WithClaudeSettingsPath(settingsPath)}
	if withPlugin {
		hookURL, _ := agents.HookURLFor(listenAddr)
		service := &claudeplugin.Service{Home: env.home, Version: "0.2.0", HookURL: hookURL, CLI: env.cli,
			Probe: func(context.Context) (string, bool) { return "2.1.227 (Claude Code)", true }}
		env.repair = &claudeplugin.Repair{Service: service, Enabled: func() bool { return st.ClaudePluginRepair(context.Background()) }}
		options = append(options, WithClaudePlugin(service, env.repair))
	}
	env.srv = httptest.NewServer(New(m, nil, options...))
	t.Cleanup(func() { env.srv.Close(); m.Close(); st.Close() })
	return env
}

func integrationServer(t *testing.T, settingsPath, listenAddr string) *httptest.Server {
	return newIntegration(t, settingsPath, listenAddr, true).srv
}

// legacySettings önceki kurulumun yazdığı biçimde dokuz AgentShell girdisi olan, kullanıcının diğer ayarlarını da taşıyan
// bir settings.json üretir (kurulum artık eklentiyle yapıldığından bu içerik testlerde elle kurulur).
func legacySettings(url, extra string) string {
	var events []string
	for _, event := range agents.HookEvents {
		events = append(events, fmt.Sprintf(`    %q: [{"hooks": [{"type": "http", "url": %q, "timeout": 2}]}]`, event, url))
	}
	return "{\n" + extra + "  \"hooks\": {\n" + strings.Join(events, ",\n") + "\n  }\n}\n"
}

func TestClaudeCodeIntegrationRemovesOldHooksAfterAShownDiff(t *testing.T) {
	const hookURL = "http://127.0.0.1:4242/api/agent-events/claude-code"
	env := newIntegration(t, "@home", "0.0.0.0:4242", true)
	settings := env.settings
	original := legacySettings(hookURL, "  \"theme\": \"dark\",\n")
	if err := os.WriteFile(settings, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	srv := env.srv
	base := srv.URL + "/api/integrations/claude-code"
	client := srv.Client()

	var status struct {
		Plugin       claudeplugin.PluginStatus `json:"plugin"`
		SettingsPath string                    `json:"settings_path"`
		HookURL      string                    `json:"hook_url"`
		Stats        map[string]any            `json:"stats"`
	}
	if code := request(t, client, "GET", base, nil, &status); code != 200 || !status.Plugin.OldHooks || status.SettingsPath != settings || status.Stats == nil {
		t.Fatalf("durum: %d %+v", code, status)
	}
	if _, has := status.Stats["last_event_at"]; has {
		t.Fatalf("ilk olaydan önce last_event_at olmamalı: %v", status.Stats)
	}
	if status.HookURL != hookURL {
		t.Fatalf("0.0.0.0 için 127.0.0.1 beklenirdi: %s", status.HookURL)
	}

	type preview struct {
		Before      string `json:"before"`
		After       string `json:"after"`
		AfterSHA256 string `json:"after_sha256"`
	}
	var diff preview
	// Gövdesiz ve dry_run vermeyen istek de kuru çalıştırmadır: yanlışlıkla yazılmaz.
	if code := request(t, client, "POST", base+"/remove-old-hooks", map[string]any{}, &diff); code != 200 || !strings.Contains(diff.Before, "agent-events/claude-code") || strings.Contains(diff.After, "agent-events/claude-code") || len(diff.AfterSHA256) != 64 {
		t.Fatalf("dry run: %d %+v", code, diff)
	}
	if got, _ := os.ReadFile(settings); string(got) != original {
		t.Fatal("dry run dosyayı değiştirdi")
	}
	var applied struct{ Backup string }
	if code := request(t, client, "POST", base+"/remove-old-hooks", map[string]any{"dry_run": false}, nil); code != http.StatusBadRequest {
		t.Fatalf("özetsiz uygulama 400 olmalı: %d", code)
	}
	if code := request(t, client, "POST", base+"/remove-old-hooks", map[string]any{"dry_run": false, "expected_sha256": diff.AfterSHA256}, &applied); code != 200 || applied.Backup == "" {
		t.Fatalf("uygula: %d %+v", code, applied)
	}
	if got, _ := os.ReadFile(applied.Backup); string(got) != original {
		t.Fatal("yedek özgün içerik değil")
	}
	written, _ := os.ReadFile(settings)
	if strings.Contains(string(written), "agent-events/claude-code") || !strings.Contains(string(written), `"theme": "dark"`) {
		t.Fatalf("yazılan içerik:\n%s", written)
	}
	request(t, client, "GET", base, nil, &status)
	if status.Plugin.OldHooks {
		t.Fatalf("kaldırmadan sonra eski kanca kalmamalı: %+v", status.Plugin)
	}
}

func TestClaudeCodeIntegrationErrors(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(bad, []byte("{bozuk"), 0o600); err != nil {
		t.Fatal(err)
	}
	srv := integrationServer(t, bad, "127.0.0.1:4242")
	base := srv.URL + "/api/integrations/claude-code"
	if code := request(t, srv.Client(), "POST", base+"/remove-old-hooks", map[string]any{"dry_run": false, "expected_sha256": "x"}, nil); code != http.StatusUnprocessableEntity {
		t.Errorf("bozuk ayar dosyası: %d", code)
	}
	if got, _ := os.ReadFile(bad); string(got) != "{bozuk" {
		t.Error("bozuk dosya değişti")
	}
	// Eklenti durumu bozuk ayar dosyasına dayanıklıdır: hata vermez, girdi yok sayılır.
	var status struct {
		Plugin claudeplugin.PluginStatus `json:"plugin"`
	}
	if code := request(t, srv.Client(), "GET", base, nil, &status); code != 200 || status.Plugin.Enabled != claudeplugin.EnabledMissing || status.Plugin.OldHooks {
		t.Errorf("durum, bozuk dosya: %d %+v", code, status.Plugin)
	}
	if code := request(t, srv.Client(), "GET", srv.URL+"/api/integrations/other", nil, nil); code != 404 {
		t.Errorf("bilinmeyen entegrasyon: %d", code)
	}
	for _, path := range []string{"/remove-old-hooks", "/install", "/uninstall"} {
		if code := request(t, srv.Client(), "GET", base+path, nil, nil); code != http.StatusMethodNotAllowed {
			t.Errorf("GET %s: %d", path, code)
		}
	}
	if code := request(t, srv.Client(), "POST", base+"/repair", map[string]any{"enabled": true}, nil); code != http.StatusMethodNotAllowed {
		t.Errorf("POST repair: %d", code)
	}
	if code := request(t, srv.Client(), "GET", base+"/nope", nil, nil); code != 404 {
		t.Errorf("bilinmeyen alt yol: %d", code)
	}
	// Eklenti servisi bağlı değilse uçlar 503 döner.
	unset := newIntegration(t, bad, "127.0.0.1:4242", false)
	if code := request(t, unset.srv.Client(), "GET", unset.srv.URL+"/api/integrations/claude-code", nil, nil); code != http.StatusServiceUnavailable {
		t.Errorf("eklenti servisi tanımsız: %d", code)
	}
	// Ayar yolu tanımsızsa yalnız eski kanca kaldırma çalışmaz.
	noPath := newIntegration(t, "", "127.0.0.1:4242", true)
	if code := request(t, noPath.srv.Client(), "POST", noPath.srv.URL+"/api/integrations/claude-code/remove-old-hooks", map[string]any{}, nil); code != http.StatusServiceUnavailable {
		t.Errorf("ayar yolu tanımsız: %d", code)
	}
	if code := request(t, noPath.srv.Client(), "GET", noPath.srv.URL+"/api/integrations/claude-code", nil, nil); code != 200 {
		t.Errorf("durum ayar yolu olmadan da okunmalı: %d", code)
	}
}

func TestClaudeCodeIntegrationStatusShape(t *testing.T) {
	settings := filepath.Join(t.TempDir(), "settings.json")
	env := newIntegration(t, settings, "0.0.0.0:4242", true)
	base := env.srv.URL + "/api/integrations/claude-code"
	var got struct {
		Plugin claudeplugin.PluginStatus `json:"plugin"`
		Repair struct {
			Enabled bool                        `json:"enabled"`
			Recent  []claudeplugin.RepairResult `json:"recent"`
		} `json:"repair"`
		Stats   map[string]any `json:"stats"`
		HookURL string         `json:"hook_url"`
	}
	if code := request(t, env.srv.Client(), "GET", base, nil, &got); code != 200 {
		t.Fatalf("durum: %d", code)
	}
	if !got.Plugin.CLIFound || got.Plugin.CLIVersion != "2.1.227 (Claude Code)" || got.Plugin.Installed || got.Plugin.Enabled != "missing" || got.Plugin.OldHooks {
		t.Fatalf("plugin = %+v", got.Plugin)
	}
	if got.Repair.Enabled || got.Repair.Recent == nil || len(got.Repair.Recent) != 0 {
		t.Fatalf("repair = %+v (recent boş dizi olmalı, null değil)", got.Repair)
	}
	if got.HookURL != "http://127.0.0.1:4242/api/agent-events/claude-code" || got.Stats["tracked"] == nil {
		t.Fatalf("hook_url=%q stats=%v", got.HookURL, got.Stats)
	}
	if _, has := got.Stats["last_event_at"]; has {
		t.Fatalf("ilk olaydan önce last_event_at olmamalı: %v", got.Stats)
	}
}

func TestClaudeCodeInstallAndUninstallListTheActionsAndRunThemOnlyAfterConfirm(t *testing.T) {
	settings := filepath.Join(t.TempDir(), "settings.json")
	env := newIntegration(t, settings, "127.0.0.1:4242", true)
	base := env.srv.URL + "/api/integrations/claude-code"
	client := env.srv.Client()
	dir := filepath.Join(env.home, ".agentshell", "claude-plugin")

	var preview struct {
		ConfirmRequired bool     `json:"confirm_required"`
		Actions         []string `json:"actions"`
	}
	// Onaysız istek (gövdesiz ya da confirm:false) yalnız yapılacakları listeler.
	for _, body := range []any{nil, map[string]any{}, map[string]any{"confirm": false}} {
		preview.Actions = nil
		if code := request(t, client, "POST", base+"/install", body, &preview); code != 200 || !preview.ConfirmRequired {
			t.Fatalf("önizleme: %d %+v", code, preview)
		}
	}
	wantActions := []string{"Eklenti klasörü yazılır: " + dir, "claude plugin marketplace add " + dir, "claude plugin install agentshell@agentshell-local --scope user"}
	if !reflect.DeepEqual(preview.Actions, wantActions) {
		t.Fatalf("actions = %v", preview.Actions)
	}
	if len(env.cli.lines()) != 0 {
		t.Fatalf("onaydan önce komut çalıştı: %v", env.cli.lines())
	}
	if _, err := os.Stat(filepath.Join(dir, "agentshell")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("onaydan önce eklenti klasörü yazıldı")
	}

	var done struct {
		OK      bool     `json:"ok"`
		Actions []string `json:"actions"`
	}
	if code := request(t, client, "POST", base+"/install", map[string]any{"confirm": true}, &done); code != 200 || !done.OK || !reflect.DeepEqual(done.Actions, wantActions) {
		t.Fatalf("kurulum: %d %+v", code, done)
	}
	if !reflect.DeepEqual(env.cli.lines(), []string{"plugin marketplace add " + dir, "plugin install agentshell@agentshell-local --scope user"}) {
		t.Fatalf("calls = %v", env.cli.lines())
	}
	if _, err := os.Stat(filepath.Join(dir, "agentshell", "hooks", "hooks.json")); err != nil {
		t.Fatalf("eklenti klasörü yazılmalıydı: %v", err)
	}
	if _, err := os.Stat(settings); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("kurulum settings.json yazdı")
	}

	preview.Actions = nil
	if code := request(t, client, "POST", base+"/uninstall", nil, &preview); code != 200 || !preview.ConfirmRequired ||
		!reflect.DeepEqual(preview.Actions, []string{"claude plugin uninstall agentshell@agentshell-local --scope user", "claude plugin marketplace remove agentshell-local"}) {
		t.Fatalf("kaldırma önizlemesi: %+v", preview)
	}
	before := len(env.cli.lines())
	if code := request(t, client, "POST", base+"/uninstall", map[string]any{"confirm": true}, &done); code != 200 || !done.OK {
		t.Fatalf("kaldırma: %d %+v", code, done)
	}
	if got := env.cli.lines()[before:]; !reflect.DeepEqual(got, []string{"plugin uninstall agentshell@agentshell-local --scope user", "plugin marketplace remove agentshell-local"}) {
		t.Fatalf("kaldırma komutları = %v", got)
	}
}

func TestClaudeCodeInstallFailureReturns502WithTheCLIOutput(t *testing.T) {
	env := newIntegration(t, filepath.Join(t.TempDir(), "settings.json"), "127.0.0.1:4242", true)
	env.cli.failOn = "plugin install"
	var failure struct {
		Error string `json:"error"`
	}
	if code := request(t, env.srv.Client(), "POST", env.srv.URL+"/api/integrations/claude-code/install", map[string]any{"confirm": true}, &failure); code != http.StatusBadGateway || !strings.Contains(failure.Error, "komut çıktısı") {
		t.Fatalf("%d %q", code, failure.Error)
	}
}

func TestClaudeCodeRepairToggleIsPersistedAndShownWithRecentResults(t *testing.T) {
	env := newIntegration(t, filepath.Join(t.TempDir(), "settings.json"), "127.0.0.1:4242", true)
	base := env.srv.URL + "/api/integrations/claude-code"
	client := env.srv.Client()
	var state struct {
		Enabled bool                        `json:"enabled"`
		Recent  []claudeplugin.RepairResult `json:"recent"`
	}
	if code := request(t, client, "PUT", base+"/repair", map[string]any{"enabled": true}, &state); code != 200 || !state.Enabled {
		t.Fatalf("aç: %d %+v", code, state)
	}
	if !env.m.Store().ClaudePluginRepair(context.Background()) {
		t.Fatal("ayar kalıcı yazılmadı")
	}
	// Onarım döngüsü açıkken bir onarım yapar ve sonuç GET'te görünür.
	home := env.home
	if err := os.MkdirAll(filepath.Join(home, ".claude", "plugins"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".claude", "plugins", "installed_plugins.json"), []byte(`{"plugins": {"agentshell@agentshell-local": [{"scope": "user", "version": "0.2.0"}]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".claude", "settings.json"), []byte(`{"theme": "dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	env.repair.Tick(context.Background(), time.Now())
	env.repair.Tick(context.Background(), time.Now().Add(3*time.Second))
	var got struct {
		Repair struct {
			Enabled bool                        `json:"enabled"`
			Recent  []claudeplugin.RepairResult `json:"recent"`
		} `json:"repair"`
	}
	request(t, client, "GET", base, nil, &got)
	if !got.Repair.Enabled || len(got.Repair.Recent) != 1 || !got.Repair.Recent[0].OK {
		t.Fatalf("repair = %+v", got.Repair)
	}
	if code := request(t, client, "PUT", base+"/repair", map[string]any{"enabled": false}, &state); code != 200 || state.Enabled || env.m.Store().ClaudePluginRepair(context.Background()) {
		t.Fatalf("kapat: %d %+v", code, state)
	}
	if code := request(t, client, "PUT", base+"/repair", map[string]any{"enabled": "evet"}, nil); code != http.StatusBadRequest {
		t.Fatalf("geçersiz gövde: %d", code)
	}
}

func TestClaudeHookURL(t *testing.T) {
	cases := map[string]string{
		"127.0.0.1:4242": "http://127.0.0.1:4242/api/agent-events/claude-code",
		"0.0.0.0:4242":   "http://127.0.0.1:4242/api/agent-events/claude-code",
		":4242":          "http://127.0.0.1:4242/api/agent-events/claude-code",
		"[::]:4242":      "http://127.0.0.1:4242/api/agent-events/claude-code",
		"localhost:9000": "http://localhost:9000/api/agent-events/claude-code",
	}
	for addr, want := range cases {
		if got, err := claudeHookURL(addr); err != nil || got != want {
			t.Errorf("%q: %q %v", addr, got, err)
		}
	}
	for _, bad := range []string{"", "no-port"} {
		if _, err := claudeHookURL(bad); err == nil {
			t.Errorf("%q kabul edildi", bad)
		}
	}
}

func TestAgentEventEndpointToleratesWrongTypes(t *testing.T) {
	srv, m := testServer(t)
	trackOverHTTP(t, srv.URL, "s1")
	url := srv.URL + "/api/agent-events/claude-code"
	bodies := []string{
		`{"session_id":"s1","hook_event_name":"PostToolUse","cwd":"/p","tool_name":"Read","tool_input":{"file_path":"/a/b"},"duration_ms":12.7}`,
		`{"session_id":"s1","hook_event_name":"PostToolUseFailure","cwd":"/p","tool_name":"Bash","tool_input":{"command":"false"},"error":{"code":1},"source":5,"model":["x"]}`,
		`{"session_id":"s1","hook_event_name":"Notification","message":{"a":1},"notification_type":3}`,
	}
	for _, body := range bodies {
		if status := postRaw(t, url, body); status != http.StatusNoContent {
			t.Fatalf("%s -> %d", body, status)
		}
	}
	var events []domain.AgentEvent
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && len(events) < 2 {
		events, _, _ = m.Store().AgentEvents(context.Background(), "s1", "", 10)
		time.Sleep(20 * time.Millisecond)
	}
	if len(events) != 2 {
		t.Fatalf("%d olay yazıldı, beklenen 2 (Notification satır yazmaz)", len(events))
	}
	var read, failed domain.AgentEvent
	for _, e := range events {
		if e.ToolName == "Read" {
			read = e
		} else {
			failed = e
		}
	}
	if read.DurationMS != 12 || failed.ToolName != "Bash" || failed.OK {
		t.Fatalf("read=%+v failed=%+v", read, failed)
	}
	// Zorunlu alan yanlış türdeyse 400 (olay tanımlanamaz).
	if status := postRaw(t, url, `{"session_id":7,"hook_event_name":"Stop"}`); status != http.StatusBadRequest {
		t.Errorf("sayısal session_id: %d", status)
	}
}

func TestIntegrationPreviewMasksSecretsButTheWrittenFileStaysRaw(t *testing.T) {
	settings := filepath.Join(t.TempDir(), "settings.json")
	extra := "  \"env\": {\"API_TOKEN\": \"sk-live-abc\"},\n  \"mcpServers\": {\"x\": {\"env\": {\"K\": \"mcp-secret\"}, \"headers\": {\"Authorization\": \"Bearer zzz\"}}},\n  \"theme\": \"dark\",\n"
	if err := os.WriteFile(settings, []byte(legacySettings("http://127.0.0.1:4242/api/agent-events/claude-code", extra)), 0o600); err != nil {
		t.Fatal(err)
	}
	srv := integrationServer(t, settings, "127.0.0.1:4242")
	base := srv.URL + "/api/integrations/claude-code"
	var diff struct {
		Before      string `json:"before"`
		After       string `json:"after"`
		AfterSHA256 string `json:"after_sha256"`
	}
	if code := request(t, srv.Client(), "POST", base+"/remove-old-hooks", map[string]any{"dry_run": true}, &diff); code != 200 {
		t.Fatalf("önizleme: %d", code)
	}
	for _, leaked := range []string{"sk-live-abc", "mcp-secret", "Bearer zzz"} {
		if strings.Contains(diff.Before, leaked) || strings.Contains(diff.After, leaked) {
			t.Errorf("%q önizlemeye sızdı", leaked)
		}
	}
	if !strings.Contains(diff.Before, `"theme": "dark"`) || !strings.Contains(diff.Before, `"***"`) {
		t.Errorf("gizli olmayan alan korunmalı, gizli olan *** olmalı:\n%s", diff.Before)
	}
	// Dosyaya yazılan içerik ham kalır: önizleme maskeli olsa da özet ham içeriğe aittir.
	if code := request(t, srv.Client(), "POST", base+"/remove-old-hooks", map[string]any{"dry_run": false, "expected_sha256": diff.AfterSHA256}, nil); code != 200 {
		t.Fatalf("uygula: %d", code)
	}
	written, _ := os.ReadFile(settings)
	if !strings.Contains(string(written), "sk-live-abc") || !strings.Contains(string(written), "mcp-secret") || !strings.Contains(string(written), "Bearer zzz") || strings.Contains(string(written), "agent-events/claude-code") {
		t.Fatalf("yazılan dosya ham kalmalı ve girdiler gitmeli:\n%s", written)
	}
}

func TestIntegrationApplyRefusesWhenTheFileChangedAfterThePreview(t *testing.T) {
	settings := filepath.Join(t.TempDir(), "settings.json")
	const hookURL = "http://127.0.0.1:4242/api/agent-events/claude-code"
	if err := os.WriteFile(settings, []byte(legacySettings(hookURL, "  \"theme\": \"dark\",\n")), 0o600); err != nil {
		t.Fatal(err)
	}
	srv := integrationServer(t, settings, "127.0.0.1:4242")
	base := srv.URL + "/api/integrations/claude-code"
	var diff struct {
		AfterSHA256 string `json:"after_sha256"`
	}
	request(t, srv.Client(), "POST", base+"/remove-old-hooks", map[string]any{"dry_run": true}, &diff)
	changed := legacySettings(hookURL, "  \"theme\": \"light\",\n")
	if err := os.WriteFile(settings, []byte(changed), 0o600); err != nil {
		t.Fatal(err)
	}
	var failure struct {
		Error string `json:"error"`
	}
	code := request(t, srv.Client(), "POST", base+"/remove-old-hooks", map[string]any{"dry_run": false, "expected_sha256": diff.AfterSHA256}, &failure)
	if code != http.StatusConflict || !strings.Contains(failure.Error, "önizleme") {
		t.Fatalf("409 ve Türkçe hata beklenirdi: %d %q", code, failure.Error)
	}
	if got, _ := os.ReadFile(settings); string(got) != changed {
		t.Fatal("reddedilen uygulama dosyayı değiştirdi")
	}
	entries, _ := os.ReadDir(filepath.Dir(settings))
	if len(entries) != 1 {
		t.Fatalf("yedek ya da geçici dosya kaldı: %v", entries)
	}
}

func TestAgentScreenshotResolvesRelativeNamesAgainstTheSessionCwd(t *testing.T) {
	srv, m := testServer(t)
	ctx := context.Background()
	dir := t.TempDir()
	png := append([]byte("\x89PNG\r\n\x1a\n"), []byte("relative body")...)
	if err := os.WriteFile(filepath.Join(dir, "shot.png"), png, 0o600); err != nil {
		t.Fatal(err)
	}
	seedAgent(t, m, domain.AgentSession{ID: "withcwd", Cwd: dir})
	seedAgent(t, m, domain.AgentSession{ID: "nocwd"})
	at := time.Now().UTC()
	events := []domain.AgentEvent{
		{ID: "rel", SessionID: "withcwd", At: at, Kind: domain.EventKindBrowserTest, Refs: map[string]any{"screenshot": "shot.png"}},
		{ID: "relmissing", SessionID: "withcwd", At: at, Kind: domain.EventKindBrowserTest, Refs: map[string]any{"screenshot": "absent.png"}},
		{ID: "rel", SessionID: "nocwd", At: at, Kind: domain.EventKindBrowserTest, Refs: map[string]any{"screenshot": "shot.png"}},
	}
	if err := m.Store().InsertAgentEvents(ctx, events[:2]); err != nil {
		t.Fatal(err)
	}
	// Aynı olay kimliği başka oturumda ayrı eklenemez (birincil anahtar); cwd'siz oturum için ayrı kimlik kullanılır.
	events[2].ID = "relnocwd"
	if err := m.Store().InsertAgentEvents(ctx, events[2:]); err != nil {
		t.Fatal(err)
	}
	get := func(path string) (*http.Response, []byte) {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp, body
	}
	if resp, body := get("/api/agents/withcwd/events/rel/screenshot"); resp.StatusCode != 200 || !bytes.Equal(body, png) {
		t.Fatalf("göreli ad cwd'ye göre çözülmeli: %d", resp.StatusCode)
	}
	if resp, _ := get("/api/agents/withcwd/events/relmissing/screenshot"); resp.StatusCode != 404 {
		t.Errorf("olmayan dosya: %d", resp.StatusCode)
	}
	if resp, _ := get("/api/agents/nocwd/events/relnocwd/screenshot"); resp.StatusCode != 404 {
		t.Errorf("cwd'siz oturumda göreli ad: %d", resp.StatusCode)
	}
}

func TestAgentScreenshotDoesNotOpenNonRegularFiles(t *testing.T) {
	srv, m := testServer(t)
	dir := t.TempDir()
	fifo := filepath.Join(dir, "pipe.png")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skip("mkfifo yok")
	}
	seedAgent(t, m, domain.AgentSession{ID: "s1"})
	if err := m.Store().InsertAgentEvents(context.Background(), []domain.AgentEvent{{ID: "fifo", SessionID: "s1", At: time.Now().UTC(), Kind: domain.EventKindBrowserTest, Refs: map[string]any{"screenshot": fifo}}}); err != nil {
		t.Fatal(err)
	}
	done := make(chan int, 1)
	go func() {
		resp, err := http.Get(srv.URL + "/api/agents/s1/events/fifo/screenshot")
		if err != nil {
			done <- -1
			return
		}
		resp.Body.Close()
		done <- resp.StatusCode
	}()
	select {
	case code := <-done:
		if code != 404 {
			t.Fatalf("FIFO için 404 beklenirdi: %d", code)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("FIFO açılırken istek takıldı")
	}
}

func postFixture(t *testing.T, url, name string) (int, string, string) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "agents", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.Post(url+"/api/agent-events/claude-code", "application/json", bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header.Get("Content-Type"), string(body)
}

func TestTrackResponseBody(t *testing.T) {
	srv, _ := testServer(t)
	// Gerçek (redakte) takip istemi: 200 ve Claude Code'un additionalContext olarak okuyacağı JSON.
	status, contentType, body := postFixture(t, srv.URL, "user_prompt_submit_track.json")
	if status != http.StatusOK || !strings.HasPrefix(contentType, "application/json") {
		t.Fatalf("status %d type %q body %q", status, contentType, body)
	}
	var reply struct {
		Output struct {
			EventName string `json:"hookEventName"`
			Context   string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal([]byte(body), &reply); err != nil {
		t.Fatalf("gövde JSON değil: %v: %s", err, body)
	}
	if reply.Output.EventName != "UserPromptSubmit" || reply.Output.Context != "AgentShell: bu sohbet takibe alındı · 47aaa202" {
		t.Fatalf("reply = %+v", reply)
	}
	// Diğer her olay 204 ve boş gövde döner: izlenen sohbetin SessionStart'ı da, izlenmeyen sohbetinki de.
	if status, _, body = postFixture(t, srv.URL, "session_start_startup.json"); status != http.StatusNoContent || body != "" {
		t.Fatalf("takipteki oturumun SessionStart'ı: %d %q", status, body)
	}
	if status, _, body = postFixture(t, srv.URL, "session_start_resume.json"); status != http.StatusNoContent || body != "" {
		t.Fatalf("takipsiz oturumun SessionStart'ı: %d %q", status, body)
	}
	normal := `{"session_id":"47aaa202-1601-444a-9538-af31a9bdd5da","hook_event_name":"UserPromptSubmit","prompt":"merhaba"}`
	if status = postRaw(t, srv.URL+"/api/agent-events/claude-code", normal); status != http.StatusNoContent {
		t.Fatalf("normal istem: %d", status)
	}
	untrack := `{"session_id":"47aaa202-1601-444a-9538-af31a9bdd5da","hook_event_name":"UserPromptSubmit","prompt":"/agentshell:untrack"}`
	resp, err := http.Post(srv.URL+"/api/agent-events/claude-code", "application/json", strings.NewReader(untrack))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(raw), "takipten çıkarıldı · 47aaa202") {
		t.Fatalf("untrack: %d %s", resp.StatusCode, raw)
	}
}

func TestAgentTrackEndpoints(t *testing.T) {
	srv, m := testServer(t)
	seedAgent(t, m, domain.AgentSession{ID: "k1"})
	var view struct {
		domain.AgentSession
		EffectiveState string `json:"effective_state"`
	}
	if code := request(t, srv.Client(), "POST", srv.URL+"/api/agents/k1/untrack", nil, &view); code != 200 || view.Tracked || view.UntrackedAt == nil {
		t.Fatalf("untrack: %d %+v", code, view.AgentSession)
	}
	// Takipten çıkarılan oturumun olayı alınmaz.
	if status := postRaw(t, srv.URL+"/api/agent-events/claude-code", `{"session_id":"k1","hook_event_name":"PostToolUse","tool_name":"Read","tool_input":{"file_path":"/a"}}`); status != http.StatusNoContent {
		t.Fatalf("olay: %d", status)
	}
	time.Sleep(300 * time.Millisecond)
	if events, _, _ := m.Store().AgentEvents(context.Background(), "k1", "", 10); len(events) != 0 {
		t.Fatalf("takipsiz oturum olay yazdı: %+v", events)
	}
	if code := request(t, srv.Client(), "POST", srv.URL+"/api/agents/k1/track", nil, &view); code != 200 || !view.Tracked || view.TrackedAt == nil {
		t.Fatalf("track: %d %+v", code, view.AgentSession)
	}
	if code := request(t, srv.Client(), "POST", srv.URL+"/api/agents/ghost/track", nil, nil); code != 404 {
		t.Errorf("bilinmeyen oturum: %d", code)
	}
	if code := request(t, srv.Client(), "GET", srv.URL+"/api/agents/k1/track", nil, nil); code != http.StatusMethodNotAllowed {
		t.Errorf("GET: %d", code)
	}
}

func TestAgentsListHidesUntrackedRowsByDefault(t *testing.T) {
	srv, m := testServer(t)
	seedAgent(t, m, domain.AgentSession{ID: "kept"})
	seedAgent(t, m, domain.AgentSession{ID: "dropped"})
	if code := request(t, srv.Client(), "POST", srv.URL+"/api/agents/dropped/untrack", nil, nil); code != 200 {
		t.Fatalf("untrack: %d", code)
	}
	var list agentListResponse
	request(t, srv.Client(), "GET", srv.URL+"/api/agents", nil, &list)
	if len(list.Agents) != 1 || list.Agents[0].ID != "kept" {
		t.Fatalf("takipten çıkarılan satır listeden kaybolmalı: %+v", list.Agents)
	}
	list = agentListResponse{}
	request(t, srv.Client(), "GET", srv.URL+"/api/agents?include_untracked=true", nil, &list)
	if len(list.Agents) != 2 {
		t.Fatalf("include_untracked: %+v", list.Agents)
	}
	// Tekil okuma takipten çıkarılmış satırı yine de verir (geçmiş korunur).
	if code := request(t, srv.Client(), "GET", srv.URL+"/api/agents/dropped", nil, nil); code != 200 {
		t.Fatalf("tekil okuma: %d", code)
	}
}

func TestClaudeCodeEnableListsTheCommandAndRunsItOnlyAfterConfirm(t *testing.T) {
	env := newIntegration(t, filepath.Join(t.TempDir(), "settings.json"), "127.0.0.1:4242", true)
	base := env.srv.URL + "/api/integrations/claude-code/enable"
	client := env.srv.Client()
	want := []string{"claude plugin enable agentshell@agentshell-local --scope user"}
	var preview struct {
		ConfirmRequired bool     `json:"confirm_required"`
		Actions         []string `json:"actions"`
	}
	if code := request(t, client, "POST", base, nil, &preview); code != 200 || !preview.ConfirmRequired || !reflect.DeepEqual(preview.Actions, want) {
		t.Fatalf("önizleme: %d %+v", code, preview)
	}
	if len(env.cli.lines()) != 0 {
		t.Fatalf("onaydan önce komut çalıştı: %v", env.cli.lines())
	}
	var done struct {
		OK      bool     `json:"ok"`
		Actions []string `json:"actions"`
	}
	if code := request(t, client, "POST", base, map[string]any{"confirm": true}, &done); code != 200 || !done.OK || !reflect.DeepEqual(done.Actions, want) {
		t.Fatalf("etkinleştir: %d %+v", code, done)
	}
	if !reflect.DeepEqual(env.cli.lines(), []string{"plugin enable agentshell@agentshell-local --scope user"}) {
		t.Fatalf("calls = %v", env.cli.lines())
	}
	// Kurulum klasörü yazılmaz ve settings.json'a dokunulmaz.
	if _, err := os.Stat(filepath.Join(env.home, ".agentshell")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("etkinleştirme eklenti klasörü yazdı")
	}
	if code := request(t, client, "GET", base, nil, nil); code != http.StatusMethodNotAllowed {
		t.Errorf("GET: %d", code)
	}
	env.cli.failOn = "plugin enable"
	var failure struct {
		Error string `json:"error"`
	}
	if code := request(t, client, "POST", base, map[string]any{"confirm": true}, &failure); code != http.StatusBadGateway || !strings.Contains(failure.Error, "komut çıktısı") {
		t.Fatalf("hata: %d %q", code, failure.Error)
	}
}

func TestUntrackedEventsAreAnsweredAtTheGateWithoutDecodingTheBody(t *testing.T) {
	srv, m := testServer(t)
	url := srv.URL + "/api/agent-events/claude-code"
	huge := strings.Repeat("x", 5<<20)
	untracked := fmt.Sprintf(`{"session_id":"stranger","hook_event_name":"PostToolUse","tool_name":"Bash","tool_input":{"command":"ls"},"tool_response":{"stdout":%q}}`, huge)
	if status := postRaw(t, url, untracked); status != http.StatusNoContent {
		t.Fatalf("takipsiz olay: %d", status)
	}
	if stats := m.AgentStats(); stats.Ignored != 1 || stats.Received != 0 {
		t.Fatalf("stats = %+v", stats)
	}
	// Geçersiz gövde ve eksik alanlar kapıdan önce 400 alır (kapı yalnız geçerli kimlikli olayları süzer).
	for _, bad := range []string{`{bozuk`, `{"hook_event_name":"Stop"}`, `{"session_id":7,"hook_event_name":"Stop"}`, `[1]`} {
		if status := postRaw(t, url, bad); status != http.StatusBadRequest {
			t.Errorf("%s: %d", bad, status)
		}
	}
	// 16 MiB sınırı korunur.
	tooBig := `{"session_id":"stranger","hook_event_name":"Stop","pad":"` + strings.Repeat("x", 17<<20) + `"}`
	if status := postRaw(t, url, tooBig); status != http.StatusRequestEntityTooLarge {
		t.Errorf("17 MiB: %d", status)
	}
	// İzleme komutu ve takipteki oturum kapıdan geçer.
	trackOverHTTP(t, srv.URL, "stranger")
	if status := postRaw(t, url, untracked); status != http.StatusNoContent {
		t.Fatalf("takipteki oturum: %d", status)
	}
	eventually := time.Now().Add(5 * time.Second)
	for time.Now().Before(eventually) {
		if events, _, _ := m.Store().AgentEvents(context.Background(), "stranger", "", 5); len(events) == 1 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("takipteki oturumun olayı yazılmadı")
}

func TestInstallCanSetTheRepairToggleAndUninstallTurnsItOff(t *testing.T) {
	env := newIntegration(t, filepath.Join(t.TempDir(), "settings.json"), "127.0.0.1:4242", true)
	base := env.srv.URL + "/api/integrations/claude-code"
	client := env.srv.Client()
	ctx := context.Background()
	if env.m.Store().ClaudePluginRepair(ctx) {
		t.Fatal("varsayılan kapalı olmalı")
	}
	// Önizleme ayara dokunmaz.
	request(t, client, "POST", base+"/install", map[string]any{"repair": true}, nil)
	if env.m.Store().ClaudePluginRepair(ctx) {
		t.Fatal("onaysız istek ayarı yazdı")
	}
	var done struct {
		OK     bool `json:"ok"`
		Repair struct {
			Enabled bool `json:"enabled"`
		} `json:"repair"`
	}
	if code := request(t, client, "POST", base+"/install", map[string]any{"confirm": true, "repair": true}, &done); code != 200 || !done.OK || !done.Repair.Enabled || !env.m.Store().ClaudePluginRepair(ctx) {
		t.Fatalf("kurulum + onarım açık: %d %+v", code, done)
	}
	// repair verilmeyen kurulum mevcut ayara dokunmaz.
	if code := request(t, client, "POST", base+"/install", map[string]any{"confirm": true}, nil); code != 200 || !env.m.Store().ClaudePluginRepair(ctx) {
		t.Fatalf("repair verilmedi: %d", code)
	}
	// Başarısız kurulum ayarı değiştirmez.
	env.cli.failOn = "plugin"
	if code := request(t, client, "POST", base+"/install", map[string]any{"confirm": true, "repair": false}, nil); code != http.StatusBadGateway || !env.m.Store().ClaudePluginRepair(ctx) {
		t.Fatalf("başarısız kurulum ayarı değiştirdi: %d", code)
	}
	env.cli.failOn = ""
	if code := request(t, client, "POST", base+"/uninstall", map[string]any{"confirm": true}, nil); code != 200 || env.m.Store().ClaudePluginRepair(ctx) {
		t.Fatalf("kaldırma onarımı kapatmalı: %d", code)
	}
	// Başarısız kaldırma onarımı kapatmaz.
	if err := env.m.Store().SetClaudePluginRepair(ctx, true); err != nil {
		t.Fatal(err)
	}
	env.cli.failOn = "plugin uninstall"
	if code := request(t, client, "POST", base+"/uninstall", map[string]any{"confirm": true}, nil); code != http.StatusBadGateway || !env.m.Store().ClaudePluginRepair(ctx) {
		t.Fatalf("başarısız kaldırma: %d", code)
	}
}

func TestSlackCopyIsDeniedBeforeTheToolRuns(t *testing.T) {
	server, _ := testServer(t)
	trackOverHTTP(t, server.URL, "a")
	trackOverHTTP(t, server.URL, "b")
	send := func(session, event, extra string) (int, string) {
		t.Helper()
		body := fmt.Sprintf(`{"session_id":%q,"hook_event_name":%q,"cwd":"/p","tool_name":"mcp__claude_ai_Slack__slack_send_message","tool_use_id":"%s-1","tool_input":{"channel_id":"D1","message":"Yeni kart bilgilerini test ortamına girdik, denemeye hazır."}%s}`, session, event, session, extra)
		resp, err := http.Post(server.URL+"/api/agent-events/claude-code", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(raw)
	}
	if code, body := send("a", "PreToolUse", ""); code != http.StatusNoContent {
		t.Fatalf("%d %s", code, body)
	}
	send("a", "PostToolUse", `,"tool_response":"{\"message_link\":\"https://x.slack.com/archives/D1/p1\"}"`)
	if code, body := send("b", "PreToolUse", ""); code != http.StatusOK || !strings.Contains(body, `"permissionDecision":"deny"`) || !strings.Contains(body, "soru kartı") {
		t.Fatalf("%d %s", code, body)
	}
	_, raw := panelDo(t, server, http.MethodGet, "/api/lounge", nil, nil)
	if strings.Count(string(raw), `"block":{"earlier":"Yeni kart`) != 2 {
		t.Fatalf("panel durdurulan metni görmüyor: %s", raw)
	}
}
