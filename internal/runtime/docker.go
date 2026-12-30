package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/agentshell/agentshell/internal/dockerapi"
	"github.com/agentshell/agentshell/internal/domain"
)

const (
	// dockerShell docker sürücülü Run'ların Shell değeridir; process yolu (reconcile, observe) bunları atlar.
	dockerShell         = "native/docker"
	dockerStopTimeout   = 10 * time.Second
	dockerCreateTimeout = 10 * time.Minute
)

// ErrDockerUnreachable hiçbir Docker soketi yanıt vermediğinde döner; metin denenen yolları listeler.
var ErrDockerUnreachable = errors.New("Docker is not reachable")

type dockerUnreachableError struct{ tried []string }

func (e *dockerUnreachableError) Error() string { return dockerapi.UnreachableMessage(e.tried) }

func (e *dockerUnreachableError) Is(target error) bool { return target == ErrDockerUnreachable }

// dockerDriver docker Run'larının Manager içindeki paylaşılan durumudur.
type dockerDriver struct {
	mu      sync.Mutex // client önbelleği ve handles
	client  *dockerapi.Client
	handles map[string]*dockerHandle
	// runMu docker Run'ının oku-değiştir-kaydet dizilerini sıralar; Docker API çağrıları sırasında tutulmaz.
	runMu sync.Mutex
	// resyncMu aynı anda tek resync (yeniden bağlama + sahiplenme) çalışmasını sağlar.
	resyncMu sync.Mutex
	// status ve statusKnown erişilebilirlik durumudur (mu altında); busy kendi eylemi süren launcher kimlikleridir.
	status      DockerStatus
	statusKnown bool
	busy        map[string]int
	// watchStopped izleyici goroutine'i bitince kapanır (Manager.Close bekler); izleyici yoksa nil'dir.
	watchStopped chan struct{}
}

// dockerHandle bir docker Run'ının log izleyicileridir; Run kapanınca ya da Manager kapanınca durdurulur.
type dockerHandle struct {
	cancel context.CancelFunc
	wg     sync.WaitGroup
	out    *dockerRunWriter
}

// dockerRunWriter Run'ın stdout ve combined dosyalarına tek mutex altında yazar; tüm izleyiciler bunu paylaşır.
type dockerRunWriter struct {
	mu       sync.Mutex
	stdout   *os.File
	combined *os.File
	// masks bilinen gizli değerlerin kalıplarıdır (Run oluşturulurken sabitlenir); konteyner günlüğü satırları kayda yazılmadan maskelenir.
	masks [][]byte
}

func (w *dockerRunWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	data := maskBytes(p, w.masks)
	if _, err := w.stdout.Write(data); err != nil {
		return 0, err
	}
	_, _ = w.combined.Write(data)
	return len(p), nil
}

func (w *dockerRunWriter) close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	_ = w.stdout.Close()
	_ = w.combined.Close()
}

// prefixWriter satır başına "[ad] " ekler; yarım satırları tamamlanana kadar tutar.
type prefixWriter struct {
	prefix string
	out    io.Writer
	buf    []byte
}

func (w *prefixWriter) Write(p []byte) (int, error) {
	w.buf = append(w.buf, p...)
	for {
		i := bytes.IndexByte(w.buf, '\n')
		if i < 0 {
			break
		}
		line := w.prefix + string(w.buf[:i+1])
		w.buf = w.buf[i+1:]
		if _, err := io.WriteString(w.out, line); err != nil {
			return 0, err
		}
	}
	return len(p), nil
}

func (w *prefixWriter) flush() {
	if len(w.buf) > 0 {
		_, _ = io.WriteString(w.out, w.prefix+string(w.buf)+"\n")
		w.buf = nil
	}
}

// dockerClient Docker soketini tembellikle bulur, önbelleğe alır ve yanıt vermeyi bırakırsa yeniden keşfeder.
// Config.DockerSocket doluysa (testler) keşif yapılmaz.
func (m *Manager) dockerClient(ctx context.Context) (*dockerapi.Client, error) {
	d := &m.docker
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.client != nil {
		if d.client.Ping(ctx) == nil {
			return d.client, nil
		}
		d.client = nil
	}
	if m.cfg.DockerSocket != "" {
		client := dockerapi.New(m.cfg.DockerSocket)
		if err := client.Ping(ctx); err != nil {
			return nil, &dockerUnreachableError{tried: []string{m.cfg.DockerSocket}}
		}
		d.client = client
		return client, nil
	}
	home, _ := os.UserHomeDir()
	socket, tried, err := dockerapi.Discover(ctx, os.Getenv, home)
	if err != nil {
		return nil, &dockerUnreachableError{tried: tried}
	}
	d.client = dockerapi.New(socket)
	return d.client, nil
}

func (m *Manager) dockerBinary() (string, error) {
	if m.cfg.DockerBinary != "" {
		return m.cfg.DockerBinary, nil
	}
	home, _ := os.UserHomeDir()
	return dockerapi.FindBinary(exec.LookPath, home)
}

// dockerMembers launcher'ın üye adlarını sırasıyla döner (compose servisleri ya da container adları).
func dockerMembers(c domain.CommandDefinition) []string {
	if c.Docker == nil {
		return nil
	}
	if len(c.Docker.ComposeServices) > 0 {
		return c.Docker.ComposeServices
	}
	return c.Docker.Containers
}

// dockerSummary Run'ın okunabilir komut özetidir: "docker: vault" / "docker: hotel-php, nginx".
func dockerSummary(c domain.CommandDefinition) string {
	return "docker: " + strings.Join(dockerMembers(c), ", ")
}

// dockerContainers launcher'a ait container'ları üye sırasıyla döner. Compose launcher'ı yalnız kendi
// compose_project etiketine ve hizmet etiketine uyanları alır (aynı hizmet adlı başka proje karışmaz);
// düz container'lar adla eşleşir. Bulunamayan üyeler sonuçta yer almaz.
func (m *Manager) dockerContainers(ctx context.Context, c domain.CommandDefinition) ([]dockerapi.ContainerInfo, error) {
	if c.Docker == nil {
		return nil, errors.New("docker block is required for the docker driver")
	}
	client, err := m.dockerClient(ctx)
	if err != nil {
		return nil, err
	}
	return m.dockerContainersWith(ctx, client, c)
}

func (m *Manager) dockerContainersWith(ctx context.Context, client *dockerapi.Client, c domain.CommandDefinition) ([]dockerapi.ContainerInfo, error) {
	var out []dockerapi.ContainerInfo
	if len(c.Docker.ComposeServices) > 0 {
		if c.Docker.ComposeProject == "" {
			return nil, errors.New("compose_project is not set for this launcher")
		}
		for _, service := range c.Docker.ComposeServices {
			found, err := client.List(ctx, map[string]string{dockerapi.ComposeProjectLabel: c.Docker.ComposeProject, dockerapi.ComposeServiceLabel: service}, nil)
			if err != nil {
				return nil, err
			}
			sort.Slice(found, func(i, j int) bool { return found[i].Name < found[j].Name })
			out = append(out, found...)
		}
		return out, nil
	}
	found, err := client.List(ctx, nil, c.Docker.Containers)
	if err != nil {
		return nil, err
	}
	for _, name := range c.Docker.Containers {
		for _, info := range found {
			if strings.TrimPrefix(info.Name, "/") == name {
				out = append(out, info)
			}
		}
	}
	return out, nil
}

// dockerMissing bulunamayan üyelerin adlarını döner.
func dockerMissing(c domain.CommandDefinition, infos []dockerapi.ContainerInfo) []string {
	var missing []string
	for _, member := range dockerMembers(c) {
		found := false
		for _, info := range infos {
			if info.Config.Labels[dockerapi.ComposeServiceLabel] == member && len(c.Docker.ComposeServices) > 0 {
				found = true
			}
			if len(c.Docker.Containers) > 0 && strings.TrimPrefix(info.Name, "/") == member {
				found = true
			}
		}
		if !found {
			missing = append(missing, member)
		}
	}
	return missing
}

func infoNames(infos []dockerapi.ContainerInfo) []string {
	names := make([]string, len(infos))
	for i, info := range infos {
		names[i] = strings.TrimPrefix(info.Name, "/")
	}
	return names
}

// inspectDockerStates verilen container'ları kimliğiyle yeniden okur; artık olmayan 'removed' sayılır.
func (m *Manager) inspectDockerStates(ctx context.Context, client *dockerapi.Client, previous []domain.ContainerState) []domain.ContainerState {
	states := make([]domain.ContainerState, 0, len(previous))
	for _, old := range previous {
		info, err := client.Inspect(ctx, old.ID)
		switch {
		case err == nil:
			states = append(states, info.ToState())
		case errors.Is(err, dockerapi.ErrNotFound):
			removed := old
			removed.State, removed.Health = "removed", "none"
			states = append(states, removed)
		default:
			states = append(states, old) // erişilemeyen container: son bilinen durum korunur
		}
	}
	return states
}

func applyDockerState(run *domain.Run, state domain.DockerRunState, containers []domain.ContainerState, now time.Time) {
	run.Containers = containers
	run.DockerNote = state.Note
	// Sahiplenilen Run'ın "dışarıdan başlatıldı" notu sonraki yenilemelerde de görünür kalır.
	if run.Source == "docker" {
		if run.DockerNote == "" {
			run.DockerNote = dockerAdoptedNote
		} else {
			run.DockerNote = dockerAdoptedNote + "; " + run.DockerNote
		}
	}
	if !state.Closed {
		run.Status, run.Readiness = domain.RunRunning, state.Readiness
		return
	}
	run.Status, run.Readiness = state.Status, domain.ReadinessUnknown
	if run.StopReason == "" {
		run.StopReason = state.StopReason
	}
	run.EndedAt = &now
}

// publishDockerRun okunan durum kayıttakinden farklıysa yayımlar: başka bir container'ın başlaması bile hepsini yeniden okutur, panel ise her olayda bütün
// listeleri yeniler.
func (m *Manager) publishDockerRun(before, after domain.Run) {
	was, _ := json.Marshal(before)
	is, _ := json.Marshal(after)
	if !bytes.Equal(was, is) {
		m.publish(after)
	}
}

func (m *Manager) startDockerCommand(ctx context.Context, c domain.CommandDefinition, stackRunID string, recreate bool) (*domain.Run, error) {
	if c.Driver != domain.DriverDocker {
		return nil, errors.New("launcher does not use the docker driver")
	}
	if err := domain.ValidateDockerCommand(c); err != nil {
		return nil, err
	}
	if err := m.guardDisk(); err != nil {
		return nil, err
	}
	active, err := m.store.ActiveRunsForCommand(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	if len(active) > 0 && !recreate {
		return &active[0], ErrAlreadyRunning
	}
	if err = m.guardHeldPorts(ctx, c); err != nil {
		return nil, err
	}
	client, err := m.dockerClient(ctx)
	if err != nil {
		return nil, err
	}
	if recreate {
		// compose eski container'ları siler: izleyici bu destroy olaylarını dış silme sanmamalı.
		defer m.markDockerBusy(c.ID)()
	}
	compose := len(c.Docker.ComposeServices) > 0
	began := time.Now()
	if compose {
		if creation, createErr := m.runComposeUp(ctx, client, c, stackRunID, recreate); createErr != nil {
			return creation, createErr
		}
	}
	infos, err := m.dockerContainersWith(ctx, client, c)
	if err != nil {
		return nil, err
	}
	if missing := dockerMissing(c, infos); len(missing) > 0 {
		if compose {
			return nil, fmt.Errorf("compose created no container for service %s in %s", missing[0], c.Cwd)
		}
		return nil, fmt.Errorf("container %s does not exist", missing[0])
	}
	if !compose {
		for _, info := range infos {
			if err = client.Start(ctx, strings.TrimPrefix(info.Name, "/")); err != nil {
				return nil, fmt.Errorf("start container %s: %w", strings.TrimPrefix(info.Name, "/"), err)
			}
		}
	}
	// Eski Run (yeniden oluşturma) yeni container'lar hazır olduktan sonra kapanır: compose container'ları değiştirir.
	for i := range active {
		m.closeDockerRun(ctx, active[i].ID, "recreated", domain.RunStopped)
	}
	previous := make([]domain.ContainerState, len(infos))
	for i, info := range infos {
		previous[i] = info.ToState()
	}
	states := m.inspectDockerStates(ctx, client, previous)
	return m.createDockerRun(ctx, client, c, stackRunID, infos, states, began, RunSource(ctx, "catalog"))
}

// runComposeUp compose up görevini normal bir task Run olarak çalıştırır ve çıkmasını bekler (en çok 10 dakika).
// Başarısızsa görevin Run'ını ve çıktısını içeren bir hata döner.
func (m *Manager) runComposeUp(ctx context.Context, client *dockerapi.Client, c domain.CommandDefinition, stackRunID string, recreate bool) (*domain.Run, error) {
	binary, err := m.dockerBinary()
	if err != nil {
		return nil, err
	}
	compose := dockerapi.Compose{Binary: binary, Socket: client.Socket(), CleanEnv: c.Docker.CleanEnv}
	line := compose.UpCommand(c.Docker.ComposeFiles, c.Docker.ComposeProfiles, c.Docker.ComposeServices, recreate)
	overlay := map[string]string{"DOCKER_HOST": "unix://" + client.Socket()}
	if c.Docker.CleanEnv {
		// Temiz ortamda docker ikilisinin yanındaki yardımcılar (docker-credential-*, compose eklentisi) bulunabilsin: ikilinin klasörü PATH'in başına eklenir.
		overlay["PATH"] = pathWithBinaryDir(binary, os.Getenv("PATH"))
	}
	env := overlayCommandEnv(c.Env, overlay)
	run, err := m.Start(ctx, domain.StartSpec{Command: line, Cwd: c.Cwd, Label: c.Name + " · Create", Shell: c.Shell, Env: env, Kind: "task", Source: RunSource(ctx, "catalog"), CommandDefinitionID: c.ID, StackRunID: stackRunID, ProjectID: c.ProjectID, CleanEnv: c.Docker.CleanEnv})
	if err != nil {
		return run, err
	}
	done, err := m.Wait(ctx, run.ID, "exit", dockerCreateTimeout)
	if err != nil {
		// İstek iptal edildi (ör. kurulum kaldırıldı): çalışan compose up görevi bırakılmaz; kalan konteynerleri çağıran compose down ile temizler.
		_, _ = m.stop(context.Background(), run.ID, "compose up cancelled")
		_, _ = m.Wait(context.Background(), run.ID, "exit", 10*time.Second)
		return run, err
	}
	if done.Active() {
		_, _ = m.stop(context.Background(), run.ID, "compose up timed out")
		return done, fmt.Errorf("compose up did not finish within %s", dockerCreateTimeout)
	}
	if done.Status != domain.RunCompleted {
		output, _ := m.Log(ctx, run.ID, "combined", 12)
		return done, fmt.Errorf("compose up failed: %s", strings.TrimSpace(output))
	}
	return done, nil
}

// createDockerRun uzun ömürlü servis Run'ını kaydeder ve her container için log izleyicisi başlatır.
func (m *Manager) createDockerRun(ctx context.Context, client *dockerapi.Client, c domain.CommandDefinition, stackRunID string, infos []dockerapi.ContainerInfo, states []domain.ContainerState, since time.Time, source string) (*domain.Run, error) {
	now := time.Now().UTC()
	run := &domain.Run{ID: NewID("run"), Label: c.Name, Command: dockerSummary(c), Cwd: c.Cwd, Shell: dockerShell, Kind: "service", Source: source, Status: domain.RunRunning, Readiness: domain.ReadinessUnknown, CreatedAt: now, StartedAt: &now, CommandDefinitionID: c.ID, StackRunID: stackRunID, ProjectID: c.ProjectID, LifecycleAction: "start", Test: hasTestTag(c.Tags)}
	runDir := filepath.Join(m.cfg.DataDir, "runs", run.ID)
	if err := os.MkdirAll(runDir, 0o700); err != nil {
		return nil, err
	}
	run.StdoutPath = filepath.Join(runDir, "stdout.log")
	run.StderrPath = filepath.Join(runDir, "stderr.log")
	run.CombinedPath = filepath.Join(runDir, "combined.log")
	out, err := openDockerRunWriter(run)
	if err != nil {
		return nil, err
	}
	out.masks = maskPatterns(m.secretValues())
	state := domain.DeriveDockerRunState(states, false, now)
	applyDockerState(run, state, states, now)
	m.docker.runMu.Lock()
	err = m.store.SaveRun(ctx, run)
	m.docker.runMu.Unlock()
	if err != nil {
		out.close()
		return nil, err
	}
	m.publish(*run)
	if state.Closed {
		out.close()
		return run, nil
	}
	m.startDockerFollowers(client, run.ID, out, infos, states, since)
	return run, nil
}

// startDockerFollowers her container için bir log izleyici başlatır. Birden fazla container varsa satırlar
// "[hizmet] " önekiyle yazılır.
func (m *Manager) startDockerFollowers(client *dockerapi.Client, runID string, out *dockerRunWriter, infos []dockerapi.ContainerInfo, states []domain.ContainerState, since time.Time) {
	ctx, cancel := context.WithCancel(m.ctx)
	handle := &dockerHandle{cancel: cancel, out: out}
	m.docker.mu.Lock()
	if m.docker.handles == nil {
		m.docker.handles = map[string]*dockerHandle{}
	}
	m.docker.handles[runID] = handle
	m.docker.mu.Unlock()
	prefixed := len(infos) > 1
	for i, info := range infos {
		name := states[i].Service
		if name == "" {
			name = states[i].Name
		}
		handle.wg.Add(1)
		go func() {
			defer handle.wg.Done()
			var writer io.Writer = out
			var prefixer *prefixWriter
			if prefixed {
				prefixer = &prefixWriter{prefix: "[" + name + "] ", out: out}
				writer = prefixer
			}
			err := client.Logs(ctx, info.ID, since, info.Config.Tty, writer)
			if prefixer != nil {
				prefixer.flush()
			}
			if err != nil && ctx.Err() == nil {
				_, _ = io.WriteString(out, "docker: log stream for "+name+" ended: "+err.Error()+"\n")
			}
		}()
	}
}

// closeDockerHandle Run'ın izleyicilerini durdurur, bitmelerini bekler ve dosyaları kapatır.
func (m *Manager) closeDockerHandle(runID string) {
	m.docker.mu.Lock()
	handle := m.docker.handles[runID]
	delete(m.docker.handles, runID)
	m.docker.mu.Unlock()
	if handle == nil {
		return
	}
	handle.cancel()
	handle.wg.Wait()
	handle.out.close()
}

// closeAllDockerHandles Manager kapanırken tüm izleyicileri durdurur (container'lara dokunmaz).
func (m *Manager) closeAllDockerHandles() {
	m.docker.mu.Lock()
	ids := make([]string, 0, len(m.docker.handles))
	for id := range m.docker.handles {
		ids = append(ids, id)
	}
	m.docker.mu.Unlock()
	for _, id := range ids {
		m.closeDockerHandle(id)
	}
}

// dockerFollowing Run için log izleyicisi olup olmadığını söyler.
func (m *Manager) dockerFollowing(runID string) (*dockerHandle, bool) {
	m.docker.mu.Lock()
	defer m.docker.mu.Unlock()
	handle, ok := m.docker.handles[runID]
	return handle, ok
}

// closeDockerRun Run'ı container'lara dokunmadan kapatır (ör. yeniden oluşturma ile değiştirildi).
func (m *Manager) closeDockerRun(ctx context.Context, runID, reason string, status domain.RunStatus) {
	m.docker.runMu.Lock()
	run, err := m.store.Run(ctx, runID)
	if err == nil && run.Active() {
		end := time.Now().UTC()
		run.Status, run.Readiness, run.StopReason, run.EndedAt = status, domain.ReadinessUnknown, reason, &end
		_ = m.store.SaveRun(ctx, run)
		m.docker.runMu.Unlock()
		m.publish(*run)
	} else {
		m.docker.runMu.Unlock()
	}
	m.closeDockerHandle(runID)
}

// refreshDockerRun Run'ın container'larını yeniden okur ve Run durumunu Docker'ın söylediğine göre günceller.
// Kendi eylemlerinden sonra çağrılır; olay izleyicisi (sonraki görev) de aynı yolu kullanır.
func (m *Manager) refreshDockerRun(ctx context.Context, runID string) (*domain.Run, error) {
	client, err := m.dockerClient(ctx)
	if err != nil {
		run, _ := m.store.Run(ctx, runID)
		return run, err
	}
	m.docker.runMu.Lock()
	run, err := m.store.Run(ctx, runID)
	if err != nil || !run.Active() {
		m.docker.runMu.Unlock()
		return run, err
	}
	before := *run
	states := m.inspectDockerStates(ctx, client, run.Containers)
	state := domain.DeriveDockerRunState(states, run.Status == domain.RunStopping, time.Now())
	applyDockerState(run, state, states, time.Now().UTC())
	err = m.store.SaveRun(ctx, run)
	m.docker.runMu.Unlock()
	if err != nil {
		return nil, err
	}
	m.publishDockerRun(before, *run)
	if state.Closed {
		m.closeDockerHandle(runID)
	}
	return run, nil
}

// stopDockerRun docker Run'ını durdurur: önce Run "stopping" olarak kaydedilir (dayanıklı niyet), sonra
// container'lar üye sırasının tersiyle durdurulur. Run'ı durdurmak launcher'ı durdurmakla aynıdır.
func (m *Manager) stopDockerRun(ctx context.Context, run *domain.Run, reason string) (*domain.Run, error) {
	d := &m.docker
	d.runMu.Lock()
	current, err := m.store.Run(ctx, run.ID)
	if err != nil {
		d.runMu.Unlock()
		return nil, err
	}
	if !current.Active() {
		d.runMu.Unlock()
		return current, nil
	}
	previousStatus, previousReason := current.Status, current.StopReason
	current.Status, current.StopReason = domain.RunStopping, reason
	err = m.store.SaveRun(ctx, current)
	d.runMu.Unlock()
	if err != nil {
		return nil, err
	}
	m.publish(*current)
	restore := func(note string) {
		d.runMu.Lock()
		latest, loadErr := m.store.Run(context.Background(), run.ID)
		if loadErr == nil {
			latest.Status, latest.StopReason, latest.DockerNote = previousStatus, previousReason, note
			_ = m.store.SaveRun(context.Background(), latest)
			current = latest
		}
		d.runMu.Unlock()
		m.publish(*current)
	}
	client, err := m.dockerClient(ctx)
	if err != nil {
		restore(err.Error())
		return nil, err
	}
	var failures []string
	for i := len(current.Containers) - 1; i >= 0; i-- {
		stopErr := client.Stop(ctx, current.Containers[i].ID, dockerStopTimeout)
		if stopErr != nil && !errors.Is(stopErr, dockerapi.ErrNotFound) {
			failures = append(failures, current.Containers[i].Name+": "+stopErr.Error())
		}
	}
	if len(failures) > 0 {
		restore("stop failed: " + strings.Join(failures, "; "))
		return current, fmt.Errorf("stop failed: %s", strings.Join(failures, "; "))
	}
	d.runMu.Lock()
	latest, err := m.store.Run(ctx, run.ID)
	if err != nil {
		d.runMu.Unlock()
		return nil, err
	}
	states := m.inspectDockerStates(ctx, client, latest.Containers)
	state := domain.DeriveDockerRunState(states, true, time.Now())
	if !state.Closed {
		d.runMu.Unlock()
		restore("stop requested but containers are still running")
		return current, errors.New("containers are still running after stop")
	}
	latest.StopReason = reason
	applyDockerState(latest, state, states, time.Now().UTC())
	err = m.store.SaveRun(ctx, latest)
	d.runMu.Unlock()
	if err != nil {
		return nil, err
	}
	m.publish(*latest)
	m.closeDockerHandle(run.ID)
	return latest, nil
}

// restartDockerCommand etkin Run'ın container'larını /restart ile yeniden başlatır; Run çalışmıyorsa launcher'ı başlatır.
func (m *Manager) restartDockerCommand(ctx context.Context, c domain.CommandDefinition) (*domain.Run, error) {
	active, err := m.store.ActiveRunsForCommand(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	var current *domain.Run
	for i := range active {
		if active[i].Shell == dockerShell {
			current = &active[i]
		}
	}
	if current == nil {
		return m.startDockerCommand(ctx, c, "", false)
	}
	client, err := m.dockerClient(ctx)
	if err != nil {
		return nil, err
	}
	if err = m.guardHeldPorts(ctx, c); err != nil {
		return nil, err
	}
	// Restart sırasındaki die/start olayları dış değişiklik değildir.
	defer m.markDockerBusy(c.ID)()
	for _, container := range current.Containers {
		if err = client.Restart(ctx, container.ID); err != nil {
			return current, fmt.Errorf("restart container %s: %w", container.Name, err)
		}
	}
	return m.refreshDockerRun(ctx, current.ID)
}

// RecreateCommand `docker compose up -d --no-deps --force-recreate` çalıştırır: compose yapılandırma değişikliğini
// bilerek uygular. Yalnız compose launcher'larında geçerlidir; önceki Run kapanır ve yenisi bağlanır.
func (m *Manager) RecreateCommand(ctx context.Context, id string) (*domain.Run, error) {
	m.commandMu.Lock()
	defer m.commandMu.Unlock()
	c, err := m.store.Command(ctx, id)
	if err != nil {
		return nil, err
	}
	if c.Driver != domain.DriverDocker || c.Docker == nil || len(c.Docker.ComposeServices) == 0 {
		return nil, errors.New("recreate applies only to docker launchers that use compose services")
	}
	return m.startDockerCommand(ctx, c, "", true)
}

// DockerComposeConfig cwd içindeki compose projesini `docker compose config` ile çözer.
func (m *Manager) DockerComposeConfig(ctx context.Context, cwd string, files, profiles []string) (dockerapi.ComposeProject, error) {
	binary, err := m.dockerBinary()
	if err != nil {
		return dockerapi.ComposeProject{}, err
	}
	socket := ""
	if client, clientErr := m.dockerClient(ctx); clientErr == nil {
		socket = client.Socket()
	}
	return dockerapi.Compose{Binary: binary, Socket: socket}.Config(ctx, cwd, files, profiles)
}

// pathWithBinaryDir PATH'in başına docker ikilisinin klasörünü ekler (zaten başta değilse).
func pathWithBinaryDir(binary, current string) string {
	dir := filepath.Dir(binary)
	if dir == "" || dir == "." {
		return current
	}
	for _, part := range filepath.SplitList(current) {
		if part == dir {
			return current
		}
	}
	if current == "" {
		return dir
	}
	return dir + string(os.PathListSeparator) + current
}
