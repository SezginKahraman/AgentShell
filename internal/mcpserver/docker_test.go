package mcpserver

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type dockerRequest struct {
	Method string
	Path   string
	Body   map[string]any
}

// dockerSession gerçek bir MCP oturumu açar; daemon istekleri kaydedilir.
func dockerSession(t *testing.T) (*mcp.ClientSession, *[]dockerRequest) {
	t.Helper()
	var requests []dockerRequest
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		var body map[string]any
		if r.Body != nil && r.ContentLength != 0 {
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode %s %s: %v", r.Method, r.URL.Path, err)
			}
		}
		requests = append(requests, dockerRequest{Method: r.Method, Path: r.URL.Path, Body: body})
		if r.Method == http.MethodGet && r.URL.Path == "/api/commands/cmd-1" {
			_, _ = io.WriteString(w, `{"id":"cmd-1","name":"Redis","command":"docker compose up -d redis","cwd":"/tmp/p","kind":"service","driver":"docker","docker":{"compose_files":["compose.yaml"],"compose_project":"p","compose_services":["redis"],"stop_policy":"stop"},"lifecycle_mode":"managed"}`)
			return
		}
		_, _ = io.WriteString(w, `{"ok":true}`)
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
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "test"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session, &requests
}

func callTool(t *testing.T, session *mcp.ClientSession, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		// Şema doğrulaması protokol hatası olarak da dönebilir; testler yalnız IsError'a baksın.
		return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: err.Error()}}}
	}
	return result
}

func TestDockerToolsForwardPayloads(t *testing.T) {
	session, requests := dockerSession(t)
	dockerBlock := map[string]any{"compose_files": []any{"compose.yaml"}, "compose_profiles": []any{"dev"}, "compose_services": []any{"redis", "mysql"}, "stop_policy": "keep"}
	calls := []struct {
		name string
		args map[string]any
	}{
		{"save_command", map[string]any{"name": "Infra", "command": "docker compose up -d", "cwd": "/tmp/p", "kind": "service", "driver": "docker", "docker": dockerBlock}},
		{"update_command", map[string]any{"id": "cmd-1", "docker": map[string]any{"containers": []any{"redis-1"}}}},
		{"apply_catalog", map[string]any{
			"project":  map[string]any{"name": "P", "root_path": "/tmp/p"},
			"commands": []any{map[string]any{"key": "infra", "name": "Infra", "command": "docker compose up -d", "cwd": "/tmp/p", "kind": "service", "driver": "docker", "docker": dockerBlock}},
		}},
		{"inspect_compose", map[string]any{"cwd": "/tmp/p", "compose_files": []any{"compose.yaml"}, "compose_profiles": []any{"dev"}}},
		{"convert_command_to_docker", map[string]any{"command_id": "cmd-1", "dry_run": true}},
		{"recreate_command", map[string]any{"command_id": "cmd-1"}},
	}
	for _, call := range calls {
		if result := callTool(t, session, call.name, call.args); result.IsError {
			t.Fatalf("%s failed: %#v", call.name, result.Content)
		}
	}
	want := []struct{ method, path string }{
		{http.MethodPost, "/api/commands"},
		{http.MethodGet, "/api/commands/cmd-1"},
		{http.MethodPut, "/api/commands/cmd-1"},
		{http.MethodPost, "/api/catalog/apply"},
		{http.MethodPost, "/api/docker/compose/inspect"},
		{http.MethodPost, "/api/commands/cmd-1/convert-docker"},
		{http.MethodPost, "/api/commands/cmd-1/recreate"},
	}
	got := *requests
	if len(got) != len(want) {
		t.Fatalf("requests = %#v", got)
	}
	for i, w := range want {
		if got[i].Method != w.method || got[i].Path != w.path {
			t.Errorf("request[%d] = %s %s, want %s %s", i, got[i].Method, got[i].Path, w.method, w.path)
		}
	}

	saved := got[0].Body
	docker, _ := saved["docker"].(map[string]any)
	if saved["driver"] != "docker" || docker["stop_policy"] != "keep" || len(docker["compose_services"].([]any)) != 2 || docker["compose_profiles"].([]any)[0] != "dev" {
		t.Errorf("save_command payload = %#v", saved)
	}
	updated := got[2].Body
	updatedDocker, _ := updated["docker"].(map[string]any)
	if updatedDocker["containers"].([]any)[0] != "redis-1" {
		t.Errorf("update_command payload = %#v", updated)
	}
	if _, echoed := updated["driver"]; echoed {
		t.Errorf("update_command must not echo the stored driver (daemon applies driver/docker as a patch): %#v", updated)
	}
	if _, kept := updatedDocker["compose_services"]; kept {
		t.Errorf("update_command must replace the docker block, not merge it: %#v", updatedDocker)
	}
	catalogCommand := got[3].Body["commands"].([]any)[0].(map[string]any)
	if catalogCommand["driver"] != "docker" || catalogCommand["docker"].(map[string]any)["stop_policy"] != "keep" {
		t.Errorf("apply_catalog command lost the docker block: %#v", catalogCommand)
	}
	inspect := got[4].Body
	if inspect["cwd"] != "/tmp/p" || inspect["compose_files"].([]any)[0] != "compose.yaml" || inspect["compose_profiles"].([]any)[0] != "dev" {
		t.Errorf("inspect_compose payload = %#v", inspect)
	}
	if got[5].Body["dry_run"] != true || len(got[5].Body) != 1 {
		t.Errorf("convert payload = %#v", got[5].Body)
	}
}

func TestListHTTPHistoryReadsSummariesOfOneRequest(t *testing.T) {
	session, requests := dockerSession(t)
	result := callTool(t, session, "list_http_history", map[string]any{"request_id": "req-1"})
	if result.IsError {
		t.Fatalf("list_http_history failed: %#v", result.Content)
	}
	got := *requests
	if len(got) != 1 || got[0].Method != http.MethodGet || got[0].Path != "/api/http-requests/req-1/history" {
		t.Fatalf("requests = %#v", got)
	}
	if bad := callTool(t, session, "list_http_history", map[string]any{"request_id": ""}); !bad.IsError {
		t.Error("an empty request_id must be rejected before the daemon")
	}
	for tool, description := range toolDescriptions(t, session) {
		if tool == "list_http_history" && (!strings.Contains(description, "summaries") || !strings.Contains(description, "run_http_request")) {
			t.Errorf("list_http_history description = %q", description)
		}
	}
}

func toolDescriptions(t *testing.T, session *mcp.ClientSession) map[string]string {
	t.Helper()
	out := map[string]string{}
	for tool, err := range session.Tools(context.Background(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		out[tool.Name] = tool.Description
	}
	return out
}

func TestDockerInputIsValidatedBeforeTheDaemon(t *testing.T) {
	session, requests := dockerSession(t)
	base := func(extra map[string]any) map[string]any {
		args := map[string]any{"name": "Infra", "command": "docker compose up -d", "cwd": "/tmp/p", "kind": "service"}
		for k, v := range extra {
			args[k] = v
		}
		return args
	}
	cases := map[string]map[string]any{
		"compose_project is derived, not accepted": base(map[string]any{"driver": "docker", "docker": map[string]any{"compose_project": "p", "compose_services": []any{"redis"}}}),
		"unknown driver":                   base(map[string]any{"driver": "podman"}),
		"docker block needs driver=docker": base(map[string]any{"docker": map[string]any{"compose_services": []any{"redis"}}}),
		"unknown stop policy":              base(map[string]any{"driver": "docker", "docker": map[string]any{"compose_services": []any{"redis"}, "stop_policy": "pause"}}),
		"duplicate service":                base(map[string]any{"driver": "docker", "docker": map[string]any{"compose_services": []any{"redis", "redis"}}}),
	}
	for name, args := range cases {
		if result := callTool(t, session, "save_command", args); !result.IsError {
			t.Errorf("%s: expected an error", name)
		}
	}
	if result := callTool(t, session, "convert_command_to_docker", map[string]any{"command_id": "cmd-1"}); !result.IsError {
		t.Error("convert_command_to_docker must require dry_run explicitly")
	}
	if len(*requests) != 0 {
		t.Fatalf("invalid input reached the daemon: %#v", *requests)
	}
}

func TestDockerLauncherSkipsExternalLifecycleRules(t *testing.T) {
	session, requests := dockerSession(t)
	args := map[string]any{"name": "Infra", "command": "docker compose up -d", "cwd": "/tmp/p", "kind": "service", "driver": "docker", "lifecycle_mode": "external", "docker": map[string]any{"compose_services": []any{"redis"}}}
	if result := callTool(t, session, "save_command", args); result.IsError {
		t.Fatalf("docker launcher must not be held to external stop_command rules: %#v", result.Content)
	}
	if len(*requests) != 1 {
		t.Fatalf("requests = %#v", *requests)
	}
}

func TestDockerToolDescriptionsAndInstructions(t *testing.T) {
	session, _ := dockerSession(t)
	descriptions := map[string]string{}
	for tool, err := range session.Tools(context.Background(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		descriptions[tool.Name] = tool.Description
		if tool.Name == "save_command" || tool.Name == "update_command" {
			schema, _ := json.Marshal(tool.InputSchema)
			for _, field := range []string{"compose_files", "compose_profiles", "compose_services", "containers", "stop_policy"} {
				if !strings.Contains(string(schema), field) {
					t.Errorf("%s schema does not describe docker.%s", tool.Name, field)
				}
			}
			if !strings.Contains(string(schema), "derived") || strings.Contains(string(schema), `"compose_project"`) {
				t.Errorf("%s schema must say compose_project is derived and must not accept it", tool.Name)
			}
		}
	}
	if d := descriptions["convert_command_to_docker"]; !strings.Contains(d, "dry_run=true") || !strings.Contains(d, "diff") {
		t.Errorf("convert_command_to_docker description = %q", d)
	}
	if descriptions["inspect_compose"] == "" || descriptions["recreate_command"] == "" {
		t.Error("inspect_compose and recreate_command must be published")
	}
	if instructions := session.InitializeResult().Instructions; !strings.Contains(instructions, "For containers, prefer driver=docker with compose_services over lifecycle_mode=external.") {
		t.Error("server instructions must prefer driver=docker for containers")
	}
}
