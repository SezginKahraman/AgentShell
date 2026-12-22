package mcpserver

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const worktreeRunJSON = `{"path":"/tmp/tree","branch":"feature/x","ports":[{"base":8081,"port":8181}],"upstreams":[{"command_id":"gw","shared":true,"port":2222}]}`

// worktreeSession gerçek bir MCP oturumu açar; daemon isteklerini kaydeder ve yanıtı reply üretir.
func worktreeSession(t *testing.T, config Config, reply func(w http.ResponseWriter, r *http.Request)) (*mcp.ClientSession, *[]dockerRequest) {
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
		reply(w, r)
	}))
	t.Cleanup(daemon.Close)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	config.BaseURL = daemon.URL
	server, err := NewServer(config)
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

func toolText(result *mcp.CallToolResult) string {
	var text strings.Builder
	for _, content := range result.Content {
		if item, ok := content.(*mcp.TextContent); ok {
			text.WriteString(item.Text)
		}
	}
	return text.String()
}

func structured(t *testing.T, result *mcp.CallToolResult) map[string]any {
	t.Helper()
	if result.IsError {
		t.Fatalf("tool error: %s", toolText(result))
	}
	out, ok := result.StructuredContent.(map[string]any)
	if !ok {
		t.Fatalf("structured content = %#v", result.StructuredContent)
	}
	return out
}

func TestStartCommandWorktreeForwardsAndShowsAddress(t *testing.T) {
	already := false
	session, requests := worktreeSession(t, Config{}, func(w http.ResponseWriter, _ *http.Request) {
		if already {
			w.WriteHeader(http.StatusConflict)
			_, _ = io.WriteString(w, `{"error":"command is already running","run":{"id":"run-1","status":"running","worktree":`+worktreeRunJSON+`}}`)
			return
		}
		_, _ = io.WriteString(w, `{"id":"run-1","status":"running","worktree":`+worktreeRunJSON+`}`)
	})
	args := map[string]any{"id": "cmd-1", "worktree": "/tmp/tree", "upstreams": map[string]any{"gw": "run-gw"}}
	shows := func(out map[string]any) {
		t.Helper()
		tree, _ := out["worktree"].(map[string]any)
		if tree == nil || tree["path"] != "/tmp/tree" || tree["branch"] != "feature/x" || tree["ports"] == nil || tree["upstreams"] == nil {
			t.Fatalf("result = %#v", out)
		}
	}
	shows(structured(t, callTool(t, session, "start_command", args)))
	got := (*requests)[0]
	if got.Path != "/api/commands/cmd-1/start" || got.Body["worktree"] != "/tmp/tree" || got.Body["upstreams"].(map[string]any)["gw"] != "run-gw" {
		t.Fatalf("request = %#v", got)
	}
	already = true
	out := structured(t, callTool(t, session, "start_command", args))
	if out["result"] != "already_running" {
		t.Fatalf("result = %#v", out)
	}
	shows(out)

	count := len(*requests)
	for name, invalid := range map[string]map[string]any{
		"göreli yol":            {"id": "cmd-1", "worktree": "tree"},
		"boş yol":               {"id": "cmd-1", "worktree": ""},
		"worktree'siz upstream": {"id": "cmd-1", "upstreams": map[string]any{"gw": "run-gw"}},
	} {
		if result := callTool(t, session, "start_command", invalid); !result.IsError || !strings.Contains(toolText(result), "worktree") {
			t.Fatalf("%s: result = %#v text=%s", name, result, toolText(result))
		}
	}
	if len(*requests) != count {
		t.Fatalf("invalid input reached the daemon: %#v", (*requests)[count:])
	}
}

func TestWorktreeRefusalQuotingAlreadyRunningStaysAnError(t *testing.T) {
	session, _ := worktreeSession(t, Config{}, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = io.WriteString(w, `{"error":"worktree başlatılamadı: precheck başarısız: port already running"}`)
	})
	result := callTool(t, session, "start_command", map[string]any{"id": "cmd-1", "worktree": "/tmp/tree"})
	if !result.IsError || !strings.Contains(toolText(result), "precheck başarısız") {
		t.Fatalf("result = %#v text=%s", result.StructuredContent, toolText(result))
	}
}

// Precheck 60 sn sürebilir: worktree başlatma ve yeniden başlatma genel istek süresiyle kesilmemeli.
func TestWorktreeCallsOutlastTheRequestTimeout(t *testing.T) {
	session, _ := worktreeSession(t, Config{RequestTimeout: 100 * time.Millisecond}, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/start") || strings.HasSuffix(r.URL.Path, "/restart") {
			time.Sleep(400 * time.Millisecond)
		}
		_, _ = io.WriteString(w, `{"id":"run-1","status":"running"}`)
	})
	structured(t, callTool(t, session, "start_command", map[string]any{"id": "cmd-1", "worktree": "/tmp/tree"}))
	structured(t, callTool(t, session, "restart_run", map[string]any{"run_id": "run-1"}))
	// Ana başlatma genel süreye bağlı kalır.
	if result := callTool(t, session, "start_command", map[string]any{"id": "cmd-1"}); !result.IsError || !strings.Contains(toolText(result), "timed out") {
		t.Fatalf("result = %#v text=%s", result.StructuredContent, toolText(result))
	}
}

func TestWorktreeBlockAndListTools(t *testing.T) {
	session, requests := worktreeSession(t, Config{}, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/worktrees") {
			_, _ = io.WriteString(w, `[{"path":"/tmp/main","branch":"master","main":true}]`)
			return
		}
		_, _ = io.WriteString(w, `{"id":"cmd-1","name":"svc","command":"go run .","cwd":"/tmp/p","kind":"service","worktree":{"ports":[{"port":1,"env":"OLD"}]}}`)
	})
	block := map[string]any{
		"ports":      []any{map[string]any{"port": 8081, "env": "HTTP_PORT"}},
		"held_ports": []any{6161},
		"separate":   []any{map[string]any{"env": "REDIS_CACHE_DB", "values": []any{"11", "12"}}},
		"precheck":   "true",
		"upstreams":  []any{map[string]any{"command_id": "gw", "port": 2222, "env": "GATEWAY_ADDRESS", "format": "localhost:{port}"}},
	}
	want, err := json.Marshal(block)
	if err != nil {
		t.Fatal(err)
	}
	forwarded := func(tool string, args map[string]any, expected string) {
		t.Helper()
		structured(t, callTool(t, session, tool, args))
		last := (*requests)[len(*requests)-1]
		got, marshalErr := json.Marshal(last.Body["worktree"])
		if marshalErr != nil || string(got) != expected {
			t.Fatalf("%s %s worktree = %s, want %s", tool, last.Method, got, expected)
		}
	}
	forwarded("save_command", map[string]any{"name": "svc", "command": "go run .", "cwd": "/tmp/p", "kind": "service", "worktree": block}, string(want))
	forwarded("update_command", map[string]any{"id": "cmd-1", "worktree": block}, string(want))
	forwarded("update_command", map[string]any{"id": "cmd-1", "worktree": map[string]any{"ports": []any{}}}, `{"ports":[]}`)
	// Blok verilmeyen güncelleme saklanan bloğu geri göndermez: daemon mevcut olanı korur.
	forwarded("update_command", map[string]any{"id": "cmd-1", "name": "new"}, "null")

	out := structured(t, callTool(t, session, "list_worktrees", map[string]any{"id": "cmd-1"}))
	last := (*requests)[len(*requests)-1]
	if last.Method != http.MethodGet || last.Path != "/api/commands/cmd-1/worktrees" || len(out["items"].([]any)) != 1 {
		t.Fatalf("request = %#v result = %#v", last, out)
	}

	seen := 0
	for tool, listErr := range session.Tools(context.Background(), nil) {
		if listErr != nil {
			t.Fatal(listErr)
		}
		switch tool.Name {
		case "start_command":
			seen++
			if !strings.Contains(tool.Description, "Bu Run stop_run ve restart_run ile yönetilir.") {
				t.Errorf("start_command description = %q", tool.Description)
			}
		case "list_worktrees":
			seen++
			if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
				t.Errorf("list_worktrees must be read-only: %#v", tool.Annotations)
			}
		case "save_command", "update_command":
			seen++
			schema, marshalErr := json.Marshal(tool.InputSchema)
			if marshalErr != nil || !strings.Contains(string(schema), "boş ports listesi") {
				t.Errorf("%s worktree description does not say how to clear the block: %s", tool.Name, schema)
			}
			if tool.Name == "save_command" && !strings.Contains(string(schema), "farklı bir blokla") {
				t.Errorf("save_command worktree description does not say that a different block is refused: %s", schema)
			}
		}
	}
	if seen != 4 {
		t.Fatalf("seen %d tools", seen)
	}
}

// Precheck mesajının sonu asıl hatadır: en kötü kaçışla 2000 karakterlik çıktı kesilmemeli.
func TestWorktreeRefusalKeepsTheEndOfTheOutput(t *testing.T) {
	body, err := json.Marshal(map[string]string{"error": "worktree başlatılamadı: precheck başarısız (exit status 1): " + strings.Repeat("<", 1990) + "SON-SATIR"})
	if err != nil {
		t.Fatal(err)
	}
	session, _ := worktreeSession(t, Config{}, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write(body)
	})
	result := callTool(t, session, "start_command", map[string]any{"id": "cmd-1", "worktree": "/tmp/tree"})
	if !result.IsError || !strings.Contains(toolText(result), "SON-SATIR") {
		t.Fatalf("result = %#v tail=%q", result.StructuredContent, toolText(result)[max(0, len(toolText(result))-80):])
	}
}
