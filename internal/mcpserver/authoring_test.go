package mcpserver

import (
	"net/http"
	"strings"
	"testing"
)

func authoringHandler(w http.ResponseWriter, r *http.Request, body map[string]any) bool {
	switch r.URL.Path {
	case "/api/marketplace/authoring/init":
		writeBody(w, 201, `{"path":"/home/u/.agentshell/packages/acme-x","files":["README.md","agentshell-package.yaml"],"schema_url":"/api/marketplace/schema","next":"package_validate"}`)
	case "/api/marketplace/authoring/validate":
		if body["dry_run"] == true {
			writeBody(w, 200, `{"valid":true,"problems":[],"dry_run":{"status":"pending_approval","approval_id":"aa_1","link":"/marketplace/authoring/aa_1","steps":[{"kind":"mcp_stdio","capability":"x","status":"pending_approval"}]}}`)
			return true
		}
		writeBody(w, 200, `{"valid":false,"problems":[{"path":"provides[0].command","message":"npx permissions.exec içinde yok","fix":"permissions.exec listesine bu komutu ekle."}]}`)
	case "/api/marketplace/authoring/test":
		if body["path"] == "acme/bekle" {
			writeBody(w, 200, `{"status":"running","test_id":"pt_1","checks":[]}`)
			return true
		}
		if body["path"] == "acme/onayli" {
			writeBody(w, 200, `{"status":"passed","readiness":"ready","checks":[{"name":"ready:x","ok":true}],"logs_tail":"tamam"}`)
			return true
		}
		writeBody(w, 200, `{"status":"pending_approval","approval_id":"aa_2","link":"/marketplace/authoring/aa_2","checks":[]}`)
	case "/api/marketplace/authoring/tests/pt_1":
		writeBody(w, 200, `{"status":"passed","test_id":"pt_1","readiness":"ready","checks":[{"name":"ready:x","ok":true}],"logs_tail":"tamam"}`)
	case "/api/marketplace/authoring/pack":
		if body["path"] == "acme/bozuk" {
			writeBody(w, 422, `{"error":"paket geçersiz: önce package_validate sorunlarını düzelt","problems":[{"path":"version","message":"semver olmalı"}]}`)
			return true
		}
		writeBody(w, 200, `{"name":"acme/x","entry":"- name: acme/x\n  version: 0.1.0\n  path: packages/x\n  digest: sha256:aa\n","folder":"/home/u/.agentshell/packages/acme-x","digest":"sha256:aa","note":"Ekip deposuna eklemek için ..."}`)
	default:
		return false
	}
	return true
}

func TestAuthoringToolsForwardToTheAuthoringEndpointsAndLinkApprovalsToTheDashboard(t *testing.T) {
	session, requests, base := marketSession(t, authoringHandler)
	initResult := callTool(t, session, "package_init", map[string]any{"name": "acme/x", "kind": "mcp", "from": "npx -y foo", "description": "Deneme"})
	if initResult.IsError || !strings.Contains(resultText(initResult), "package_validate") || !strings.Contains(resultText(initResult), "/api/marketplace/schema") {
		t.Fatalf("%s", resultText(initResult))
	}
	first := (*requests)[0]
	if first.Path != "/api/marketplace/authoring/init" || first.Body["name"] != "acme/x" || first.Body["kind"] != "mcp" || first.Body["from"] != "npx -y foo" {
		t.Errorf("%+v", first)
	}
	static := resultText(callTool(t, session, "package_validate", map[string]any{"path": "acme/x"}))
	if !strings.Contains(static, "permissions.exec listesine") || !strings.Contains(static, `"fix"`) {
		t.Errorf("fix ipucu iletilmeli: %s", static)
	}
	dry := resultText(callTool(t, session, "package_validate", map[string]any{"path": "acme/x", "dry_run": true}))
	if !strings.Contains(dry, "pending_approval") || !strings.Contains(dry, base+"/marketplace/authoring/aa_1") {
		t.Errorf("onay bağlantısı dashboard_url olmalı: %s", dry)
	}
	pending := resultText(callTool(t, session, "package_test", map[string]any{"path": "acme/x", "parameters": map[string]any{"A": "1"}}))
	if !strings.Contains(pending, "pending_approval") || !strings.Contains(pending, base+"/marketplace/authoring/aa_2") {
		t.Errorf("%s", pending)
	}
	if last := (*requests)[len(*requests)-1]; last.Path != "/api/marketplace/authoring/test" || last.Body["path"] != "acme/x" {
		t.Errorf("%+v", last)
	}
	passed := resultText(callTool(t, session, "package_test", map[string]any{"path": "acme/onayli"}))
	if !strings.Contains(passed, `"status":"passed"`) || !strings.Contains(passed, "logs_tail") {
		t.Errorf("%s", passed)
	}
	asyncRun := resultText(callTool(t, session, "package_test", map[string]any{"path": "acme/bekle", "wait": 90}))
	if !strings.Contains(asyncRun, `"status":"running"`) || !strings.Contains(asyncRun, "pt_1") {
		t.Errorf("%s", asyncRun)
	}
	if req := (*requests)[len(*requests)-1]; req.Body["wait"] != float64(90) {
		t.Errorf("wait iletilmeli: %+v", req.Body)
	}
	status := resultText(callTool(t, session, "get_package_test", map[string]any{"test_id": "pt_1", "wait": 30}))
	if !strings.Contains(status, `"status":"passed"`) || !strings.Contains(status, "logs_tail") {
		t.Errorf("%s", status)
	}
	if req := (*requests)[len(*requests)-1]; req.Method != http.MethodGet || req.Path != "/api/marketplace/authoring/tests/pt_1" || req.Query != "wait=30" {
		t.Errorf("%+v", req)
	}
	packed := resultText(callTool(t, session, "package_pack", map[string]any{"path": "acme/x"}))
	if !strings.Contains(packed, "path: packages/x") || !strings.Contains(packed, "sha256:aa") {
		t.Errorf("%s", packed)
	}
	bad := callTool(t, session, "package_pack", map[string]any{"path": "acme/bozuk"})
	if !bad.IsError || !strings.Contains(resultText(bad), "semver olmalı") {
		t.Errorf("pack sorunları hata iletisinde görünmeli: %s", resultText(bad))
	}
	// Hiçbir araç onay ucunu çağırmaz: onay yalnız panelden.
	for _, request := range *requests {
		if strings.Contains(request.Path, "/approve") || strings.Contains(request.Path, "/reject") || !strings.HasPrefix(request.Path, "/api/marketplace/authoring/") {
			t.Errorf("beklenmeyen istek: %+v", request)
		}
	}
}

func TestAuthoringToolsRejectBadInputWithoutCallingTheDaemonAndSayWhatNeedsApproval(t *testing.T) {
	session, requests, _ := marketSession(t, authoringHandler)
	for tool, args := range map[string]map[string]any{
		"package_init":     {"name": "acme/x", "kind": "nope"},
		"package_validate": {"path": ""},
		"package_test":     {"path": " "},
		"package_pack":     {"path": ""},
		"get_package_test": {"test_id": ""},
	} {
		if result := callTool(t, session, tool, args); !result.IsError {
			t.Errorf("%s geçersiz girdiyi reddetmeli", tool)
		}
	}
	if tooLong := callTool(t, session, "package_test", map[string]any{"path": "acme/x", "wait": 500}); !tooLong.IsError {
		t.Error("wait 120'yi aşamaz")
	}
	if len(*requests) != 0 {
		t.Errorf("geçersiz girdi daemon'a gitmemeli: %+v", *requests)
	}
	listed, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	descriptions := map[string]string{}
	for _, tool := range listed.Tools {
		descriptions[tool.Name] = tool.Description
	}
	for tool, needles := range map[string][]string{
		"package_init":     {"ASLA yazmaz", "package_validate", "/api/marketplace/schema"},
		"package_validate": {"KULLANICI ONAYI", "pending_approval", "aynı özet için onay 7 gün geçerli", "30 sn", "fix"},
		"package_test":     {"KULLANICI ONAYI", "otomatik onay ve atlatma yoktur", "Gizli değerler panelden girilir", "4 KiB", "kaldır", "ARKA PLANDA", "get_package_test", "Paket onaydan sonra değişirse"},
		"get_package_test": {"running", "wait", "yalnız okur"},
		"package_pack":     {"git ÇALIŞTIRMAZ", "hiçbir zaman kendisi göndermez", "yalnız okur"},
	} {
		for _, needle := range needles {
			if !strings.Contains(descriptions[tool], needle) {
				t.Errorf("%s açıklaması %q içermeli", tool, needle)
			}
		}
	}
}
