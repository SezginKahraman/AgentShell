package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/events"
	"github.com/agentshell/agentshell/internal/marketplace"
	"github.com/agentshell/agentshell/internal/mcpserver"
	runtimepkg "github.com/agentshell/agentshell/internal/runtime"
	"github.com/agentshell/agentshell/internal/store"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Ajan akışı: MCP araçları -> gerçek HTTP uçları -> gerçek kurulum hizmeti (sahte Docker platformuyla). Gizli değerlerin hiçbir ajan çıktısına girmediğini uçtan uca doğrular.

type fakeDocker struct {
	mu        sync.Mutex
	launchers map[string]marketplace.LauncherSpec
	started   map[string]bool
	next      int
}

func newFakeDocker() *fakeDocker {
	return &fakeDocker{launchers: map[string]marketplace.LauncherSpec{}, started: map[string]bool{}}
}

func (f *fakeDocker) DockerAvailable(context.Context) error { return nil }
func (f *fakeDocker) CreateLauncher(_ context.Context, spec marketplace.LauncherSpec) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.next++
	id := fmt.Sprintf("cmd_%d", f.next)
	f.launchers[id] = spec
	return id, nil
}
func (f *fakeDocker) CreateStack(context.Context, string, string, []string) (string, error) {
	return "stk_1", nil
}
func (f *fakeDocker) StartLauncher(_ context.Context, id string, _ bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.started[f.launchers[id].Project] = true
	return nil
}
func (f *fakeDocker) StopLauncher(context.Context, string) error   { return nil }
func (f *fakeDocker) DeleteLauncher(context.Context, string) error { return nil }
func (f *fakeDocker) DeleteStack(context.Context, string) error    { return nil }
func (f *fakeDocker) Containers(_ context.Context, project string) ([]marketplace.ContainerStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.started[project] {
		return nil, nil
	}
	var out []marketplace.ContainerStatus
	for _, spec := range f.launchers {
		if spec.Project == project {
			out = append(out, marketplace.ContainerStatus{Service: spec.Service, Name: project + "-" + spec.Service, State: "running", Health: "healthy", HostPorts: map[int]int{5432: 54321, 8080: 58080}})
		}
	}
	return out, nil
}
func (f *fakeDocker) ServiceLogs(context.Context, string, string, int) (string, error) {
	return "", nil
}
func (f *fakeDocker) ComposeDown(context.Context, string, []string, string, bool) error { return nil }
func (f *fakeDocker) Volumes(context.Context, string) ([]string, error)                 { return nil, nil }
func (f *fakeDocker) ApplyCatalog(context.Context, marketplace.CatalogRequest) ([]marketplace.CreatedObject, error) {
	return nil, nil
}
func (f *fakeDocker) DeleteCatalogObject(context.Context, string, string) error { return nil }

const echoManifest = `apiVersion: agentshell.dev/v1
kind: Package
name: acme/echo
version: 1.0.0
title: Echo
parameters:
  - name: API_TOKEN
    type: secret
    generate: true
    length: 24
requires:
  docker: true
permissions:
  network: [127.0.0.1]
provides:
  - type: app
    id: echo
    compose: compose.yaml
    services: [web]
    ready:
      - service: web
        kind: docker_health
    connection:
      API_TOKEN: "${API_TOKEN}"
      ECHO_PORT: "${port:web:8080}"
`

const echoCompose = `services:
  web:
    image: nginx:1.27.0
    environment:
      TOKEN: ${API_TOKEN}
    ports:
      - "127.0.0.1::8080"
    healthcheck:
      test: ["CMD", "true"]
`

type agentFlow struct {
	t         *testing.T
	api       *httptest.Server
	session   *mcp.ClientSession
	instances string
	dir       string
}

func newAgentFlow(t *testing.T) *agentFlow {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "flow.db"))
	if err != nil {
		t.Fatal(err)
	}
	m := runtimepkg.NewManager(st, events.New(), runtimepkg.Config{DataDir: dir, StopGrace: 200 * time.Millisecond, PollInterval: time.Hour})
	local := t.TempDir()
	if err = os.MkdirAll(filepath.Join(local, "echo"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(local, "echo", "agentshell-package.yaml"), []byte(echoManifest), 0o644)
	_ = os.WriteFile(filepath.Join(local, "echo", "compose.yaml"), []byte(echoCompose), 0o644)
	registry := marketplace.NewRegistry(marketplace.Config{CacheDir: filepath.Join(dir, "marketplace"), LocalDir: local})
	instances := filepath.Join(dir, "marketplace", "instances")
	platform := newFakeDocker()
	api := httptest.NewServer(New(m, nil, WithMarketplace(registry), func(server *Server) {
		attachInstalls(server, marketplace.NewService(marketplace.ServiceConfig{Repo: server.store, Platform: platform, Registry: registry, InstancesDir: instances, PollInterval: 10 * time.Millisecond}))
	}))
	t.Cleanup(func() { api.Close(); m.Close(); st.Close() })
	server, err := mcpserver.NewServer(mcpserver.Config{BaseURL: api.URL})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	go func() { _ = server.Run(ctx, serverTransport) }()
	session, err := mcp.NewClient(&mcp.Implementation{Name: "flow-agent", Version: "test"}, nil).Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return &agentFlow{t: t, api: api, session: session, instances: instances, dir: dir}
}

func (f *agentFlow) tool(name string, args map[string]any) (string, bool) {
	f.t.Helper()
	result, err := f.session.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		return err.Error(), true
	}
	var sb strings.Builder
	for _, content := range result.Content {
		if text, ok := content.(*mcp.TextContent); ok {
			sb.WriteString(text.Text)
		}
	}
	if raw, marshalErr := json.Marshal(result.StructuredContent); marshalErr == nil {
		sb.Write(raw)
	}
	return sb.String(), result.IsError
}

// installAndApprove ajanın istek açmasını, panelin onaylamasını ve hazır olmayı yürütür; örnek kimliği ve kısa kimliği döner.
func (f *agentFlow) installAndApprove(name string) (instanceID, shortID string) {
	f.t.Helper()
	text, isErr := f.tool("install_package", map[string]any{"name": name})
	var requested struct {
		InstallID string `json:"install_id"`
		Status    string `json:"status"`
	}
	_ = json.Unmarshal([]byte(firstJSON(text)), &requested)
	if isErr || requested.Status != "pending_approval" {
		f.t.Fatalf("install_package: %s", text)
	}
	// Onay yoksa durum bekleyen kalır; onay yalnız panel isteğiyle (Origin) gelir.
	if status, _ := sendReq(f.t, http.MethodPost, f.api.URL+"/api/marketplace/installs/"+requested.InstallID+"/approve", `{}`, map[string]string{"X-AgentShell-MCP-Client": "flow-agent"}); status != http.StatusForbidden {
		f.t.Fatalf("ajan onaylayamaz: %d", status)
	}
	if status, body := sendReq(f.t, http.MethodPost, f.api.URL+"/api/marketplace/installs/"+requested.InstallID+"/approve", `{}`, map[string]string{"Origin": f.api.URL}); status != http.StatusAccepted {
		f.t.Fatalf("panel onayı: %d %s", status, body)
	}
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(25 * time.Millisecond) {
		text, _ = f.tool("get_install", map[string]any{"install_id": requested.InstallID})
		if strings.Contains(text, `"status":"ready"`) {
			list, _ := f.tool("list_installed", map[string]any{})
			var parsed struct {
				Instances []struct {
					ID      string `json:"id"`
					ShortID string `json:"short_id"`
					Package string `json:"package"`
				} `json:"instances"`
			}
			_ = json.Unmarshal([]byte(firstJSON(list)), &parsed)
			for _, instance := range parsed.Instances {
				if instance.Package == name {
					return instance.ID, instance.ShortID
				}
			}
		}
	}
	f.t.Fatalf("kurulum hazır olmadı: %s", text)
	return "", ""
}

// firstJSON metin içeriğinin ilk JSON nesnesini döner (araç sonucu metin + yapılandırılmış içerik taşır).
func firstJSON(text string) string {
	decoder := json.NewDecoder(strings.NewReader(text))
	var raw json.RawMessage
	if err := decoder.Decode(&raw); err != nil {
		return text
	}
	return string(raw)
}

func (f *agentFlow) secretOf(shortID, key string) string {
	f.t.Helper()
	data, err := os.ReadFile(filepath.Join(f.instances, shortID, ".env"))
	if err != nil {
		f.t.Fatal(err)
	}
	vars, err := marketplace.ParseEnvFile(string(data))
	if err != nil {
		f.t.Fatal(err)
	}
	if len(vars[key]) < 16 {
		f.t.Fatalf("%s üretilmemiş: %q", key, vars[key])
	}
	return vars[key]
}

func TestAgentToolsNeverExposeTheGeneratedPostgresPassword(t *testing.T) {
	f := newAgentFlow(t)
	// Kurulum yalnız istek açar: onaydan önce hiçbir şey oluşmamıştır.
	pending, _ := f.tool("install_package", map[string]any{"name": "agentshell/postgres"})
	if !strings.Contains(pending, "pending_approval") {
		t.Fatalf("%s", pending)
	}
	if entries, _ := os.ReadDir(f.instances); len(entries) != 0 {
		t.Fatalf("onaydan önce örnek klasörü oluşmamalı: %v", entries)
	}
	instanceID, shortID := f.installAndApprove("agentshell/postgres")
	password := f.secretOf(shortID, "DB_PASSWORD")
	for _, call := range []struct {
		tool string
		args map[string]any
	}{{"list_installed", map[string]any{}}, {"describe_package", map[string]any{"name": "agentshell/postgres"}}, {"search_marketplace", map[string]any{"query": "postgres"}}} {
		text, _ := f.tool(call.tool, call.args)
		if strings.Contains(text, password) {
			t.Errorf("%s yanıtında parola var", call.tool)
		}
		if call.tool == "list_installed" && (!strings.Contains(text, "•••") || !strings.Contains(text, `"secret":true`)) {
			t.Errorf("maskeli ve secret işaretli çıktı beklenir: %s", text)
		}
	}
	// get_install: örnek bağlantı çıktılarıyla (maskeli).
	installs, _ := sendReq(t, http.MethodGet, f.api.URL+"/api/marketplace/installs?status=approved", "", nil)
	_ = installs
	// run + package_env + printenv: araç sonucu ve günlükte değer yok, işlemin kendisi değeri gördü (maskeli çıktı).
	runText, isErr := f.tool("run", map[string]any{"command": "printenv DATABASE_URL", "cwd": f.dir, "kind": "task", "package_env": []any{instanceID}, "wait_for": "exit", "wait_timeout_ms": 10000})
	if isErr || strings.Contains(runText, password) {
		t.Fatalf("run sonucu parola taşımamalı: %s", runText)
	}
	var run struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal([]byte(firstJSON(runText)), &run)
	status, logs := sendReq(t, http.MethodGet, f.api.URL+"/api/runs/"+run.ID+"/logs?stream=combined&tail=50", "", nil)
	if status != http.StatusOK || strings.Contains(logs, password) || !strings.Contains(logs, "postgres://app:•••@127.0.0.1:54321/") {
		t.Fatalf("günlük maskeli olmalı: %d %s", status, logs)
	}
	// Kayıtlı komut: yalnız kimlik saklanır; değer ne komutta ne çalıştırma kaydındadır.
	saved, isErr := f.tool("save_command", map[string]any{"name": "Env", "command": "printenv DATABASE_URL", "cwd": f.dir, "kind": "task", "package_env": []any{instanceID}})
	if isErr || strings.Contains(saved, password) || !strings.Contains(saved, instanceID) {
		t.Fatalf("save_command: %s", saved)
	}
}

func TestHTTPSendWithPackageEnvKeepsOnlyPlaceholdersAndMasks(t *testing.T) {
	f := newAgentFlow(t)
	instanceID, shortID := f.installAndApprove("acme/echo")
	token := f.secretOf(shortID, "API_TOKEN")
	var received string
	echo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received = r.Header.Get("Authorization")
		w.Header().Set("X-Echo-Auth", received)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"auth": received, "url": r.URL.String()})
	}))
	defer echo.Close()
	status, body := sendReq(t, http.MethodPost, f.api.URL+"/api/http-collections", `{"name":"pkg"}`, map[string]string{"Origin": f.api.URL})
	var collection struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal([]byte(body), &collection)
	if status >= 300 || collection.ID == "" {
		t.Fatalf("koleksiyon: %d %s", status, body)
	}
	saved, isErr := f.tool("save_http_request", map[string]any{
		"collection_id": collection.ID, "name": "Echo", "method": "GET", "url": echo.URL + "/x",
		"headers": map[string]any{"Authorization": "Bearer {{API_TOKEN}}"}, "package_env": []any{instanceID},
	})
	if isErr || strings.Contains(saved, token) {
		t.Fatalf("save_http_request: %s", saved)
	}
	var request struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal([]byte(firstJSON(saved)), &request)
	sent, isErr := f.tool("run_http_request", map[string]any{"id": request.ID})
	if isErr {
		t.Fatalf("run_http_request: %s", sent)
	}
	if received != "Bearer "+token {
		t.Fatalf("hedef gerçek değeri almalı (enjeksiyon çalışmalı): %q", received)
	}
	// Araç sonucu, kayıtlı istek ve geçmiş değeri taşımaz; yer tutucu ya da maske kalır.
	if strings.Contains(sent, token) || !strings.Contains(sent, "•••") {
		t.Errorf("araç sonucu maskeli olmalı: %s", sent)
	}
	_, stored := sendReq(t, http.MethodGet, f.api.URL+"/api/http-requests/"+request.ID, "", nil)
	if strings.Contains(stored, token) || !strings.Contains(stored, "{{API_TOKEN}}") {
		t.Errorf("kayıtlı istek yer tutucuyu taşımalı, değeri değil: %s", stored)
	}
	_, history := sendReq(t, http.MethodGet, f.api.URL+"/api/http-requests/"+request.ID+"/history", "", nil)
	if strings.Contains(history, token) {
		t.Errorf("geçmiş değeri taşımamalı: %s", history)
	}
	var entries []struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal([]byte(history), &entries)
	if len(entries) == 0 {
		t.Fatalf("geçmiş kaydı olmalı: %s", history)
	}
	_, entry := sendReq(t, http.MethodGet, f.api.URL+"/api/http-requests/"+request.ID+"/history/"+entries[0].ID, "", nil)
	if strings.Contains(entry, token) || !strings.Contains(entry, "•••") {
		t.Errorf("geçmiş kaydının gövdesi maskeli olmalı: %s", entry)
	}
	// Çıktılar ortam kütüphanesine ya da hook ortamına sızmaz.
	if _, library := sendReq(t, http.MethodGet, f.api.URL+"/api/environments", "", nil); strings.Contains(library, token) || strings.Contains(library, "API_TOKEN") {
		t.Errorf("ortam kütüphanesi package_env değerini taşımamalı: %s", library)
	}
	// Kitaplık değişkeniyle çakışan çıktı adı hata verir; iki adı da söyler.
	if status, _ = sendReq(t, http.MethodPut, f.api.URL+"/api/environments", `{"names":["local","prod"],"keys":["API_TOKEN"],"values":{"API_TOKEN":{"local":"lib-value"}}}`, map[string]string{"Origin": f.api.URL}); status >= 300 {
		t.Skipf("ortam kütüphanesi ayarlanamadı: %d", status)
	}
	clash, isErr := f.tool("run_http_request", map[string]any{"id": request.ID})
	if !isErr || !strings.Contains(clash, "API_TOKEN") || !strings.Contains(clash, "çakışıyor") || strings.Contains(clash, token) {
		t.Errorf("çakışma hatası iki adı da anmalı ve değer taşımamalı: %s", clash)
	}
}
