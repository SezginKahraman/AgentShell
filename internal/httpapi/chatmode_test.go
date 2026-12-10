package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/chat"
	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/events"
	runtimepkg "github.com/agentshell/agentshell/internal/runtime"
	"github.com/agentshell/agentshell/internal/store"
)

// İzin kipi uçları: yalnız panel, bypass 400, canlı süreçte control_request, kalıcı yazım ve çizelge satırı (mesaj metni olmadan).
func TestChatModeEndpoint(t *testing.T) {
	srv, m, cwd := chatServer(t)
	status, body := panelDo(t, srv, http.MethodPost, "/api/chats", map[string]any{"cwd": cwd, "prompt": "merhaba"}, nil)
	if status != http.StatusCreated && status != http.StatusOK && status != http.StatusAccepted {
		t.Fatalf("başlat: %d %s", status, body)
	}
	var started struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(body, &started)
	path := "/api/chats/" + started.ID + "/mode"
	// Panel dışı istek 403; GET 405.
	for name, headers := range map[string]map[string]string{"cross origin": {"Origin": "https://evil.example.com"}, "mcp": {"Origin": srv.URL, "X-AgentShell-MCP-Client": "Claude Code"}, "no headers": {}} {
		if status, _ := panelDo(t, srv, http.MethodPost, path, map[string]string{"mode": "plan"}, headersOrEmpty(headers)); status != http.StatusForbidden {
			t.Errorf("%s: %d", name, status)
		}
	}
	if status, _ := panelDo(t, srv, http.MethodGet, path, nil, nil); status != http.StatusMethodNotAllowed {
		t.Errorf("GET: %d", status)
	}
	// bypass ve diğer tüm kipler 400, bilinmeyen alan 400, bilinmeyen oturum 404.
	for _, mode := range []string{"bypassPermissions", "manual", "", "dangerously-skip-permissions", "dontask"} {
		if status, out := panelDo(t, srv, http.MethodPost, path, map[string]string{"mode": mode}, nil); status != http.StatusBadRequest {
			t.Errorf("%q: %d %s", mode, status, out)
		}
	}
	if status, _ := panelDo(t, srv, http.MethodPost, path, map[string]any{"mode": "plan", "bypass": true}, nil); status != http.StatusBadRequest {
		t.Errorf("bilinmeyen alan: %d", status)
	}
	if status, _ := panelDo(t, srv, http.MethodPost, "/api/chats/00000000-0000-4000-8000-0000000000aa/mode", map[string]string{"mode": "plan"}, nil); status != http.StatusNotFound {
		t.Errorf("bilinmeyen oturum: %d", status)
	}
	session, _ := m.Store().AgentSession(context.Background(), started.ID)
	if session.PermissionMode != "" {
		t.Fatalf("reddedilenler kip yazmamalı: %q", session.PermissionMode)
	}
	// auto ve dontAsk kabul edilir (CLI 2.1.340'ta doğrulandı).
	for _, mode := range []string{"auto", "dontAsk"} {
		if status, out := panelDo(t, srv, http.MethodPost, path, map[string]string{"mode": mode}, nil); status != http.StatusOK || !strings.Contains(string(out), `"mode":"`+mode+`"`) {
			t.Errorf("%s: %d %s", mode, status, out)
		}
	}
	// Canlı süreç: kip değişir, kalıcı yazılır, durum ve çizelge satırı gelir.
	status, out := panelDo(t, srv, http.MethodPost, path, map[string]string{"mode": "acceptEdits"}, nil)
	if status != http.StatusOK || !strings.Contains(string(out), `"mode":"acceptEdits"`) {
		t.Fatalf("kip: %d %s", status, out)
	}
	session, _ = m.Store().AgentSession(context.Background(), started.ID)
	if session.PermissionMode != "acceptEdits" {
		t.Fatalf("kalıcı kip: %q", session.PermissionMode)
	}
	if status, out = panelDo(t, srv, http.MethodGet, "/api/chats/"+started.ID, nil, nil); status != http.StatusOK || !strings.Contains(string(out), `"mode":"acceptEdits"`) {
		t.Fatalf("durum: %d %s", status, out)
	}
	var rows []domain.AgentEvent
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		events, _, _ := m.Store().AgentEvents(context.Background(), started.ID, "", 50)
		rows = rows[:0]
		for _, e := range events {
			if e.Kind == domain.EventKindPermissionMode {
				rows = append(rows, e)
			}
		}
		if len(rows) >= 3 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(rows) != 3 || rows[0].Summary != "İzin modu: Düzenlemeleri kabul et" || rows[1].Summary != "İzin modu: Yalnız izinliler" || rows[2].Summary != "İzin modu: Otomatik" || len(rows[0].Refs) != 0 {
		t.Fatalf("çizelge satırı: %+v", rows)
	}
}

// Takipli ama süreci olmayan oturumda kip saklanır ve çizelge satırı yazılır.
func TestChatModeWithoutAProcessIsStored(t *testing.T) {
	srv, m, cwd := chatServer(t)
	id := "44444444-5555-4666-8777-888888888888"
	seedAgent(t, m, domain.AgentSession{ID: id, Client: "claude-code", Title: "VS Code", Cwd: cwd, State: domain.AgentYourTurn})
	if status, out := panelDo(t, srv, http.MethodPost, "/api/chats/"+id+"/mode", map[string]string{"mode": "plan"}, nil); status != http.StatusOK || !strings.Contains(string(out), `"mode":"plan"`) {
		t.Fatalf("%d %s", status, out)
	}
	session, _ := m.Store().AgentSession(context.Background(), id)
	if session.PermissionMode != "plan" {
		t.Fatalf("saklı kip: %q", session.PermissionMode)
	}
	list, _, _ := m.Store().AgentEvents(context.Background(), id, "", 10)
	if len(list) != 1 || list[0].Summary != "İzin modu: Plan" {
		t.Fatalf("satır: %+v", list)
	}
}

// ---- Klasörü aç ----

type execCall struct {
	name string
	args []string
}

type fakeExec struct {
	mu    sync.Mutex
	calls []execCall
	fail  error
}

func (f *fakeExec) run(_ context.Context, name string, args ...string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, execCall{name, args})
	return f.fail
}

func folderServer(t *testing.T, fake *fakeExec, codeOnPath bool, goos string) (*httptest.Server, *runtimepkg.Manager) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	m := runtimepkg.NewManager(st, events.New(), runtimepkg.Config{DataDir: dir, StopGrace: 100 * time.Millisecond, PollInterval: time.Hour})
	lookPath := func(name string) (string, error) {
		if name == "code" && codeOnPath {
			return "/usr/local/bin/code", nil
		}
		return "", errors.New("yok")
	}
	srv := httptest.NewServer(New(m, nil, WithFolderExec(fake.run, lookPath, goos)))
	t.Cleanup(func() { srv.Close(); m.Close(); st.Close() })
	return srv, m
}

func TestOpenFolderOnlyOpensRecordedDirectories(t *testing.T) {
	fake := &fakeExec{}
	srv, m := folderServer(t, fake, true, "darwin")
	root := t.TempDir()
	cwd, _ := filepath.EvalSymlinks(filepath.Join(root, "work"))
	_ = os.MkdirAll(filepath.Join(root, "work"), 0o755)
	cwd, _ = filepath.EvalSymlinks(filepath.Join(root, "work"))
	repo := filepath.Join(root, "repo")
	_ = os.MkdirAll(repo, 0o755)
	repoReal, _ := filepath.EvalSymlinks(repo)
	seedAgent(t, m, domain.AgentSession{ID: "s1", Client: "claude-code", Title: "x", Cwd: cwd}, repo)
	path := "/api/agents/s1/open-folder"
	called := func() []execCall {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		return append([]execCall(nil), fake.calls...)
	}

	// Panel dışı 403 ve hiçbir komut çalışmaz; bilinmeyen oturum 404; GET 405.
	if status, _ := panelDo(t, srv, http.MethodPost, path, map[string]string{"which": "cwd"}, headersOrEmpty(map[string]string{"Origin": "https://evil.example.com"})); status != http.StatusForbidden {
		t.Errorf("cross origin: %d", status)
	}
	if status, _ := panelDo(t, srv, http.MethodPost, "/api/agents/ghost/open-folder", map[string]string{"which": "cwd"}, nil); status != http.StatusNotFound {
		t.Errorf("bilinmeyen oturum: %d", status)
	}
	if status, _ := panelDo(t, srv, http.MethodGet, path, nil, nil); status != http.StatusMethodNotAllowed {
		t.Errorf("GET: %d", status)
	}
	// Yol alanı yok: istekte path ya da bilinmeyen alan 400.
	for name, body := range map[string]map[string]any{"path": {"which": "cwd", "path": "/etc"}, "which": {"which": "/etc"}, "with": {"with": "sh -c"}} {
		if status, _ := panelDo(t, srv, http.MethodPost, path, body, nil); status != http.StatusBadRequest {
			t.Errorf("%s: %d", name, status)
		}
	}
	if len(called()) != 0 {
		t.Fatalf("reddedilenler komut çalıştırmamalı: %v", called())
	}
	// cwd: darwin `open <çözülmüş klasör>` (kabuksuz, tek argüman).
	if status, out := panelDo(t, srv, http.MethodPost, path, map[string]string{"which": "cwd"}, nil); status != http.StatusOK {
		t.Fatalf("cwd: %d %s", status, out)
	}
	// repo kökü ve VS Code.
	if status, _ := panelDo(t, srv, http.MethodPost, path, map[string]string{"which": "repo"}, nil); status != http.StatusOK {
		t.Fatalf("repo: %d", status)
	}
	if status, _ := panelDo(t, srv, http.MethodPost, path, map[string]string{"which": "repo", "with": "code"}, nil); status != http.StatusOK {
		t.Fatalf("code: %d", status)
	}
	got := called()
	want := []execCall{{"open", []string{cwd}}, {"open", []string{repoReal}}, {"/usr/local/bin/code", []string{repoReal}}}
	if len(got) != 3 {
		t.Fatalf("çağrılar: %+v", got)
	}
	for i := range want {
		if got[i].name != want[i].name || len(got[i].args) != 1 || got[i].args[0] != want[i].args[0] {
			t.Errorf("çağrı %d: %+v, beklenen %+v", i, got[i], want[i])
		}
	}
}

func TestOpenFolderChecksTheRecordedPathAfterResolvingSymlinks(t *testing.T) {
	fake := &fakeExec{}
	srv, m := folderServer(t, fake, false, "linux")
	root := t.TempDir()
	real := filepath.Join(root, "real")
	_ = os.MkdirAll(real, 0o755)
	link := filepath.Join(root, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "file.txt")
	_ = os.WriteFile(file, []byte("x"), 0o644)
	seedAgent(t, m, domain.AgentSession{ID: "viaLink", Client: "claude-code", Title: "x", Cwd: link})
	seedAgent(t, m, domain.AgentSession{ID: "isFile", Client: "claude-code", Title: "x", Cwd: file})
	seedAgent(t, m, domain.AgentSession{ID: "gone", Client: "claude-code", Title: "x", Cwd: filepath.Join(root, "silinmis")})
	seedAgent(t, m, domain.AgentSession{ID: "empty", Client: "claude-code", Title: "x"})
	seedAgent(t, m, domain.AgentSession{ID: "relative", Client: "claude-code", Title: "x", Cwd: "göreli/yol"})
	realResolved, _ := filepath.EvalSymlinks(real)

	if status, _ := panelDo(t, srv, http.MethodPost, "/api/agents/viaLink/open-folder", map[string]string{}, nil); status != http.StatusOK {
		t.Fatalf("sembolik bağ: %d", status)
	}
	if len(fake.calls) != 1 || fake.calls[0].name != "xdg-open" || fake.calls[0].args[0] != realResolved {
		t.Fatalf("linux komutu çözülmüş yolu açmalı: %+v", fake.calls)
	}
	for id, want := range map[string]int{"isFile": http.StatusNotFound, "gone": http.StatusNotFound, "empty": http.StatusNotFound, "relative": http.StatusNotFound} {
		if status, out := panelDo(t, srv, http.MethodPost, "/api/agents/"+id+"/open-folder", map[string]string{}, nil); status != want {
			t.Errorf("%s: %d %s", id, status, out)
		}
	}
	// `code` PATH'te yoksa 400; komut başarısızsa 502.
	if status, _ := panelDo(t, srv, http.MethodPost, "/api/agents/viaLink/open-folder", map[string]string{"with": "code"}, nil); status != http.StatusBadRequest {
		t.Errorf("code yok: %d", status)
	}
	fake.fail = errors.New("boom")
	if status, _ := panelDo(t, srv, http.MethodPost, "/api/agents/viaLink/open-folder", map[string]string{}, nil); status != http.StatusBadGateway {
		t.Errorf("komut hatası: %d", status)
	}
	if len(fake.calls) != 2 {
		t.Errorf("başarısız doğrulamalar komut çalıştırmamalı: %+v", fake.calls)
	}
}

func TestChatCapabilitiesReportsTheLocalActions(t *testing.T) {
	for _, tc := range []struct {
		goos string
		code bool
		open bool
	}{{"darwin", true, true}, {"linux", false, true}, {"windows", true, false}} {
		srv, _ := folderServerWithChats(t, &fakeExec{}, tc.code, tc.goos)
		status, out := panelDo(t, srv, http.MethodGet, "/api/chats/capabilities", nil, nil)
		var got map[string]bool
		_ = json.Unmarshal(out, &got)
		if status != http.StatusOK || got["code"] != tc.code || got["open_folder"] != tc.open {
			t.Errorf("%s: %d %v", tc.goos, status, got)
		}
		if status, _ := panelDo(t, srv, http.MethodGet, "/api/chats/capabilities", nil, headersOrEmpty(map[string]string{"Origin": "https://evil.example.com"})); status != http.StatusForbidden {
			t.Errorf("%s dış istek: %d", tc.goos, status)
		}
	}
}

func folderServerWithChats(t *testing.T, fake *fakeExec, codeOnPath bool, goos string) (*httptest.Server, *runtimepkg.Manager) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	m := runtimepkg.NewManager(st, events.New(), runtimepkg.Config{DataDir: dir, StopGrace: 100 * time.Millisecond, PollInterval: time.Hour})
	lookPath := func(name string) (string, error) {
		if name == "code" && codeOnPath {
			return "/usr/local/bin/code", nil
		}
		return "", errors.New("yok")
	}
	runner := chat.NewRunner(chat.Config{Sessions: m, CLI: func(context.Context) (string, string, error) { return "", "", errors.New("yok") }})
	srv := httptest.NewServer(New(m, nil, WithChats(runner), WithFolderExec(fake.run, lookPath, goos)))
	t.Cleanup(func() { srv.Close(); runner.Close(); m.Close(); st.Close() })
	return srv, m
}

// macOS `open` bir uygulama paketini çalıştırır; paket içeren yol klasör olarak açılmaz.
func TestIsBundlePathRejectsAppBundles(t *testing.T) {
	for path, want := range map[string]bool{
		"/Users/x/projects":               false,
		"/Applications/Foo.app":           true,
		"/Applications/Foo.app/Contents":  true,
		"/Users/x/Lib.framework/Versions": true,
		"/Users/x/notes.application-data": false,
		"/Users/x/My.App":                 true,
	} {
		if got := isBundlePath(path); got != want {
			t.Errorf("%s: %v, beklenen %v", path, got, want)
		}
	}
}
