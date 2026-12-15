package httpapi

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Kullanıcının Kaynaklar'dan eklediği yerel klasörler (I6): yalnız panel, arama kaynağı ve yazım araçlarının yol sınırı olur.

func (e *connectorEnv) localSources(method, body string, headers map[string]string) (int, map[string]any) {
	e.t.Helper()
	code, text := e.call(method, "/api/marketplace/sources/local", body, headers)
	var out map[string]any
	_ = json.Unmarshal([]byte(text), &out)
	if out == nil {
		out = map[string]any{"raw": text}
	}
	return code, out
}

func listOf(v any) []string {
	items, _ := v.([]any)
	out := make([]string, 0, len(items))
	for _, item := range items {
		out = append(out, item.(string))
	}
	return out
}

func TestLocalSourcesAreDashboardOnlyAndAddListRemoveWork(t *testing.T) {
	e := newConnectorEnv(t)
	agent := map[string]string{"X-AgentShell-MCP-Client": "Claude Code"}
	extra := t.TempDir()

	// Ajan hiçbirini çağıramaz.
	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodDelete} {
		if code, _ := e.localSources(method, `{"path":"`+extra+`"}`, agent); code != http.StatusForbidden {
			t.Errorf("%s ajana kapalı olmalı: %d", method, code)
		}
	}
	if added := e.st.MarketplaceLocalDirs(t.Context()); len(added) != 0 {
		t.Fatalf("ajan çağrısı bir şey eklememeli: %v", added)
	}

	code, out := e.localSources(http.MethodGet, "", e.dashboard())
	if code != http.StatusOK || len(listOf(out["added_roots"])) != 0 || len(listOf(out["roots"])) != 1 {
		t.Fatalf("başlangıçta yalnız varsayılan kök: %d %v", code, out)
	}
	if code, out = e.localSources(http.MethodPost, `{"path":"`+extra+`"}`, e.dashboard()); code != http.StatusOK || len(listOf(out["added_roots"])) != 1 || len(listOf(out["roots"])) != 2 {
		t.Fatalf("ekleme: %d %v", code, out)
	}
	// Kaynaklar sayfası eklenen klasörü ve varsayılanı ayrı gösterir.
	_, sources := e.call(http.MethodGet, "/api/marketplace/sources", "", e.dashboard())
	if !strings.Contains(sources, `"added_roots":["`+extra+`"]`) {
		t.Errorf("kaynaklar yanıtı eklenen klasörü taşımalı: %s", sources)
	}
	// Aynı klasör (ya da varsayılan kök) ikinci kez eklenmez.
	if code, _ = e.localSources(http.MethodPost, `{"path":"`+extra+`"}`, e.dashboard()); code != http.StatusConflict {
		t.Errorf("aynı klasör çakışma olmalı: %d", code)
	}
	if code, _ = e.localSources(http.MethodPost, `{"path":"`+e.local+`"}`, e.dashboard()); code != http.StatusConflict {
		t.Errorf("varsayılan kök zaten kaynak: %d", code)
	}
	// Kaldırma.
	if code, _ = e.localSources(http.MethodDelete, `{"path":"`+extra+`"}`, e.dashboard()); code != http.StatusOK {
		t.Fatalf("kaldırma: %d", code)
	}
	if added := e.st.MarketplaceLocalDirs(t.Context()); len(added) != 0 {
		t.Errorf("kaldırılmalı: %v", added)
	}
	if code, _ = e.localSources(http.MethodDelete, `{"path":"`+extra+`"}`, e.dashboard()); code != http.StatusNotFound {
		t.Errorf("olmayan kayıt 404: %d", code)
	}
	// Varsayılan kök kaldırılamaz.
	if code, _ = e.localSources(http.MethodDelete, `{"path":"`+e.local+`"}`, e.dashboard()); code != http.StatusNotFound {
		t.Errorf("varsayılan kök kaldırılamaz: %d", code)
	}
}

func TestLocalSourcesRefuseRootHomeRelativeAndMissingPaths(t *testing.T) {
	e := newConnectorEnv(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	file := filepath.Join(t.TempDir(), "dosya.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for label, path := range map[string]string{
		"kök dizin":          "/",
		"ev klasörü":         home,
		"ev klasörü (/ ile)": home + "/",
		"göreli yol":         "paketler",
		"boş yol":            "",
		"olmayan klasör":     filepath.Join(home, "yok"),
		"dosya":              file,
	} {
		code, out := e.localSources(http.MethodPost, `{"path":"`+path+`"}`, e.dashboard())
		if code != http.StatusBadRequest {
			t.Errorf("%s reddedilmeli: %d %v", label, code, out)
		}
	}
	if added := e.st.MarketplaceLocalDirs(t.Context()); len(added) != 0 {
		t.Errorf("reddedilenler eklenmemeli: %v", added)
	}
	// Evin alt klasörü kabul edilir.
	sub := filepath.Join(home, "paketler")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if code, out := e.localSources(http.MethodPost, `{"path":"`+sub+`"}`, e.dashboard()); code != http.StatusOK {
		t.Errorf("ev klasörünün alt klasörü kabul edilmeli: %d %v", code, out)
	}
}

func TestAnAddedLocalSourceJoinsSearchAndWidensTheAuthoringConfinement(t *testing.T) {
	e := newConnectorEnv(t)
	agent := map[string]string{"X-AgentShell-MCP-Client": "Claude Code"}
	extra := t.TempDir()
	dir := filepath.Join(extra, "acme-ekstra")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := "apiVersion: agentshell.dev/v1\nkind: Package\nname: acme/ekstra\nversion: 1.0.0\ntitle: Ekstra\ndescription: Ek kökteki paket\nprovides:\n  - type: catalog\n    id: demet\n    bundle: catalog.json\n"
	for name, content := range map[string]string{"agentshell-package.yaml": manifest, "catalog.json": "{}"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// Eklenmeden: yazım araçları o yolu reddeder ve paket aramada yok.
	if code, body := e.authoring("validate", `{"path":"`+dir+`"}`, agent); code != http.StatusForbidden || body["error"] != "Yol yerel paket klasörlerinin dışında" {
		t.Fatalf("eklenmemiş kök dışında sayılmalı: %d %v", code, body)
	}
	if _, found := e.call(http.MethodGet, "/api/marketplace/packages?query=ekstra", "", agent); strings.Contains(found, "acme/ekstra") {
		t.Fatalf("eklenmemiş klasördeki paket aramada olmamalı: %s", found)
	}
	if code, out := e.localSources(http.MethodPost, `{"path":"`+extra+`"}`, e.dashboard()); code != http.StatusOK {
		t.Fatalf("%d %v", code, out)
	}
	// Eklenince: yol sınırı o kökü kapsar (yazım araçları okur), paket aramada görünür.
	if code, body := e.authoring("validate", `{"path":"`+dir+`"}`, agent); code != http.StatusOK || body["valid"] != true {
		t.Errorf("eklenen kök kapsanmalı: %d %v", code, body)
	}
	if _, found := e.call(http.MethodGet, "/api/marketplace/packages?query=ekstra", "", agent); !strings.Contains(found, "acme/ekstra") {
		t.Errorf("eklenen klasördeki paket aramada görünmeli: %s", found)
	}
	// Kökün DIŞINDaki (kardeş) bir klasör hâlâ reddedilir; kaldırınca sınır geri daralır.
	if code, _ := e.authoring("validate", `{"path":"`+filepath.Dir(extra)+`"}`, agent); code != http.StatusForbidden {
		t.Errorf("üst klasör kapsanmamalı: %d", code)
	}
	if code, _ := e.localSources(http.MethodDelete, `{"path":"`+extra+`"}`, e.dashboard()); code != http.StatusOK {
		t.Fatalf("kaldırma: %d", code)
	}
	if code, _ := e.authoring("validate", `{"path":"`+dir+`"}`, agent); code != http.StatusForbidden {
		t.Errorf("kaldırılan kök yeniden dışarıda olmalı: %d", code)
	}
}

func TestLocalSourcesRefuseTheDataDirAndItsParentsAndChildren(t *testing.T) {
	e := newConnectorEnv(t)
	inside := filepath.Join(e.dir, "marketplace")
	if err := os.MkdirAll(inside, 0o755); err != nil {
		t.Fatal(err)
	}
	for label, path := range map[string]string{
		"veri klasörünün kendisi": e.dir,
		"veri klasörünün içi":     inside,
		"veri klasörünün üstü":    filepath.Dir(e.dir),
	} {
		if code, out := e.localSources(http.MethodPost, `{"path":"`+path+`"}`, e.dashboard()); code != http.StatusBadRequest || !strings.Contains(out["error"].(string), "veri klasörünü") {
			t.Errorf("%s reddedilmeli: %d %v", label, code, out)
		}
	}
	if added := e.st.MarketplaceLocalDirs(t.Context()); len(added) != 0 {
		t.Errorf("reddedilenler eklenmemeli: %v", added)
	}
}
