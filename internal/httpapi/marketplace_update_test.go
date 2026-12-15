package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const updCatalogV1 = "apiVersion: agentshell.dev/v1\nkind: Package\nname: acme/araclar\nversion: 1.0.0\ntitle: Araçlar\nprovides:\n  - type: catalog\n    id: tools\n    bundle: catalog.json\n"

func (e *connectorEnv) writeCatalogPackage(folder, version, command string) {
	e.t.Helper()
	manifest := strings.Replace(updCatalogV1, "version: 1.0.0", "version: "+version, 1)
	dir := filepath.Join(e.local, folder)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "agentshell-package.yaml"), []byte(manifest), 0o644); err != nil {
		e.t.Fatal(err)
	}
	bundle := `{"project":{"name":"Araçlar","root_path":"` + e.dir + `"},"commands":[{"key":"temizle","name":"Temizle","command":"` + command + `","cwd":"` + e.dir + `"}]}`
	if err := os.WriteFile(filepath.Join(dir, "catalog.json"), []byte(bundle), 0o644); err != nil {
		e.t.Fatal(err)
	}
}

func TestUpdateFlowOverHTTPIsDashboardOnlyDigestBoundAndVisibleToAgentsAsInformation(t *testing.T) {
	e := newConnectorEnv(t)
	e.writeCatalogPackage("araclar", "1.0.0", "rm -rf build")
	id, status, reason := e.installPackage("acme/araclar", "", nil)
	if status != "ready" {
		t.Fatalf("%s %s", status, reason)
	}
	instanceView := func(headers map[string]string) map[string]any {
		t.Helper()
		_, body := e.call(http.MethodGet, "/api/marketplace/instances/"+id, "", headers)
		var view map[string]any
		_ = json.Unmarshal([]byte(body), &view)
		return view
	}
	if view := instanceView(agentHeaders); view["update_available"] != nil || view["source_gone"] != nil {
		t.Fatalf("%v", view)
	}
	// Plan yokken: 404; uygulama 409.
	if code, _ := e.call(http.MethodGet, "/api/marketplace/instances/"+id+"/update", "", e.dashboard()); code != http.StatusNotFound {
		t.Fatalf("%d", code)
	}
	if code, _ := e.call(http.MethodPost, "/api/marketplace/instances/"+id+"/update", `{"target_digest":"sha256:x"}`, e.dashboard()); code != http.StatusConflict {
		t.Fatalf("%d", code)
	}
	e.writeCatalogPackage("araclar-11", "1.1.0", "rm -rf dist")
	// Ajanlar yalnız VARLIĞINI görür (liste ve tek örnek).
	view := instanceView(agentHeaders)
	update, _ := view["update_available"].(map[string]any)
	if update["version"] != "1.1.0" || update["same_version"] != false || !strings.HasPrefix(update["digest"].(string), "sha256:") {
		t.Fatalf("%v", view)
	}
	_, listBody := e.call(http.MethodGet, "/api/marketplace/instances", "", agentHeaders)
	if !strings.Contains(listBody, `"update_available":{"version":"1.1.0"`) {
		t.Fatalf("%s", listBody)
	}
	// Fark sayfası ve uygulama yalnız panel için.
	for _, headers := range []map[string]string{agentHeaders, nil, {"Origin": "https://evil.example.test"}} {
		if code, _ := e.call(http.MethodGet, "/api/marketplace/instances/"+id+"/update", "", headers); code != http.StatusForbidden {
			t.Errorf("GET %v: %d", headers, code)
		}
		if code, _ := e.call(http.MethodPost, "/api/marketplace/instances/"+id+"/update", `{"target_digest":"`+update["digest"].(string)+`"}`, headers); code != http.StatusForbidden {
			t.Errorf("POST %v: %d", headers, code)
		}
	}
	if view = instanceView(agentHeaders); view["version"] != "1.0.0" {
		t.Fatal("ajan isteği güncellememeli")
	}
	code, body := e.call(http.MethodGet, "/api/marketplace/instances/"+id+"/update", "", e.dashboard())
	var plan struct {
		Current     map[string]any `json:"current"`
		Target      map[string]any `json:"target"`
		SameVersion bool           `json:"same_version"`
		Permissions struct {
			Escalations []map[string]any `json:"escalations"`
			Changes     []map[string]any `json:"changes"`
		} `json:"permissions"`
		Manifest struct {
			Text      string `json:"text"`
			Truncated bool   `json:"truncated"`
		} `json:"manifest_diff"`
		Files struct {
			Changed []string `json:"changed"`
		} `json:"files"`
		Parameters []map[string]any `json:"parameters"`
		Inputs     []map[string]any `json:"inputs"`
	}
	_ = json.Unmarshal([]byte(body), &plan)
	if code != http.StatusOK || plan.Current["version"] != "1.0.0" || plan.Target["version"] != "1.1.0" || plan.SameVersion ||
		!strings.Contains(plan.Manifest.Text, "+version: 1.1.0") || len(plan.Files.Changed) != 2 || len(plan.Permissions.Escalations) == 0 || plan.Inputs == nil || plan.Parameters == nil {
		t.Fatalf("%d %s", code, body)
	}
	// Eski özetle uygulama 409 ve Türkçe ileti; örnek eski sürümde.
	code, body = e.call(http.MethodPost, "/api/marketplace/instances/"+id+"/update", `{"target_digest":"sha256:`+strings.Repeat("0", 64)+`"}`, e.dashboard())
	if code != http.StatusConflict || !strings.Contains(body, "yeniden incele") {
		t.Fatalf("%d %s", code, body)
	}
	if code, _ = e.call(http.MethodPost, "/api/marketplace/instances/"+id+"/update", `{}`, e.dashboard()); code != http.StatusBadRequest {
		t.Fatalf("özet zorunlu: %d", code)
	}
	// Gören kullanıcı özetle uygular.
	code, body = e.call(http.MethodPost, "/api/marketplace/instances/"+id+"/update", `{"target_digest":"`+plan.Target["digest"].(string)+`"}`, e.dashboard())
	if code != http.StatusAccepted || !strings.Contains(body, `"status":"installing"`) {
		t.Fatalf("%d %s", code, body)
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		view = instanceView(e.dashboard())
		if view["status"] == "ready" && view["version"] == "1.1.0" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("güncelleme bitmedi: %v", view)
		}
		time.Sleep(25 * time.Millisecond)
	}
	history, _ := view["history"].([]any)
	if view["update_available"] != nil || len(history) != 1 || !strings.Contains(history[0].(map[string]any)["text"].(string), "1.0.0 → 1.1.0 güncellendi") || view["update_error"] != nil {
		t.Fatalf("%v", view)
	}
	// Paket kaynaktan kalkınca: yalnız bilgi.
	for _, folder := range []string{"araclar", "araclar-11"} {
		_ = os.RemoveAll(filepath.Join(e.local, folder))
	}
	if view = instanceView(agentHeaders); view["source_gone"] != true || view["update_available"] != nil {
		t.Fatalf("%v", view)
	}
}

// Ajan araçları: kurulu listesi ve get_install güncellemenin varlığını söyler, güncelleyen BİR ARAÇ YOKTUR.
func TestAgentToolsReportUpdatesButCannotApplyThem(t *testing.T) {
	e := newConnectorEnv(t)
	e.writeCatalogPackage("araclar", "1.0.0", "rm -rf build")
	_, status, reason := e.installPackage("acme/araclar", "", nil)
	if status != "ready" {
		t.Fatalf("%s %s", status, reason)
	}
	e.writeCatalogPackage("araclar-11", "1.1.0", "rm -rf dist")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	session := e.bridge(ctx)
	for name := range toolNames(t, ctx, session) {
		lower := strings.ToLower(name)
		if (strings.Contains(lower, "update") || strings.Contains(lower, "upgrade")) && (strings.Contains(lower, "package") || strings.Contains(lower, "install") || strings.Contains(lower, "marketplace")) {
			t.Errorf("paket güncelleyen araç olmamalı: %s", name)
		}
	}
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "list_installed"})
	if err != nil || result.IsError {
		t.Fatalf("%v %+v", err, result)
	}
	structured, _ := result.StructuredContent.(map[string]any)
	instances, _ := structured["instances"].([]any)
	if len(instances) != 1 {
		t.Fatalf("%v", structured)
	}
	item, _ := instances[0].(map[string]any)
	update, _ := item["update_available"].(map[string]any)
	if update["version"] != "1.1.0" || update["same_version"] != false || !strings.Contains(item["update_note"].(string), "kullanıcı panelde") {
		t.Fatalf("%v", item)
	}
}

func (e *connectorEnv) writeRawPackage(folder, manifest, bundle string) {
	e.t.Helper()
	dir := filepath.Join(e.local, folder)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "agentshell-package.yaml"), []byte(manifest), 0o644); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "catalog.json"), []byte(bundle), 0o644); err != nil {
		e.t.Fatal(err)
	}
}

func (e *connectorEnv) catalogBundle(command string) string {
	return `{"project":{"name":"Araçlar","root_path":"` + e.dir + `"},"commands":[{"key":"temizle","name":"Temizle","command":"` + command + `","cwd":"` + e.dir + `"}]}`
}

// Gizli parametre yeni sürümde düz parametre olursa eski gizli değer hiçbir yanıtta (ajan GET, liste, list_installed, panel) ve hiçbir dosyada görünmez.
func TestASecretTurnedPlainNeverAppearsInAnyResponseOrFile(t *testing.T) {
	e := newConnectorEnv(t)
	const oldSecret = "eski-gizli-deger-4711"
	v1 := strings.Replace(updCatalogV1, "provides:", "parameters:\n  - name: TOKEN\n    type: secret\nprovides:", 1)
	e.writeRawPackage("araclar", v1, e.catalogBundle("rm -rf build"))
	id, status, reason := e.installPackage("acme/araclar", "", map[string]string{"TOKEN": oldSecret})
	if status != "ready" {
		t.Fatalf("%s %s", status, reason)
	}
	v2 := strings.Replace(strings.Replace(updCatalogV1, "version: 1.0.0", "version: 1.1.0", 1), "provides:", "parameters:\n  - name: TOKEN\n    type: string\n    default: genel\nprovides:", 1)
	e.writeRawPackage("araclar-11", v2, e.catalogBundle("rm -rf dist"))
	_, planBody := e.call(http.MethodGet, "/api/marketplace/instances/"+id+"/update", "", e.dashboard())
	var plan struct {
		Target      map[string]any `json:"target"`
		Permissions struct {
			Escalations []map[string]any `json:"escalations"`
		} `json:"permissions"`
	}
	_ = json.Unmarshal([]byte(planBody), &plan)
	found := false
	for _, change := range plan.Permissions.Escalations {
		if change["why"] == "parametre artık gizli değil" {
			found = true
		}
	}
	if !found {
		t.Fatalf("secret→plain artış olmalı: %s", planBody)
	}
	if code, body := e.call(http.MethodPost, "/api/marketplace/instances/"+id+"/update", `{"target_digest":"`+plan.Target["digest"].(string)+`"}`, e.dashboard()); code != http.StatusAccepted {
		t.Fatalf("%d %s", code, body)
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		_, body := e.call(http.MethodGet, "/api/marketplace/instances/"+id, "", e.dashboard())
		if strings.Contains(body, `"version":"1.1.0"`) && strings.Contains(body, `"status":"ready"`) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("güncelleme bitmedi: %s", body)
		}
		time.Sleep(25 * time.Millisecond)
	}
	responses := map[string]string{}
	_, responses["agent GET"] = e.call(http.MethodGet, "/api/marketplace/instances/"+id, "", agentHeaders)
	_, responses["agent liste"] = e.call(http.MethodGet, "/api/marketplace/instances", "", agentHeaders)
	_, responses["panel GET"] = e.call(http.MethodGet, "/api/marketplace/instances/"+id, "", e.dashboard())
	responses["plan"] = planBody
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result, err := e.bridge(ctx).CallTool(ctx, &mcp.CallToolParams{Name: "list_installed"})
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(result)
	responses["list_installed"] = string(encoded)
	for where, body := range responses {
		if strings.Contains(body, oldSecret) {
			t.Errorf("eski gizli değer %s yanıtında", where)
		}
	}
	if !strings.Contains(responses["agent GET"], `"TOKEN":"genel"`) {
		t.Errorf("düz parametre yeni varsayılanı taşımalı: %s", responses["agent GET"])
	}
	_ = filepath.Walk(e.dir, func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && filepath.Base(path) != "test.db" && !strings.HasSuffix(path, "-wal") && !strings.HasSuffix(path, "-shm") {
			if data, readErr := os.ReadFile(path); readErr == nil && strings.Contains(string(data), oldSecret) {
				t.Errorf("eski gizli değer diskte: %s", path)
			}
		}
		return nil
	})
}

// Başarısız güncellemenin serbest metni yalnız panele gider; ajanlar sabit metin görür (GET, liste ve list_installed).
func TestAgentsSeeAFixedTextForAFailedUpdateWhileThePanelSeesTheDetail(t *testing.T) {
	e := newConnectorEnv(t)
	e.writeCatalogPackage("araclar", "1.0.0", "rm -rf build")
	id, status, reason := e.installPackage("acme/araclar", "", nil)
	if status != "ready" {
		t.Fatalf("%s %s", status, reason)
	}
	// 1.1.0'ın katalog demeti geçersiz: nesne eşitlemesi patlar, önceki sürüm geri konur ve hata örneğe yazılır.
	e.writeRawPackage("araclar-11", strings.Replace(updCatalogV1, "version: 1.0.0", "version: 1.1.0", 1), `{"commands":[{"name":"x"}]}`)
	_, planBody := e.call(http.MethodGet, "/api/marketplace/instances/"+id+"/update", "", e.dashboard())
	var plan struct {
		Target map[string]any `json:"target"`
	}
	_ = json.Unmarshal([]byte(planBody), &plan)
	code, body := e.call(http.MethodPost, "/api/marketplace/instances/"+id+"/update", `{"target_digest":"`+plan.Target["digest"].(string)+`"}`, e.dashboard())
	if code == http.StatusAccepted {
		t.Fatalf("geçersiz demet uygulanmamalı: %s", body)
	}
	_, panel := e.call(http.MethodGet, "/api/marketplace/instances/"+id, "", e.dashboard())
	var panelView map[string]any
	_ = json.Unmarshal([]byte(panel), &panelView)
	detail, _ := panelView["update_error"].(string)
	if !strings.Contains(detail, "güncelleme uygulanamadı") || panelView["version"] != "1.0.0" || panelView["status"] != "ready" {
		t.Fatalf("panel ayrıntıyı görmeli ve örnek eski sürümde olmalı: %s", panel)
	}
	const fixed = "Son güncelleme başarısız oldu; ayrıntı panelde"
	_, agent := e.call(http.MethodGet, "/api/marketplace/instances/"+id, "", agentHeaders)
	_, agentList := e.call(http.MethodGet, "/api/marketplace/instances", "", agentHeaders)
	for where, text := range map[string]string{"GET": agent, "liste": agentList} {
		if !strings.Contains(text, fixed) || strings.Contains(text, "güncelleme uygulanamadı") || strings.Contains(text, detail) {
			t.Errorf("ajan %s sabit metin görmeli: %s", where, text)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result, err := e.bridge(ctx).CallTool(ctx, &mcp.CallToolParams{Name: "list_installed"})
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(result)
	if !strings.Contains(string(encoded), fixed) || strings.Contains(string(encoded), "güncelleme uygulanamadı") {
		t.Errorf("list_installed sabit metin görmeli: %s", encoded)
	}
}
