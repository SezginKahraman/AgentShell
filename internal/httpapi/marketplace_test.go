package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/events"
	"github.com/agentshell/agentshell/internal/marketplace"
	runtimepkg "github.com/agentshell/agentshell/internal/runtime"
	"github.com/agentshell/agentshell/internal/store"
)

func TestMarketplaceSchemaEndpoint(t *testing.T) {
	srv, _ := testServer(t)
	status, body := getWith(t, srv.URL+"/api/marketplace/schema", nil)
	if status != http.StatusOK {
		t.Fatalf("%d %s", status, body)
	}
	var schema map[string]any
	if err := json.Unmarshal([]byte(body), &schema); err != nil {
		t.Fatal(err)
	}
	if schema["$id"] != "agentshell-package-v1" {
		t.Fatalf("şema: %v", schema["$id"])
	}
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/marketplace/schema", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if got := resp.Header.Get("Content-Type"); got != "application/schema+json" {
		t.Errorf("içerik türü: %s", got)
	}
	// Ajanlara açık okuma ucu: MCP köprü başlığı da çalışır; yanlış yöntem 405, bilinmeyen yol 404.
	if status, _ = getWith(t, srv.URL+"/api/marketplace/schema", map[string]string{"X-AgentShell-MCP-Client": "Claude Code"}); status != http.StatusOK {
		t.Errorf("mcp başlığı: %d", status)
	}
	post, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/marketplace/schema", strings.NewReader("{}"))
	if resp, err = http.DefaultClient.Do(post); err != nil || resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("POST: %v %v", resp, err)
	}
	if status, _ = getWith(t, srv.URL+"/api/marketplace/yok", nil); status != http.StatusNotFound {
		t.Errorf("bilinmeyen: %d", status)
	}
}

func marketServer(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	m := runtimepkg.NewManager(st, events.New(), runtimepkg.Config{DataDir: dir, StopGrace: 100 * time.Millisecond, PollInterval: time.Hour})
	local := t.TempDir()
	reg := marketplace.NewRegistry(marketplace.Config{CacheDir: filepath.Join(dir, "marketplace"), LocalDir: local})
	srv := httptest.NewServer(New(m, nil, WithMarketplace(reg)))
	t.Cleanup(func() { srv.Close(); m.Close(); st.Close() })
	return srv, local
}

type packagesResponse struct {
	Packages []struct {
		Source       string `json:"source"`
		SourceLabel  string `json:"source_label"`
		Name         string `json:"name"`
		Verified     bool   `json:"verified"`
		Valid        bool   `json:"valid"`
		Installable  bool   `json:"installable"`
		Digest       string `json:"digest"`
		Dir          string `json:"Dir"`
		Capabilities []struct {
			Type string `json:"type"`
			Note string `json:"note"`
		} `json:"capabilities"`
	} `json:"packages"`
}

func TestMarketplaceSearchEndpoint(t *testing.T) {
	srv, local := marketServer(t)
	_ = os.MkdirAll(filepath.Join(local, "kirik"), 0o755)
	_ = os.WriteFile(filepath.Join(local, "kirik", "agentshell-package.yaml"), []byte("name: ["), 0o644)

	status, body := getWith(t, srv.URL+"/api/marketplace/packages", nil)
	var all packagesResponse
	_ = json.Unmarshal([]byte(body), &all)
	if status != http.StatusOK || len(all.Packages) != 6 {
		t.Fatalf("%d %s", status, body)
	}
	if first := all.Packages[0]; first.Source != "builtin" || first.SourceLabel != "Yerleşik" || !first.Verified || !first.Valid || !first.Installable || first.Digest == "" {
		t.Fatalf("ilk sonuç: %+v", first)
	}
	if strings.Contains(body, srv.URL) || strings.Contains(body, local) || strings.Contains(body, `"Dir"`) {
		t.Fatalf("sunucu yolları sızmamalı: %s", body)
	}
	last := all.Packages[len(all.Packages)-1]
	if last.Source != "local" || last.Valid || last.Installable || !strings.Contains(body, "YAML okunamadı") {
		t.Fatalf("geçersiz yerel paket listelenmeli: %+v", last)
	}
	var found packagesResponse
	_, body = getWith(t, srv.URL+"/api/marketplace/packages?q=postgres&type=app&source=builtin", nil)
	_ = json.Unmarshal([]byte(body), &found)
	if len(found.Packages) != 1 || found.Packages[0].Name != "agentshell/postgres" {
		t.Fatalf("arama: %s", body)
	}
	// Eşleşme yoksa boş liste (null değil); ajanlara da açık (MCP başlığı).
	_, body = getWith(t, srv.URL+"/api/marketplace/packages?q=yokboyle", map[string]string{"X-AgentShell-MCP-Client": "Claude Code"})
	if !strings.Contains(body, `"packages":[]`) {
		t.Fatalf("boş liste: %s", body)
	}
	for _, bad := range []string{"?type=bogus", "?source=docker"} {
		if status, _ := getWith(t, srv.URL+"/api/marketplace/packages"+bad, nil); status != http.StatusBadRequest {
			t.Errorf("%s: %d", bad, status)
		}
	}
}

func TestMarketplaceDescribeEndpoint(t *testing.T) {
	srv, local := marketServer(t)
	mcp := "apiVersion: agentshell.dev/v1\nkind: Package\nname: acme/conn\nversion: 1.2.0\ntitle: Bağlayıcı\npermissions:\n  exec: [npx]\nprovides:\n  - type: mcp\n    id: c\n    transport: stdio\n    command: npx\n"
	_ = os.MkdirAll(filepath.Join(local, "conn"), 0o755)
	_ = os.WriteFile(filepath.Join(local, "conn", "agentshell-package.yaml"), []byte(mcp), 0o644)

	status, body := getWith(t, srv.URL+"/api/marketplace/packages/builtin/agentshell/postgres", nil)
	var detail struct {
		Name     string `json:"name"`
		Source   string `json:"source"`
		Digest   string `json:"digest"`
		Valid    bool   `json:"valid"`
		Manifest struct {
			Parameters []struct {
				Name    string `json:"name"`
				Type    string `json:"type"`
				Default any    `json:"default"`
			} `json:"parameters"`
			Provides []map[string]any `json:"provides"`
		} `json:"manifest"`
	}
	_ = json.Unmarshal([]byte(body), &detail)
	if status != http.StatusOK || detail.Name != "agentshell/postgres" || detail.Source != "builtin" || !detail.Valid || !strings.HasPrefix(detail.Digest, "sha256:") || len(detail.Manifest.Provides) != 1 || detail.Manifest.Provides[0]["type"] != "app" {
		t.Fatalf("ayrıntı: %d %s", status, body)
	}
	secret := false
	for _, p := range detail.Manifest.Parameters {
		if p.Name == "DB_PASSWORD" && p.Type == "secret" && p.Default == nil {
			secret = true
		}
	}
	if !secret {
		t.Errorf("gizli parametre varsayılansız listelenmeli: %s", body)
	}
	// mcp (M2): kurulabilir; not yok.
	status, body = getWith(t, srv.URL+"/api/marketplace/packages/local/acme/conn?version=1.2.0", nil)
	if status != http.StatusOK || strings.Contains(body, "M2'de kurulabilir") || !strings.Contains(body, `"installable":true`) {
		t.Fatalf("mcp: %d %s", status, body)
	}
	for _, path := range []string{"/packages/builtin/yok/paket", "/packages/local/acme/conn?version=9.9.9", "/packages/builtin/acme/conn"} {
		if status, _ = getWith(t, srv.URL+"/api/marketplace"+path, nil); status != http.StatusNotFound {
			t.Errorf("%s: %d", path, status)
		}
	}
	if status, _ = getWith(t, srv.URL+"/api/marketplace/packages/builtin/agentshell", nil); status != http.StatusNotFound {
		t.Errorf("eksik ad: %d", status)
	}
	post, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/marketplace/packages", strings.NewReader("{}"))
	if resp, err := http.DefaultClient.Do(post); err != nil || resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("POST: %v %v", resp, err)
	}
}

func TestMarketplacePackageEndpointsAre503WithoutARegistryButSchemaStillWorks(t *testing.T) {
	srv, _ := testServer(t)
	if status, _ := getWith(t, srv.URL+"/api/marketplace/packages", nil); status != http.StatusServiceUnavailable {
		t.Errorf("arama: %d", status)
	}
	if status, _ := getWith(t, srv.URL+"/api/marketplace/packages/builtin/agentshell/redis", nil); status != http.StatusServiceUnavailable {
		t.Errorf("ayrıntı: %d", status)
	}
	if status, _ := getWith(t, srv.URL+"/api/marketplace/schema", nil); status != http.StatusOK {
		t.Errorf("şema: %d", status)
	}
}

func TestMarketplaceSearchWarnsWhenBuiltinsCannotBeLoadedAndRecovers(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	m := runtimepkg.NewManager(st, events.New(), runtimepkg.Config{DataDir: dir, StopGrace: 100 * time.Millisecond, PollInterval: time.Hour})
	blocker := filepath.Join(dir, "engel")
	if err = os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(blocker, "altinda") // bir dosyanın altında klasör açılamaz
	reg := marketplace.NewRegistry(marketplace.Config{CacheDir: cache, LocalDir: t.TempDir()})
	srv := httptest.NewServer(New(m, nil, WithMarketplace(reg)))
	t.Cleanup(func() { srv.Close(); m.Close(); st.Close() })
	_, body := getWith(t, srv.URL+"/api/marketplace/packages", nil)
	var resp struct {
		Packages []json.RawMessage `json:"packages"`
		Warnings []string          `json:"warnings"`
	}
	if err = json.Unmarshal([]byte(body), &resp); err != nil || len(resp.Packages) != 0 || len(resp.Warnings) != 1 || !strings.Contains(resp.Warnings[0], "Yerleşik paketler yüklenemedi") || strings.Contains(body, blocker) {
		t.Fatalf("uyarı bekleniyordu (yol sızmadan): %s", body)
	}
	// Engel kalkınca bir sonraki çağrı yerleşikleri getirir ve uyarı kaybolur (süreç ömrü boyunca yapışmaz).
	if err = os.Remove(blocker); err != nil {
		t.Fatal(err)
	}
	_, body = getWith(t, srv.URL+"/api/marketplace/packages", nil)
	resp.Packages, resp.Warnings = nil, nil
	if err = json.Unmarshal([]byte(body), &resp); err != nil || len(resp.Packages) != 5 || len(resp.Warnings) != 0 {
		t.Fatalf("toparlanma: %s", body)
	}
}
