package marketplace

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agentshell/agentshell/internal/domain"
)

func (f *fakePlatform) CreateConnector(_ context.Context, rec domain.Connector, shortID string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.connectors == nil {
		f.connectors, f.connectorShort = map[string]domain.Connector{}, map[string]string{}
	}
	f.next++
	f.createdConns++
	rec.ID = fmt.Sprintf("cn_%d", f.next)
	rec.Alias = rec.CapabilityID
	f.connectors[rec.ID] = rec
	f.connectorShort[rec.ID] = shortID
	f.record("create-connector %s", rec.ID)
	return rec.ID, nil
}

func (f *fakePlatform) UpdateConnector(_ context.Context, id string, rec domain.Connector) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	current, ok := f.connectors[id]
	if !ok {
		return fmt.Errorf("bağlayıcı yok: %s", id)
	}
	rec.ID, rec.Alias, rec.CapabilityID = id, current.Alias, current.CapabilityID // gerçek yönetici gibi: yetenek kimliği değişmez
	f.connectors[id] = rec
	f.updatedIDs = append(f.updatedIDs, id)
	f.record("update-connector %s", id)
	return nil
}

func (f *fakePlatform) ConnectConnector(ctx context.Context, id string) ConnectResult {
	f.mu.Lock()
	hold := f.connectHold
	f.mu.Unlock()
	if hold != nil {
		select {
		case <-hold:
		case <-ctx.Done():
			return ConnectResult{Status: domain.PackageFailed, Reason: "iptal edildi"}
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.connectedIDs = append(f.connectedIDs, id)
	f.connectedRecs = append(f.connectedRecs, f.connectors[id])
	if len(f.connectQueue) > 0 {
		result := f.connectQueue[0]
		f.connectQueue = f.connectQueue[1:]
		return result
	}
	if f.connectResult.Status == "" {
		return ConnectResult{Status: domain.PackageReady}
	}
	return f.connectResult
}

func (f *fakePlatform) ConnectorCapability(_ context.Context, id string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.capabilityErr != nil {
		return "", f.capabilityErr
	}
	return f.connectors[id].CapabilityID, nil
}

func (f *fakePlatform) ConnectorState(_ context.Context, id string) (string, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.connectorState, f.connectorStateReason
}

func (f *fakePlatform) DeleteConnector(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.connectors, id)
	f.deleted = append(f.deleted, id)
	return nil
}

const jiraMCPManifest = `apiVersion: agentshell.dev/v1
kind: Package
name: acme/jira
version: 1.0.0
title: Jira
description: Jira bağlayıcısı
parameters:
  - name: HOST
    type: string
    default: "jira.example.test"
  - name: JIRA_TOKEN
    type: secret
  - name: PROJECT
    type: string
    default: "HOT"
permissions:
  network: [jira.example.test]
provides:
  - type: mcp
    id: jira
    transport: http
    url: https://${HOST}/mcp
    headers:
      Authorization: "Bearer ${JIRA_TOKEN}"
      X-Project: "${PROJECT}$HOME"
    expose: on_demand
    tools:
      allow: ["jira_*"]
      writes: [jira_add_comment]
    checks:
      - tool: jira_get_issue
        args: { key: "${PROJECT}-1", token: "${JIRA_TOKEN}" }
        expect: ok
`

func TestInstallingAnMCPPackageCreatesAConnectorWithoutSecretsAndConnectsOnApproval(t *testing.T) {
	h := newHarness(t)
	h.addPackage("jira", map[string]string{"agentshell-package.yaml": jiraMCPManifest})
	install := h.request("acme/jira", map[string]string{"PROJECT": "OPS"})
	if len(h.platform.connectors) != 0 || len(h.platform.calls) != 0 {
		t.Fatal("istek hiçbir şey oluşturmamalı")
	}
	instance := h.approve(install.ID, ApproveInput{Secrets: map[string]string{"JIRA_TOKEN": "cok-gizli-jira-anahtari"}})
	if instance.Status != domain.PackageReady {
		t.Fatalf("%+v", instance)
	}
	if len(h.platform.connectors) != 1 || len(h.platform.connectedIDs) != 1 {
		t.Fatalf("bağlayıcı oluşturulup bağlanmalı: %v %v", h.platform.connectors, h.platform.connectedIDs)
	}
	var rec domain.Connector
	for _, c := range h.platform.connectors {
		rec = c
	}
	if rec.URL != "https://jira.example.test/mcp" || rec.Transport != "http" || rec.Expose != "on_demand" || rec.InstanceID != instance.ID || rec.CapabilityID != "jira" {
		t.Errorf("%+v", rec)
	}
	if rec.Headers["Authorization"] != "Bearer ${JIRA_TOKEN}" {
		t.Errorf("gizli başvuru kalmalı: %q", rec.Headers["Authorization"])
	}
	if rec.Headers["X-Project"] != "OPS$$HOME" {
		t.Errorf("gizli olmayan değer çözülür, gerçek dolar işareti kaçışlanır: %q", rec.Headers["X-Project"])
	}
	if args := rec.Checks[0].Args; args["key"] != "OPS-1" || args["token"] != "${JIRA_TOKEN}" {
		t.Errorf("denetim argümanları: %v", args)
	}
	if strings.Contains(fmt.Sprint(rec), "cok-gizli-jira-anahtari") {
		t.Fatal("gizli değer kayıtta")
	}
	if !strings.Contains(fmt.Sprint(rec.Writes, rec.Allow), "jira_add_comment") {
		t.Errorf("allow/writes: %+v", rec)
	}
	// Gizli değer yalnız örnek köküdeki 0600 .env dosyasında.
	info, err := os.Stat(filepath.Join(h.instances, instance.ShortID, ".env"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf(".env: %v %v", info, err)
	}
	if got := h.envFile(instance.ShortID)["JIRA_TOKEN"]; got != "cok-gizli-jira-anahtari" {
		t.Errorf(".env: %q", got)
	}
	values, secrets, err := h.svc.ConnectorValues(h.ctx, instance.ID)
	if err != nil || values["JIRA_TOKEN"] != "cok-gizli-jira-anahtari" || len(secrets) != 1 || secrets[0] != "cok-gizli-jira-anahtari" {
		t.Errorf("%v %v %v", values, secrets, err)
	}
	if masked := h.svc.SecretValues(); len(masked) != 1 || masked[0] != "cok-gizli-jira-anahtari" {
		t.Errorf("gizli değer maskeleme kaynağında olmalı: %v", masked)
	}
	// Veritabanındaki örnek kaydı ve nesne kaydı gizli değer taşımaz.
	saved, _ := h.repo.PackageInstance(h.ctx, instance.ID)
	if strings.Contains(fmt.Sprint(saved), "cok-gizli-jira-anahtari") {
		t.Fatal("örnek kaydında gizli değer")
	}
	objects, _ := h.repo.PackageObjects(h.ctx, instance.ID)
	if len(objects) != 1 || objects[0].Kind != ObjectConnector {
		t.Errorf("nesneler: %+v", objects)
	}
}

func TestMCPConnectOutcomesBecomeTheInstanceStatus(t *testing.T) {
	for _, tc := range []struct {
		result ConnectResult
		want   string
	}{
		{ConnectResult{Status: domain.PackageNotReady, Reason: "denetim başarısız: jira_get_issue: x"}, domain.PackageNotReady},
		{ConnectResult{Status: domain.PackageFailed, Reason: "sunucuya bağlanılamadı"}, domain.PackageFailed},
	} {
		h := newHarness(t)
		h.addPackage("jira", map[string]string{"agentshell-package.yaml": jiraMCPManifest})
		h.platform.connectResult = tc.result
		instance := h.approve(h.request("acme/jira", nil).ID, ApproveInput{Secrets: map[string]string{"JIRA_TOKEN": "gizli-anahtar-1"}})
		if instance.Status != tc.want || instance.StatusReason != tc.result.Reason {
			t.Errorf("%s: %+v", tc.want, instance)
		}
	}
}

func TestMCPInstallNeedsTheSameConsentAndTheSecretIsRequired(t *testing.T) {
	h := newHarness(t)
	h.addPackage("jira", map[string]string{"agentshell-package.yaml": jiraMCPManifest})
	if _, err := h.svc.RequestInstall(h.ctx, InstallRequest{Name: "acme/jira", Params: map[string]string{"JIRA_TOKEN": "x"}}); err == nil {
		t.Error("gizli değer istekle kabul edilmemeli")
	}
	install := h.request("acme/jira", nil)
	if _, err := h.svc.Approve(h.ctx, install.ID, ApproveInput{}); err == nil {
		t.Fatal("gizli parametre olmadan onay reddedilmeli")
	}
	if len(h.platform.connectors) != 0 {
		t.Error("reddedilen onay bağlayıcı oluşturmamalı")
	}
	// Paket onaydan sonra değişirse (özet) kurulum yapılmaz.
	h.addPackage("jira", map[string]string{"agentshell-package.yaml": strings.Replace(jiraMCPManifest, "version: 1.0.0", "version: 1.0.0\ntags: [x]", 1)})
	if _, err := h.svc.Approve(h.ctx, install.ID, ApproveInput{Secrets: map[string]string{"JIRA_TOKEN": "gizli-anahtar-2"}}); err == nil || !strings.Contains(err.Error(), "paket değişti") {
		t.Errorf("özet değişimi: %v", err)
	}
	if len(h.platform.connectors) != 0 {
		t.Error("değişen paket bağlayıcı oluşturmamalı")
	}
}

func TestMCPUninstallDeletesTheConnectorAndParametersReconnect(t *testing.T) {
	h := newHarness(t)
	h.addPackage("jira", map[string]string{"agentshell-package.yaml": jiraMCPManifest})
	instance := h.approve(h.request("acme/jira", nil).ID, ApproveInput{Secrets: map[string]string{"JIRA_TOKEN": "gizli-anahtar-3"}})
	if len(h.platform.connectedIDs) != 1 {
		t.Fatal("ilk bağlantı")
	}
	// Parametre güncelleme: kayıt yeniden üretilir ve yeniden bağlanır.
	updated, err := h.svc.SetParameters(h.ctx, instance.ID, map[string]string{"PROJECT": "NEW"}, map[string]string{"JIRA_TOKEN": "gizli-anahtar-4"})
	if err != nil || updated.Status != domain.PackageInstalling {
		t.Fatalf("%+v %v", updated, err)
	}
	h.waitDone(instance.ID)
	var rec domain.Connector
	for _, c := range h.platform.connectors {
		rec = c
	}
	if rec.Headers["X-Project"] != "NEW$$HOME" || strings.Contains(fmt.Sprint(rec), "gizli-anahtar-4") {
		t.Errorf("%+v", rec)
	}
	if len(h.platform.connectedIDs) != 2 {
		t.Errorf("yeniden bağlanmalı: %v", h.platform.connectedIDs)
	}
	if values, _, _ := h.svc.ConnectorValues(h.ctx, instance.ID); values["JIRA_TOKEN"] != "gizli-anahtar-4" {
		t.Errorf("yeni gizli değer .env'de olmalı: %v", values)
	}
	if _, err = h.svc.Uninstall(h.ctx, instance.ID, false); err != nil {
		t.Fatal(err)
	}
	if len(h.platform.connectors) != 0 {
		t.Errorf("bağlayıcı silinmeli: %v", h.platform.connectors)
	}
	if _, err = os.Stat(filepath.Join(h.instances, instance.ShortID)); !os.IsNotExist(err) {
		t.Error("örnek klasörü silinmeli")
	}
}

func TestEncodeStoredKeepsParameterValuesLiteral(t *testing.T) {
	values := map[string]string{"A": "${B}", "B": "x", "TOKEN": "t"}
	got, err := encodeStored("${A}-${B}-${TOKEN}-$-${C:-var}", values, map[string]bool{"TOKEN": true})
	if err != nil || got != "$${B}-x-${TOKEN}-$$-var" {
		t.Fatalf("%q %v", got, err)
	}
	if _, err = encodeStored("${YOK}", values, nil); err == nil {
		t.Error("tanımsız başvuru hata olmalı")
	}
	if _, err = renderPlain("${TOKEN}", values, map[string]bool{"TOKEN": true}); err == nil {
		t.Error("komut/adres gizli parametre alamaz")
	}
}

const stdioSheetManifest = `apiVersion: agentshell.dev/v1
kind: Package
name: acme/stdiotool
version: 1.0.0
title: Stdio araç
parameters:
  - name: HOST
    type: string
    default: "jira.example.test"
  - name: API_TOKEN
    type: secret
  - name: REGION
    type: string
permissions:
  exec: [npx]
provides:
  - type: mcp
    id: stdiotool
    transport: stdio
    command: npx
    args: ["-y", "mcp-remote", "https://${HOST}/mcp", "--region", "${REGION}"]
    env:
      API_TOKEN: "${API_TOKEN}"
      PLAIN_FLAG: "1"
    expose: direct
    tools:
      allow: ["jira_*"]
      writes: [jira_add_comment]
`

func TestSheetShowsWhatAnMCPPackageWillRunForBothTransports(t *testing.T) {
	h := newHarness(t)
	h.addPackage("stdiotool", map[string]string{"agentshell-package.yaml": stdioSheetManifest})
	h.addPackage("jira", map[string]string{"agentshell-package.yaml": jiraMCPManifest})
	// stdio: komut ve argümanlar çözülür (verilen parametre varsayılanı ezer), değeri olmayan "<AD>", env yalnız ADLARIYLA.
	sheet, err := h.svc.SheetWith(h.ctx, "local", "acme/stdiotool", "", map[string]string{"HOST": "baska.example.test"})
	if err != nil || len(sheet.Connectors) != 1 {
		t.Fatalf("%+v %v", sheet, err)
	}
	c := sheet.Connectors[0]
	if c.Transport != "stdio" || c.Command != "npx" || strings.Join(c.Args, " ") != "-y mcp-remote https://baska.example.test/mcp --region <REGION>" || c.Expose != "direct" {
		t.Errorf("%+v", c)
	}
	if strings.Join(c.EnvNames, ",") != "API_TOKEN,PLAIN_FLAG" || len(c.Allow) != 1 || c.Writes[0] != "jira_add_comment" {
		t.Errorf("%+v", c)
	}
	encoded := fmt.Sprintf("%+v", sheet)
	if strings.Contains(encoded, "gizli:") && !strings.Contains(encoded, "<gizli: ") {
		t.Errorf("gizli başvuru <gizli: AD> biçiminde olmalı: %s", encoded)
	}
	// http: adres çözülür, gizli başvuru yalnız adlarda; başlık değerleri hiç gösterilmez.
	sheet, err = h.svc.Sheet(h.ctx, "local", "acme/jira", "")
	if err != nil || len(sheet.Connectors) != 1 {
		t.Fatalf("%+v %v", sheet, err)
	}
	c = sheet.Connectors[0]
	if c.Transport != "http" || c.URL != "https://jira.example.test/mcp" || c.Command != "" || c.Expose != "on_demand" {
		t.Errorf("%+v", c)
	}
	if strings.Join(c.HeaderNames, ",") != "Authorization,X-Project" || len(c.Allow) != 1 {
		t.Errorf("%+v", c)
	}
	if blob := fmt.Sprintf("%+v", c); strings.Contains(blob, "Bearer") || strings.Contains(blob, "$HOME") {
		t.Errorf("başlık değerleri gösterilmemeli: %s", blob)
	}
	// Gizli başvuru bir argümanda ("<gizli: AD>") göründüğünde değer değil işaret.
	if got := previewText("x-${API_TOKEN}-${HOST}", map[string]string{"HOST": "h"}, map[string]bool{"API_TOKEN": true}); got != "x-<gizli: API_TOKEN>-h" {
		t.Errorf("%q", got)
	}
}

func TestValidatorRejectsADefaultOnASecretReference(t *testing.T) {
	manifest := strings.Replace(mcpManifest, `JIRA_TOKEN: "${JIRA_TOKEN}"`, `JIRA_TOKEN: "${JIRA_TOKEN:-varsayilan}"`, 1)
	problems := Validate(writePackage(t, map[string]string{"agentshell-package.yaml": manifest}))
	if !has(problems, "provides[0].env.JIRA_TOKEN", "varsayılan") {
		t.Errorf("%v", problems)
	}
}

func TestFinalOutcomeIsReconciledWithALiveDisabledConnector(t *testing.T) {
	h := newHarness(t)
	h.addPackage("jira", map[string]string{"agentshell-package.yaml": jiraMCPManifest})
	// Bağlayıcı ilk bağlantıdan hemen sonra (iş durumu yazmadan önce) devre dışı kalmış.
	h.platform.connectorState, h.platform.connectorStateReason = domain.PackageDisabled, "art arda çöktü: bağlantı koptu"
	instance := h.approve(h.request("acme/jira", nil).ID, ApproveInput{Secrets: map[string]string{"JIRA_TOKEN": "gizli-anahtar-9"}})
	if instance.Status != domain.PackageDisabled || instance.StatusReason != "art arda çöktü: bağlantı koptu" {
		t.Fatalf("örnek bağlayıcının durumuna eşlenmeli: %+v", instance)
	}
	// Başarısız bağlantı devre dışı bildirimiyle ezilmez.
	h2 := newHarness(t)
	h2.addPackage("jira", map[string]string{"agentshell-package.yaml": jiraMCPManifest})
	h2.platform.connectResult = ConnectResult{Status: domain.PackageFailed, Reason: "bağlanamadı"}
	h2.platform.connectorState = domain.PackageDisabled
	if got := h2.approve(h2.request("acme/jira", nil).ID, ApproveInput{Secrets: map[string]string{"JIRA_TOKEN": "gizli-anahtar-9"}}); got.Status != domain.PackageFailed {
		t.Errorf("%+v", got)
	}
}

// Başlık değerleri bağlantıda kırpılır; bu yüzden gizli değerin kırpılmış biçimi de maskelenecek değerlerdedir (ham biçim de).
func TestSecretMaskingIncludesTheTrimmedForm(t *testing.T) {
	h := newHarness(t)
	h.addPackage("jira", map[string]string{"agentshell-package.yaml": jiraMCPManifest})
	install := h.request("acme/jira", map[string]string{"PROJECT": "OPS"})
	instance := h.approve(install.ID, ApproveInput{Secrets: map[string]string{"JIRA_TOKEN": "  bosluklu-anahtar-9  "}})
	if instance.Status != domain.PackageReady {
		t.Fatalf("%+v", instance)
	}
	_, secrets, err := h.svc.ConnectorValues(h.ctx, instance.ID)
	if err != nil || len(secrets) != 2 || secrets[0] != "  bosluklu-anahtar-9  " || secrets[1] != "bosluklu-anahtar-9" {
		t.Errorf("%v %v", secrets, err)
	}
	if masked := h.svc.SecretValues(); len(masked) != 2 || masked[1] != "bosluklu-anahtar-9" {
		t.Errorf("maskeleme kaynağı kırpılmış biçimi de içermeli: %q", masked)
	}
	// Süreç çıktısı ve çağrı özeti maskeleri bu listeyi kullanır: kırpılmış biçim metinden silinir.
	text := "Authorization: bosluklu-anahtar-9"
	for _, secret := range h.svc.SecretValues() {
		text = strings.ReplaceAll(text, secret, "•••")
	}
	if strings.Contains(text, "bosluklu-anahtar-9") {
		t.Errorf("%s", text)
	}
}

func TestInvalidToolsWritesEntriesAreValidationProblemsNotSilentSkips(t *testing.T) {
	for _, entry := range []string{"delete_[", "x/delete", "sil?", "yaz yaz", ""} {
		manifest := strings.Replace(jiraMCPManifest, "writes: [jira_add_comment]", `writes: ["`+entry+`"]`, 1)
		problems := Validate(writePackage(t, map[string]string{"agentshell-package.yaml": manifest}))
		if !hasPrefixPath(problems, "provides[0].tools.writes[0]") {
			t.Errorf("%q geçersiz sayılmalı: %+v", entry, problems)
		}
	}
	for _, entry := range []string{"*", "jira_*", "jira_add_comment", "ns:delete.x-1"} {
		manifest := strings.Replace(jiraMCPManifest, "writes: [jira_add_comment]", `writes: ["`+entry+`"]`, 1)
		if problems := Validate(writePackage(t, map[string]string{"agentshell-package.yaml": manifest})); hasPrefixPath(problems, "provides[0].tools.writes") {
			t.Errorf("%q geçerli olmalı: %+v", entry, problems)
		}
	}
}

func TestWritesStarSpansSlashesInToolNames(t *testing.T) {
	for _, tool := range []string{"x/delete", "delete_all", "a/b/c"} {
		if !domain.WritesMatch([]string{"*"}, tool) {
			t.Errorf("* %q araç adını kapsamalı", tool)
		}
	}
	if !domain.WritesMatch([]string{"x/*"}, "x/delete") || domain.WritesMatch([]string{"delete_*"}, "list_items") || !domain.WritesMatch([]string{"*_delete"}, "x/y_delete") || domain.WritesMatch([]string{"a*b*c"}, "a-c") {
		t.Error("joker eşleştirme hatalı")
	}
}
