package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/dockerapi"
	"github.com/agentshell/agentshell/internal/dockerapi/dockertest"
	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/events"
	runtimepkg "github.com/agentshell/agentshell/internal/runtime"
	"github.com/agentshell/agentshell/internal/store"
)

const composeConfigFixture = `{"name":"hotel-docker","services":{
	"vault":{"image":"hashicorp/vault:1.15","ports":[{"published":"8200","target":8200}]},
	"redis-master":{"image":"redis:7"},
	"redis-slave1":{"image":"redis:7"},
	"rabbitmq":{"image":"rabbitmq:3","healthcheck":{"test":["CMD","true"]},"ports":[{"published":5672,"target":5672},{"published":"15672","target":15672}]}
}}`

type dockerAPI struct {
	srv     *httptest.Server
	m       *runtimepkg.Manager
	st      *store.Store
	fake    *dockertest.Server
	dir     string
	argvLog string
}

// newDockerAPI sahte Engine API ve sahte compose ikilisiyle bir sunucu kurar. İkili `config` çağrısına
// sabit projeyi basar, diğer çağrıların argv'sini kaydeder.
func newDockerAPI(t *testing.T) *dockerAPI {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "docker.db"))
	if err != nil {
		t.Fatal(err)
	}
	fake := dockertest.NewServer(t)
	api := &dockerAPI{st: st, fake: fake, dir: dir, argvLog: filepath.Join(dir, "argv.log")}
	if err = os.WriteFile(filepath.Join(dir, "config.json"), []byte(composeConfigFixture), 0o644); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\n" +
		"case \"$*\" in\n" +
		"  *\"config --format json\"*) cat '" + dir + "/config.json' ;;\n" +
		"  *) printf '%s\\n' \"$*\" >> '" + api.argvLog + "' ;;\n" +
		"esac\n"
	binary := filepath.Join(dir, "docker")
	if err = os.WriteFile(binary, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	api.m = runtimepkg.NewManager(st, events.New(), runtimepkg.Config{DataDir: dir, StopGrace: 100 * time.Millisecond, PollInterval: time.Hour, DockerSocket: fake.Socket(), DockerBinary: binary})
	api.srv = httptest.NewServer(New(api.m, nil))
	t.Cleanup(func() { api.srv.Close(); api.m.Close(); _ = st.Close() })
	return api
}

func (a *dockerAPI) call(t *testing.T, method, path string, body any, out any) int {
	t.Helper()
	return request(t, a.srv.Client(), method, a.srv.URL+path, body, out)
}

func (a *dockerAPI) saveLauncher(t *testing.T, name string, spec map[string]any) (int, map[string]any) {
	t.Helper()
	var out map[string]any
	status := a.call(t, http.MethodPost, "/api/commands", map[string]any{"name": name, "cwd": a.dir, "kind": "service", "driver": "docker", "docker": spec}, &out)
	return status, out
}

func (a *dockerAPI) argvLines() []string {
	raw, err := os.ReadFile(a.argvLog)
	if err != nil {
		return nil
	}
	return strings.Split(strings.TrimSpace(string(raw)), "\n")
}

func (a *dockerAPI) addContainer(id, name, project, service string, running bool) {
	var info dockerapi.ContainerInfo
	info.ID, info.Name = id, "/"+name
	info.Config.Labels = map[string]string{}
	if project != "" {
		info.Config.Labels[dockerapi.ComposeProjectLabel] = project
		info.Config.Labels[dockerapi.ComposeServiceLabel] = service
	}
	info.State.Running, info.State.Status = running, "exited"
	if running {
		info.State.Status = "running"
	}
	a.fake.AddContainer(info)
}

func waitUntil(t *testing.T, what string, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func errorOf(body map[string]any) string {
	text, _ := body["error"].(string)
	return text
}

func TestDockerLauncherSaveDerivesProjectAndSummary(t *testing.T) {
	api := newDockerAPI(t)
	status, saved := api.saveLauncher(t, "Vault", map[string]any{"compose_services": []string{"vault"}, "stop_policy": "keep"})
	if status != http.StatusCreated {
		t.Fatalf("status=%d body=%v", status, saved)
	}
	spec, _ := saved["docker"].(map[string]any)
	if saved["driver"] != "docker" || saved["command"] != "docker: vault" || saved["lifecycle_mode"] != "managed" || spec["compose_project"] != "hotel-docker" || spec["stop_policy"] != "keep" {
		t.Fatalf("saved = %v", saved)
	}
	// Kullanıcının yazdığı proje adı yok sayılır: türetilir.
	status, typed := api.saveLauncher(t, "Redis", map[string]any{"compose_project": "typed-by-user", "compose_services": []string{"redis-master", "redis-slave1"}})
	if status != http.StatusCreated || typed["command"] != "docker: redis-master, redis-slave1" {
		t.Fatalf("status=%d typed=%v", status, typed)
	}
	if spec, _ = typed["docker"].(map[string]any); spec["compose_project"] != "hotel-docker" || spec["stop_policy"] != "stop" {
		t.Fatalf("docker = %v", spec)
	}
	var stored map[string]any
	if got := api.call(t, http.MethodGet, "/api/commands/"+saved["id"].(string), nil, &stored); got != http.StatusOK || stored["driver"] != "docker" {
		t.Fatalf("stored = %v", stored)
	}
	plain := map[string]any{"name": "Web", "cwd": api.dir, "kind": "service", "driver": "docker", "docker": map[string]any{"containers": []string{"hotel-php", "nginx"}}}
	var web map[string]any
	if got := api.call(t, http.MethodPost, "/api/commands", plain, &web); got != http.StatusCreated || web["command"] != "docker: hotel-php, nginx" {
		t.Fatalf("plain containers: %d %v", got, web)
	}
	if spec, _ = web["docker"].(map[string]any); spec["compose_project"] != nil {
		t.Fatalf("plain containers have no compose project: %v", spec)
	}
}

func TestDockerLauncherRejections(t *testing.T) {
	api := newDockerAPI(t)
	cases := []struct {
		name string
		body map[string]any
		want string
	}{
		{"unknown service", map[string]any{"driver": "docker", "docker": map[string]any{"compose_services": []string{"vault", "nope"}}}, "nope"},
		{"stop command", map[string]any{"driver": "docker", "stop_command": "docker compose stop vault", "docker": map[string]any{"compose_services": []string{"vault"}}}, "stop_command and restart_command are not used by the docker driver"},
		{"restart command", map[string]any{"driver": "docker", "restart_command": "x", "docker": map[string]any{"compose_services": []string{"vault"}}}, "stop_command and restart_command are not used by the docker driver"},
		{"unknown driver", map[string]any{"driver": "podman", "command": "x", "docker": map[string]any{"compose_services": []string{"vault"}}}, "driver must be empty or docker"},
		{"docker block without driver", map[string]any{"command": "x", "docker": map[string]any{"compose_services": []string{"vault"}}}, "docker block requires driver docker"},
		{"driver without docker block", map[string]any{"driver": "docker"}, "docker block is required for the docker driver"},
		{"both lists", map[string]any{"driver": "docker", "docker": map[string]any{"compose_services": []string{"vault"}, "containers": []string{"nginx"}}}, "set exactly one of compose_services or containers"},
		{"bad stop policy", map[string]any{"driver": "docker", "docker": map[string]any{"compose_services": []string{"vault"}, "stop_policy": "never"}}, "stop_policy must be stop or keep"},
		{"bad name", map[string]any{"driver": "docker", "docker": map[string]any{"containers": []string{"bad name"}}}, `invalid name "bad name"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := map[string]any{"name": "X", "cwd": api.dir, "kind": "service"}
			for key, value := range tc.body {
				body[key] = value
			}
			var out map[string]any
			if status := api.call(t, http.MethodPost, "/api/commands", body, &out); status != http.StatusBadRequest || !strings.Contains(errorOf(out), tc.want) {
				t.Fatalf("status=%d error=%q, want 400 containing %q", status, errorOf(out), tc.want)
			}
		})
	}
	var all []map[string]any
	if api.call(t, http.MethodGet, "/api/commands", nil, &all); len(all) != 0 {
		t.Fatalf("a rejected save must not leave a launcher: %v", all)
	}
}

func TestDockerLauncherOverlapIsAConflictNamingTheOwner(t *testing.T) {
	api := newDockerAPI(t)
	status, first := api.saveLauncher(t, "Vault", map[string]any{"compose_services": []string{"vault"}})
	if status != http.StatusCreated {
		t.Fatalf("first = %d %v", status, first)
	}
	var out map[string]any
	status, _ = api.saveLauncher(t, "Redis", map[string]any{"compose_services": []string{"redis-master"}})
	if status != http.StatusCreated {
		t.Fatalf("a different service must not conflict: %d", status)
	}
	status, out = api.saveLauncher(t, "Vault again", map[string]any{"compose_services": []string{"redis-slave1", "vault"}})
	if status != http.StatusConflict || !strings.Contains(errorOf(out), "Vault") {
		t.Fatalf("status=%d error=%q", status, errorOf(out))
	}
	// Düz container'lar da tek launcher'a aittir.
	if status, _ = api.saveLauncher(t, "Web", map[string]any{"containers": []string{"nginx"}}); status != http.StatusCreated {
		t.Fatalf("web = %d", status)
	}
	status, out = api.saveLauncher(t, "Web two", map[string]any{"containers": []string{"nginx"}})
	if status != http.StatusConflict || !strings.Contains(errorOf(out), "Web") {
		t.Fatalf("status=%d error=%q", status, errorOf(out))
	}
	// Launcher kendi üyeleriyle çakışmaz: aynı üyelerle güncellenebilir.
	if status = api.call(t, http.MethodPut, "/api/commands/"+first["id"].(string), map[string]any{"description": "kept", "docker": map[string]any{"compose_services": []string{"vault"}, "stop_policy": "keep"}}, &out); status != http.StatusOK || out["description"] != "kept" {
		t.Fatalf("update = %d %v", status, out)
	}
	// Bir launcher başka birinin üyesini güncellemeyle de alamaz.
	var redis map[string]any
	var list []map[string]any
	api.call(t, http.MethodGet, "/api/commands", nil, &list)
	for _, item := range list {
		if item["name"] == "Redis" {
			redis = item
		}
	}
	status = api.call(t, http.MethodPut, "/api/commands/"+redis["id"].(string), map[string]any{"docker": map[string]any{"compose_services": []string{"vault"}}}, &out)
	if status != http.StatusConflict || !strings.Contains(errorOf(out), "Vault") {
		t.Fatalf("update conflict = %d %v", status, out)
	}
}

func TestDockerLauncherPutCanLeaveTheDockerDriver(t *testing.T) {
	api := newDockerAPI(t)
	_, saved := api.saveLauncher(t, "Vault", map[string]any{"compose_services": []string{"vault"}})
	var out map[string]any
	status := api.call(t, http.MethodPut, "/api/commands/"+saved["id"].(string), map[string]any{"driver": "", "command": "echo hi"}, &out)
	if status != http.StatusOK || out["driver"] != nil || out["docker"] != nil || out["command"] != "echo hi" {
		t.Fatalf("status=%d out=%v", status, out)
	}
}

func TestDockerSaveWithoutDockerBinaryExplainsIt(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "nobinary.db"))
	if err != nil {
		t.Fatal(err)
	}
	m := runtimepkg.NewManager(st, events.New(), runtimepkg.Config{DataDir: dir, PollInterval: time.Hour, DockerSocket: filepath.Join(dir, "none.sock")})
	srv := httptest.NewServer(New(m, nil))
	t.Cleanup(func() { srv.Close(); m.Close(); _ = st.Close() })
	var out map[string]any
	status := request(t, srv.Client(), http.MethodPost, srv.URL+"/api/commands", map[string]any{"name": "Vault", "cwd": dir, "kind": "service", "driver": "docker", "docker": map[string]any{"compose_services": []string{"vault"}}}, &out)
	if status != http.StatusBadRequest || errorOf(out) != "docker binary not found (looked in PATH and ~/.orbstack/bin)" {
		t.Fatalf("status=%d error=%q", status, errorOf(out))
	}
	// Plain containers need no compose, so the missing binary does not matter for them.
	status = request(t, srv.Client(), http.MethodPost, srv.URL+"/api/commands", map[string]any{"name": "Web", "cwd": dir, "kind": "service", "driver": "docker", "docker": map[string]any{"containers": []string{"nginx"}}}, &out)
	if status != http.StatusCreated {
		t.Fatalf("plain containers: status=%d %v", status, out)
	}
}

func TestDockerRecreatePassesForceRecreate(t *testing.T) {
	api := newDockerAPI(t)
	api.addContainer("v1", "hotel-vault-1", "hotel-docker", "vault", true)
	_, saved := api.saveLauncher(t, "Vault", map[string]any{"compose_services": []string{"vault"}})
	id := saved["id"].(string)
	// Container zaten çalıştığı için kayıt Run'ı hemen bağlar; yeniden oluşturma o Run'ın yerini alır.
	var run domain.Run
	waitUntil(t, "adopted run", func() bool {
		runs, err := api.st.ActiveRunsForCommand(context.Background(), id)
		if err != nil || len(runs) != 1 {
			return false
		}
		run = runs[0]
		return true
	})
	if run.Shell != "native/docker" {
		t.Fatalf("adopted run = %+v", run)
	}
	var recreated domain.Run
	if status := api.call(t, http.MethodPost, "/api/commands/"+id+"/recreate", nil, &recreated); status != http.StatusCreated || recreated.ID == run.ID || !recreated.Active() {
		t.Fatalf("recreate = %d %+v", status, recreated)
	}
	lines := api.argvLines()
	if len(lines) != 1 || !strings.Contains(lines[0], "up -d --no-deps --force-recreate vault") {
		t.Fatalf("compose invocations = %q", lines)
	}
	var failure map[string]any
	if status := api.call(t, http.MethodGet, "/api/commands/"+id+"/recreate", nil, &failure); status != http.StatusMethodNotAllowed {
		t.Fatalf("GET recreate = %d", status)
	}
	// Compose olmayan launcher yeniden oluşturulamaz.
	_, web := api.saveLauncher(t, "Web", map[string]any{"containers": []string{"nginx"}})
	if status := api.call(t, http.MethodPost, "/api/commands/"+web["id"].(string)+"/recreate", nil, &failure); status != http.StatusBadRequest {
		t.Fatalf("recreate of plain containers = %d %v", status, failure)
	}
}

func TestDockerStatusEndpoint(t *testing.T) {
	api := newDockerAPI(t)
	var status runtimepkg.DockerStatus
	waitUntil(t, "Docker to be reachable", func() bool {
		return api.call(t, http.MethodGet, "/api/docker/status", nil, &status) == http.StatusOK && status.Reachable
	})
	if status.Socket != api.fake.Socket() {
		t.Fatalf("status = %+v", status)
	}
	var failure map[string]any
	if got := api.call(t, http.MethodPost, "/api/docker/status", nil, &failure); got != http.StatusMethodNotAllowed {
		t.Fatalf("POST status = %d", got)
	}
	if got := api.call(t, http.MethodGet, "/api/docker/unknown", nil, &failure); got != http.StatusNotFound {
		t.Fatalf("unknown route = %d", got)
	}
}

func TestDockerComposeInspect(t *testing.T) {
	api := newDockerAPI(t)
	var out struct {
		Name     string `json:"name"`
		Services []struct {
			Name          string `json:"name"`
			Image         string `json:"image"`
			ContainerName string `json:"container_name"`
			Ports         []int  `json:"ports"`
			Healthcheck   bool   `json:"healthcheck"`
		} `json:"services"`
		Error string `json:"error"`
	}
	if status := api.call(t, http.MethodPost, "/api/docker/compose/inspect", map[string]any{"cwd": api.dir, "compose_files": []string{"compose.yaml"}}, &out); status != http.StatusOK {
		t.Fatalf("status=%d %+v", status, out)
	}
	if out.Name != "hotel-docker" || len(out.Services) != 4 || out.Services[0].Name != "rabbitmq" || !out.Services[0].Healthcheck || len(out.Services[0].Ports) != 2 || out.Services[3].Name != "vault" || out.Services[3].Image != "hashicorp/vault:1.15" {
		t.Fatalf("inspect = %+v", out)
	}
	var failure map[string]any
	for name, body := range map[string]map[string]any{"no cwd": {}, "missing dir": {"cwd": filepath.Join(api.dir, "nope")}} {
		if status := api.call(t, http.MethodPost, "/api/docker/compose/inspect", body, &failure); status != http.StatusBadRequest {
			t.Errorf("%s: status=%d %v", name, status, failure)
		}
	}
}

func TestDockerLauncherViewFollowsTheRunAndReachability(t *testing.T) {
	api := newDockerAPI(t)
	api.addContainer("p1", "hotel-php", "", "", false)
	_, saved := api.saveLauncher(t, "Web", map[string]any{"containers": []string{"hotel-php"}})
	id := saved["id"].(string)
	var view map[string]any
	waitUntil(t, "Docker to be reachable", func() bool {
		api.call(t, http.MethodGet, "/api/commands/"+id, nil, &view)
		return view["docker_reachable"] == true
	})
	if view["observed_state"] != "stopped" || view["can_stop"] != false || view["status"] != "stopped" {
		t.Fatalf("stopped view = %v", view)
	}
	var run domain.Run
	if status := api.call(t, http.MethodPost, "/api/commands/"+id+"/start", nil, &run); status != http.StatusCreated {
		t.Fatalf("start = %d", status)
	}
	api.call(t, http.MethodGet, "/api/commands/"+id, nil, &view)
	containers, _ := view["containers"].([]any)
	if view["observed_state"] != "running" || view["can_stop"] != true || view["status"] != "running" || view["active_run_id"] != run.ID || len(containers) != 1 || view["state_confidence"] == "action" {
		t.Fatalf("running view = %v", view)
	}
	var list []map[string]any
	api.call(t, http.MethodGet, "/api/commands", nil, &list)
	if len(list) != 1 || list[0]["observed_state"] != "running" || list[0]["docker_reachable"] != true {
		t.Fatalf("list view = %v", list)
	}

	api.fake.Stop()
	waitUntil(t, "the view to turn unknown", func() bool {
		api.call(t, http.MethodGet, "/api/commands/"+id, nil, &view)
		return view["observed_state"] == "unknown" && view["docker_reachable"] == false
	})
	api.fake.Restart()
	waitUntil(t, "the view to recover", func() bool {
		api.call(t, http.MethodGet, "/api/commands/"+id, nil, &view)
		return view["observed_state"] == "running" && view["docker_reachable"] == true
	})

	var stopped []domain.Run
	if status := api.call(t, http.MethodPost, "/api/commands/"+id+"/stop", nil, &stopped); status != http.StatusCreated && status != http.StatusOK {
		t.Fatalf("stop = %d", status)
	}
	api.call(t, http.MethodGet, "/api/commands/"+id, nil, &view)
	if view["observed_state"] != "stopped" || view["can_stop"] != false {
		t.Fatalf("after stop = %v", view)
	}
	// Docker launcher'ı hiçbir zaman external dalına girmez.
	if view["state_detail"] != nil && strings.Contains(view["state_detail"].(string), "External") {
		t.Fatalf("external branch leaked: %v", view)
	}
}

func TestDockerPromoteRunRejectsDockerRuns(t *testing.T) {
	api := newDockerAPI(t)
	api.addContainer("p1", "hotel-php", "", "", false)
	_, saved := api.saveLauncher(t, "Web", map[string]any{"containers": []string{"hotel-php"}})
	var run domain.Run
	if status := api.call(t, http.MethodPost, "/api/commands/"+saved["id"].(string)+"/start", nil, &run); status != http.StatusCreated {
		t.Fatalf("start = %d", status)
	}
	var out map[string]any
	if status := api.call(t, http.MethodPost, "/api/runs/"+run.ID+"/promote", map[string]any{"name": "copy"}, &out); status != http.StatusBadRequest || errorOf(out) != "docker Runs already belong to a launcher" {
		t.Fatalf("status=%d out=%v", status, out)
	}
}

func TestDockerCatalogApplyRoundTripsDriverAndDocker(t *testing.T) {
	api := newDockerAPI(t)
	body := map[string]any{
		"project": map[string]any{"name": "Hotel", "root_path": api.dir},
		"commands": []map[string]any{
			{"key": "vault", "name": "Vault", "cwd": api.dir, "kind": "service", "driver": "docker", "docker": map[string]any{"compose_services": []string{"vault"}, "stop_policy": "keep"}},
			{"key": "web", "name": "Web", "cwd": api.dir, "kind": "service", "driver": "docker", "docker": map[string]any{"containers": []string{"nginx"}}},
		},
	}
	var result map[string]any
	if status := api.call(t, http.MethodPost, "/api/catalog/apply", body, &result); status != http.StatusOK {
		t.Fatalf("apply = %d %v", status, result)
	}
	var list []map[string]any
	api.call(t, http.MethodGet, "/api/commands", nil, &list)
	found := map[string]map[string]any{}
	for _, item := range list {
		found[item["name"].(string)] = item
	}
	vault, web := found["Vault"], found["Web"]
	if vault == nil || web == nil {
		t.Fatalf("commands = %v", list)
	}
	spec, _ := vault["docker"].(map[string]any)
	if vault["driver"] != "docker" || vault["command"] != "docker: vault" || spec["stop_policy"] != "keep" || spec["compose_project"] != "hotel-docker" || web["command"] != "docker: nginx" {
		t.Fatalf("vault = %v web = %v", vault, web)
	}
	for name, mutate := range map[string]func(map[string]any){
		"unknown driver":        func(c map[string]any) { c["driver"] = "podman" },
		"docker without driver": func(c map[string]any) { delete(c, "driver") },
		"stop command":          func(c map[string]any) { c["stop_command"] = "x" },
	} {
		bad := map[string]any{"name": "Bad", "cwd": api.dir, "kind": "service", "driver": "docker", "docker": map[string]any{"containers": []string{"other"}}}
		mutate(bad)
		var out map[string]any
		if status := api.call(t, http.MethodPost, "/api/catalog/apply", map[string]any{"dry_run": true, "project": body["project"], "commands": []map[string]any{bad}}, &out); status != http.StatusBadRequest {
			t.Errorf("%s: status=%d %v", name, status, out)
		}
	}
}

// externalVault bir external lifecycle launcher'ı ve wait_for=exit üyeli bir stack kurar.
func (a *dockerAPI) externalVault(t *testing.T) (commandID, stackID string) {
	t.Helper()
	var command map[string]any
	status := a.call(t, http.MethodPost, "/api/commands", map[string]any{
		"name": "Vault", "cwd": a.dir, "kind": "service", "lifecycle_mode": "external", "description": "keeps its fields",
		"command": `export PATH="$HOME/.orbstack/bin:$PATH"; docker compose up -d vault`, "stop_command": "docker compose stop vault",
		"tags": []string{"infra"}, "expected_ports": []map[string]any{{"port": 8200}},
	}, &command)
	if status != http.StatusCreated {
		t.Fatalf("external launcher = %d %v", status, command)
	}
	var stack map[string]any
	status = a.call(t, http.MethodPost, "/api/stacks", map[string]any{"name": "Infra", "members": []map[string]any{{"command_id": command["id"], "wait_for": "exit"}}}, &stack)
	if status != http.StatusCreated {
		t.Fatalf("stack = %d %v", status, stack)
	}
	return command["id"].(string), stack["id"].(string)
}

func TestDockerConvertDryRunThenApply(t *testing.T) {
	api := newDockerAPI(t)
	commandID, stackID := api.externalVault(t)
	var preview struct {
		Command      map[string]any `json:"command"`
		StackChanges []struct {
			StackID     string `json:"stack_id"`
			StackName   string `json:"stack_name"`
			CommandID   string `json:"command_id"`
			WaitForFrom string `json:"wait_for_from"`
			WaitForTo   string `json:"wait_for_to"`
		} `json:"stack_changes"`
		Error string `json:"error"`
	}
	if status := api.call(t, http.MethodPost, "/api/commands/"+commandID+"/convert-docker", map[string]any{"dry_run": true}, &preview); status != http.StatusOK {
		t.Fatalf("dry run = %d %+v", status, preview)
	}
	spec, _ := preview.Command["docker"].(map[string]any)
	if preview.Command["driver"] != "docker" || preview.Command["command"] != "docker: vault" || preview.Command["id"] != commandID || preview.Command["name"] != "Vault" || preview.Command["description"] != "keeps its fields" || preview.Command["stop_command"] != nil || preview.Command["lifecycle_mode"] != "managed" || spec["compose_project"] != "hotel-docker" {
		t.Fatalf("preview command = %v", preview.Command)
	}
	if services, _ := spec["compose_services"].([]any); len(services) != 1 || services[0] != "vault" {
		t.Fatalf("services = %v", spec)
	}
	if ports, _ := preview.Command["expected_ports"].([]any); len(ports) != 1 {
		t.Fatalf("expected_ports must be kept: %v", preview.Command)
	}
	if len(preview.StackChanges) != 1 || preview.StackChanges[0].StackID != stackID || preview.StackChanges[0].StackName != "Infra" || preview.StackChanges[0].CommandID != commandID || preview.StackChanges[0].WaitForFrom != "exit" || preview.StackChanges[0].WaitForTo != "ready" {
		t.Fatalf("stack changes = %+v", preview.StackChanges)
	}
	// Önizleme depoyu değiştirmez.
	var stored map[string]any
	api.call(t, http.MethodGet, "/api/commands/"+commandID, nil, &stored)
	if stored["driver"] != nil || stored["lifecycle_mode"] != "external" || stored["stop_command"] == nil {
		t.Fatalf("a dry run must not change the launcher: %v", stored)
	}
	var stack map[string]any
	api.call(t, http.MethodGet, "/api/stacks/"+stackID, nil, &stack)
	if members, _ := stack["members"].([]any); members[0].(map[string]any)["wait_for"] != "exit" {
		t.Fatalf("a dry run must not change the stack: %v", stack)
	}

	var applied map[string]any
	if status := api.call(t, http.MethodPost, "/api/commands/"+commandID+"/convert-docker", map[string]any{"dry_run": false}, &applied); status != http.StatusOK {
		t.Fatalf("apply = %d %v", status, applied)
	}
	stored, stack = nil, nil // JSON çözümü var olan haritanın eski anahtarlarını silmez
	api.call(t, http.MethodGet, "/api/commands/"+commandID, nil, &stored)
	if stored["driver"] != "docker" || stored["command"] != "docker: vault" || stored["lifecycle_mode"] != "managed" || stored["stop_command"] != nil {
		t.Fatalf("converted launcher = %v", stored)
	}
	api.call(t, http.MethodGet, "/api/stacks/"+stackID, nil, &stack)
	if members, _ := stack["members"].([]any); members[0].(map[string]any)["wait_for"] != "ready" {
		t.Fatalf("the stack member must now wait for ready: %v", stack)
	}
	// Dönüştürülmüş launcher tekrar dönüştürülemez.
	var again map[string]any
	if status := api.call(t, http.MethodPost, "/api/commands/"+commandID+"/convert-docker", map[string]any{"dry_run": true}, &again); status != http.StatusUnprocessableEntity {
		t.Fatalf("second convert = %d %v", status, again)
	}
}

// Dönüştürülen launcher'ın container'ları zaten çalışıyorsa Run hemen bağlanır; daemon yeniden başlamayı ya da
// başka bir container başlangıcını beklemez.
func TestDockerConvertAdoptsRunningContainers(t *testing.T) {
	api := newDockerAPI(t)
	waitUntil(t, "docker reachable", func() bool { return api.m.DockerStatus().Reachable })
	time.Sleep(200 * time.Millisecond) // açılış resync'i bitsin: sahiplenmeyi o değil dönüştürme yapmalı
	commandID, _ := api.externalVault(t)
	api.addContainer("c-vault", "hotel-docker-vault-1", "hotel-docker", "vault", true)
	var applied map[string]any
	if status := api.call(t, http.MethodPost, "/api/commands/"+commandID+"/convert-docker", map[string]any{"dry_run": false}, &applied); status != http.StatusOK {
		t.Fatalf("apply = %d %v", status, applied)
	}
	waitUntil(t, "adopted run", func() bool {
		runs, err := api.st.ActiveRunsForCommand(context.Background(), commandID)
		return err == nil && len(runs) == 1 && runs[0].Status == domain.RunRunning
	})
}

func TestDockerConvertRejections(t *testing.T) {
	api := newDockerAPI(t)
	var script map[string]any
	api.call(t, http.MethodPost, "/api/commands", map[string]any{"name": "Composer", "cwd": api.dir, "kind": "task", "command": "set -e\ncomposer install\nphp artisan migrate"}, &script)
	var out map[string]any
	if status := api.call(t, http.MethodPost, "/api/commands/"+script["id"].(string)+"/convert-docker", map[string]any{"dry_run": true}, &out); status != http.StatusUnprocessableEntity || errorOf(out) != "this launcher's commands are not a recognizable docker compose up or docker start" {
		t.Fatalf("status=%d out=%v", status, out)
	}
	commandID, _ := api.externalVault(t)
	now := time.Now().UTC()
	active := domain.Run{ID: "run-active", Label: "Vault", Command: "x", Cwd: api.dir, Shell: "/bin/sh", Kind: "service", Status: domain.RunRunning, CreatedAt: now, StartedAt: &now, CommandDefinitionID: commandID}
	if err := api.st.SaveRun(t.Context(), &active); err != nil {
		t.Fatal(err)
	}
	if status := api.call(t, http.MethodPost, "/api/commands/"+commandID+"/convert-docker", map[string]any{"dry_run": true}, &out); status != http.StatusConflict || errorOf(out) != "stop the launcher before converting it" {
		t.Fatalf("status=%d out=%v", status, out)
	}
	if status := api.call(t, http.MethodGet, "/api/commands/"+commandID+"/convert-docker", nil, &out); status != http.StatusMethodNotAllowed {
		t.Fatalf("GET convert = %d", status)
	}
}

func TestDockerStackRejectsWaitForExitOnDockerMembers(t *testing.T) {
	api := newDockerAPI(t)
	_, vault := api.saveLauncher(t, "Vault", map[string]any{"compose_services": []string{"vault"}})
	var tool map[string]any
	if status := api.call(t, http.MethodPost, "/api/commands", map[string]any{"name": "Tool", "cwd": api.dir, "kind": "task", "command": "echo hi"}, &tool); status != http.StatusCreated {
		t.Fatalf("tool = %d %v", status, tool)
	}
	const want = "wait_for exit is not allowed for docker launchers"
	var out map[string]any
	if status := api.call(t, http.MethodPost, "/api/stacks", map[string]any{"name": "Infra", "members": []map[string]any{{"command_id": vault["id"], "wait_for": "exit"}}}, &out); status != http.StatusBadRequest || errorOf(out) != want {
		t.Fatalf("status=%d out=%v", status, out)
	}
	// ready ve spawn docker üyeleri için geçerlidir; süreç üyesinde exit serbesttir.
	out = nil
	status := api.call(t, http.MethodPost, "/api/stacks", map[string]any{"name": "Infra", "members": []map[string]any{{"command_id": vault["id"], "wait_for": "ready"}, {"command_id": tool["id"], "wait_for": "exit"}}}, &out)
	if status != http.StatusCreated {
		t.Fatalf("a valid stack = %d %v", status, out)
	}
	var updated map[string]any
	status = api.call(t, http.MethodPut, "/api/stacks/"+out["id"].(string), map[string]any{"members": []map[string]any{{"command_id": vault["id"], "wait_for": "exit"}}}, &updated)
	if status != http.StatusBadRequest || errorOf(updated) != want {
		t.Fatalf("update = %d %v", status, updated)
	}
}

func TestDockerCatalogApplyChecksOverlapButAllowsReapply(t *testing.T) {
	api := newDockerAPI(t)
	sub := filepath.Join(api.dir, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	project := map[string]any{"name": "Hotel", "root_path": api.dir}
	vault := func(key, name, cwd string, spec map[string]any) map[string]any {
		return map[string]any{"key": key, "name": name, "cwd": cwd, "kind": "service", "driver": "docker", "docker": spec}
	}
	apply := func(dry bool, commands ...map[string]any) (int, map[string]any) {
		var out map[string]any
		status := api.call(t, http.MethodPost, "/api/catalog/apply", map[string]any{"dry_run": dry, "project": project, "commands": commands}, &out)
		return status, out
	}
	first := vault("vault", "Vault", api.dir, map[string]any{"compose_services": []string{"vault"}})
	if status, out := apply(false, first); status != http.StatusOK {
		t.Fatalf("first apply = %d %v", status, out)
	}
	// Aynı katalog tekrar uygulanınca launcher kendi üyeleriyle çakışmaz; değişiklik güncelleme olur.
	if status, out := apply(false, first); status != http.StatusOK {
		t.Fatalf("re-apply = %d %v", status, out)
	}
	changed := vault("vault", "Vault", api.dir, map[string]any{"compose_services": []string{"vault"}, "stop_policy": "keep"})
	if status, out := apply(false, changed); status != http.StatusOK {
		t.Fatalf("changed re-apply = %d %v", status, out)
	}

	// Başka bir anahtar ve dizinle aynı hizmeti isteyen farklı bir launcher çakışır (dry run dahil).
	rival := vault("vault-b", "Vault B", sub, map[string]any{"compose_services": []string{"vault"}})
	for _, dry := range []bool{true, false} {
		if status, out := apply(dry, first, rival); status != http.StatusConflict || !strings.Contains(errorOf(out), "vault") {
			t.Fatalf("dry=%v rival = %d %v", dry, status, out)
		}
	}
	// Aynı katalogdaki iki launcher aynı hizmeti isteyemez.
	a := vault("a", "Redis A", api.dir, map[string]any{"compose_services": []string{"redis-master"}})
	b := vault("b", "Redis B", sub, map[string]any{"compose_services": []string{"redis-master"}})
	if status, out := apply(true, a, b); status != http.StatusConflict || !strings.Contains(errorOf(out), "Redis A") {
		t.Fatalf("same-catalog overlap = %d %v", status, out)
	}
	// API ile kaydedilmiş bir launcher'ın üyesi katalogdan alınamaz.
	if status, saved := api.saveLauncher(t, "Redis api", map[string]any{"compose_services": []string{"redis-slave1"}}); status != http.StatusCreated {
		t.Fatalf("api launcher = %d %v", status, saved)
	}
	grab := vault("grab", "Grab", sub, map[string]any{"compose_services": []string{"redis-slave1"}})
	if status, out := apply(true, grab); status != http.StatusConflict || !strings.Contains(errorOf(out), "Redis api") {
		t.Fatalf("against an api launcher = %d %v", status, out)
	}
	// Çakışma kataloğu kısmen uygulamaz: Vault B yaratılmadı.
	var list []map[string]any
	api.call(t, http.MethodGet, "/api/commands", nil, &list)
	for _, item := range list {
		if item["name"] == "Vault B" || item["name"] == "Redis A" {
			t.Fatalf("a conflicting catalog must not be applied: %v", item["name"])
		}
	}
}

func TestDockerCatalogStackRejectsWaitForExitOnDockerMembers(t *testing.T) {
	api := newDockerAPI(t)
	body := map[string]any{
		"dry_run": true,
		"project": map[string]any{"name": "Hotel", "root_path": api.dir},
		"commands": []map[string]any{
			{"key": "vault", "name": "Vault", "cwd": api.dir, "kind": "service", "driver": "docker", "docker": map[string]any{"compose_services": []string{"vault"}}},
		},
		"stacks": []map[string]any{{"key": "infra", "name": "Infra", "members": []map[string]any{{"command_key": "vault", "wait_for": "exit"}}}},
	}
	var out map[string]any
	if status := api.call(t, http.MethodPost, "/api/catalog/apply", body, &out); status != http.StatusBadRequest || errorOf(out) != "wait_for exit is not allowed for docker launchers" {
		t.Fatalf("status=%d out=%v", status, out)
	}
}

func TestDockerConvertConflictsWithAnotherLauncherOverService(t *testing.T) {
	api := newDockerAPI(t)
	if status, _ := api.saveLauncher(t, "Vault docker", map[string]any{"compose_services": []string{"vault"}}); status != http.StatusCreated {
		t.Fatal("setup failed")
	}
	commandID, _ := api.externalVault(t)
	var out map[string]any
	if status := api.call(t, http.MethodPost, "/api/commands/"+commandID+"/convert-docker", map[string]any{"dry_run": true}, &out); status != http.StatusConflict || !strings.Contains(errorOf(out), "Vault docker") {
		t.Fatalf("status=%d out=%v", status, out)
	}
}
