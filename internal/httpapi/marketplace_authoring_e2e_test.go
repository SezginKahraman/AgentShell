package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/dockerapi"
	"github.com/agentshell/agentshell/internal/events"
	"github.com/agentshell/agentshell/internal/marketplace"
	runtimepkg "github.com/agentshell/agentshell/internal/runtime"
	"github.com/agentshell/agentshell/internal/store"
)

// Gerçek Docker üzerinde package_test uçtan uca (M4a). Varsayılan olarak ATLANIR; çalıştırmak için:
//
//	AGENTSHELL_E2E_DOCKER=1 go test ./internal/httpapi -run AuthoringRealDocker -count=1 -timeout 10m -v
//
// Hiçbir imaj ÇEKİLMEZ: makinede zaten var olan redis:latest kullanılır (yoksa test atlanır). Deneme as-test-<kısa kimlik> projesinde çalışır; gerçek bir örneğin (as-<kısa kimlik>) birimi
// önceden oluşturulur ve deneme sonunda dokunulmamış olmalıdır. Başlangıç ve bitişte konteyner, birim ve ağ listesi karşılaştırılır.

const e2eAuthoringImage = "redis:latest"

const e2eAuthoringManifest = `apiVersion: agentshell.dev/v1
kind: Package
name: acme/e2e-redis
version: 1.0.0
title: E2E redis
description: Yazim kiti gercek Docker denemesi
parameters:
  - name: CACHE_PORT
    type: int
    default: 6379
requires:
  docker: true
permissions:
  network: [127.0.0.1]
provides:
  - type: app
    id: cache
    compose: compose.yaml
    services: [cache]
    ready:
      - service: cache
        kind: docker_health
        timeout_seconds: 90
    stop_policy: stop
`

const e2eAuthoringCompose = `services:
  cache:
    image: redis:latest
    ports:
      - "127.0.0.1:${CACHE_PORT}:6379"
    volumes:
      - data:/data
    healthcheck:
      test: ["CMD", "redis-cli", "ping"]
      interval: 2s
      timeout: 3s
      retries: 30
      start_period: 1s
volumes:
  data:
`

func dockerOutput(args ...string) (string, error) {
	home, _ := os.UserHomeDir()
	binary, err := dockerapi.FindBinary(exec.LookPath, home)
	if err != nil {
		return "", err
	}
	out, err := exec.Command(binary, args...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// scopedDockerState yalnız bu testin projelerine (as-test-* ve önceden oluşturulan gerçek örnek projesi) etiketli konteyner, birim ve ağları listeler: makinedeki başka işler farkı bozmaz.
func scopedDockerState(t *testing.T, realProject string) []string {
	t.Helper()
	var out []string
	for _, kind := range [][]string{{"ps", "-a"}, {"volume", "ls"}, {"network", "ls"}} {
		args := append(append([]string{}, kind...), "--filter", "label=com.docker.compose.project", "--format", "{{.Name}}|{{.Label \"com.docker.compose.project\"}}")
		if kind[0] == "ps" {
			args[len(args)-1] = "{{.Names}}|{{.Label \"com.docker.compose.project\"}}"
		}
		listed := dockerCLI(t, args...)
		for _, line := range lines(listed) {
			name, project, _ := strings.Cut(line, "|")
			if strings.HasPrefix(project, "as-test-") || project == realProject {
				out = append(out, kind[0]+":"+name+"@"+project)
			}
		}
	}
	return out
}

func TestAuthoringRealDockerPackageTestRemapsPortsAndTouchesOnlyItsOwnProject(t *testing.T) {
	if os.Getenv("AGENTSHELL_E2E_DOCKER") != "1" {
		t.Skip("gerçek Docker testi: AGENTSHELL_E2E_DOCKER=1 ile çalıştır")
	}
	if _, err := dockerOutput("image", "inspect", e2eAuthoringImage); err != nil {
		t.Skipf("%s makinede yok (hiçbir imaj çekilmez): %v", e2eAuthoringImage, err)
	}
	const realProject, realVolume = "as-e2ea1b", "as-e2ea1b_data"
	// Önce önceki bir koşudan kalan gerçek-örnek birimi olmasın (kapsam bu testin projeleridir).
	_, _ = dockerOutput("volume", "rm", "-f", realVolume)
	before := scopedDockerState(t, realProject)
	imagesBefore := lines(dockerCLI(t, "images", "--format", "{{.Repository}}:{{.Tag}}"))
	// Gerçek bir örneğin birimi: as-<kısa kimlik> projesine ait, içinde veri var.
	dockerCLI(t, "volume", "create", "--label", "com.docker.compose.project="+realProject, "--label", "com.docker.compose.volume=data", realVolume)
	t.Cleanup(func() { _, _ = dockerOutput("volume", "rm", "-f", realVolume) })
	dockerCLI(t, "run", "--rm", "-v", realVolume+":/d", e2eAuthoringImage, "sh", "-c", "echo gercek-veri > /d/isaret")

	dir := t.TempDir()
	local := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "e2e.db"))
	if err != nil {
		t.Fatal(err)
	}
	manager := runtimepkg.NewManager(st, events.New(), runtimepkg.Config{DataDir: dir, StopGrace: 2 * time.Second, PollInterval: time.Hour})
	registry := marketplace.NewRegistry(marketplace.Config{CacheDir: filepath.Join(dir, "marketplace"), LocalDir: local})
	srv := httptest.NewServer(New(manager, nil, WithMarketplace(registry), WithMarketplaceInstalls(registry, filepath.Join(dir, "marketplace", "instances"), "0.2.1")))
	t.Cleanup(func() {
		srv.Close()
		manager.Close()
		st.Close()
		_, _ = dockerOutput("volume", "rm", "-f", realVolume)
		after := scopedDockerState(t, realProject)
		if added, removed := diff(before, after); len(added)+len(removed) > 0 {
			t.Errorf("bu testin projelerindeki nesne farkı: eklenen %v silinen %v", added, removed)
		}
		imagesAfter := lines(dockerCLI(t, "images", "--format", "{{.Repository}}:{{.Tag}}"))
		if added, _ := diff(imagesBefore, imagesAfter); len(added) > 0 {
			for _, image := range added {
				if strings.HasPrefix(image, "redis:") {
					t.Errorf("imaj çekilmemeliydi: %v", added)
				}
			}
		}
	})
	if err = os.MkdirAll(filepath.Join(local, "acme-e2e-redis"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{"agentshell-package.yaml": e2eAuthoringManifest, "compose.yaml": e2eAuthoringCompose} {
		if err = os.WriteFile(filepath.Join(local, "acme-e2e-redis", name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	e := &e2e{t: t, url: srv.URL, dir: dir}
	call := func(method, path, body string, dashboard bool) map[string]any {
		status, data := e.call(method, path, body, dashboard)
		var out map[string]any
		_ = json.Unmarshal(data, &out)
		if status != http.StatusOK {
			t.Fatalf("%s %s: %d %s", method, path, status, data)
		}
		return out
	}
	pending := call(http.MethodPost, "/api/marketplace/authoring/test", `{"path":"acme/e2e-redis"}`, false)
	if pending["status"] != "pending_approval" {
		t.Fatalf("%v", pending)
	}
	if left := dockerCLI(t, "ps", "-a", "--filter", "label=com.docker.compose.project", "--format", "{{.Label \"com.docker.compose.project\"}}"); strings.Contains(left, "as-test-") {
		t.Fatalf("onay yokken hiçbir şey başlamamalı: %s", left)
	}
	call(http.MethodPost, "/api/marketplace/authoring/approvals/"+fmt.Sprint(pending["approval_id"])+"/approve", `{}`, true)
	started := call(http.MethodPost, "/api/marketplace/authoring/test", `{"path":"acme/e2e-redis"}`, false)
	testID, _ := started["test_id"].(string)
	if started["status"] != "running" || testID == "" {
		t.Fatalf("%v", started)
	}

	// Deneme sürerken: as-test-<kısa kimlik> projesi, yeniden eşlenmiş port yanıt veriyor, birim kendi projesine ait.
	projectPattern := regexp.MustCompile(`^as-test-[0-9a-f]{6}$`)
	var testProject string
	var port int
	var volumesDuring []string
	deadline := time.Now().Add(120 * time.Second)
	for time.Now().Before(deadline) {
		out, _ := dockerOutput("ps", "--filter", "label=com.docker.compose.project", "--format", "{{.Label \"com.docker.compose.project\"}}|{{.ID}}")
		for _, line := range lines(out) {
			project, id, _ := strings.Cut(line, "|")
			if !strings.HasPrefix(project, "as-test-") {
				continue
			}
			testProject = project
			if mapped, portErr := dockerOutput("port", id, "6379/tcp"); portErr == nil {
				if _, after, ok := strings.Cut(strings.Split(mapped, "\n")[0], "127.0.0.1:"); ok {
					port, _ = strconv.Atoi(after)
				}
			}
		}
		if testProject != "" && port != 0 && redisPing(t, port) {
			volumes, _ := dockerOutput("volume", "ls", "-q", "--filter", "label=com.docker.compose.project="+testProject)
			volumesDuring = lines(volumes)
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !projectPattern.MatchString(testProject) {
		t.Fatalf("deneme projesi as-test-<kısa kimlik> olmalı: %q", testProject)
	}
	if port == 0 || port == 6379 {
		t.Errorf("yayınlanan port 6379'dan farklı boş bir yerel porta eşlenmeli: %d", port)
	}
	if !redisPing(t, port) && port != 0 {
		// Deneme bu arada bitmiş olabilir; ping yalnız sürerken anlamlıdır (yukarıdaki döngü yanıtı zaten gördü).
		t.Logf("port %d deneme bittiği için artık yanıt vermiyor", port)
	}
	if len(volumesDuring) != 1 || volumesDuring[0] != testProject+"_data" {
		t.Errorf("deneme birimi yalnız kendi projesinin olmalı: %v", volumesDuring)
	}

	status, data := e.call(http.MethodGet, "/api/marketplace/authoring/tests/"+testID+"?wait=100", "", false)
	var result map[string]any
	_ = json.Unmarshal(data, &result)
	if status != http.StatusOK || result["status"] != "passed" || result["project"] != testProject {
		t.Fatalf("%d %s", status, data)
	}
	t.Logf("deneme sonucu: %s (proje %s, port %d)", result["status"], testProject, port)

	// Bitince: deneme projesinin konteyneri ve BİRİMLERİ (down -v) gitti; gerçek örneğin birimi ve verisi yerinde.
	if left := dockerCLI(t, "ps", "-a", "--filter", "label=com.docker.compose.project="+testProject, "--format", "{{.Names}}"); left != "" {
		t.Errorf("deneme konteyneri kalmamalı: %s", left)
	}
	if left := dockerCLI(t, "volume", "ls", "-q", "--filter", "label=com.docker.compose.project="+testProject); left != "" {
		t.Errorf("deneme birimi (down -v) silinmeli: %s", left)
	}
	if got := dockerCLI(t, "volume", "ls", "-q", "--filter", "name="+realVolume); strings.TrimSpace(got) != realVolume {
		t.Fatalf("gerçek örneğin birimi yerinde olmalı: %q", got)
	}
	if data := dockerCLI(t, "run", "--rm", "-v", realVolume+":/d", e2eAuthoringImage, "cat", "/d/isaret"); data != "gercek-veri" {
		t.Errorf("gerçek örneğin verisi dokunulmamış olmalı: %q", data)
	}
	if instances, _ := st.PackageInstances(t.Context()); len(instances) != 0 {
		t.Errorf("deneme örneği kalmamalı: %+v", instances)
	}
}
