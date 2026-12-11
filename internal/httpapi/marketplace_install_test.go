package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/dockerapi"
	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/events"
	"github.com/agentshell/agentshell/internal/marketplace"
	runtimepkg "github.com/agentshell/agentshell/internal/runtime"
	"github.com/agentshell/agentshell/internal/store"
)

func installServer(t *testing.T) *httptest.Server {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	m := runtimepkg.NewManager(st, events.New(), runtimepkg.Config{DataDir: dir, StopGrace: 100 * time.Millisecond, PollInterval: time.Hour})
	reg := marketplace.NewRegistry(marketplace.Config{CacheDir: filepath.Join(dir, "marketplace"), LocalDir: t.TempDir()})
	srv := httptest.NewServer(New(m, nil, WithMarketplace(reg), WithMarketplaceInstalls(reg, filepath.Join(dir, "marketplace", "instances"), "1.0.0")))
	t.Cleanup(func() { srv.Close(); m.Close(); st.Close() })
	return srv
}

func sendReq(t *testing.T, method, url, body string, headers map[string]string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var sb strings.Builder
	buf := make([]byte, 4096)
	for {
		n, readErr := resp.Body.Read(buf)
		sb.Write(buf[:n])
		if readErr != nil {
			break
		}
	}
	return resp.StatusCode, sb.String()
}

func TestInstallRequestsAreOpenToAgentsButNeverAcceptSecrets(t *testing.T) {
	srv := installServer(t)
	agent := map[string]string{"X-AgentShell-MCP-Client": "Claude Code"}
	status, body := sendReq(t, http.MethodPost, srv.URL+"/api/marketplace/installs", `{"name":"agentshell/redis","params":{"REDIS_MAXMEMORY":"128mb"}}`, agent)
	var install struct {
		ID          string `json:"id"`
		Status      string `json:"status"`
		RequestedBy string `json:"requested_by"`
		Digest      string `json:"digest"`
	}
	_ = json.Unmarshal([]byte(body), &install)
	if status != http.StatusCreated || install.Status != "pending" || install.RequestedBy != "ajan:Claude Code" || !strings.HasPrefix(install.Digest, "sha256:") {
		t.Fatalf("%d %s", status, body)
	}
	// requested_by sunucuda çıkarılır: panel korumasından geçen "panel", başlıksız curl "ajan"; gövdeden verilen alan reddedilir (bilinmeyen alan).
	for label, tc := range map[string]struct {
		headers map[string]string
		want    string
	}{"panel": {map[string]string{"Origin": srv.URL}, "panel"}, "çıplak": {nil, "ajan"}} {
		status, body = sendReq(t, http.MethodPost, srv.URL+"/api/marketplace/installs", `{"name":"agentshell/redis"}`, tc.headers)
		var got struct {
			RequestedBy string `json:"requested_by"`
		}
		_ = json.Unmarshal([]byte(body), &got)
		if status != http.StatusCreated || got.RequestedBy != tc.want {
			t.Errorf("%s: %d %s", label, status, body)
		}
	}
	if status, _ = sendReq(t, http.MethodPost, srv.URL+"/api/marketplace/installs", `{"name":"agentshell/redis","requested_by":"panel"}`, agent); status != http.StatusBadRequest {
		t.Errorf("requested_by alanı kabul edilmemeli: %d", status)
	}
	// Gövdede secrets alanı yok: bilinmeyen alan olarak reddedilir; gizli parametre adı params içinde de reddedilir.
	if status, body = sendReq(t, http.MethodPost, srv.URL+"/api/marketplace/installs", `{"name":"agentshell/postgres","secrets":{"DB_PASSWORD":"hunter2hunter2"}}`, agent); status != http.StatusBadRequest || strings.Contains(body, "hunter2") {
		t.Errorf("secrets alanı: %d %s", status, body)
	}
	if status, body = sendReq(t, http.MethodPost, srv.URL+"/api/marketplace/installs", `{"name":"agentshell/postgres","params":{"DB_PASSWORD":"hunter2hunter2"}}`, agent); status != http.StatusBadRequest || strings.Contains(body, "hunter2") || !strings.Contains(body, "yalnız panelde girilir") {
		t.Errorf("gizli parametre: %d %s", status, body)
	}
	if status, _ = sendReq(t, http.MethodPost, srv.URL+"/api/marketplace/installs", `{"name":"agentshell/yok"}`, agent); status != http.StatusNotFound {
		t.Errorf("olmayan paket: %d", status)
	}
	// Listeleme ve okuma ajanlara açık.
	status, body = sendReq(t, http.MethodGet, srv.URL+"/api/marketplace/installs?status=pending", "", agent)
	if status != http.StatusOK || !strings.Contains(body, install.ID) {
		t.Errorf("liste: %d %s", status, body)
	}
	if status, _ = sendReq(t, http.MethodGet, srv.URL+"/api/marketplace/installs/"+install.ID, "", agent); status != http.StatusOK {
		t.Errorf("tek: %d", status)
	}
	if status, body = sendReq(t, http.MethodGet, srv.URL+"/api/marketplace/instances", "", agent); status != http.StatusOK || !strings.Contains(body, `"instances":[]`) {
		t.Errorf("örnekler: %d %s", status, body)
	}
}

func TestInstallDecisionsAndInstanceChangesAreDashboardOnly(t *testing.T) {
	srv := installServer(t)
	_, body := sendReq(t, http.MethodPost, srv.URL+"/api/marketplace/installs", `{"name":"agentshell/redis"}`, nil)
	var install struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal([]byte(body), &install)
	dashboard := map[string]string{"Origin": srv.URL}
	agentWithOrigin := map[string]string{"Origin": srv.URL, "X-AgentShell-MCP-Client": "Claude Code"}
	for _, tc := range []struct{ method, path, body string }{
		{http.MethodPost, "/installs/" + install.ID + "/approve", `{}`},
		{http.MethodPost, "/installs/" + install.ID + "/reject", `{}`},
		{http.MethodDelete, "/instances/yok", ""},
		{http.MethodPost, "/instances/yok/reveal", ""},
		{http.MethodPut, "/instances/yok/parameters", `{}`},
	} {
		url := srv.URL + "/api/marketplace" + tc.path
		for name, headers := range map[string]map[string]string{"başlıksız": nil, "yalnız mcp başlığı": {"X-AgentShell-MCP-Client": "Cursor"}, "mcp + origin": agentWithOrigin, "yabancı origin": {"Origin": "http://evil.example"}} {
			if status, _ := sendReq(t, tc.method, url, tc.body, headers); status != http.StatusForbidden {
				t.Errorf("%s %s (%s): %d, beklenen 403", tc.method, tc.path, name, status)
			}
		}
	}
	// Panelden gelen reddetme çalışır; kurulan bir şey yoktu. Olmayan örneğe işlem 404.
	if status, body := sendReq(t, http.MethodPost, srv.URL+"/api/marketplace/installs/"+install.ID+"/reject", `{"reason":"gerek yok"}`, dashboard); status != http.StatusOK || !strings.Contains(body, `"rejected"`) {
		t.Errorf("reddet: %d %s", status, body)
	}
	if status, _ := sendReq(t, http.MethodPost, srv.URL+"/api/marketplace/installs/"+install.ID+"/approve", `{}`, dashboard); status != http.StatusConflict {
		t.Errorf("reddedilen onaylanamaz: %d", status)
	}
	for _, tc := range []struct{ method, path, body string }{
		{http.MethodDelete, "/instances/yok", ""}, {http.MethodPost, "/instances/yok/reveal", ""}, {http.MethodPut, "/instances/yok/parameters", `{}`}, {http.MethodPost, "/installs/yok/approve", `{}`},
	} {
		if status, _ := sendReq(t, tc.method, srv.URL+"/api/marketplace"+tc.path, tc.body, dashboard); status != http.StatusNotFound {
			t.Errorf("%s %s: %d, beklenen 404", tc.method, tc.path, status)
		}
	}
}

func TestInstallEndpointsAre503WithoutAService(t *testing.T) {
	srv, _ := marketServer(t)
	for _, path := range []string{"/installs", "/instances"} {
		if status, _ := getWith(t, srv.URL+"/api/marketplace"+path, nil); status != http.StatusServiceUnavailable {
			t.Errorf("%s: %d", path, status)
		}
	}
}

func TestRunsAcceptPackageEnvWithoutEchoingTheValues(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	m := runtimepkg.NewManager(st, events.New(), runtimepkg.Config{DataDir: dir, StopGrace: 100 * time.Millisecond, PollInterval: time.Hour})
	reg := marketplace.NewRegistry(marketplace.Config{CacheDir: filepath.Join(dir, "marketplace"), LocalDir: t.TempDir()})
	srv := httptest.NewServer(New(m, nil, WithMarketplace(reg), WithMarketplaceInstalls(reg, filepath.Join(dir, "marketplace", "instances"), "1.0.0")))
	t.Cleanup(func() { srv.Close(); m.Close(); st.Close() })
	agent := map[string]string{"X-AgentShell-MCP-Client": "Claude Code"}
	// Bilinmeyen örnek: 404, süreç başlamaz.
	body := `{"command":"env","cwd":"` + dir + `","kind":"task","package_env":["yok"]}`
	if status, out := sendReq(t, http.MethodPost, srv.URL+"/api/runs", body, agent); status != http.StatusNotFound {
		t.Fatalf("bilinmeyen örnek: %d %s", status, out)
	}
	// Çözümleyici gerçek hizmetin yerine sahte bir örnek bilir.
	m.SetPackageEnvResolver(func(_ context.Context, ids []string) (map[string]string, error) {
		return map[string]string{"DATABASE_URL": "postgres://app:s3cr3tpw@127.0.0.1:5432/app"}, nil
	})
	status, out := sendReq(t, http.MethodPost, srv.URL+"/api/runs", `{"command":"env","cwd":"`+dir+`","kind":"task","package_env":["pk_1"]}`, agent)
	if status != http.StatusOK && status != http.StatusCreated {
		t.Fatalf("%d %s", status, out)
	}
	var run struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal([]byte(out), &run)
	if strings.Contains(out, "s3cr3tpw") || strings.Contains(out, "package_env") {
		t.Errorf("yanıt değeri taşımamalı: %s", out)
	}
	deadline := time.Now().Add(5 * time.Second)
	var logs string
	for time.Now().Before(deadline) {
		_, logs = sendReq(t, http.MethodGet, srv.URL+"/api/runs/"+run.ID+"/logs?stream=combined&tail=300", "", agent)
		if strings.Contains(logs, "DATABASE_URL=") {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !strings.Contains(logs, "DATABASE_URL=postgres://app:s3cr3tpw@127.0.0.1:5432/app") {
		t.Fatalf("süreç ortamı görmeli: %s", logs)
	}
	if _, list := sendReq(t, http.MethodGet, srv.URL+"/api/runs", "", agent); strings.Contains(list, "s3cr3tpw") {
		t.Errorf("Run listesi değeri taşımamalı: %s", list)
	}
}

func TestRunsRejectOversizedPackageEnvLists(t *testing.T) {
	srv := installServer(t)
	ids := make([]string, 21)
	for i := range ids {
		ids[i] = "pk_x"
	}
	encoded, _ := json.Marshal(map[string]any{"command": "true", "cwd": t.TempDir(), "kind": "task", "package_env": ids})
	if status, body := sendReq(t, http.MethodPost, srv.URL+"/api/runs", string(encoded), nil); status != http.StatusBadRequest {
		t.Errorf("%d %s", status, body)
	}
	if status, _ := sendReq(t, http.MethodPost, srv.URL+"/api/runs", `{"command":"true","cwd":"/tmp","kind":"task","package_env":[" "]}`, nil); status != http.StatusBadRequest {
		t.Errorf("boş kimlik: %d", status)
	}
}

func TestLiveLauncherAlwaysGetsExplicitComposeFilesAndACleanEnvironment(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	m := runtimepkg.NewManager(st, events.New(), runtimepkg.Config{DataDir: dir, StopGrace: 100 * time.Millisecond, PollInterval: time.Hour})
	t.Cleanup(func() { m.Close(); st.Close() })
	instanceDir := t.TempDir()
	id, err := (livePlatform{s: &Server{manager: m, store: st, bus: m.Bus()}}).CreateLauncher(context.Background(), marketplace.LauncherSpec{
		Name: "Redis · ab12cd", Dir: instanceDir, ComposeFile: "compose.yaml", Project: "as-ab12cd", Service: "cache", Tags: []string{"marketplace"},
	})
	if err != nil {
		t.Fatal(err)
	}
	command, err := st.Command(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	// compose.override.yaml gibi dosyalar kendiliğinden yüklenmesin: dosya listesi her zaman açık ve tek.
	if command.Docker == nil || len(command.Docker.ComposeFiles) != 1 || command.Docker.ComposeFiles[0] != "compose.yaml" || !command.Docker.CleanEnv || command.Docker.ComposeProject != "as-ab12cd" {
		t.Fatalf("%+v", command.Docker)
	}
	if line := (dockerapi.Compose{Binary: "docker"}).UpCommand(command.Docker.ComposeFiles, nil, command.Docker.ComposeServices, false); !strings.Contains(line, "-f compose.yaml") {
		t.Errorf("up komutu -f ile dosyayı vermeli: %s", line)
	}
}

func TestInstanceStatusReasonIsScrubbedAtReadTime(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	m := runtimepkg.NewManager(st, events.New(), runtimepkg.Config{DataDir: dir, StopGrace: 100 * time.Millisecond, PollInterval: time.Hour})
	reg := marketplace.NewRegistry(marketplace.Config{CacheDir: filepath.Join(dir, "marketplace"), LocalDir: t.TempDir()})
	srv := httptest.NewServer(New(m, nil, WithMarketplace(reg), WithMarketplaceInstalls(reg, filepath.Join(dir, "marketplace", "instances"), "1.0.0")))
	t.Cleanup(func() { srv.Close(); m.Close(); st.Close() })
	home, _ := os.UserHomeDir()
	leaky := &domain.PackageInstance{ID: "pk_leak", ShortID: "abcdef", Name: "acme/x", Version: "1.0.0", Source: "local", Digest: "sha256:x", Status: domain.PackageNotReady,
		StatusReason: "dial unix " + filepath.Join(home, ".orbstack", "run", "docker.sock") + ": no such file; dir " + filepath.Join(dir, "marketplace", "instances", "abcdef")}
	if err = st.SavePackageInstance(context.Background(), leaky); err != nil {
		t.Fatal(err)
	}
	status, body := sendReq(t, http.MethodGet, srv.URL+"/api/marketplace/instances/pk_leak", "", map[string]string{"X-AgentShell-MCP-Client": "Claude Code"})
	var view struct {
		StatusReason string `json:"status_reason"`
	}
	_ = json.Unmarshal([]byte(body), &view)
	if status != http.StatusOK || strings.Contains(body, home) || strings.Contains(body, ".sock") || strings.Contains(body, dir) || !strings.Contains(view.StatusReason, "<docker soketi>") || !strings.Contains(view.StatusReason, "<kurulum klasörü>") {
		t.Fatalf("%d %s", status, body)
	}
	if _, list := sendReq(t, http.MethodGet, srv.URL+"/api/marketplace/instances", "", nil); strings.Contains(list, home) || strings.Contains(list, ".sock") {
		t.Errorf("liste de süzülmeli: %s", list)
	}
}
