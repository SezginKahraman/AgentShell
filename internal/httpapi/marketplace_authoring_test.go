package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/marketplace"
	"github.com/agentshell/agentshell/internal/pkgcli"
)

// Yazım kiti HTTP uçları (M4a): gerçek Manager, gerçek kurulum hizmeti, gerçek bağlayıcı yöneticisi ve deneme bağlantısı; yalnız MCP sunucusu sahte (test ikilisi kendini yeniden çalıştırır).

var authoringAgent = map[string]string{"X-AgentShell-MCP-Client": "Claude Code"}

func fakeStdioPackage(binary, name string) string {
	return fmt.Sprintf(`apiVersion: agentshell.dev/v1
kind: Package
name: %s
version: 1.0.0
title: Sahte yazim
description: Yazim kiti denemesi
permissions:
  exec: [%q]
provides:
  - type: mcp
    id: yazim
    transport: stdio
    command: %q
    env:
      AGENTSHELL_FAKE_MCP: stdio
    expose: on_demand
    tools:
      allow: ["echo", "add"]
      writes: []
    checks:
      - tool: echo
        args: { text: merhaba }
        expect: ok
`, name, binary, binary)
}

func (e *connectorEnv) authoring(path, body string, headers map[string]string) (int, map[string]any) {
	e.t.Helper()
	code, text := e.call(http.MethodPost, "/api/marketplace/authoring/"+path, body, headers)
	var out map[string]any
	_ = json.Unmarshal([]byte(text), &out)
	if out == nil {
		out = map[string]any{"raw": text}
	}
	return code, out
}

func (e *connectorEnv) connectorRuns() int {
	runs, _ := e.st.Runs(context.Background(), 200)
	count := 0
	for _, run := range runs {
		if run.Kind == "connector" {
			count++
		}
	}
	return count
}

func TestAuthoringKitEndpointsConfineToLocalRootsAndNeedThePanelForApprovals(t *testing.T) {
	e := newConnectorEnv(t)
	// init: ajan yazar, yol yerel kökte.
	code, init := e.authoring("init", `{"name":"acme/yeni","kind":"mcp","from":"npx -y ornek-mcp@1.0.0","description":"Deneme"}`, authoringAgent)
	if code != http.StatusCreated || init["schema_url"] != "/api/marketplace/schema" || init["next"] != "package_validate" {
		t.Fatalf("%d %v", code, init)
	}
	path, _ := init["path"].(string)
	if resolved, _ := filepath.EvalSymlinks(e.local); !strings.HasPrefix(path, resolved) {
		t.Errorf("paket yerel kökte olmalı: %s", path)
	}
	if code, _ = e.authoring("init", `{"name":"acme/yeni","kind":"app"}`, authoringAgent); code != http.StatusConflict {
		t.Errorf("var olan ad: %d", code)
	}
	code, validated := e.authoring("validate", `{"path":"acme/yeni"}`, authoringAgent)
	if code != http.StatusOK || validated["valid"] != true {
		t.Fatalf("%d %v", code, validated)
	}
	// Yol sınırı: sabit ileti, 403, hiçbir şey okunmaz.
	for _, bad := range []string{"../etc", "/etc", "/etc/passwd", "acme/../.."} {
		code, body := e.authoring("validate", fmt.Sprintf(`{"path":%q}`, bad), authoringAgent)
		if code != http.StatusForbidden || body["error"] != "Yol yerel paket klasörlerinin dışında" {
			t.Errorf("%s: %d %v", bad, code, body)
		}
	}
	if code, body := e.authoring("init", `{"name":"acme/x","kind":"app","from":"/etc/passwd"}`, authoringAgent); code != http.StatusForbidden {
		t.Errorf("%d %v", code, body)
	}
	// pack: sorun yoksa girdi, sorun varsa 422.
	code, packed := e.authoring("pack", `{"path":"acme/yeni"}`, authoringAgent)
	if code != http.StatusOK || !strings.Contains(fmt.Sprint(packed["entry"]), "path: packages/yeni") || !strings.HasPrefix(fmt.Sprint(packed["digest"]), "sha256:") {
		t.Fatalf("%d %v", code, packed)
	}
	e.writePackage("acme-bozuk", "apiVersion: [\n")
	if code, _ = e.authoring("pack", `{"path":"acme-bozuk"}`, authoringAgent); code != http.StatusUnprocessableEntity {
		t.Errorf("geçersiz paket pack edilmemeli: %d", code)
	}
	// Onay uçları yalnız panelden; ajan yalnız okuyabilir.
	code, dry := e.authoring("validate", `{"path":"acme/yeni","dry_run":true}`, authoringAgent)
	run, _ := dry["dry_run"].(map[string]any)
	approvalID, _ := run["approval_id"].(string)
	if code != http.StatusOK || run["status"] != "pending_approval" || approvalID == "" || run["link"] != "/marketplace/authoring/"+approvalID {
		t.Fatalf("%d %v", code, dry)
	}
	if code, _ = e.authoring("approvals/"+approvalID+"/approve", `{}`, authoringAgent); code != http.StatusForbidden {
		t.Errorf("ajan onaylayamaz: %d", code)
	}
	if code, _ = e.authoring("approvals/"+approvalID+"/reject", `{}`, nil); code != http.StatusForbidden {
		t.Errorf("çıplak istek onay veremez: %d", code)
	}
	code, text := e.call(http.MethodGet, "/api/marketplace/authoring/approvals?status=pending", "", authoringAgent)
	if code != http.StatusOK || !strings.Contains(text, approvalID) || !strings.Contains(text, "npx -y ornek-mcp@1.0.0") {
		t.Errorf("ajan bekleyen onayları okuyabilir: %d %s", code, text)
	}
	if code, _ = e.call(http.MethodGet, "/api/marketplace/authoring/approvals/aa_yok", "", authoringAgent); code != http.StatusNotFound {
		t.Errorf("%d", code)
	}
	if code, _ = e.authoring("approvals/"+approvalID+"/approve", `{"secrets":{"X":"y"}}`, e.dashboard()); code != http.StatusNotFound && code != http.StatusOK {
		// Sorulmayan gizli ad: bilinmeyen parametre (400).
		if code != http.StatusBadRequest {
			t.Errorf("%d", code)
		}
	}
}

func TestAuthoringKitDryRunAndTestInstallRunTheRealConnectorAfterPanelApproval(t *testing.T) {
	e := newConnectorEnv(t)
	e.writePackage("acme-yazim", fakeStdioPackage(os.Args[0], "acme/yazim"))
	// Onay yokken hiçbir süreç başlamaz (Run kaydı bile yok).
	_, pending := e.authoring("validate", `{"path":"acme/yazim","dry_run":true}`, authoringAgent)
	run, _ := pending["dry_run"].(map[string]any)
	if run["status"] != "pending_approval" || e.connectorRuns() != 0 {
		t.Fatalf("%v runs=%d", pending, e.connectorRuns())
	}
	if code, body := e.authoring("approvals/"+fmt.Sprint(run["approval_id"])+"/approve", `{}`, e.dashboard()); code != http.StatusOK || body["status"] != "approved" {
		t.Fatalf("%d %v", code, body)
	}
	code, done := e.authoring("validate", `{"path":"acme/yazim","dry_run":true}`, authoringAgent)
	run, _ = done["dry_run"].(map[string]any)
	if code != http.StatusOK || run["status"] != "passed" {
		t.Fatalf("%d %v", code, done)
	}
	text, _ := json.Marshal(run)
	if !strings.Contains(string(text), `"echo"`) || !strings.Contains(string(text), `"add"`) || !strings.Contains(string(text), "add aracı yazan bir araca benziyor") {
		t.Errorf("araçlar ve yazma uyarısı beklenir: %s", text)
	}
	if e.countConnectors() != 0 || e.connectorRuns() == 0 {
		t.Errorf("deneme kayıt bırakmaz ama süreç görünür bir Run'dır: connectors=%d runs=%d", e.countConnectors(), e.connectorRuns())
	}
	// Deneme kurulumu: panel onayı, gerçek bağlantı ve denetim, sonra hiçbir iz kalmaz.
	_, testPending := e.authoring("test", `{"path":"acme/yazim"}`, authoringAgent)
	if testPending["status"] != "pending_approval" || e.countConnectors() != 0 {
		t.Fatalf("%v", testPending)
	}
	if code, _ = e.authoring("approvals/"+fmt.Sprint(testPending["approval_id"])+"/approve", `{}`, e.dashboard()); code != http.StatusOK {
		t.Fatal(code)
	}
	// Eşzamansız: çağrı hemen test_id ile running döner; sonuç durum ucundan (wait ile) okunur.
	code, started := e.authoring("test", `{"path":"acme/yazim"}`, authoringAgent)
	testID, _ := started["test_id"].(string)
	if code != http.StatusOK || started["status"] != "running" || testID == "" {
		t.Fatalf("%d %v", code, started)
	}
	code, statusText := e.call(http.MethodGet, "/api/marketplace/authoring/tests/"+testID+"?wait=60", "", authoringAgent)
	var result map[string]any
	_ = json.Unmarshal([]byte(statusText), &result)
	if code != http.StatusOK || result["status"] != "passed" || result["readiness"] != "ready" || result["test_id"] != testID {
		t.Fatalf("%d %v", code, result)
	}
	if code, _ = e.call(http.MethodGet, "/api/marketplace/authoring/tests/pt_yok", "", authoringAgent); code != http.StatusNotFound {
		t.Errorf("bilinmeyen deneme: %d", code)
	}
	// wait ile tek çağrıda sonuç da alınabilir.
	code, waited := e.authoring("test", `{"path":"acme/yazim","wait":60}`, authoringAgent)
	if code != http.StatusOK || waited["status"] != "passed" {
		t.Fatalf("%d %v", code, waited)
	}
	encoded, _ := json.Marshal(result["checks"])
	if !strings.Contains(string(encoded), `"connect:yazim"`) || !strings.Contains(string(encoded), `"check:echo"`) {
		t.Errorf("%s", encoded)
	}
	instances, _ := e.st.PackageInstances(context.Background())
	if len(instances) != 0 || e.countConnectors() != 0 {
		t.Errorf("deneme örneği ve bağlayıcısı kaldırılmalı: %+v connectors=%d", instances, e.countConnectors())
	}
	// Deneme bittikten ve örnek silindikten sonra da deneme süreçlerinin Run'ları listede görünmez (Run satırında test işareti var); include_test=true gösterir.
	if _, visible := e.call(http.MethodGet, "/api/runs", "", authoringAgent); strings.Contains(visible, `"kind":"connector"`) {
		t.Errorf("deneme Run'ları varsayılan listede olmamalı: %s", visible)
	}
	if _, all := e.call(http.MethodGet, "/api/runs?include_test=true", "", authoringAgent); !strings.Contains(all, `"kind":"connector"`) || !strings.Contains(all, `"test":true`) {
		t.Errorf("include_test=true deneme Run'larını göstermeli: %s", all)
	}
	if _, body := e.call(http.MethodGet, "/api/marketplace/instances", "", authoringAgent); strings.Contains(body, "acme/yazim") {
		t.Errorf("Kurulu listesinde görünmemeli: %s", body)
	}
	// Ajan gizli değer veremez.
	e.writePackage("acme-sirli", strings.Replace(fakeStdioPackage(os.Args[0], "acme/sirli"), "provides:", "parameters:\n  - name: ANAHTAR\n    type: secret\nprovides:", 1))
	if code, body := e.authoring("test", `{"path":"acme/sirli","parameters":{"ANAHTAR":"x"}}`, authoringAgent); code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(body["error"]), "Gizli değerler panelden girilir") {
		t.Errorf("%d %v", code, body)
	}
}

func TestAuthoringKitStartupSweepRemovesLeftoverTestInstances(t *testing.T) {
	e := newConnectorEnv(t)
	e.writePackage("acme-yazim", fakeStdioPackage(os.Args[0], "acme/yazim"))
	// Bir deneme kurulumunun çöküşünü taklit eder: kayıt test bayraklı, durumu "ready", klasörü ve bağlayıcı kaydı var.
	shutdownAndSeed(t, e)
	e.boot()
	for i := 0; i < 200; i++ {
		instances, _ := e.st.PackageInstances(context.Background())
		if len(instances) == 0 {
			break
		}
		sleepMS(25)
	}
	instances, _ := e.st.PackageInstances(context.Background())
	if len(instances) != 0 {
		t.Fatalf("açılışta kalıntı kaldırılmalı: %+v", instances)
	}
	// Kayıt klasörden önce silinir; klasörün kalkması kısa bir süre sonra olur.
	for i := 0; i < 200; i++ {
		if _, err := os.Stat(filepath.Join(e.instances, "abc123")); err != nil {
			break
		}
		sleepMS(25)
	}
	if _, err := os.Stat(filepath.Join(e.instances, "abc123")); err == nil {
		t.Error("kalıntı klasör silinmeli")
	}
}

func sleepMS(ms int) { time.Sleep(time.Duration(ms) * time.Millisecond) }

func shutdownAndSeed(t *testing.T, e *connectorEnv) {
	t.Helper()
	e.shutdown()
	leftover := domain.PackageInstance{ID: "pk_kalinti", ShortID: "abc123", Name: "acme/yazim", Version: "1.0.0", Source: marketplace.SourceLocal, Digest: "sha256:x", Status: domain.PackageReady, Test: true}
	if err := e.st.SavePackageInstance(context.Background(), &leftover); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(e.instances, "abc123"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.instances, "abc123", ".env"), []byte("X='y'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Deneme kurulumunun nesneleri (komut, yığın, bağlayıcı) test bayrağıyla Komutlar, yığın ve bağlayıcı listelerinden süzülür; gerçek örnekler görünür kalır.
func TestAuthoringTestInstanceObjectsAreHiddenFromCommandStackAndConnectorLists(t *testing.T) {
	e := newConnectorEnv(t)
	ctx := context.Background()
	now := time.Now().UTC()
	mkCommand := func(id, name string) {
		c := domain.CommandDefinition{ID: id, Name: name, Command: "echo " + name, Cwd: e.dir, Shell: "/bin/sh", Kind: "task", ConcurrencyPolicy: "forbid", LifecycleMode: "managed", Env: map[string]string{}, CreatedAt: now, UpdatedAt: now}
		if err := e.st.SaveCommand(ctx, &c); err != nil {
			t.Fatal(err)
		}
	}
	mkCommand("cmd_gercek", "gercek-komut")
	mkCommand("cmd_deneme", "deneme-komut")
	for _, st := range []domain.Stack{{ID: "stk_gercek", Name: "gercek-yigin", Members: []domain.StackMember{{CommandID: "cmd_gercek"}}}, {ID: "stk_deneme", Name: "deneme-yigin", Members: []domain.StackMember{{CommandID: "cmd_deneme"}}}} {
		st := st
		st.CreatedAt, st.UpdatedAt = now, now
		if err := e.st.SaveStack(ctx, &st); err != nil {
			t.Fatal(err)
		}
	}
	instances := []domain.PackageInstance{
		{ID: "pk_gercek", ShortID: "aaaaaa", Name: "acme/g", Version: "1.0.0", Source: "local", Digest: "sha256:a", Status: domain.PackageReady},
		{ID: "pk_deneme", ShortID: "bbbbbb", Name: "acme/d", Version: "1.0.0", Source: "local", Digest: "sha256:b", Status: domain.PackageReady, Test: true},
	}
	for i := range instances {
		if err := e.st.SavePackageInstance(ctx, &instances[i]); err != nil {
			t.Fatal(err)
		}
	}
	for instance, objects := range map[string][][2]string{"pk_gercek": {{marketplace.ObjectLauncher, "cmd_gercek"}, {marketplace.ObjectStack, "stk_gercek"}}, "pk_deneme": {{marketplace.ObjectLauncher, "cmd_deneme"}, {marketplace.ObjectStack, "stk_deneme"}}} {
		for i, object := range objects {
			if err := e.st.AddPackageObject(ctx, domain.PackageObject{InstanceID: instance, Kind: object[0], ObjectID: object[1], Position: i + 1}); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, rec := range []domain.Connector{
		{ID: "cn_gercek", InstanceID: "pk_gercek", CapabilityID: "gercekbag", Transport: "stdio", Command: os.Args[0], Env: map[string]string{"AGENTSHELL_FAKE_MCP": "stdio"}, Dir: e.dir},
		{ID: "cn_deneme", InstanceID: "pk_deneme", CapabilityID: "denemebag", Transport: "stdio", Command: os.Args[0], Env: map[string]string{"AGENTSHELL_FAKE_MCP": "stdio"}, Dir: e.dir},
	} {
		created, err := e.server.connectors.Create(ctx, rec, rec.ID[3:]+"0000")
		if err != nil {
			t.Fatal(err)
		}
		e.server.connectors.Connect(ctx, created.ID) // listede görünmesi için kayıt yöneticiye girer (bağlanma sonucu önemsiz)
	}
	_, commands := e.call(http.MethodGet, "/api/commands", "", authoringAgent)
	if !strings.Contains(commands, "gercek-komut") || strings.Contains(commands, "deneme-komut") {
		t.Errorf("Komutlar: %s", commands)
	}
	_, stacks := e.call(http.MethodGet, "/api/stacks", "", authoringAgent)
	if !strings.Contains(stacks, "gercek-yigin") || strings.Contains(stacks, "deneme-yigin") {
		t.Errorf("Yığınlar: %s", stacks)
	}
	_, connectorList := e.call(http.MethodGet, "/api/connectors", "", authoringAgent)
	if !strings.Contains(connectorList, "gercekbag") || strings.Contains(connectorList, "denemebag") {
		t.Errorf("Bağlayıcılar: %s", connectorList)
	}
	// Run'lar: deneme launcher'ının ve deneme bağlayıcısının Run'ları varsayılan olarak listede görünmez (include_test=true ile görünür).
	for _, run := range []domain.Run{
		{ID: "run_gercek", Label: "gercek", Command: "echo gercek", Cwd: e.dir, Kind: "task", Status: domain.RunCompleted, CommandDefinitionID: "cmd_gercek", CreatedAt: now, StartedAt: &now},
		{ID: "run_deneme", Label: "deneme", Command: "echo deneme", Cwd: e.dir, Kind: "task", Status: domain.RunCompleted, CommandDefinitionID: "cmd_deneme", CreatedAt: now, StartedAt: &now, Test: true},
		{ID: "run_baglayici_deneme", Label: "connector denemebag", Command: "x", Cwd: e.dir, Kind: "connector", Status: domain.RunCompleted, CreatedAt: now, StartedAt: &now, Test: true},
		{ID: "run_baglayici_gercek", Label: "connector gercekbag", Command: "x", Cwd: e.dir, Kind: "connector", Status: domain.RunCompleted, CreatedAt: now, StartedAt: &now},
	} {
		run := run
		if err := e.st.SaveRun(ctx, &run); err != nil {
			t.Fatal(err)
		}
	}
	_, runList := e.call(http.MethodGet, "/api/runs", "", authoringAgent)
	if !strings.Contains(runList, "run_gercek") || !strings.Contains(runList, "run_baglayici_gercek") || strings.Contains(runList, "run_deneme") || strings.Contains(runList, "run_baglayici_deneme") {
		t.Errorf("Run listesi: %s", runList)
	}
	_, withTest := e.call(http.MethodGet, "/api/runs?include_test=true", "", authoringAgent)
	if !strings.Contains(withTest, "run_deneme") || !strings.Contains(withTest, "run_baglayici_deneme") {
		t.Errorf("include_test=true deneme Run'larını göstermeli: %s", withTest)
	}
	_, history := e.call(http.MethodGet, "/api/history", "", authoringAgent)
	if strings.Contains(history, "run_deneme") || !strings.Contains(history, "run_gercek") {
		t.Errorf("geçmiş: %s", history)
	}
	// Gizleme Run satırındaki işarete bağlıdır: deneme örneği silindikten sonra da Run'lar görünmez, limit görünenler üzerinden uygulanır.
	if err := e.st.DeletePackageInstance(ctx, "pk_deneme"); err != nil {
		t.Fatal(err)
	}
	_, afterUninstall := e.call(http.MethodGet, "/api/runs?limit=2", "", authoringAgent)
	var limited []map[string]any
	_ = json.Unmarshal([]byte(afterUninstall), &limited)
	if strings.Contains(afterUninstall, "run_deneme") || strings.Contains(afterUninstall, "run_baglayici_deneme") || len(limited) != 2 {
		t.Errorf("örnek silindikten sonra da gizli kalmalı ve limit görünenlere uygulanmalı: %d %s", len(limited), afterUninstall)
	}
	_, historyAfter := e.call(http.MethodGet, "/api/history", "", authoringAgent)
	if strings.Contains(historyAfter, "run_deneme") {
		t.Errorf("geçmiş: %s", historyAfter)
	}
	// Kayıtlar yerinde durur (süpürme ve kaldırma onları görür).
	if all, _ := e.st.Commands(ctx); len(all) != 2 {
		t.Errorf("kayıtlar silinmemeli: %d", len(all))
	}
}

// `agentshell pkg` gerçek daemon'a ajan olarak bağlanır: onay bekleyen adımda çıkış 4 verir, istek "ajan:agentshell pkg" adıyla kaydolur ve panel onayından sonra aynı komut geçer.
func TestPkgCLIActsAsAnAgentAgainstTheRealDaemon(t *testing.T) {
	e := newConnectorEnv(t)
	e.writePackage("acme-yazim", fakeStdioPackage(os.Args[0], "acme/yazim"))
	run := func(args ...string) (int, string, string) {
		var stdout, stderr strings.Builder
		code := pkgcli.Run(context.Background(), args, pkgcli.Options{BaseURL: func() (string, error) { return e.srv.URL, nil }, Stdout: &stdout, Stderr: &stderr, PollInterval: 10 * time.Millisecond})
		return code, stdout.String(), stderr.String()
	}
	code, out, _ := run("validate", "acme/yazim", "--dry-run")
	if code != pkgcli.ExitWaitingApproval || !strings.Contains(out, e.srv.URL+"/marketplace/authoring/aa_") {
		t.Fatalf("%d %s", code, out)
	}
	approvals, _ := e.st.AuthoringApprovals(context.Background(), "pending")
	if len(approvals) != 1 || approvals[0].RequestedBy != "ajan:agentshell pkg" {
		t.Fatalf("istek ajan olarak kaydolmalı: %+v", approvals)
	}
	// CLI onay veremez; panel verir.
	if status, _ := e.call(http.MethodPost, "/api/marketplace/authoring/approvals/"+approvals[0].ID+"/approve", `{}`, map[string]string{"X-AgentShell-MCP-Client": "agentshell pkg"}); status != http.StatusForbidden {
		t.Errorf("ajan onaylayamaz: %d", status)
	}
	if status, _ := e.call(http.MethodPost, "/api/marketplace/authoring/approvals/"+approvals[0].ID+"/approve", `{}`, e.dashboard()); status != http.StatusOK {
		t.Fatal(status)
	}
	code, out, errText := run("validate", "acme/yazim", "--dry-run")
	if code != pkgcli.ExitOK || !strings.Contains(out, "[ok] mcp_stdio yazim") || !strings.Contains(out, "echo") {
		t.Fatalf("%d %s %s", code, out, errText)
	}
	if code, out, _ = run("init", "acme/cli-yeni", "--kind", "catalog"); code != pkgcli.ExitOK || !strings.Contains(out, "Paket oluşturuldu") {
		t.Fatalf("%d %s", code, out)
	}
	if code, out, _ = run("pack", "acme/cli-yeni"); code != pkgcli.ExitOK || !strings.Contains(out, "path: packages/cli-yeni") {
		t.Fatalf("%d %s", code, out)
	}
	if code, _, errText = run("validate", "/etc"); code != pkgcli.ExitProblems || !strings.Contains(errText, "Yol yerel paket klasörlerinin dışında") {
		t.Fatalf("%d %s", code, errText)
	}
}
