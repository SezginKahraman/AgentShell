package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/agentshell/agentshell/internal/agents"
	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/platform"
	"github.com/agentshell/agentshell/internal/store"
)

// ErrWorktree worktree çalışmasının neden başlatılamadığını saran hatadır; HTTP katmanı 409 döner.
var ErrWorktree = errors.New("worktree başlatılamadı")

// WorktreeInfo bir git worktree'sinin kök yolu ve dalıdır; detached HEAD'de dal yerine kısa commit yazılır.
type WorktreeInfo struct {
	Path   string `json:"path"`
	Branch string `json:"branch"`
	Main   bool   `json:"main"`
}

const (
	precheckTimeout     = 60 * time.Second
	precheckOutputLimit = 2000
)

// WorktreeStart bir worktree çalışmasının istek değerleridir.
type WorktreeStart struct {
	Path       string
	Upstreams  map[string]string // launcher kimliği -> run kimliği
	Parameters map[string]string
}

type gitRunner func(dir string, args ...string) (string, error)

func (m *Manager) git() gitRunner {
	if m.cfg.AgentGit != nil {
		return m.cfg.AgentGit
	}
	return agents.NewExecGitRunner()
}

// Worktrees launcher'ın deposundaki worktree'leri döner; ana checkout ilk sıradadır.
func (m *Manager) Worktrees(ctx context.Context, commandID string) ([]WorktreeInfo, error) {
	c, err := m.store.Command(ctx, commandID)
	if err != nil {
		return nil, err
	}
	return listWorktrees(m.git(), c.Cwd)
}

// StartWorktree launcher'ın ikinci kopyasını verilen worktree'den, kaydırılmış portlarla başlatır; ana çalışmaya dokunmaz.
// Aynı launcher ve worktree için etkin çalışma varsa concurrency_policy'ye bakılmadan o Run ve ErrAlreadyRunning döner.
func (m *Manager) StartWorktree(ctx context.Context, commandID string, in WorktreeStart) (*domain.Run, error) {
	c, err := m.store.Command(ctx, commandID)
	if err != nil {
		return nil, err
	}
	if err = requireWorktreeSpec(c); err != nil {
		return nil, err
	}
	transientEnv, stdin, err := m.resolveCommandEnv(ctx, c, in.Parameters)
	if err != nil {
		return nil, err
	}
	git := m.git()
	info, dir, err := resolveWorktree(git, c.Cwd, in.Path)
	if err != nil {
		return nil, err
	}
	// Precheck saniyeler sürebilir: diğer başlatmaları bekletmesin diye kilidin dışında koşar.
	if err = m.runPrecheck(ctx, c.Worktree.Precheck, dir, c.Env); err != nil {
		return nil, err
	}

	// Port ve ayrı değer seçimi ile Start aynı kilit altındadır: iki başlatma aynı adımı alamaz.
	m.commandMu.Lock()
	defer m.commandMu.Unlock()
	if err = m.requireWorktreeStartAllowed(c.Worktree.HeldPorts); err != nil {
		return nil, err
	}
	if err = m.requireUnchangedLauncher(ctx, c); err != nil {
		return nil, err
	}
	active, err := m.store.ActiveWorktreeRuns(ctx, "")
	if err != nil {
		return nil, err
	}
	for i := range active {
		if active[i].CommandDefinitionID == c.ID && active[i].Worktree.Path == info.Path {
			return &active[i], ErrAlreadyRunning
		}
	}
	if err = requireHeldPorts(c.Worktree.HeldPorts); err != nil {
		return nil, err
	}
	env := map[string]string{}
	maps.Copy(env, c.Env)
	upstreams, err := m.worktreeUpstreams(ctx, c.Worktree.Upstreams, in.Upstreams, env)
	if err != nil {
		return nil, err
	}
	reserved, err := m.reservedPorts(ctx, active)
	if err != nil {
		return nil, err
	}
	moved, err := pickWorktreePorts(c.Worktree.Ports, reserved, portOpen)
	if err != nil {
		return nil, err
	}
	separate, err := pickSeparate(c.Worktree.Separate, active)
	if err != nil {
		return nil, err
	}
	expected := make([]domain.ExpectedPort, len(moved))
	for i, port := range moved {
		// Doğrulama, taşınan her portun expected_ports içinde olduğunu garanti eder.
		expected[i] = c.ExpectedPorts[slices.IndexFunc(c.ExpectedPorts, func(e domain.ExpectedPort) bool { return e.Port == port.Base })]
		expected[i].Port = port.Port
		env[c.Worktree.Ports[i].Env] = strconv.Itoa(port.Port)
	}
	maps.Copy(env, separate)
	binDir, err := m.worktreeBinDir(c.ID, info.Path)
	if err != nil {
		return nil, err
	}
	env["AGENTSHELL_BIN_DIR"] = binDir
	record := domain.WorktreeRun{Path: info.Path, Branch: info.Branch, Ports: moved, Separate: separate, Upstreams: upstreams}
	dropWorktreeEnv(transientEnv, c, record, in.Parameters)
	// Disk dolu diye reddedilecek bir başlatma worktree'de iz bırakmasın.
	if err = m.guardDisk(); err != nil {
		return nil, err
	}
	unlink, err := linkWorktreeEnv(git, info.Path)
	if err != nil {
		return nil, err
	}
	release, err := m.holdSpawn()
	if err != nil {
		unlink()
		return nil, err
	}
	r, err := m.Start(ctx, domain.StartSpec{Command: c.Command, Cwd: dir, Label: worktreeLabel(c, info.Branch), Shell: c.Shell, Env: env, ExpectedPorts: expected, Kind: c.Kind, Source: RunSource(ctx, "catalog"), CommandDefinitionID: c.ID, ProjectID: c.ProjectID, LifecycleAction: "start", TransientEnv: transientEnv, Stdin: stdin, Worktree: &record})
	release()
	// Başlamayan çalışma için bu çağrının kurduğu bağlantı geride kalmaz.
	if err != nil {
		unlink()
	}
	return r, err
}

// restartWorktreeRun worktree çalışmasını aynı port, env ve worktree ile yeniden başlatır. Bütün denetimler eski Run
// durdurulmadan önce yapılır: reddedilen yeniden başlatma çalışan süreci olduğu gibi bırakır.
func (m *Manager) restartWorktreeRun(ctx context.Context, old *domain.Run) (*domain.Run, error) {
	c, err := m.store.Command(ctx, old.CommandDefinitionID)
	if err != nil {
		return nil, fmt.Errorf("%w: çalışmanın launcher'ı okunamadı: %w", ErrWorktree, err)
	}
	if err = requireWorktreeSpec(c); err != nil {
		return nil, err
	}
	// Launcher eylemine yönlendirmek ana servisi yeniden başlatırdı.
	if len(c.Parameters) > 0 {
		return nil, fmt.Errorf("%w: launcher başlatma parametresi istiyor; bu worktree çalışmasını durdurup worktree'den yeniden başlatın", ErrWorktree)
	}
	// Start'ın uyguladığı denetimin aynısı: eski Run durduktan sonra reddedilmesin.
	if _, err = canonicalDir(old.Cwd); err != nil {
		return nil, fmt.Errorf("%w: worktree dizini açılamadı: %w", ErrWorktree, err)
	}
	transientEnv, _, err := m.resolveCommandEnv(ctx, c, nil)
	if err != nil {
		return nil, err
	}
	// Dizindeki dal değişmiş olabilir: precheck yeniden koşar.
	if err = m.runPrecheck(ctx, c.Worktree.Precheck, old.Cwd, c.Env); err != nil {
		return nil, err
	}
	info, _, err := resolveWorktree(m.git(), c.Cwd, old.Worktree.Path)
	if err != nil {
		return nil, err
	}
	// .git dosyasını yitiren iç içe worktree üstteki ağaca çözülür: oradaki dal bu çalışmanın dalı değildir.
	if info.Path != old.Worktree.Path {
		return nil, fmt.Errorf("%w: %s artık ayrı bir worktree değil (%s olarak çözülüyor)", ErrWorktree, old.Worktree.Path, info.Path)
	}

	m.commandMu.Lock()
	defer m.commandMu.Unlock()
	if err = m.requireWorktreeStartAllowed(c.Worktree.HeldPorts); err != nil {
		return nil, err
	}
	if err = m.requireUnchangedLauncher(ctx, c); err != nil {
		return nil, err
	}
	// Kilit beklenirken Run bitmiş ya da yerine başkası başlamış olabilir.
	current, err := m.store.Run(ctx, old.ID)
	if err != nil {
		return nil, err
	}
	active, err := m.store.ActiveWorktreeRuns(ctx, "")
	if err != nil {
		return nil, err
	}
	others := slices.DeleteFunc(active, func(r domain.Run) bool { return r.ID == current.ID })
	for i := range others {
		if others[i].CommandDefinitionID == current.CommandDefinitionID && others[i].Worktree.Path == current.Worktree.Path {
			return &others[i], ErrAlreadyRunning
		}
	}
	// Yeniden başlatma istenirken çalışan Run kilit beklenirken durduysa biri onu durdurmuştur: geri açılmaz.
	if old.Active() && !current.Active() {
		return nil, fmt.Errorf("%w: bu çalışma yeniden başlatma beklerken durdu; isterseniz yeniden başlatın", ErrWorktree)
	}
	if err = requireHeldPorts(c.Worktree.HeldPorts); err != nil {
		return nil, err
	}
	// Çalışan Run'ın portlarının açık olması normaldir; biten Run'ınkiler arada başkasına geçmiş olabilir.
	if !current.Active() {
		reserved, reservedErr := m.reservedPorts(ctx, others)
		if reservedErr != nil {
			return nil, reservedErr
		}
		if err = requireFreeResources(*current.Worktree, reserved, others); err != nil {
			return nil, err
		}
	}
	if err = m.guardDisk(); err != nil {
		return nil, err
	}
	record := *current.Worktree
	record.Branch = info.Branch
	dropWorktreeEnv(transientEnv, c, record, nil)
	// Silinen .env bağlantısı eski Run durmadan yeniden kurulur: kurulamıyorsa servis çalışmaya devam eder.
	unlink, err := linkWorktreeEnv(m.git(), info.Path)
	if err != nil {
		return nil, err
	}
	// Bundan sonra isteğin iptali servisi kapalı bırakmamalı: eski Run durdurulursa yenisi de başlatılır.
	ctx = context.WithoutCancel(ctx)
	if current.Active() {
		if _, err = m.Stop(ctx, current.ID); err != nil {
			return nil, err
		}
		stopped, waitErr := m.Wait(ctx, current.ID, "exit", m.cfg.StopGrace+2*time.Second)
		if waitErr != nil {
			return nil, waitErr
		}
		if stopped.Active() {
			return nil, fmt.Errorf("%w: eski çalışma durmadı", ErrWorktree)
		}
	}
	// Durdurma beklenirken kilit tutulmaz (Close StopGrace beklemesin). Arada kapanış başladıysa başlatmamak doğrudur.
	release, err := m.holdSpawn()
	if err != nil {
		unlink()
		return nil, err
	}
	r, err := m.Start(ctx, domain.StartSpec{Command: current.Command, Cwd: current.Cwd, Label: worktreeLabel(c, record.Branch), Shell: current.Shell, Env: current.Env, ExpectedPorts: current.ExpectedPorts, Kind: current.Kind, Source: RunSource(ctx, current.Source), CommandDefinitionID: current.CommandDefinitionID, StackRunID: current.StackRunID, ProjectID: current.ProjectID, LifecycleAction: current.LifecycleAction, TransientEnv: transientEnv, Worktree: &record})
	release()
	if r != nil {
		// wait ile aynı kilit: hemen biten bir sürecin son durumu eski kopyayla ezilmez.
		m.mu.Lock()
		if saved, loadErr := m.store.Run(ctx, r.ID); loadErr == nil {
			saved.RestartOfRunID = current.ID
			if m.store.SaveRun(ctx, saved) == nil {
				r = saved
			}
		}
		m.mu.Unlock()
	}
	if err != nil {
		unlink()
	}
	return r, err
}

// linkWorktreeEnv worktree'nin .env bağlantısını ana checkout'tan kurar. Dönen işlev yalnız bu çağrının kurduğu
// bağlantıyı kaldırır.
func linkWorktreeEnv(git gitRunner, root string) (func(), error) {
	list, err := listWorktrees(git, root)
	if err != nil {
		return nil, err
	}
	mainRoot := ""
	if i := slices.IndexFunc(list, func(w WorktreeInfo) bool { return w.Main }); i >= 0 {
		mainRoot = list[i].Path
	}
	link := filepath.Join(root, ".env")
	_, before := os.Lstat(link)
	if err = linkEnvFile(git, mainRoot, root); err != nil {
		return nil, err
	}
	after, afterErr := os.Lstat(link)
	if errors.Is(before, fs.ErrNotExist) && afterErr == nil && after.Mode()&fs.ModeSymlink != 0 {
		return func() { _ = os.Remove(link) }, nil
	}
	return func() {}, nil
}

// requireWorktreeSpec launcher'da geçerli bir worktree bloğu ister. Katalog yeniden uygulaması launcher'ı docker ya da
// external yapıp bloğu yerinde bırakabildiği için doğrulama başlatırken de koşar.
func requireWorktreeSpec(c domain.CommandDefinition) error {
	if c.Worktree == nil {
		return fmt.Errorf("%w: %q launcher'ında worktree ayarı yok", ErrWorktree, c.Name)
	}
	if err := domain.ValidateWorktreeSpec(c); err != nil {
		return fmt.Errorf("%w: %w", ErrWorktree, err)
	}
	return nil
}

// requireUnchangedLauncher precheck sürerken launcher'ın silinmediğini ve değişmediğini doğrular: başta okunan kopya
// artık geçerli değilse ondan başlatılmaz.
func (m *Manager) requireUnchangedLauncher(ctx context.Context, read domain.CommandDefinition) error {
	saved, err := m.store.Command(ctx, read.ID)
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("%w: launcher bu sırada silindi; tekrar deneyin: %w", ErrWorktree, err)
	}
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(saved, read) {
		return fmt.Errorf("%w: launcher bu sırada değişti; tekrar deneyin", ErrWorktree)
	}
	return nil
}

func worktreeLabel(c domain.CommandDefinition, branch string) string { return c.Name + " · " + branch }

// dropWorktreeEnv paket env'inden worktree'nin yazdığı anahtarları çıkarır: Start geçici env'i Run env'inin üstüne
// yazar, taşınan port ve ayrı değerler ezilmemeli. Açıkça verilen parametreler (given) ezmeye devam eder.
func dropWorktreeEnv(transient map[string]string, c domain.CommandDefinition, run domain.WorktreeRun, given map[string]string) {
	keys := []string{"AGENTSHELL_BIN_DIR"}
	for _, port := range c.Worktree.Ports {
		keys = append(keys, port.Env)
	}
	for env := range run.Separate {
		keys = append(keys, env)
	}
	for _, upstream := range c.Worktree.Upstreams {
		if slices.ContainsFunc(run.Upstreams, func(u domain.WorktreeRunUpstream) bool { return u.CommandID == upstream.CommandID && !u.Shared }) {
			keys = append(keys, upstream.Env)
		}
	}
	for _, parameter := range c.Parameters {
		if _, ok := given[parameter.Key]; ok {
			keys = slices.DeleteFunc(keys, func(key string) bool { return key == parameter.EnvVar })
		}
	}
	for _, key := range keys {
		delete(transient, key)
	}
}

// tailBuffer yazılanın yalnız son limit baytını tutar.
type tailBuffer struct {
	limit int
	data  []byte
}

func (b *tailBuffer) Write(p []byte) (int, error) {
	b.data = append(b.data, p...)
	if extra := len(b.data) - b.limit; extra > 0 {
		b.data = append(b.data[:0], b.data[extra:]...)
	}
	return len(p), nil
}

// runPrecheck launcher'ın precheck komutunu worktree'de koşar; sıfır dışı çıkış, çıktısıyla birlikte ret sebebidir.
func (m *Manager) runPrecheck(ctx context.Context, command, dir string, env map[string]string) error {
	if strings.TrimSpace(command) == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, precheckTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sh", "-lc", command)
	cmd.Dir, cmd.Env = dir, mergeEnv(env)
	// Kabuk ölse de başlattığı süreçler çıktıyı açık tutar: grubun tamamı sonlandırılır.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	// Maske kesimden ÖNCE uygulanır: tamponun böldüğü bir gizli değerin parçası açıkta kalamaz.
	tail := &tailBuffer{limit: precheckOutputLimit * utf8.UTFMax}
	mask := newMaskWriter(tail, maskPatterns(m.secretValues()))
	cmd.Stdout, cmd.Stderr = mask, mask
	err := cmd.Run()
	_ = mask.Close()
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	// ErrWaitDelay: komut başarılı, yalnız arka planda bıraktığı süreç çıktıyı kapatmadı.
	if err == nil || errors.Is(err, exec.ErrWaitDelay) {
		return nil
	}
	reason := "başarısız"
	if ctx.Err() != nil {
		reason, err = "süresinde tamamlanamadı", ctx.Err()
	}
	output := []rune(strings.TrimSpace(string(tail.data)))
	output = output[max(0, len(output)-precheckOutputLimit):]
	return fmt.Errorf("%w: precheck %s (%w): %s", ErrWorktree, reason, err, string(output))
}

func portOpen(port int) bool { return platform.PortOpen(port, "tcp") }

func requireHeldPorts(ports []int) error {
	for _, port := range ports {
		if !portOpen(port) {
			return fmt.Errorf("%w: %d portu dinlenmiyor; önce ana servisi başlat", ErrWorktree, port)
		}
	}
	return nil
}

// reservedPorts kayıtlı launcher'ların ve etkin worktree çalışmalarının beklediği portlardır: henüz dinlemeyen bir sahibi olabilir.
func (m *Manager) reservedPorts(ctx context.Context, active []domain.Run) (map[int]bool, error) {
	commands, err := m.store.Commands(ctx)
	if err != nil {
		return nil, err
	}
	reserved := map[int]bool{}
	for _, c := range commands {
		for _, port := range c.ExpectedPorts {
			reserved[port.Port] = true
		}
	}
	for _, r := range active {
		for _, port := range r.ExpectedPorts {
			reserved[port.Port] = true
		}
	}
	return reserved, nil
}

// requireFreeResources biten bir worktree çalışmasının portlarının ve ayrı değerlerinin hâlâ boş olduğunu doğrular.
func requireFreeResources(run domain.WorktreeRun, reserved map[int]bool, others []domain.Run) error {
	for _, port := range run.Ports {
		if reserved[port.Port] || portOpen(port.Port) {
			return fmt.Errorf("%w: %d portu artık boş değil; worktree'den yeniden başlatın", ErrWorktree, port.Port)
		}
	}
	for env, value := range run.Separate {
		if slices.ContainsFunc(others, func(r domain.Run) bool { return r.Worktree.Separate[env] == value }) {
			return fmt.Errorf("%w: %s=%s başka bir worktree çalışmasında; worktree'den yeniden başlatın", ErrWorktree, env, value)
		}
	}
	return nil
}

// worktreeUpstreams seçilen upstream çalışmalarının adreslerini env'e yazar; seçilmeyenler ortak servisi kullanır.
func (m *Manager) worktreeUpstreams(ctx context.Context, specs []domain.WorktreeUpstream, chosen, env map[string]string) ([]domain.WorktreeRunUpstream, error) {
	for commandID := range chosen {
		if !slices.ContainsFunc(specs, func(u domain.WorktreeUpstream) bool { return u.CommandID == commandID }) {
			return nil, fmt.Errorf("%w: %s launcher'ın upstream listesinde yok", ErrWorktree, commandID)
		}
	}
	var records []domain.WorktreeRunUpstream
	for _, spec := range specs {
		record := domain.WorktreeRunUpstream{CommandID: spec.CommandID, Shared: true, Port: spec.Port}
		if runID, ok := chosen[spec.CommandID]; ok {
			run, err := m.store.Run(ctx, runID)
			if err != nil {
				return nil, fmt.Errorf("%w: upstream çalışması %s okunamadı: %w", ErrWorktree, runID, err)
			}
			if !run.Active() || run.Worktree == nil || run.CommandDefinitionID != spec.CommandID {
				return nil, fmt.Errorf("%w: %s, %s launcher'ının etkin bir worktree çalışması değil", ErrWorktree, runID, spec.CommandID)
			}
			i := slices.IndexFunc(run.Worktree.Ports, func(p domain.WorktreeMovedPort) bool { return p.Base == spec.Port })
			if i < 0 {
				return nil, fmt.Errorf("%w: upstream çalışması %s %d portunu taşımamış", ErrWorktree, runID, spec.Port)
			}
			record.Shared, record.RunID, record.Port = false, run.ID, run.Worktree.Ports[i].Port
			env[spec.Env] = strings.ReplaceAll(spec.Format, "{port}", strconv.Itoa(record.Port))
		}
		records = append(records, record)
	}
	return records, nil
}

// worktreeBinDir launcher ve worktree'ye özel derleme dizinidir: worktree derlemesi ana ikilinin üstüne yazmaz.
func (m *Manager) worktreeBinDir(commandID, path string) (string, error) {
	sum := sha256.Sum256([]byte(path))
	// Komut worktree dizininde koştuğu için yol mutlak olmalı.
	dir, err := filepath.Abs(filepath.Join(m.cfg.DataDir, "worktree-bin", commandID, hex.EncodeToString(sum[:])[:12]))
	if err == nil {
		err = os.MkdirAll(dir, 0o700)
	}
	if err != nil {
		return "", fmt.Errorf("%w: derleme dizini oluşturulamadı: %w", ErrWorktree, err)
	}
	return dir, nil
}

func listWorktrees(git gitRunner, dir string) ([]WorktreeInfo, error) {
	out, err := git(dir, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, fmt.Errorf("%w: %s için git worktree listesi alınamadı: %w", ErrWorktree, dir, gitCause(err))
	}
	var list []WorktreeInfo
	// Kayıtlar boş satırla ayrılır; ilk kayıt ana checkout'tur (ya da çalışma ağacı olmayan bare depo).
	for i, block := range strings.Split(out, "\n\n") {
		info := WorktreeInfo{Main: i == 0}
		skip := false
		for _, line := range strings.Split(block, "\n") {
			key, value, _ := strings.Cut(line, " ")
			switch key {
			case "worktree":
				info.Path = value
			case "HEAD":
				info.Branch = value[:min(7, len(value))]
			case "branch":
				info.Branch = strings.TrimPrefix(value, "refs/heads/")
			case "bare", "prunable":
				skip = true
			}
		}
		if skip || info.Path == "" {
			continue
		}
		if real, realErr := filepath.EvalSymlinks(info.Path); realErr == nil {
			info.Path = real
		}
		list = append(list, info)
	}
	return list, nil
}

// resolveWorktree path'i launcher'ın deposundaki bir worktree köküne çözer. İkinci değer çalışma dizinidir:
// launcher cwd'sinin kendi köküne göre alt yolunun worktree içindeki karşılığı.
func resolveWorktree(git gitRunner, launcherCwd, path string) (WorktreeInfo, string, error) {
	fail := func(format string, args ...any) (WorktreeInfo, string, error) {
		return WorktreeInfo{}, "", fmt.Errorf("%w: "+format, append([]any{ErrWorktree}, args...)...)
	}
	if !filepath.IsAbs(path) {
		return fail("worktree yolu mutlak olmalı: %s", path)
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return fail("worktree yolu açılamadı: %w", err)
	}
	root, common, err := gitRepo(git, real)
	if err != nil {
		return fail("%s bir git worktree değil: %w", path, err)
	}
	cwd, err := filepath.EvalSymlinks(launcherCwd)
	if err != nil {
		return fail("launcher dizini açılamadı: %w", err)
	}
	launcherRoot, launcherCommon, err := gitRepo(git, cwd)
	if err != nil {
		return fail("launcher dizini %s bir git deposunda değil: %w", launcherCwd, err)
	}
	if common != launcherCommon {
		return fail("%s başka bir git deposuna ait (launcher deposu: %s)", path, launcherRoot)
	}
	list, err := listWorktrees(git, root)
	if err != nil {
		return WorktreeInfo{}, "", err
	}
	i := slices.IndexFunc(list, func(w WorktreeInfo) bool { return w.Path == root })
	if i < 0 {
		return fail("%s git worktree listesinde yok", path)
	}
	sub, err := filepath.Rel(launcherRoot, cwd)
	if err != nil {
		return fail("launcher alt dizini bulunamadı: %w", err)
	}
	dir := filepath.Join(root, sub)
	if st, statErr := os.Stat(dir); statErr != nil {
		return fail("launcher dizini worktree içinde yok: %w", statErr)
	} else if !st.IsDir() {
		return fail("%s bir dizin değil", dir)
	}
	return list[i], dir, nil
}

// gitRepo dir'i içeren çalışma ağacının kökünü ve deponun ortak git dizinini symlink'leri çözülmüş olarak döner.
func gitRepo(git gitRunner, dir string) (root, common string, err error) {
	if root, err = git(dir, "rev-parse", "--show-toplevel"); err != nil {
		return "", "", gitCause(err)
	}
	if common, err = git(dir, "rev-parse", "--git-common-dir"); err != nil {
		return "", "", gitCause(err)
	}
	// Ortak dizin, komutun koştuğu dizine göreli dönebilir.
	if !filepath.IsAbs(common) {
		common = filepath.Join(dir, common)
	}
	if root, err = filepath.EvalSymlinks(root); err != nil {
		return "", "", err
	}
	common, err = filepath.EvalSymlinks(common)
	return root, common, err
}

// gitCause git'in stderr çıktısını hataya ekler; yoksa "exit status 128" sebebi söylemez.
func gitCause(err error) error {
	var exit *exec.ExitError
	if errors.As(err, &exit) && len(exit.Stderr) > 0 {
		return fmt.Errorf("%s (%w)", strings.TrimSpace(string(exit.Stderr)), err)
	}
	return err
}

// pickWorktreePorts bütün portları aynı adımla (+100, +200, ... +900) kaydırır ve hiçbiri ayrılmış ya da açık olmayan ilk adımı seçer.
func pickWorktreePorts(ports []domain.WorktreePort, reserved map[int]bool, open func(int) bool) ([]domain.WorktreeMovedPort, error) {
	blocked := 0
	for step := 100; step <= 900; step += 100 {
		moved := make([]domain.WorktreeMovedPort, 0, len(ports))
		for _, p := range ports {
			port := p.Port + step
			if port > 65535 || reserved[port] || open(port) {
				blocked = p.Port
				break
			}
			moved = append(moved, domain.WorktreeMovedPort{Base: p.Port, Port: port})
		}
		if len(moved) == len(ports) {
			return moved, nil
		}
	}
	return nil, fmt.Errorf("%w: %d portu için +100 ile +900 arasında boş port yok", ErrWorktree, blocked)
}

// pickSeparate her env için hiçbir etkin çalışmanın (hangi launcher'ın olursa olsun) tutmadığı ilk değeri seçer.
func pickSeparate(specs []domain.WorktreeSeparate, active []domain.Run) (map[string]string, error) {
	if len(specs) == 0 {
		return nil, nil
	}
	picked := make(map[string]string, len(specs))
	for _, spec := range specs {
		i := slices.IndexFunc(spec.Values, func(value string) bool {
			return !slices.ContainsFunc(active, func(r domain.Run) bool { return r.Worktree != nil && r.Worktree.Separate[spec.Env] == value })
		})
		if i < 0 {
			return nil, fmt.Errorf("%w: %s için boş değer kalmadı; bu değerlerle aynı anda en fazla %d worktree çalışması açılabilir", ErrWorktree, spec.Env, len(spec.Values))
		}
		picked[spec.Env] = spec.Values[i]
	}
	return picked, nil
}

// linkEnvFile worktree'de .env yoksa ana checkout'takine bağlantı kurar. Dosya hiç açılmaz; bağlantı yalnız git
// .env'i worktree'de yok sayıyorsa kurulur, yoksa sırlar commit'e girebilir.
func linkEnvFile(git gitRunner, mainRoot, worktreeRoot string) error {
	// Ana checkout bilinmiyorsa (bare depo) bağlanacak dosya yoktur.
	if mainRoot == "" {
		return nil
	}
	from, err := filepath.EvalSymlinks(mainRoot)
	if err != nil {
		return fmt.Errorf("%w: ana checkout açılamadı: %w", ErrWorktree, err)
	}
	tree, err := filepath.EvalSymlinks(worktreeRoot)
	if err != nil {
		return fmt.Errorf("%w: worktree açılamadı: %w", ErrWorktree, err)
	}
	if from == tree {
		return nil
	}
	source, target := filepath.Join(from, ".env"), filepath.Join(tree, ".env")
	if info, statErr := os.Lstat(target); statErr == nil {
		if info.Mode()&fs.ModeSymlink != 0 {
			if _, linkErr := os.Stat(target); linkErr != nil {
				return fmt.Errorf("%w: %s bozuk bir bağlantı: %w", ErrWorktree, target, linkErr)
			}
		}
		return nil
	} else if !errors.Is(statErr, fs.ErrNotExist) {
		return fmt.Errorf("%w: worktree .env denetlenemedi: %w", ErrWorktree, statErr)
	}
	if info, statErr := os.Stat(source); errors.Is(statErr, fs.ErrNotExist) {
		return nil
	} else if statErr != nil {
		return fmt.Errorf("%w: ana checkout .env denetlenemedi: %w", ErrWorktree, statErr)
	} else if !info.Mode().IsRegular() {
		return nil
	}
	if _, err = git(tree, "check-ignore", "-q", ".env"); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return fmt.Errorf("%w: git %s içinde .env dosyasını ignore etmiyor, bağlantı kurulmadı", ErrWorktree, tree)
		}
		return fmt.Errorf("%w: git check-ignore çalışmadı: %w", ErrWorktree, gitCause(err))
	}
	if err = os.Symlink(source, target); err != nil {
		return fmt.Errorf("%w: .env bağlantısı kurulamadı: %w", ErrWorktree, err)
	}
	return nil
}
