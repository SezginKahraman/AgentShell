package mcpserver

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPServerPublishesAllToolsAndForwardsRun(t *testing.T) {
	var runBody map[string]any
	var projectBody map[string]any
	var runSource string
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/projects" && r.Method == http.MethodGet {
			_, _ = io.WriteString(w, `[{"id":"project-1","name":"Payments","root_path":"/tmp/payments"}]`)
			return
		}
		if r.URL.Path == "/api/projects" && r.Method == http.MethodPost {
			if err := json.NewDecoder(r.Body).Decode(&projectBody); err != nil {
				t.Errorf("decode project: %v", err)
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":"project-2","name":"Internal","root_path":"/tmp/internal"}`)
			return
		}
		if r.URL.Path == "/api/runs" && r.Method == http.MethodPost {
			runSource = r.Header.Get("X-AgentShell-MCP-Client")
			if err := json.NewDecoder(r.Body).Decode(&runBody); err != nil {
				t.Errorf("decode run: %v", err)
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":"run-mcp","status":"running"}`)
			return
		}
		http.NotFound(w, r)
	}))
	defer daemon.Close()

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	server, err := NewServer(Config{BaseURL: daemon.URL, Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	serverDone := make(chan error, 1)
	go func() { serverDone <- server.Run(ctx, serverTransport) }()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "test"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })

	names := map[string]bool{}
	for tool, listErr := range session.Tools(ctx, nil) {
		if listErr != nil {
			t.Fatal(listErr)
		}
		names[tool.Name] = true
		if (tool.Name == "promote_run" || tool.Name == "apply_catalog") && (tool.Annotations == nil || !tool.Annotations.IdempotentHint) {
			t.Errorf("tool %s must advertise idempotent behavior", tool.Name)
		}
		if !strings.Contains(tool.Description, "instead of a native terminal or shell") {
			t.Errorf("tool %s does not communicate AgentShell intent", tool.Name)
		}
		if tool.Name == "save_http_request" && (!strings.Contains(tool.Description, "body_templates") || !strings.Contains(tool.Description, "update_http_request")) {
			t.Errorf("tool %s should tell agents to add a named body template with update_http_request instead of duplicating a request", tool.Name)
		}
		if tool.Name == "update_http_request" && (!strings.Contains(tool.Description, "body_templates") || !strings.Contains(tool.Description, "save_http_request")) {
			t.Errorf("tool %s should tell agents to add a named body template instead of save_http_request a duplicate", tool.Name)
		}
	}
	if len(names) != 87 {
		t.Fatalf("published %d tools: %v", len(names), names)
	}
	for _, name := range []string{"search_marketplace", "describe_package", "install_package", "package_from_instance", "package_init", "package_validate", "package_test", "get_package_test", "package_pack", "get_install", "list_installed", "get_runtime", "list_ports", "shutdown_runtime", "run", "list_runs", "inspect_run", "get_logs", "stop_run", "restart_run", "get_workspace_context", "inspect_project", "list_projects", "save_project", "update_project", "delete_project", "list_collections", "save_collection", "update_collection", "delete_collection", "promote_run", "apply_catalog", "save_command", "start_command", "list_worktrees", "save_stack", "restart_stack", "list_environments", "update_environments", "list_checks", "save_check", "update_check", "delete_check", "run_check", "run_checks", "list_http_collections", "save_http_collection", "update_http_collection", "delete_http_collection", "save_http_request", "update_http_request", "delete_http_request", "run_http_request", "compare_http_request", "import_http_request", "import_http_collection", "import_postman_environment", "inspect_compose", "convert_command_to_docker", "recreate_command", "list_http_history", "list_agents", "list_work_items", "get_work_item", "get_work_item_timeline", "link_work_item", "update_work_item", "add_follow_up", "cancel_follow_up", "list_flows", "save_flow", "try_flow", "delete_flow", "post_to_lounge", "read_lounge", "read_lounge_page", "mark_lounge_done"} {
		if !names[name] {
			t.Errorf("missing tool %q", name)
		}
	}

	result, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "run",
		Arguments: map[string]any{
			"command":        "make go",
			"cwd":            "/tmp/project",
			"kind":           "task",
			"project_id":     "project-1",
			"expected_ports": []any{map[string]any{"port": 8080, "service": "http"}},
			"wait_for":       "spawn",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError {
		t.Fatalf("tool error: %#v", result.Content)
	}
	if runBody["command"] != "make go" || runBody["kind"] != "task" || runBody["project_id"] != "project-1" {
		t.Fatalf("run payload = %#v", runBody)
	}
	if _, exists := runBody["source"]; exists {
		t.Fatalf("run payload contains misleading source: %#v", runBody)
	}
	if runSource != "test-client" {
		t.Fatalf("run source header = %q, want test-client", runSource)
	}
	if _, exists := runBody["wait_for"]; exists {
		t.Fatalf("strict daemon payload contains wait_for: %#v", runBody)
	}

	projects, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "list_projects", Arguments: map[string]any{}})
	if err != nil || projects.IsError {
		t.Fatalf("list_projects: result=%#v err=%v", projects, err)
	}
	saved, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "save_project", Arguments: map[string]any{"name": "Internal", "root_path": "/tmp/internal"}})
	if err != nil || saved.IsError {
		t.Fatalf("save_project: result=%#v err=%v", saved, err)
	}
	if projectBody["name"] != "Internal" || projectBody["root_path"] != "/tmp/internal" || len(projectBody) != 2 {
		t.Fatalf("save_project payload = %#v", projectBody)
	}
}

func TestMCPRevision3CatalogToolsForwardStrictPayloads(t *testing.T) {
	type request struct {
		Method string
		Path   string
		Query  string
		Body   map[string]any
	}
	var requests []request
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		var body map[string]any
		if r.Body != nil && r.ContentLength != 0 {
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode %s %s: %v", r.Method, r.URL.Path, err)
			}
		}
		requests = append(requests, request{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Body: body})
		if r.Method == http.MethodGet && r.URL.Path == "/api/collections/col-1" {
			_, _ = io.WriteString(w, `{"id":"col-1","project_id":"project-1","name":"Old","sort_order":1}`)
			return
		}
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer daemon.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	server, err := NewServer(Config{BaseURL: daemon.URL})
	if err != nil {
		t.Fatal(err)
	}
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	go func() { _ = server.Run(ctx, serverTransport) }()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "test"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	calls := []*mcp.CallToolParams{
		{Name: "list_collections", Arguments: map[string]any{"project_id": "project-1"}},
		{Name: "save_collection", Arguments: map[string]any{"project_id": "project-1", "name": "Services", "sort_order": 2}},
		{Name: "update_collection", Arguments: map[string]any{"id": "col-1", "name": "Internal", "parent_id": ""}},
		{Name: "delete_collection", Arguments: map[string]any{"id": "col-2"}},
		{Name: "promote_run", Arguments: map[string]any{"run_id": "run-1", "name": "API", "kind": "service", "expected_ports": []any{map[string]any{"port": 8080, "protocol": "tcp", "service": "http"}}}},
		{Name: "apply_catalog", Arguments: map[string]any{
			"dry_run":     true,
			"project":     map[string]any{"name": "Internal", "root_path": "/tmp/internal"},
			"collections": []any{map[string]any{"key": "services", "name": "Services"}},
			"commands":    []any{map[string]any{"key": "api", "name": "API", "command": "make go", "cwd": "/tmp/internal/api", "kind": "service", "collection_key": "services", "expected_ports": []any{map[string]any{"port": 8080, "service": "http"}}, "parameters": []any{map[string]any{"key": "token", "label": "Token", "type": "secret", "required": true, "binding": "stdin"}}}},
			"stacks":      []any{map[string]any{"key": "all", "name": "Internal", "command_keys": []any{"api"}}},
		}},
		{Name: "save_command", Arguments: map[string]any{"name": "Vault", "command": "vault operator unseal -", "cwd": "/tmp/internal", "kind": "task", "parameters": []any{map[string]any{"key": "unseal_key", "label": "Vault key", "type": "secret", "required": true, "binding": "stdin"}}}},
		{Name: "start_command", Arguments: map[string]any{"id": "command-param", "parameters": map[string]any{"unseal_key": "one-shot-only"}}},
		{Name: "start_stack", Arguments: map[string]any{"id": "stack-1", "command_ids": []any{"command-1", "command-2"}, "parameters": map[string]any{"command-2": map[string]any{"token": "transient-only"}}, "environment": "prod"}},
	}
	for _, call := range calls {
		result, callErr := session.CallTool(ctx, call)
		if callErr != nil || result.IsError {
			t.Fatalf("%s result=%#v err=%v", call.Name, result, callErr)
		}
	}

	wantRequests := []struct{ method, path string }{
		{http.MethodGet, "/api/collections"},
		{http.MethodPost, "/api/collections"},
		{http.MethodGet, "/api/collections/col-1"},
		{http.MethodPut, "/api/collections/col-1"},
		{http.MethodDelete, "/api/collections/col-2"},
		{http.MethodPost, "/api/runs/run-1/promote"},
		{http.MethodPost, "/api/catalog/apply"},
		{http.MethodPost, "/api/commands"},
		{http.MethodPost, "/api/commands/command-param/start"},
		{http.MethodPost, "/api/stacks/stack-1/start"},
	}
	if len(requests) != len(wantRequests) {
		t.Fatalf("requests = %#v", requests)
	}
	for i, want := range wantRequests {
		if requests[i].Method != want.method || requests[i].Path != want.path {
			t.Errorf("request[%d] = %s %s, want %s %s", i, requests[i].Method, requests[i].Path, want.method, want.path)
		}
	}
	if requests[0].Query != "project_id=project-1" {
		t.Errorf("collection query = %q", requests[0].Query)
	}
	updated := requests[3].Body
	if updated["name"] != "Internal" || updated["project_id"] != "project-1" || updated["parent_id"] != "" || updated["sort_order"] != float64(1) || len(updated) != 4 {
		t.Errorf("strict update collection payload = %#v", updated)
	}
	promote := requests[5].Body
	if _, exists := promote["run_id"]; exists {
		t.Errorf("promote payload leaked run_id: %#v", promote)
	}
	if promote["expected_ports"].([]any)[0].(map[string]any)["service"] != "http" {
		t.Errorf("promote payload lost service: %#v", promote)
	}
	apply := requests[6].Body
	command := apply["commands"].([]any)[0].(map[string]any)
	if command["expected_ports"].([]any)[0].(map[string]any)["service"] != "http" {
		t.Errorf("apply payload lost service: %#v", apply)
	}
	if command["parameters"].([]any)[0].(map[string]any)["binding"] != "stdin" {
		t.Errorf("apply payload lost parameter schema: %#v", apply)
	}
	savedCommand := requests[7].Body
	if savedCommand["parameters"].([]any)[0].(map[string]any)["binding"] != "stdin" {
		t.Errorf("save_command parameter schema = %#v", savedCommand)
	}
	startCommand := requests[8].Body
	if startCommand["parameters"].(map[string]any)["unseal_key"] != "one-shot-only" {
		t.Errorf("start_command transient parameters = %#v", startCommand)
	}
	start := requests[9].Body
	if ids, ok := start["command_ids"].([]any); !ok || len(ids) != 2 || ids[1] != "command-2" {
		t.Errorf("start_stack subset payload = %#v", start)
	}
	if start["parameters"].(map[string]any)["command-2"].(map[string]any)["token"] != "transient-only" {
		t.Errorf("start_stack transient parameters = %#v", start)
	}
	if start["environment"] != "prod" {
		t.Errorf("start_stack environment = %#v", start)
	}
}

func TestApplyCatalogValidationStopsUnknownReferences(t *testing.T) {
	called := false
	daemon := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
	defer daemon.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	server, _ := NewServer(Config{BaseURL: daemon.URL})
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	go func() { _ = server.Run(ctx, serverTransport) }()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "test"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "apply_catalog", Arguments: map[string]any{
		"project":  map[string]any{"name": "P", "root_path": "/tmp/p"},
		"commands": []any{map[string]any{"key": "api", "name": "API", "command": "make go", "cwd": "/tmp/p", "kind": "service", "collection_key": "missing"}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !result.IsError || called {
		t.Fatalf("result.IsError=%v daemonCalled=%v", result.IsError, called)
	}
}

func TestGetWorkspaceContextUsesOnlyConfiguredCanonicalRoot(t *testing.T) {
	root := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	server, err := NewServer(Config{WorkspaceRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	go func() { _ = server.Run(ctx, serverTransport) }()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "test"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "get_workspace_context", Arguments: map[string]any{}})
	if err != nil || result.IsError {
		t.Fatalf("result=%#v err=%v", result, err)
	}
	structured, ok := result.StructuredContent.(map[string]any)
	if !ok || structured["configured"] != true {
		t.Fatalf("workspace context = %#v", result.StructuredContent)
	}
	actual, _ := structured["root"].(string)
	actualInfo, actualErr := os.Stat(actual)
	wantInfo, wantErr := os.Stat(root)
	if actualErr != nil || wantErr != nil || !os.SameFile(actualInfo, wantInfo) {
		t.Fatalf("workspace root = %q, want same directory as %q", actual, root)
	}
}

func TestMCPRunValidationStopsBeforeDaemon(t *testing.T) {
	called := false
	daemon := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
	defer daemon.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	server, _ := NewServer(Config{BaseURL: daemon.URL})
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	go func() { _ = server.Run(ctx, serverTransport) }()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "test"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "run", Arguments: map[string]any{"command": "make go", "cwd": "relative/path"}})
	if err != nil {
		t.Fatal(err)
	}
	if !result.IsError || called {
		t.Fatalf("result.IsError=%v daemonCalled=%v", result.IsError, called)
	}
}

func TestMCPShutdownRequiresExplicitConfirmation(t *testing.T) {
	called := false
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/runtime/shutdown" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		called = true
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, `{"status":"shutting_down"}`)
	}))
	defer daemon.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	server, _ := NewServer(Config{BaseURL: daemon.URL})
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	go func() { _ = server.Run(ctx, serverTransport) }()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "test"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "shutdown_runtime", Arguments: map[string]any{"confirm": false}})
	if err != nil {
		t.Fatal(err)
	}
	if !result.IsError || called {
		t.Fatalf("unconfirmed result.IsError=%v called=%v", result.IsError, called)
	}
	result, err = session.CallTool(ctx, &mcp.CallToolParams{Name: "shutdown_runtime", Arguments: map[string]any{"confirm": true}})
	if err != nil || result.IsError || !called {
		t.Fatalf("confirmed result=%#v called=%v err=%v", result, called, err)
	}
}

func TestMCPEnvironmentToolsKeepQueryOutOfPath(t *testing.T) {
	var seen []string
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		seen = append(seen, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
		_, _ = io.WriteString(w, `{"names":["local"],"keys":[],"values":{}}`)
	}))
	defer daemon.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	server, err := NewServer(Config{BaseURL: daemon.URL})
	if err != nil {
		t.Fatal(err)
	}
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	go func() { _ = server.Run(ctx, serverTransport) }()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "test"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	for _, call := range []*mcp.CallToolParams{
		{Name: "list_environments", Arguments: map[string]any{}},
		{Name: "update_environments", Arguments: map[string]any{"names": []any{"local"}}},
		{Name: "get_workspace_context", Arguments: map[string]any{}},
		{Name: "list_http_collections", Arguments: map[string]any{}},
	} {
		result, err := session.CallTool(ctx, call)
		if err != nil || result.IsError {
			t.Fatalf("%s result=%#v err=%v", call.Name, result, err)
		}
	}
	joined := strings.Join(seen, "\n")
	for _, want := range []string{
		"GET /api/environments?redact_secrets=1",
		"PUT /api/environments?redact_secrets=1",
		"GET /api/http-collections?omit_result_body=1",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %s in %s", want, joined)
		}
	}
	if strings.Contains(joined, "%3F") {
		t.Fatalf("query escaped into path: %s", joined)
	}
}

func TestListAgentsTool(t *testing.T) {
	var gotPath, gotQuery string
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery = r.URL.Path, r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"agents":[{"id":"s1","title":"HOT-1 yatak tipi","state":"working","effective_state":"working","branch":"feature/HOT-1","work_item":"HOT-1"}]}`)
	}))
	t.Cleanup(daemon.Close)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	server, err := NewServer(Config{BaseURL: daemon.URL})
	if err != nil {
		t.Fatal(err)
	}
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	go func() { _ = server.Run(ctx, serverTransport) }()
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "test"}, nil).Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })

	result := callTool(t, session, "list_agents", map[string]any{"include_ended": true, "limit": 20})
	if result.IsError {
		t.Fatalf("list_agents failed: %#v", result.Content)
	}
	if gotPath != "/api/agents" || gotQuery != "include_ended=true&limit=20" {
		t.Fatalf("daemon request = %s ?%s", gotPath, gotQuery)
	}
	structured, _ := json.Marshal(result.StructuredContent)
	if !strings.Contains(string(structured), "HOT-1 yatak tipi") {
		t.Fatalf("sonuç aynen geçirilmedi: %s", structured)
	}

	// Parametresiz çağrı sorgu eklemez; sınır dışı limit daemon'a gitmeden reddedilir.
	callTool(t, session, "list_agents", map[string]any{})
	if gotQuery != "" {
		t.Errorf("parametresiz çağrı sorgu gönderdi: %q", gotQuery)
	}
	gotPath = ""
	if bad := callTool(t, session, "list_agents", map[string]any{"limit": 0}); !bad.IsError || gotPath != "" {
		t.Errorf("limit 0 reddedilmeli (isError=%v, path=%q)", bad.IsError, gotPath)
	}
	desc := toolDescriptions(t, session)["list_agents"]
	if !strings.Contains(desc, "who works on what") || !strings.Contains(desc, "state") {
		t.Errorf("description = %q", desc)
	}
}

func workItemToolSession(t *testing.T, requests *[]string, reply string) *mcp.ClientSession {
	t.Helper()
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*requests = append(*requests, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, reply)
	}))
	t.Cleanup(daemon.Close)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	server, err := NewServer(Config{BaseURL: daemon.URL})
	if err != nil {
		t.Fatal(err)
	}
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	go func() { _ = server.Run(ctx, serverTransport) }()
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "test"}, nil).Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func TestWorkItemReadTools(t *testing.T) {
	var requests []string
	session := workItemToolSession(t, &requests, `{"groups":[],"unlinked":[],"entries":[],"item":{"key":"HOT-1"}}`)

	if result := callTool(t, session, "list_work_items", map[string]any{}); result.IsError {
		t.Fatalf("list_work_items: %#v", result.Content)
	}
	if result := callTool(t, session, "get_work_item", map[string]any{"key": "HOT-41156"}); result.IsError {
		t.Fatalf("get_work_item: %#v", result.Content)
	}
	if result := callTool(t, session, "get_work_item_timeline", map[string]any{"key": "HOT-41156", "limit": 20}); result.IsError {
		t.Fatalf("get_work_item_timeline: %#v", result.Content)
	}
	callTool(t, session, "get_work_item_timeline", map[string]any{"key": "HOT-2"})
	want := []string{
		"GET /api/work-items?",
		"GET /api/work-items/HOT-41156?",
		"GET /api/work-items/HOT-41156/timeline?limit=20&milestones=1",
		"GET /api/work-items/HOT-2/timeline?milestones=1",
	}
	if strings.Join(requests, "\n") != strings.Join(want, "\n") {
		t.Fatalf("daemon requests = %q", requests)
	}

	// Geçersiz anahtar ve sınır dışı limit daemon'a gitmeden reddedilir.
	requests = nil
	for _, args := range []map[string]any{{"key": "HOT-1/../x"}, {"key": ""}, {"key": "HOT-1", "limit": 0}, {"key": "HOT-1", "limit": 201}} {
		if bad := callTool(t, session, "get_work_item_timeline", args); !bad.IsError {
			t.Errorf("%v reddedilmeli", args)
		}
	}
	if bad := callTool(t, session, "get_work_item", map[string]any{"key": "../etc"}); !bad.IsError || len(requests) != 0 {
		t.Errorf("geçersiz anahtar daemon'a gitti: %v", requests)
	}
	descriptions := toolDescriptions(t, session)
	if !strings.Contains(descriptions["get_work_item_timeline"], "Plain activity events are left out") {
		t.Errorf("timeline açıklaması: %q", descriptions["get_work_item_timeline"])
	}
}

func TestLinkWorkItemOnlyAcknowledges(t *testing.T) {
	var requests []string
	session := workItemToolSession(t, &requests, `{}`)
	for tool := range session.Tools(context.Background(), nil) {
		if tool.Name == "link_work_item" && (tool.Annotations == nil || tool.Annotations.ReadOnlyHint) {
			t.Errorf("link_work_item salt okunur işaretlenmemeli: %+v", tool.Annotations)
		}
		if tool.Name == "list_work_items" && (tool.Annotations == nil || !tool.Annotations.ReadOnlyHint) {
			t.Errorf("list_work_items salt okunur olmalı")
		}
	}
	for _, key := range []string{"HOT-41156", ""} {
		result := callTool(t, session, "link_work_item", map[string]any{"key": key})
		if result.IsError {
			t.Fatalf("link_work_item(%q): %#v", key, result.Content)
		}
		structured, _ := json.Marshal(result.StructuredContent)
		if !strings.Contains(string(structured), "Bağlantı isteği alındı; bu sohbet AgentShell'de takipteyse maddeye bağlanır.") {
			t.Fatalf("yanıt: %s", structured)
		}
	}
	if bad := callTool(t, session, "link_work_item", map[string]any{"key": "not-a-key"}); !bad.IsError {
		t.Error("geçersiz anahtar reddedilmeli")
	}
	if len(requests) != 0 {
		t.Fatalf("link_work_item hiçbir daemon ucunu çağırmamalı: %v", requests)
	}
}

func TestMCPUpdateWorkItemReturnsUpdateID(t *testing.T) {
	var requests []string
	var bodies []map[string]any
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		requests = append(requests, r.Method+" "+r.URL.Path)
		bodies = append(bodies, body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"key":"HOT-38017","update_id":42,"summary":"Durum güncellendi","record":{"status_note":"Testte","next_step":"","blocked_by":"","open_points":"","details":""},"refs":[]}`)
	}))
	t.Cleanup(daemon.Close)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	server, err := NewServer(Config{BaseURL: daemon.URL})
	if err != nil {
		t.Fatal(err)
	}
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	go func() { _ = server.Run(ctx, serverTransport) }()
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "test"}, nil).Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })

	result := callTool(t, session, "update_work_item", map[string]any{
		"key": "HOT-38017", "status_note": "Testte", "next_step": "", "blocked": false,
		"add_refs": []any{map[string]any{"url": "https://jira/HOT-38017", "label": "Jira", "kind": "jira"}}, "remove_refs": []any{"https://eski"},
	})
	if result.IsError {
		t.Fatalf("update_work_item: %#v", result.Content)
	}
	structured, _ := json.Marshal(result.StructuredContent)
	if !strings.Contains(string(structured), `"update_id":42`) || !strings.Contains(string(structured), "Testte") {
		t.Fatalf("yanıt update_id ve kaydı taşımalı: %s", structured)
	}
	// Claude Code'un gördüğü içerik bloğu da aynı JSON'u taşır (çalışma zamanı update_id'yi buradan okur).
	var text string
	for _, c := range result.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			text += tc.Text
		}
	}
	if !strings.Contains(text, `"update_id":42`) {
		t.Fatalf("içerik bloğu: %q", text)
	}
	if len(requests) != 1 || requests[0] != "POST /api/work-items/HOT-38017/agent-update" {
		t.Fatalf("istek = %v", requests)
	}
	body := bodies[0]
	// Verilen alanlar gider (boş metin ve false dahil), verilmeyenler gitmez, konuşma kimliği yoktur.
	if body["status_note"] != "Testte" || body["next_step"] != "" || body["blocked"] != false {
		t.Errorf("gövde = %v", body)
	}
	for _, absent := range []string{"title", "details", "open_points", "blocked_by", "blocked_reason", "session_id", "key"} {
		if _, has := body[absent]; has {
			t.Errorf("%s gönderilmemeli: %v", absent, body)
		}
	}
	refs, _ := body["add_refs"].([]any)
	if len(refs) != 1 || refs[0].(map[string]any)["url"] != "https://jira/HOT-38017" || body["remove_refs"] == nil {
		t.Errorf("linkler = %v", body)
	}
	// Geçersiz girdi daemon'a gitmeden reddedilir.
	requests = nil
	for _, args := range []map[string]any{
		{"key": "bozuk"}, {"key": "HOT-1", "add_refs": []any{map[string]any{"url": " "}}},
		{"key": "HOT-1", "add_refs": []any{map[string]any{"url": "u", "kind": "başka"}}}, {"key": "HOT-1", "details": strings.Repeat("x", 50001)},
	} {
		if bad := callTool(t, session, "update_work_item", args); !bad.IsError {
			t.Errorf("%v reddedilmeli", args)
		}
	}
	if len(requests) != 0 {
		t.Errorf("geçersiz girdi daemon'a gitti: %v", requests)
	}
	tools := toolDescriptions(t, session)
	if desc := tools["update_work_item"]; !strings.Contains(desc, "get_work_item") || !strings.Contains(desc, "Türkçe") || !strings.Contains(desc, "~/notes/takip/maddeler/<KEY> *.md") || !strings.Contains(desc, "kişi adlarını kopyalama") {
		t.Errorf("açıklama: %q", desc)
	}
	// update_work_item salt okunur değil.
	for tool := range session.Tools(context.Background(), nil) {
		if tool.Name == "update_work_item" && (tool.Annotations == nil || tool.Annotations.ReadOnlyHint) {
			t.Errorf("update_work_item salt okunur olmamalı")
		}
	}
}

// Daemon yanıtında warning varsa model onu JSON'dan ayrı bir metin satırı olarak da görür; JSON bloğu ilk blok kalır (çalışma zamanı update_id'yi oradan okur).
func TestMCPUpdateWorkItemAddsWarningLine(t *testing.T) {
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"key":"HOT-6","update_id":7,"summary":"Durum güncellendi","warning":"Jira durumu bilinmiyor, jira_get_issue(HOT-6) çağır"}`)
	}))
	t.Cleanup(daemon.Close)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	server, err := NewServer(Config{BaseURL: daemon.URL})
	if err != nil {
		t.Fatal(err)
	}
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	go func() { _ = server.Run(ctx, serverTransport) }()
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "test"}, nil).Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	result := callTool(t, session, "update_work_item", map[string]any{"key": "HOT-6", "status_note": "x"})
	if result.IsError || len(result.Content) != 2 {
		t.Fatalf("iki blok beklenir: %#v", result.Content)
	}
	first, _ := result.Content[0].(*mcp.TextContent)
	second, _ := result.Content[1].(*mcp.TextContent)
	if first == nil || !strings.HasPrefix(first.Text, "{") || !strings.Contains(first.Text, `"update_id":7`) {
		t.Fatalf("ilk blok JSON olmalı: %#v", result.Content[0])
	}
	if second == nil || second.Text != "Uyarı: Jira durumu bilinmiyor, jira_get_issue(HOT-6) çağır" {
		t.Fatalf("uyarı satırı: %#v", result.Content[1])
	}
}

// list_work_items süzgeçleri GET /api/work-items sorgu parametreleri olarak gider; geçersiz değer daemon'a gitmeden reddedilir.
func TestMCPListWorkItemsFiltersBecomeQueryParameters(t *testing.T) {
	var queries []string
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.RawQuery)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"groups":[],"unlinked":[],"waiting_count":0,"sprints":[]}`)
	}))
	t.Cleanup(daemon.Close)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	server, err := NewServer(Config{BaseURL: daemon.URL})
	if err != nil {
		t.Fatal(err)
	}
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	go func() { _ = server.Run(ctx, serverTransport) }()
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "test"}, nil).Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	if result := callTool(t, session, "list_work_items", map[string]any{}); result.IsError {
		t.Fatalf("süzgeçsiz: %#v", result.Content)
	}
	args := map[string]any{"sprint": "2026-12", "phase": "testing", "started_from": "2026-12-01", "started_to": "2026-12-31", "done_from": "2026-12-02", "done_to": "2026-12-30", "blocked_in": "2026-12"}
	if result := callTool(t, session, "list_work_items", args); result.IsError {
		t.Fatalf("süzgeçli: %#v", result.Content)
	}
	if queries[0] != "" {
		t.Errorf("süzgeçsiz sorgu boş olmalı: %q", queries[0])
	}
	for _, want := range []string{"sprint=2026-12", "phase=testing", "started_from=2026-12-01", "started_to=2026-12-31", "done_from=2026-12-02", "done_to=2026-12-30", "blocked_in=2026-12"} {
		if !strings.Contains(queries[1], want) {
			t.Errorf("sorgu %q içinde %s yok", queries[1], want)
		}
	}
	calls := len(queries)
	for _, bad := range []map[string]any{{"sprint": "nisan"}, {"phase": "bitti"}, {"started_from": "dun"}, {"blocked_in": "2026-13"}} {
		if result := callTool(t, session, "list_work_items", bad); !result.IsError {
			t.Errorf("%v reddedilmeli", bad)
		}
	}
	if len(queries) != calls {
		t.Errorf("geçersiz çağrı daemon'a gitmemeli")
	}
	if result := callTool(t, session, "list_work_items", map[string]any{"sprint": "current"}); result.IsError || !strings.Contains(queries[len(queries)-1], "sprint=current") {
		t.Errorf("current: %v", queries)
	}
}

// jira_status ve jira_status_category daemon'a gider; 60 karakterden uzun durum ve geçersiz kategori daemon'a gitmeden reddedilir.
func TestMCPUpdateWorkItemJiraStatusFields(t *testing.T) {
	var bodies []map[string]any
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		bodies = append(bodies, body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"key":"HOT-6","update_id":0,"summary":"","jira_status":"Backlog"}`)
	}))
	t.Cleanup(daemon.Close)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	server, err := NewServer(Config{BaseURL: daemon.URL})
	if err != nil {
		t.Fatal(err)
	}
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	go func() { _ = server.Run(ctx, serverTransport) }()
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "test"}, nil).Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	if result := callTool(t, session, "update_work_item", map[string]any{"key": "HOT-6", "jira_status": "Backlog", "jira_status_category": "todo"}); result.IsError {
		t.Fatalf("geçerli: %#v", result.Content)
	}
	if len(bodies) != 1 || bodies[0]["jira_status"] != "Backlog" || bodies[0]["jira_status_category"] != "todo" {
		t.Fatalf("gövde: %v", bodies)
	}
	for name, args := range map[string]map[string]any{
		"uzun durum": {"key": "HOT-6", "jira_status": strings.Repeat("x", 61)}, "kategori": {"key": "HOT-6", "jira_status": "Done", "jira_status_category": "bitti"},
	} {
		if result := callTool(t, session, "update_work_item", args); !result.IsError {
			t.Errorf("%s reddedilmeli", name)
		}
	}
	if len(bodies) != 1 {
		t.Errorf("geçersiz çağrı daemon'a gitmemeli: %d", len(bodies))
	}
	tools := map[string]string{}
	list, _ := session.ListTools(ctx, nil)
	for _, tool := range list.Tools {
		tools[tool.Name] = tool.Description
	}
	if desc := tools["update_work_item"]; !strings.Contains(desc, "jira_status") || !strings.Contains(desc, "asla tahmin etme") {
		t.Errorf("açıklama: %q", desc)
	}
}

// update_work_item live_at'i (canlıya çıkış) done_at'ten (Jira Done) ayrı taşır ve doğrular; list_work_items live_from/live_to süzgecini sorguya çevirir; açıklamalar iki alanı ayırır.
func TestMCPLiveAtIsSeparateFromDoneAt(t *testing.T) {
	var bodies []map[string]any
	var queries []string
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		if r.Method == http.MethodPost {
			bodies = append(bodies, body)
		} else {
			queries = append(queries, r.URL.RawQuery)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"key":"HOT-6","update_id":0,"summary":"","groups":[],"unlinked":[],"waiting_count":0,"sprints":[]}`)
	}))
	t.Cleanup(daemon.Close)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	server, err := NewServer(Config{BaseURL: daemon.URL})
	if err != nil {
		t.Fatal(err)
	}
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	go func() { _ = server.Run(ctx, serverTransport) }()
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "test"}, nil).Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	if result := callTool(t, session, "update_work_item", map[string]any{"key": "HOT-6", "live_at": "2026-12-08", "done_at": "2026-12-09T08:00:00Z"}); result.IsError {
		t.Fatalf("geçerli: %#v", result.Content)
	}
	if len(bodies) != 1 || bodies[0]["live_at"] != "2026-12-08" || bodies[0]["done_at"] != "2026-12-09T08:00:00Z" {
		t.Fatalf("gövde: %v", bodies)
	}
	// Yalnız live_at gönderilirse done_at gitmez; boş metin (temizleme) gider.
	callTool(t, session, "update_work_item", map[string]any{"key": "HOT-6", "live_at": ""})
	if _, hasDone := bodies[1]["done_at"]; hasDone || bodies[1]["live_at"] != "" {
		t.Errorf("yalnız live_at: %v", bodies[1])
	}
	for name, args := range map[string]map[string]any{"bozuk": {"key": "HOT-6", "live_at": "dün"}, "uzun": {"key": "HOT-6", "live_at": "2026-12-08T25:00:00"}} {
		if result := callTool(t, session, "update_work_item", args); !result.IsError {
			t.Errorf("%s reddedilmeli", name)
		}
	}
	if len(bodies) != 2 {
		t.Errorf("geçersiz çağrı daemon'a gitmemeli: %d", len(bodies))
	}
	if result := callTool(t, session, "list_work_items", map[string]any{"live_from": "2026-12-01", "live_to": "2026-12-31"}); result.IsError {
		t.Fatalf("list: %#v", result.Content)
	}
	if len(queries) != 1 || !strings.Contains(queries[0], "live_from=2026-12-01") || !strings.Contains(queries[0], "live_to=2026-12-31") {
		t.Errorf("sorgu: %v", queries)
	}
	if result := callTool(t, session, "list_work_items", map[string]any{"live_from": "dün"}); !result.IsError {
		t.Error("geçersiz live_from reddedilmeli")
	}
	tools := map[string]string{}
	list, _ := session.ListTools(ctx, nil)
	for _, tool := range list.Tools {
		tools[tool.Name] = tool.Description
	}
	update := tools["update_work_item"]
	for _, want := range []string{"live_at", "canlıya (prod) çıktığı gün", "done_at Jira Done günü", "resolutiondate", "ayrı alanlardır"} {
		if !strings.Contains(update, want) {
			t.Errorf("update_work_item açıklamasında %q yok", want)
		}
	}
	if get := tools["get_work_item"]; !strings.Contains(get, "live_at") || !strings.Contains(get, "live_explicit") || !strings.Contains(get, "never merged") {
		t.Errorf("get_work_item açıklaması: %q", get)
	}
	if listDesc := tools["list_work_items"]; !strings.Contains(listDesc, "record edits alone do not count") || !strings.Contains(listDesc, "work interval (start to Jira Done, else live date)") {
		t.Errorf("sprint üyelik açıklaması: %q", listDesc)
	}
	if listDesc := tools["list_work_items"]; !strings.Contains(listDesc, "live_from / live_to") || !strings.Contains(listDesc, "live_at") {
		t.Errorf("list_work_items açıklaması: %q", listDesc)
	}
}

// update_work_item add_refs depends_on (boş dizi dahil), type, color, icon ve step ref daemon'a gider; geçersiz renk ve simge adları sayan bir hata verir ve daemon'a gitmez.
func TestMCPRefDependenciesStylesAndStepRefs(t *testing.T) {
	var bodies []map[string]any
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		bodies = append(bodies, body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"key":"HOT-6","update_id":0,"summary":""}`)
	}))
	t.Cleanup(daemon.Close)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	server, err := NewServer(Config{BaseURL: daemon.URL})
	if err != nil {
		t.Fatal(err)
	}
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	go func() { _ = server.Run(ctx, serverTransport) }()
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "test"}, nil).Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	args := map[string]any{"key": "HOT-6",
		"add_refs": []any{
			map[string]any{"url": "https://jira/DEV-1", "label": "DEV-1", "kind": "jira", "type": "SQL Request", "color": "amber", "icon": "db"},
			map[string]any{"label": "Deployment", "kind": "external", "type": "Deployment", "depends_on": []any{"DEV-1"}},
			map[string]any{"url": "https://jira/DEV-2", "label": "DEV-2", "kind": "jira", "depends_on": []any{}},
		},
		"steps": []any{map[string]any{"title": "SQL Request 1", "status": "done", "ref": "DEV-1"}},
	}
	if result := callTool(t, session, "update_work_item", args); result.IsError {
		t.Fatalf("geçerli: %#v", result.Content)
	}
	refs := bodies[0]["add_refs"].([]any)
	first, second, third := refs[0].(map[string]any), refs[1].(map[string]any), refs[2].(map[string]any)
	if first["type"] != "SQL Request" || first["color"] != "amber" || first["icon"] != "db" {
		t.Errorf("stil: %v", first)
	}
	if deps, ok := second["depends_on"].([]any); !ok || len(deps) != 1 || deps[0] != "DEV-1" {
		t.Errorf("depends_on: %v", second)
	}
	// Boş dizi gönderilir (temizler); hiç verilmeyen alan gitmez.
	if deps, ok := third["depends_on"].([]any); !ok || len(deps) != 0 {
		t.Errorf("boş dizi gitmeli: %v", third)
	}
	if _, has := first["depends_on"]; has {
		t.Errorf("verilmeyen depends_on gitmemeli: %v", first)
	}
	if step := bodies[0]["steps"].([]any)[0].(map[string]any); step["ref"] != "DEV-1" {
		t.Errorf("adım ref: %v", step)
	}
	calls := len(bodies)
	for name, tc := range map[string]struct {
		ref  map[string]any
		want string
	}{
		"hex":   {map[string]any{"url": "https://x/1", "label": "x", "color": "#fff"}, "blue, green, orange, purple, red, grey, teal, amber, pink, indigo"},
		"renk":  {map[string]any{"url": "https://x/1", "label": "x", "color": "magenta"}, "hex yok"},
		"simge": {map[string]any{"url": "https://x/1", "label": "x", "icon": "star"}, "db, rocket, test, bug, doc, link, flag, lock, clock"},
		"tür":   {map[string]any{"url": "https://x/1", "label": "x", "type": strings.Repeat("t", 41)}, "en çok 40"},
	} {
		result := callTool(t, session, "update_work_item", map[string]any{"key": "HOT-6", "add_refs": []any{tc.ref}})
		if !result.IsError {
			t.Errorf("%s reddedilmeli", name)
			continue
		}
		text := ""
		for _, c := range result.Content {
			if tc, ok := c.(*mcp.TextContent); ok {
				text += tc.Text
			}
		}
		if !strings.Contains(text, tc.want) {
			t.Errorf("%s: hata %q içinde %q yok", name, text, tc.want)
		}
	}
	if len(bodies) != calls {
		t.Errorf("geçersiz çağrı daemon'a gitmemeli: %d", len(bodies)-calls)
	}
	tools := map[string]string{}
	list, _ := session.ListTools(ctx, nil)
	for _, tool := range list.Tools {
		tools[tool.Name] = tool.Description
	}
	update := tools["update_work_item"]
	for _, want := range []string{"depends_on", "SQL Request 1 → deployment → SQL Request 2", "step ref", "kind=external", "kind=build", "süs için değil", "Deployment"} {
		if !strings.Contains(update, want) {
			t.Errorf("update_work_item açıklamasında %q yok", want)
		}
	}
	if get := tools["get_work_item"]; !strings.Contains(get, "depends_on") || !strings.Contains(get, "`ref`") {
		t.Errorf("get_work_item açıklaması: %q", get)
	}
}

// clear_fields daemon'a gider, geçersiz ad ve "hem değer hem temizleme" daemon'a gitmeden reddedilir; açıklama "verilmeyen alan korunur" kuralını ve çözüm kurallarını söyler.
func TestMCPRefClearFieldsAndUpsertGuidance(t *testing.T) {
	var bodies []map[string]any
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		bodies = append(bodies, body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"key":"HOT-6","update_id":0,"summary":""}`)
	}))
	t.Cleanup(daemon.Close)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	server, err := NewServer(Config{BaseURL: daemon.URL})
	if err != nil {
		t.Fatal(err)
	}
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	go func() { _ = server.Run(ctx, serverTransport) }()
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "test"}, nil).Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	ok := callTool(t, session, "update_work_item", map[string]any{"key": "HOT-6", "add_refs": []any{map[string]any{"url": "https://jira/DEV-1", "type": "SQL Request", "clear_fields": []any{"note", "owner"}}}})
	if ok.IsError {
		t.Fatalf("geçerli: %#v", ok.Content)
	}
	ref := bodies[0]["add_refs"].([]any)[0].(map[string]any)
	if fields, _ := ref["clear_fields"].([]any); len(fields) != 2 || fields[0] != "note" {
		t.Errorf("clear_fields gitmedi: %v", ref)
	}
	if _, has := ref["kind"]; has {
		t.Errorf("verilmeyen kind gitmemeli: %v", ref)
	}
	calls := len(bodies)
	for name, fields := range map[string][]any{"label": {"label"}, "kind": {"kind"}} {
		res := callTool(t, session, "update_work_item", map[string]any{"key": "HOT-6", "add_refs": []any{map[string]any{"url": "https://jira/DEV-1", "clear_fields": fields}}})
		text := ""
		for _, c := range res.Content {
			if tc, ok := c.(*mcp.TextContent); ok {
				text += tc.Text
			}
		}
		if !res.IsError || !strings.Contains(text, "note, owner, since, status, title, type, color, icon") {
			t.Errorf("%s: %v %q", name, res.IsError, text)
		}
	}
	conflict := callTool(t, session, "update_work_item", map[string]any{"key": "HOT-6", "add_refs": []any{map[string]any{"url": "https://jira/DEV-1", "note": "yeni", "clear_fields": []any{"note"}}}})
	if !conflict.IsError {
		t.Errorf("çakışma reddedilmeli")
	}
	if len(bodies) != calls {
		t.Errorf("geçersiz çağrılar daemon'a gitmemeli: %d", len(bodies)-calls)
	}
	list, _ := session.ListTools(ctx, nil)
	for _, tool := range list.Tools {
		if tool.Name != "update_work_item" {
			continue
		}
		for _, want := range []string{"verilmeyen alan mevcut değeri korur", "clear_fields", "Jira anahtarı (DEV-22072)", "aynı çağrıdaki yeni linkleri"} {
			if !strings.Contains(tool.Description, want) {
				t.Errorf("açıklamada %q yok", want)
			}
		}
	}
}

// Köprü aracın anahtarını daemon'a gitmeden normalleştirir (kenar boşlukları, ASCII büyük harf) ve daemon'un 32 karakter sınırını uygular.
func TestWorkItemToolsNormaliseKeysAndEnforceTheCap(t *testing.T) {
	var requests []string
	session := workItemToolSession(t, &requests, `{"key":"HOT-123","update_id":0,"record":{},"refs":[],"item":{"key":"HOT-123"}}`)
	// Küçük harf dört araçta da çalışır; daemon'a normalleştirilmiş anahtar gider.
	for tool, args := range map[string]map[string]any{
		"get_work_item":          {"key": " hot-123 "},
		"get_work_item_timeline": {"key": "hot-123"},
		"update_work_item":       {"key": "hot-123", "status_note": "x"},
		"link_work_item":         {"key": "hot-123"},
	} {
		if result := callTool(t, session, tool, args); result.IsError {
			t.Errorf("%s küçük harfli anahtarı kabul etmeli: %#v", tool, result.Content)
		}
	}
	want := []string{"GET /api/work-items/HOT-123?", "GET /api/work-items/HOT-123/timeline?milestones=1", "POST /api/work-items/HOT-123/agent-update?"}
	sort.Strings(requests)
	sort.Strings(want)
	if strings.Join(requests, "\n") != strings.Join(want, "\n") {
		t.Errorf("daemon istekleri = %q, beklenen %q (link_work_item daemon çağırmaz)", requests, want)
	}
	// 33 karakter, Türkçe harf ve bozuk biçim: net bir Türkçe hata (link_work_item için "Bağlantı isteği alındı" DEĞİL), daemon'a istek yok.
	requests = nil
	long := "HOT-" + strings.Repeat("9", 29)
	for _, tool := range []string{"get_work_item", "get_work_item_timeline", "update_work_item", "link_work_item"} {
		for _, key := range []string{long, "hoıt-1", "HOT-1/../x"} {
			result := callTool(t, session, tool, map[string]any{"key": key})
			if !result.IsError {
				t.Errorf("%s(%q) reddedilmeli", tool, key)
				continue
			}
			text := ""
			for _, c := range result.Content {
				if tc, ok := c.(*mcp.TextContent); ok {
					text += tc.Text
				}
			}
			if !strings.Contains(text, "Jira anahtarı") || !strings.Contains(text, "32") || strings.Contains(text, "Bağlantı isteği alındı") {
				t.Errorf("%s(%q) hata metni Türkçe ve açık olmalı: %q", tool, key, text)
			}
		}
	}
	if len(requests) != 0 {
		t.Errorf("geçersiz anahtar daemon'a gitti: %v", requests)
	}
}
