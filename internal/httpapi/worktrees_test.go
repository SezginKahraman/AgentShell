package httpapi

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

// worktreeRepo kullanıcının git ayarlarından yalıtılmış bir ana checkout ve feature/x dalında bir worktree kurar.
func worktreeRepo(t *testing.T) (main, linked string) {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	main, linked = filepath.Join(root, "main"), filepath.Join(root, "linked")
	git := func(args ...string) {
		t.Helper()
		args = append([]string{"-C", root, "-c", "user.name=test", "-c", "user.email=test@example.invalid"}, args...)
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	git("init", "-q", "-b", "master", main)
	git("-C", main, "commit", "-q", "--allow-empty", "-m", "init")
	git("-C", main, "worktree", "add", "-q", "-b", "feature/x", linked)
	return main, linked
}

// worktreeLauncher worktree bloklu bir launcher kaydeder ve kimliğini döner.
func worktreeLauncher(t *testing.T, srv string, client *http.Client, cwd string) (string, int) {
	t.Helper()
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	base := probe.Addr().(*net.TCPAddr).Port - 1000
	_ = probe.Close()
	var created map[string]any
	body := map[string]any{"name": "svc", "command": "sleep 30", "cwd": cwd, "kind": "service", "expected_ports": []any{map[string]any{"port": base}},
		"worktree": map[string]any{"ports": []any{map[string]any{"port": base, "env": "HTTP_PORT"}},
			"upstreams": []any{map[string]any{"command_id": "gw", "port": 2222, "env": "GATEWAY_ADDRESS", "format": "localhost:{port}"}}}}
	if status := request(t, client, http.MethodPost, srv+"/api/commands", body, &created); status != http.StatusCreated {
		t.Fatalf("create status=%d body=%v", status, created)
	}
	return created["id"].(string), base
}

func TestStartCommandFromWorktree(t *testing.T) {
	main, linked := worktreeRepo(t)
	srv, m := testServer(t)
	client := srv.Client()
	id, base := worktreeLauncher(t, srv.URL, client, main)
	start := srv.URL + "/api/commands/" + id + "/start"
	post := func(url string, body any) (int, map[string]any) {
		t.Helper()
		var out map[string]any
		status := request(t, client, http.MethodPost, url, body, &out)
		return status, out
	}
	refused := func(url string, body any, status int, want string) {
		t.Helper()
		got, out := post(url, body)
		message, _ := out["error"].(string)
		if got != status || !strings.Contains(message, want) {
			t.Fatalf("body=%v status=%d want=%d out=%v", body, got, status, out)
		}
	}
	noRuns := func() {
		t.Helper()
		if runs, err := m.Store().RunsForCommand(context.Background(), id, 10); err != nil || len(runs) != 0 {
			t.Fatalf("runs=%+v err=%v", runs, err)
		}
	}

	refused(start, map[string]any{"worktree": "linked"}, http.StatusBadRequest, "mutlak")
	refused(start, map[string]any{"worktree": ""}, http.StatusBadRequest, "mutlak")
	refused(start, map[string]any{"upstreams": map[string]string{"gw": "run_x"}}, http.StatusBadRequest, "upstreams")
	refused(start, map[string]any{"upstreams": map[string]string{}}, http.StatusBadRequest, "upstreams")
	refused(start, map[string]any{"worktree": linked, "grace_timeout_ms": 100}, http.StatusBadRequest, "grace_timeout_ms")
	refused(start, map[string]any{"worktree": linked, "wait_for": "later"}, http.StatusBadRequest, "wait_for")
	refused(srv.URL+"/api/commands/"+id+"/restart", map[string]any{"worktree": linked}, http.StatusBadRequest, "Run kimliğiyle")
	refused(srv.URL+"/api/commands/"+id+"/restart", map[string]any{"upstreams": map[string]string{}}, http.StatusBadRequest, "Run kimliğiyle")
	refused(start, map[string]any{"worktree": t.TempDir()}, http.StatusConflict, "git worktree değil")
	// Ret sebebi ErrNotFound sarsa da 409'dur.
	refused(start, map[string]any{"worktree": linked, "upstreams": map[string]string{"gw": "run_yok"}}, http.StatusConflict, "run_yok")
	refused(srv.URL+"/api/commands/yok/start", map[string]any{"worktree": linked}, http.StatusNotFound, "not found")
	noRuns()

	status, run := post(start, map[string]any{"worktree": linked})
	if status != http.StatusCreated {
		t.Fatalf("start status=%d body=%v", status, run)
	}
	tree := run["worktree"].(map[string]any)
	port := tree["ports"].([]any)[0].(map[string]any)
	upstream := tree["upstreams"].([]any)[0].(map[string]any)
	if tree["path"] != linked || tree["branch"] != "feature/x" || port["base"] != float64(base) || port["port"].(float64) <= float64(base) || upstream["shared"] != true || upstream["port"] != float64(2222) {
		t.Fatalf("worktree=%v", tree)
	}
	status, again := post(start, map[string]any{"worktree": linked, "wait_for": "exit"})
	existing, _ := again["run"].(map[string]any)
	if status != http.StatusConflict || existing == nil || existing["id"] != run["id"] || existing["worktree"] == nil || again["error"] != "command is already running" {
		t.Fatalf("second status=%d body=%v", status, again)
	}

	restart := srv.URL + "/api/runs/" + run["id"].(string) + "/restart"
	status, replacement := post(restart, map[string]any{})
	if status != http.StatusCreated || replacement["id"] == run["id"] || replacement["worktree"] == nil {
		t.Fatalf("restart status=%d body=%v", status, replacement)
	}
	if err := os.RemoveAll(linked); err != nil {
		t.Fatal(err)
	}
	refused(srv.URL+"/api/runs/"+replacement["id"].(string)+"/restart", map[string]any{}, http.StatusConflict, "worktree dizini açılamadı")
}

// Bekleme ve süre seçenekleri worktree başlatmada da ana başlatmadaki gibi uygulanır.
func TestStartCommandFromWorktreeHonoursRunOptions(t *testing.T) {
	main, linked := worktreeRepo(t)
	srv, m := testServer(t)
	client := srv.Client()
	id, _ := worktreeLauncher(t, srv.URL, client, main)
	var run map[string]any
	status := request(t, client, http.MethodPost, srv.URL+"/api/commands/"+id+"/start", map[string]any{"worktree": linked, "wait_for": "exit", "wait_timeout_ms": 5000, "run_timeout_ms": 100}, &run)
	if status != http.StatusCreated || run["status"] != "stopped" || run["stop_reason"] != "run timeout exceeded" {
		t.Fatalf("status=%d run=%v", status, run)
	}
	if active, err := m.Store().ActiveWorktreeRuns(context.Background(), id); err != nil || len(active) != 0 {
		t.Fatalf("active=%+v err=%v", active, err)
	}
}

func TestListWorktrees(t *testing.T) {
	main, linked := worktreeRepo(t)
	srv, m := testServer(t)
	client := srv.Client()
	id, _ := worktreeLauncher(t, srv.URL, client, main)
	list := func(commandID string) []map[string]any {
		t.Helper()
		var out []map[string]any
		if status := request(t, client, http.MethodGet, srv.URL+"/api/commands/"+url.PathEscape(commandID)+"/worktrees", nil, &out); status != http.StatusOK {
			t.Fatalf("status=%d", status)
		}
		return out
	}
	got := list(id)
	if len(got) != 2 || got[0]["path"] != main || got[0]["main"] != true || got[0]["branch"] != "master" || got[1]["path"] != linked || got[1]["main"] != false || got[1]["run"] != nil {
		t.Fatalf("list=%v", got)
	}
	var run map[string]any
	if status := request(t, client, http.MethodPost, srv.URL+"/api/commands/"+id+"/start", map[string]any{"worktree": linked}, &run); status != http.StatusCreated {
		t.Fatalf("start status=%d body=%v", status, run)
	}
	got = list(id)
	attached, _ := got[1]["run"].(map[string]any)
	if got[0]["run"] != nil || attached == nil || attached["id"] != run["id"] {
		t.Fatalf("list=%v", got)
	}
	// Başka launcher'ın çalışması bu listeye girmez; bloksuz launcher da worktree'leri listeler.
	var plain map[string]any
	if status := request(t, client, http.MethodPost, srv.URL+"/api/commands", map[string]any{"name": "plain", "command": "sleep 31", "cwd": main, "kind": "service"}, &plain); status != http.StatusCreated {
		t.Fatalf("create status=%d body=%v", status, plain)
	}
	if other := list(plain["id"].(string)); len(other) != 2 || other[1]["run"] != nil {
		t.Fatalf("plain list=%v", other)
	}
	var missing map[string]any
	if status := request(t, client, http.MethodGet, srv.URL+"/api/commands/yok/worktrees", nil, &missing); status != http.StatusNotFound {
		t.Fatalf("unknown status=%d body=%v", status, missing)
	}
	now := time.Now().UTC()
	outside := domain.CommandDefinition{ID: "outside", Name: "outside", Command: "true", Cwd: t.TempDir(), Kind: "service", ConcurrencyPolicy: "forbid", CreatedAt: now, UpdatedAt: now}
	if err := m.Store().SaveCommand(context.Background(), &outside); err != nil {
		t.Fatal(err)
	}
	var refused map[string]any
	if status := request(t, client, http.MethodGet, srv.URL+"/api/commands/outside/worktrees", nil, &refused); status != http.StatusConflict {
		t.Fatalf("outside status=%d body=%v", status, refused)
	}
}

// Parmak izi eşleşen kayıtta farklı bir worktree bloğu sessizce düşmez.
func TestSaveCommandRefusesDifferentWorktreeBlockOnExistingLauncher(t *testing.T) {
	srv, _ := testServer(t)
	client := srv.Client()
	body := func(block map[string]any) map[string]any {
		out := map[string]any{"name": "svc", "command": "sleep 30", "cwd": "/tmp", "kind": "service", "expected_ports": []any{map[string]any{"port": 8081}}}
		if block != nil {
			out["worktree"] = block
		}
		return out
	}
	block := map[string]any{"ports": []any{map[string]any{"port": 8081, "env": "HTTP_PORT"}}}
	save := func(payload map[string]any) (int, map[string]any) {
		t.Helper()
		var out map[string]any
		status := request(t, client, http.MethodPost, srv.URL+"/api/commands", payload, &out)
		return status, out
	}
	status, plain := save(body(nil))
	if status != http.StatusCreated {
		t.Fatalf("create status=%d body=%v", status, plain)
	}
	status, out := save(body(block))
	if message, _ := out["error"].(string); status != http.StatusConflict || !strings.Contains(message, "update_command") {
		t.Fatalf("block on plain launcher: status=%d body=%v", status, out)
	}
	var updated map[string]any
	if status = request(t, client, http.MethodPut, srv.URL+"/api/commands/"+plain["id"].(string), map[string]any{"worktree": block}, &updated); status != http.StatusOK {
		t.Fatalf("update status=%d body=%v", status, updated)
	}
	// Aynı blok (boş listeler yok sayılır) ya da blok verilmemesi bugünkü gibi var olan kaydı döner.
	same := map[string]any{"ports": block["ports"], "held_ports": []any{}, "separate": []any{}}
	for name, payload := range map[string]map[string]any{"aynı": body(same), "bloksuz": body(nil)} {
		if status, out = save(payload); status != http.StatusOK || out["id"] != plain["id"] || out["worktree"] == nil {
			t.Fatalf("%s: status=%d body=%v", name, status, out)
		}
	}
	different := map[string]any{"ports": []any{map[string]any{"port": 8081, "env": "OTHER_PORT"}}}
	if status, out = save(body(different)); status != http.StatusConflict {
		t.Fatalf("different block: status=%d body=%v", status, out)
	}
}

// Ana çalışmayı durduran uca worktree yazmak ana çalışmayı durdurmaz.
func TestStopCommandRefusesWorktreeInBody(t *testing.T) {
	srv, m := testServer(t)
	client := srv.Client()
	var created map[string]any
	if status := request(t, client, http.MethodPost, srv.URL+"/api/commands", map[string]any{"name": "svc", "command": "sleep 30", "cwd": t.TempDir(), "kind": "service"}, &created); status != http.StatusCreated {
		t.Fatalf("create status=%d body=%v", status, created)
	}
	id := created["id"].(string)
	stop := srv.URL + "/api/commands/" + id + "/stop"
	startMain := func() {
		t.Helper()
		var run map[string]any
		if status := request(t, client, http.MethodPost, srv.URL+"/api/commands/"+id+"/start", map[string]any{}, &run); status != http.StatusCreated {
			t.Fatalf("start status=%d body=%v", status, run)
		}
	}
	mainRuns := func() int {
		t.Helper()
		runs, err := m.Store().ActiveRunsForCommand(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		running := 0
		for _, r := range runs {
			if r.Status == domain.RunRunning {
				running++
			}
		}
		return running
	}
	startMain()
	for _, value := range []any{"/tmp/tree", true, "", nil} {
		var out map[string]any
		status := request(t, client, http.MethodPost, stop, map[string]any{"worktree": value}, &out)
		if message, _ := out["error"].(string); status != http.StatusBadRequest || !strings.Contains(message, "Run kimliğiyle") || mainRuns() != 1 {
			t.Fatalf("worktree=%v status=%d body=%v running=%d", value, status, out, mainRuns())
		}
	}
	// Gövdesiz istek ve worktree alanı hiç olmayan gövde bugünkü gibi durdurur.
	for name, body := range map[string]any{"gövdesiz": nil, "boş nesne": map[string]any{}, "başka alan": map[string]any{"other": 1}} {
		if mainRuns() == 0 {
			startMain()
		}
		var out []map[string]any
		var status int
		if body == nil {
			status = request(t, client, http.MethodPost, stop, nil, &out)
		} else {
			status = request(t, client, http.MethodPost, stop, body, &out)
		}
		if status != http.StatusCreated || mainRuns() != 0 {
			t.Fatalf("%s: status=%d running=%d out=%v", name, status, mainRuns(), out)
		}
		deadline := time.Now().Add(5 * time.Second)
		for {
			active, err := m.Store().ActiveRunsForCommand(context.Background(), id)
			if err != nil {
				t.Fatal(err)
			}
			if len(active) == 0 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: run did not stop", name)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
}

func TestWorktreeRunCannotBePromoted(t *testing.T) {
	srv, m := testServer(t)
	client := srv.Client()
	run, err := m.Start(context.Background(), domain.StartSpec{Command: "sleep 30", Cwd: t.TempDir(), Worktree: &domain.WorktreeRun{Path: "/tmp/worktree", Branch: "feature/x"}})
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	status := request(t, client, http.MethodPost, srv.URL+"/api/runs/"+run.ID+"/promote", map[string]any{}, &out)
	if message, _ := out["error"].(string); status != http.StatusConflict || !strings.Contains(message, "worktree çalışması") {
		t.Fatalf("status=%d body=%v", status, out)
	}
	if commands, err := m.Store().Commands(context.Background()); err != nil || len(commands) != 0 {
		t.Fatalf("commands=%+v err=%v", commands, err)
	}
}

// Derlemesi süren worktree çalışması varken ana başlatma uçları sebebiyle birlikte 409 döner.
func TestMainStartEndpointsAnswer409WhileWorktreeBuilds(t *testing.T) {
	main, linked := worktreeRepo(t)
	srv, _ := testServer(t)
	client := srv.Client()
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	held := probe.Addr().(*net.TCPAddr).Port
	base := held - 1000
	_ = probe.Close()
	var created map[string]any
	body := map[string]any{"name": "svc", "command": "sleep 30", "cwd": main, "kind": "service", "expected_ports": []any{map[string]any{"port": base}, map[string]any{"port": held}},
		"worktree": map[string]any{"ports": []any{map[string]any{"port": base, "env": "HTTP_PORT"}}, "held_ports": []any{held}}}
	if status := request(t, client, http.MethodPost, srv.URL+"/api/commands", body, &created); status != http.StatusCreated {
		t.Fatalf("create status=%d body=%v", status, created)
	}
	id := created["id"].(string)
	listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(held)))
	if err != nil {
		t.Fatal(err)
	}
	var tree map[string]any
	if status := request(t, client, http.MethodPost, srv.URL+"/api/commands/"+id+"/start", map[string]any{"worktree": linked}, &tree); status != http.StatusCreated {
		t.Fatalf("worktree status=%d body=%v", status, tree)
	}
	_ = listener.Close()
	var stack map[string]any
	if status := request(t, client, http.MethodPost, srv.URL+"/api/stacks", map[string]any{"name": "s", "command_ids": []any{id}}, &stack); status != http.StatusCreated {
		t.Fatalf("stack status=%d body=%v", status, stack)
	}
	for url, payload := range map[string]any{
		"/api/commands/" + id + "/start":                   map[string]any{},
		"/api/commands/" + id + "/restart":                 map[string]any{},
		"/api/stacks/" + stack["id"].(string) + "/start":   map[string]any{},
		"/api/stacks/" + stack["id"].(string) + "/restart": map[string]any{},
		"/api/runs": map[string]any{"command": "sleep 31", "cwd": main, "command_definition_id": id},
	} {
		var out map[string]any
		status := request(t, client, http.MethodPost, srv.URL+url, payload, &out)
		if message, _ := out["error"].(string); status != http.StatusConflict || !strings.Contains(message, "henüz hazır değil") {
			t.Fatalf("%s: status=%d body=%v", url, status, out)
		}
	}
}
