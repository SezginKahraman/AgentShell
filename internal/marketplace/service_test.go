package marketplace

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/store"
)

// fakePlatform Docker ve AgentShell kayıtlarının sahtesidir; çağrıları kaydeder.
type fakePlatform struct {
	mu        sync.Mutex
	dockerErr error
	launchers map[string]LauncherSpec
	stacks    map[string][]string
	// stackDescriptions CreateStack'e verilen açıklamalardır.
	stackDescriptions []string
	// onCreateLauncher yalnız testlerde, başlatıcı oluşturulurken (örnek kaydı yazılmış, işlem sürerken) araya girer.
	onCreateLauncher func()
	started          map[string]bool // proje -> başlatıldı
	calls            []string
	downs            []string // "proje|hacim"
	deleted          []string
	catalogReq       []CatalogRequest
	catalogOut       []CreatedObject
	next             int

	health      map[string]string // servis -> sağlık (varsayılan healthy)
	state       map[string]string // servis -> durum (varsayılan running)
	hostPorts   map[string]map[int]int
	logs        string
	startErr    func(spec LauncherSpec) error
	createErr   error
	volumes     []string
	downErr     error
	portCounter int
	// hold doluysa Containers, kanal kapanana ya da bağlam iptal edilene dek bekler (yavaş hazır olma).
	hold         chan struct{}
	containerErr error
	downFiles    [][]string
	// Bağlayıcılar (M2): kayıtlar, bağlantı sonuçları ve silinenler.
	connectors    map[string]domain.Connector
	connectResult ConnectResult
	// connectedRecs bağlanılırken bağlayıcı kayıtlarıdır (deneme örneği sonunda silinse de ortam değerleri okunabilsin).
	connectedRecs []domain.Connector
	// connectQueue doluysa bağlanma sonuçları sırayla bundan verilir (güncelleme testleri: yeni sürüm başarısız, geri yüklenen başarılı).
	connectQueue []ConnectResult
	// connectHold doluysa bağlanma, kanal kapanana ya da bağlam iptal edilene dek bekler (yarım kalan güncelleme testleri).
	connectHold chan struct{}
	// capabilityErr doluysa ConnectorCapability bu hatayı döner (geçici okuma hatası testleri).
	capabilityErr  error
	updatedIDs     []string
	createdConns   int
	connectedIDs   []string
	connectorShort map[string]string
	// connectorState bağlayıcının canlı durumu (boşsa bildirilmez).
	connectorState, connectorStateReason string
	// composeConfigErr doluysa ComposeConfig bu hatayı döner (yazım kiti testleri).
	composeConfigErr error
}

func newFakePlatform() *fakePlatform {
	return &fakePlatform{launchers: map[string]LauncherSpec{}, stacks: map[string][]string{}, started: map[string]bool{}, health: map[string]string{}, state: map[string]string{}, hostPorts: map[string]map[int]int{}}
}

func (f *fakePlatform) record(format string, args ...any) {
	f.calls = append(f.calls, fmt.Sprintf(format, args...))
}

func (f *fakePlatform) DockerAvailable(context.Context) error { return f.dockerErr }

func (f *fakePlatform) CreateLauncher(_ context.Context, spec LauncherSpec) (string, error) {
	if hook := f.onCreateLauncher; hook != nil {
		hook()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.createErr != nil {
		return "", f.createErr
	}
	f.next++
	id := fmt.Sprintf("cmd_%d", f.next)
	f.launchers[id] = spec
	f.record("create-launcher %s %s", id, spec.Project)
	return id, nil
}

func (f *fakePlatform) CreateStack(_ context.Context, name, description string, ids []string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stackDescriptions = append(f.stackDescriptions, description)
	f.next++
	id := fmt.Sprintf("stk_%d", f.next)
	f.stacks[id] = ids
	f.record("create-stack %s", id)
	return id, nil
}

func (f *fakePlatform) StartLauncher(_ context.Context, id string, recreate bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	spec := f.launchers[id]
	f.record("start %s recreate=%v", id, recreate)
	if f.startErr != nil {
		if err := f.startErr(spec); err != nil {
			return err
		}
	}
	f.started[spec.Project] = true
	return nil
}

func (f *fakePlatform) StopLauncher(context.Context, string) error { return nil }

func (f *fakePlatform) DeleteLauncher(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.launchers, id)
	f.deleted = append(f.deleted, id)
	return nil
}

func (f *fakePlatform) DeleteStack(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.stacks, id)
	f.deleted = append(f.deleted, id)
	return nil
}

func (f *fakePlatform) Containers(ctx context.Context, project string) ([]ContainerStatus, error) {
	f.mu.Lock()
	hold, containerErr := f.hold, f.containerErr
	f.mu.Unlock()
	if containerErr != nil {
		return nil, containerErr
	}
	if hold != nil {
		select {
		case <-hold:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.started[project] {
		return nil, nil
	}
	var out []ContainerStatus
	for _, spec := range f.launchers {
		if spec.Project != project {
			continue
		}
		key := project + "/" + spec.Service
		ports := f.hostPorts[key]
		if ports == nil {
			f.portCounter++
			ports = map[int]int{5432: 54000 + f.portCounter, 6379: 55000 + f.portCounter, 1025: 56000 + f.portCounter, 8025: 57000 + f.portCounter}
			f.hostPorts[key] = ports
		}
		status := ContainerStatus{Service: spec.Service, Name: project + "-" + spec.Service + "-1", State: "running", Health: "healthy", HostPorts: ports}
		if h := f.health[spec.Service]; h != "" {
			status.Health = h
			if h == "unhealthy" {
				status.HealthLog = "pg_isready: no response"
			}
		}
		if s := f.state[spec.Service]; s != "" {
			status.State = s
		}
		out = append(out, status)
	}
	return out, nil
}

func (f *fakePlatform) ServiceLogs(context.Context, string, string, int) (string, error) {
	return f.logs, nil
}

func (f *fakePlatform) ComposeDown(_ context.Context, dir string, files []string, project string, removeVolumes bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.downErr != nil {
		return f.downErr
	}
	f.downs = append(f.downs, fmt.Sprintf("%s|%v", project, removeVolumes))
	f.downFiles = append(f.downFiles, files)
	f.started[project] = false
	return nil
}

func (f *fakePlatform) Volumes(context.Context, string) ([]string, error) { return f.volumes, nil }

func (f *fakePlatform) ApplyCatalog(_ context.Context, req CatalogRequest) ([]CreatedObject, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.catalogReq = append(f.catalogReq, req)
	return f.catalogOut, nil
}

func (f *fakePlatform) DeleteCatalogObject(_ context.Context, kind, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleted = append(f.deleted, kind+":"+id)
	return nil
}

// fakeProbe ağ yoklamalarının sahtesidir.
type fakeProbe struct {
	tcpErr, httpErr error
	tcpCalls        []string
	httpCalls       []string
}

func (p *fakeProbe) TCP(_ context.Context, address string) error {
	p.tcpCalls = append(p.tcpCalls, address)
	return p.tcpErr
}

func (p *fakeProbe) HTTP(_ context.Context, url string) error {
	p.httpCalls = append(p.httpCalls, url)
	return p.httpErr
}

type harness struct {
	t         *testing.T
	svc       *Service
	repo      *store.Store
	platform  *fakePlatform
	probe     *fakeProbe
	registry  *Registry
	local     string
	instances string
	ctx       context.Context
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	repo, err := store.Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { repo.Close() })
	local := t.TempDir()
	registry := NewRegistry(Config{CacheDir: t.TempDir(), LocalDir: local})
	h := &harness{t: t, repo: repo, platform: newFakePlatform(), probe: &fakeProbe{}, registry: registry, local: local, instances: filepath.Join(t.TempDir(), "instances"), ctx: context.Background()}
	h.svc = NewService(ServiceConfig{Repo: repo, Platform: h.platform, Registry: registry, InstancesDir: h.instances, Probe: h.probe, PollInterval: 5 * time.Millisecond, Version: "1.0.0"})
	return h
}

// addPackage yerel kaynağa bir paket yazar.
func (h *harness) addPackage(folder string, files map[string]string) {
	h.t.Helper()
	writeLocalPackage(h.t, h.local, folder, files)
}

func (h *harness) request(name string, params map[string]string) domain.PackageInstall {
	h.t.Helper()
	install, err := h.svc.RequestInstall(h.ctx, InstallRequest{Name: name, Params: params, RequestedBy: "agent-1"})
	if err != nil {
		h.t.Fatal(err)
	}
	return install
}

// approve onaylar ve arka plan kurulumunun bitmesini bekler (installing dışında bir duruma geçene dek); son durumu döner. Onay çağrısının kendisi hemen installing döner.
func (h *harness) approve(id string, in ApproveInput) domain.PackageInstance {
	h.t.Helper()
	instance, err := h.svc.Approve(h.ctx, id, in)
	if err != nil {
		h.t.Fatalf("onay: %v", err)
	}
	if instance.Status != domain.PackageInstalling {
		h.t.Fatalf("onay hemen installing dönmeli: %+v", instance)
	}
	return h.waitDone(instance.ID)
}

// waitDone örneğin installing durumundan çıkmasını bekler.
func (h *harness) waitDone(id string) domain.PackageInstance {
	h.t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		instance, err := h.svc.Instance(h.ctx, id)
		if err != nil {
			h.t.Fatal(err)
		}
		if instance.Status != domain.PackageInstalling {
			return instance
		}
		if time.Now().After(deadline) {
			h.t.Fatalf("kurulum bitmedi: %+v", instance)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// envFile örneğin .env dosyasını okur.
func (h *harness) envFile(short string) map[string]string {
	h.t.Helper()
	data, err := os.ReadFile(filepath.Join(h.instances, short, ".env"))
	if err != nil {
		h.t.Fatal(err)
	}
	vars, err := ParseEnvFile(string(data))
	if err != nil {
		h.t.Fatal(err)
	}
	return vars
}

func (h *harness) noObjects() {
	h.t.Helper()
	if len(h.platform.calls) != 0 || len(h.platform.launchers) != 0 {
		h.t.Errorf("hiçbir nesne oluşturulmamalıydı: %v", h.platform.calls)
	}
	if entries, err := os.ReadDir(h.instances); err == nil && len(entries) != 0 {
		h.t.Errorf("örnek klasörü oluşmamalıydı: %v", entries)
	}
	instances, _ := h.repo.PackageInstances(h.ctx)
	if len(instances) != 0 {
		h.t.Errorf("örnek kaydı oluşmamalıydı: %v", instances)
	}
}

func TestRequestInstallCreatesNothingAndNeverAcceptsSecrets(t *testing.T) {
	h := newHarness(t)
	install := h.request("agentshell/postgres", map[string]string{"DB_NAME": "orders"})
	if install.Status != domain.InstallPending || install.RequestedBy != "agent-1" || install.Params["DB_NAME"] != "orders" || !strings.HasPrefix(install.Digest, "sha256:") {
		t.Fatalf("%+v", install)
	}
	h.noObjects()
	// Gizli parametre istekte reddedilir; ipucu panele yönlendirir.
	_, err := h.svc.RequestInstall(h.ctx, InstallRequest{Name: "agentshell/postgres", Params: map[string]string{"DB_PASSWORD": "hunter2hunter2"}})
	if !errors.Is(err, ErrSecretParameter) || !strings.Contains(err.Error(), "yalnız panelde girilir") || strings.Contains(err.Error(), "hunter2") {
		t.Errorf("gizli parametre: %v", err)
	}
	if _, err = h.svc.RequestInstall(h.ctx, InstallRequest{Name: "agentshell/postgres", Params: map[string]string{"NOPE": "x"}}); !errors.Is(err, ErrUnknownParameter) {
		t.Errorf("bilinmeyen parametre: %v", err)
	}
	if _, err = h.svc.RequestInstall(h.ctx, InstallRequest{Name: "agentshell/postgres", Params: map[string]string{"DB_NAME": "a\nb"}}); !errors.Is(err, ErrBadParameter) {
		t.Errorf("satır sonu: %v", err)
	}
	if _, err = h.svc.RequestInstall(h.ctx, InstallRequest{Name: "agentshell/yok"}); err == nil {
		t.Error("olmayan paket")
	}
	h.noObjects()
}

func TestRequestInstallRefusesInvalidAndNotInstallablePackages(t *testing.T) {
	h := newHarness(t)
	// Eksik compose dosyası: doğrulama yolu söyler, hiçbir şey oluşmaz.
	h.addPackage("broken", map[string]string{"agentshell-package.yaml": strings.Replace(validManifest, "acme/postgres", "acme/broken", 1)})
	_, err := h.svc.RequestInstall(h.ctx, InstallRequest{Name: "acme/broken"})
	var problems *ProblemsError
	if !errors.As(err, &problems) || !has(problems.Problems, "provides[0].compose", "dosya bulunamadı: compose.yaml") {
		t.Fatalf("eksik dosya: %v", err)
	}
	// Tanımsız parametre başvurusu.
	h.addPackage("noparam", map[string]string{"agentshell-package.yaml": strings.Replace(strings.Replace(validManifest, "acme/postgres", "acme/noparam", 1), "${DB_NAME}", "${NOPE}", 1), "compose.yaml": validCompose})
	if _, err = h.svc.RequestInstall(h.ctx, InstallRequest{Name: "acme/noparam"}); !errors.As(err, &problems) || !has(problems.Problems, "provides[0].connection.DATABASE_URL", "tanımlı değil") {
		t.Fatalf("eksik parametre: %v", err)
	}
	// mcp yeteneği (M2) kurulabilir: istek bekleyen kayıt açar, hiçbir nesne oluşturmaz.
	files := map[string]string{"agentshell-package.yaml": strings.Replace(mcpManifest, "  - name: JIRA_TOKEN\n    type: secret\n", "  - name: JIRA_TOKEN\n    type: secret\n  - name: TEST_ISSUE\n    type: string\n    default: HOT-1\n", 1)}
	h.addPackage("jira2", files)
	if _, err = h.svc.RequestInstall(h.ctx, InstallRequest{Name: "acme/jira"}); err != nil {
		t.Errorf("mcp: %v", err)
	}
	h.noObjects()
}

func TestApprovePostgresGeneratesTheSecretKeepsItOutOfEveryRecordAndMasksOutputs(t *testing.T) {
	h := newHarness(t)
	install := h.request("agentshell/postgres", nil)
	instance := h.approve(install.ID, ApproveInput{})
	if instance.Status != domain.PackageReady || instance.StatusReason != "" || len(instance.ShortID) != 6 {
		t.Fatalf("%+v", instance)
	}
	project := "as-" + instance.ShortID
	if len(h.platform.launchers) != 1 {
		t.Fatalf("launcher: %v", h.platform.launchers)
	}
	for _, spec := range h.platform.launchers {
		if spec.Project != project || spec.Service != "db" || spec.ComposeFile != "compose.yaml" || spec.Dir != filepath.Join(h.instances, instance.ShortID) {
			t.Errorf("%+v", spec)
		}
	}
	// .env: 0600, üretilen parola ve proje adı burada.
	info, err := os.Stat(filepath.Join(h.instances, instance.ShortID, ".env"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf(".env izni: %v %v", info, err)
	}
	vars := h.envFile(instance.ShortID)
	password := vars["DB_PASSWORD"]
	if len(password) != 24 || vars["COMPOSE_PROJECT_NAME"] != project || vars["DB_USER"] != "app" {
		t.Fatalf(".env: %v", vars)
	}
	// Parola hiçbir kayıtta, durum nedeninde, çıktıda ya da launcher kaydında yok.
	encoded, _ := json.Marshal(instance)
	rows, _ := h.repo.PackageInstance(h.ctx, instance.ID)
	stored, _ := json.Marshal(rows)
	installs, _ := h.repo.PackageInstalls(h.ctx, "")
	storedInstalls, _ := json.Marshal(installs)
	launchers, _ := json.Marshal(h.platform.launchers)
	for name, blob := range map[string][]byte{"örnek": encoded, "kayıt": stored, "istekler": storedInstalls, "launcher": launchers, "çağrılar": []byte(strings.Join(h.platform.calls, "\n"))} {
		if strings.Contains(string(blob), password) {
			t.Errorf("%s gizli değeri taşıyor: %s", name, blob)
		}
	}
	if instance.SecretNames[0] != "DB_PASSWORD" || instance.Params["DB_USER"] != "app" || instance.Params["DB_PASSWORD"] != "" {
		t.Errorf("parametre kayıtları: %+v", instance)
	}
	// Çıktılar maskeli ve gizli işaretli; portlar sahte Docker'dan.
	port := instance.Ports["db:5432"]
	if port == 0 {
		t.Fatalf("port: %v", instance.Ports)
	}
	want := fmt.Sprintf("postgres://app:•••@127.0.0.1:%d/app", port)
	if instance.Outputs["DATABASE_URL"] != want || instance.Outputs["PGPORT"] != fmt.Sprint(port) || instance.Outputs["PGHOST"] != "127.0.0.1" {
		t.Fatalf("çıktılar: %v", instance.Outputs)
	}
	secrets := map[string]bool{}
	for _, o := range Outputs(instance) {
		secrets[o.Name] = o.Secret
	}
	if !secrets["DATABASE_URL"] || secrets["PGPORT"] || secrets["PGHOST"] {
		t.Errorf("gizli işareti: %v", secrets)
	}
	// Panel için gerçek değer (göster / kopyala) ve package_env enjeksiyonu parolayı taşır.
	revealed, err := h.svc.RevealOutputs(h.ctx, instance.ShortID)
	if err != nil {
		t.Fatal(err)
	}
	if got := outputValue(revealed, "DATABASE_URL"); got != fmt.Sprintf("postgres://app:%s@127.0.0.1:%d/app", password, port) {
		t.Errorf("gerçek çıktı: %s", got)
	}
	env, err := h.svc.Env(h.ctx, []string{instance.ID})
	if err != nil || env["DATABASE_URL"] != outputValue(revealed, "DATABASE_URL") || env["PGPORT"] != fmt.Sprint(port) {
		t.Errorf("package_env: %v %v", env, err)
	}
	// İstek onaylandı olarak işaretli ve örneğe bağlı.
	done, _ := h.svc.Install(h.ctx, install.ID)
	if done.Status != domain.InstallApproved || done.InstanceID != instance.ID || done.DecidedAt == nil {
		t.Errorf("istek: %+v", done)
	}
	// İkinci onay reddedilir.
	if _, err = h.svc.Approve(h.ctx, install.ID, ApproveInput{}); !errors.Is(err, ErrNotPending) {
		t.Errorf("çift onay: %v", err)
	}
}

func outputValue(outputs []Output, name string) string {
	for _, o := range outputs {
		if o.Name == name {
			return o.Value
		}
	}
	return ""
}

func TestApproveAcceptsAUserSecretWithAwkwardCharacters(t *testing.T) {
	h := newHarness(t)
	h.addPackage("pg", validFiles())
	install := h.request("acme/postgres", nil)
	awkward := `a'b"c$d\e#f g`
	instance := h.approve(install.ID, ApproveInput{Secrets: map[string]string{"DB_PASSWORD": awkward}})
	if got := h.envFile(instance.ShortID)["DB_PASSWORD"]; got != awkward {
		t.Errorf(".env gidiş dönüş: %q", got)
	}
	if strings.Contains(instance.Outputs["DATABASE_URL"], "awkward") || !strings.Contains(instance.Outputs["DATABASE_URL"], "•••") {
		t.Errorf("maske: %v", instance.Outputs)
	}
	// Gizli zorunlu parametre verilmezse (üretim yok) onay eksik parametreyi söyler, istek bekler ve hiçbir şey oluşmaz.
	h2 := newHarness(t)
	h2.addPackage("pg", validFiles())
	pending := h2.request("acme/postgres", nil)
	_, err := h2.svc.Approve(h2.ctx, pending.ID, ApproveInput{})
	var missing *MissingParametersError
	if !errors.As(err, &missing) || missing.Names[0] != "DB_PASSWORD" {
		t.Fatalf("%v", err)
	}
	h2.noObjects()
	if again, _ := h2.svc.Install(h2.ctx, pending.ID); again.Status != domain.InstallPending {
		t.Errorf("eksik parametre isteği düşürmemeli: %+v", again)
	}
	// Onaydaki gizli olmayan parametre isteğin değerini ezer; tür denetimi onayda da çalışır.
	if _, err = h2.svc.Approve(h2.ctx, pending.ID, ApproveInput{Secrets: map[string]string{"DB_PASSWORD": "okokokok"}, Params: map[string]string{"DB_NAME": "x\ny"}}); !errors.Is(err, ErrBadParameter) {
		t.Errorf("tür denetimi: %v", err)
	}
}

func TestApproveRefusesAChangedPackage(t *testing.T) {
	h := newHarness(t)
	h.addPackage("pg", validFiles())
	install := h.request("acme/postgres", nil)
	// İstekten sonra paket değişir (ör. compose'a yeni bir ayar).
	compose := filepath.Join(h.local, "pg", "compose.yaml")
	if err := os.WriteFile(compose, []byte(validCompose+"# değişti\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := h.svc.Approve(h.ctx, install.ID, ApproveInput{Secrets: map[string]string{"DB_PASSWORD": "okokokok"}})
	if !errors.Is(err, ErrPackageChanged) || err.Error() != "paket değişti, yeniden incele" {
		t.Fatalf("%v", err)
	}
	h.noObjects()
	failed, _ := h.svc.Install(h.ctx, install.ID)
	if failed.Status != domain.InstallFailed || failed.Reason != "paket değişti, yeniden incele" {
		t.Errorf("%+v", failed)
	}
	// Aynı boyutta ve aynı değişiklik zamanında değişen içerik (önbellek kör noktası) da yakalanır: özet diskten okunur.
	h.addPackage("pg", validFiles())
	again := h.request("acme/postgres", nil)
	info, _ := os.Stat(compose)
	swapped := strings.Replace(validCompose, "16.6", "16.7", 1)
	if len(swapped) != len(validCompose) {
		t.Fatal("test varsayımı")
	}
	if err = os.WriteFile(compose, []byte(swapped), 0o644); err != nil {
		t.Fatal(err)
	}
	if err = os.Chtimes(compose, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if _, err = h.svc.Approve(h.ctx, again.ID, ApproveInput{Secrets: map[string]string{"DB_PASSWORD": "okokokok"}}); !errors.Is(err, ErrPackageChanged) {
		t.Errorf("önbellek kör noktası: %v", err)
	}
	h.noObjects()
}

func TestApproveChecksRequirementsBeforeCreatingAnything(t *testing.T) {
	h := newHarness(t)
	h.addPackage("pg", validFiles())
	install := h.request("acme/postgres", nil)
	h.platform.dockerErr = errors.New("soket yok")
	_, err := h.svc.Approve(h.ctx, install.ID, ApproveInput{Secrets: map[string]string{"DB_PASSWORD": "okokokok"}})
	var unmet *RequirementError
	if !errors.As(err, &unmet) || !strings.Contains(unmet.Unmet[0], "Docker kullanılamıyor") {
		t.Fatalf("%v", err)
	}
	h.noObjects()
	// AgentShell sürümü, ikili ve bağımlı paket.
	manifest := strings.Replace(validManifest, "  agentshell: \">=0.3.0\"\n  docker: true", "  agentshell: \">=9.0.0\"\n  docker: true\n  binaries: [definitely-not-installed-xyz]\n  packages:\n    - name: acme/redis\n      version: \"^1.0.0\"", 1)
	h.platform.dockerErr = nil
	h.addPackage("pg2", with(with(validFiles(), "agentshell-package.yaml", strings.Replace(manifest, "acme/postgres", "acme/pg2", 1)), "compose.yaml", validCompose))
	req := h.request("acme/pg2", nil)
	_, err = h.svc.Approve(h.ctx, req.ID, ApproveInput{Secrets: map[string]string{"DB_PASSWORD": "okokokok"}})
	if !errors.As(err, &unmet) || len(unmet.Unmet) != 3 {
		t.Fatalf("üç gereksinim birlikte bildirilmeli: %v", err)
	}
	for _, want := range []string{"AgentShell >=9.0.0 gerekli (kurulu: 1.0.0)", "definitely-not-installed-xyz bulunamadı", "kurulu paket gerekli: acme/redis ^1.0.0"} {
		found := false
		for _, u := range unmet.Unmet {
			found = found || strings.Contains(u, want)
		}
		if !found {
			t.Errorf("%q yok: %v", want, unmet.Unmet)
		}
	}
	h.noObjects()
}

func TestTwoInstallsOfTheSamePackageDoNotCollideAndUninstallLeavesTheOther(t *testing.T) {
	h := newHarness(t)
	a := h.approve(h.request("agentshell/postgres", map[string]string{"DB_NAME": "alpha"}).ID, ApproveInput{})
	b := h.approve(h.request("agentshell/postgres", map[string]string{"DB_NAME": "beta"}).ID, ApproveInput{})
	if a.ShortID == b.ShortID || a.ID == b.ID {
		t.Fatalf("kimlikler çakışıyor: %s %s", a.ShortID, b.ShortID)
	}
	if h.envFile(a.ShortID)["DB_PASSWORD"] == h.envFile(b.ShortID)["DB_PASSWORD"] {
		t.Error("her örnek kendi parolasını üretmeli")
	}
	projects := map[string]bool{}
	names := map[string]bool{}
	for _, spec := range h.platform.launchers {
		projects[spec.Project] = true
		names[spec.Name] = true
	}
	if len(projects) != 2 || len(names) != 2 || !projects["as-"+a.ShortID] || !projects["as-"+b.ShortID] {
		t.Fatalf("projeler/adlar: %v %v", projects, names)
	}
	if a.Outputs["DATABASE_URL"] == b.Outputs["DATABASE_URL"] || a.Ports["db:5432"] == b.Ports["db:5432"] {
		t.Errorf("çıktılar ve portlar ayrı olmalı: %v %v", a.Outputs, b.Outputs)
	}
	// Aynı çıktı adları iki örnekle birlikte package_env'e verilirse belirsizdir.
	if _, err := h.svc.Env(h.ctx, []string{a.ID, b.ID}); err == nil || !strings.Contains(err.Error(), "package_env'de birini seç") {
		t.Errorf("çakışma: %v", err)
	}
	result, err := h.svc.Uninstall(h.ctx, a.ShortID, false)
	if err != nil {
		t.Fatal(err)
	}
	_ = result
	if got := h.platform.downs; len(got) != 1 || got[0] != "as-"+a.ShortID+"|false" {
		t.Fatalf("yalnız a'nın projesi indirilmeli: %v", got)
	}
	if _, err = os.Stat(filepath.Join(h.instances, a.ShortID)); err == nil {
		t.Error("a klasörü silinmeli")
	}
	if _, err = os.Stat(filepath.Join(h.instances, b.ShortID, ".env")); err != nil {
		t.Error("b klasörü yerinde kalmalı")
	}
	if _, err = h.svc.Instance(h.ctx, a.ID); !errors.Is(err, ErrUnknownInstance) {
		t.Errorf("a kaydı silinmeli: %v", err)
	}
	still, err := h.svc.Instance(h.ctx, b.ID)
	if err != nil || still.Status != domain.PackageReady {
		t.Fatalf("b: %+v %v", still, err)
	}
	remaining := 0
	for _, spec := range h.platform.launchers {
		if spec.Project == "as-"+b.ShortID {
			remaining++
		} else {
			t.Errorf("a'nın launcher'ı kalmamalı: %+v", spec)
		}
	}
	if remaining != 1 {
		t.Errorf("b'nin launcher'ı kalmalı: %d", remaining)
	}
	objects, _ := h.repo.PackageObjects(h.ctx, b.ID)
	if len(objects) != 1 {
		t.Errorf("b nesneleri: %v", objects)
	}
}

func TestUninstallKeepsVolumesUnlessAskedAndReportsThem(t *testing.T) {
	h := newHarness(t)
	h.platform.volumes = []string{"as-xyz_pgdata"}
	keep := h.approve(h.request("agentshell/postgres", nil).ID, ApproveInput{})
	result, err := h.svc.Uninstall(h.ctx, keep.ID, false)
	if err != nil || len(result.KeptVolumes) != 1 || result.KeptVolumes[0] != "as-xyz_pgdata" {
		t.Fatalf("%+v %v", result, err)
	}
	drop := h.approve(h.request("agentshell/postgres", nil).ID, ApproveInput{})
	result, err = h.svc.Uninstall(h.ctx, drop.ID, true)
	if err != nil || len(result.KeptVolumes) != 0 {
		t.Fatalf("%+v %v", result, err)
	}
	if got := h.platform.downs; len(got) != 2 || !strings.HasSuffix(got[0], "|false") || !strings.HasSuffix(got[1], "|true") {
		t.Errorf("hacim bayrağı: %v", got)
	}
	if _, err = h.svc.Uninstall(h.ctx, "yok", false); !errors.Is(err, ErrUnknownInstance) {
		t.Errorf("%v", err)
	}
}

func TestUninstallStopsAndIsRetryableWhenComposeDownFails(t *testing.T) {
	h := newHarness(t)
	instance := h.approve(h.request("agentshell/postgres", nil).ID, ApproveInput{})
	h.platform.downErr = errors.New("docker yanıt vermiyor")
	if _, err := h.svc.Uninstall(h.ctx, instance.ID, false); err == nil || !strings.Contains(err.Error(), "compose down başarısız") {
		t.Fatalf("%v", err)
	}
	// Hiçbir nesne ya da klasör silinmedi; kayıt nedeni söyler.
	if len(h.platform.launchers) != 1 {
		t.Error("launcher kalmalı")
	}
	left, _ := h.svc.Instance(h.ctx, instance.ID)
	if !strings.Contains(left.StatusReason, "kaldırma yarım kaldı") {
		t.Errorf("%+v", left)
	}
	h.platform.downErr = nil
	if _, err := h.svc.Uninstall(h.ctx, instance.ID, true); err != nil {
		t.Fatalf("yeniden deneme: %v", err)
	}
	if len(h.platform.launchers) != 0 {
		t.Error("launcher silinmeli")
	}
}

func TestNeverHealthyContainerEndsAsNotReadyWithObjectsKept(t *testing.T) {
	h := newHarness(t)
	manifest := strings.Replace(validManifest, "kind: docker_health", "kind: docker_health\n        timeout_seconds: 1", 1)
	h.addPackage("pg", with(validFiles(), "agentshell-package.yaml", manifest))
	h.platform.health["db"] = "unhealthy"
	install := h.request("acme/postgres", nil)
	started := time.Now()
	instance := h.approve(install.ID, ApproveInput{Secrets: map[string]string{"DB_PASSWORD": "supersecretpw"}})
	if time.Since(started) > 5*time.Second {
		t.Error("zaman aşımı beklenenden uzun")
	}
	if instance.Status != domain.PackageNotReady || !strings.Contains(instance.StatusReason, "db: hazır olma denetimi 1 sn içinde geçmedi") || !strings.Contains(instance.StatusReason, "pg_isready: no response") {
		t.Fatalf("%+v", instance)
	}
	// Nesneler ve klasör kalır; çıktı üretilmez ve package_env hazır olmayan örneğe verilmez.
	if len(h.platform.launchers) != 1 || len(instance.Outputs) != 0 {
		t.Errorf("nesneler kalmalı, çıktı olmamalı: %v %v", h.platform.launchers, instance.Outputs)
	}
	if _, statErr := os.Stat(filepath.Join(h.instances, instance.ShortID, ".env")); statErr != nil {
		t.Error("örnek klasörü kalmalı")
	}
	var err error
	if _, err = h.svc.Env(h.ctx, []string{instance.ID}); err == nil || !strings.Contains(err.Error(), "hazır değil") {
		t.Errorf("package_env: %v", err)
	}
	if _, err = h.svc.RevealOutputs(h.ctx, instance.ID); err == nil {
		t.Error("hazır olmayan örneğin çıktısı gösterilmez")
	}
	// Ardından kaldırılabilir.
	if _, err = h.svc.Uninstall(h.ctx, instance.ID, true); err != nil {
		t.Fatal(err)
	}
}

func TestExitedContainerFailsImmediatelyWithLogsAndRedactsSecrets(t *testing.T) {
	h := newHarness(t)
	h.addPackage("pg", validFiles())
	h.platform.state["db"] = "exited"
	h.platform.logs = "FATAL: password authentication failed for supersecretpw"
	install := h.request("acme/postgres", nil)
	started := time.Now()
	instance := h.approve(install.ID, ApproveInput{Secrets: map[string]string{"DB_PASSWORD": "supersecretpw"}})
	if time.Since(started) > 3*time.Second {
		t.Error("çıkan konteyner beklenmeden başarısız olmalı")
	}
	if instance.Status != domain.PackageNotReady || !strings.Contains(instance.StatusReason, "konteyner çalışmıyor (exited)") || !strings.Contains(instance.StatusReason, "FATAL") {
		t.Fatalf("%+v", instance)
	}
	if strings.Contains(instance.StatusReason, "supersecretpw") || !strings.Contains(instance.StatusReason, MaskedValue) {
		t.Errorf("durum nedeni gizli değer taşımamalı: %s", instance.StatusReason)
	}
}

func TestStartFailureKeepsObjectsAndNeverLeaksTheSecret(t *testing.T) {
	h := newHarness(t)
	h.addPackage("pg", validFiles())
	h.platform.startErr = func(spec LauncherSpec) error {
		data, _ := os.ReadFile(filepath.Join(spec.Dir, ".env"))
		vars, _ := ParseEnvFile(string(data))
		return fmt.Errorf("compose up failed: pull access denied (%s)", vars["DB_PASSWORD"])
	}
	instance := h.approve(h.request("acme/postgres", nil).ID, ApproveInput{Secrets: map[string]string{"DB_PASSWORD": "supersecretpw"}})
	if instance.Status != domain.PackageFailed || !strings.Contains(instance.StatusReason, "başlatılamadı") || strings.Contains(instance.StatusReason, "supersecretpw") {
		t.Fatalf("%+v", instance)
	}
	if len(h.platform.launchers) != 1 {
		t.Error("nesneler kalmalı (kullanıcı inceler)")
	}
}

func TestCreationFailureRollsEverythingBack(t *testing.T) {
	h := newHarness(t)
	h.addPackage("pg", validFiles())
	h.platform.createErr = errors.New("kayıt hatası")
	install := h.request("acme/postgres", nil)
	_, err := h.svc.Approve(h.ctx, install.ID, ApproveInput{Secrets: map[string]string{"DB_PASSWORD": "okokokok"}})
	if err == nil || !strings.Contains(err.Error(), "launcher oluşturulamadı") {
		t.Fatalf("%v", err)
	}
	if len(h.platform.launchers) != 0 {
		t.Error("launcher kalmamalı")
	}
	if entries, _ := os.ReadDir(h.instances); len(entries) != 0 {
		t.Errorf("örnek klasörü silinmeli: %v", entries)
	}
	if instances, _ := h.repo.PackageInstances(h.ctx); len(instances) != 0 {
		t.Errorf("örnek kaydı silinmeli: %v", instances)
	}
	if failed, _ := h.svc.Install(h.ctx, install.ID); failed.Status != domain.InstallFailed {
		t.Errorf("%+v", failed)
	}
}

func TestRejectLeavesNothingBehind(t *testing.T) {
	h := newHarness(t)
	install := h.request("agentshell/redis", nil)
	rejected, err := h.svc.Reject(h.ctx, install.ID, "gerek yok")
	if err != nil || rejected.Status != domain.InstallRejected || rejected.Reason != "gerek yok" {
		t.Fatalf("%+v %v", rejected, err)
	}
	h.noObjects()
	if _, err = h.svc.Approve(h.ctx, install.ID, ApproveInput{}); !errors.Is(err, ErrNotPending) {
		t.Errorf("reddedilen onaylanamaz: %v", err)
	}
	if _, err = h.svc.Reject(h.ctx, "yok", ""); !errors.Is(err, ErrUnknownInstall) {
		t.Errorf("%v", err)
	}
	pending, _ := h.svc.Installs(h.ctx, domain.InstallPending)
	if len(pending) != 0 {
		t.Errorf("bekleyen kalmamalı: %v", pending)
	}
}

func TestReadinessKindsUseTheirOwnProbes(t *testing.T) {
	for name, tc := range map[string]struct {
		ready    string
		probe    func(*fakeProbe)
		logs     string
		wantOK   bool
		wantNote string
	}{
		"tcp geçer":     {"kind: tcp\n        port: 5432", func(p *fakeProbe) {}, "", true, ""},
		"tcp geçmez":    {"kind: tcp\n        port: 5432\n        timeout_seconds: 1", func(p *fakeProbe) { p.tcpErr = errors.New("connection refused") }, "", false, "bağlanılamadı: connection refused"},
		"http geçer":    {"kind: http\n        port: 5432\n        path: /readyz", func(p *fakeProbe) {}, "", true, ""},
		"http geçmez":   {"kind: http\n        port: 5432\n        timeout_seconds: 1", func(p *fakeProbe) { p.httpErr = errors.New("HTTP 503") }, "", false, "yanıt alınamadı: HTTP 503"},
		"log geçer":     {"kind: log\n        contains: ready to accept", func(p *fakeProbe) {}, "database system is ready to accept connections", true, ""},
		"log geçmez":    {"kind: log\n        contains: ready to accept\n        timeout_seconds: 1", func(p *fakeProbe) {}, "starting", false, `günlükte "ready to accept" yok`},
		"yayınlanmamış": {"kind: tcp\n        port: 9999\n        timeout_seconds: 1", func(p *fakeProbe) {}, "", false, "9999 portu yayınlanmamış"},
	} {
		h := newHarness(t)
		manifest := strings.Replace(validManifest, "kind: docker_health", tc.ready, 1)
		h.addPackage("pg", with(validFiles(), "agentshell-package.yaml", manifest))
		tc.probe(h.probe)
		h.platform.logs = tc.logs
		instance := h.approve(h.request("acme/postgres", nil).ID, ApproveInput{Secrets: map[string]string{"DB_PASSWORD": "okokokok"}})
		if (instance.Status == domain.PackageReady) != tc.wantOK || (tc.wantNote != "" && !strings.Contains(instance.StatusReason, tc.wantNote)) {
			t.Errorf("%s: %+v", name, instance)
		}
		if strings.HasPrefix(tc.ready, "kind: http") && tc.wantOK {
			if len(h.probe.httpCalls) == 0 || !strings.HasSuffix(h.probe.httpCalls[0], "/readyz") || !strings.HasPrefix(h.probe.httpCalls[0], "http://127.0.0.1:") {
				t.Errorf("%s: http çağrıları %v", name, h.probe.httpCalls)
			}
		}
		if strings.HasPrefix(tc.ready, "kind: tcp") && tc.wantOK && (len(h.probe.tcpCalls) == 0 || !strings.HasPrefix(h.probe.tcpCalls[0], "127.0.0.1:")) {
			t.Errorf("%s: tcp çağrıları %v", name, h.probe.tcpCalls)
		}
	}
}

func TestMultiServiceAppGetsLaunchersAndAStack(t *testing.T) {
	h := newHarness(t)
	compose := "services:\n  db:\n    image: postgres:16.6-alpine\n    ports: [\"127.0.0.1::5432\"]\n  web:\n    image: nginx:1.27.0\n    ports: [\"127.0.0.1::8025\"]\n"
	manifest := strings.Replace(strings.Replace(validManifest, "acme/postgres", "acme/pair", 1), "services: [db]", "services: [db, web]", 1)
	h.addPackage("pair", with(with(validFiles(), "agentshell-package.yaml", manifest), "compose.yaml", compose))
	instance := h.approve(h.request("acme/pair", nil).ID, ApproveInput{Secrets: map[string]string{"DB_PASSWORD": "okokokok"}})
	if instance.Status != domain.PackageReady || len(h.platform.launchers) != 2 || len(h.platform.stacks) != 1 {
		t.Fatalf("%+v launcher=%d stack=%d", instance, len(h.platform.launchers), len(h.platform.stacks))
	}
	objects, _ := h.repo.PackageObjects(h.ctx, instance.ID)
	kinds := []string{}
	for _, o := range objects {
		kinds = append(kinds, o.Kind)
	}
	if strings.Join(kinds, ",") != "launcher,launcher,stack" {
		t.Errorf("nesne sırası: %v", kinds)
	}
	if _, err := h.svc.Uninstall(h.ctx, instance.ID, false); err != nil {
		t.Fatal(err)
	}
	if len(h.platform.launchers) != 0 || len(h.platform.stacks) != 0 {
		t.Error("hepsi silinmeli")
	}
	// Silme sırası ters: önce yığın, sonra launcher'lar (yığın launcher'ı kullanıyor).
	if len(h.platform.deleted) != 3 || !strings.HasPrefix(h.platform.deleted[0], "stk_") {
		t.Errorf("silme sırası: %v", h.platform.deleted)
	}
}

func TestCatalogCapabilityAppliesWithShortIDAndUninstallRemovesExactlyWhatItCreated(t *testing.T) {
	h := newHarness(t)
	manifest := `apiVersion: agentshell.dev/v1
kind: Package
name: acme/tools
version: 1.0.0
title: Araçlar
provides:
  - type: catalog
    id: tools
    bundle: catalog.json
`
	h.addPackage("tools", map[string]string{"agentshell-package.yaml": manifest, "catalog.json": `{"projects":[]}`})
	h.platform.catalogOut = []CreatedObject{{Kind: ObjectCollection, ID: "col_1"}, {Kind: ObjectCommand, ID: "cmd_9"}}
	instance := h.approve(h.request("acme/tools", nil).ID, ApproveInput{})
	if instance.Status != domain.PackageReady || len(h.platform.launchers) != 0 {
		t.Fatalf("%+v", instance)
	}
	if len(h.platform.catalogReq) != 1 || h.platform.catalogReq[0].ShortID != instance.ShortID || string(h.platform.catalogReq[0].Bundle) != `{"projects":[]}` || !strings.Contains(h.platform.catalogReq[0].Name, instance.ShortID) {
		t.Fatalf("katalog isteği: %+v", h.platform.catalogReq)
	}
	// .env yalnız app'li paketlerde yazılır; katalog-only paket Docker istemez.
	if _, err := os.Stat(filepath.Join(h.instances, instance.ShortID, ".env")); err == nil {
		t.Error("katalog paketinde .env olmamalı")
	}
	if _, err := h.svc.Uninstall(h.ctx, instance.ID, false); err != nil {
		t.Fatal(err)
	}
	if len(h.platform.downs) != 0 {
		t.Errorf("katalog paketi compose çağırmamalı: %v", h.platform.downs)
	}
	if got := strings.Join(h.platform.deleted, ","); got != "command:cmd_9,collection:col_1" {
		t.Errorf("ters sırada yalnız oluşturulanlar silinmeli: %s", got)
	}
}

func TestSetParametersRewritesTheEnvKeepsSecretsRecreatesAndRerendersOutputs(t *testing.T) {
	h := newHarness(t)
	instance := h.approve(h.request("agentshell/postgres", nil).ID, ApproveInput{})
	password := h.envFile(instance.ShortID)["DB_PASSWORD"]
	h.platform.mu.Lock()
	h.platform.hostPorts = map[string]map[int]int{"as-" + instance.ShortID + "/db": {5432: 61234}} // yeniden oluşturmada port değişir
	h.platform.mu.Unlock()
	pending, err := h.svc.SetParameters(h.ctx, instance.ShortID, map[string]string{"DB_NAME": "orders"}, nil)
	if err != nil || pending.Status != domain.PackageInstalling {
		t.Fatalf("hemen installing dönmeli: %+v %v", pending, err)
	}
	updated := h.waitDone(instance.ID)
	vars := h.envFile(instance.ShortID)
	if vars["DB_NAME"] != "orders" || vars["DB_PASSWORD"] != password || vars["COMPOSE_PROJECT_NAME"] != "as-"+instance.ShortID {
		t.Fatalf(".env: %v", vars)
	}
	if updated.Status != domain.PackageReady || updated.Params["DB_NAME"] != "orders" || updated.Ports["db:5432"] != 61234 || updated.Outputs["DATABASE_URL"] != "postgres://app:•••@127.0.0.1:61234/orders" {
		t.Fatalf("%+v", updated)
	}
	last := h.platform.calls[len(h.platform.calls)-1]
	if !strings.HasSuffix(last, "recreate=true") {
		t.Errorf("yeniden oluşturma çağrısı: %v", h.platform.calls)
	}
	// Gizli değeri panelden değiştirmek de olur; gizli olmayan alana gizli değer verilemez.
	if _, err = h.svc.SetParameters(h.ctx, instance.ShortID, nil, map[string]string{"DB_PASSWORD": "newnewnewpw"}); err != nil {
		t.Fatal(err)
	}
	h.waitDone(instance.ID)
	if h.envFile(instance.ShortID)["DB_PASSWORD"] != "newnewnewpw" {
		t.Error("yeni gizli değer yazılmalı")
	}
	if _, err = h.svc.SetParameters(h.ctx, instance.ShortID, map[string]string{"DB_PASSWORD": "x"}, nil); !errors.Is(err, ErrSecretParameter) {
		t.Errorf("gizli değer parametre olarak verilemez: %v", err)
	}
	if _, err = h.svc.SetParameters(h.ctx, instance.ShortID, map[string]string{"NOPE": "x"}, nil); !errors.Is(err, ErrUnknownParameter) {
		t.Errorf("%v", err)
	}
}

func TestEnvFileRoundTripsAwkwardValuesAndRejectsBadInput(t *testing.T) {
	values := map[string]string{"A": `plain`, "B": `a'b"c$d\e#f g`, "C": ``, "D": `$HOME ${X} $$`, "E": `tek'tırnak`, "F": `çift"tırnak\`}
	text, err := FormatEnvFile(values)
	if err != nil {
		t.Fatal(err)
	}
	back, err := ParseEnvFile(text)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range values {
		if back[k] != v {
			t.Errorf("%s: %q != %q", k, back[k], v)
		}
	}
	// Satır sonu çift tırnakla kaçışlanır ve geri okunur (çok satırlı parametreler); NUL reddedilir.
	multi, err := FormatEnvFile(map[string]string{"A": "x\ny\r\\n$z\"q'"})
	if err != nil {
		t.Fatal(err)
	}
	if back, err = ParseEnvFile(multi); err != nil || back["A"] != "x\ny\r\\n$z\"q'" {
		t.Errorf("çok satırlı değer geri okunmalı: %q %v", back["A"], err)
	}
	if _, err = FormatEnvFile(map[string]string{"A": "x\x00y"}); err == nil {
		t.Error("NUL reddedilmeli")
	}
	if _, err = FormatEnvFile(map[string]string{"1A": "x"}); err == nil {
		t.Error("geçersiz ad reddedilmeli")
	}
}

func TestInstallRefusesWhenTheHomeDirectoryCannotBeDetermined(t *testing.T) {
	h := newHarness(t)
	h.svc = NewService(ServiceConfig{Repo: h.repo, Platform: h.platform, Registry: h.registry, InstancesDir: h.instances, Probe: h.probe, PollInterval: 5 * time.Millisecond,
		HomeDir: func() (string, error) { return "", errors.New("HOME tanımlı değil") }})
	h.addPackage("pg", validFiles())
	install := h.request("acme/postgres", nil)
	_, err := h.svc.Approve(h.ctx, install.ID, ApproveInput{Secrets: map[string]string{"DB_PASSWORD": "okokokok"}})
	var unmet *RequirementError
	if !errors.As(err, &unmet) || !strings.Contains(unmet.Unmet[0], "ev klasörü ($HOME) belirlenemedi") {
		t.Fatalf("%v", err)
	}
	h.noObjects()
}

func TestInstallGoesThroughTheRegistryAndHonoursTheAgentshellReservation(t *testing.T) {
	h := newHarness(t)
	h.addPackage("fake", with(validFiles(), "agentshell-package.yaml", strings.Replace(validManifest, "acme/postgres", "agentshell/postgres", 1)))
	// Yerel kaynaktaki "agentshell/..." adı yerleşiğe ayrılmıştır: kaynak belirtilse de istek reddedilir.
	_, err := h.svc.RequestInstall(h.ctx, InstallRequest{Name: "agentshell/postgres", Source: SourceLocal})
	var problems *ProblemsError
	if !errors.As(err, &problems) || !has(problems.Problems, "name", "yerleşik paketlere ayrılmıştır") {
		t.Fatalf("%v", err)
	}
	h.noObjects()
	// Kaynak belirtilmeden gelen istek yerleşik paketi bulur (taklit değil).
	install := h.request("agentshell/postgres", nil)
	if install.Source != SourceBuiltin {
		t.Errorf("yerleşik seçilmeli: %+v", install)
	}
}

func TestInstanceCopyExcludesEveryDigestSkippedName(t *testing.T) {
	h := newHarness(t)
	files := validFiles()
	files[".git/HEAD"] = "ref: refs/heads/main\n"
	files[".git/objects/x"] = "obj"
	files[".DS_Store"] = "junk"
	files["sub/.DS_Store"] = "junk"
	files["sub/.git/config"] = "[core]"
	files["sub/keep.txt"] = "keep"
	h.addPackage("pg", files)
	install := h.request("acme/postgres", nil)
	instance := h.approve(install.ID, ApproveInput{Secrets: map[string]string{"DB_PASSWORD": "okokokok"}})
	dir := filepath.Join(h.instances, instance.ShortID)
	for _, skipped := range []string{".git", ".DS_Store", "sub/.DS_Store", "sub/.git"} {
		if _, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(skipped))); err == nil {
			t.Errorf("%s örnek klasörüne kopyalanmamalı", skipped)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "sub", "keep.txt")); err != nil {
		t.Error("diğer dosyalar kopyalanmalı")
	}
	// Örnek klasörüne AgentShell'in yazdığı .env hariç, kopyanın özeti onaylanan özetle aynıdır.
	if err := os.Remove(filepath.Join(dir, ".env")); err != nil {
		t.Fatal(err)
	}
	if got, _ := Digest(dir); got != install.Digest {
		t.Errorf("kopyanın özeti onaylanan özetle aynı olmalı: %s %s", got, install.Digest)
	}
}

func TestApproveReturnsImmediatelyAndUninstallCancelsASlowInstall(t *testing.T) {
	h := newHarness(t)
	h.addPackage("pg", validFiles())
	h.platform.hold = make(chan struct{}) // hazır olma sonsuza dek sürer
	started := time.Now()
	first, err := h.svc.Approve(h.ctx, h.request("acme/postgres", nil).ID, ApproveInput{Secrets: map[string]string{"DB_PASSWORD": "okokokok"}})
	if err != nil || first.Status != domain.PackageInstalling || time.Since(started) > 2*time.Second {
		t.Fatalf("onay hemen installing dönmeli: %+v %v (%s)", first, err, time.Since(started))
	}
	// İkinci kurulum birincinin hazır olma beklemesine takılmaz (genel kilit yok).
	second, err := h.svc.Approve(h.ctx, h.request("acme/postgres", nil).ID, ApproveInput{Secrets: map[string]string{"DB_PASSWORD": "okokokok2"}})
	if err != nil || second.Status != domain.PackageInstalling || time.Since(started) > 4*time.Second {
		t.Fatalf("ikinci onay engellenmemeli: %+v %v", second, err)
	}
	// GET durum döner (panel yoklar).
	got, err := h.svc.Instance(h.ctx, first.ShortID)
	if err != nil || got.Status != domain.PackageInstalling {
		t.Fatalf("%+v %v", got, err)
	}
	// Kaldırma, hazır olma beklemesini iptal eder ve temizler; zaman aşımını (60 sn) beklemez.
	begin := time.Now()
	if _, err = h.svc.Uninstall(h.ctx, first.ID, true); err != nil {
		t.Fatal(err)
	}
	if time.Since(begin) > 3*time.Second {
		t.Errorf("kaldırma iptal etmeli, beklememeli: %s", time.Since(begin))
	}
	if _, err = h.svc.Instance(h.ctx, first.ID); !errors.Is(err, ErrUnknownInstance) {
		t.Errorf("örnek silinmeli: %v", err)
	}
	if len(h.platform.downs) != 1 || h.platform.downs[0] != "as-"+first.ShortID+"|true" {
		t.Errorf("yalnız birincinin projesi indirilmeli: %v", h.platform.downs)
	}
	// İkincisi etkilenmeden sürer; engel kalkınca hazır olur.
	close(h.platform.hold)
	if done := h.waitDone(second.ID); done.Status != domain.PackageReady {
		t.Errorf("ikinci kurulum hazır olmalı: %+v", done)
	}
	h.svc.Shutdown()
}

func TestStatusReasonsAndInstallReasonsNeverCarryServerPaths(t *testing.T) {
	home, _ := os.UserHomeDir()
	h := newHarness(t)
	manifest := strings.Replace(validManifest, "kind: docker_health", "kind: docker_health\n        timeout_seconds: 1", 1)
	h.addPackage("pg", with(validFiles(), "agentshell-package.yaml", manifest))
	sock := filepath.Join(home, ".orbstack", "run", "docker.sock")
	h.platform.containerErr = fmt.Errorf("Get \"http://docker/containers/json\": dial unix %s: connect: no such file or directory", sock)
	instance := h.approve(h.request("acme/postgres", nil).ID, ApproveInput{Secrets: map[string]string{"DB_PASSWORD": "okokokok"}})
	if instance.Status != domain.PackageNotReady || strings.Contains(instance.StatusReason, sock) || strings.Contains(instance.StatusReason, ".sock") || !strings.Contains(instance.StatusReason, "<docker soketi>") {
		t.Fatalf("soket yolu silinmeli: %+v", instance)
	}
	// Başlatma hatası kurulum klasörünü ve ev klasörünü anar: ikisi de silinir.
	h2 := newHarness(t)
	h2.addPackage("pg", validFiles())
	h2.platform.startErr = func(spec LauncherSpec) error {
		return fmt.Errorf("validating %s/compose.yaml: services.db.image must be a string (home %s)", spec.Dir, home)
	}
	failed := h2.approve(h2.request("acme/postgres", nil).ID, ApproveInput{Secrets: map[string]string{"DB_PASSWORD": "okokokok"}})
	if failed.Status != domain.PackageFailed || strings.Contains(failed.StatusReason, h2.instances) || strings.Contains(failed.StatusReason, home+"/") || !strings.Contains(failed.StatusReason, "<kurulum klasörü>") {
		t.Fatalf("kurulum klasörü ve ev klasörü silinmeli: %+v", failed)
	}
	// Onay hatası (install.Reason) de aynı süzgeçten geçer.
	h3 := newHarness(t)
	h3.addPackage("pg", validFiles())
	h3.platform.createErr = fmt.Errorf("cwd %s/x yok, soket %s", h3.instances, sock)
	install := h3.request("acme/postgres", nil)
	_, _ = h3.svc.Approve(h3.ctx, install.ID, ApproveInput{Secrets: map[string]string{"DB_PASSWORD": "okokokok"}})
	got, _ := h3.svc.Install(h3.ctx, install.ID)
	if got.Status != domain.InstallFailed || strings.Contains(got.Reason, h3.instances) || strings.Contains(got.Reason, sock) {
		t.Errorf("install.Reason yol taşımamalı: %+v", got)
	}
}

func TestInstanceDirectoryIsVerifiedBeforeEveryStart(t *testing.T) {
	h := newHarness(t)
	h.addPackage("pg", validFiles())
	instance := h.approve(h.request("acme/postgres", nil).ID, ApproveInput{Secrets: map[string]string{"DB_PASSWORD": "okokokok"}})
	if instance.Status != domain.PackageReady {
		t.Fatal(instance)
	}
	startsBefore := strings.Count(strings.Join(h.platform.calls, "\n"), "start ")
	// Onaydan sonra aynı kullanıcının başka bir süreci compose'u değiştirir.
	compose := filepath.Join(h.instances, instance.ShortID, "compose.yaml")
	if err := os.WriteFile(compose, []byte(validCompose+"    privileged: true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.SetParameters(h.ctx, instance.ID, map[string]string{"DB_NAME": "x"}, nil); err != nil {
		t.Fatal(err)
	}
	done := h.waitDone(instance.ID)
	if done.Status != domain.PackageFailed || done.StatusReason != "kurulum klasörü değişti" {
		t.Fatalf("%+v", done)
	}
	if got := strings.Count(strings.Join(h.platform.calls, "\n"), "start "); got != startsBefore {
		t.Errorf("değişen klasörle hiçbir şey başlatılmamalı: %d -> %d", startsBefore, got)
	}
}

func TestReconcileMarksInterruptedInstallsFailed(t *testing.T) {
	h := newHarness(t)
	stuck := &domain.PackageInstance{ID: "pk_stuck", ShortID: "abcdef", Name: "acme/x", Version: "1.0.0", Source: "local", Digest: "sha256:x", Status: domain.PackageInstalling}
	ready := &domain.PackageInstance{ID: "pk_ready", ShortID: "a1b2c3", Name: "acme/y", Version: "1.0.0", Source: "local", Digest: "sha256:y", Status: domain.PackageReady}
	for _, instance := range []*domain.PackageInstance{stuck, ready} {
		if err := h.repo.SavePackageInstance(h.ctx, instance); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.svc.Reconcile(h.ctx); err != nil {
		t.Fatal(err)
	}
	got, _ := h.svc.Instance(h.ctx, "pk_stuck")
	other, _ := h.svc.Instance(h.ctx, "pk_ready")
	if got.Status != domain.PackageFailed || got.StatusReason != "sunucu yeniden başladı" || other.Status != domain.PackageReady {
		t.Errorf("%+v %+v", got, other)
	}
}

func TestUninstallWorksWhenTheManifestIsGoneAndRefusesACorruptedProjectName(t *testing.T) {
	h := newHarness(t)
	instance := h.approve(h.request("agentshell/postgres", nil).ID, ApproveInput{})
	// Örnek klasöründeki bildirim kayboldu: kayıtlı nesneler ve proje adıyla dosyasız indirme.
	if err := os.Remove(filepath.Join(h.instances, instance.ShortID, "agentshell-package.yaml")); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.Uninstall(h.ctx, instance.ID, false); err != nil {
		t.Fatalf("bildirimsiz kaldırma: %v", err)
	}
	if len(h.platform.downs) != 1 || h.platform.downs[0] != "as-"+instance.ShortID+"|false" || len(h.platform.downFiles[0]) != 0 {
		t.Errorf("dosyasız indirme beklenir: %v %v", h.platform.downs, h.platform.downFiles)
	}
	if len(h.platform.launchers) != 0 {
		t.Error("launcher silinmeli")
	}
	// Bozuk kayıt: kısa kimlik 6 onaltılık hane değilse hiçbir compose çağrısı yapılmaz.
	tampered := &domain.PackageInstance{ID: "pk_bad", ShortID: "prod12", Name: "acme/z", Version: "1.0.0", Source: "local", Digest: "sha256:z", Status: domain.PackageReady}
	if err := h.repo.SavePackageInstance(h.ctx, tampered); err != nil {
		t.Fatal(err)
	}
	before := len(h.platform.downs)
	if _, err := h.svc.Uninstall(h.ctx, "pk_bad", true); err == nil || !strings.Contains(err.Error(), "örnek kaydı bozuk") || len(h.platform.downs) != before {
		t.Errorf("bozuk kayıt reddedilmeli: %v %v", err, h.platform.downs)
	}
}

func TestPendingRequestsAreCappedAndDecisionsRecordWhoDecided(t *testing.T) {
	h := newHarness(t)
	var last domain.PackageInstall
	for i := 0; i < MaxPendingInstalls; i++ {
		last = h.request("agentshell/redis", nil)
	}
	if _, err := h.svc.RequestInstall(h.ctx, InstallRequest{Name: "agentshell/redis"}); !errors.Is(err, ErrTooManyPending) {
		t.Fatalf("%v", err)
	}
	if _, err := h.svc.Reject(h.ctx, last.ID, "x"); err != nil {
		t.Fatal(err)
	}
	if got, _ := h.svc.Install(h.ctx, last.ID); got.DecidedBy != "panel" {
		t.Errorf("karar veren panel olmalı: %+v", got)
	}
	// Reddedilince yer açılır.
	if _, err := h.svc.RequestInstall(h.ctx, InstallRequest{Name: "agentshell/redis"}); err != nil {
		t.Errorf("yer açılmalı: %v", err)
	}
	pending, _ := h.svc.Installs(h.ctx, domain.InstallPending)
	if _, err := h.svc.Reject(h.ctx, pending[0].ID, "x"); err != nil {
		t.Fatal(err)
	}
	instance := h.approve(h.request("agentshell/redis", nil).ID, ApproveInput{})
	installs, _ := h.svc.Installs(h.ctx, domain.InstallApproved)
	if len(installs) != 1 || installs[0].DecidedBy != "panel" || installs[0].InstanceID != instance.ID {
		t.Errorf("%+v", installs)
	}
}

func TestSecretValuesFollowInstallsAndUninstalls(t *testing.T) {
	h := newHarness(t)
	h.addPackage("pg", validFiles())
	if got := h.svc.SecretValues(); len(got) != 0 {
		t.Fatalf("boş başlamalı: %v", got)
	}
	instance := h.approve(h.request("acme/postgres", nil).ID, ApproveInput{Secrets: map[string]string{"DB_PASSWORD": "okokokok123"}})
	if got := h.svc.SecretValues(); len(got) != 1 || got[0] != "okokokok123" {
		t.Fatalf("kurulumdan sonra gizli değer görünmeli: %v", got)
	}
	if _, err := h.svc.Uninstall(h.ctx, instance.ID, true); err != nil {
		t.Fatal(err)
	}
	if got := h.svc.SecretValues(); len(got) != 0 {
		t.Errorf("kaldırınca silinmeli: %v", got)
	}
}

// failingRepo SavePackageInstall'ı (istek kaydı) başarısız eden bir depodur.
type failingRepo struct {
	Repo
	failInstall bool
}

func (f failingRepo) SavePackageInstall(ctx context.Context, v *domain.PackageInstall) error {
	if f.failInstall && v.Status == domain.InstallApproved {
		return errors.New("disk dolu: /var/tmp/x.db")
	}
	return f.Repo.SavePackageInstall(ctx, v)
}

func TestUninstallCannotInterleaveWithTheSynchronousPartOfApprove(t *testing.T) {
	h := newHarness(t)
	h.addPackage("pg", validFiles())
	reached, release := make(chan struct{}), make(chan struct{})
	h.svc.testHook = func(stage string) {
		if stage == "materialised" {
			close(reached)
			<-release
		}
	}
	install := h.request("acme/postgres", nil)
	approved := make(chan domain.PackageInstance, 1)
	go func() {
		instance, _ := h.svc.Approve(h.ctx, install.ID, ApproveInput{Secrets: map[string]string{"DB_PASSWORD": "okokokok"}})
		approved <- instance
	}()
	<-reached // kayıt yazıldı, launcher'lar oluştu, iş henüz başlamadı
	instances, _ := h.repo.PackageInstances(h.ctx)
	if len(instances) != 1 {
		t.Fatalf("örnek kaydı görünür olmalı: %d", len(instances))
	}
	uninstalled := make(chan error, 1)
	go func() {
		_, err := h.svc.Uninstall(h.ctx, instances[0].ID, true)
		uninstalled <- err
	}()
	select {
	case err := <-uninstalled:
		t.Fatalf("kaldırma, onayın eşzamanlı kısmı bitmeden ilerlememeli: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	close(release)
	if err := <-uninstalled; err != nil {
		t.Fatal(err)
	}
	<-approved
	time.Sleep(200 * time.Millisecond) // diriltilmiş kayıt ya da gecikmeli iş olsaydı burada görünürdü
	if left, _ := h.repo.PackageInstances(h.ctx); len(left) != 0 {
		t.Errorf("örnek diriltilmemeli: %+v", left)
	}
	if len(h.platform.launchers) != 0 || len(h.platform.stacks) != 0 {
		t.Errorf("sahipsiz launcher kalmamalı: %v", h.platform.launchers)
	}
	if entries, _ := os.ReadDir(h.instances); len(entries) != 0 {
		t.Errorf("klasör kalmamalı: %v", entries)
	}
	if objects, _ := h.repo.PackageObjects(h.ctx, instances[0].ID); len(objects) != 0 {
		t.Errorf("nesne kaydı kalmamalı: %v", objects)
	}
}

func TestInstanceVerificationChecksOnlyTheApprovedFileSet(t *testing.T) {
	h := newHarness(t)
	// compose alt klasörde: .env orada yazılır (kökte değil).
	manifest := strings.Replace(validManifest, "compose: compose.yaml", "compose: deploy/compose.yaml", 1)
	h.addPackage("pg", map[string]string{"agentshell-package.yaml": manifest, "deploy/compose.yaml": validCompose})
	instance := h.approve(h.request("acme/postgres", nil).ID, ApproveInput{Secrets: map[string]string{"DB_PASSWORD": "okokokok"}})
	if instance.Status != domain.PackageReady {
		t.Fatalf("alt klasördeki compose kurulabilmeli: %+v", instance)
	}
	dir := filepath.Join(h.instances, instance.ShortID)
	if _, err := os.Stat(filepath.Join(dir, "deploy", ".env")); err != nil {
		t.Fatal(".env compose'un klasöründe olmalı")
	}
	// Konteynerin yazdığı veri, ek dosyalar ve büyük çıktılar özeti bozmaz; compose.override.yaml gibi dosyalar da yok sayılır (compose dosyaları açıkça -f ile verilir).
	_ = os.MkdirAll(filepath.Join(dir, "data"), 0o755)
	for i := 0; i < MaxPackageFiles+10; i++ {
		_ = os.WriteFile(filepath.Join(dir, "data", fmt.Sprintf("f%03d", i)), []byte("x"), 0o644)
	}
	_ = os.WriteFile(filepath.Join(dir, "deploy", "compose.override.yaml"), []byte("services:\n  db:\n    privileged: true\n"), 0o644)
	if _, err := h.svc.SetParameters(h.ctx, instance.ID, map[string]string{"DB_NAME": "x"}, nil); err != nil {
		t.Fatal(err)
	}
	if done := h.waitDone(instance.ID); done.Status != domain.PackageReady {
		t.Fatalf("ek dosyalar yanlış alarm vermemeli: %+v", done)
	}
	// Onaylanan dosya değişirse yine reddedilir; launcher her zaman compose dosyasını açıkça verir.
	for _, spec := range h.platform.launchers {
		if spec.ComposeFile != "compose.yaml" || !strings.HasSuffix(spec.Dir, "/deploy") {
			t.Errorf("launcher compose dosyasını açıkça almalı: %+v", spec)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "deploy", "compose.yaml"), []byte(validCompose+"# x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.SetParameters(h.ctx, instance.ID, map[string]string{"DB_NAME": "y"}, nil); err != nil {
		t.Fatal(err)
	}
	if done := h.waitDone(instance.ID); done.Status != domain.PackageFailed || done.StatusReason != "kurulum klasörü değişti" {
		t.Errorf("değişen onaylı dosya reddedilmeli: %+v", done)
	}
}

func TestScrubHandlesHomePathsWithSpacesAndOrder(t *testing.T) {
	h := newHarness(t)
	h.svc.cfg.HomeDir = func() (string, error) { return "/Users/John Smith", nil }
	h.svc.cfg.InstancesDir = "/Users/John Smith/.agentshell/marketplace/instances"
	got := h.svc.Scrub(`dial unix /Users/John Smith/.orbstack/run/docker.sock: x; compose /Users/John Smith/.agentshell/marketplace/instances/ab12cd/compose.yaml`)
	if strings.Contains(got, "John") || strings.Contains(got, ".sock") || !strings.Contains(got, "<docker soketi>") || !strings.Contains(got, "<kurulum klasörü>/ab12cd/compose.yaml") {
		t.Errorf("%s", got)
	}
}

func TestShutdownRefusesNewJobsAndWaitsAtMostABoundedTime(t *testing.T) {
	old := shutdownWait
	shutdownWait = 150 * time.Millisecond
	defer func() { shutdownWait = old }()
	h := newHarness(t)
	h.addPackage("pg", validFiles())
	stuck := make(chan struct{})
	h.svc.startJob("pk_stuck", func(ctx context.Context) { <-stuck }) // bağlamı yok sayan iş
	begin := time.Now()
	h.svc.Shutdown()
	if time.Since(begin) > 2*time.Second {
		t.Errorf("kapanış sınırlı beklemeli: %s", time.Since(begin))
	}
	// Kapandıktan sonra gelen onay iş başlatmaz; örnek "failed" olur.
	install := h.request("acme/postgres", nil)
	instance, err := h.svc.Approve(h.ctx, install.ID, ApproveInput{Secrets: map[string]string{"DB_PASSWORD": "okokokok"}})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := h.svc.Instance(h.ctx, instance.ID)
	if got.Status != domain.PackageFailed || got.StatusReason != "sunucu kapanıyor" {
		t.Errorf("%+v", got)
	}
	if h.svc.startJob("pk_other", func(context.Context) {}) {
		t.Error("kapanıştan sonra iş kabul edilmemeli")
	}
	close(stuck)
}

func TestReconcileSkipsInstancesThatHaveALiveJob(t *testing.T) {
	h := newHarness(t)
	h.addPackage("pg", validFiles())
	h.platform.hold = make(chan struct{})
	instance, err := h.svc.Approve(h.ctx, h.request("acme/postgres", nil).ID, ApproveInput{Secrets: map[string]string{"DB_PASSWORD": "okokokok"}})
	if err != nil {
		t.Fatal(err)
	}
	if err = h.svc.Reconcile(h.ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ := h.svc.Instance(h.ctx, instance.ID); got.Status != domain.PackageInstalling {
		t.Errorf("canlı işi olan örnek failed yapılmamalı: %+v", got)
	}
	close(h.platform.hold)
	h.waitDone(instance.ID)
}

func TestSecondUninstallIsIdempotentAndLockEntriesAreDropped(t *testing.T) {
	h := newHarness(t)
	instance := h.approve(h.request("agentshell/redis", nil).ID, ApproveInput{})
	errs := make(chan error, 2)
	// Kilit test elindeyken iki istek de ilk okumayı geçip kilitte bekler; bırakılınca biri kaldırır, öteki boş sonuç alır.
	unlock := h.svc.lock("instance:" + instance.ID)
	for i := 0; i < 2; i++ {
		go func() {
			_, err := h.svc.Uninstall(h.ctx, instance.ID, true)
			errs <- err
		}()
	}
	time.Sleep(100 * time.Millisecond)
	unlock()
	for i := 0; i < 2; i++ {
		if err := <-errs; err != nil {
			t.Errorf("ikinci kaldırma hata vermemeli: %v", err)
		}
	}
	if len(h.platform.downs) != 1 {
		t.Errorf("compose down tek kez çağrılmalı: %v", h.platform.downs)
	}
	h.svc.mu.Lock()
	_, kept := h.svc.locks["instance:"+instance.ID]
	h.svc.mu.Unlock()
	if kept {
		t.Error("örnek kilidi tablodan silinmeli")
	}
	// Hiç var olmamış örnek yine "bulunamadı" der.
	if _, err := h.svc.Uninstall(h.ctx, "pk_yok", false); !errors.Is(err, ErrUnknownInstance) {
		t.Errorf("%v", err)
	}
}

func TestApproveMarksTheInstanceFailedWhenTheRequestRecordCannotBeSaved(t *testing.T) {
	h := newHarness(t)
	h.addPackage("pg", validFiles())
	h.svc = NewService(ServiceConfig{Repo: failingRepo{Repo: h.repo, failInstall: true}, Platform: h.platform, Registry: h.registry, InstancesDir: h.instances, Probe: h.probe, PollInterval: 5 * time.Millisecond})
	install := h.request("acme/postgres", nil)
	_, err := h.svc.Approve(h.ctx, install.ID, ApproveInput{Secrets: map[string]string{"DB_PASSWORD": "okokokok"}})
	if err == nil {
		t.Fatal("kayıt hatası dönmeli")
	}
	instances, _ := h.repo.PackageInstances(h.ctx)
	if len(instances) != 1 || instances[0].Status != domain.PackageFailed || !strings.Contains(instances[0].StatusReason, "kurulum kaydı yazılamadı") {
		t.Fatalf("%+v", instances)
	}
	if len(h.platform.calls) == 0 || strings.Contains(strings.Join(h.platform.calls, "\n"), "start ") {
		t.Errorf("iş başlatılmamalı: %v", h.platform.calls)
	}
}

func TestSheetListsServicesImagesPortsAndRequirementStates(t *testing.T) {
	h := newHarness(t)
	sheet, err := h.svc.Sheet(h.ctx, "builtin", "agentshell/postgres", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(sheet.Services) != 1 || sheet.Services[0].Name != "db" || sheet.Services[0].Image != "postgres:16.6-alpine" || len(sheet.Services[0].Ports) != 1 || sheet.Services[0].Ports[0] != "Yalnız bu makineden · port kurulumda atanır → 5432" || len(sheet.Services[0].Volumes) != 1 || !strings.HasPrefix(sheet.Services[0].Volumes[0], "Veri birimi pgdata → ") {
		t.Fatalf("%+v", sheet.Services)
	}
	if len(sheet.Requirements) != 1 || sheet.Requirements[0].Label != "Docker" || !sheet.Requirements[0].Met {
		t.Fatalf("%+v", sheet.Requirements)
	}
	// Docker yoksa durum karşılanmadı ve ayrıntı yolsuz.
	h.platform.dockerErr = fmt.Errorf("dial unix %s/.orbstack/run/docker.sock: no such file", os.Getenv("HOME"))
	sheet, _ = h.svc.Sheet(h.ctx, "builtin", "agentshell/postgres", "")
	if sheet.Requirements[0].Met || strings.Contains(sheet.Requirements[0].Detail, ".sock") {
		t.Errorf("%+v", sheet.Requirements)
	}
	// Katalog paketi: oluşturulacak komutlar listelenir (keyfi kabuk komutları).
	manifest := "apiVersion: agentshell.dev/v1\nkind: Package\nname: acme/tools\nversion: 1.0.0\ntitle: Araçlar\nprovides:\n  - type: catalog\n    id: tools\n    bundle: catalog.json\n"
	h.addPackage("tools", map[string]string{"agentshell-package.yaml": manifest, "catalog.json": `{"commands":[{"name":"Temizle","command":"rm -rf build"}]}`})
	sheet, _ = h.svc.Sheet(h.ctx, "local", "acme/tools", "")
	if len(sheet.Commands) != 1 || sheet.Commands[0].Command != "rm -rf build" {
		t.Errorf("%+v", sheet.Commands)
	}
	if _, err = h.svc.Sheet(h.ctx, "local", "acme/yok", ""); err == nil {
		t.Error("olmayan paket hata olmalı")
	}
}

func TestDescribePortAndVolumeAreHumanAndNeverPrintNil(t *testing.T) {
	ports := map[string]any{
		"127.0.0.1::5432":       "Yalnız bu makineden · port kurulumda atanır → 5432",
		"127.0.0.1:8080:80/tcp": "Yalnız bu makineden · 8080 → 80",
		"5432":                  "Ağdaki herkese açık · port kurulumda atanır → 5432",
		"0.0.0.0:9000:9000":     "Ağdaki herkese açık · 9000 → 9000",
		"8080:80":               "Ağdaki herkese açık · 8080 → 80",
	}
	for input, want := range ports {
		if got := describePort(input); got != want {
			t.Errorf("%q: %q != %q", input, got, want)
		}
	}
	long := []struct {
		in   map[string]any
		want string
	}{
		{map[string]any{"host_ip": "127.0.0.1", "target": 5432}, "Yalnız bu makineden · port kurulumda atanır → 5432"},
		{map[string]any{"host_ip": "127.0.0.1", "published": 8080, "target": 80}, "Yalnız bu makineden · 8080 → 80"},
		{map[string]any{"target": 80}, "Ağdaki herkese açık · port kurulumda atanır → 80"},
		{map[string]any{"published": nil, "host_ip": nil, "target": nil}, "tanımsız port"},
	}
	for _, c := range long {
		got := describePort(c.in)
		if got != c.want || strings.Contains(got, "nil") {
			t.Errorf("%v: %q != %q", c.in, got, c.want)
		}
	}
	volumes := map[string]string{
		"pgdata:/var/lib/postgresql/data": "Veri birimi pgdata → /var/lib/postgresql/data",
		"/srv/x:/data":                    "Klasör /srv/x → /data",
		"~/x:/data":                       "Klasör ~/x → /data",
		"./x:/data":                       "Klasör ./x → /data",
		"/data":                           "Veri birimi (adsız) → /data",
	}
	for input, want := range volumes {
		if got := describeVolume(input); got != want {
			t.Errorf("%q: %q != %q", input, got, want)
		}
	}
	if got := describeVolume(map[string]any{"type": "volume", "source": "pgdata", "target": "/d"}); got != "Veri birimi pgdata → /d" {
		t.Error(got)
	}
	if got := describeVolume(map[string]any{"type": "bind", "source": "/srv/x", "target": "/d"}); got != "Klasör /srv/x → /d" {
		t.Error(got)
	}
	if got := describeVolume(map[string]any{"type": "tmpfs", "target": "/d"}); got != "Veri birimi (adsız) → /d" || strings.Contains(got, "nil") {
		t.Error(got)
	}
	if got := describeVolume(map[string]any{"target": nil}); strings.Contains(got, "nil") {
		t.Error(got)
	}
}

func TestSearchDropsAnInvalidIconButKeepsKnownOnes(t *testing.T) {
	h := newHarness(t)
	base := "apiVersion: agentshell.dev/v1\nkind: Package\nname: acme/%s\nversion: 1.0.0\ntitle: T\nicon: %s\nprovides:\n  - type: catalog\n    id: b\n    bundle: catalog.json\n"
	for name, icon := range map[string]string{"proto": "__proto__", "known": "database", "escape": "../x.svg"} {
		h.addPackage(name, map[string]string{"agentshell-package.yaml": fmt.Sprintf(base, name, icon), "catalog.json": "{}"})
	}
	results, err := h.svc.cfg.Registry.Search(h.ctx, "", Filters{Source: "local"})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, r := range results {
		got[r.Name] = r.Icon
	}
	if got["acme/proto"] != "" || got["acme/escape"] != "" || got["acme/known"] != "database" {
		t.Fatalf("%v", got)
	}
}
