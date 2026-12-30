package runtime

import (
	"context"
	"errors"
	"os"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/dockerapi"
	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/events"
)

const (
	dockerOfflineReason  = "stopped while the Runtime was offline"
	dockerAdoptedNote    = "started outside AgentShell"
	defaultDockerTick    = 30 * time.Second
	unreachableReasonTag = "Docker is not reachable"
)

// defaultDockerBackoff Docker'a erişilemediğinde yeniden deneme aralıklarıdır; son değer tavandır.
var defaultDockerBackoff = []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 30 * time.Second}

// watchedDockerActions Run durumunu yeniden okutan container olaylarıdır.
var watchedDockerActions = map[string]bool{"start": true, "die": true, "stop": true, "health_status": true, "destroy": true, "restart": true}

// DockerStatus Runtime'ın Docker'a erişilebilirliğidir; arayüz bunu bir bant olarak gösterir.
type DockerStatus struct {
	Reachable bool     `json:"reachable"`
	Socket    string   `json:"socket,omitempty"`
	Tried     []string `json:"tried,omitempty"`
	Error     string   `json:"error,omitempty"`
	// Checked ilk ping denemesinden sonra true olur; o zamana dek Reachable=false "bilinmiyor" demektir, "erişilemiyor" değil.
	Checked bool `json:"checked"`
}

// DockerStatus son bilinen erişilebilirlik durumunun kopyasını döner.
func (m *Manager) DockerStatus() DockerStatus {
	m.docker.mu.Lock()
	defer m.docker.mu.Unlock()
	status := m.docker.status
	status.Tried = append([]string(nil), status.Tried...)
	return status
}

// setDockerStatus durumu kaydeder; erişilebilirlik değiştiyse paneli yeniden yüklesin diye "catalog" olayı yayımlar.
// İlk belirleme de yayımlanır: ilk pingden önce yüklenen panel "denetlenmedi" görür ve bu olayla tazelenir.
func (m *Manager) setDockerStatus(next DockerStatus) {
	next.Checked = true
	m.docker.mu.Lock()
	changed := !m.docker.statusKnown || m.docker.status.Reachable != next.Reachable
	m.docker.status, m.docker.statusKnown = next, true
	m.docker.mu.Unlock()
	if changed && m.bus != nil {
		m.bus.Publish(events.Event{Type: "catalog", Data: map[string]any{"action": "docker.reachability", "entity": next}})
	}
}

func (m *Manager) dockerBackoffStep(attempt int) time.Duration {
	steps := m.cfg.dockerBackoff
	if len(steps) == 0 {
		steps = defaultDockerBackoff
	}
	if attempt >= len(steps) {
		attempt = len(steps) - 1
	}
	return steps[attempt]
}

func (m *Manager) sleepDocker(d time.Duration) {
	select {
	case <-time.After(d):
	case <-m.ctx.Done():
	}
}

// markDockerBusy bir launcher'ın kendi eylemi (yeniden başlatma, yeniden oluşturma) sürerken izleyicinin
// o launcher'ın olaylarını dış değişiklik sanmamasını sağlar. Dönen işlev kaydı kaldırır.
func (m *Manager) markDockerBusy(commandID string) func() {
	m.docker.mu.Lock()
	if m.docker.busy == nil {
		m.docker.busy = map[string]int{}
	}
	m.docker.busy[commandID]++
	m.docker.mu.Unlock()
	return func() {
		m.docker.mu.Lock()
		m.docker.busy[commandID]--
		if m.docker.busy[commandID] <= 0 {
			delete(m.docker.busy, commandID)
		}
		m.docker.mu.Unlock()
	}
}

func (m *Manager) dockerBusy(commandID string) bool {
	m.docker.mu.Lock()
	defer m.docker.mu.Unlock()
	return commandID != "" && m.docker.busy[commandID] > 0
}

// watchDocker Runtime boyunca tek bir goroutine'de Docker olaylarını izler. Docker'a ulaşamazsa geri çekilerek
// yeniden dener; ulaşınca (ve her akış kopmasından sonra) tam bir resync yapar. Olaylar resync'ten ÖNCE
// abone olunduğu için aradaki bir değişiklik kaçmaz.
func (m *Manager) watchDocker() {
	defer close(m.docker.watchStopped)
	attempt := 0
	for m.ctx.Err() == nil {
		client, err := m.dockerClient(m.ctx)
		if err != nil {
			m.dockerLost(err)
			m.sleepDocker(m.dockerBackoffStep(attempt))
			attempt++
			continue
		}
		m.setDockerStatus(DockerStatus{Reachable: true, Socket: client.Socket()})
		streamCtx, cancel := context.WithCancel(m.ctx)
		stream, errs := client.Events(streamCtx)
		_ = m.resyncDocker(m.ctx)
		attempt = 0
		m.consumeDockerEvents(streamCtx, stream, errs)
		cancel()
		if m.ctx.Err() != nil {
			return
		}
		if _, pingErr := m.dockerClient(m.ctx); pingErr != nil {
			m.dockerLost(pingErr)
		}
		m.sleepDocker(m.dockerBackoffStep(0))
	}
}

func (m *Manager) dockerLost(err error) {
	status := DockerStatus{Reachable: false, Error: err.Error()}
	var unreachable *dockerUnreachableError
	if errors.As(err, &unreachable) {
		status.Tried = unreachable.tried
	}
	m.setDockerStatus(status)
	m.markDockerUnknown(context.Background(), err.Error())
}

func (m *Manager) consumeDockerEvents(ctx context.Context, stream <-chan dockerapi.Event, errs <-chan error) {
	tick := m.cfg.dockerTick
	if tick <= 0 {
		tick = defaultDockerTick
	}
	ticker := time.NewTicker(tick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-stream:
			if !ok {
				return
			}
			m.handleDockerEvent(ctx, ev)
		case <-errs:
			return
		case <-ticker.C:
			m.refreshGraceRuns(ctx)
		}
	}
}

// liveDockerRuns hâlâ launcher'ı tutan docker Run'larını (etkin ya da Docker'a erişilemediği için unknown) döner.
func (m *Manager) liveDockerRuns(ctx context.Context) []domain.Run {
	runs, err := m.store.Runs(ctx, 1000)
	if err != nil {
		return nil
	}
	var live []domain.Run
	for _, run := range runs {
		if run.Shell == dockerShell && (run.Active() || run.Status == domain.RunUnknown) {
			live = append(live, run)
		}
	}
	return live
}

// handleDockerEvent olaydaki container'ı sahibi olan Run'a eşler ve Run'ı yeniden okutur. Sahipsiz bir container'ın
// başlaması, çalışan container'ı olan ama Run'ı olmayan bir launcher'ı sahiplenmek için resync tetikler.
func (m *Manager) handleDockerEvent(ctx context.Context, ev dockerapi.Event) {
	if !watchedDockerActions[ev.Action] || ev.ContainerID == "" {
		return
	}
	for _, run := range m.liveDockerRuns(ctx) {
		for _, container := range run.Containers {
			if !strings.HasPrefix(container.ID, ev.ContainerID) && !strings.HasPrefix(ev.ContainerID, container.ID) {
				continue
			}
			if run.Status == domain.RunUnknown || m.dockerBusy(run.CommandDefinitionID) {
				return
			}
			_, _ = m.refreshDockerRun(ctx, run.ID)
			return
		}
	}
	if ev.Action == "start" {
		_ = m.resyncDocker(ctx)
	}
}

// refreshGraceRuns yeniden başlatma süresi (grace) içindeki Run'ları yeniden türetir: süre dolunca Run kapanır.
func (m *Manager) refreshGraceRuns(ctx context.Context) {
	for _, run := range m.liveDockerRuns(ctx) {
		if !run.Active() || m.dockerBusy(run.CommandDefinitionID) {
			continue
		}
		for _, container := range run.Containers {
			recovering := container.State == "restarting"
			if (container.State == "exited" || container.State == "dead") && container.RestartPolicy != "" && container.RestartPolicy != "no" {
				recovering = true
			}
			if recovering {
				_, _ = m.refreshDockerRun(ctx, run.ID)
				break
			}
		}
	}
}

// markDockerUnknown Docker'a erişilemediğinde etkin docker Run'larını unknown yapar. Hiçbiri başarısız
// sayılmaz: container'ların ne olduğu bilinmiyor. Docker dönünce resync Run'ı geri alır ya da kapatır.
func (m *Manager) markDockerUnknown(ctx context.Context, message string) {
	for _, snapshot := range m.liveDockerRuns(ctx) {
		if !snapshot.Active() {
			continue
		}
		m.docker.runMu.Lock()
		run, err := m.store.Run(ctx, snapshot.ID)
		if err != nil || !run.Active() {
			m.docker.runMu.Unlock()
			continue
		}
		run.Status, run.Readiness, run.DockerNote, run.StopReason = domain.RunUnknown, domain.ReadinessUnknown, message, message
		_ = m.store.SaveRun(ctx, run)
		m.docker.runMu.Unlock()
		m.publish(*run)
		m.closeDockerHandle(run.ID)
	}
}

// AdoptDockerLaunchers resync'i arka planda çalıştırır. Bir docker launcher'ı kaydedildiğinde ya da dönüştürüldüğünde
// çağrılır: container'ları zaten çalışıyorsa Run hemen bağlanır, daemon açılışını ya da bir container başlangıcını
// beklemez. Docker'a ulaşılamıyorsa bir şey yapmaz; ulaşınca izleyicinin resync'i aynı işi yapar.
func (m *Manager) AdoptDockerLaunchers() {
	go func() { _ = m.resyncDocker(m.ctx) }()
}

// resyncDocker Docker'ın gerçek durumunu Run kayıtlarıyla eşitler: mevcut docker Run'larını yeniden bağlar ya da
// kapatır, Run'ı olmayan ama container'ları çalışan launcher'ları sahiplenir. Aynı anda tek resync çalışır.
func (m *Manager) resyncDocker(ctx context.Context) error {
	m.docker.resyncMu.Lock()
	defer m.docker.resyncMu.Unlock()
	client, err := m.dockerClient(ctx)
	if err != nil {
		return err
	}
	for _, run := range m.liveDockerRuns(ctx) {
		m.reattachDockerRun(ctx, client, run.ID)
	}
	m.adoptDockerContainers(ctx, client)
	return nil
}

// reattachDockerRun saklanan bir docker Run'ını Docker'ın şu anki durumuna göre sürdürür: unknown ise geri alır,
// container'lar çalışıyorsa log izleyicilerini yeniden bağlar, bittiyse kapatır.
func (m *Manager) reattachDockerRun(ctx context.Context, client *dockerapi.Client, runID string) {
	m.docker.runMu.Lock()
	run, err := m.store.Run(ctx, runID)
	if err != nil || (!run.Active() && run.Status != domain.RunUnknown) {
		m.docker.runMu.Unlock()
		return
	}
	before := *run
	if run.Status == domain.RunUnknown {
		run.Status = domain.RunRunning
		if strings.HasPrefix(run.StopReason, unreachableReasonTag) {
			run.StopReason = ""
		}
	}
	ownStop := run.Status == domain.RunStopping
	states := m.inspectDockerStates(ctx, client, run.Containers)
	now := time.Now()
	state := domain.DeriveDockerRunState(states, ownStop, now)
	if state.Closed && !ownStop && state.StopReason != "" && !strings.Contains(state.StopReason, "was removed") {
		// Çevrimdışıyken ne olduğunu bilmiyoruz: nedeni çıkış koduna değil çevrimdışılığa bağlarız.
		state.Status, state.StopReason = domain.RunStopped, dockerOfflineReason
	}
	applyDockerState(run, state, states, now.UTC())
	_ = m.store.SaveRun(ctx, run)
	m.docker.runMu.Unlock()
	m.publishDockerRun(before, *run)
	if state.Closed {
		m.closeDockerHandle(run.ID)
		return
	}
	m.attachDockerRun(ctx, client, run)
}

// attachDockerRun Run'ın çalışan container'ları için (yeniden) log izleyicisi başlatır; yalnız şu andan sonrasını izler.
func (m *Manager) attachDockerRun(ctx context.Context, client *dockerapi.Client, run *domain.Run) {
	m.closeDockerHandle(run.ID)
	var infos []dockerapi.ContainerInfo
	var states []domain.ContainerState
	for _, container := range run.Containers {
		info, err := client.Inspect(ctx, container.ID)
		if err != nil || !info.State.Running {
			continue
		}
		infos = append(infos, info)
		states = append(states, info.ToState())
	}
	if len(infos) == 0 {
		return
	}
	out, err := openDockerRunWriter(run)
	if err != nil {
		return
	}
	out.masks = maskPatterns(m.secretValues())
	m.startDockerFollowers(client, run.ID, out, infos, states, time.Now())
}

// adoptDockerContainers çalışan container'ları olan ama Run'ı olmayan docker launcher'larına bir Run bağlar.
// Hiçbir docker launcher'ına ait olmayan container'lar yok sayılır. Launcher'ın kendi başlatması sürüyorsa
// (commandMu dolu) o tur atlanır: Run'ı zaten o yaratacaktır.
func (m *Manager) adoptDockerContainers(ctx context.Context, client *dockerapi.Client) {
	commands, err := m.store.Commands(ctx)
	if err != nil {
		return
	}
	for _, c := range commands {
		if c.Driver != domain.DriverDocker || c.Docker == nil {
			continue
		}
		if !m.commandMu.TryLock() {
			continue
		}
		m.adoptLauncher(ctx, client, c)
		m.commandMu.Unlock()
	}
}

func (m *Manager) adoptLauncher(ctx context.Context, client *dockerapi.Client, c domain.CommandDefinition) {
	if live := m.liveDockerRunsForCommand(ctx, c.ID); len(live) > 0 {
		return
	}
	infos, err := m.dockerContainersWith(ctx, client, c)
	if err != nil {
		return
	}
	running := false
	states := make([]domain.ContainerState, len(infos))
	for i, info := range infos {
		states[i] = info.ToState()
		if info.State.Running {
			running = true
		}
	}
	if !running {
		return
	}
	_, _ = m.createDockerRun(ctx, client, c, "", infos, states, time.Now(), "docker")
}

func (m *Manager) liveDockerRunsForCommand(ctx context.Context, commandID string) []domain.Run {
	var out []domain.Run
	for _, run := range m.liveDockerRuns(ctx) {
		if run.CommandDefinitionID == commandID {
			out = append(out, run)
		}
	}
	return out
}

// openDockerRunWriter Run'ın stdout ve combined dosyalarını ekleme kipinde açar; stderr dosyası boş yaratılır.
func openDockerRunWriter(run *domain.Run) (*dockerRunWriter, error) {
	stdout, err := os.OpenFile(run.StdoutPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	combined, err := os.OpenFile(run.CombinedPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		_ = stdout.Close()
		return nil, err
	}
	if stderr, stderrErr := os.OpenFile(run.StderrPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); stderrErr == nil {
		_ = stderr.Close()
	}
	return &dockerRunWriter{stdout: stdout, combined: combined}, nil
}
