package runtime

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/agentshell/agentshell/internal/agents"
	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/events"
	"github.com/agentshell/agentshell/internal/platform"
	"github.com/agentshell/agentshell/internal/store"
)

var ErrAlreadyRunning = errors.New("command is already running")

// ErrConnectorRun bağlayıcı süreçlerinin Run kaydından yeniden başlatılamayacağını ya da komuta çevrilemeyeceğini söyler: bunlar yalnız bağlayıcı yöneticisince yönetilir.
var ErrConnectorRun = errors.New("Bağlayıcı süreçleri bağlayıcı sayfasından yönetilir")

type NeededStack struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	UpCount       int    `json:"up_count"`
	TotalCount    int    `json:"total_count"`
	WaitTimeoutMS int    `json:"wait_timeout_ms"`
}

type ErrPrerequisites struct {
	Needed []NeededStack
}

func (e *ErrPrerequisites) Error() string {
	return "prerequisite stacks are not ready"
}

type Config struct {
	// Notify macOS bildirimi yerine çağrılır (testler).
	Notify              func(Notice)
	DataDir             string
	StopGrace           time.Duration
	PollInterval        time.Duration
	ExternalPortTimeout time.Duration
	// DockerSocket ve DockerBinary testler içindir: doluysa Docker soketi keşfedilmez / docker ikilisi aranmaz.
	DockerSocket string
	DockerBinary string
	// Confirm tarayıcı tanıtma sorusunu Mac'te sormak yerine çağrılır (testler).
	Confirm func(ctx context.Context, text string) bool
	// AgentSelfAddr AgentShell'in kendi dinleme adresidir (host:port); kendi paneline giden tarayıcı çağrıları faaliyet sayılır.
	AgentSelfAddr string
	// AgentGit testler için git çağrısını değiştirir; boşsa gerçek git çalışır.
	AgentGit func(dir string, args ...string) (string, error)
	// DiskLowBytes altında panel uyarır, DiskCriticalBytes altında yeni Run başlatılmaz.
	// Sıfır değer varsayılanı (10 GiB / 3 GiB) kullanır.
	DiskLowBytes      uint64
	DiskCriticalBytes uint64
	// Aşağıdakiler yalnız testler içindir: izleyiciyi kapatır, geri çekilme adımlarını ve grace zamanlayıcısını kısaltır;
	// boş alan okumasını değiştirir ve gözlemin diske yazılma aralığını kısaltır.
	dockerNoWatcher bool
	dockerBackoff   []time.Duration
	dockerTick      time.Duration
	freeSpace       func(path string) (free, total uint64, err error)
	persistEvery    time.Duration
	agentPaused     bool
	// agentTitleWatch ve agentReadFacts yalnız testler içindir: başlık izleyicisinin aralığını ve konuşma dosyası okuyucusunu değiştirir.
	agentTitleWatch time.Duration
	agentReadFacts  func(path string) (title, source, model string)
}

// observationPersistEvery CPU ve bellek değişimlerinin en geç bu aralıkla diske yazılmasını sağlar.
const observationPersistEvery = 30 * time.Second

// persistedObservation bir Run'ın en son diske yazılan gözleminin özetidir.
type persistedObservation struct {
	pids      string
	listeners string
	readiness domain.Readiness
	writtenAt time.Time
}

type Manager struct {
	inbox   loungeInbox
	lessons lessonState
	waker   *waker
	checker FollowUpChecker
	// followUpKick zamanlayıcıyı beklemeden uyandırır; checking süren kontrollerin sohbetleridir.
	followUpKick chan struct{}
	// nudgedAt cevapsız soruların son hatırlatılma zamanıdır; yalnız takip döngüsü kullanır.
	nudgedAt time.Time
	// slackMu Slack gönderimlerinin denetimini ve kaydını sıraya koyar.
	slackMu sync.Mutex
	// chatSources bu makinedeki sohbetleri verir (SetChatSources).
	chatSources atomic.Pointer[ChatSources]
	// alarms ajanların kendilerine kurduğu hatırlatmaları konuşma dosyalarından okur.
	alarms        *agents.AlarmReader
	stopFollowUps context.CancelFunc
	notifiers     notifiers
	permissions   permissions
	watchers      watchers
	flows         flows
	usage         usageState
	checking      sync.Map
	store         *store.Store
	bus           *events.Bus
	cfg           Config
	mu            sync.Mutex
	commandMu     sync.Mutex
	// restartingPorts yığın yeniden başlatmasının ayırdığı portlardır; commandMu korur.
	restartingPorts map[int]int
	// closing kapanışın başladığını söyler; closingMu korur. Ayrı kilittir: commandMu'yu compose up'ı 10 dakikaya dek
	// bekleyen docker başlatması tutabilir ve o görevi Close durdurur. Kilit sırası commandMu, closingMu, mu.
	closingMu sync.Mutex
	closing   bool
	// stateMu oturum durumunun tek yazım kapısıdır: hook işçisi (applyState) ve sohbet çalıştırıcısı (SetChatState) bu kilitle sıralanır; chatApproval çalıştırıcının
	// onay beklediği oturumlardır (hook olayları bu durumu ezmez).
	stateMu      sync.Mutex
	chatApproval map[string]bool
	cmds         map[string]*exec.Cmd
	stopping     map[string]bool
	forceKilled  map[string]bool
	docker       dockerDriver
	// packageEnv pazar yeri örneklerinin bağlantı çıktılarını çözer (package_env); SetPackageEnvResolver ile bağlanır.
	packageEnv      PackageEnvResolver
	secretsProvider func() []string
	closeHooks      []func()
	packageSecrets  PackageSecretsResolver
	packageEnvMu    sync.RWMutex
	disk            diskMonitor
	// observed her Run'ın diske yazılan son gözlemini tutar; observationWrites yazma sayısıdır (testler okur).
	observedMu        sync.Mutex
	observed          map[string]persistedObservation
	observationWrites atomic.Int64
	ctx               context.Context
	cancel            context.CancelFunc
	closeOnce         sync.Once
	agent             *agentIngest
}

func NewManager(s *store.Store, b *events.Bus, cfg Config) *Manager {
	if cfg.StopGrace <= 0 {
		cfg.StopGrace = 5 * time.Second
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = 2 * time.Second
	}
	if cfg.ExternalPortTimeout <= 0 {
		cfg.ExternalPortTimeout = 10 * time.Second
	}
	if cfg.DiskLowBytes == 0 {
		cfg.DiskLowBytes = defaultDiskLowBytes
	}
	if cfg.DiskCriticalBytes == 0 {
		cfg.DiskCriticalBytes = defaultDiskCriticalBytes
	}
	if cfg.persistEvery <= 0 {
		cfg.persistEvery = observationPersistEvery
	}
	ctx, cancel := context.WithCancel(context.Background())
	m := &Manager{store: s, bus: b, cfg: cfg, cmds: map[string]*exec.Cmd{}, stopping: map[string]bool{}, forceKilled: map[string]bool{}, observed: map[string]persistedObservation{}, restartingPorts: map[int]int{}, ctx: ctx, cancel: cancel, alarms: agents.NewAlarmReader()}
	m.agent = newAgentIngest(m)
	m.checkDisk()
	m.reconcile()
	go m.poll()
	go m.agent.run()
	go m.watchApprovals()
	go m.watchReminders()
	go m.watchDigest()
	if !cfg.dockerNoWatcher {
		m.docker.watchStopped = make(chan struct{})
		go m.watchDocker()
	}
	return m
}

// Done çalışma zamanı kapanınca kapanır: açık olay akışları sunucunun kapanışını bekletmesin, istemci yeni sunucuya hemen bağlansın.
func (m *Manager) Done() <-chan struct{} { return m.ctx.Done() }

func (m *Manager) Close() {
	m.closeOnce.Do(func() {
		if m.stopFollowUps != nil {
			m.stopFollowUps()
		}
		if m.usage.stop != nil {
			m.usage.stop()
		}
		m.packageEnvMu.RLock()
		hooks := append([]func(){}, m.closeHooks...)
		m.packageEnvMu.RUnlock()
		for _, hook := range hooks {
			hook()
		}
		ctx := context.Background()
		// Süren worktree başlatması bitsin ve Run'ı aşağıdaki listeye girsin; sonrakiler closing'i görüp süreç doğurmaz.
		m.closingMu.Lock()
		m.closing = true
		m.closingMu.Unlock()
		runs, _ := m.store.Runs(ctx, 1000)
		for i := range runs {
			// Docker Run'ları kapanışta durdurulmaz: container'lar çalışmaya devam eder ve
			// sonraki Runtime onları yeniden bağlar.
			if runs[i].Active() && runs[i].Shell != dockerShell {
				_, _ = m.stop(ctx, runs[i].ID, "AgentShell Runtime shutting down")
			}
		}
		deadline := time.Now().Add(m.cfg.StopGrace + time.Second)
		for time.Now().Before(deadline) {
			remaining := false
			for i := range runs {
				if runs[i].Shell == dockerShell {
					continue
				}
				current, err := m.store.Run(ctx, runs[i].ID)
				if err == nil && current.Active() {
					remaining = true
					break
				}
			}
			if !remaining {
				break
			}
			time.Sleep(25 * time.Millisecond)
		}
		m.cancel()
		m.agent.wait()
		if m.docker.watchStopped != nil {
			select {
			case <-m.docker.watchStopped:
			case <-time.After(3 * time.Second):
			}
		}
		m.closeAllDockerHandles()
	})
}
func (m *Manager) Store() *store.Store { return m.store }
func (m *Manager) Bus() *events.Bus    { return m.bus }

// FilesDir panelden mesajlara eklenen dosyaların klasörüdür.
func (m *Manager) FilesDir() string { return filepath.Join(m.cfg.DataDir, "files") }

func NewID(prefix string) string {
	var b [10]byte
	_, _ = rand.Read(b[:])
	return prefix + "_" + hex.EncodeToString(b[:])
}

func (m *Manager) Start(ctx context.Context, spec domain.StartSpec) (*domain.Run, error) {
	if strings.TrimSpace(spec.Command) == "" {
		return nil, errors.New("command is required")
	}
	if err := m.guardDisk(); err != nil {
		return nil, err
	}
	cwd, err := canonicalDir(spec.Cwd)
	if err != nil {
		return nil, err
	}
	for _, p := range spec.ExpectedPorts {
		if !platform.PortAvailable(p.Port) {
			return nil, fmt.Errorf("expected port %d is already in use", p.Port)
		}
	}
	shell := spec.Shell
	if shell == "" {
		shell = "/bin/sh"
	}
	if _, err = os.Stat(shell); err != nil {
		return nil, fmt.Errorf("shell: %w", err)
	}
	label := strings.TrimSpace(spec.Label)
	if label == "" {
		label = spec.Command
	}
	kind := spec.Kind
	if kind == "" {
		kind = "service"
	}
	source := spec.Source
	if source == "" {
		source = "user"
	}
	now := time.Now().UTC()
	r := &domain.Run{ID: NewID("run"), Label: label, Command: spec.Command, Cwd: cwd, Shell: shell, Kind: kind, Source: source, Status: domain.RunStarting, Readiness: domain.ReadinessUnknown, CreatedAt: now, ExpectedPorts: spec.ExpectedPorts, Env: spec.Env, CommandDefinitionID: spec.CommandDefinitionID, StackRunID: spec.StackRunID, ProjectID: spec.ProjectID, LifecycleAction: spec.LifecycleAction, CheckDefinitionID: spec.CheckDefinitionID, CheckOwnerType: spec.CheckOwnerType, CheckOwnerID: spec.CheckOwnerID, Argv: append([]string(nil), spec.Argv...), Worktree: spec.Worktree}
	// Deneme kurulumundan (package_test) doğan Run oluşturulurken işaretlenir: açıkça belirtilmişse ya da komut tanımı deneme etiketi taşıyorsa.
	r.Test = spec.Test || m.commandIsTest(ctx, spec.CommandDefinitionID)
	if len(spec.ExpectedPorts) > 0 {
		r.Readiness = domain.ReadinessWaiting
	}
	runDir := filepath.Join(m.cfg.DataDir, "runs", r.ID)
	if err = os.MkdirAll(runDir, 0o700); err != nil {
		return nil, err
	}
	r.StdoutPath = filepath.Join(runDir, "stdout.log")
	r.StderrPath = filepath.Join(runDir, "stderr.log")
	r.CombinedPath = filepath.Join(runDir, "combined.log")
	if err = m.store.SaveRun(ctx, r); err != nil {
		return nil, err
	}
	out, err := os.OpenFile(r.StdoutPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	errFile, e := os.OpenFile(r.StderrPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if e != nil {
		out.Close()
		return nil, e
	}
	combined, e := os.OpenFile(r.CombinedPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if e != nil {
		out.Close()
		errFile.Close()
		return nil, e
	}
	locked := &lockedWriter{w: combined}
	shellFlag := "-lc"
	cmd := exec.Command(shell, shellFlag, spec.Command)
	cmd.Dir = cwd
	cmd.Env = mergeEnv(spec.Env, spec.TransientEnv)
	if spec.CleanEnv {
		// Giriş kabuğu profilleri ana makine değişkenlerini (ör. API anahtarları) yeniden dışa aktarabilir: temiz ortamda -l kullanılmaz.
		cmd = exec.Command(shell, "-c", spec.Command)
		cmd.Dir = cwd
		cmd.Env = cleanEnv(spec.Env, spec.TransientEnv)
	}
	if len(spec.Argv) > 0 {
		// Kabuksuz çalıştırma (stdio bağlayıcıları): argümanlar kabuğa yorumlatılmaz.
		cmd = exec.Command(spec.Argv[0], spec.Argv[1:]...)
		cmd.Dir = cwd
		if spec.CleanEnv {
			cmd.Env = cleanEnv(spec.Env, spec.TransientEnv)
		} else {
			cmd.Env = mergeEnv(spec.Env, spec.TransientEnv)
		}
	}
	if len(spec.Stdin) > 0 {
		cmd.Stdin = bytes.NewReader(spec.Stdin)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var closers []io.Closer
	// Borulu kip: çocuğun stdin'i ve stdout'u *os.File çiftidir (exec ek goroutine açmaz, Wait boruda takılmaz); ebeveyn uçları Start dönünce spec.Pipes'a verilir.
	var childStdin, childStdout, parentStdin, parentStdout *os.File
	if spec.Pipes != nil {
		var pipeErr error
		if childStdin, parentStdin, pipeErr = os.Pipe(); pipeErr == nil {
			childStdout, parentStdout, pipeErr = pipeFlip()
		}
		if pipeErr != nil {
			out.Close()
			errFile.Close()
			combined.Close()
			return nil, pipeErr
		}
		cmd.Stdin = childStdin
	}
	stdoutSink, stderrSink := io.Writer(io.MultiWriter(out, locked)), io.Writer(io.MultiWriter(errFile, locked))
	// Bilinen gizli değerler (pazar yeri örneklerinin parolaları ve bağlantı çıktıları) süreç çıktısında maskelenir: kayda yazılmadan ve akıtılmadan önce.
	if patterns := maskPatterns(m.secretValues()); len(patterns) > 0 {
		stdoutMask, stderrMask := newMaskWriter(stdoutSink, patterns), newMaskWriter(stderrSink, patterns)
		stdoutSink, stderrSink = stdoutMask, stderrMask
		closers = append(closers, stdoutMask, stderrMask)
	}
	cmd.Stdout = stdoutSink
	if spec.Pipes != nil {
		cmd.Stdout = childStdout // JSON-RPC kanalı: günlüğe yazılmaz
	}
	cmd.Stderr = stderrSink
	err = cmd.Start()
	if spec.Pipes != nil {
		_ = childStdin.Close()
		_ = childStdout.Close()
		if err != nil {
			_ = parentStdin.Close()
			_ = parentStdout.Close()
		} else {
			spec.Pipes.Stdin, spec.Pipes.Stdout = parentStdin, parentStdout
		}
	}
	if err != nil {
		out.Close()
		errFile.Close()
		combined.Close()
		end := time.Now().UTC()
		r.Status = domain.RunFailed
		r.EndedAt = &end
		r.StopReason = err.Error()
		_ = m.store.SaveRun(context.Background(), r)
		m.publish(*r)
		return r, err
	}
	started := time.Now().UTC()
	r.RootPID = cmd.Process.Pid
	r.ProcessGroupID = cmd.Process.Pid
	r.ProcessStartToken = platform.StartToken(ctx, r.RootPID)
	r.StartedAt = &started
	r.Status = domain.RunRunning
	if len(r.ExpectedPorts) == 0 {
		r.Readiness = domain.ReadinessReady
	}
	if err = m.store.SaveRun(ctx, r); err != nil {
		_ = syscall.Kill(-r.ProcessGroupID, syscall.SIGKILL)
		return nil, err
	}
	m.mu.Lock()
	m.cmds[r.ID] = cmd
	m.mu.Unlock()
	m.publish(*r)
	go m.wait(r.ID, cmd, append(closers, out, errFile, combined)...)
	if spec.RunTimeoutMS != nil && *spec.RunTimeoutMS > 0 {
		m.ScheduleTimeout(r.ID, time.Duration(*spec.RunTimeoutMS)*time.Millisecond)
	}
	return r, nil
}

// pipeFlip os.Pipe'ı (okuma, yazma) sırasıyla (çocuğun yazdığı uç, ebeveynin okuduğu uç) olarak döner: çocuk yazma ucunu, ebeveyn okuma ucunu tutar.
func pipeFlip() (child, parent *os.File, err error) {
	read, write, err := os.Pipe()
	return write, read, err
}

func (m *Manager) ScheduleTimeout(id string, d time.Duration) {
	if d <= 0 {
		return
	}
	go func() {
		select {
		case <-time.After(d):
			_, _ = m.stop(context.Background(), id, "run timeout exceeded")
		case <-m.ctx.Done():
		}
	}()
}

func (m *Manager) Wait(ctx context.Context, id, mode string, timeout time.Duration) (*domain.Run, error) {
	if mode == "" || mode == "spawn" {
		return m.store.Run(ctx, id)
	}
	if mode != "exit" && mode != "ready" {
		return nil, errors.New("wait_for must be spawn, exit, or ready")
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	for {
		r, e := m.store.Run(ctx, id)
		if e != nil {
			return nil, e
		}
		if mode == "exit" && !r.Active() {
			return r, nil
		}
		if mode == "ready" && (r.Readiness == domain.ReadinessReady || !r.Active()) {
			return r, nil
		}
		select {
		case <-ctx.Done():
			return r, nil
		case <-ticker.C:
		}
	}
}

type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (w *lockedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.w.Write(p)
}

func mergeEnv(groups ...map[string]string) []string {
	values := make(map[string]string)
	for _, item := range os.Environ() {
		if i := strings.IndexByte(item, '='); i > 0 {
			values[item[:i]] = item[i+1:]
		}
	}
	for _, extra := range groups {
		for k, v := range extra {
			if validEnvKey(k) {
				values[k] = v
			}
		}
	}
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	env := make([]string, 0, len(keys))
	for _, k := range keys {
		env = append(env, k+"="+values[k])
	}
	return env
}

// cleanEnvInherited temiz ortamın ana makineden aldığı tek değişkenlerdir (docker ikilisini bulmak ve Docker'a bağlanmak için).
var cleanEnvInherited = []string{"PATH", "HOME", "DOCKER_HOST", "DOCKER_CONTEXT"}

func cleanEnv(groups ...map[string]string) []string {
	values := map[string]string{}
	for _, key := range cleanEnvInherited {
		if value, ok := os.LookupEnv(key); ok {
			values[key] = value
		}
	}
	for _, extra := range groups {
		for k, v := range extra {
			if validEnvKey(k) {
				values[k] = v
			}
		}
	}
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	env := make([]string, 0, len(keys))
	for _, k := range keys {
		env = append(env, k+"="+values[k])
	}
	return env
}

func validEnvKey(k string) bool {
	if k == "" || strings.ContainsAny(k, "=\x00") {
		return false
	}
	return true
}
func canonicalDir(v string) (string, error) {
	if v == "" {
		v = "."
	}
	p, e := filepath.Abs(v)
	if e != nil {
		return "", e
	}
	if real, e2 := filepath.EvalSymlinks(p); e2 == nil {
		p = real
	}
	st, e := os.Stat(p)
	if e != nil {
		return "", fmt.Errorf("cwd: %w", e)
	}
	if !st.IsDir() {
		return "", errors.New("cwd is not a directory")
	}
	return p, nil
}

func (m *Manager) wait(id string, cmd *exec.Cmd, files ...io.Closer) {
	err := cmd.Wait()
	// A shell can exit after spawning children. The run owns the process group, so
	// keep supervising until every member is gone.
	for groupAlive(cmd.Process.Pid) {
		time.Sleep(100 * time.Millisecond)
	}
	for _, f := range files { // önce maske yazıcıları tutulan kuyruğu bırakır, sonra dosyalar kapanır
		_ = f.Close()
	}
	end := time.Now().UTC()
	code := 0
	if cmd.ProcessState != nil {
		code = cmd.ProcessState.ExitCode()
	}
	ctx := context.Background()
	m.mu.Lock()
	r, e := m.store.Run(ctx, id)
	if e != nil {
		delete(m.stopping, id)
		delete(m.forceKilled, id)
		delete(m.cmds, id)
		m.mu.Unlock()
		return
	}
	r.EndedAt = &end
	r.ExitCode = &code
	stopping := m.stopping[id]
	forceKilled := m.forceKilled[id]
	delete(m.stopping, id)
	delete(m.forceKilled, id)
	delete(m.cmds, id)
	if stopping {
		if forceKilled {
			r.Status = domain.RunKilled
		} else {
			r.Status = domain.RunStopped
		}
	} else if err != nil || code != 0 {
		r.Status = domain.RunFailed
	} else {
		r.Status = domain.RunCompleted
	}
	r.Readiness = domain.ReadinessUnknown
	_ = m.store.SaveRun(ctx, r)
	m.mu.Unlock()
	m.publish(*r)
}

func (m *Manager) Stop(ctx context.Context, id string) (*domain.Run, error) {
	return m.stop(ctx, id, "requested")
}
func (m *Manager) stop(ctx context.Context, id, reason string) (*domain.Run, error) {
	// Docker Run'ını durdurmak launcher'ın tüm container'larını durdurmaktır; process yolu uygulanmaz.
	if peek, peekErr := m.store.Run(ctx, id); peekErr == nil && peek.Active() && peek.Shell == dockerShell {
		return m.stopDockerRun(ctx, peek, reason)
	}
	m.mu.Lock()
	r, err := m.store.Run(ctx, id)
	if err != nil {
		m.mu.Unlock()
		return nil, err
	}
	if !r.Active() {
		m.mu.Unlock()
		return r, nil
	}
	if r.ProcessGroupID <= 0 || !groupAlive(r.ProcessGroupID) {
		end := time.Now().UTC()
		r.Status = domain.RunStopped
		r.Readiness = domain.ReadinessUnknown
		r.StopReason = reason
		r.EndedAt = &end
		if err = m.store.SaveRun(ctx, r); err != nil {
			m.mu.Unlock()
			return nil, err
		}
		delete(m.stopping, id)
		delete(m.forceKilled, id)
		delete(m.cmds, id)
		m.mu.Unlock()
		m.publish(*r)
		return r, nil
	}
	r.Status = domain.RunStopping
	r.StopReason = reason
	m.stopping[id] = true
	if err = m.store.SaveRun(ctx, r); err != nil {
		delete(m.stopping, id)
		m.mu.Unlock()
		return nil, err
	}
	m.mu.Unlock()
	m.publish(*r)
	if r.ProcessGroupID > 0 {
		_ = syscall.Kill(-r.ProcessGroupID, syscall.SIGTERM)
	}
	go func(runID string, pgid int) {
		select {
		case <-time.After(m.cfg.StopGrace):
			if groupAlive(pgid) {
				m.mu.Lock()
				m.forceKilled[runID] = true
				m.mu.Unlock()
				_ = syscall.Kill(-pgid, syscall.SIGKILL)
			}
		case <-m.ctx.Done():
		}
	}(id, r.ProcessGroupID)
	return r, nil
}

func groupAlive(pgid int) bool { return pgid > 0 && syscall.Kill(-pgid, 0) == nil }

func (m *Manager) Restart(ctx context.Context, id string) (*domain.Run, error) {
	old, err := m.store.Run(ctx, id)
	if err != nil {
		return nil, err
	}
	// Worktree çalışmaları ayrı yoldan yeniden başlar: bütün denetimler eski Run durdurulmadan önce yapılır.
	if old.Worktree != nil {
		return m.restartWorktreeRun(ctx, old)
	}
	// Docker Run'ının komutu bir özettir, çalıştırılamaz: yeniden başlatmak launcher'ı yeniden başlatır.
	if old.Shell == dockerShell && old.CommandDefinitionID != "" {
		return m.RestartCommand(ctx, old.CommandDefinitionID)
	}
	if old.CheckDefinitionID != "" {
		check, checkErr := m.store.Check(ctx, old.CheckDefinitionID)
		if checkErr != nil {
			return nil, checkErr
		}
		if old.Active() {
			_, _ = m.Stop(ctx, id)
			deadline := time.Now().Add(m.cfg.StopGrace + 2*time.Second)
			for time.Now().Before(deadline) {
				time.Sleep(50 * time.Millisecond)
				current, _ := m.store.Run(ctx, id)
				if current != nil && !current.Active() {
					break
				}
			}
		}
		run, restartErr := m.RunCheck(ctx, check, nil)
		if run != nil {
			run.RestartOfRunID = id
			_ = m.store.SaveRun(ctx, run)
		}
		return run, restartErr
	}
	// Bağlayıcı süreçleri yalnız bağlayıcı yöneticisince (bağlayıcı sayfasından) başlatılır ve yeniden başlatılır: Run kaydından yeniden çalıştırma yolu yoktur (Command yalnız gösterim dizgesidir).
	if old.Kind == "connector" {
		return nil, ErrConnectorRun
	}
	if old.CommandDefinitionID != "" {
		if command, commandErr := m.store.Command(ctx, old.CommandDefinitionID); commandErr == nil && len(command.Parameters) > 0 {
			return nil, errors.New("saved launcher requires runtime parameters; restart it through the command action")
		}
		// Sabit port denetimi, durdurma ve başlatma aynı kilit altındadır.
		m.commandMu.Lock()
		defer m.commandMu.Unlock()
		// Kilit beklenirken vazgeçilen istek, durdurma beklemesi boyunca kilidi tutmasın.
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		if command, commandErr := m.store.Command(ctx, old.CommandDefinitionID); commandErr == nil {
			if err = m.guardHeldPorts(ctx, command); err != nil {
				return nil, err
			}
		}
	}
	if old.Active() {
		_, _ = m.Stop(ctx, id)
		deadline := time.Now().Add(m.cfg.StopGrace + 2*time.Second)
		for time.Now().Before(deadline) {
			time.Sleep(50 * time.Millisecond)
			x, _ := m.store.Run(ctx, id)
			if x != nil && !x.Active() {
				break
			}
		}
	}
	r, err := m.Start(ctx, domain.StartSpec{Command: old.Command, Cwd: old.Cwd, Label: old.Label, Shell: old.Shell, Env: old.Env, ExpectedPorts: old.ExpectedPorts, Kind: old.Kind, Source: RunSource(ctx, old.Source), CommandDefinitionID: old.CommandDefinitionID, StackRunID: old.StackRunID, ProjectID: old.ProjectID, LifecycleAction: old.LifecycleAction, Argv: old.Argv})
	if r != nil {
		r.RestartOfRunID = id
		_ = m.store.SaveRun(ctx, r)
	}
	return r, err
}

func (m *Manager) StartCommand(ctx context.Context, id string, stackRunID string) (*domain.Run, error) {
	return m.StartCommandWithParameters(ctx, id, stackRunID, nil)
}

func (m *Manager) StartCommandWithParameters(ctx context.Context, id string, stackRunID string, values map[string]string) (*domain.Run, error) {
	m.commandMu.Lock()
	defer m.commandMu.Unlock()
	return m.startCommandLocked(ctx, id, stackRunID, values, nil)
}

func (m *Manager) startCommandFromStack(ctx context.Context, id string, stackRunID string, values, overlay map[string]string) (*domain.Run, error) {
	m.commandMu.Lock()
	defer m.commandMu.Unlock()
	return m.startCommandLocked(ctx, id, stackRunID, values, overlay)
}

func (m *Manager) startCommandLocked(ctx context.Context, id string, stackRunID string, values, overlay map[string]string) (*domain.Run, error) {
	c, err := m.store.Command(ctx, id)
	if err != nil {
		return nil, err
	}
	// Docker sürücüsü concurrency_policy ve lifecycle_mode'u kullanmaz.
	if c.Driver == domain.DriverDocker {
		return m.startDockerCommand(ctx, c, stackRunID, false)
	}
	active, err := m.store.ActiveRunsForCommand(ctx, id)
	if err != nil {
		return nil, err
	}
	policy := c.ConcurrencyPolicy
	if policy == "" {
		policy = "forbid"
	}
	if len(active) > 0 {
		switch policy {
		case "forbid":
			return &active[0], ErrAlreadyRunning
		case "replace":
			// Durdurmadan önce: reddedilen başlatma çalışan süreci kapatmasın.
			if err := m.guardHeldPorts(ctx, c); err != nil {
				return nil, err
			}
			for i := range active {
				_, _ = m.Stop(ctx, active[i].ID)
			}
			if err := m.waitCommandStopped(ctx, id); err != nil {
				return nil, err
			}
		case "allow":
		default:
			return nil, fmt.Errorf("invalid concurrency policy %q", policy)
		}
	}
	transientEnv, stdin, err := m.resolveCommandEnv(ctx, c, values)
	if err != nil {
		return nil, err
	}
	if lifecycleMode(c) == "external" {
		started, last, e := m.externalStarted(ctx, c.ID)
		if e != nil {
			return nil, e
		}
		if started {
			switch policy {
			case "forbid":
				return last, ErrAlreadyRunning
			case "replace":
				if err := m.guardHeldPorts(ctx, c); err != nil {
					return nil, err
				}
				return m.startLifecycleAction(ctx, c, restartCommand(c), "restart", stackRunID, transientEnv, stdin, overlay)
			}
		}
	}
	if err := m.guardHeldPorts(ctx, c); err != nil {
		return nil, err
	}
	return m.startLifecycleAction(ctx, c, c.Command, "start", stackRunID, transientEnv, stdin, overlay)
}
func (m *Manager) StopCommand(ctx context.Context, id string) ([]domain.Run, error) {
	m.commandMu.Lock()
	defer m.commandMu.Unlock()
	c, err := m.store.Command(ctx, id)
	if err != nil {
		return nil, err
	}
	runs, err := m.store.ActiveRunsForCommand(ctx, id)
	if err != nil {
		return nil, err
	}
	for i := range runs {
		r, e := m.Stop(ctx, runs[i].ID)
		if e != nil {
			return nil, e
		}
		runs[i] = *r
	}
	if c.Driver == domain.DriverDocker {
		return runs, nil
	}
	if lifecycleMode(c) == "external" {
		if len(runs) > 0 {
			if e := m.waitCommandStopped(ctx, id); e != nil {
				return nil, e
			}
		}
		r, e := m.startLifecycleAction(ctx, c, c.StopCommand, "stop", "", nil, nil, nil)
		if e != nil {
			return nil, e
		}
		runs = append(runs, *r)
	}
	return runs, nil
}
func (m *Manager) RestartCommand(ctx context.Context, id string) (*domain.Run, error) {
	return m.RestartCommandWithParameters(ctx, id, nil)
}

func (m *Manager) RestartCommandWithParameters(ctx context.Context, id string, values map[string]string) (*domain.Run, error) {
	m.commandMu.Lock()
	defer m.commandMu.Unlock()
	c, err := m.store.Command(ctx, id)
	if err != nil {
		return nil, err
	}
	if c.Driver == domain.DriverDocker {
		return m.restartDockerCommand(ctx, c)
	}
	transientEnv, stdin, err := m.resolveCommandEnv(ctx, c, values)
	if err != nil {
		return nil, err
	}
	if err = m.guardHeldPorts(ctx, c); err != nil {
		return nil, err
	}
	runs, err := m.store.ActiveRunsForCommand(ctx, id)
	if err != nil {
		return nil, err
	}
	for i := range runs {
		_, _ = m.Stop(ctx, runs[i].ID)
	}
	if lifecycleMode(c) == "external" {
		if len(runs) > 0 {
			if err := m.waitCommandStopped(ctx, id); err != nil {
				return nil, err
			}
		}
		return m.startLifecycleAction(ctx, c, restartCommand(c), "restart", "", transientEnv, stdin, nil)
	}
	return m.startCommandAfterStopLocked(ctx, id, transientEnv, stdin)
}

func lifecycleMode(c domain.CommandDefinition) string {
	if c.LifecycleMode == "external" {
		return "external"
	}
	return "managed"
}

func restartCommand(c domain.CommandDefinition) string {
	if strings.TrimSpace(c.RestartCommand) != "" {
		return c.RestartCommand
	}
	return "(" + c.StopCommand + ") && (" + c.Command + ")"
}

func (m *Manager) startLifecycleAction(ctx context.Context, c domain.CommandDefinition, command, action, stackRunID string, transientEnv map[string]string, stdin []byte, overlay map[string]string) (*domain.Run, error) {
	label := c.Name
	kind := c.Kind
	expected := c.ExpectedPorts
	if action == "stop" {
		label += " · Stop"
		kind = "task"
		expected = nil
	} else if action == "restart" {
		label += " · Restart"
	}
	env := overlayCommandEnv(c.Env, overlay)
	if lifecycleMode(c) == "external" {
		return m.startExternalLifecycleAction(ctx, c, command, action, label, kind, stackRunID, transientEnv, stdin, env)
	}
	return m.Start(ctx, domain.StartSpec{Command: command, Cwd: c.Cwd, Label: label, Shell: c.Shell, Env: env, ExpectedPorts: expected, Kind: kind, Source: RunSource(ctx, "catalog"), CommandDefinitionID: c.ID, StackRunID: stackRunID, ProjectID: c.ProjectID, LifecycleAction: action, TransientEnv: transientEnv, Stdin: stdin})
}

func overlayCommandEnv(base, overlay map[string]string) map[string]string {
	if len(overlay) == 0 {
		return base
	}
	out := make(map[string]string, len(base)+len(overlay))
	for key, value := range base {
		out[key] = value
	}
	for key, value := range overlay {
		out[key] = value
	}
	return out
}

func (m *Manager) startExternalLifecycleAction(ctx context.Context, c domain.CommandDefinition, command, action, label, kind, stackRunID string, transientEnv map[string]string, stdin []byte, env map[string]string) (*domain.Run, error) {
	verifications := snapshotExternalPorts(c.ExpectedPorts, action)
	// External lifecycle commands are allowed to encounter pre-existing ports;
	// those ports are recorded as such rather than rejected or attributed.
	r, err := m.Start(ctx, domain.StartSpec{Command: command, Cwd: c.Cwd, Label: label, Shell: c.Shell, Env: env, Kind: kind, Source: RunSource(ctx, "catalog"), CommandDefinitionID: c.ID, StackRunID: stackRunID, ProjectID: c.ProjectID, LifecycleAction: action, TransientEnv: transientEnv, Stdin: stdin})
	if r == nil {
		return nil, err
	}
	r.ExpectedPorts = append([]domain.ExpectedPort(nil), c.ExpectedPorts...)
	r.PortVerifications = verifications
	r.Readiness = domain.ReadinessUnknown
	m.mu.Lock()
	updateErr := m.store.UpdateRunPortVerifications(context.Background(), r.ID, r.ExpectedPorts, verifications)
	m.mu.Unlock()
	if updateErr != nil && err == nil {
		return r, updateErr
	}
	m.publish(*r)
	if err == nil && len(verifications) > 0 {
		go m.verifyExternalPorts(r.ID, action, r.ExpectedPorts, verifications)
	}
	return r, err
}

func snapshotExternalPorts(expected []domain.ExpectedPort, action string) []domain.PortVerification {
	now := time.Now().UTC()
	out := make([]domain.PortVerification, 0, len(expected))
	for _, port := range expected {
		open := platform.PortOpen(port.Port, port.Protocol)
		state := "closed"
		if open {
			state = "listening"
		}
		verification := domain.PortVerification{Port: port.Port, Name: port.Name, Protocol: port.Protocol, Service: port.Service, Before: state, Current: state, Status: "pending", CheckedAt: now}
		switch {
		case action == "stop" && !open:
			verification.After = "closed"
			verification.Status = "stopped"
			verification.Confidence = "high"
		case action != "stop" && open:
			verification.After = "listening"
			verification.Status = "preexisting"
		}
		out = append(out, verification)
	}
	return out
}

func (m *Manager) verifyExternalPorts(runID, action string, expected []domain.ExpectedPort, verifications []domain.PortVerification) {
	deadline := time.Now().Add(m.cfg.ExternalPortTimeout)
	interval := m.cfg.PollInterval
	if interval < 50*time.Millisecond {
		interval = 50 * time.Millisecond
	}
	if interval > 250*time.Millisecond {
		interval = 250 * time.Millisecond
	}
	for {
		pending := false
		now := time.Now().UTC()
		for i := range verifications {
			if verifications[i].Status != "pending" {
				continue
			}
			open := platform.PortOpen(verifications[i].Port, verifications[i].Protocol)
			if action == "stop" && !open {
				verifications[i].After = "closed"
				verifications[i].Current = "closed"
				verifications[i].Status = "stopped"
				verifications[i].Confidence = "high"
				verifications[i].CheckedAt = now
			} else if action != "stop" && open {
				verifications[i].After = "listening"
				verifications[i].Current = "listening"
				verifications[i].Status = "verified"
				verifications[i].Confidence = "high"
				verifications[i].CheckedAt = now
			} else {
				pending = true
			}
		}
		if !pending || time.Now().After(deadline) {
			if pending {
				for i := range verifications {
					if verifications[i].Status != "pending" {
						continue
					}
					if action == "stop" {
						verifications[i].After = "listening"
						verifications[i].Current = "listening"
						verifications[i].Status = "still_listening"
					} else {
						verifications[i].After = "closed"
						verifications[i].Current = "closed"
						verifications[i].Status = "unavailable"
					}
					verifications[i].CheckedAt = time.Now().UTC()
				}
			}
			m.saveExternalPortVerifications(runID, expected, verifications)
			return
		}
		select {
		case <-m.ctx.Done():
			return
		case <-time.After(interval):
		}
	}
}

func (m *Manager) saveExternalPortVerifications(runID string, expected []domain.ExpectedPort, verifications []domain.PortVerification) {
	ctx := context.Background()
	m.mu.Lock()
	err := m.store.UpdateRunPortVerifications(ctx, runID, expected, verifications)
	m.mu.Unlock()
	if err != nil {
		return
	}
	if current, err := m.store.Run(ctx, runID); err == nil {
		m.publish(*current)
	}
}

func (m *Manager) externalStarted(ctx context.Context, id string) (bool, *domain.Run, error) {
	runs, err := m.store.RunsForCommand(ctx, id, 100)
	if err != nil {
		return false, nil, err
	}
	for i := range runs {
		r := &runs[i]
		if r.LifecycleAction == "" || r.Worktree != nil {
			continue
		}
		switch r.LifecycleAction {
		case "stop":
			observation := domain.ObserveExternalRun(*r)
			return observation.State == "running" || observation.State == "checking" || (r.Status == domain.RunFailed && observation.State == "unknown"), r, nil
		case "start", "restart":
			observation := domain.ObserveExternalRun(*r)
			switch observation.State {
			case "running", "checking":
				return true, r, nil
			case "stopped":
				return false, r, nil
			default:
				return r.Status == domain.RunCompleted || r.Active(), r, nil
			}
		}
	}
	return false, nil, nil
}
func (m *Manager) waitCommandStopped(ctx context.Context, id string) error {
	deadline := time.Now().Add(m.cfg.StopGrace + 2*time.Second)
	for time.Now().Before(deadline) {
		a, _ := m.store.ActiveRunsForCommand(ctx, id)
		if len(a) == 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	return errors.New("timed out waiting for command to stop")
}
func (m *Manager) startCommandAfterStopLocked(ctx context.Context, id string, transientEnv map[string]string, stdin []byte) (*domain.Run, error) {
	if err := m.waitCommandStopped(ctx, id); err != nil {
		return nil, err
	}
	c, e := m.store.Command(ctx, id)
	if e != nil {
		return nil, e
	}
	return m.startLifecycleAction(ctx, c, c.Command, "start", "", transientEnv, stdin, nil)
}

func (m *Manager) RestartStack(ctx context.Context, id string) ([]domain.Run, error) {
	return m.RestartStackWithParameters(ctx, id, nil)
}

func (m *Manager) RestartStackWithParameters(ctx context.Context, id string, values map[string]map[string]string) ([]domain.Run, error) {
	return m.RestartStackWithPrerequisites(ctx, id, values, false, "")
}

func (m *Manager) RestartStackWithPrerequisites(ctx context.Context, id string, values map[string]map[string]string, startPrerequisites bool, environment string) ([]domain.Run, error) {
	stack, err := m.store.Stack(ctx, id)
	if err != nil {
		return nil, err
	}
	for _, member := range stack.Members {
		command, commandErr := m.store.Command(ctx, member.CommandID)
		if commandErr != nil {
			return nil, commandErr
		}
		if _, _, commandErr = domain.ResolveCommandParameters(command.Parameters, values[member.CommandID]); commandErr != nil {
			return nil, fmt.Errorf("%w: stack member %s: %v", domain.ErrInvalidCommandParameters, member.CommandID, commandErr)
		}
	}
	needed, err := m.unreadyPrerequisites(ctx, stack)
	if err != nil {
		return nil, err
	}
	if len(needed) > 0 && !startPrerequisites {
		return nil, &ErrPrerequisites{Needed: needed}
	}
	release, err := m.claimRestartPorts(ctx, stack, startPrerequisites)
	if err != nil {
		return nil, err
	}
	defer release()
	// Ön koşul yığınları ve kontroller durdurmadan ÖNCE tamamlanır: başlayamayacak bir yığın için çalışan servisler kapatılmaz.
	if err = m.startNeededStacks(ctx, needed); err != nil {
		return nil, err
	}
	if err = m.runStackGates(ctx, stack); err != nil {
		return nil, err
	}
	ctx = WithSkippedStackChecks(ctx) // aynı istekte ikinci kez koşmasın
	if _, err := m.StopStack(ctx, id); err != nil {
		return nil, err
	}
	for _, member := range stack.Members {
		// Çalışmaya devam eden keep üyesi beklenmez: durdurulmadı.
		if _, keeps := m.dockerKeptByStack(ctx, member.CommandID); keeps {
			continue
		}
		if err = m.waitCommandStopped(ctx, member.CommandID); err != nil {
			return nil, err
		}
	}
	return m.startStack(ctx, id, nil, values, startPrerequisites, environment)
}

func (m *Manager) StartStack(ctx context.Context, id string) ([]domain.Run, error) {
	return m.StartStackMembersWithParameters(ctx, id, nil, nil)
}

// StartStackMembers starts the selected subset and its transitive dependencies.
// Members in the same dependency wave start together for parallel stacks; a
// sequential stack starts one member at a time. A member only unlocks its
// dependents after its configured spawn, ready, or exit condition succeeds.
func (m *Manager) StartStackMembers(ctx context.Context, id string, commandIDs []string) ([]domain.Run, error) {
	return m.StartStackMembersWithParameters(ctx, id, commandIDs, nil)
}

func (m *Manager) StartStackMembersWithParameters(ctx context.Context, id string, commandIDs []string, values map[string]map[string]string) ([]domain.Run, error) {
	return m.startStack(ctx, id, commandIDs, values, false, "")
}

func (m *Manager) StartStackMembersWithPrerequisites(ctx context.Context, id string, commandIDs []string, values map[string]map[string]string, startPrerequisites bool, environment string) ([]domain.Run, error) {
	return m.startStack(ctx, id, commandIDs, values, startPrerequisites, environment)
}

func (m *Manager) startStackMembersOnly(ctx context.Context, id string, commandIDs []string, values map[string]map[string]string) ([]domain.Run, error) {
	s, err := m.store.Stack(ctx, id)
	if err != nil {
		return nil, err
	}
	members, err := stackMembersForStart(s, commandIDs)
	if err != nil {
		return nil, err
	}
	if err = m.runStackGates(ctx, s); err != nil {
		return nil, err
	}
	// Preflight every selected member so a missing/invalid value cannot leave a
	// stack partially started before the error is discovered.
	for _, member := range members {
		command, commandErr := m.store.Command(ctx, member.CommandID)
		if commandErr != nil {
			return nil, commandErr
		}
		active, activeErr := m.store.ActiveRunsForCommand(ctx, member.CommandID)
		if activeErr != nil {
			return nil, activeErr
		}
		if len(active) > 0 && command.ConcurrencyPolicy != "replace" && command.ConcurrencyPolicy != "allow" {
			continue
		}
		if lifecycleMode(command) == "external" && command.ConcurrencyPolicy != "replace" && command.ConcurrencyPolicy != "allow" {
			started, _, startedErr := m.externalStarted(ctx, command.ID)
			if startedErr != nil {
				return nil, startedErr
			}
			if started {
				continue
			}
		}
		if _, _, commandErr = domain.ResolveCommandParameters(command.Parameters, values[member.CommandID]); commandErr != nil {
			return nil, fmt.Errorf("%w: stack member %s: %v", domain.ErrInvalidCommandParameters, member.CommandID, commandErr)
		}
		// Yığın yarım başlamasın; kesin denetim her üyenin kilit altındaki başlatmasında yinelenir.
		if guardErr := m.guardHeldPorts(ctx, command); guardErr != nil {
			return nil, guardErr
		}
	}
	lib, libErr := m.store.EnvironmentLibrary(ctx)
	if libErr != nil {
		return nil, libErr
	}
	strategy := s.StartStrategy
	if strategy == "" {
		strategy = "parallel"
	}
	failurePolicy := s.FailurePolicy
	if failurePolicy == "" {
		failurePolicy = "continue"
	}
	stackRunID := NewID("stackrun")
	var out []domain.Run
	pending := make(map[string]domain.StackMember, len(members))
	for _, member := range members {
		pending[member.CommandID] = member
	}
	succeeded, failed := map[string]bool{}, map[string]bool{}
	for len(pending) > 0 {
		eligible := make([]domain.StackMember, 0, len(pending))
		for _, member := range members {
			if _, ok := pending[member.CommandID]; !ok {
				continue
			}
			blocked, ready := false, true
			for _, dependency := range member.DependsOn {
				if failed[dependency] {
					blocked = true
					break
				}
				if !succeeded[dependency] {
					ready = false
				}
			}
			if blocked {
				failed[member.CommandID] = true
				delete(pending, member.CommandID)
				continue
			}
			if ready {
				eligible = append(eligible, member)
				if strategy == "sequential" {
					break
				}
			}
		}
		if len(eligible) == 0 {
			if len(pending) == 0 {
				break
			}
			return out, fmt.Errorf("%w: stack dependency graph is cyclic or incomplete", store.ErrConflict)
		}

		type result struct {
			member domain.StackMember
			run    *domain.Run
			err    error
		}
		results := make([]result, 0, len(eligible))
		for _, member := range eligible {
			r, startErr := m.startCommandFromStack(ctx, member.CommandID, stackRunID, values[member.CommandID], domain.ResolveStackMemberEnv(lib, s.Environment, s.Env, member, nil))
			if r != nil {
				out = append(out, *r)
			}
			if errors.Is(startErr, ErrAlreadyRunning) {
				startErr = nil
			}
			results = append(results, result{member: member, run: r, err: startErr})
		}

		var waitGroup sync.WaitGroup
		for i := range results {
			if results[i].err != nil || results[i].run == nil {
				continue
			}
			waitGroup.Add(1)
			go func(item *result) {
				defer waitGroup.Done()
				item.err = m.waitStackMember(ctx, item.member, item.run)
			}(&results[i])
		}
		waitGroup.Wait()

		for _, item := range results {
			delete(pending, item.member.CommandID)
			if item.err == nil {
				succeeded[item.member.CommandID] = true
				continue
			}
			failed[item.member.CommandID] = true
			if failurePolicy != "continue" {
				return out, fmt.Errorf("stack member %s: %w", item.member.CommandID, item.err)
			}
		}
	}
	// Stack-level after_ready checks describe the complete environment. A
	// selected-member start may intentionally leave the stack partial, so it
	// must not claim the whole owner is ready.
	if len(failed) == 0 && commandIDs == nil {
		go m.runTriggeredChecks("stack", id, "after_ready")
	}
	return out, nil
}

func stackMembersForStart(s domain.Stack, commandIDs []string) ([]domain.StackMember, error) {
	byID := make(map[string]domain.StackMember, len(s.Members))
	for i, member := range s.Members {
		if member.WaitFor == "" {
			member.WaitFor = "spawn"
		}
		if member.WaitTimeoutMS <= 0 {
			member.WaitTimeoutMS = 30000
		}
		member.Position = i
		byID[member.CommandID] = member
	}
	selected := map[string]bool{}
	if commandIDs == nil {
		for id := range byID {
			selected[id] = true
		}
	} else {
		if len(commandIDs) == 0 {
			return nil, fmt.Errorf("%w: command_ids must not be empty", store.ErrConflict)
		}
		var include func(string) error
		include = func(commandID string) error {
			member, ok := byID[commandID]
			if !ok {
				return fmt.Errorf("%w: command %s is not a member of stack %s", store.ErrConflict, commandID, s.ID)
			}
			if selected[commandID] {
				return nil
			}
			selected[commandID] = true
			for _, dependency := range member.DependsOn {
				if err := include(dependency); err != nil {
					return err
				}
			}
			return nil
		}
		requested := map[string]bool{}
		for _, commandID := range commandIDs {
			if requested[commandID] {
				return nil, fmt.Errorf("%w: duplicate selected stack member %s", store.ErrConflict, commandID)
			}
			requested[commandID] = true
			if err := include(commandID); err != nil {
				return nil, err
			}
		}
	}
	out := make([]domain.StackMember, 0, len(selected))
	for _, member := range s.Members {
		if selected[member.CommandID] {
			normalized := byID[member.CommandID]
			normalized.DependsOn = filterSelectedDependencies(normalized.DependsOn, selected)
			out = append(out, normalized)
		}
	}
	return out, nil
}

func filterSelectedDependencies(dependencies []string, selected map[string]bool) []string {
	out := make([]string, 0, len(dependencies))
	for _, dependency := range dependencies {
		if selected[dependency] {
			out = append(out, dependency)
		}
	}
	return out
}

func (m *Manager) waitStackMember(ctx context.Context, member domain.StackMember, initial *domain.Run) error {
	if member.WaitFor == "" || member.WaitFor == "spawn" {
		return nil
	}
	timeout := time.Duration(member.WaitTimeoutMS) * time.Millisecond
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	current := initial
	for {
		done, err := stackMemberCondition(current, member.WaitFor)
		if done || err != nil {
			return err
		}
		select {
		case <-waitCtx.Done():
			return fmt.Errorf("wait_for=%s timed out after %s", member.WaitFor, timeout)
		case <-ticker.C:
			stored, loadErr := m.store.Run(waitCtx, initial.ID)
			if loadErr != nil {
				if errors.Is(loadErr, context.DeadlineExceeded) || errors.Is(loadErr, context.Canceled) {
					return fmt.Errorf("wait_for=%s timed out after %s", member.WaitFor, timeout)
				}
				return loadErr
			}
			current = stored
		}
	}
}

func stackMemberCondition(run *domain.Run, mode string) (bool, error) {
	if run == nil {
		return false, errors.New("member did not create or resolve a run")
	}
	if mode == "exit" {
		if run.Active() {
			return false, nil
		}
		if run.Status == domain.RunCompleted && (run.ExitCode == nil || *run.ExitCode == 0) {
			return true, nil
		}
		return false, fmt.Errorf("run %s exited with status %s", run.ID, run.Status)
	}
	if mode != "ready" {
		return false, fmt.Errorf("unsupported stack wait condition %q", mode)
	}
	if run.Readiness == domain.ReadinessReady {
		return true, nil
	}
	if run.LifecycleAction == "start" || run.LifecycleAction == "restart" {
		if len(run.PortVerifications) == 0 {
			if !run.Active() && run.Status != domain.RunCompleted {
				return false, fmt.Errorf("run %s exited before becoming ready", run.ID)
			}
			return false, nil
		}
		pending := false
		for _, verification := range run.PortVerifications {
			switch verification.Status {
			case "verified", "preexisting":
			case "pending":
				pending = true
			default:
				return false, fmt.Errorf("expected port %d is %s", verification.Port, verification.Status)
			}
		}
		return !pending, nil
	}
	if !run.Active() {
		return false, fmt.Errorf("run %s exited before becoming ready", run.ID)
	}
	return false, nil
}

// stackNoteShell yığın durdurma notu Run'larının Shell değeridir (süreci yoktur, tamamlanmış kayıttır).
const stackNoteShell = "native/stack"

// dockerKeptByStack launcher stop_policy=keep olan ve şu an çalışan bir docker launcher'ı ise adını ve true döner.
func (m *Manager) dockerKeptByStack(ctx context.Context, commandID string) (string, bool) {
	c, err := m.store.Command(ctx, commandID)
	if err != nil || c.Driver != domain.DriverDocker || c.Docker == nil || c.Docker.StopPolicy != domain.DockerStopPolicyKeep {
		return "", false
	}
	active, err := m.store.ActiveRunsForCommand(ctx, commandID)
	if err != nil || len(active) == 0 {
		return "", false
	}
	return c.Name, true
}

// recordStackStopNote atlanan keep üyelerini tamamlanmış küçük bir Run'ın günlüğüne yazar; kullanıcı yığın durunca
// neden bazı container'ların çalışmaya devam ettiğini Run geçmişinden görür.
func (m *Manager) recordStackStopNote(ctx context.Context, s domain.Stack, kept []string) (*domain.Run, error) {
	now := time.Now().UTC()
	zero := 0
	run := &domain.Run{ID: NewID("run"), Label: s.Name + " · Stop", Command: "stop stack " + s.Name, Cwd: m.cfg.DataDir, Shell: stackNoteShell, Kind: "task", Source: RunSource(ctx, "catalog"), Status: domain.RunCompleted, Readiness: domain.ReadinessUnknown, CreatedAt: now, StartedAt: &now, EndedAt: &now, ExitCode: &zero, StackRunID: NewID("stackrun"), ProjectID: s.ProjectID}
	runDir := filepath.Join(m.cfg.DataDir, "runs", run.ID)
	if err := os.MkdirAll(runDir, 0o700); err != nil {
		return nil, err
	}
	run.StdoutPath = filepath.Join(runDir, "stdout.log")
	run.StderrPath = filepath.Join(runDir, "stderr.log")
	run.CombinedPath = filepath.Join(runDir, "combined.log")
	var text strings.Builder
	for _, name := range kept {
		text.WriteString(name + " kept running (stop_policy=keep)\n")
	}
	for path, content := range map[string]string{run.StdoutPath: text.String(), run.StderrPath: "", run.CombinedPath: text.String()} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			return nil, err
		}
	}
	if err := m.store.SaveRun(ctx, run); err != nil {
		return nil, err
	}
	m.publish(*run)
	return run, nil
}

func (m *Manager) StopStack(ctx context.Context, id string) ([]domain.Run, error) {
	s, err := m.store.Stack(ctx, id)
	if err != nil {
		return nil, err
	}
	ordered, err := stackDependencyOrder(s.Members)
	if err != nil {
		return nil, err
	}
	var out []domain.Run
	var kept []string
	for i := len(ordered) - 1; i >= 0; i-- {
		// stop_policy=keep olan docker launcher'ı yığın durunca çalışmaya devam eder (ör. Vault: yeniden
		// başlatmak onu mühürler). Kartındaki Stop düğmesi onu yine durdurur.
		if name, keeps := m.dockerKeptByStack(ctx, ordered[i].CommandID); keeps {
			kept = append(kept, name)
			continue
		}
		r, e := m.StopCommand(ctx, ordered[i].CommandID)
		if e != nil {
			return out, e
		}
		out = append(out, r...)
	}
	if len(kept) > 0 {
		if note, noteErr := m.recordStackStopNote(ctx, s, kept); noteErr == nil {
			out = append(out, *note)
		}
	}
	return out, nil
}

func stackDependencyOrder(members []domain.StackMember) ([]domain.StackMember, error) {
	byID := make(map[string]domain.StackMember, len(members))
	for _, member := range members {
		byID[member.CommandID] = member
	}
	visited, visiting := map[string]bool{}, map[string]bool{}
	out := make([]domain.StackMember, 0, len(members))
	var visit func(string) error
	visit = func(id string) error {
		if visiting[id] {
			return fmt.Errorf("%w: stack dependency cycle includes command %s", store.ErrConflict, id)
		}
		if visited[id] {
			return nil
		}
		member, ok := byID[id]
		if !ok {
			return fmt.Errorf("%w: stack dependency references unknown command %s", store.ErrConflict, id)
		}
		visiting[id] = true
		for _, dependency := range member.DependsOn {
			if err := visit(dependency); err != nil {
				return err
			}
		}
		delete(visiting, id)
		visited[id] = true
		out = append(out, member)
		return nil
	}
	for _, member := range members {
		if err := visit(member.CommandID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (m *Manager) Log(ctx context.Context, id, stream string, tail int) (string, error) {
	r, e := m.store.Run(ctx, id)
	if e != nil {
		return "", e
	}
	path := r.CombinedPath
	switch stream {
	case "stdout":
		path = r.StdoutPath
	case "stderr":
		path = r.StderrPath
	case "combined", "":
	default:
		return "", errors.New("invalid stream")
	}
	return tailFile(path, tail)
}
func tailFile(path string, n int) (string, error) {
	if n <= 0 {
		n = 200
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	if info.Size() == 0 {
		return "", nil
	}
	const chunkSize int64 = 64 << 10
	position := info.Size()
	chunks := make([][]byte, 0, 2)
	totalBytes := 0
	newlines := 0
	for position > 0 {
		start := position - chunkSize
		if start < 0 {
			start = 0
		}
		chunk := make([]byte, position-start)
		if _, err = f.ReadAt(chunk, start); err != nil && !errors.Is(err, io.EOF) {
			return "", err
		}
		chunks = append(chunks, chunk)
		totalBytes += len(chunk)
		newlines += bytes.Count(chunk, []byte{'\n'})
		position = start
		if newlines > n {
			break
		}
	}
	data := make([]byte, totalBytes)
	offset := 0
	for i := len(chunks) - 1; i >= 0; i-- {
		offset += copy(data[offset:], chunks[i])
	}
	lines := strings.Split(string(data), "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if position > 0 && len(lines) > 0 {
		lines = lines[1:]
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n"), nil
}

func (m *Manager) poll() {
	t := time.NewTicker(m.cfg.PollInterval)
	defer t.Stop()
	for {
		select {
		case <-m.ctx.Done():
			return
		case <-t.C:
			m.checkDisk()
			m.observe()
		}
	}
}

// signature PID, listener ve hazır olma durumunu karşılaştırılabilir bir metne indirger.
func observationSignature(procs []domain.Process, listeners []domain.Listener) (pids, listens string) {
	ids := make([]int, 0, len(procs))
	for _, p := range procs {
		ids = append(ids, p.PID)
	}
	sort.Ints(ids)
	var b strings.Builder
	for _, id := range ids {
		fmt.Fprintf(&b, "%d,", id)
	}
	pids = b.String()
	keys := make([]string, 0, len(listeners))
	for _, l := range listeners {
		keys = append(keys, fmt.Sprintf("%d/%s/%s/%d", l.PID, l.Address, l.Transport, l.Port))
	}
	sort.Strings(keys)
	return pids, strings.Join(keys, ",")
}

// persistObservation gözlemi yalnız PID kümesi, listener'lar ya da hazır olma durumu değiştiyse
// ya da son yazımdan beri persistEvery geçtiyse diske yazar (CPU ve bellek bu aralıkla tazelenir). Yazdıysa true döner.
func (m *Manager) persistObservation(ctx context.Context, r *domain.Run) bool {
	pids, listens := observationSignature(r.Processes, r.Listeners)
	now := time.Now()
	m.observedMu.Lock()
	last, seen := m.observed[r.ID]
	unchanged := seen && last.pids == pids && last.listeners == listens && last.readiness == r.Readiness && now.Sub(last.writtenAt) < m.cfg.persistEvery
	if !unchanged {
		m.observed[r.ID] = persistedObservation{pids: pids, listeners: listens, readiness: r.Readiness, writtenAt: now}
	}
	m.observedMu.Unlock()
	if unchanged {
		return false
	}
	m.observationWrites.Add(1)
	_ = m.store.UpdateRunObservation(ctx, r)
	return true
}

// forgetObservations artık aktif olmayan Run'ların önbellek kayıtlarını siler.
func (m *Manager) forgetObservations(active map[string]bool) {
	m.observedMu.Lock()
	defer m.observedMu.Unlock()
	for id := range m.observed {
		if !active[id] {
			delete(m.observed, id)
		}
	}
}

// observeTimeout bir gözlemin en uzun süresidir. Yüklü makinede ps ve lsof birkaç saniye sürer.
const observeTimeout = 15 * time.Second

// observe çalışan Run'ların süreçlerini ve portlarını okur; hepsi için tek ps ve tek lsof yeter. Yarım kalan bir taramadan sonuç çıkarılmaz:
// yoksa makine yavaşlayınca ayaktaki servis portu kapanmış görünürdü.
func (m *Manager) observe() {
	ctx, cancel := context.WithTimeout(m.ctx, observeTimeout)
	defer cancel()
	runs, e := m.store.Runs(ctx, 500)
	if e != nil {
		return
	}
	observing, groups := map[string]bool{}, map[int]bool{}
	for i := range runs {
		if r := &runs[i]; r.Active() && r.Shell != dockerShell {
			observing[r.ID], groups[r.ProcessGroupID] = true, true
		}
	}
	processes, e := platform.ProcessGroups(ctx, groups)
	if e != nil {
		return
	}
	owned := map[int]bool{}
	for _, procs := range processes {
		for _, p := range procs {
			owned[p.PID] = true
		}
	}
	listening, e := platform.Listeners(ctx, owned)
	if e != nil {
		return
	}
	defer m.forgetObservations(observing)
	for i := range runs {
		r := &runs[i]
		// Docker Run'larının process'i yoktur; durumları sürücüden gelir.
		if !observing[r.ID] {
			continue
		}
		procs := processes[r.ProcessGroupID]
		pids := map[int]bool{}
		r.CPUPercent = 0
		r.MemoryBytes = 0
		for _, p := range procs {
			pids[p.PID] = true
			r.CPUPercent += p.CPUPercent
			r.MemoryBytes += p.MemoryBytes
		}
		var listeners []domain.Listener
		for _, l := range listening {
			if pids[l.PID] {
				listeners = append(listeners, l)
			}
		}
		for j := range listeners {
			listeners[j].RunID = r.ID
			listeners[j].RunLabel = r.Label
			for _, ep := range r.ExpectedPorts {
				if ep.Port == listeners[j].Port {
					listeners[j].Name = ep.Name
					listeners[j].Protocol = ep.Service
					if listeners[j].Protocol == "" {
						listeners[j].Protocol = ep.Protocol
					}
				}
			}
		}
		if r.Worktree != nil && m.stopIfHoldingPort(r, listeners) {
			continue
		}
		r.Processes = procs
		r.Listeners = listeners
		if len(r.ExpectedPorts) > 0 {
			ready := true
			for _, ep := range r.ExpectedPorts {
				found := false
				for _, l := range listeners {
					if l.Port == ep.Port {
						found = true
						break
					}
				}
				if !found {
					ready = false
					break
				}
			}
			if ready {
				r.Readiness = domain.ReadinessReady
			} else {
				r.Readiness = domain.ReadinessWaiting
			}
		}
		// Panel her "run" olayında bütün listeleri yeniden okur: değişmeyen gözlem yayımlanmaz.
		if m.persistObservation(ctx, r) {
			m.publish(*r)
		}
	}
	m.observeExternalPortHealth(runs)
}

func (m *Manager) observeExternalPortHealth(runs []domain.Run) {
	seen := map[string]bool{}
	for i := range runs {
		run := &runs[i]
		if run.CommandDefinitionID == "" || run.LifecycleAction == "" || run.Worktree != nil || seen[run.CommandDefinitionID] {
			continue
		}
		seen[run.CommandDefinitionID] = true
		if len(run.PortVerifications) == 0 {
			continue
		}
		changed := false
		for j := range run.PortVerifications {
			current := "closed"
			if platform.PortOpen(run.PortVerifications[j].Port, run.PortVerifications[j].Protocol) {
				current = "listening"
			}
			if run.PortVerifications[j].Current != current {
				run.PortVerifications[j].Current = current
				run.PortVerifications[j].CheckedAt = time.Now().UTC()
				changed = true
			}
		}
		if changed {
			m.saveExternalPortVerifications(run.ID, run.ExpectedPorts, run.PortVerifications)
		}
	}
}

func (m *Manager) reconcile() {
	ctx := context.Background()
	runs, e := m.store.Runs(ctx, 1000)
	if e != nil {
		return
	}
	for i := range runs {
		r := &runs[i]
		// Docker Run'larını izleyicinin ilk resync'i yeniden bağlar ya da kapatır; o zamana dek kayıtlı durumları kalır.
		if !r.Active() || r.Shell == dockerShell {
			continue
		}
		end := time.Now().UTC()
		if platform.Alive(r.RootPID, r.ProcessStartToken) {
			r.Status = domain.RunUnknown
			r.StopReason = "Runtime restarted; process is not supervised"
		} else {
			r.Status = domain.RunFailed
			r.StopReason = "process disappeared while the Runtime was offline"
			r.EndedAt = &end
		}
		r.Readiness = domain.ReadinessUnknown
		_ = m.store.SaveRun(ctx, r)
	}
}
func (m *Manager) publish(r domain.Run) {
	if m.bus != nil {
		m.bus.Publish(events.Event{Type: "run", Data: r})
	}
}

// commandIsTest komut tanımının deneme kurulumuna ait (deneme etiketli) olup olmadığını söyler.
func (m *Manager) commandIsTest(ctx context.Context, commandID string) bool {
	if commandID == "" {
		return false
	}
	command, err := m.store.Command(ctx, commandID)
	if err != nil {
		return false
	}
	return hasTestTag(command.Tags)
}

func hasTestTag(tags []string) bool {
	for _, tag := range tags {
		if tag == domain.TestLauncherTag {
			return true
		}
	}
	return false
}
