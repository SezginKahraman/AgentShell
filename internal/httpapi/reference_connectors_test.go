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

	"github.com/agentshell/agentshell/internal/connectors"
	"github.com/agentshell/agentshell/internal/connectors/connectortest"
	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/mcpserver"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// installPackage bir yerleşik paketi ajan olarak ister (params JSON nesnesi, boş olabilir), panel olarak onaylar ve örneğin installing'den çıkmasını bekler.
func (e *connectorEnv) installPackage(name, paramsJSON string, secrets map[string]string) (instanceID, status, reason string) {
	e.t.Helper()
	agent := map[string]string{"X-AgentShell-MCP-Client": "Claude Code"}
	body := fmt.Sprintf(`{"name":%q}`, name)
	if paramsJSON != "" {
		body = fmt.Sprintf(`{"name":%q,"params":%s}`, name, paramsJSON)
	}
	code, resp := e.call(http.MethodPost, "/api/marketplace/installs", body, agent)
	var install struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal([]byte(resp), &install)
	if code != http.StatusCreated {
		e.t.Fatalf("istek: %d %s", code, resp)
	}
	approve, _ := json.Marshal(map[string]any{"secrets": secrets})
	code, resp = e.call(http.MethodPost, "/api/marketplace/installs/"+install.ID+"/approve", string(approve), e.dashboard())
	var instance struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal([]byte(resp), &instance)
	if code != http.StatusAccepted {
		e.t.Fatalf("onay: %d %s", code, resp)
	}
	return e.waitInstance(instance.ID)
}

// bridge gerçek bir köprüyü bellek içi taşımayla bağlar ve bir istemci oturumu verir.
func (e *connectorEnv) bridge(ctx context.Context) *mcp.ClientSession {
	e.t.Helper()
	server, err := mcpserver.NewServerWithContext(ctx, mcpserver.Config{BaseURL: e.srv.URL})
	if err != nil {
		e.t.Fatal(err)
	}
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	go func() { _ = server.Run(ctx, serverTransport) }()
	session, err := mcp.NewClient(&mcp.Implementation{Name: "e2e", Version: "1"}, nil).Connect(ctx, clientTransport, nil)
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { _ = session.Close() })
	return session
}

func resultText(result *mcp.CallToolResult) string {
	var b strings.Builder
	for _, content := range result.Content {
		if tc, ok := content.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

func toolNames(t *testing.T, ctx context.Context, session *mcp.ClientSession) map[string]*mcp.Tool {
	t.Helper()
	result, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]*mcp.Tool{}
	for _, tool := range result.Tools {
		out[tool.Name] = tool
	}
	return out
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("10 sn içinde gerçekleşmedi: %s", what)
}

func TestBuiltinNotesPackageRunsTheWholeConnectorPathAndUninstallsCleanly(t *testing.T) {
	e := newConnectorEnv(t)
	ap := &approvalEnv{connectorEnv: e, agent: map[string]string{"X-AgentShell-MCP-Client": "Claude Code"}}
	instanceID, status, reason := e.installPackage("agentshell/notes", "", nil)
	if status != "ready" {
		t.Fatalf("%s %s", status, reason)
	}
	e.waitConnector("notes", "ready")

	// Kayıt: komut bu ikilinin mutlak yolu, çalışma klasörü örnek klasörü, yazan araçlar işaretli, gösterim doğrudan.
	rec, ok := e.server.connectorRecord(context.Background(), "notes")
	self, _ := os.Executable()
	if !ok || rec.Command != domain.SelfCommand || len(rec.Args) != 1 || rec.Args[0] != "connector-notes" || rec.Expose != "direct" || strings.Join(rec.Writes, ",") != "notes_add,notes_delete" || !strings.HasPrefix(rec.Dir, e.instances) {
		t.Fatalf("%+v", rec)
	}
	// Süreç, bağlantı anında çözülen bu ikilinin yoluyla başladı (kayıtta değil).
	runs, _ := e.m.Store().Runs(context.Background(), 500)
	found := false
	for _, run := range runs {
		if run.Kind == "connector" && strings.HasPrefix(run.Command, self+" connector-notes") {
			found = true
		}
	}
	if !found {
		t.Errorf("bağlayıcı süreci %s ile başlamalı: %+v", self, runs)
	}
	// Manifest denetimi (notes_list) bağlayıcı hazır olmadan çalıştı ve kayda geçti.
	if rows, _ := e.st.ConnectorCalls(context.Background(), rec.ID, 50, 0); len(rows) == 0 || rows[len(rows)-1].RealTool != "notes_list" {
		t.Errorf("denetim çağrısı kayıtta olmalı: %+v", rows)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	session := e.bridge(ctx)
	// Dört araç, doğrudan ajanın listesinde (connector_search gerekmeden).
	var tools map[string]*mcp.Tool
	eventually(t, "dört doğrudan araç", func() bool {
		tools = toolNames(t, ctx, session)
		return tools["notes__notes_list"] != nil && tools["notes__notes_get"] != nil && tools["notes__notes_add"] != nil && tools["notes__notes_delete"] != nil
	})
	if !strings.Contains(tools["notes__notes_add"].Description, "yazar") && !strings.Contains(strings.ToLower(tools["notes__notes_add"].Description), "onay") {
		t.Errorf("yazan araç açıklaması onayı belirtmeli: %q", tools["notes__notes_add"].Description)
	}
	notesFile := func() []string {
		files, _ := filepath.Glob(filepath.Join(e.instances, "*", "notes.json"))
		return files
	}
	callAsync := func(tool string, args map[string]any) <-chan *mcp.CallToolResult {
		out := make(chan *mcp.CallToolResult, 1)
		go func() {
			result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
			if err != nil {
				result = &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: err.Error()}}}
			}
			out <- result
		}()
		return out
	}

	// notes_add onay bekler; onaylanmadan not yok. Onaylanınca not var.
	added := callAsync("notes__notes_add", map[string]any{"title": "Toplantı", "body": "Cuma 10:00"})
	pending := ap.waitPending(1)
	if pending[0].Tool != "notes__notes_add" || pending[0].Alias != "notes" {
		t.Fatalf("%+v", pending[0])
	}
	select {
	case got := <-added:
		t.Fatalf("onaysız çağrı tamamlanmamalı: %+v", got)
	case <-time.After(300 * time.Millisecond):
	}
	if len(notesFile()) != 0 {
		t.Fatal("onaydan önce not dosyası olmamalı")
	}
	if code, body := ap.approve(pending[0]); code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	select {
	case got := <-added:
		if got.IsError || resultText(got) != `{"id":1}` {
			t.Fatalf("%+v", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("onaylanan çağrı tamamlanmalı")
	}
	if len(notesFile()) != 1 {
		t.Fatalf("not dosyası örnek klasöründe olmalı: %v", notesFile())
	}
	// Okuma araçları onay istemez.
	listed, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "notes__notes_list"})
	if err != nil || listed.IsError || !strings.Contains(resultText(listed), "Toplantı") {
		t.Fatalf("%v %+v", err, listed)
	}
	got, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "notes__notes_get", Arguments: map[string]any{"id": 1}})
	if err != nil || got.IsError || !strings.Contains(resultText(got), "Cuma 10:00") {
		t.Fatalf("%v %+v", err, got)
	}
	if left := ap.pending(e.dashboard()); len(left) != 0 {
		t.Fatalf("okuma onay açmamalı: %+v", left)
	}

	// notes_delete reddedilir: not kalır.
	deleted := callAsync("notes__notes_delete", map[string]any{"id": 1})
	pending = ap.waitPending(1)
	if code, body := e.call(http.MethodPost, "/api/connector-approvals/"+pending[0].ID+"/deny", "", e.dashboard()); code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	select {
	case res := <-deleted:
		if !res.IsError || !strings.Contains(resultText(res), "reddetti") {
			t.Fatalf("%+v", res)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("reddedilen çağrı dönmeli")
	}
	if again, callErr := session.CallTool(ctx, &mcp.CallToolParams{Name: "notes__notes_list"}); callErr != nil || !strings.Contains(resultText(again), "Toplantı") {
		t.Fatalf("not reddedilen silmeden sonra kalmalı: %v %+v", callErr, again)
	}

	// Çağrı kaydı: ekleme tamam, silme reddedildi.
	statuses := map[string]string{}
	rows, _ := e.st.ConnectorCalls(context.Background(), rec.ID, 50, 0)
	for _, row := range rows {
		if row.RealTool == "notes_add" || row.RealTool == "notes_delete" {
			statuses[row.RealTool] = row.Status
		}
	}
	if statuses["notes_add"] != "ok" || statuses["notes_delete"] != connectors.StatusDenied {
		t.Errorf("%v", statuses)
	}

	// Kaldırma her şeyi siler: bağlayıcı kaydı, doğrudan araçlar, süreç ve örnek klasörü.
	if code, body := e.call(http.MethodDelete, "/api/marketplace/instances/"+instanceID, "", e.dashboard()); code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	eventually(t, "doğrudan araçlar kalkmalı", func() bool {
		current := toolNames(t, ctx, session)
		return current["notes__notes_add"] == nil && current["connector_search"] == nil
	})
	if e.countConnectors() != 0 || len(e.server.connectors.List()) != 0 {
		t.Errorf("bağlayıcı kaydı kalmamalı: %d %v", e.countConnectors(), e.server.connectors.List())
	}
	if len(notesFile()) != 0 {
		t.Errorf("örnek klasörü silinmeli: %v", notesFile())
	}
	runs, _ = e.m.Store().Runs(context.Background(), 500)
	for _, run := range runs {
		if run.Kind == "connector" && run.Active() {
			t.Errorf("bağlayıcı süreci durmalı: %+v", run)
		}
	}
}

func TestBuiltinHTTPMCPPackageConnectsWithTheTokenAndKeepsItInsideTheInstanceEnv(t *testing.T) {
	const token = "uzak-sunucu-anahtari-7731"
	var seenMu sync.Mutex
	var seen []string
	remote := connectortest.HTTPHandler("Authorization", "Bearer "+token, connectortest.Options{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenMu.Lock()
		seen = append(seen, r.Header.Get("Authorization"))
		seenMu.Unlock()
		remote.ServeHTTP(w, r)
	}))
	// Sahte sunucular ortamdan ÖNCE kapatılmamalı (açık MCP oturumları Close'u bloklar): temizlik sırası ters olduğundan ortamdan önce kaydedilir.
	t.Cleanup(srv.Close)
	// Çıplak anahtar isteyen ikinci sunucu: AUTH_SCHEME boş.
	const rawToken = "ciplak-anahtar-5521"
	rawServer := httptest.NewServer(connectortest.HTTPHandler("Authorization", rawToken, connectortest.Options{}))
	t.Cleanup(rawServer.Close)

	e := newConnectorEnv(t)
	// Geçersiz adres kurulumda reddedilir (desen).
	agent := map[string]string{"X-AgentShell-MCP-Client": "Claude Code"}
	if code, body := e.call(http.MethodPost, "/api/marketplace/installs", `{"name":"agentshell/http-mcp","params":{"MCP_URL":"http://example.com/mcp"}}`, agent); code == http.StatusCreated || !strings.Contains(body, "biçime uymuyor") {
		t.Fatalf("düz http dış adres reddedilmeli: %d %s", code, body)
	}
	firstID, status, reason := e.installPackage("agentshell/http-mcp", fmt.Sprintf(`{"MCP_URL":%q}`, srv.URL), map[string]string{"TOKEN": token})
	if status != "ready" {
		t.Fatalf("%s %s", status, reason)
	}
	e.waitConnector("remote", "ready")
	_, status, reason = e.installPackage("agentshell/http-mcp", fmt.Sprintf(`{"MCP_URL":%q,"AUTH_SCHEME":""}`, rawServer.URL), map[string]string{"TOKEN": rawToken})
	if status != "ready" {
		t.Fatalf("%s %s", status, reason)
	}
	var second string
	for _, info := range e.server.connectors.List() {
		if info.Alias != "remote" {
			second = info.Alias
		}
	}
	if !strings.HasPrefix(second, "remote_") {
		t.Fatalf("ikinci kurulum sonek almalı: %q", second)
	}
	e.waitConnector(second, "ready")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	session := e.bridge(ctx)
	var transcript strings.Builder
	var search *mcp.CallToolResult
	eventually(t, "connector_search", func() bool {
		var err error
		search, err = session.CallTool(ctx, &mcp.CallToolParams{Name: "connector_search", Arguments: map[string]any{"query": "echo"}})
		return err == nil && !search.IsError && strings.Contains(fmt.Sprint(search.StructuredContent), "remote__echo")
	})
	blob, _ := json.Marshal(search)
	transcript.Write(blob)
	for name, tool := range toolNames(t, ctx, session) {
		encoded, _ := json.Marshal(tool)
		transcript.WriteString(name)
		transcript.Write(encoded)
	}
	// on_demand: araç doğrudan listelenmez, connector_call ile çalışır.
	if toolNames(t, ctx, session)["remote__echo"] != nil {
		t.Error("on_demand bağlayıcının aracı doğrudan listelenmemeli")
	}
	for _, alias := range []string{"remote", second} {
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "connector_call", Arguments: map[string]any{"tool": alias + "__echo", "arguments": map[string]any{"text": "merhaba " + alias}}})
		if err != nil || result.IsError || resultText(result) != "merhaba "+alias {
			t.Fatalf("%s: %v %+v", alias, err, result)
		}
		encoded, _ := json.Marshal(result)
		transcript.Write(encoded)
	}
	seenMu.Lock()
	if len(seen) == 0 || seen[len(seen)-1] != "Bearer "+token {
		t.Errorf("sunucu Authorization: Bearer <anahtar> görmeli (%d istek)", len(seen))
	}
	seenMu.Unlock()
	// Anahtar yalnız örneğin .env dosyasında: veri klasöründeki başka hiçbir dosyada (veritabanı, günlük, kayıtlar) ve köprü çıktısında yok.
	for _, secret := range []string{token, rawToken} {
		if strings.Contains(transcript.String(), secret) {
			t.Errorf("anahtar köprü çıktısında")
		}
		inEnv := 0
		_ = filepath.Walk(e.dir, func(path string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() {
				return nil
			}
			data, readErr := os.ReadFile(path)
			if readErr != nil || !strings.Contains(string(data), secret) {
				return nil
			}
			if filepath.Base(path) == ".env" && strings.HasPrefix(path, e.instances) {
				inEnv++
				return nil
			}
			t.Errorf("anahtar .env dışında bir dosyada: %s", path)
			return nil
		})
		if inEnv != 1 {
			t.Errorf("anahtar tam bir örnek .env dosyasında olmalı: %d", inEnv)
		}
		for _, path := range []string{"/api/connectors", "/api/marketplace/instances", "/api/connector-approvals?status=pending", "/api/runs"} {
			if _, body := e.call(http.MethodGet, path, "", e.dashboard()); strings.Contains(body, secret) {
				t.Errorf("%s yanıtında anahtar", path)
			}
		}
	}
	// Kaldırma bağlayıcıyı ve araçlarını siler.
	if code, body := e.call(http.MethodDelete, "/api/marketplace/instances/"+firstID, "", e.dashboard()); code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	eventually(t, "remote bağlayıcısı kalkmalı", func() bool { return e.status("remote") == "" })
}
