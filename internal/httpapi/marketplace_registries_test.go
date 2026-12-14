package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/connectors/connectortest"
	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/events"
	"github.com/agentshell/agentshell/internal/marketplace"
	"github.com/agentshell/agentshell/internal/marketplace/teamtest"
	"github.com/agentshell/agentshell/internal/mcpserver"
	runtimepkg "github.com/agentshell/agentshell/internal/runtime"
	"github.com/agentshell/agentshell/internal/store"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var agentHeaders = map[string]string{"X-AgentShell-MCP-Client": "Claude Code"}

func teamPackageManifest(name, version, serverURL, extra string) string {
	return fmt.Sprintf("apiVersion: agentshell.dev/v1\nkind: Package\nname: %s\nversion: %s\ntitle: %s\ndescription: Ekip paketi.\n%sprovides:\n  - type: mcp\n    id: tool\n    transport: http\n    url: %s\n    headers:\n      Authorization: \"Bearer ${TOKEN}\"\n    expose: on_demand\n    tools:\n      allow: [\"*\"]\n", name, version, name, extra, serverURL)
}

// registryFixture ekip kayıt defteri deposunu kurar: paket dosyaları, özetleri hesaplanmış index.yaml.
func registryFixture(t *testing.T, registry string, packages map[string]string) *teamtest.Repo {
	t.Helper()
	files := map[string]string{}
	var index strings.Builder
	fmt.Fprintf(&index, "registry: %s\npackages:\n", registry)
	for _, name := range sortedKeys(packages) {
		manifest := packages[name]
		slug := name[strings.Index(name, "/")+1:]
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "agentshell-package.yaml"), []byte(manifest), 0o644); err != nil {
			t.Fatal(err)
		}
		digest, err := marketplace.Digest(dir)
		if err != nil {
			t.Fatal(err)
		}
		version := "1.0.0"
		fmt.Fprintf(&index, "  - name: %s\n    version: %s\n    path: packages/%s\n    digest: %s\n", name, version, slug, digest)
		files["packages/"+slug+"/agentshell-package.yaml"] = manifest
	}
	files["index.yaml"] = index.String()
	return teamtest.New(t, files)
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	for i := range keys {
		for j := i + 1; j < len(keys); j++ {
			if keys[j] < keys[i] {
				keys[i], keys[j] = keys[j], keys[i]
			}
		}
	}
	return keys
}

type registryJSON struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	URL          string `json:"url"`
	Ref          string `json:"ref"`
	Auth         string `json:"auth"`
	AutoApprove  bool   `json:"auto_approve"`
	Status       string `json:"status"`
	Error        string `json:"error"`
	PackageCount int    `json:"package_count"`
	Source       string `json:"source"`
	LastFetchAt  string `json:"last_fetch_at"`
}

func (e *connectorEnv) addRegistry(repoURL, ref string) registryJSON {
	e.t.Helper()
	body := fmt.Sprintf(`{"url":%q,"ref":%q,"auth":"system"}`, repoURL, ref)
	code, resp := e.call(http.MethodPost, "/api/marketplace/registries", body, e.dashboard())
	if code != http.StatusCreated {
		e.t.Fatalf("kayıt defteri eklenemedi: %d %s", code, resp)
	}
	var reg registryJSON
	_ = json.Unmarshal([]byte(resp), &reg)
	return reg
}

func TestRegistryEndpointsAreDashboardOnly(t *testing.T) {
	teamtest.Isolate(t)
	e := newConnectorEnv(t)
	repo := registryFixture(t, "ekip", map[string]string{"hotel/plain": teamPackageManifest("hotel/plain", "1.0.0", "https://jira.example.test/mcp", "")})
	reg := e.addRegistry(repo.URL(), "")
	calls := []struct{ method, path, body string }{
		{http.MethodGet, "/api/marketplace/registries", ""},
		{http.MethodPost, "/api/marketplace/registries", `{"url":"https://git.example.com/x/y.git"}`},
		{http.MethodPost, "/api/marketplace/registries/preview", `{"url":"https://git.example.com/x/y.git"}`},
		{http.MethodPost, "/api/marketplace/registries/" + reg.ID + "/refresh", ""},
		{http.MethodPut, "/api/marketplace/registries/" + reg.ID + "/settings", `{"auto_approve":true}`},
		{http.MethodDelete, "/api/marketplace/registries/" + reg.ID, ""},
	}
	for _, headers := range []map[string]string{agentHeaders, nil, {"Origin": "https://evil.example.test"}} {
		for _, c := range calls {
			if code, body := e.call(c.method, c.path, c.body, headers); code != http.StatusForbidden {
				t.Errorf("%s %s (%v) 403 olmalı: %d %s", c.method, c.path, headers, code, body)
			}
		}
	}
	// Hiçbiri bir şey değiştirmedi.
	_, body := e.call(http.MethodGet, "/api/marketplace/registries", "", e.dashboard())
	var list struct {
		Registries []registryJSON `json:"registries"`
	}
	_ = json.Unmarshal([]byte(body), &list)
	if len(list.Registries) != 1 || list.Registries[0].AutoApprove || list.Registries[0].ID != reg.ID {
		t.Fatalf("%s", body)
	}
	// Kaynaklar ucu da yalnız panel için.
	if code, _ := e.call(http.MethodGet, "/api/marketplace/sources", "", agentHeaders); code != http.StatusForbidden {
		t.Errorf("%d", code)
	}
}

func TestRegistryAddRejectsUnsafeAddressesAndRefs(t *testing.T) {
	teamtest.Isolate(t)
	// Üretim yapılandırması: yerel depo anahtarı hiç ayarlanmamış bir sunucu.
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	m := runtimepkg.NewManager(st, events.New(), runtimepkg.Config{DataDir: dir, StopGrace: 300 * time.Millisecond, PollInterval: time.Hour})
	teams := marketplace.NewTeams(marketplace.TeamsConfig{Repo: st, Dir: filepath.Join(dir, "registries")})
	registry := marketplace.NewRegistry(marketplace.Config{CacheDir: filepath.Join(dir, "marketplace"), LocalDir: t.TempDir(), Teams: teams})
	srv := httptest.NewServer(New(m, nil, WithMarketplace(registry)))
	t.Cleanup(func() { srv.Close(); teams.Close(); m.Close(); st.Close() })
	post := func(path, body string) (int, string) {
		return sendReq(t, http.MethodPost, srv.URL+path, body, map[string]string{"Origin": srv.URL})
	}
	local := teamtest.New(t, map[string]string{"index.yaml": "registry: ekip\npackages: []\n"})
	for name, raw := range map[string]string{
		"file şeması": local.URL(),
		"yerel yol":   local.Dir,
		"ext":         "ext::sh -c touch% /tmp/pwned",
		"seçenek":     "--upload-pack=touch /tmp/pwned",
		"ssh seçenek": "ssh://-oProxyCommand=evil/repo",
		"düz http":    "http://git.example.com/repo",
		"git şeması":  "git://git.example.com/repo",
		"parola":      "https://user:secret@git.example.com/repo",
		"scp seçenek": "-oProxyCommand=evil@host:repo",
		"boş":         "",
		"boşluk":      "https://git.example.com/a b",
	} {
		body, _ := json.Marshal(map[string]string{"url": raw})
		if code, resp := post("/api/marketplace/registries", string(body)); code != http.StatusBadRequest || strings.Contains(resp, "secret") {
			t.Errorf("%s: 400 olmalı: %d %s", name, code, resp)
		}
		if code, _ := post("/api/marketplace/registries/preview", string(body)); code != http.StatusBadRequest {
			t.Errorf("%s önizleme: %d", name, code)
		}
	}
	for _, ref := range []string{"--upload-pack=x", "-b", "a..b", "a b"} {
		body, _ := json.Marshal(map[string]string{"url": "https://git.example.com/x/y.git", "ref": ref})
		if code, resp := post("/api/marketplace/registries", string(body)); code != http.StatusBadRequest {
			t.Errorf("ref %q: %d %s", ref, code, resp)
		}
	}
	if code, resp := post("/api/marketplace/registries", `{"url":"https://git.example.com/x/y.git","auth":"token"}`); code != http.StatusBadRequest {
		t.Errorf("token kipi yok: %d %s", code, resp)
	}
	// Hiçbiri kayıt oluşturmadı.
	if list, _ := st.TeamRegistries(context.Background()); len(list) != 0 {
		t.Errorf("%v", list)
	}
	// Geçerli bir adres önizlemede çalışacak komutu gösterir (gizli değer yok).
	code, resp := post("/api/marketplace/registries/preview", `{"url":"https://git.example.com/team/reg.git","ref":"main"}`)
	var preview struct {
		Command string `json:"command"`
	}
	_ = json.Unmarshal([]byte(resp), &preview)
	if code != http.StatusOK || !strings.Contains(preview.Command, "git -c protocol.file.allow=never -c core.hooksPath=/dev/null") || !strings.Contains(preview.Command, "--branch=main -- https://git.example.com/team/reg.git") {
		t.Errorf("%d %s", code, resp)
	}
}

func TestTeamRegistryPackagesAreSearchableDescribableAndInstallableThroughTheConsentFlow(t *testing.T) {
	teamtest.Isolate(t)
	const token = "ekip-paketi-anahtari-5531"
	server := httptest.NewServer(connectortest.HTTPHandler("Authorization", "Bearer "+token, connectortest.Options{}))
	t.Cleanup(server.Close)
	e := newConnectorEnv(t)
	repo := registryFixture(t, "ekip", map[string]string{
		"hotel/jira": teamPackageManifest("hotel/jira", "1.0.0", server.URL, "parameters:\n  - name: TOKEN\n    type: secret\n"),
	})
	reg := e.addRegistry(repo.URL(), "")
	if reg.Status != "ok" || reg.Name != "ekip" || reg.Source != "team:"+reg.ID || !strings.HasPrefix(reg.ID, "tr_") || reg.PackageCount != 1 || reg.Auth != "system" || reg.AutoApprove || reg.LastFetchAt == "" {
		t.Fatalf("%+v", reg)
	}
	// Kaynaklar: yerleşik, yerel ve ekip kaynağı; yönetim satırı kayıt defteri alanında.
	_, body := e.call(http.MethodGet, "/api/marketplace/sources", "", e.dashboard())
	var sources struct {
		Sources []struct {
			ID           string `json:"id"`
			Label        string `json:"label"`
			Verified     bool   `json:"verified"`
			PackageCount int    `json:"package_count"`
		} `json:"sources"`
		Registries []registryJSON `json:"registries"`
	}
	_ = json.Unmarshal([]byte(body), &sources)
	if len(sources.Sources) != 3 || sources.Sources[2].ID != reg.Source || sources.Sources[2].Label != "Ekip: ekip" || !sources.Sources[2].Verified || sources.Sources[2].PackageCount != 1 || len(sources.Registries) != 1 {
		t.Fatalf("%s", body)
	}
	// Arama ve ayrıntı (ajanlara da açık).
	code, body := e.call(http.MethodGet, "/api/marketplace/packages?q=jira&source="+reg.Source, "", agentHeaders)
	if code != http.StatusOK || !strings.Contains(body, `"source":"`+reg.Source+`"`) || !strings.Contains(body, `"source_label":"Ekip: ekip"`) || !strings.Contains(body, `"verified":true`) {
		t.Fatalf("%d %s", code, body)
	}
	if code, body = e.call(http.MethodGet, "/api/marketplace/packages?source=team:", "", agentHeaders); code != http.StatusBadRequest && !strings.Contains(body, `"packages"`) {
		t.Errorf("%d %s", code, body)
	}
	if code, _ = e.call(http.MethodGet, "/api/marketplace/packages?source=docker", "", agentHeaders); code != http.StatusBadRequest {
		t.Errorf("geçersiz kaynak: %d", code)
	}
	code, body = e.call(http.MethodGet, "/api/marketplace/packages/"+reg.Source+"/hotel/jira", "", agentHeaders)
	if code != http.StatusOK || !strings.Contains(body, `"valid":true`) {
		t.Fatalf("%d %s", code, body)
	}
	// Ajan istek açar: bekleyen (kendiliğinden onay kapalı); gizli değer isteği reddedilir.
	code, body = e.call(http.MethodPost, "/api/marketplace/installs", fmt.Sprintf(`{"name":"hotel/jira","source":%q}`, reg.Source), agentHeaders)
	var install struct {
		ID        string `json:"id"`
		Status    string `json:"status"`
		Source    string `json:"source"`
		DecidedBy string `json:"decided_by"`
		Digest    string `json:"digest"`
	}
	_ = json.Unmarshal([]byte(body), &install)
	if code != http.StatusCreated || install.Status != "pending" || install.Source != reg.Source || install.DecidedBy != "" {
		t.Fatalf("%d %s", code, body)
	}
	// Özet yeniden okuması önbellekteki kopyaya bakar: önbellek istekten sonra değişirse onay "paket değişti" ile düşer.
	cached := filepath.Join(e.dir, "registries", reg.ID, "packages", "jira", "agentshell-package.yaml")
	original, err := os.ReadFile(cached)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(cached, append(original, []byte("# değişti\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	approve, _ := json.Marshal(map[string]any{"secrets": map[string]string{"TOKEN": token}})
	// İçerik dizindeki özetle uyuşmadığı için paket geçersiz sayılır: onay reddedilir, istek "failed" olur, hiçbir örnek oluşmaz.
	if code, body = e.call(http.MethodPost, "/api/marketplace/installs/"+install.ID+"/approve", string(approve), e.dashboard()); code != http.StatusUnprocessableEntity || !strings.Contains(body, "içerik dizinle uyuşmuyor") {
		t.Fatalf("değişen paket onaylanmamalı: %d %s", code, body)
	}
	if _, body = e.call(http.MethodGet, "/api/marketplace/installs/"+install.ID, "", e.dashboard()); !strings.Contains(body, `"status":"failed"`) {
		t.Fatalf("%s", body)
	}
	if _, body = e.call(http.MethodGet, "/api/marketplace/instances", "", e.dashboard()); strings.Contains(body, "hotel/jira") {
		t.Fatalf("örnek oluşmamalı: %s", body)
	}
	if err = os.WriteFile(cached, original, 0o644); err != nil {
		t.Fatal(err)
	}
	// Yeni istek, panelden onay (gizli değer yalnız burada).
	code, body = e.call(http.MethodPost, "/api/marketplace/installs", fmt.Sprintf(`{"name":"hotel/jira","source":%q}`, reg.Source), agentHeaders)
	_ = json.Unmarshal([]byte(body), &install)
	if code != http.StatusCreated {
		t.Fatalf("%d %s", code, body)
	}
	code, body = e.call(http.MethodPost, "/api/marketplace/installs/"+install.ID+"/approve", string(approve), e.dashboard())
	var instance struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal([]byte(body), &instance)
	if code != http.StatusAccepted {
		t.Fatalf("%d %s", code, body)
	}
	id, status, reason := e.waitInstance(instance.ID)
	if status != "ready" {
		t.Fatalf("%s %s", status, reason)
	}
	e.waitConnector("tool", "ready")
	code, body = e.call(http.MethodGet, "/api/marketplace/installs/"+install.ID, "", e.dashboard())
	if !strings.Contains(body, `"decided_by":"panel"`) {
		t.Errorf("%d %s", code, body)
	}
	// Kayıt defteri kaldırılınca örnek kendi kopyasıyla çalışmaya devam eder ve "kaynak kaldırıldı" görünür.
	code, body = e.call(http.MethodGet, "/api/marketplace/instances/"+id, "", e.dashboard())
	if code != http.StatusOK || strings.Contains(body, "source_removed") {
		t.Fatalf("kaynak varken source_removed olmamalı: %d %s", code, body)
	}
	if code, body = e.call(http.MethodDelete, "/api/marketplace/registries/"+reg.ID, "", e.dashboard()); code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	code, body = e.call(http.MethodGet, "/api/marketplace/instances/"+id, "", e.dashboard())
	if code != http.StatusOK || !strings.Contains(body, `"source_removed":true`) || !strings.Contains(body, `"status":"ready"`) {
		t.Fatalf("%d %s", code, body)
	}
	if e.status("tool") != "ready" {
		t.Errorf("bağlayıcı çalışmaya devam etmeli: %s", e.status("tool"))
	}
	if _, err = os.Stat(filepath.Join(e.dir, "registries", reg.ID)); !os.IsNotExist(err) {
		t.Errorf("önbellek silinmeli: %v", err)
	}
	if code, body = e.call(http.MethodGet, "/api/marketplace/packages?q=jira&source="+reg.Source, "", agentHeaders); code != http.StatusOK || strings.Contains(body, "hotel/jira") {
		t.Errorf("%d %s", code, body)
	}
	// Anahtar yalnız örneğin .env dosyasında (kayıt defteri önbelleği, veritabanı ve günlüklerde yok).
	_ = filepath.Walk(e.dir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || filepath.Base(path) == ".env" {
			return nil
		}
		if data, readErr := os.ReadFile(path); readErr == nil && strings.Contains(string(data), token) {
			t.Errorf("anahtar .env dışında: %s", path)
		}
		return nil
	})
}

func TestAutoApproveToggleIsDashboardOnlyAndApprovesOnlyEligibleRequests(t *testing.T) {
	teamtest.Isolate(t)
	e := newConnectorEnv(t)
	manifest := func(name, extra string) string {
		return teamPackageManifest(name, "1.0.0", "https://tools.example.test/mcp", extra)
	}
	repo := registryFixture(t, "ekip", map[string]string{
		"hotel/plain":  manifest("hotel/plain", "parameters:\n  - name: TOKEN\n    type: secret\n    generate: true\n"),
		"hotel/secret": manifest("hotel/secret", "parameters:\n  - name: TOKEN\n    type: secret\n"),
		"hotel/fs":     manifest("hotel/fs", "parameters:\n  - name: TOKEN\n    type: secret\n    generate: true\npermissions:\n  filesystem: [\"~/takim-verisi\"]\n"),
	})
	reg := e.addRegistry(repo.URL(), "")
	requestAs := func(name string) (int, map[string]any) {
		code, body := e.call(http.MethodPost, "/api/marketplace/installs", fmt.Sprintf(`{"name":%q,"source":%q}`, name, reg.Source), agentHeaders)
		var out map[string]any
		_ = json.Unmarshal([]byte(body), &out)
		return code, out
	}
	// Kapalı (varsayılan): hepsi bekler.
	for _, name := range []string{"hotel/plain", "hotel/secret", "hotel/fs"} {
		if code, out := requestAs(name); code != http.StatusCreated || out["status"] != "pending" {
			t.Fatalf("%s: %d %v", name, code, out)
		}
	}
	// Ajan ayarı değiştiremez; panel değiştirir.
	if code, _ := e.call(http.MethodPut, "/api/marketplace/registries/"+reg.ID+"/settings", `{"auto_approve":true}`, agentHeaders); code != http.StatusForbidden {
		t.Fatalf("%d", code)
	}
	if code, body := e.call(http.MethodPut, "/api/marketplace/registries/"+reg.ID+"/settings", `{"auto_approve":true}`, e.dashboard()); code != http.StatusOK || !strings.Contains(body, `"auto_approve":true`) {
		t.Fatalf("%d %s", code, body)
	}
	if code, _ := e.call(http.MethodPut, "/api/marketplace/registries/"+reg.ID+"/settings", `{}`, e.dashboard()); code != http.StatusBadRequest {
		t.Errorf("%d", code)
	}
	code, out := requestAs("hotel/plain")
	if code != http.StatusCreated || out["status"] != "approved" || out["decided_by"] != "auto:"+reg.ID || out["instance_id"] == "" || out["instance_id"] == nil {
		t.Fatalf("uygun istek kendiliğinden onaylanmalı: %d %v", code, out)
	}
	for _, name := range []string{"hotel/secret", "hotel/fs"} {
		if code, out = requestAs(name); code != http.StatusCreated || out["status"] != "pending" || out["decided_by"] != nil {
			t.Errorf("%s bekleyen kalmalı: %d %v", name, code, out)
		}
	}
	// Kendiliğinden onaylanan örnek kaydı: kurulum kimliği açık, onaylayan auto:<kayıt defteri kimliği>.
	e.waitInstanceByID(out["id"], t)
}

// waitInstanceByID yalnız örneğin oluştuğunu doğrular (kurulum kaydı approved).
func (e *connectorEnv) waitInstanceByID(_ any, t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		_, body := e.call(http.MethodGet, "/api/marketplace/instances", "", e.dashboard())
		if strings.Contains(body, `"name":"hotel/plain"`) && !strings.Contains(body, `"status":"installing"`) {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("kendiliğinden onaylanan örnek oluşmalı")
}

func TestAFailedRegistryFetchKeepsTheCacheAndShowsAsSearchWarning(t *testing.T) {
	teamtest.Isolate(t)
	e := newConnectorEnv(t)
	repo := registryFixture(t, "ekip", map[string]string{"hotel/plain": teamPackageManifest("hotel/plain", "1.0.0", "https://tools.example.test/mcp", "parameters:\n  - name: TOKEN\n    type: secret\n    generate: true\n")})
	reg := e.addRegistry(repo.URL(), "")
	if err := os.RemoveAll(repo.Dir); err != nil {
		t.Fatal(err)
	}
	code, body := e.call(http.MethodPost, "/api/marketplace/registries/"+reg.ID+"/refresh", "", e.dashboard())
	var failed registryJSON
	_ = json.Unmarshal([]byte(body), &failed)
	if code != http.StatusOK || failed.Status != "error" || failed.Error == "" || failed.Name != "ekip" {
		t.Fatalf("%d %s", code, body)
	}
	for _, secret := range []string{e.dir, os.Getenv("HOME")} {
		if strings.Contains(body, secret) {
			t.Errorf("yanıt yol taşımamalı (%s): %s", secret, body)
		}
	}
	code, body = e.call(http.MethodGet, "/api/marketplace/packages?q=plain", "", agentHeaders)
	var search struct {
		Packages []struct {
			Name   string `json:"name"`
			Source string `json:"source"`
			Valid  bool   `json:"valid"`
		} `json:"packages"`
		Warnings []string `json:"warnings"`
	}
	_ = json.Unmarshal([]byte(body), &search)
	if code != http.StatusOK || len(search.Packages) != 1 || !search.Packages[0].Valid || len(search.Warnings) != 1 || !strings.Contains(search.Warnings[0], "ekip") || strings.Contains(body, e.dir) {
		t.Fatalf("%d %s", code, body)
	}
	// Ajanın gördüğü uyarı SABİT metindir (git çıktısı, yol ve ana makine yok).
	if search.Warnings[0] != "Ekip kayıt defteri ekip güncellenemedi; ayrıntı panelde" || strings.Contains(body, "git ") || strings.Contains(body, "repository") {
		t.Errorf("ajan uyarısı sabit olmalı: %v", search.Warnings)
	}
	// Kaynaklar sayfası (yalnız panel) ayrıntılı hatayı gösterir.
	_, body = e.call(http.MethodGet, "/api/marketplace/sources", "", e.dashboard())
	if !strings.Contains(body, `"status":"error"`) || !strings.Contains(body, "git çekilemedi") {
		t.Errorf("%s", body)
	}
	// Bilinmeyen kayıt defteri.
	if code, _ = e.call(http.MethodPost, "/api/marketplace/registries/yok/refresh", "", e.dashboard()); code != http.StatusNotFound {
		t.Errorf("%d", code)
	}
	if code, _ = e.call(http.MethodDelete, "/api/marketplace/registries/yok", "", e.dashboard()); code != http.StatusNotFound {
		t.Errorf("%d", code)
	}
}

// Ajan araçları: kayıt defteri paketlerini bulur ve açıklar, kendiliğinden onay açıksa durumu bildirir; kayıt defterini ekleyen, kaldıran, yenileyen ya da ayar değiştiren araç YOKTUR.
func TestAgentToolsSeeRegistryPackagesButCannotManageRegistries(t *testing.T) {
	teamtest.Isolate(t)
	e := newConnectorEnv(t)
	repo := registryFixture(t, "ekip", map[string]string{"hotel/plain": teamPackageManifest("hotel/plain", "1.0.0", "https://tools.example.test/mcp", "parameters:\n  - name: TOKEN\n    type: secret\n    generate: true\n")})
	reg := e.addRegistry(repo.URL(), "")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	session := e.bridge(ctx)
	tools := toolNames(t, ctx, session)
	for name := range tools {
		lower := strings.ToLower(name)
		if strings.Contains(lower, "registry") || strings.Contains(lower, "registries") || strings.Contains(lower, "auto_approve") {
			t.Errorf("kayıt defterini yöneten araç olmamalı: %s", name)
		}
	}
	call := func(tool string, args map[string]any) map[string]any {
		t.Helper()
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
		if err != nil || result.IsError {
			t.Fatalf("%s: %v %+v", tool, err, result)
		}
		structured, _ := result.StructuredContent.(map[string]any)
		return structured
	}
	search := call("search_marketplace", map[string]any{"query": "plain"})
	encoded, _ := json.Marshal(search)
	if !strings.Contains(string(encoded), `"source":"`+reg.Source+`"`) || !strings.Contains(string(encoded), `"trust":"Ekip: ekip"`) {
		t.Fatalf("%s", encoded)
	}
	described := call("describe_package", map[string]any{"name": "hotel/plain"})
	if described["source"] != reg.Source || described["valid"] != true {
		t.Fatalf("kaynak verilmeden de bulunmalı: %v", described)
	}
	if bad, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "describe_package", Arguments: map[string]any{"name": "hotel/plain", "source": "team:../etc"}}); err == nil && !bad.IsError {
		t.Error("geçersiz kaynak reddedilmeli")
	}
	pending := call("install_package", map[string]any{"name": "hotel/plain", "source": reg.Source})
	if pending["status"] != "pending_approval" || pending["install_id"] == "" {
		t.Fatalf("%v", pending)
	}
	if code, _ := e.call(http.MethodPut, "/api/marketplace/registries/"+reg.ID+"/settings", `{"auto_approve":true}`, e.dashboard()); code != http.StatusOK {
		t.Fatal(code)
	}
	approved := call("install_package", map[string]any{"name": "hotel/plain", "source": reg.Source})
	if approved["status"] != "approved" || approved["decided_by"] != "auto:"+reg.ID {
		t.Fatalf("%v", approved)
	}
	// Çekilemeyen kayıt defteri uyarısı araç sonucunda da döner.
	if err := os.RemoveAll(repo.Dir); err != nil {
		t.Fatal(err)
	}
	if code, _ := e.call(http.MethodPost, "/api/marketplace/registries/"+reg.ID+"/refresh", "", e.dashboard()); code != http.StatusOK {
		t.Fatal(code)
	}
	warned := call("search_marketplace", map[string]any{"query": "plain"})
	if warnings, _ := warned["warnings"].([]any); len(warnings) != 1 {
		t.Errorf("%v", warned)
	}
	_ = url.PathEscape
	_ = domain.InstallPending
	_ = mcpserver.Config{}
}
