package httpapi

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/dockerapi"
	"github.com/agentshell/agentshell/internal/events"
	"github.com/agentshell/agentshell/internal/marketplace"
	runtimepkg "github.com/agentshell/agentshell/internal/runtime"
	"github.com/agentshell/agentshell/internal/store"
)

// Gerçek Docker (OrbStack) üzerinde uçtan uca pazar yeri kurulumu. Varsayılan olarak ATLANIR; çalıştırmak için:
//
//	AGENTSHELL_E2E_DOCKER=1 go test ./internal/httpapi -run MarketplaceRealDocker -count=1 -timeout 20m -v
//
// Yalnız as-<kısa kimlik> compose projelerini kurar ve kaldırır. Başlangıç ve bitişte konteyner, birim ve ağ listesi karşılaştırılır; fark yoksa geride bir şey kalmamıştır.
// Bu testin çektiği (daha önce makinede olmayan) imajlar AGENTSHELL_E2E_KEEP_IMAGES=1 verilmedikçe test sonunda silinir.

func dockerCLI(t *testing.T, args ...string) string {
	t.Helper()
	home, _ := os.UserHomeDir()
	binary, err := dockerapi.FindBinary(exec.LookPath, home)
	if err != nil {
		t.Skip(err)
	}
	out, err := exec.Command(binary, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("docker %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func lines(text string) []string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	sort.Strings(out)
	return out
}

type dockerState struct{ containers, volumes, networks, images []string }

func snapshot(t *testing.T) dockerState {
	return dockerState{
		containers: lines(dockerCLI(t, "ps", "-a", "--format", "{{.Names}}")),
		volumes:    lines(dockerCLI(t, "volume", "ls", "-q")),
		networks:   lines(dockerCLI(t, "network", "ls", "--format", "{{.Name}}")),
		images:     lines(dockerCLI(t, "images", "--format", "{{.Repository}}:{{.Tag}}")),
	}
}

func diff(before, after []string) (added, removed []string) {
	seen := map[string]bool{}
	for _, v := range before {
		seen[v] = true
	}
	for _, v := range after {
		if !seen[v] {
			added = append(added, v)
		}
		delete(seen, v)
	}
	for v := range seen {
		removed = append(removed, v)
	}
	sort.Strings(removed)
	return
}

type e2e struct {
	t       *testing.T
	url     string
	dir     string
	headers map[string]string
}

func (e *e2e) call(method, path, body string, dashboard bool) (int, []byte) {
	req, _ := http.NewRequest(method, e.url+path, strings.NewReader(body))
	if dashboard {
		req.Header.Set("Origin", e.url)
	} else {
		req.Header.Set("X-AgentShell-MCP-Client", "e2e-agent")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, data
}

type e2eInstance struct {
	ID           string            `json:"id"`
	ShortID      string            `json:"short_id"`
	Status       string            `json:"status"`
	StatusReason string            `json:"status_reason"`
	Ports        map[string]int    `json:"ports"`
	Outputs      map[string]string `json:"outputs"`
	Connection   []struct {
		Name   string `json:"name"`
		Value  string `json:"value"`
		Secret bool   `json:"secret"`
	} `json:"connection"`
}

func (e *e2e) install(name, body string) e2eInstance {
	e.t.Helper()
	status, data := e.call(http.MethodPost, "/api/marketplace/installs", fmt.Sprintf(`{"name":%q%s}`, name, body), false)
	if status != http.StatusCreated {
		e.t.Fatalf("istek: %d %s", status, data)
	}
	var install struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(data, &install)
	started := time.Now()
	status, data = e.call(http.MethodPost, "/api/marketplace/installs/"+install.ID+"/approve", `{}`, true)
	if status != http.StatusAccepted {
		e.t.Fatalf("onay %s: %d %s", name, status, data)
	}
	var instance e2eInstance
	_ = json.Unmarshal(data, &instance)
	if instance.Status != "installing" || time.Since(started) > 5*time.Second {
		e.t.Fatalf("onay hemen installing dönmeli: %s (%s)", instance.Status, time.Since(started))
	}
	// Panel gibi yokla: imaj çekme, başlatma ve hazır olma arka planda sürer.
	for deadline := time.Now().Add(6 * time.Minute); instance.Status == "installing"; time.Sleep(500 * time.Millisecond) {
		if time.Now().After(deadline) {
			e.t.Fatalf("%s kurulumu bitmedi", name)
		}
		status, data = e.call(http.MethodGet, "/api/marketplace/instances/"+instance.ShortID, "", false)
		if status != http.StatusOK {
			e.t.Fatalf("durum: %d %s", status, data)
		}
		instance = e2eInstance{}
		_ = json.Unmarshal(data, &instance)
	}
	e.t.Logf("%s: %s (%s) %s, portlar %v, %s sürdü", name, instance.Status, instance.ShortID, instance.StatusReason, instance.Ports, time.Since(started).Round(time.Second))
	if instance.Status != "ready" {
		e.t.Fatalf("%s hazır olmalı: %s", name, instance.StatusReason)
	}
	return instance
}

func (e *e2e) uninstall(instance e2eInstance, volumes bool) []string {
	e.t.Helper()
	status, data := e.call(http.MethodDelete, fmt.Sprintf("/api/marketplace/instances/%s?remove_volumes=%v", instance.ShortID, volumes), "", true)
	if status != http.StatusOK {
		e.t.Fatalf("kaldır %s: %d %s", instance.ShortID, status, data)
	}
	e.t.Logf("kaldırıldı %s: %s", instance.ShortID, data)
	var result struct {
		KeptVolumes []string `json:"kept_volumes"`
	}
	_ = json.Unmarshal(data, &result)
	return result.KeptVolumes
}

func redisPing(t *testing.T, port int) bool {
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 3*time.Second)
	if err != nil {
		return false
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	_, _ = conn.Write([]byte("PING\r\n"))
	line, _ := bufio.NewReader(conn).ReadString('\n')
	return strings.HasPrefix(line, "+PONG")
}

func TestMarketplaceRealDockerInstallRedisMailpitPostgresAndUninstall(t *testing.T) {
	if os.Getenv("AGENTSHELL_E2E_DOCKER") != "1" {
		t.Skip("gerçek Docker testi: AGENTSHELL_E2E_DOCKER=1 ile çalıştır")
	}
	before := snapshot(t)
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "e2e.db"))
	if err != nil {
		t.Fatal(err)
	}
	manager := runtimepkg.NewManager(st, events.New(), runtimepkg.Config{DataDir: dir, StopGrace: 2 * time.Second, PollInterval: time.Hour})
	registry := marketplace.NewRegistry(marketplace.Config{CacheDir: filepath.Join(dir, "marketplace"), LocalDir: t.TempDir()})
	srv := httptest.NewServer(New(manager, nil, WithMarketplace(registry), WithMarketplaceInstalls(registry, filepath.Join(dir, "marketplace", "instances"), "0.2.1")))
	var installed []e2eInstance
	t.Cleanup(func() {
		// Hata ya da panik olsa da geride as-* kalmasın: kalan örnekleri hacimleriyle kaldır.
		for _, instance := range installed {
			e := &e2e{t: t, url: srv.URL}
			req, _ := http.NewRequest(http.MethodDelete, e.url+"/api/marketplace/instances/"+instance.ShortID+"?remove_volumes=true", nil)
			req.Header.Set("Origin", e.url)
			if resp, derr := http.DefaultClient.Do(req); derr == nil {
				resp.Body.Close()
			}
		}
		srv.Close()
		manager.Close()
		st.Close()
		after := snapshot(t)
		if added, removed := diff(before.containers, after.containers); len(added)+len(removed) > 0 {
			t.Errorf("konteyner farkı: eklenen %v silinen %v", added, removed)
		}
		if added, removed := diff(before.volumes, after.volumes); len(added)+len(removed) > 0 {
			t.Errorf("birim farkı: eklenen %v silinen %v", added, removed)
		}
		if added, removed := diff(before.networks, after.networks); len(added)+len(removed) > 0 {
			t.Errorf("ağ farkı: eklenen %v silinen %v", added, removed)
		}
		if added, _ := diff(before.images, after.images); len(added) > 0 {
			t.Logf("bu testin çektiği imajlar: %v", added)
			if os.Getenv("AGENTSHELL_E2E_KEEP_IMAGES") != "1" {
				for _, image := range added {
					if strings.HasPrefix(image, "redis:7.4.1") || strings.HasPrefix(image, "axllent/mailpit:v1.21.8") || strings.HasPrefix(image, "postgres:16.6") {
						dockerCLI(t, "rmi", image)
					}
				}
			}
		}
	})
	e := &e2e{t: t, url: srv.URL, dir: dir}

	// Kurulum sürerken kaldırma: arka plan iş iptal edilir, compose up durdurulur, her şey temizlenir (imaj çekme sürerken bile).
	status, data := e.call(http.MethodPost, "/api/marketplace/installs", `{"name":"agentshell/redis"}`, false)
	var early struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(data, &early)
	if status != http.StatusCreated {
		t.Fatalf("istek: %d %s", status, data)
	}
	if status, data = e.call(http.MethodPost, "/api/marketplace/installs/"+early.ID+"/approve", `{}`, true); status != http.StatusAccepted {
		t.Fatalf("onay: %d %s", status, data)
	}
	var earlyInstance e2eInstance
	_ = json.Unmarshal(data, &earlyInstance)
	installed = append(installed, earlyInstance)
	e.uninstall(earlyInstance, true)
	installed = nil
	if left := dockerCLI(t, "ps", "-a", "--filter", "label=com.docker.compose.project=as-"+earlyInstance.ShortID, "--format", "{{.Names}}"); left != "" {
		t.Fatalf("erken kaldırma konteyner bırakmamalı: %s", left)
	}

	// Redis: iki kurulum çakışmaz.
	redisA := e.install("agentshell/redis", "")
	installed = append(installed, redisA)
	redisB := e.install("agentshell/redis", `,"params":{"REDIS_MAXMEMORY":"64mb"}`)
	installed = append(installed, redisB)
	portA, portB := redisA.Ports["cache:6379"], redisB.Ports["cache:6379"]
	if portA == 0 || portB == 0 || portA == portB || redisA.ShortID == redisB.ShortID {
		t.Fatalf("iki kurulum çakışmamalı: %v %v", redisA, redisB)
	}
	if !redisPing(t, portA) || !redisPing(t, portB) {
		t.Fatal("iki redis de PONG vermeli")
	}
	if got := dockerCLI(t, "ps", "--filter", "label=com.docker.compose.project=as-"+redisA.ShortID, "--format", "{{.Names}}"); got == "" {
		t.Error("a projesinin konteyneri görünmeli")
	}
	if kept := e.uninstall(redisA, false); len(kept) != 0 {
		t.Errorf("redis veri tutmaz (tmpfs), kalan birim olmamalı: %v", kept)
	}
	if redisPing(t, portA) {
		t.Error("a kaldırıldıktan sonra yanıt vermemeli")
	}
	if !redisPing(t, portB) {
		t.Error("b kaldırma sonrası çalışmaya devam etmeli")
	}
	installed = installed[1:]

	// Mailpit: docker_health "/mailpit readyz" ile geçti; web arayüzü ve SMTP gerçekten açık.
	mail := e.install("agentshell/mailpit", "")
	installed = append(installed, mail)
	url := mail.Outputs["MAILPIT_URL"]
	resp, err := http.Get(url + "/readyz")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("mailpit readyz: %v %v", resp, err)
	}
	resp.Body.Close()
	conn, err := net.DialTimeout("tcp", "127.0.0.1:"+mail.Outputs["SMTP_PORT"], 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	banner, _ := bufio.NewReader(conn).ReadString('\n')
	conn.Close()
	if !strings.HasPrefix(banner, "220") {
		t.Errorf("SMTP karşılama: %q", banner)
	}

	// Postgres: parola üretilir, hiçbir yerde düz yazı değildir.
	pg := e.install("agentshell/postgres", `,"params":{"DB_NAME":"orders"}`)
	installed = append(installed, pg)
	if !strings.Contains(pg.Outputs["DATABASE_URL"], "•••") {
		t.Fatalf("maske: %v", pg.Outputs)
	}
	secretFlag := false
	for _, c := range pg.Connection {
		if c.Name == "DATABASE_URL" {
			secretFlag = c.Secret
		}
	}
	if !secretFlag {
		t.Error("DATABASE_URL secret: true olmalı")
	}
	status, data = e.call(http.MethodPost, "/api/marketplace/instances/"+pg.ShortID+"/reveal", "", false)
	if status != http.StatusForbidden {
		t.Errorf("ajan reveal edemez: %d", status)
	}
	status, data = e.call(http.MethodPost, "/api/marketplace/instances/"+pg.ShortID+"/reveal", "", true)
	password := ""
	if m := regexp.MustCompile(`postgres://app:([A-Za-z0-9]+)@127\.0\.0\.1:(\d+)/orders`).FindSubmatch(data); status == http.StatusOK && m != nil {
		password = string(m[1])
	}
	if len(password) != 24 {
		t.Fatalf("panel gerçek bağlantıyı göstermeli: %d %s", status, data)
	}
	envFile, _ := os.ReadFile(filepath.Join(dir, "marketplace", "instances", pg.ShortID, ".env"))
	if info, _ := os.Stat(filepath.Join(dir, "marketplace", "instances", pg.ShortID, ".env")); info == nil || info.Mode().Perm() != 0o600 || !bytes.Contains(envFile, []byte(password)) {
		t.Error(".env 0600 olmalı ve parolayı taşımalı")
	}
	// Parola: ajan yanıtlarında, veritabanında, çalıştırma günlüklerinde, compose çağrısı kayıtlarında YOK.
	for _, path := range []string{"/api/marketplace/instances", "/api/marketplace/instances/" + pg.ShortID, "/api/marketplace/installs"} {
		if _, body := e.call(http.MethodGet, path, "", false); bytes.Contains(body, []byte(password)) {
			t.Errorf("%s yanıtında parola var", path)
		}
	}
	leaks := 0
	_ = filepath.Walk(dir, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil || info.IsDir() || strings.Contains(path, "/instances/") {
			return nil
		}
		if data, readErr := os.ReadFile(path); readErr == nil && bytes.Contains(data, []byte(password)) {
			t.Errorf("parola dosyada: %s", path)
			leaks++
		}
		return nil
	})
	if cmds, _ := st.Commands(t.Context()); len(cmds) != 3 { // redis b, mailpit, postgres
		t.Errorf("launcher sayısı: %d", len(cmds))
	}

	// "Verileri de sil" onaylanmazsa postgres birimi kalır ve bildirilir; testte yalnız bu as-* birimini elle kaldırırız.
	kept := e.uninstall(pg, false)
	wantVolume := "as-" + pg.ShortID + "_pgdata"
	if len(kept) != 1 || kept[0] != wantVolume {
		t.Fatalf("kalan birim %s olarak bildirilmeli: %v", wantVolume, kept)
	}
	if got := dockerCLI(t, "volume", "ls", "-q", "--filter", "name="+wantVolume); got != wantVolume {
		t.Errorf("birim kalmış olmalı: %q", got)
	}
	dockerCLI(t, "volume", "rm", wantVolume)

	// Kalanları hacimleriyle kaldır: geride hiçbir şey kalmaz.
	for _, instance := range []e2eInstance{redisB, mail} {
		e.uninstall(instance, true)
	}
	installed = nil
	if cmds, _ := st.Commands(t.Context()); len(cmds) != 0 {
		t.Errorf("launcher kalmamalı: %d", len(cmds))
	}
	if stacks, _ := st.Stacks(t.Context()); len(stacks) != 0 {
		t.Errorf("yığın kalmamalı: %d", len(stacks))
	}
	if entries, _ := os.ReadDir(filepath.Join(dir, "marketplace", "instances")); len(entries) != 0 {
		t.Errorf("örnek klasörleri kalmamalı: %v", entries)
	}
	if status, _ = func() (int, []byte) { return e.call(http.MethodGet, "/api/marketplace/instances", "", false) }(); status != http.StatusOK {
		t.Errorf("örnek listesi: %d", status)
	}
	if projects := dockerCLI(t, "ps", "-a", "--filter", "name=as-", "--format", "{{.Names}}"); strings.Contains(projects, "as-") {
		t.Errorf("as-* konteyner kalmamalı: %s", projects)
	}
}
