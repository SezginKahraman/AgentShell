package httpapi

import (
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

	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/events"
	"github.com/agentshell/agentshell/internal/lifecycle"
	runtimepkg "github.com/agentshell/agentshell/internal/runtime"
	"github.com/agentshell/agentshell/internal/runtimeinstance"
	"github.com/agentshell/agentshell/internal/store"
)

func testServer(t *testing.T) (*httptest.Server, *runtimepkg.Manager) {
	t.Helper()
	dir := t.TempDir()
	st, e := store.Open(filepath.Join(dir, "test.db"))
	if e != nil {
		t.Fatal(e)
	}
	m := runtimepkg.NewManager(st, events.New(), runtimepkg.Config{DataDir: dir, StopGrace: 100 * time.Millisecond, PollInterval: 50 * time.Millisecond})
	<-m.AgentReady() // işçinin açılış geçişi bitmeden tohumlanan oturumlar yarışa girer; tohumlamadan önce bekle
	srv := httptest.NewServer(New(m, nil))
	t.Cleanup(func() { srv.Close(); m.Close(); st.Close() })
	return srv, m
}
func request(t *testing.T, client *http.Client, method, url string, body any, out any) int {
	t.Helper()
	var b bytes.Buffer
	if body != nil {
		if e := json.NewEncoder(&b).Encode(body); e != nil {
			t.Fatal(e)
		}
	}
	req, e := http.NewRequestWithContext(context.Background(), method, url, &b)
	if e != nil {
		t.Fatal(e)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, e := client.Do(req)
	if e != nil {
		t.Fatal(e)
	}
	defer resp.Body.Close()
	if out != nil {
		if e = json.NewDecoder(resp.Body).Decode(out); e != nil {
			t.Fatal(e)
		}
	}
	return resp.StatusCode
}

func TestCommandListIncludesRuntimeState(t *testing.T) {
	srv, _ := testServer(t)
	client := srv.Client()
	var created map[string]any
	status := request(t, client, http.MethodPost, srv.URL+"/api/commands", map[string]any{"name": "Service", "command": "sleep 30", "cwd": t.TempDir(), "kind": "service", "concurrency_policy": "forbid"}, &created)
	if status != 201 {
		t.Fatalf("create status=%d body=%v", status, created)
	}
	id := created["id"].(string)
	var reused map[string]any
	status = request(t, client, http.MethodPost, srv.URL+"/api/commands", map[string]any{"name": "Renamed duplicate", "command": "sleep 30", "cwd": created["cwd"], "kind": "service", "concurrency_policy": "forbid"}, &reused)
	if status != http.StatusOK || reused["id"] != id {
		t.Fatalf("duplicate status=%d reused=%v", status, reused)
	}
	var run map[string]any
	status = request(t, client, http.MethodPost, srv.URL+"/api/commands/"+id+"/start", map[string]any{}, &run)
	if status != 201 {
		t.Fatalf("start status=%d body=%v", status, run)
	}
	var list []map[string]any
	status = request(t, client, http.MethodGet, srv.URL+"/api/commands", nil, &list)
	if status != 200 || len(list) != 1 {
		t.Fatalf("list status=%d value=%v", status, list)
	}
	if list[0]["status"] != "running" || list[0]["active_run_id"] == "" {
		t.Fatalf("command not enriched: %v", list[0])
	}
	request(t, client, http.MethodPost, srv.URL+"/api/runs/"+run["id"].(string)+"/stop", map[string]any{}, &map[string]any{})
}

func TestParameterizedCommandRequiresAndConsumesTransientStdin(t *testing.T) {
	srv, _ := testServer(t)
	client := srv.Client()
	cwd := t.TempDir()
	var command map[string]any
	body := map[string]any{
		"name": "Vault unseal", "command": "value=$(cat); printf '%s' \"$value\" > received",
		"cwd": cwd, "kind": "task", "concurrency_policy": "allow",
		"parameters": []map[string]any{{"key": "unseal_key", "label": "Vault unseal key", "type": "secret", "required": true, "binding": "stdin"}},
	}
	if status := request(t, client, http.MethodPost, srv.URL+"/api/commands", body, &command); status != http.StatusCreated {
		t.Fatalf("create status=%d body=%v", status, command)
	}
	id := command["id"].(string)
	var failure map[string]any
	if status := request(t, client, http.MethodPost, srv.URL+"/api/commands/"+id+"/start", map[string]any{}, &failure); status != http.StatusBadRequest {
		t.Fatalf("missing parameter status=%d body=%v", status, failure)
	}
	const secret = "one-shot-api-secret"
	var run map[string]any
	if status := request(t, client, http.MethodPost, srv.URL+"/api/commands/"+id+"/start", map[string]any{"parameters": map[string]string{"unseal_key": secret}}, &run); status != http.StatusCreated {
		t.Fatalf("start status=%d body=%v", status, run)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		value, err := os.ReadFile(filepath.Join(cwd, "received"))
		if err == nil {
			if string(value) != secret {
				t.Fatalf("received=%q", value)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	encoded, _ := json.Marshal(run)
	if bytes.Contains(encoded, []byte(secret)) {
		t.Fatal("start response leaked transient secret")
	}
}

func TestCatalogDeletionProtectsRunningAndReferencedLaunchers(t *testing.T) {
	srv, _ := testServer(t)
	client := srv.Client()
	var command map[string]any
	if status := request(t, client, http.MethodPost, srv.URL+"/api/commands", map[string]any{"name": "Deletable service", "command": "sleep 30", "cwd": t.TempDir(), "kind": "service", "concurrency_policy": "forbid"}, &command); status != http.StatusCreated {
		t.Fatalf("create command status=%d body=%v", status, command)
	}
	id := command["id"].(string)
	var stack map[string]any
	if status := request(t, client, http.MethodPost, srv.URL+"/api/stacks", map[string]any{"name": "Deletable stack", "command_ids": []string{id}}, &stack); status != http.StatusCreated {
		t.Fatalf("create stack status=%d body=%v", status, stack)
	}
	stackID := stack["id"].(string)
	var response map[string]any
	if status := request(t, client, http.MethodDelete, srv.URL+"/api/commands/"+id, nil, &response); status != http.StatusConflict {
		t.Fatalf("referenced command delete status=%d body=%v", status, response)
	}
	var action any
	if status := request(t, client, http.MethodPost, srv.URL+"/api/stacks/"+stackID+"/start", map[string]any{}, &action); status != http.StatusCreated {
		t.Fatalf("start stack status=%d body=%v", status, action)
	}
	if status := request(t, client, http.MethodDelete, srv.URL+"/api/stacks/"+stackID, nil, &response); status != http.StatusConflict {
		t.Fatalf("running stack delete status=%d body=%v", status, response)
	}
	request(t, client, http.MethodPost, srv.URL+"/api/stacks/"+stackID+"/stop", map[string]any{}, &action)
	deadline := time.Now().Add(3 * time.Second)
	for {
		var view map[string]any
		if status := request(t, client, http.MethodGet, srv.URL+"/api/stacks/"+stackID, nil, &view); status != http.StatusOK {
			t.Fatalf("stack status=%d body=%v", status, view)
		}
		if view["status"] == "stopped" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("stack did not stop: %v", view)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if status := request(t, client, http.MethodDelete, srv.URL+"/api/stacks/"+stackID, nil, &response); status != http.StatusOK {
		t.Fatalf("stopped stack delete status=%d body=%v", status, response)
	}
	if status := request(t, client, http.MethodDelete, srv.URL+"/api/commands/"+id, nil, &response); status != http.StatusOK {
		t.Fatalf("stopped command delete status=%d body=%v", status, response)
	}
	var retained []domain.Run
	if status := request(t, client, http.MethodGet, srv.URL+"/api/commands/"+id+"/runs", nil, &retained); status != http.StatusOK || len(retained) == 0 {
		t.Fatalf("deleted launcher history status=%d runs=%v", status, retained)
	}
}

func TestStackStartAcceptsValidatedMemberSubset(t *testing.T) {
	srv, _ := testServer(t)
	client := srv.Client()
	root := t.TempDir()
	create := func(name, command string) string {
		var created map[string]any
		if status := request(t, client, http.MethodPost, srv.URL+"/api/commands", map[string]any{"name": name, "command": command, "cwd": root, "kind": "task", "concurrency_policy": "allow"}, &created); status != http.StatusCreated {
			t.Fatalf("create %s status=%d body=%v", name, status, created)
		}
		return created["id"].(string)
	}
	firstID := create("First subset task", "printf first")
	secondID := create("Second subset task", "printf second")
	var stack map[string]any
	if status := request(t, client, http.MethodPost, srv.URL+"/api/stacks", map[string]any{"name": "Subset", "command_ids": []string{firstID, secondID}}, &stack); status != http.StatusCreated {
		t.Fatalf("create stack status=%d body=%v", status, stack)
	}
	var runs []domain.Run
	if status := request(t, client, http.MethodPost, srv.URL+"/api/stacks/"+stack["id"].(string)+"/start", map[string]any{"command_ids": []string{secondID}}, &runs); status != http.StatusCreated || len(runs) != 1 || runs[0].CommandDefinitionID != secondID {
		t.Fatalf("subset start status=%d runs=%+v", status, runs)
	}
	var failure map[string]any
	if status := request(t, client, http.MethodPost, srv.URL+"/api/stacks/"+stack["id"].(string)+"/start", map[string]any{"command_ids": []string{"missing"}}, &failure); status != http.StatusConflict {
		t.Fatalf("unknown subset status=%d body=%v", status, failure)
	}
	if status := request(t, client, http.MethodPost, srv.URL+"/api/stacks/"+stack["id"].(string)+"/start", map[string]any{"command_ids": []string{}}, &failure); status != http.StatusBadRequest {
		t.Fatalf("empty subset status=%d body=%v", status, failure)
	}
}

func TestStackDependenciesRoundTripAndSelectedStartIncludesClosure(t *testing.T) {
	srv, _ := testServer(t)
	client := srv.Client()
	root := t.TempDir()
	create := func(name, command string) string {
		var created map[string]any
		if status := request(t, client, http.MethodPost, srv.URL+"/api/commands", map[string]any{"name": name, "command": command, "cwd": root, "kind": "task", "concurrency_policy": "allow"}, &created); status != http.StatusCreated {
			t.Fatalf("create %s status=%d body=%v", name, status, created)
		}
		return created["id"].(string)
	}
	dbID := create("Database setup", "sleep 0.05")
	apiID := create("API setup", "printf api")
	members := []map[string]any{
		{"command_id": dbID, "position": 0, "wait_for": "exit", "wait_timeout_ms": 2000},
		{"command_id": apiID, "position": 1, "depends_on": []string{dbID}, "wait_for": "exit", "wait_timeout_ms": 2000},
	}
	var stack map[string]any
	if status := request(t, client, http.MethodPost, srv.URL+"/api/stacks", map[string]any{"name": "Ordered app", "members": members, "start_strategy": "parallel", "failure_policy": "stop"}, &stack); status != http.StatusCreated {
		t.Fatalf("create stack status=%d body=%v", status, stack)
	}
	views := stack["members"].([]any)
	apiMember := views[1].(map[string]any)
	if apiMember["wait_for"] != "exit" || apiMember["depends_on"].([]any)[0] != dbID {
		t.Fatalf("dependency view=%v", apiMember)
	}
	var runs []domain.Run
	if status := request(t, client, http.MethodPost, srv.URL+"/api/stacks/"+stack["id"].(string)+"/start", map[string]any{"command_ids": []string{apiID}}, &runs); status != http.StatusCreated || len(runs) != 2 {
		t.Fatalf("dependency closure status=%d runs=%+v", status, runs)
	}
	var failure map[string]any
	cyclic := []map[string]any{
		{"command_id": dbID, "position": 0, "depends_on": []string{apiID}, "wait_for": "spawn", "wait_timeout_ms": 1000},
		{"command_id": apiID, "position": 1, "depends_on": []string{dbID}, "wait_for": "spawn", "wait_timeout_ms": 1000},
	}
	if status := request(t, client, http.MethodPut, srv.URL+"/api/stacks/"+stack["id"].(string), map[string]any{"members": cyclic}, &failure); status != http.StatusBadRequest {
		t.Fatalf("cyclic update status=%d body=%v", status, failure)
	}
}

func TestStackPrerequisitesValidationAndStartGate(t *testing.T) {
	srv, _ := testServer(t)
	client := srv.Client()
	root := t.TempDir()
	createCommand := func(name, command, kind string) string {
		t.Helper()
		var created map[string]any
		body := map[string]any{"name": name, "command": command, "cwd": root, "kind": kind, "concurrency_policy": "allow"}
		if kind == "service" {
			body["concurrency_policy"] = "forbid"
		}
		if status := request(t, client, http.MethodPost, srv.URL+"/api/commands", body, &created); status != http.StatusCreated {
			t.Fatalf("create %s status=%d body=%v", name, status, created)
		}
		return created["id"].(string)
	}
	createStack := func(name, commandID, waitFor string, prereqs []map[string]any) map[string]any {
		t.Helper()
		body := map[string]any{"name": name, "members": []map[string]any{{"command_id": commandID, "position": 0, "wait_for": waitFor, "wait_timeout_ms": 2000}}}
		if prereqs != nil {
			body["depends_on_stacks"] = prereqs
		}
		var created map[string]any
		if status := request(t, client, http.MethodPost, srv.URL+"/api/stacks", body, &created); status != http.StatusCreated {
			t.Fatalf("create stack %s status=%d body=%v", name, status, created)
		}
		return created
	}
	infraID := createCommand("Infra", "sleep 30", "service")
	appID := createCommand("App", "printf app", "task")
	infra := createStack("Altyapi", infraID, "spawn", nil)
	app := createStack("Hotel meta", appID, "exit", []map[string]any{{"stack_id": infra["id"], "wait_timeout_ms": 5000}})
	if raw, _ := app["depends_on_stacks"].([]any); len(raw) != 1 {
		t.Fatalf("saved prereqs=%v", app["depends_on_stacks"])
	}
	var listed []map[string]any
	if status := request(t, client, http.MethodGet, srv.URL+"/api/stacks", nil, &listed); status != 200 {
		t.Fatalf("list status=%d", status)
	}
	found := false
	for _, item := range listed {
		if item["id"] == app["id"] {
			found = true
			if raw, _ := item["depends_on_stacks"].([]any); len(raw) != 1 {
				t.Fatalf("list prereqs=%v", item["depends_on_stacks"])
			}
		}
	}
	if !found {
		t.Fatal("created stack missing from list")
	}
	var failure map[string]any
	if status := request(t, client, http.MethodPost, srv.URL+"/api/stacks", map[string]any{"name": "Bad", "command_ids": []string{appID}, "depends_on_stacks": []map[string]any{{"stack_id": "missing"}}}, &failure); status != http.StatusBadRequest || !strings.Contains(fmtString(failure["error"]), "unknown") {
		t.Fatalf("unknown prereq status=%d body=%v", status, failure)
	}
	if status := request(t, client, http.MethodPut, srv.URL+"/api/stacks/"+app["id"].(string), map[string]any{"depends_on_stacks": []map[string]any{{"stack_id": app["id"]}}}, &failure); status != http.StatusBadRequest || !strings.Contains(fmtString(failure["error"]), "itself") {
		t.Fatalf("self prereq status=%d body=%v", status, failure)
	}
	if status := request(t, client, http.MethodPut, srv.URL+"/api/stacks/"+infra["id"].(string), map[string]any{"depends_on_stacks": []map[string]any{{"stack_id": app["id"]}}}, &failure); status != http.StatusBadRequest || !strings.Contains(fmtString(failure["error"]), "cycle") {
		t.Fatalf("cycle prereq status=%d body=%v", status, failure)
	}
	otherRoot := t.TempDir()
	var otherProject map[string]any
	if status := request(t, client, http.MethodPost, srv.URL+"/api/projects", map[string]any{"name": "Other", "root_path": otherRoot}, &otherProject); status != http.StatusCreated {
		t.Fatalf("project status=%d body=%v", status, otherProject)
	}
	var otherCommand map[string]any
	if status := request(t, client, http.MethodPost, srv.URL+"/api/commands", map[string]any{"name": "Shared infra", "command": "true", "cwd": otherRoot, "kind": "task", "project_id": otherProject["id"]}, &otherCommand); status != http.StatusCreated {
		t.Fatalf("cross command status=%d body=%v", status, otherCommand)
	}
	var otherStack map[string]any
	if status := request(t, client, http.MethodPost, srv.URL+"/api/stacks", map[string]any{"name": "Shared docker", "project_id": otherProject["id"], "command_ids": []string{otherCommand["id"].(string)}, "depends_on_stacks": []map[string]any{{"stack_id": infra["id"]}}}, &otherStack); status != http.StatusCreated {
		t.Fatalf("cross-project stack status=%d body=%v", status, otherStack)
	}
	if status := request(t, client, http.MethodPost, srv.URL+"/api/stacks/"+app["id"].(string)+"/start", nil, &failure); status != http.StatusConflict {
		t.Fatalf("unconfirmed start status=%d body=%v", status, failure)
	}
	needed, _ := failure["needed_stacks"].([]any)
	if len(needed) != 1 || needed[0].(map[string]any)["id"] != infra["id"] {
		t.Fatalf("needed_stacks=%v", failure["needed_stacks"])
	}
	var runs []domain.Run
	if status := request(t, client, http.MethodPost, srv.URL+"/api/stacks/"+app["id"].(string)+"/start", map[string]any{"start_prerequisites": true}, &runs); status != http.StatusCreated || len(runs) != 1 {
		t.Fatalf("confirmed start status=%d runs=%+v", status, runs)
	}
	var stopped []domain.Run
	request(t, client, http.MethodPost, srv.URL+"/api/stacks/"+infra["id"].(string)+"/stop", nil, &stopped)
}

func fmtString(v any) string {
	if v == nil {
		return ""
	}
	s, _ := v.(string)
	return s
}

func TestSummaryAndOriginGuard(t *testing.T) {
	srv, _ := testServer(t)
	var summary map[string]int
	if status := request(t, srv.Client(), http.MethodGet, srv.URL+"/api/summary", nil, &summary); status != 200 {
		t.Fatalf("status=%d", status)
	}
	if _, ok := summary["running"]; !ok {
		t.Fatalf("summary=%v", summary)
	}
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/health", nil)
	req.Header.Set("Origin", "https://evil.example")
	resp, e := srv.Client().Do(req)
	if e != nil {
		t.Fatal(e)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status=%d", resp.StatusCode)
	}
}

func TestEmptyListEndpointsEncodeArrays(t *testing.T) {
	srv, _ := testServer(t)
	for _, endpoint := range []string{"projects", "collections", "commands", "stacks", "checks", "runs", "history", "http-collections"} {
		var raw json.RawMessage
		status := request(t, srv.Client(), http.MethodGet, srv.URL+"/api/"+endpoint, nil, &raw)
		if status != http.StatusOK || string(raw) != "[]" {
			t.Fatalf("endpoint=%s status=%d body=%s", endpoint, status, raw)
		}
	}
}

func TestMCPClientSourceAndHistoryOutputPreviewArePersisted(t *testing.T) {
	srv, manager := testServer(t)
	body, err := json.Marshal(map[string]any{
		"command": "printf 'first line\\nsecond line\\nthird line\\n'",
		"cwd":     t.TempDir(),
		"kind":    "task",
	})
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/runs", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-AgentShell-MCP-Client", "Cursor")
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var started domain.Run
	if err = json.NewDecoder(resp.Body).Decode(&started); err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusCreated || started.Source != "Cursor" {
		t.Fatalf("start status=%d source=%q", resp.StatusCode, started.Source)
	}
	if _, err = manager.Wait(context.Background(), started.ID, "exit", 2*time.Second); err != nil {
		t.Fatal(err)
	}

	var history []struct {
		domain.Run
		OutputPreview string `json:"output_preview"`
	}
	if status := request(t, srv.Client(), http.MethodGet, srv.URL+"/api/history", nil, &history); status != http.StatusOK {
		t.Fatalf("history status=%d", status)
	}
	if len(history) != 1 {
		t.Fatalf("history=%+v", history)
	}
	if history[0].Source != "Cursor" {
		t.Fatalf("history source=%q", history[0].Source)
	}
	if history[0].OutputPreview != "second line\nthird line" {
		t.Fatalf("history output preview=%q", history[0].OutputPreview)
	}
	var filtered []domain.Run
	if status := request(t, srv.Client(), http.MethodGet, srv.URL+"/api/runs?source=cursor&limit=10", nil, &filtered); status != http.StatusOK || len(filtered) != 1 || filtered[0].ID != started.ID {
		t.Fatalf("source-filtered runs status=%d runs=%+v", status, filtered)
	}
}

func TestMCPClientSourceAppliesToSavedLauncherRuns(t *testing.T) {
	srv, manager := testServer(t)
	var command map[string]any
	if status := request(t, srv.Client(), http.MethodPost, srv.URL+"/api/commands", map[string]any{
		"name": "Client-attributed task", "command": "printf done", "cwd": t.TempDir(), "kind": "task", "concurrency_policy": "allow",
	}, &command); status != http.StatusCreated {
		t.Fatalf("create status=%d command=%v", status, command)
	}
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/commands/"+command["id"].(string)+"/start", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-AgentShell-MCP-Client", "Claude Code")
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var run domain.Run
	if err = json.NewDecoder(resp.Body).Decode(&run); err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusCreated || run.Source != "Claude Code" {
		t.Fatalf("start status=%d run=%+v", resp.StatusCode, run)
	}
	if _, err = manager.Wait(context.Background(), run.ID, "exit", 2*time.Second); err != nil {
		t.Fatal(err)
	}
}

func TestCollectionCRUDAndProjectFilter(t *testing.T) {
	srv, _ := testServer(t)
	client := srv.Client()
	root := t.TempDir()
	var project map[string]any
	if status := request(t, client, http.MethodPost, srv.URL+"/api/projects", map[string]any{"name": "Workspace", "root_path": root}, &project); status != 201 {
		t.Fatalf("project status=%d value=%v", status, project)
	}
	pid := project["id"].(string)
	var global, scoped map[string]any
	if status := request(t, client, http.MethodPost, srv.URL+"/api/collections", map[string]any{"name": "Global", "sort_order": 2}, &global); status != 201 {
		t.Fatalf("global status=%d value=%v", status, global)
	}
	if status := request(t, client, http.MethodPost, srv.URL+"/api/collections", map[string]any{"project_id": pid, "name": "Services", "sort_order": 1}, &scoped); status != 201 {
		t.Fatalf("scoped status=%d value=%v", status, scoped)
	}
	var list []map[string]any
	if status := request(t, client, http.MethodGet, srv.URL+"/api/collections?project_id="+pid, nil, &list); status != 200 || len(list) != 1 || list[0]["name"] != "Services" {
		t.Fatalf("status=%d list=%v", status, list)
	}
	id := scoped["id"].(string)
	var updated map[string]any
	if status := request(t, client, http.MethodPut, srv.URL+"/api/collections/"+id, map[string]any{"project_id": pid, "name": "Backend", "sort_order": 3}, &updated); status != 200 || updated["name"] != "Backend" {
		t.Fatalf("status=%d updated=%v", status, updated)
	}
	if status := request(t, client, http.MethodDelete, srv.URL+"/api/collections/"+id, nil, &map[string]any{}); status != 200 {
		t.Fatalf("delete=%d", status)
	}
}

func TestPromoteRunIsIdempotentSafeAndLinksRun(t *testing.T) {
	srv, m := testServer(t)
	ctx := context.Background()
	now := time.Now().UTC()
	run := domain.Run{ID: "run-promote", Label: "Backend", Command: "make go", Cwd: t.TempDir(), Shell: "/bin/sh", Kind: "service", Source: "ai", Status: domain.RunCompleted, Readiness: domain.ReadinessUnknown, CreatedAt: now, ExpectedPorts: []domain.ExpectedPort{{Port: 8080, Name: "HTTP"}}, Listeners: []domain.Listener{{Port: 9090, PID: 123}}, Env: map[string]string{"SECRET": "do-not-copy"}, StdoutPath: "/secret/stdout.log", StderrPath: "/secret/stderr.log", CombinedPath: "/secret/combined.log"}
	if err := m.Store().SaveRun(ctx, &run); err != nil {
		t.Fatal(err)
	}
	var first struct {
		Action  string                   `json:"action"`
		Command domain.CommandDefinition `json:"command"`
	}
	if status := request(t, srv.Client(), http.MethodPost, srv.URL+"/api/runs/"+run.ID+"/promote", map[string]any{"tags": []string{"internal"}}, &first); status != 201 || first.Action != "created" {
		t.Fatalf("status=%d first=%+v", status, first)
	}
	if len(first.Command.ExpectedPorts) != 1 || first.Command.ExpectedPorts[0].Port != 8080 || len(first.Command.Env) != 0 || first.Command.CreatedFromRunID != run.ID {
		t.Fatalf("unsafe promotion: %+v", first.Command)
	}
	var second struct {
		Action  string                   `json:"action"`
		Command domain.CommandDefinition `json:"command"`
	}
	if status := request(t, srv.Client(), http.MethodPost, srv.URL+"/api/runs/"+run.ID+"/promote", map[string]any{"expected_ports": []map[string]any{{"port": 7777}}}, &second); status != 200 || second.Action != "reused" || second.Command.ID != first.Command.ID {
		t.Fatalf("status=%d second=%+v", status, second)
	}
	commands, err := m.Store().Commands(ctx)
	if err != nil || len(commands) != 1 {
		t.Fatalf("commands=%v err=%v", commands, err)
	}
	linked, err := m.Store().Run(ctx, run.ID)
	if err != nil || linked.CommandDefinitionID != first.Command.ID {
		t.Fatalf("linked=%+v err=%v", linked, err)
	}
}

func TestCatalogApplyDryRunRepeatAndRollback(t *testing.T) {
	srv, m := testServer(t)
	root := t.TempDir()
	bundle := map[string]any{"dry_run": true, "project": map[string]any{"name": "Workspace", "root_path": root}, "collections": []map[string]any{{"key": "services", "name": "Services"}}, "commands": []map[string]any{{"key": "api", "name": "API", "command": "go run .", "cwd": root, "kind": "service", "collection_key": "services"}}, "stacks": []map[string]any{{"key": "all", "name": "All", "collection_key": "services", "command_keys": []string{"api"}}}}
	var dry store.CatalogApplyResult
	if status := request(t, srv.Client(), http.MethodPost, srv.URL+"/api/catalog/apply", bundle, &dry); status != 200 || !dry.DryRun || len(dry.Created) != 4 {
		t.Fatalf("status=%d dry=%+v", status, dry)
	}
	projects, _ := m.Store().Projects(context.Background())
	if len(projects) != 0 {
		t.Fatalf("dry run mutated: %v", projects)
	}
	bundle["dry_run"] = false
	var first store.CatalogApplyResult
	if status := request(t, srv.Client(), http.MethodPost, srv.URL+"/api/catalog/apply", bundle, &first); status != 200 || len(first.Created) != 4 {
		t.Fatalf("status=%d first=%+v", status, first)
	}
	var repeat store.CatalogApplyResult
	if status := request(t, srv.Client(), http.MethodPost, srv.URL+"/api/catalog/apply", bundle, &repeat); status != 200 || len(repeat.Reused) != 4 {
		t.Fatalf("status=%d repeat=%+v", status, repeat)
	}
	badRoot := t.TempDir()
	bad := map[string]any{"project": map[string]any{"name": "Bad", "root_path": badRoot}, "stacks": []map[string]any{{"key": "bad", "name": "Bad", "command_keys": []string{"missing"}}}}
	var conflict store.CatalogApplyResult
	if status := request(t, srv.Client(), http.MethodPost, srv.URL+"/api/catalog/apply", bad, &conflict); status != 409 || len(conflict.Conflicts) != 1 {
		t.Fatalf("status=%d conflict=%+v", status, conflict)
	}
	projects, _ = m.Store().Projects(context.Background())
	for _, p := range projects {
		if p.RootPath == badRoot {
			t.Fatal("rollback failed")
		}
	}
}

func TestDirectRunRejectsUnknownProject(t *testing.T) {
	srv, _ := testServer(t)
	var response map[string]any
	status := request(t, srv.Client(), http.MethodPost, srv.URL+"/api/runs", map[string]any{"command": "true", "cwd": t.TempDir(), "project_id": "missing"}, &response)
	if status != 400 {
		t.Fatalf("status=%d response=%v", status, response)
	}
}

func TestRuntimeReportsDiskAndStartIsRefusedWhenCritical(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	bus := events.New()
	// Eşikler gerçek diskin üstünde: veri dizini her zaman kritik sayılır, diski doldurmaya gerek kalmaz.
	manager := runtimepkg.NewManager(st, bus, runtimepkg.Config{DataDir: dir, StopGrace: 50 * time.Millisecond, DiskLowBytes: 1 << 63, DiskCriticalBytes: 1 << 62})
	controller := lifecycle.New(runtimeinstance.Record{InstanceID: "runtime-disk-test", PID: os.Getpid(), APIURL: "http://127.0.0.1:4242", StartedAt: time.Now().UTC()}, filepath.Join(dir, "test.db"), bus)
	srv := httptest.NewServer(New(manager, nil, WithRuntime(controller)))
	t.Cleanup(func() { srv.Close(); controller.Close(); manager.Close(); st.Close() })

	var info struct {
		Status string `json:"status"`
		Disk   struct {
			FreeBytes  uint64 `json:"free_bytes"`
			TotalBytes uint64 `json:"total_bytes"`
			Level      string `json:"level"`
		} `json:"disk"`
	}
	if status := request(t, srv.Client(), http.MethodGet, srv.URL+"/api/runtime", nil, &info); status != http.StatusOK || info.Status != "running" {
		t.Fatalf("status=%d info=%+v", status, info)
	}
	if info.Disk.Level != "critical" || info.Disk.TotalBytes == 0 || info.Disk.FreeBytes == 0 {
		t.Fatalf("disk=%+v", info.Disk)
	}

	var failure map[string]string
	status := request(t, srv.Client(), http.MethodPost, srv.URL+"/api/runs", map[string]any{"command": "true", "cwd": dir}, &failure)
	if status != http.StatusInsufficientStorage || !strings.HasPrefix(failure["error"], "disk is almost full (") || !strings.HasSuffix(failure["error"], "GB free); free space before starting new runs") {
		t.Fatalf("status=%d body=%v", status, failure)
	}
}

func TestRuntimeStatusMCPLeasesAndConfirmedShutdown(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	bus := events.New()
	manager := runtimepkg.NewManager(st, bus, runtimepkg.Config{DataDir: dir, StopGrace: 50 * time.Millisecond})
	controller := lifecycle.New(runtimeinstance.Record{InstanceID: "runtime-http-test", PID: os.Getpid(), APIURL: "http://127.0.0.1:4242", StartedAt: time.Now().UTC()}, filepath.Join(dir, "test.db"), bus)
	srv := httptest.NewServer(New(manager, nil, WithRuntime(controller)))
	t.Cleanup(func() { srv.Close(); controller.Close(); manager.Close(); st.Close() })

	var snapshot lifecycle.Snapshot
	if status := request(t, srv.Client(), http.MethodGet, srv.URL+"/api/runtime", nil, &snapshot); status != http.StatusOK || snapshot.Status != "running" || snapshot.MCP.Count != 0 {
		t.Fatalf("status=%d snapshot=%+v", status, snapshot)
	}
	var registration struct {
		Client lifecycle.MCPClient `json:"client"`
	}
	if status := request(t, srv.Client(), http.MethodPost, srv.URL+"/api/runtime/clients", map[string]any{"name": "Codex", "pid": os.Getpid()}, &registration); status != http.StatusCreated {
		t.Fatalf("registration status=%d", status)
	}
	if status := request(t, srv.Client(), http.MethodPost, srv.URL+"/api/runtime/clients/"+registration.Client.ID+"/heartbeat", nil, &map[string]any{}); status != http.StatusOK {
		t.Fatalf("heartbeat status=%d", status)
	}
	// Sunucu yeniden başlayınca kaydı kaybolan köprü ilk sinyaliyle geri gelir; adını söylemeyen istek gelmez.
	resume := func(name string) int {
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/runtime/clients/mcp_before-restart/heartbeat", nil)
		if name != "" {
			req.Header.Set("X-AgentShell-MCP-Client", name)
		}
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if status := resume(""); status != http.StatusNotFound {
		t.Fatalf("adsız sinyal=%d", status)
	}
	if status := resume("Claude Code"); status != http.StatusOK {
		t.Fatalf("yeniden bağlanma=%d", status)
	}
	if request(t, srv.Client(), http.MethodGet, srv.URL+"/api/runtime", nil, &snapshot); snapshot.MCP.Count != 2 {
		t.Fatalf("köprü geri gelmedi: %+v", snapshot.MCP)
	}
	controller.UnregisterMCP("mcp_before-restart")
	if status := request(t, srv.Client(), http.MethodGet, srv.URL+"/api/runtime", nil, &snapshot); status != http.StatusOK || snapshot.MCP.Count != 1 || snapshot.MCP.Clients[0].Name != "Codex" {
		t.Fatalf("status=%d snapshot=%+v", status, snapshot)
	}
	if status := request(t, srv.Client(), http.MethodPost, srv.URL+"/api/runtime/shutdown", map[string]any{"confirm": false}, &map[string]any{}); status != http.StatusBadRequest {
		t.Fatalf("unconfirmed shutdown status=%d", status)
	}
	if status := request(t, srv.Client(), http.MethodPost, srv.URL+"/api/runtime/shutdown", map[string]any{"confirm": true}, &map[string]any{}); status != http.StatusAccepted {
		t.Fatalf("confirmed shutdown status=%d", status)
	}
	if status := request(t, srv.Client(), http.MethodPost, srv.URL+"/api/runs", map[string]any{"command": "true", "cwd": dir}, &map[string]any{}); status != http.StatusServiceUnavailable {
		t.Fatalf("start while stopping status=%d", status)
	}
}

func TestCommandViewIgnoresWorktreeRuns(t *testing.T) {
	srv, m := testServer(t)
	client := srv.Client()
	var created map[string]any
	if status := request(t, client, http.MethodPost, srv.URL+"/api/commands", map[string]any{"name": "Service", "command": "sleep 30", "cwd": t.TempDir(), "kind": "service"}, &created); status != http.StatusCreated {
		t.Fatalf("create status=%d body=%v", status, created)
	}
	id := created["id"].(string)
	run, err := m.Start(context.Background(), domain.StartSpec{Command: "sleep 30", Cwd: t.TempDir(), CommandDefinitionID: id, Worktree: &domain.WorktreeRun{Path: "/tmp/worktree", Branch: "feature/x"}})
	if err != nil {
		t.Fatal(err)
	}
	var view map[string]any
	if status := request(t, client, http.MethodGet, srv.URL+"/api/commands/"+id, nil, &view); status != http.StatusOK {
		t.Fatalf("get status=%d", status)
	}
	var list []map[string]any
	if status := request(t, client, http.MethodGet, srv.URL+"/api/commands", nil, &list); status != http.StatusOK || len(list) != 1 {
		t.Fatalf("list status=%d value=%v", status, list)
	}
	for _, v := range []map[string]any{view, list[0]} {
		if v["status"] != "stopped" || v["active_run_id"] != nil {
			t.Fatalf("worktree run shown as main: %v", v)
		}
	}
	// Ana çalışma yok ama worktree çalışması varken launcher silinemez.
	var refused map[string]any
	if status := request(t, client, http.MethodDelete, srv.URL+"/api/commands/"+id, nil, &refused); status != http.StatusConflict {
		t.Fatalf("delete status=%d body=%v", status, refused)
	}
	request(t, client, http.MethodPost, srv.URL+"/api/runs/"+run.ID+"/stop", map[string]any{}, &map[string]any{})
}

func TestCommandWorktreeBlockSaveAndPatch(t *testing.T) {
	srv, _ := testServer(t)
	client := srv.Client()
	body := map[string]any{"name": "Service", "command": "sleep 30", "cwd": t.TempDir(), "kind": "service",
		"expected_ports": []map[string]any{{"port": 8081}},
		"worktree":       map[string]any{"ports": []map[string]any{}}}
	var response map[string]any
	if status := request(t, client, http.MethodPost, srv.URL+"/api/commands", body, &response); status != http.StatusBadRequest {
		t.Fatalf("empty ports on create status=%d body=%v", status, response)
	}
	body["worktree"] = map[string]any{"ports": []map[string]any{{"port": 8081, "env": "HTTP_PORT"}}}
	var created map[string]any
	if status := request(t, client, http.MethodPost, srv.URL+"/api/commands", body, &created); status != http.StatusCreated || created["worktree"] == nil {
		t.Fatalf("create status=%d body=%v", status, created)
	}
	url := srv.URL + "/api/commands/" + created["id"].(string)
	var renamed map[string]any
	if status := request(t, client, http.MethodPut, url, map[string]any{"name": "Renamed"}, &renamed); status != http.StatusOK || renamed["worktree"] == nil {
		t.Fatalf("omitted field status=%d body=%v", status, renamed)
	}
	var invalid map[string]any
	if status := request(t, client, http.MethodPut, url, map[string]any{"worktree": map[string]any{"ports": []map[string]any{{"port": 9999, "env": "HTTP_PORT"}}}}, &invalid); status != http.StatusBadRequest {
		t.Fatalf("unknown port status=%d body=%v", status, invalid)
	}
	var cleared map[string]any
	if status := request(t, client, http.MethodPut, url, map[string]any{"worktree": map[string]any{"ports": []map[string]any{}}}, &cleared); status != http.StatusOK || cleared["worktree"] != nil {
		t.Fatalf("clear status=%d body=%v", status, cleared)
	}
}
