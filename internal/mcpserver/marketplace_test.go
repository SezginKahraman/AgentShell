package mcpserver

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type recordedRequest struct {
	Method, Path, Query string
	Body                map[string]any
	Client              string
}

// marketSession sahte bir daemon'a bağlı MCP oturumu kurar; istekleri kaydeder.
func marketSession(t *testing.T, handler func(w http.ResponseWriter, r *http.Request, body map[string]any) bool) (*mcp.ClientSession, *[]recordedRequest, string) {
	t.Helper()
	var mu sync.Mutex
	var requests []recordedRequest
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		mu.Lock()
		requests = append(requests, recordedRequest{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Body: body, Client: r.Header.Get("X-AgentShell-MCP-Client")})
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if !handler(w, r, body) {
			http.NotFound(w, r)
		}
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
	return session, &requests, daemon.URL
}

func resultText(result *mcp.CallToolResult) string {
	var sb strings.Builder
	for _, content := range result.Content {
		if text, ok := content.(*mcp.TextContent); ok {
			sb.WriteString(text.Text)
		}
	}
	if raw, err := json.Marshal(result.StructuredContent); err == nil {
		sb.Write(raw)
	}
	return sb.String()
}

func writeBody(w http.ResponseWriter, status int, body string) {
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

const maskedInstance = `{"id":"pk_1","short_id":"a1b2c3","name":"agentshell/postgres","version":"1.0.0","source":"builtin","status":"ready","ports":{"db:5432":54321},
"outputs":{"DATABASE_URL":"postgres://app:•••@127.0.0.1:54321/app"},"secret_outputs":["DATABASE_URL"],
"connection":[{"name":"DATABASE_URL","value":"postgres://app:•••@127.0.0.1:54321/app","secret":true},{"name":"PGPORT","value":"54321"}]}`

func marketHandler(w http.ResponseWriter, r *http.Request, body map[string]any) bool {
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/api/marketplace/packages":
		writeBody(w, 200, `{"packages":[{"name":"agentshell/postgres","version":"1.0.0","types":["app"],"source":"builtin","source_label":"Yerleşik","verified":true,"valid":true,"installable":true,"description":"Yerel geliştirme için PostgreSQL 16.","problems":null,"digest":"sha256:x","Dir":""},
{"name":"acme/bad","version":"","types":[],"source":"local","source_label":"Yerel","verified":true,"valid":false,"installable":false,"problems":[{"path":"compose","message":"yok"}]}],"warnings":["Yerleşik paketler yüklenemedi: x"]}`)
	case r.Method == http.MethodGet && r.URL.Path == "/api/marketplace/packages/builtin/agentshell/postgres":
		writeBody(w, 200, `{"name":"agentshell/postgres","version":"1.0.0","title":"PostgreSQL","description":"d","publisher":"AgentShell","source":"builtin","source_label":"Yerleşik","verified":true,"valid":true,"installable":true,"digest":"sha256:x",
"capabilities":[{"type":"app","id":"postgres","installable":true}],
"manifest":{"parameters":[{"name":"DB_PASSWORD","type":"secret","generate":true,"description":"Parola","default":"hunter2-leak"},{"name":"DB_NAME","type":"string","default":"app"}],"requires":{"docker":true},"permissions":{"network":["127.0.0.1"]}},
"problems":[{"path":"provides[0].compose","message":"uyarı"}]}`)
	case r.Method == http.MethodPost && r.URL.Path == "/api/marketplace/installs":
		params, _ := body["params"].(map[string]any)
		if _, secret := params["DB_PASSWORD"]; secret {
			writeBody(w, 400, `{"error":"gizli parametre bu yolla verilmez: DB_PASSWORD (gizli değer yalnız panelde girilir; istekte gönderme)"}`)
			return true
		}
		writeBody(w, 201, `{"id":"pi_abc","name":"agentshell/postgres","status":"pending"}`)
	case r.Method == http.MethodGet && r.URL.Path == "/api/marketplace/installs/pi_abc":
		writeBody(w, 200, `{"id":"pi_abc","name":"agentshell/postgres","version":"1.0.0","source":"builtin","status":"pending"}`)
	case r.Method == http.MethodGet && r.URL.Path == "/api/marketplace/installs/pi_ok":
		writeBody(w, 200, `{"id":"pi_ok","name":"agentshell/postgres","version":"1.0.0","source":"builtin","status":"approved","instance_id":"pk_1"}`)
	case r.Method == http.MethodGet && r.URL.Path == "/api/marketplace/installs/pi_gone":
		writeBody(w, 200, `{"id":"pi_gone","name":"agentshell/postgres","version":"1.0.0","source":"builtin","status":"approved","instance_id":"pk_gone"}`)
	case r.Method == http.MethodPut && r.URL.Path == "/api/http-requests/hr-1":
		writeBody(w, 200, `{"id":"hr-1"}`)
	case r.Method == http.MethodGet && r.URL.Path == "/api/marketplace/installs/pi_bad":
		writeBody(w, 200, `{"id":"pi_bad","name":"x/y","status":"failed","reason":"paket değişti, yeniden incele"}`)
	case r.Method == http.MethodGet && r.URL.Path == "/api/marketplace/instances/pk_1":
		writeBody(w, 200, maskedInstance)
	case r.Method == http.MethodGet && r.URL.Path == "/api/marketplace/instances":
		writeBody(w, 200, `{"instances":[`+maskedInstance+`]}`)
	default:
		return false
	}
	return true
}

func TestSearchAndDescribeSummariseWithoutSecretValues(t *testing.T) {
	session, requests, _ := marketSession(t, marketHandler)
	search := callTool(t, session, "search_marketplace", map[string]any{"query": "postgres", "type": "app"})
	text := resultText(search)
	if search.IsError || !strings.Contains(text, `"agentshell/postgres"`) || !strings.Contains(text, "Yerleşik") || !strings.Contains(text, `"problems_count":1`) || !strings.Contains(text, "Yerleşik paketler yüklenemedi") || strings.Contains(text, "sha256") || strings.Contains(text, `"Dir"`) {
		t.Fatalf("özet: %s", text)
	}
	if got := (*requests)[0]; got.Path != "/api/marketplace/packages" || got.Query != "q=postgres&type=app" {
		t.Errorf("%+v", got)
	}
	describe := callTool(t, session, "describe_package", map[string]any{"name": "agentshell/postgres"})
	text = resultText(describe)
	if describe.IsError || !strings.Contains(text, `"name":"DB_PASSWORD"`) || !strings.Contains(text, `"secret":true`) || !strings.Contains(text, `"generated":true`) || !strings.Contains(text, "provides[0].compose") {
		t.Fatalf("%s", text)
	}
	// Gizli parametre yalnız adla görünür: manifestte yanlışlıkla bir varsayılan olsa bile aktarılmaz.
	if strings.Contains(text, "hunter2-leak") {
		t.Errorf("gizli parametrenin değeri/varsayılanı dönmemeli: %s", text)
	}
	// Kaynak verilmeyince önce yerleşik denenir; olmayan paket 404 hatası olur.
	if missing := callTool(t, session, "describe_package", map[string]any{"name": "acme/yok"}); !missing.IsError {
		t.Error("olmayan paket hata olmalı")
	}
}

func TestInstallPackageOnlyOpensAPendingRequestAndRejectsSecrets(t *testing.T) {
	session, requests, base := marketSession(t, marketHandler)
	result := callTool(t, session, "install_package", map[string]any{"name": "agentshell/postgres", "parameters": map[string]any{"DB_NAME": "orders"}})
	text := resultText(result)
	if result.IsError || !strings.Contains(text, `"install_id":"pi_abc"`) || !strings.Contains(text, `"status":"pending_approval"`) || !strings.Contains(text, `"dashboard_url":"`+base+`/marketplace/installs/pi_abc"`) {
		t.Fatalf("%s", text)
	}
	// Yalnız tek bir istek: POST /installs. Onay, ret, kaldırma, gizli değer ya da parametre uçlarına gidilmez.
	if len(*requests) != 1 || (*requests)[0].Method != http.MethodPost || (*requests)[0].Path != "/api/marketplace/installs" {
		t.Fatalf("istekler: %+v", *requests)
	}
	body := (*requests)[0].Body
	if body["name"] != "agentshell/postgres" || body["params"].(map[string]any)["DB_NAME"] != "orders" {
		t.Errorf("%v", body)
	}
	// Gizli parametre: Türkçe, panele yönlendiren ipucuyla reddedilir.
	secret := callTool(t, session, "install_package", map[string]any{"name": "agentshell/postgres", "parameters": map[string]any{"DB_PASSWORD": "hunter2hunter2"}})
	text = resultText(secret)
	if !secret.IsError || !strings.Contains(text, "panel") || !strings.Contains(text, "dashboard_url") || !strings.Contains(text, "sohbette gizli değer isteme") {
		t.Fatalf("Türkçe ipucu beklenir: %s", text)
	}
}

func TestGetInstallAndListInstalledReturnOnlyMaskedValues(t *testing.T) {
	session, _, base := marketSession(t, marketHandler)
	pending := resultText(callTool(t, session, "get_install", map[string]any{"install_id": "pi_abc"}))
	if !strings.Contains(pending, `"status":"pending_approval"`) || !strings.Contains(pending, base+"/marketplace/installs/pi_abc") {
		t.Errorf("%s", pending)
	}
	ready := callTool(t, session, "get_install", map[string]any{"install_id": "pi_ok"})
	text := resultText(ready)
	if ready.IsError || !strings.Contains(text, `"status":"ready"`) || !strings.Contains(text, "postgres://app:•••@127.0.0.1:54321/app") || !strings.Contains(text, `"secret":true`) {
		t.Fatalf("%s", text)
	}
	failed := resultText(callTool(t, session, "get_install", map[string]any{"install_id": "pi_bad"}))
	if !strings.Contains(failed, `"status":"failed"`) || !strings.Contains(failed, "paket değişti, yeniden incele") {
		t.Errorf("%s", failed)
	}
	list := resultText(callTool(t, session, "list_installed", map[string]any{}))
	if !strings.Contains(list, `"short_id":"a1b2c3"`) || !strings.Contains(list, "•••") || !strings.Contains(list, `"package":"agentshell/postgres"`) {
		t.Errorf("%s", list)
	}
}

func TestNoMarketplaceToolReachesApproveRejectUninstallRevealOrParameters(t *testing.T) {
	session, requests, _ := marketSession(t, marketHandler)
	forbidden := regexp.MustCompile(`approve|reject|uninstall|reveal|remove|delete|parameters`)
	for tool, err := range session.Tools(context.Background(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(tool.Name, "approve") || strings.Contains(tool.Name, "reject") || strings.Contains(tool.Name, "uninstall") || strings.Contains(tool.Name, "reveal") || tool.Name == "set_parameters" || tool.Name == "remove_package" {
			t.Errorf("yasak araç yayında: %s", tool.Name)
		}
	}
	// Pazar yeri araçlarının her biri çağrılır; hiçbiri yasak bir uca gitmez ve yalnız okur ya da bekleyen istek açar.
	calls := []struct {
		name string
		args map[string]any
	}{
		{"search_marketplace", map[string]any{}},
		{"describe_package", map[string]any{"name": "agentshell/postgres"}},
		{"install_package", map[string]any{"name": "agentshell/postgres"}},
		{"get_install", map[string]any{"install_id": "pi_ok"}},
		{"list_installed", map[string]any{}},
	}
	for _, call := range calls {
		callTool(t, session, call.name, call.args)
	}
	for _, req := range *requests {
		if forbidden.MatchString(req.Path) || req.Method == http.MethodDelete || req.Method == http.MethodPut {
			t.Errorf("yasak uç: %s %s", req.Method, req.Path)
		}
		if req.Method == http.MethodPost && req.Path != "/api/marketplace/installs" {
			t.Errorf("yalnız bekleyen istek açılabilir: %s %s", req.Method, req.Path)
		}
	}
}

func TestMarketplaceToolDescriptionsAreTurkishAndWarnAboutApprovalAndSecrets(t *testing.T) {
	session, _, _ := marketSession(t, marketHandler)
	want := map[string][]string{
		"search_marketplace": {"onay", "dashboard_url", "package_env"},
		"describe_package":   {"onay", "gizli", "package_env"},
		"install_package":    {"onayını ister", "dashboard_url", "get_install", "gizli", "package_env"},
		"get_install":        {"onay", "dashboard_url", "package_env"},
		"list_installed":     {"onay", "package_env"},
		"run":                {"package_env", "maskelenir"},
		"save_command":       {"package_env", "değer asla"},
		"save_http_request":  {"package_env", "{{ÇIKTI_ADI}}", "maskesini"},
		"run_http_request":   {"package_env", "{{ÇIKTI_ADI}}", "maskelenir"},
	}
	found := 0
	for tool, err := range session.Tools(context.Background(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		for _, phrase := range want[tool.Name] {
			if !strings.Contains(tool.Description, phrase) {
				t.Errorf("%s açıklaması %q içermeli", tool.Name, phrase)
			}
		}
		if _, ok := want[tool.Name]; ok {
			found++
		}
	}
	if found != len(want) {
		t.Errorf("%d araç bulundu", found)
	}
}

func TestPackageEnvIsForwardedOnRunSaveCommandAndHTTPTools(t *testing.T) {
	session, requests, _ := marketSession(t, func(w http.ResponseWriter, r *http.Request, body map[string]any) bool {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/runs":
			writeBody(w, 201, `{"id":"run-1","status":"completed"}`)
		case r.Method == http.MethodPost && r.URL.Path == "/api/commands":
			writeBody(w, 201, `{"id":"cmd-1","package_env":["pk_1"]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/api/http-requests":
			writeBody(w, 201, `{"id":"hr-1","package_env":["pk_1"]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/api/http-requests/hr-1/send":
			writeBody(w, 200, `{"id":"hr-1"}`)
		default:
			return false
		}
		return true
	})
	calls := []struct {
		name string
		args map[string]any
	}{
		{"run", map[string]any{"command": "printenv DATABASE_URL", "cwd": "/tmp", "kind": "task", "package_env": []any{"pk_1"}}},
		{"save_command", map[string]any{"name": "Env", "command": "printenv", "cwd": "/tmp", "kind": "task", "package_env": []any{"pk_1"}}},
		{"save_http_request", map[string]any{"collection_id": "col1", "name": "R", "url": "http://127.0.0.1:{{MAILPIT_PORT}}/x", "package_env": []any{"pk_1"}}},
		{"run_http_request", map[string]any{"id": "hr-1", "package_env": []any{"pk_2"}}},
	}
	for _, call := range calls {
		if result := callTool(t, session, call.name, call.args); result.IsError {
			t.Fatalf("%s: %s", call.name, resultText(result))
		}
	}
	for i, wantIDs := range [][]any{{"pk_1"}, {"pk_1"}, {"pk_1"}, {"pk_2"}} {
		ids, _ := (*requests)[i].Body["package_env"].([]any)
		if len(ids) != 1 || ids[0] != wantIDs[0] {
			t.Errorf("istek %d package_env = %v (%+v)", i, ids, (*requests)[i])
		}
	}
	// Geçersiz kimlik listesi araç düzeyinde reddedilir.
	tooMany := make([]any, 21)
	for i := range tooMany {
		tooMany[i] = "pk"
	}
	if result := callTool(t, session, "run", map[string]any{"command": "true", "cwd": "/tmp", "package_env": tooMany}); !result.IsError {
		t.Error("21 örnek reddedilmeli")
	}
}

func TestMCPInstructionsMentionTheMarketplaceFlow(t *testing.T) {
	session, _, _ := marketSession(t, marketHandler)
	instructions := session.InitializeResult().Instructions
	for _, phrase := range []string{"search_marketplace", "install_package", "dashboard_url", "package_env", "get_install"} {
		if !strings.Contains(instructions, phrase) {
			t.Errorf("talimat %q içermeli", phrase)
		}
	}
}

func TestGetInstallOnARemovedInstanceSaysItWasRemoved(t *testing.T) {
	session, _, _ := marketSession(t, marketHandler)
	result := callTool(t, session, "get_install", map[string]any{"install_id": "pi_gone"})
	text := resultText(result)
	if result.IsError || !strings.Contains(text, `"status":"removed"`) || !strings.Contains(text, "kaldırıldı") {
		t.Fatalf("çıplak 404 yerine açık durum beklenir: %s", text)
	}
}

func TestUpdateHTTPRequestCanClearPackageEnvAndItsDescriptionWarns(t *testing.T) {
	session, requests, _ := marketSession(t, marketHandler)
	if result := callTool(t, session, "update_http_request", map[string]any{"id": "hr-1", "package_env": []any{}}); result.IsError {
		t.Fatalf("%s", resultText(result))
	}
	if result := callTool(t, session, "update_http_request", map[string]any{"id": "hr-1", "name": "yeni"}); result.IsError {
		t.Fatalf("%s", resultText(result))
	}
	cleared, present := (*requests)[0].Body["package_env"]
	list, _ := cleared.([]any)
	if !present || len(list) != 0 {
		t.Errorf("boş liste temizlemek için gönderilmeli (alan var, liste boş): %v", (*requests)[0].Body)
	}
	if _, present = (*requests)[1].Body["package_env"]; present {
		t.Errorf("alan verilmezse gönderilmemeli: %v", (*requests)[1].Body)
	}
	for tool, err := range session.Tools(context.Background(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		if tool.Name != "update_http_request" {
			continue
		}
		schema, _ := json.Marshal(tool.InputSchema)
		if !strings.Contains(string(schema), "bunu kullan") || !strings.Contains(string(schema), "parola/token isteme") {
			t.Errorf("update_http_request package_env açıklaması uyarıyı taşımalı: %s", schema)
		}
	}
}
