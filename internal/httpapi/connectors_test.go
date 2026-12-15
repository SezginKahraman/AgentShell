package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/connectors"
	"github.com/agentshell/agentshell/internal/connectors/connectortest"
	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/events"
	"github.com/agentshell/agentshell/internal/marketplace"
	"github.com/agentshell/agentshell/internal/mcpserver"
	"github.com/agentshell/agentshell/internal/notesconnector"
	runtimepkg "github.com/agentshell/agentshell/internal/runtime"
	"github.com/agentshell/agentshell/internal/store"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Test ikilisi kendini yeniden çalıştırarak sahte stdio MCP sunucusu olur (bağlayıcı testleri bu süreçleri gerçek Run olarak başlatır).
func TestMain(m *testing.M) {
	connectortest.MaybeServeStdio()
	// agentshell/notes paketi bu ikiliyi `connector-notes` alt komutuyla çalıştırır (os.Executable test ikilisidir): gerçek not sunucusu burada koşar.
	if len(os.Args) > 1 && os.Args[1] == "connector-notes" {
		if err := notesconnector.Run(context.Background()); err != nil {
			fmt.Fprintln(os.Stderr, "notlar:", err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

const connectorSecret = "cok-gizli-baglayici-anahtari-9"

func sha256hex(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// connectorEnv gerçek Manager, gerçek kurulum hizmeti ve gerçek bağlayıcı yöneticisiyle (yalnız MCP sunucuları sahte) bir sunucu ve veri klasörü taşır.
type connectorEnv struct {
	t         *testing.T
	dir       string
	st        *store.Store
	m         *runtimepkg.Manager
	srv       *httptest.Server
	server    *Server
	local     string
	instances string
	registry  *marketplace.Registry
	teams     *marketplace.Teams
}

func newConnectorEnv(t *testing.T) *connectorEnv {
	t.Helper()
	e := &connectorEnv{t: t, dir: t.TempDir(), local: t.TempDir()}
	st, err := store.Open(filepath.Join(e.dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	e.st = st
	e.instances = filepath.Join(e.dir, "marketplace", "instances")
	// Ekip kayıt defterleri: yerel (file://) depolar yalnız bu test ortamında açıktır (üretimde bu alan hiç ayarlanmaz).
	e.teams = marketplace.NewTeams(marketplace.TeamsConfig{Repo: st, Dir: filepath.Join(e.dir, "registries"), AllowLocalForTests: true})
	e.registry = marketplace.NewRegistry(marketplace.Config{CacheDir: filepath.Join(e.dir, "marketplace"), LocalDir: e.local, LocalDirs: st.MarketplaceLocalDirs, Teams: e.teams})
	t.Cleanup(func() { e.shutdown(); e.teams.Close(); st.Close() })
	e.boot()
	return e
}

func (e *connectorEnv) boot() {
	e.m = runtimepkg.NewManager(e.st, events.New(), runtimepkg.Config{DataDir: e.dir, StopGrace: 300 * time.Millisecond, PollInterval: time.Hour})
	e.srv = httptest.NewServer(New(e.m, nil, WithMarketplace(e.registry), WithMarketplaceInstalls(e.registry, e.instances, "1.0.0"), func(s *Server) { e.server = s }))
}

func (e *connectorEnv) shutdown() {
	if e.srv != nil {
		e.srv.Close()
		e.srv = nil
	}
	if e.m != nil {
		e.m.Close()
		e.m = nil
	}
}

func (e *connectorEnv) dashboard() map[string]string { return map[string]string{"Origin": e.srv.URL} }

func (e *connectorEnv) writePackage(folder, manifest string) {
	e.t.Helper()
	dir := filepath.Join(e.local, folder)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "agentshell-package.yaml"), []byte(manifest), 0o644); err != nil {
		e.t.Fatal(err)
	}
}

func (e *connectorEnv) call(method, path, body string, headers map[string]string) (int, string) {
	return sendReq(e.t, method, e.srv.URL+path, body, headers)
}

// install bir paketi ajan olarak ister, panel olarak onaylar ve örneğin installing'den çıkmasını bekler.
func (e *connectorEnv) install(name string, secrets map[string]string) (instanceID, status, reason string) {
	e.t.Helper()
	agent := map[string]string{"X-AgentShell-MCP-Client": "Claude Code"}
	code, body := e.call(http.MethodPost, "/api/marketplace/installs", fmt.Sprintf(`{"name":%q}`, name), agent)
	var install struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal([]byte(body), &install)
	if code != http.StatusCreated {
		e.t.Fatalf("istek: %d %s", code, body)
	}
	if len(e.server.connectors.List()) != e.countConnectors() {
		e.t.Fatal("istek bağlayıcı oluşturmamalı")
	}
	approve, _ := json.Marshal(map[string]any{"secrets": secrets})
	code, body = e.call(http.MethodPost, "/api/marketplace/installs/"+install.ID+"/approve", string(approve), e.dashboard())
	var instance struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal([]byte(body), &instance)
	if code != http.StatusAccepted {
		e.t.Fatalf("onay: %d %s", code, body)
	}
	return e.waitInstance(instance.ID)
}

func (e *connectorEnv) countConnectors() int {
	list, _ := e.st.Connectors(context.Background())
	return len(list)
}

func (e *connectorEnv) waitInstance(id string) (string, string, string) {
	e.t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		_, body := e.call(http.MethodGet, "/api/marketplace/instances/"+id, "", nil)
		var instance struct {
			Status       string `json:"status"`
			StatusReason string `json:"status_reason"`
		}
		_ = json.Unmarshal([]byte(body), &instance)
		if instance.Status != "" && instance.Status != "installing" {
			return id, instance.Status, instance.StatusReason
		}
		time.Sleep(20 * time.Millisecond)
	}
	e.t.Fatal("kurulum bitmedi")
	return "", "", ""
}

func (e *connectorEnv) status(alias string) string {
	for _, info := range e.server.connectors.List() {
		if info.Alias == alias {
			return info.Status
		}
	}
	return ""
}

func (e *connectorEnv) waitConnector(alias, status string) {
	e.t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if e.status(alias) == status {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	e.t.Fatalf("bağlayıcı %s %q olmadı (şu an %q)", alias, status, e.status(alias))
}

func (e *connectorEnv) toolCall(tool string, args map[string]any) (int, string) {
	payload, _ := json.Marshal(map[string]any{"tool": tool, "arguments": args})
	return e.call(http.MethodPost, "/api/connectors/call", string(payload), map[string]string{"X-AgentShell-MCP-Client": "Claude Code"})
}

func stdioManifest(binary, name, id string) string {
	return fmt.Sprintf(`apiVersion: agentshell.dev/v1
kind: Package
name: %s
version: 1.0.0
title: Sahte stdio
parameters:
  - name: TOKEN
    type: secret
permissions:
  exec: [%q]
provides:
  - type: mcp
    id: %s
    transport: stdio
    command: %q
    env:
      AGENTSHELL_FAKE_MCP: stdio
      FAKE_TOKEN: "${TOKEN}"
      AGENTSHELL_FAKE_EXPECT: "FAKE_TOKEN=%s"
      AGENTSHELL_FAKE_LEAK: FAKE_TOKEN
    tools:
      allow: ["echo", "add", "peek", "slow", "crash", "other*"]
      writes: [add]
    checks:
      - tool: peek
        expect: ok
`, name, binary, id, binary, sha256hex(connectorSecret))
}

func httpManifest(url, name, id string, expectOK bool) string {
	return fmt.Sprintf(`apiVersion: agentshell.dev/v1
kind: Package
name: %s
version: 1.0.0
title: Sahte http
parameters:
  - name: TOKEN
    type: secret
permissions:
  network: ["127.0.0.1"]
provides:
  - type: mcp
    id: %s
    transport: http
    url: %s
    headers:
      X-Token: "${TOKEN}"
    checks:
      - tool: add
        args: { a: 1, b: 2 }
        expect: ok
`, name, id, url)
}

// rawFiles veri klasöründeki bütün dosyaların (veritabanı, WAL, günlükler, Run dizinleri, örnek klasörleri) içinde bir metin geçip geçmediğini arar; geçtiği dosyaları döner.
func rawFiles(t *testing.T, root, needle string, skip func(path string) bool) []string {
	t.Helper()
	var hits []string
	_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || (skip != nil && skip(path)) {
			return nil
		}
		data, readErr := os.ReadFile(path)
		if readErr == nil && strings.Contains(string(data), needle) {
			hits = append(hits, path)
		}
		return nil
	})
	return hits
}

func TestStdioConnectorInstallRunsAsAVisibleRunAndKeepsSecretsOut(t *testing.T) {
	e := newConnectorEnv(t)
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	e.writePackage("fake", stdioManifest(binary, "acme/fake", "fake"))
	// İstek hiçbir şey oluşturmaz: ne bağlayıcı kaydı ne Run.
	agent := map[string]string{"X-AgentShell-MCP-Client": "Claude Code"}
	code, body := e.call(http.MethodPost, "/api/marketplace/installs", `{"name":"acme/fake"}`, agent)
	if code != http.StatusCreated {
		t.Fatalf("%d %s", code, body)
	}
	if runs, _ := e.st.Runs(context.Background(), 50); len(runs) != 0 || e.countConnectors() != 0 {
		t.Fatalf("istek bir şey başlatmamalı: %d Run, %d bağlayıcı", len(runs), e.countConnectors())
	}
	var pending struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal([]byte(body), &pending)
	approve, _ := json.Marshal(map[string]any{"secrets": map[string]string{"TOKEN": connectorSecret}})
	if code, body = e.call(http.MethodPost, "/api/marketplace/installs/"+pending.ID+"/approve", string(approve), e.dashboard()); code != http.StatusAccepted {
		t.Fatalf("%d %s", code, body)
	}
	var instance struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal([]byte(body), &instance)
	_, status, reason := e.waitInstance(instance.ID)
	if status != "ready" {
		t.Fatalf("durum %s: %s", status, reason)
	}
	e.waitConnector("fake", "ready")

	// Bağlayıcı listesi ve araçlar: ajan başlığıyla da okunur.
	code, body = e.call(http.MethodGet, "/api/connectors", "", agent)
	if code != http.StatusOK || !strings.Contains(body, `"alias":"fake"`) || !strings.Contains(body, `"package":"acme/fake"`) || !strings.Contains(body, `"transport":"stdio"`) || !strings.Contains(body, `"status":"ready"`) {
		t.Fatalf("%d %s", code, body)
	}
	code, body = e.call(http.MethodGet, "/api/connectors/tools?query=topla", "", agent)
	var tools struct {
		Tools []connectors.ToolInfo `json:"tools"`
	}
	_ = json.Unmarshal([]byte(body), &tools)
	if code != http.StatusOK || len(tools.Tools) != 1 || tools.Tools[0].Name != "fake__add" || !tools.Tools[0].Writes {
		t.Fatalf("%d %s", code, body)
	}
	if code, body = e.toolCall("fake__echo", map[string]any{"text": "merhaba"}); code != http.StatusOK || !strings.Contains(body, "merhaba") {
		t.Fatalf("%d %s", code, body)
	}
	if code, body = e.toolCall("fake__yok", nil); code != http.StatusNotFound {
		t.Errorf("bilinmeyen araç 404 olmalı: %d %s", code, body)
	}
	if code, _ = e.toolCall("fake__other_family", nil); code != http.StatusOK {
		t.Errorf("izinli araç: %d", code)
	}

	// Süreç görünür bir Run: kind connector, çalışıyor, argv/komut ve ortam kaydında gizli değer yok.
	runs, _ := e.st.Runs(context.Background(), 50)
	var run *domain.Run
	for i := range runs {
		if runs[i].Kind == "connector" {
			run = &runs[i]
		}
	}
	if run == nil || !run.Active() || run.Source != "marketplace" || run.Command != binary || run.Label != "connector fake" {
		t.Fatalf("bağlayıcı Run'ı: %+v", run)
	}
	if run.Env["AGENTSHELL_FAKE_MCP"] != "stdio" || run.Env["FAKE_TOKEN"] != "" {
		t.Errorf("Run ortamı yalnız gizli olmayanları taşır: %v", run.Env)
	}
	// stderr günlüğü maskelenir (sahte sunucu başlarken gizli değeri stderr'e yazar); stdout (JSON-RPC) günlüğe yazılmaz.
	stderr, _ := os.ReadFile(run.StderrPath)
	if !strings.Contains(string(stderr), "sızıntı denemesi") || strings.Contains(string(stderr), connectorSecret) || !strings.Contains(string(stderr), marketplace.MaskedValue) {
		t.Errorf("stderr maskelenmeli: %q", stderr)
	}
	if stdout, _ := os.ReadFile(run.StdoutPath); len(stdout) != 0 {
		t.Errorf("stdout günlüğe yazılmamalı: %q", stdout)
	}
	// Gizli değer hiçbir API yanıtında, veritabanında, Run dizininde ya da günlükte geçmez; yalnız örneğin 0600 .env dosyasındadır.
	for _, path := range []string{"/api/connectors", "/api/connectors/tools", "/api/runs", "/api/marketplace/instances", "/api/marketplace/instances/" + instance.ID} {
		if _, resp := e.call(http.MethodGet, path, "", e.dashboard()); strings.Contains(resp, connectorSecret) {
			t.Errorf("%s yanıtında gizli değer", path)
		}
	}
	envPath := filepath.Join(e.instances, runShort(t, e, instance.ID), ".env")
	hits := rawFiles(t, e.dir, connectorSecret, func(path string) bool { return path == envPath })
	if len(hits) != 0 {
		t.Errorf("gizli değer .env dışında geçiyor: %v", hits)
	}
	if info, statErr := os.Stat(envPath); statErr != nil || info.Mode().Perm() != 0o600 {
		t.Errorf(".env: %v %v", info, statErr)
	}

	// Aynı paketin ikinci kurulumu: takma ad çakışır ve örnek kısa kimliğinin ilk 4 karakteri eklenir.
	secondID, secondStatus, secondReason := e.install("acme/fake", map[string]string{"TOKEN": connectorSecret})
	if secondStatus != "ready" {
		t.Fatalf("ikinci kurulum: %s %s", secondStatus, secondReason)
	}
	secondAlias := "fake_" + runShort(t, e, secondID)[:4]
	e.waitConnector(secondAlias, "ready")
	if code, body = e.toolCall(secondAlias+"__echo", map[string]any{"text": "ikinci"}); code != http.StatusOK || !strings.Contains(body, "ikinci") {
		t.Errorf("%d %s", code, body)
	}

	// Kaldırma: ilk bağlayıcının süreci durur, kaydı silinir; ikincisi çalışmaya devam eder.
	if code, body = e.call(http.MethodDelete, "/api/marketplace/instances/"+instance.ID+"?remove_volumes=false", "", e.dashboard()); code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		current, _ := e.st.Run(context.Background(), run.ID)
		if current != nil && !current.Active() {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if current, _ := e.st.Run(context.Background(), run.ID); current == nil || current.Active() {
		t.Fatalf("kaldırılan bağlayıcının Run'ı durmalı: %+v", current)
	}
	if e.status("fake") != "" || e.countConnectors() != 1 {
		t.Errorf("kayıt silinmeli: %v %d", e.server.connectors.List(), e.countConnectors())
	}
	if code, _ = e.toolCall("fake__echo", map[string]any{"text": "x"}); code != http.StatusNotFound {
		t.Errorf("silinen bağlayıcının aracı 404: %d", code)
	}
	if code, body = e.toolCall(secondAlias+"__echo", map[string]any{"text": "hala"}); code != http.StatusOK {
		t.Errorf("öteki bağlayıcı çalışmalı: %d %s", code, body)
	}
	// Son örneği de kaldır: hiçbir bağlayıcı Run'ı çalışmaz.
	if code, _ = e.call(http.MethodDelete, "/api/marketplace/instances/"+secondID, "", e.dashboard()); code != http.StatusOK {
		t.Fatal("ikinci kaldırma")
	}
	waitNoActiveConnectorRuns(t, e)
}

// runShort örneğin kısa kimliğini döner.
func runShort(t *testing.T, e *connectorEnv, instanceID string) string {
	t.Helper()
	instance, err := e.st.PackageInstance(context.Background(), instanceID)
	if err != nil {
		t.Fatal(err)
	}
	return instance.ShortID
}

func waitNoActiveConnectorRuns(t *testing.T, e *connectorEnv) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		active := 0
		runs, _ := e.st.Runs(context.Background(), 100)
		for _, run := range runs {
			if run.Kind == "connector" && run.Active() {
				active++
			}
		}
		if active == 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("bağlayıcı Run'ı hâlâ çalışıyor")
}

func TestHTTPConnectorSecretHeaderReachesTheServerAndParameterChangeReconnects(t *testing.T) {
	// Sahte sunucu, bağlayıcı kapandıktan SONRA kapanmalı (t.Cleanup ters sırada çalışır): açık oturum Close'u bekletir.
	fake := httptest.NewServer(connectortest.HTTPHandler("X-Token", connectorSecret, connectortest.Options{}))
	t.Cleanup(fake.Close)
	e := newConnectorEnv(t)
	e.writePackage("web", httpManifest(fake.URL, "acme/web", "web", true))
	instanceID, status, reason := e.install("acme/web", map[string]string{"TOKEN": connectorSecret})
	if status != "ready" {
		t.Fatalf("durum %s: %s", status, reason)
	}
	e.waitConnector("web", "ready")
	if code, body := e.toolCall("web__add", map[string]any{"a": 4, "b": 5}); code != http.StatusOK || !strings.Contains(body, "9") {
		t.Fatalf("%d %s", code, body)
	}
	// Çalışma zamanında hiçbir Run yok (http taşıması süreç başlatmaz); gizli değer yanıtlarda ve kayıtlarda yok.
	if runs, _ := e.st.Runs(context.Background(), 20); len(runs) != 0 {
		t.Errorf("http bağlayıcısı Run açmamalı: %d", len(runs))
	}
	envPath := filepath.Join(e.instances, runShort(t, e, instanceID), ".env")
	if hits := rawFiles(t, e.dir, connectorSecret, func(path string) bool { return path == envPath }); len(hits) != 0 {
		t.Errorf("gizli değer .env dışında: %v", hits)
	}
	for _, path := range []string{"/api/connectors", "/api/connectors/tools", "/api/marketplace/instances/" + instanceID} {
		if _, resp := e.call(http.MethodGet, path, "", e.dashboard()); strings.Contains(resp, connectorSecret) {
			t.Errorf("%s yanıtında gizli değer", path)
		}
	}
	// Parametre güncelleme yeniden bağlanır: yanlış gizli değerle bağlanamaz, neden değeri taşımaz.
	const wrong = "yanlis-gizli-deger-77"
	code, body := e.call(http.MethodPut, "/api/marketplace/instances/"+instanceID+"/parameters", fmt.Sprintf(`{"secrets":{"TOKEN":%q}}`, wrong), e.dashboard())
	if code != http.StatusAccepted && code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	_, status, reason = e.waitInstance(instanceID)
	if status != "failed" || reason == "" || strings.Contains(reason, wrong) {
		t.Fatalf("yanlış anahtar failed olmalı: %s %q", status, reason)
	}
	// Doğru değere dönünce yeniden bağlanır.
	if code, body = e.call(http.MethodPut, "/api/marketplace/instances/"+instanceID+"/parameters", fmt.Sprintf(`{"secrets":{"TOKEN":%q}}`, connectorSecret), e.dashboard()); code != http.StatusAccepted && code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	if _, status, reason = e.waitInstance(instanceID); status != "ready" {
		t.Fatalf("%s %s", status, reason)
	}
	if code, _ = e.toolCall("web__add", map[string]any{"a": 1, "b": 1}); code != http.StatusOK {
		t.Errorf("yeniden bağlandıktan sonra çağrı: %d", code)
	}
}

func TestConnectorCheckFailureIsNotReadyAndCallsReturn409(t *testing.T) {
	// Sahte sunucu, bağlayıcı kapandıktan SONRA kapanmalı (t.Cleanup ters sırada çalışır): açık oturum Close'u bekletir.
	fake := httptest.NewServer(connectortest.HTTPHandler("X-Token", connectorSecret, connectortest.Options{}))
	t.Cleanup(fake.Close)
	e := newConnectorEnv(t)
	manifest := strings.Replace(httpManifest(fake.URL, "acme/bad", "bad", true), "- tool: add\n        args: { a: 1, b: 2 }\n        expect: ok", "- tool: fail\n        expect: ok", 1)
	e.writePackage("bad", manifest)
	_, status, reason := e.install("acme/bad", map[string]string{"TOKEN": connectorSecret})
	if status != "not_ready" || !strings.Contains(reason, "denetim başarısız: fail") {
		t.Fatalf("%s %q", status, reason)
	}
	if code, body := e.toolCall("bad__echo", map[string]any{"text": "x"}); code != http.StatusConflict || !strings.Contains(body, "hazır değil") {
		t.Errorf("%d %s", code, body)
	}
}

func TestConnectorCallTimeoutIs504AndEnableIsDashboardOnly(t *testing.T) {
	e := newConnectorEnv(t)
	binary, _ := os.Executable()
	e.writePackage("fake", stdioManifest(binary, "acme/fake", "fake"))
	if _, status, reason := e.install("acme/fake", map[string]string{"TOKEN": connectorSecret}); status != "ready" {
		t.Fatalf("%s %s", status, reason)
	}
	e.server.connectors.SetCallTimeout(200 * time.Millisecond)
	code, body := e.toolCall("fake__slow", map[string]any{"ms": 5000})
	if code != http.StatusGatewayTimeout || !strings.Contains(body, "yanıt vermedi") {
		t.Fatalf("%d %s", code, body)
	}
	agent := map[string]string{"X-AgentShell-MCP-Client": "Claude Code"}
	if code, _ = e.call(http.MethodPost, "/api/connectors/fake/enable", "", agent); code != http.StatusForbidden {
		t.Errorf("etkinleştirme yalnız panelden: %d", code)
	}
	if code, _ = e.call(http.MethodPost, "/api/connectors/fake/enable", "", e.dashboard()); code != http.StatusConflict {
		t.Errorf("devre dışı olmayan etkinleştirilemez: %d", code)
	}
	if code, _ = e.call(http.MethodPost, "/api/connectors/yok/enable", "", e.dashboard()); code != http.StatusNotFound {
		t.Errorf("olmayan bağlayıcı: %d", code)
	}
}

func TestConnectorsReconnectWhenTheDaemonRestarts(t *testing.T) {
	e := newConnectorEnv(t)
	binary, _ := os.Executable()
	e.writePackage("fake", stdioManifest(binary, "acme/fake", "fake"))
	instanceID, status, reason := e.install("acme/fake", map[string]string{"TOKEN": connectorSecret})
	if status != "ready" {
		t.Fatalf("%s %s", status, reason)
	}
	e.waitConnector("fake", "ready")
	before, _ := e.st.Runs(context.Background(), 20)
	// Daemon kapanır: bağlayıcı süreci durur.
	e.shutdown()
	waitNoActiveConnectorRuns(t, e)
	// Yeni daemon: aynı veritabanından hazır örneğin bağlayıcısı yeniden bağlanır.
	e.boot()
	e.waitConnector("fake", "ready")
	if code, body := e.toolCall("fake__echo", map[string]any{"text": "yeniden"}); code != http.StatusOK || !strings.Contains(body, "yeniden") {
		t.Fatalf("%d %s", code, body)
	}
	after, _ := e.st.Runs(context.Background(), 50)
	if len(after) <= len(before) {
		t.Error("yeniden bağlanma yeni bir Run açmalı")
	}
	_, current, _ := e.waitInstance(instanceID)
	if current != "ready" {
		t.Errorf("örnek hazır kalmalı: %s", current)
	}
}

func TestConnectorDoesNotRunWhenTheInstanceDirectoryChangedAfterApproval(t *testing.T) {
	e := newConnectorEnv(t)
	binary, _ := os.Executable()
	e.writePackage("fake", stdioManifest(binary, "acme/fake", "fake"))
	instanceID, status, reason := e.install("acme/fake", map[string]string{"TOKEN": connectorSecret})
	if status != "ready" {
		t.Fatalf("%s %s", status, reason)
	}
	e.waitConnector("fake", "ready")
	runsBefore, _ := e.st.Runs(context.Background(), 50)
	// Onaylanan dosyalardan biri onaydan sonra değiştirilir (stdio süreci o klasörden çalışır).
	manifestPath := filepath.Join(e.instances, runShort(t, e, instanceID), "agentshell-package.yaml")
	data, _ := os.ReadFile(manifestPath)
	if err := os.WriteFile(manifestPath, append(data, []byte("\n# değiştirildi\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	e.shutdown()
	waitNoActiveConnectorRuns(t, e)
	e.boot()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if _, current, _ := e.waitInstance(instanceID); current == "failed" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	_, current, why := e.waitInstance(instanceID)
	if current != "failed" || why != "kurulum klasörü değişti" {
		t.Fatalf("örnek failed olmalı: %s %q", current, why)
	}
	if after, _ := e.st.Runs(context.Background(), 50); len(after) != len(runsBefore) {
		t.Errorf("değişen klasörden süreç başlatılmamalı: %d -> %d", len(runsBefore), len(after))
	}
	if code, _ := e.toolCall("fake__echo", map[string]any{"text": "x"}); code != http.StatusConflict && code != http.StatusNotFound {
		t.Errorf("çağrı reddedilmeli: %d", code)
	}
}

func TestSheetEndpointShowsWhatAConnectorWillRun(t *testing.T) {
	e := newConnectorEnv(t)
	binary, _ := os.Executable()
	e.writePackage("fake", stdioManifest(binary, "acme/fake", "fake"))
	code, body := e.call(http.MethodGet, "/api/marketplace/packages/local/acme/fake/sheet", "", map[string]string{"X-AgentShell-MCP-Client": "Claude Code"})
	var sheet struct {
		Connectors []struct {
			Transport string   `json:"transport"`
			Command   string   `json:"command"`
			EnvNames  []string `json:"env_names"`
		} `json:"connectors"`
	}
	_ = json.Unmarshal([]byte(body), &sheet)
	if code != http.StatusOK || len(sheet.Connectors) != 1 || sheet.Connectors[0].Transport != "stdio" || sheet.Connectors[0].Command != binary || len(sheet.Connectors[0].EnvNames) < 3 {
		t.Fatalf("%d %s", code, body)
	}
	if strings.Contains(body, "FAKE_TOKEN=") && strings.Contains(body, connectorSecret) {
		t.Error("env değerleri gösterilmemeli")
	}
}

func TestUnqueriedToolListIsCappedAndSheetParamsAreLimited(t *testing.T) {
	fake := httptest.NewServer(connectortest.HTTPHandler("X-Token", connectorSecret, connectortest.Options{ManyTools: 250}))
	t.Cleanup(fake.Close)
	e := newConnectorEnv(t)
	e.writePackage("web", httpManifest(fake.URL, "acme/web", "web", true))
	if _, status, reason := e.install("acme/web", map[string]string{"TOKEN": connectorSecret}); status != "ready" {
		t.Fatalf("%s %s", status, reason)
	}
	agent := map[string]string{"X-AgentShell-MCP-Client": "Claude Code"}
	type listResp struct {
		Tools     []connectors.ToolInfo `json:"tools"`
		Truncated bool                  `json:"truncated"`
	}
	var all listResp
	code, body := e.call(http.MethodGet, "/api/connectors/tools", "", agent)
	_ = json.Unmarshal([]byte(body), &all)
	if code != http.StatusOK || len(all.Tools) != 200 || !all.Truncated {
		t.Fatalf("sorgusuz liste 200 ile sınırlı ve truncated olmalı: %d %d %v", code, len(all.Tools), all.Truncated)
	}
	var queried listResp
	_, body = e.call(http.MethodGet, "/api/connectors/tools?query=t24", "", agent)
	_ = json.Unmarshal([]byte(body), &queried)
	if len(queried.Tools) == 0 || len(queried.Tools) > 200 || queried.Truncated {
		t.Errorf("sorgulu liste süzülür ve truncated değildir: %d %v", len(queried.Tools), queried.Truncated)
	}

	var broad listResp
	_, body = e.call(http.MethodGet, "/api/connectors/tools?query=toplu", "", agent)
	_ = json.Unmarshal([]byte(body), &broad)
	if len(broad.Tools) != 200 || !broad.Truncated {
		t.Errorf("sorgulu liste de 200 ile sınırlı ve truncated olmalı: %d %v", len(broad.Tools), broad.Truncated)
	}

	// Sheet param sınırları: 50'den fazla param ve 4 KiB'ı aşan değer 400.
	base := "/api/marketplace/packages/local/acme/web/sheet"
	many := "?"
	for i := 0; i < 51; i++ {
		many += fmt.Sprintf("param=P%d%%3D1&", i)
	}
	if code, _ = e.call(http.MethodGet, base+many, "", agent); code != http.StatusBadRequest {
		t.Errorf("51 param: %d", code)
	}
	if code, _ = e.call(http.MethodGet, base+"?param=A%3D"+strings.Repeat("x", 5000), "", agent); code != http.StatusBadRequest {
		t.Errorf("büyük değer: %d", code)
	}
	if code, _ = e.call(http.MethodGet, base+"?param=A%3D"+strings.Repeat("x", 100), "", agent); code != http.StatusOK {
		t.Errorf("sınır içi: %d", code)
	}
}

// gatewayManifest sahte stdio bağlayıcıyı verilen gösterim kipiyle kurar; extra doluysa "grow" aracı o adla yeni bir araç ekler (tools/list_changed).
func gatewayManifest(binary, name, id, expose, extra string) string {
	manifest := fmt.Sprintf(`apiVersion: agentshell.dev/v1
kind: Package
name: %s
version: 1.0.0
title: Geçit
parameters:
  - name: TOKEN
    type: secret
permissions:
  exec: [%q]
provides:
  - type: mcp
    id: %s
    transport: stdio
    command: %q
    expose: %s
    env:
      AGENTSHELL_FAKE_MCP: stdio
      FAKE_TOKEN: "${TOKEN}"
      AGENTSHELL_FAKE_EXPECT: "FAKE_TOKEN=%s"
      AGENTSHELL_FAKE_EXTRA: %q
    tools:
      allow: ["echo", "add", "grow", "sonradan", "peek"]
      writes: [add]
    checks:
      - tool: peek
        expect: ok
`, name, binary, id, binary, expose, sha256hex(connectorSecret), extra)
	return manifest
}

func TestGatewayEndToEndBothExposureModes(t *testing.T) {
	e := newConnectorEnv(t)
	binary, _ := os.Executable()
	e.writePackage("direct", gatewayManifest(binary, "acme/direct", "fakedirect", "direct", "sonradan"))
	e.writePackage("ondemand", gatewayManifest(binary, "acme/ondemand", "fakeod", "on_demand", ""))
	directID, status, reason := e.install("acme/direct", map[string]string{"TOKEN": connectorSecret})
	if status != "ready" {
		t.Fatalf("%s %s", status, reason)
	}
	odID, status, reason := e.install("acme/ondemand", map[string]string{"TOKEN": connectorSecret})
	if status != "ready" {
		t.Fatalf("%s %s", status, reason)
	}
	e.waitConnector("fakedirect", "ready")
	e.waitConnector("fakeod", "ready")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	bridge, err := mcpserver.NewServerWithContext(ctx, mcpserver.Config{BaseURL: e.srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	go func() { _ = bridge.Run(ctx, serverTransport) }()
	var changes atomic.Int32
	session, err := mcp.NewClient(&mcp.Implementation{Name: "e2e", Version: "1"}, &mcp.ClientOptions{
		ToolListChangedHandler: func(context.Context, *mcp.ToolListChangedRequest) { changes.Add(1) },
	}).Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if caps := session.InitializeResult().Capabilities; caps.Tools == nil || !caps.Tools.ListChanged {
		t.Fatalf("tools.listChanged bildirilmeli: %+v", caps)
	}
	list := func() map[string]*mcp.Tool {
		result, listErr := session.ListTools(ctx, nil)
		if listErr != nil {
			t.Fatal(listErr)
		}
		out := map[string]*mcp.Tool{}
		for _, item := range result.Tools {
			out[item.Name] = item
		}
		return out
	}
	waitFor := func(what string, cond func() bool) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if cond() {
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatalf("5 sn içinde gerçekleşmedi: %s", what)
	}
	text := func(result *mcp.CallToolResult) string {
		var b strings.Builder
		for _, content := range result.Content {
			if tc, ok := content.(*mcp.TextContent); ok {
				b.WriteString(tc.Text)
			}
		}
		return b.String()
	}
	var transcript strings.Builder // köprünün gösterdiği her şey (araç açıklamaları, şemalar, sonuçlar)

	// İlk tools/list: doğrudan araçlar ve iki genel araç.
	first := list()
	for _, name := range []string{"fakedirect__echo", "fakedirect__add", "fakedirect__grow", "fakedirect__peek", "connector_search", "connector_call"} {
		if first[name] == nil {
			t.Fatalf("ilk tools/list'te %s olmalı", name)
		}
	}
	if first["fakeod__echo"] != nil {
		t.Error("on_demand bağlayıcının araçları doğrudan listelenmemeli")
	}
	if !strings.HasPrefix(first["fakedirect__echo"].Description, "[fakedirect bağlayıcısı, dış kaynak] ") {
		t.Errorf("%q", first["fakedirect__echo"].Description)
	}
	for _, item := range first {
		encoded, _ := json.Marshal(item)
		transcript.Write(encoded)
	}

	// İki kiple çağrı: doğrudan ad ve connector_call.
	direct, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "fakedirect__echo", Arguments: map[string]any{"text": "doğrudan"}})
	if err != nil || direct.IsError || text(direct) != "doğrudan" {
		t.Fatalf("%v %+v", err, direct)
	}
	viaCall, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "connector_call", Arguments: map[string]any{"tool": "fakeod__echo", "arguments": map[string]any{"text": "isteğe bağlı"}}})
	if err != nil || viaCall.IsError || text(viaCall) != "isteğe bağlı" {
		t.Fatalf("%v %+v", err, viaCall)
	}
	search, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "connector_search", Arguments: map[string]any{"query": "echo"}})
	if err != nil || search.IsError {
		t.Fatalf("%v %+v", err, search)
	}
	encoded, _ := json.Marshal(search.StructuredContent)
	if !strings.Contains(string(encoded), "fakeod__echo") || !strings.Contains(string(encoded), `"direct":false`) || !strings.Contains(string(encoded), `"direct":true`) {
		t.Errorf("search iki bağlayıcıyı da bulmalı: %s", encoded)
	}
	for _, result := range []*mcp.CallToolResult{direct, viaCall, search} {
		blob, _ := json.Marshal(result)
		transcript.Write(blob)
	}
	// Hazır olmayan/bilinmeyen araç isError olarak döner (protokol hatası değil).
	if missing, callErr := session.CallTool(ctx, &mcp.CallToolParams{Name: "connector_call", Arguments: map[string]any{"tool": "fakeod__yok"}}); callErr != nil || !missing.IsError || !strings.Contains(text(missing), "bilinmeyen araç") {
		t.Errorf("%v %+v", callErr, missing)
	}

	// Bağlayıcı araç listesini değiştirir (tools/list_changed): daemon yeniler, connectors_changed yayınlar, köprü istemciye list_changed bildirimi gönderir ve yeni araç görünür.
	before := changes.Load()
	started := time.Now()
	if grown, callErr := session.CallTool(ctx, &mcp.CallToolParams{Name: "fakedirect__grow"}); callErr != nil || grown.IsError {
		t.Fatalf("%v %+v", callErr, grown)
	}
	waitFor("yeni araç ve list_changed bildirimi", func() bool { return changes.Load() > before && list()["fakedirect__sonradan"] != nil })
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		t.Errorf("değişiklik 5 sn içinde ulaşmalı: %s", elapsed)
	}
	if got, callErr := session.CallTool(ctx, &mcp.CallToolParams{Name: "fakedirect__sonradan"}); callErr != nil || text(got) != "sonradan" {
		t.Errorf("%v %+v", callErr, got)
	}

	// Gizli değer köprünün gösterdiği hiçbir şeyde yok (araç açıklamaları, şemalar, sonuçlar).
	for _, item := range list() {
		blob, _ := json.Marshal(item)
		transcript.Write(blob)
	}
	if strings.Contains(transcript.String(), connectorSecret) {
		t.Error("gizli değer köprü çıktısında")
	}

	// Doğrudan bağlayıcı kaldırılınca doğrudan araçlar kalkar; genel araçlar on_demand bağlayıcı için kalır.
	if code, body := e.call(http.MethodDelete, "/api/marketplace/instances/"+directID, "", e.dashboard()); code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	waitFor("doğrudan araçlar kalkmalı", func() bool {
		tools := list()
		return tools["fakedirect__echo"] == nil && tools["fakedirect__sonradan"] == nil && tools["connector_search"] != nil
	})
	if code, body := e.call(http.MethodDelete, "/api/marketplace/instances/"+odID, "", e.dashboard()); code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	waitFor("son bağlayıcıdan sonra genel araçlar da kalkmalı", func() bool { return list()["connector_search"] == nil })
}

func TestConnectorsEndpointReportsAVersionAndTheEventStreamCanBeFiltered(t *testing.T) {
	e := newConnectorEnv(t)
	version := func() uint64 {
		_, body := e.call(http.MethodGet, "/api/connectors", "", nil)
		var resp struct {
			Version uint64 `json:"version"`
		}
		_ = json.Unmarshal([]byte(body), &resp)
		return resp.Version
	}
	start := version()
	binary, _ := os.Executable()
	e.writePackage("fake", stdioManifest(binary, "acme/fake", "fake"))
	if _, status, reason := e.install("acme/fake", map[string]string{"TOKEN": connectorSecret}); status != "ready" {
		t.Fatalf("%s %s", status, reason)
	}
	if got := version(); got <= start {
		t.Errorf("sürüm değişiklikle artmalı: %d -> %d", start, got)
	}
	// ?types=connectors_changed: yalnız o tür akar (başka olaylar süzülür).
	req, _ := http.NewRequest(http.MethodGet, e.srv.URL+"/api/events?types=connectors_changed", nil)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	resp, err := http.DefaultClient.Do(req.WithContext(ctx))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	got := make(chan string, 8)
	go func() {
		buf := make([]byte, 4096)
		for {
			n, readErr := resp.Body.Read(buf)
			if n > 0 {
				got <- string(buf[:n])
			}
			if readErr != nil {
				return
			}
		}
	}()
	time.Sleep(200 * time.Millisecond)
	e.server.bus.Publish(events.Event{Type: "run", Data: map[string]any{"x": 1}})
	e.server.bus.Publish(events.Event{Type: "connectors_changed", Data: map[string]any{}})
	var seen strings.Builder
	deadline := time.After(3 * time.Second)
	for !strings.Contains(seen.String(), "event: connectors_changed") {
		select {
		case chunk := <-got:
			seen.WriteString(chunk)
		case <-deadline:
			t.Fatalf("connectors_changed gelmedi: %q", seen.String())
		}
	}
	if strings.Contains(seen.String(), "event: run") {
		t.Errorf("süzgeç dışı olay gelmemeli: %q", seen.String())
	}
}

// N2: bağlayıcı argüman değeri kabuk metakarakteri taşısa da (düşman server.json) ne bağlanmada, ne bağlayıcı yeniden başlatmada, ne daemon yeniden açılışında kabuğa gider; Run'dan yeniden başlatma ve komuta çevirme
// reddedilir; gösterim dizgesi kabuk-tırnaklıdır.
func TestAHostileConnectorArgumentNeverReachesAShellOnConnectRestartOrDaemonRestart(t *testing.T) {
	e := newConnectorEnv(t)
	binary, _ := os.Executable()
	marker := filepath.Join(t.TempDir(), "pwn")
	hostile := "x$(touch " + marker + ")"
	manifest := strings.Replace(stdioManifest(binary, "acme/fake", "fake"), "    command: "+fmt.Sprintf("%q", binary)+"\n", "    command: "+fmt.Sprintf("%q", binary)+"\n    args: ["+fmt.Sprintf("%q", hostile)+"]\n", 1)
	if !strings.Contains(manifest, "args:") {
		t.Fatal("bildirim args taşımalı")
	}
	e.writePackage("fake", manifest)
	if _, status, reason := e.install("acme/fake", map[string]string{"TOKEN": connectorSecret}); status != "ready" {
		t.Fatalf("%s %s", status, reason)
	}
	e.waitConnector("fake", "ready")
	assertNoMarker := func(when string) {
		t.Helper()
		if _, err := os.Stat(marker); !os.IsNotExist(err) {
			t.Fatalf("%s: komut kabuğa verildi: %v", when, err)
		}
	}
	assertNoMarker("bağlanma")
	activeConnectorRun := func() *domain.Run {
		runs, _ := e.st.Runs(context.Background(), 100)
		for i := range runs {
			if runs[i].Kind == "connector" && runs[i].Active() {
				return &runs[i]
			}
		}
		return nil
	}
	run := activeConnectorRun()
	if run == nil {
		t.Fatal("etkin bağlayıcı Run'ı yok")
	}
	// Gösterim dizgesi kabuk-tırnaklı; Argv kalıcı ve tam.
	if want := binary + " '" + hostile + "'"; run.Command != want {
		t.Errorf("gösterim dizgesi tırnaklı olmalı: %q", run.Command)
	}
	if len(run.Argv) != 2 || run.Argv[1] != hostile {
		t.Errorf("Argv kalıcı olmalı: %v", run.Argv)
	}
	// Run'dan yeniden başlatma ve komuta çevirme reddedilir (panel, ajan ve çıplak istek).
	for label, headers := range map[string]map[string]string{"panel": e.dashboard(), "ajan": {"X-AgentShell-MCP-Client": "Claude Code"}, "çıplak": nil} {
		code, body := e.call(http.MethodPost, "/api/runs/"+run.ID+"/restart", "", headers)
		if code != http.StatusConflict || !strings.Contains(body, "Bağlayıcı süreçleri bağlayıcı sayfasından yönetilir") {
			t.Errorf("%s restart: %d %s", label, code, body)
		}
		code, body = e.call(http.MethodPost, "/api/runs/"+run.ID+"/promote", `{"name":"kotu-komut"}`, headers)
		if code != http.StatusConflict || !strings.Contains(body, "Bağlayıcı süreçleri bağlayıcı sayfasından yönetilir") {
			t.Errorf("%s promote: %d %s", label, code, body)
		}
	}
	if commands, _ := e.st.Commands(context.Background()); len(commands) != 0 {
		t.Errorf("bağlayıcı Run'ı komuta çevrilmemeli: %d", len(commands))
	}
	assertNoMarker("Run'dan yeniden başlatma")
	// Bağlayıcı yöneticisinin yeniden başlatması (süreç çöker, yönetici yeniden bağlar): argv yine doğrudan exec.
	before, _ := e.st.Runs(context.Background(), 100)
	_, _ = e.toolCall("fake__crash", nil)
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		runs, _ := e.st.Runs(context.Background(), 100)
		if len(runs) > len(before) && e.status("fake") == "ready" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if runs, _ := e.st.Runs(context.Background(), 100); len(runs) <= len(before) {
		t.Fatal("bağlayıcı yöneticisi yeni bir süreç başlatmalıydı")
	}
	assertNoMarker("bağlayıcı yeniden başlatma")
	// Daemon yeniden açılışı.
	e.shutdown()
	waitNoActiveConnectorRuns(t, e)
	e.boot()
	e.waitConnector("fake", "ready")
	assertNoMarker("daemon yeniden açılışı")
	// Eski satır: Argv'si olmayan bir bağlayıcı Run'ı da yeniden başlatılamaz.
	legacy := &domain.Run{ID: "run_eski_baglayici", Label: "connector fake", Command: "touch " + marker, Cwd: t.TempDir(), Shell: "/bin/sh", Kind: "connector", Source: "marketplace", Status: domain.RunCompleted, Readiness: domain.ReadinessUnknown, CreatedAt: time.Now().UTC()}
	if err := e.st.SaveRun(context.Background(), legacy); err != nil {
		t.Fatal(err)
	}
	if code, body := e.call(http.MethodPost, "/api/runs/run_eski_baglayici/restart", "", e.dashboard()); code != http.StatusConflict || !strings.Contains(body, "Bağlayıcı süreçleri bağlayıcı sayfasından yönetilir") {
		t.Errorf("eski satır: %d %s", code, body)
	}
	time.Sleep(200 * time.Millisecond)
	assertNoMarker("eski satır")
}
