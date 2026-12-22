package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/agents"
	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/events"
	"github.com/agentshell/agentshell/internal/platform"
	"github.com/agentshell/agentshell/internal/store"
)

func TestWorktreeRunStaysOutOfMainLifecycle(t *testing.T) {
	m, s := testManager(t, 200*time.Millisecond)
	ctx := context.Background()
	now := time.Now().UTC()
	c := domain.CommandDefinition{ID: "cmd", Name: "svc", Command: "sleep 30", Cwd: t.TempDir(), Kind: "service", ConcurrencyPolicy: "forbid", CreatedAt: now, UpdatedAt: now}
	if err := s.SaveCommand(ctx, &c); err != nil {
		t.Fatal(err)
	}
	tree, err := m.Start(ctx, domain.StartSpec{Command: c.Command, Cwd: t.TempDir(), CommandDefinitionID: c.ID, Worktree: &domain.WorktreeRun{Path: "/tmp/worktree", Branch: "feature/x"}})
	if err != nil {
		t.Fatal(err)
	}
	main, err := m.StartCommand(ctx, c.ID, "")
	if err != nil || main.ID == tree.ID || main.Worktree != nil {
		t.Fatalf("main=%+v err=%v", main, err)
	}
	stopped, err := m.StopCommand(ctx, c.ID)
	if err != nil || len(stopped) != 1 || stopped[0].ID != main.ID {
		t.Fatalf("stopped=%+v err=%v", stopped, err)
	}
	_ = waitInactive(t, s, main.ID)
	_, _ = m.Stop(ctx, tree.ID)
	_ = waitInactive(t, s, tree.ID)
}

func TestExternalStartedIgnoresWorktreeRuns(t *testing.T) {
	m, s := testManager(t, 200*time.Millisecond)
	ctx := context.Background()
	r := domain.Run{ID: "tree", CommandDefinitionID: "cmd", Status: domain.RunCompleted, LifecycleAction: "start", CreatedAt: time.Now().UTC(), Worktree: &domain.WorktreeRun{Path: "/tmp/worktree"}}
	if err := s.SaveRun(ctx, &r); err != nil {
		t.Fatal(err)
	}
	started, last, err := m.externalStarted(ctx, "cmd")
	if err != nil || started || last != nil {
		t.Fatalf("started=%v last=%+v err=%v", started, last, err)
	}
}

// gitFixture kullanıcının git ayarlarından ve genel ignore dosyasından yalıtılmış geçici depolar kurar.
func gitFixture(t *testing.T) func(dir string, args ...string) string {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	return func(dir string, args ...string) string {
		t.Helper()
		args = append([]string{"-C", dir, "-c", "user.name=test", "-c", "user.email=test@example.invalid"}, args...)
		out, err := exec.Command("git", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// realTempDir t.TempDir'in symlink'leri çözülmüş hâlidir (macOS'ta /var -> /private/var).
func realTempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// worktreeFixture svc dizinli bir ana checkout ve feature/x dalında bir worktree döner.
func worktreeFixture(t *testing.T) (main, linked string, git func(string, ...string) string) {
	t.Helper()
	git = gitFixture(t)
	root := realTempDir(t)
	main, linked = filepath.Join(root, "main"), filepath.Join(root, "linked")
	writeFile(t, filepath.Join(main, "svc", "main.go"), "package main\n")
	git(main, "init", "-q", "-b", "master")
	git(main, "add", "svc/main.go")
	git(main, "commit", "-q", "-m", "init")
	git(main, "worktree", "add", "-q", "-b", "feature/x", linked)
	return main, linked, git
}

func TestResolveWorktree(t *testing.T) {
	main, linked, git := worktreeFixture(t)
	runner := agents.NewExecGitRunner()
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(linked, alias); err != nil {
		t.Fatal(err)
	}
	want := WorktreeInfo{Path: linked, Branch: "feature/x"}
	for _, path := range []string{linked, linked + "/", alias, filepath.Join(linked, "svc")} {
		info, dir, err := resolveWorktree(runner, main, path)
		if err != nil || info != want || dir != linked {
			t.Fatalf("path=%s info=%+v dir=%s err=%v", path, info, dir, err)
		}
	}

	info, dir, err := resolveWorktree(runner, filepath.Join(linked, "svc"), main)
	if err != nil || info != (WorktreeInfo{Path: main, Branch: "master", Main: true}) || dir != filepath.Join(main, "svc") {
		t.Fatalf("main info=%+v dir=%s err=%v", info, dir, err)
	}

	// Alt dizinli launcher, symlink üzerinden verilse de worktree'nin aynı alt dizininde koşar.
	mainAlias := filepath.Join(t.TempDir(), "main-alias")
	if err = os.Symlink(main, mainAlias); err != nil {
		t.Fatal(err)
	}
	for _, cwd := range []string{filepath.Join(main, "svc"), filepath.Join(mainAlias, "svc")} {
		_, dir, err = resolveWorktree(runner, cwd, linked)
		if err != nil || dir != filepath.Join(linked, "svc") {
			t.Fatalf("cwd=%s dir=%s err=%v", cwd, dir, err)
		}
	}

	git(linked, "checkout", "-q", "--detach")
	info, _, err = resolveWorktree(runner, main, linked)
	if short := git(linked, "rev-parse", "--short", "HEAD"); err != nil || info.Branch != short {
		t.Fatalf("detached info=%+v short=%s err=%v", info, short, err)
	}

	other := realTempDir(t)
	git(other, "init", "-q")
	git(other, "commit", "-q", "--allow-empty", "-m", "init")
	writeFile(t, filepath.Join(main, "only-main", "keep"), "x")
	missing := filepath.Join(main, "missing")
	for name, tc := range map[string]struct{ cwd, path, want string }{
		"başka repo":                {main, other, other},
		"olmayan yol":               {main, missing, missing},
		"düz dizin":                 {main, t.TempDir(), "git worktree değil"},
		"göreli yol":                {main, "linked", "mutlak"},
		"alt dizin worktree'de yok": {filepath.Join(main, "only-main"), linked, filepath.Join(linked, "only-main")},
	} {
		_, _, err = resolveWorktree(runner, tc.cwd, tc.path)
		if !errors.Is(err, ErrWorktree) || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: err=%v", name, err)
		}
	}
}

func TestWorktrees(t *testing.T) {
	main, linked, git := worktreeFixture(t)
	gone := filepath.Join(filepath.Dir(main), "gone")
	git(main, "worktree", "add", "-q", "-b", "gone", gone)
	if err := os.RemoveAll(gone); err != nil {
		t.Fatal(err)
	}
	m, s := testManager(t, 200*time.Millisecond)
	ctx := context.Background()
	now := time.Now().UTC()
	c := domain.CommandDefinition{ID: "cmd", Name: "svc", Command: "true", Cwd: filepath.Join(main, "svc"), Kind: "service", ConcurrencyPolicy: "forbid", CreatedAt: now, UpdatedAt: now}
	if err := s.SaveCommand(ctx, &c); err != nil {
		t.Fatal(err)
	}
	got, err := m.Worktrees(ctx, c.ID)
	want := []WorktreeInfo{{Path: main, Branch: "master", Main: true}, {Path: linked, Branch: "feature/x"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got=%+v err=%v", got, err)
	}
	if _, err = m.Worktrees(ctx, "yok"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown command err=%v", err)
	}
	c.Cwd = t.TempDir()
	if err = s.SaveCommand(ctx, &c); err != nil {
		t.Fatal(err)
	}
	if _, err = m.Worktrees(ctx, c.ID); !errors.Is(err, ErrWorktree) {
		t.Fatalf("plain directory err=%v", err)
	}
}

func TestPickWorktreePorts(t *testing.T) {
	ports := []domain.WorktreePort{{Port: 8081, Env: "HTTP_PORT"}, {Port: 9090, Env: "GRPC_PORT"}}
	none := func(int) bool { return false }
	only := func(taken ...int) func(int) bool {
		return func(port int) bool {
			for _, p := range taken {
				if p == port {
					return true
				}
			}
			return false
		}
	}
	for name, tc := range map[string]struct {
		reserved map[int]bool
		open     func(int) bool
		want     []domain.WorktreeMovedPort
	}{
		"ilk adım":             {nil, none, []domain.WorktreeMovedPort{{Base: 8081, Port: 8181}, {Base: 9090, Port: 9190}}},
		"ilk port açık":        {nil, only(8181), []domain.WorktreeMovedPort{{Base: 8081, Port: 8281}, {Base: 9090, Port: 9290}}},
		"ikinci port ayrılmış": {map[int]bool{9190: true}, none, []domain.WorktreeMovedPort{{Base: 8081, Port: 8281}, {Base: 9090, Port: 9290}}},
	} {
		got, err := pickWorktreePorts(ports, tc.reserved, tc.open)
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%s: got=%+v err=%v", name, got, err)
		}
	}
	all := only(8181, 8281, 8381, 8481, 8581, 8681, 8781, 8881, 8981)
	if _, err := pickWorktreePorts(ports, nil, all); !errors.Is(err, ErrWorktree) || !strings.Contains(err.Error(), "8081") {
		t.Fatalf("all blocked err=%v", err)
	}
	// 65535'i aşan adım dolu sayılır.
	if got, err := pickWorktreePorts([]domain.WorktreePort{{Port: 65500, Env: "P"}}, nil, none); !errors.Is(err, ErrWorktree) {
		t.Fatalf("overflow got=%+v err=%v", got, err)
	}
}

func TestPickSeparate(t *testing.T) {
	specs := []domain.WorktreeSeparate{{Env: "REDIS_CACHE_DB", Values: []string{"11", "12"}}}
	held := func(value string) domain.Run {
		return domain.Run{Worktree: &domain.WorktreeRun{Separate: map[string]string{"REDIS_CACHE_DB": value}}}
	}
	got, err := pickSeparate(specs, []domain.Run{{}, held("11")})
	if err != nil || !reflect.DeepEqual(got, map[string]string{"REDIS_CACHE_DB": "12"}) {
		t.Fatalf("got=%v err=%v", got, err)
	}
	if _, err = pickSeparate(specs, []domain.Run{held("12"), held("11")}); !errors.Is(err, ErrWorktree) || !strings.Contains(err.Error(), "en fazla 2 ") {
		t.Fatalf("exhausted err=%v", err)
	}
	if got, err = pickSeparate(nil, nil); err != nil || got != nil {
		t.Fatalf("no specs got=%v err=%v", got, err)
	}
}

func TestLinkEnvFile(t *testing.T) {
	const content = "KEY=main\n"
	setup := func(t *testing.T, ignored, mainHas bool) (string, string) {
		main, linked, _ := worktreeFixture(t)
		if ignored {
			writeFile(t, filepath.Join(linked, ".gitignore"), ".env\n")
		}
		if mainHas {
			writeFile(t, filepath.Join(main, ".env"), content)
		}
		return main, linked
	}
	runner := agents.NewExecGitRunner()
	absent := func(t *testing.T, path string) {
		t.Helper()
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("%s should not exist: %v", path, err)
		}
	}

	t.Run("link oluşur", func(t *testing.T) {
		main, linked := setup(t, true, true)
		if err := linkEnvFile(runner, main, linked); err != nil {
			t.Fatal(err)
		}
		target, err := os.Readlink(filepath.Join(linked, ".env"))
		if err != nil || target != filepath.Join(main, ".env") {
			t.Fatalf("target=%s err=%v", target, err)
		}
		// İkinci başlatma var olan bağlantıya dokunmaz.
		if err = linkEnvFile(runner, main, linked); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("var olan dosya kalır", func(t *testing.T) {
		main, linked := setup(t, false, true)
		writeFile(t, filepath.Join(linked, ".env"), "KEY=own\n")
		if err := linkEnvFile(runner, main, linked); err != nil {
			t.Fatal(err)
		}
		info, err := os.Lstat(filepath.Join(linked, ".env"))
		got, readErr := os.ReadFile(filepath.Join(linked, ".env"))
		if err != nil || readErr != nil || !info.Mode().IsRegular() || string(got) != "KEY=own\n" {
			t.Fatalf("got=%q err=%v readErr=%v", got, err, readErr)
		}
	})
	t.Run("ana checkout'ta yok", func(t *testing.T) {
		main, linked := setup(t, true, false)
		if err := linkEnvFile(runner, main, linked); err != nil {
			t.Fatal(err)
		}
		absent(t, filepath.Join(linked, ".env"))
		// Ana checkout'taki hedefi olmayan bağlantı da yok sayılır.
		if err := os.Symlink(filepath.Join(main, "nowhere"), filepath.Join(main, ".env")); err != nil {
			t.Fatal(err)
		}
		if err := linkEnvFile(runner, main, linked); err != nil {
			t.Fatal(err)
		}
		absent(t, filepath.Join(linked, ".env"))
	})
	t.Run("ignore edilmiyor", func(t *testing.T) {
		main, linked := setup(t, false, true)
		if err := linkEnvFile(runner, main, linked); !errors.Is(err, ErrWorktree) || !strings.Contains(err.Error(), "ignore etmiyor") {
			t.Fatalf("err=%v", err)
		}
		absent(t, filepath.Join(linked, ".env"))
	})
	t.Run("bozuk bağlantı", func(t *testing.T) {
		main, linked := setup(t, true, true)
		broken := filepath.Join(linked, "nowhere")
		if err := os.Symlink(broken, filepath.Join(linked, ".env")); err != nil {
			t.Fatal(err)
		}
		if err := linkEnvFile(runner, main, linked); !errors.Is(err, ErrWorktree) {
			t.Fatalf("err=%v", err)
		}
		if target, err := os.Readlink(filepath.Join(linked, ".env")); err != nil || target != broken {
			t.Fatalf("target=%s err=%v", target, err)
		}
	})
	t.Run("ana checkout bilinmiyor", func(t *testing.T) {
		_, linked := setup(t, true, false)
		if err := linkEnvFile(runner, "", linked); err != nil {
			t.Fatal(err)
		}
		absent(t, filepath.Join(linked, ".env"))
	})
	t.Run("aynı kök", func(t *testing.T) {
		main, _ := setup(t, false, false)
		// Aynı kökte hiç denetim yapılmaz: bozuk bağlantı bile hata vermez.
		if err := os.Symlink(filepath.Join(main, "nowhere"), filepath.Join(main, ".env")); err != nil {
			t.Fatal(err)
		}
		alias := filepath.Join(t.TempDir(), "alias")
		if err := os.Symlink(main, alias); err != nil {
			t.Fatal(err)
		}
		if err := linkEnvFile(runner, main, alias); err != nil {
			t.Fatal(err)
		}
	})
}

// startFixture gerçek bir depo, iki worktree'ye uygun bir launcher ve ana servisi taklit eden sabit port dinleyicisi kurar.
type startFixture struct {
	t            *testing.T
	m            *Manager
	s            *store.Store
	main, linked string
	git          func(string, ...string) string
	base, held   int
	listener     net.Listener
	c            domain.CommandDefinition
}

// poll verilirse gözlem o aralıkla koşar: ps ve lsof'un sonuç vermesi 50 ms'yi aşar.
func newStartFixture(t *testing.T, poll ...time.Duration) *startFixture {
	t.Helper()
	main, linked, git := worktreeFixture(t)
	writeFile(t, filepath.Join(main, ".env"), "KEY=main\n")
	writeFile(t, filepath.Join(linked, ".gitignore"), ".env\n")
	var m *Manager
	var s *store.Store
	if len(poll) == 0 {
		m, s = testManager(t, 200*time.Millisecond)
	} else {
		dir := t.TempDir()
		var openErr error
		if s, openErr = store.Open(filepath.Join(dir, "test.db")); openErr != nil {
			t.Fatal(openErr)
		}
		m = NewManager(s, events.New(), Config{DataDir: dir, StopGrace: 200 * time.Millisecond, PollInterval: poll[0]})
		t.Cleanup(func() { m.Close(); s.Close() })
	}
	f := &startFixture{t: t, m: m, s: s, main: main, linked: linked, git: git, base: freeBase(t)}
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f.held = probe.Addr().(*net.TCPAddr).Port
	_ = probe.Close()
	t.Cleanup(f.release)
	now := time.Now().UTC()
	f.c = domain.CommandDefinition{ID: "cmd", Name: "svc", Cwd: main, Kind: "service", ConcurrencyPolicy: "forbid", CreatedAt: now, UpdatedAt: now,
		Command:       `echo "port=$HTTP_PORT db=$REDIS_DB gw=$GATEWAY_ADDRESS bin=$AGENTSHELL_BIN_DIR."; sleep 30`,
		Env:           map[string]string{"FOO": "bar"},
		ExpectedPorts: []domain.ExpectedPort{{Port: f.base, Name: "http"}, {Port: f.held, Name: "pprof"}},
		Worktree: &domain.WorktreeSpec{
			Ports:     []domain.WorktreePort{{Port: f.base, Env: "HTTP_PORT"}},
			HeldPorts: []int{f.held},
			Separate:  []domain.WorktreeSeparate{{Env: "REDIS_DB", Values: []string{"11", "12"}}},
			Upstreams: []domain.WorktreeUpstream{{CommandID: "gw", Port: 2222, Env: "GATEWAY_ADDRESS", Format: "localhost:{port}"}},
		},
	}
	f.save(f.c)
	return f
}

// freeBase kendisi ve +100..+900 adımları boş olan bir taban port döner.
func freeBase(t *testing.T) int {
	t.Helper()
	for range 50 {
		probe, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		base := probe.Addr().(*net.TCPAddr).Port - 1000
		_ = probe.Close()
		free := true
		for step := 0; step <= 900; step += 100 {
			free = free && !platform.PortOpen(base+step, "tcp") && platform.PortAvailable(base+step)
		}
		if free {
			return base
		}
	}
	t.Fatal("boş port aralığı bulunamadı")
	return 0
}

func (f *startFixture) save(c domain.CommandDefinition) {
	f.t.Helper()
	c.Fingerprint = "fp-" + c.ID
	if err := f.s.SaveCommand(context.Background(), &c); err != nil {
		f.t.Fatal(err)
	}
}

// change kayıtlı launcher'ın bir kopyasını değiştirip kaydeder.
func (f *startFixture) change(edit func(*domain.CommandDefinition)) {
	f.t.Helper()
	c := f.c
	spec := *f.c.Worktree
	c.Worktree = &spec
	edit(&c)
	f.save(c)
}

func (f *startFixture) hold() {
	f.t.Helper()
	listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(f.held)))
	if err != nil {
		f.t.Fatal(err)
	}
	f.listener = listener
}

func (f *startFixture) release() {
	if f.listener != nil {
		_ = f.listener.Close()
		f.listener = nil
	}
}

func (f *startFixture) addWorktree(branch string) string {
	f.t.Helper()
	path := filepath.Join(filepath.Dir(f.main), branch)
	f.git(f.main, "worktree", "add", "-q", "-b", branch, path)
	writeFile(f.t, filepath.Join(path, ".gitignore"), ".env\n")
	return path
}

func (f *startFixture) start(path string) *domain.Run {
	f.t.Helper()
	run, err := f.m.StartWorktree(context.Background(), f.c.ID, WorktreeStart{Path: path})
	if err != nil {
		f.t.Fatal(err)
	}
	return run
}

// seed süreci olmayan, yalnız sorguların gördüğü bir Run kaydı yazar.
func (f *startFixture) seed(r domain.Run) {
	f.t.Helper()
	if r.CreatedAt.IsZero() {
		r.CreatedAt = time.Now().UTC()
	}
	if err := f.s.SaveRun(context.Background(), &r); err != nil {
		f.t.Fatal(err)
	}
}

func (f *startFixture) activeWorktreeRuns() []domain.Run {
	f.t.Helper()
	runs, err := f.s.ActiveWorktreeRuns(context.Background(), "")
	if err != nil {
		f.t.Fatal(err)
	}
	return runs
}

func (f *startFixture) requireActive(id string) domain.Run {
	f.t.Helper()
	r, err := f.s.Run(context.Background(), id)
	if err != nil || r.Status != domain.RunRunning {
		f.t.Fatalf("run %s is not running: %+v err=%v", id, r, err)
	}
	return *r
}

func (f *startFixture) stop(id string) {
	f.t.Helper()
	if _, err := f.m.Stop(context.Background(), id); err != nil {
		f.t.Fatal(err)
	}
	waitInactive(f.t, f.s, id)
}

func waitOutput(t *testing.T, m *Manager, id, want string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	var output string
	for time.Now().Before(deadline) {
		output, _ = m.Log(context.Background(), id, "combined", 50)
		if strings.Contains(output, want) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("output %q does not contain %q", output, want)
}

func TestStartWorktreeRunsBesideMain(t *testing.T) {
	f := newStartFixture(t)
	ctx := context.Background()
	f.c.Worktree.Precheck = `test "$FOO" = bar && test -f svc/main.go`
	f.save(f.c)
	main, err := f.m.StartCommand(ctx, f.c.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	f.hold()
	tree := f.start(f.linked)

	active, err := f.s.ActiveRunsForCommand(ctx, f.c.ID)
	if err != nil || len(active) != 1 || active[0].ID != main.ID || active[0].RootPID != main.RootPID {
		t.Fatalf("main changed: %+v err=%v", active, err)
	}
	saved := f.requireActive(tree.ID)
	if saved.Cwd != f.linked || saved.Label != "svc · feature/x" || saved.LifecycleAction != "start" || saved.CommandDefinitionID != f.c.ID {
		t.Fatalf("run=%+v", saved)
	}
	if want := []domain.ExpectedPort{{Port: f.base + 100, Name: "http"}}; !reflect.DeepEqual(saved.ExpectedPorts, want) {
		t.Fatalf("expected ports=%+v", saved.ExpectedPorts)
	}
	record := &domain.WorktreeRun{Path: f.linked, Branch: "feature/x", Ports: []domain.WorktreeMovedPort{{Base: f.base, Port: f.base + 100}},
		Separate: map[string]string{"REDIS_DB": "11"}, Upstreams: []domain.WorktreeRunUpstream{{CommandID: "gw", Shared: true, Port: 2222}}}
	if !reflect.DeepEqual(saved.Worktree, record) {
		t.Fatalf("worktree=%+v", saved.Worktree)
	}
	sum := sha256.Sum256([]byte(f.linked))
	bin := filepath.Join(f.m.cfg.DataDir, "worktree-bin", f.c.ID, hex.EncodeToString(sum[:])[:12])
	if saved.Env["AGENTSHELL_BIN_DIR"] != bin || saved.Env["FOO"] != "bar" {
		t.Fatalf("env=%v want bin %s", saved.Env, bin)
	}
	if info, statErr := os.Stat(bin); statErr != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("bin dir: %v %v", info, statErr)
	}
	waitOutput(t, f.m, tree.ID, "port="+strconv.Itoa(f.base+100)+" db=11 ")
	waitOutput(t, f.m, tree.ID, "bin="+bin+".")
	if target, linkErr := os.Readlink(filepath.Join(f.linked, ".env")); linkErr != nil || target != filepath.Join(f.main, ".env") {
		t.Fatalf("env link=%s err=%v", target, linkErr)
	}
	// Launcher'ın saklanan env'i worktree değerleriyle kirlenmez.
	if c, _ := f.s.Command(ctx, f.c.ID); !reflect.DeepEqual(c.Env, map[string]string{"FOO": "bar"}) {
		t.Fatalf("launcher env=%v", c.Env)
	}
}

func TestStartWorktreeTwiceReturnsExistingRun(t *testing.T) {
	for _, policy := range []string{"forbid", "replace", "allow"} {
		t.Run(policy, func(t *testing.T) {
			f := newStartFixture(t)
			f.c.ConcurrencyPolicy = policy
			f.save(f.c)
			f.hold()
			first := f.start(f.linked)
			second, err := f.m.StartWorktree(context.Background(), f.c.ID, WorktreeStart{Path: filepath.Join(f.linked, "svc")})
			if !errors.Is(err, ErrAlreadyRunning) || second == nil || second.ID != first.ID {
				t.Fatalf("second=%+v err=%v", second, err)
			}
			f.requireActive(first.ID)
			other := f.start(f.addWorktree("other"))
			if other.ID == first.ID || len(f.activeWorktreeRuns()) != 2 {
				t.Fatalf("other=%+v", other)
			}
		})
	}
}

func TestStartWorktreeConcurrentStartsGetDistinctPorts(t *testing.T) {
	f := newStartFixture(t)
	f.hold()
	paths := []string{f.linked, f.addWorktree("other")}
	both := func(a, b string) ([2]*domain.Run, [2]error) {
		var runs [2]*domain.Run
		var errs [2]error
		var group sync.WaitGroup
		for i, path := range []string{a, b} {
			group.Add(1)
			go func() {
				defer group.Done()
				runs[i], errs[i] = f.m.StartWorktree(context.Background(), f.c.ID, WorktreeStart{Path: path})
			}()
		}
		group.Wait()
		return runs, errs
	}
	runs, errs := both(paths[0], paths[1])
	if errs[0] != nil || errs[1] != nil {
		t.Fatalf("errs=%v", errs)
	}
	ports := map[int]bool{runs[0].Worktree.Ports[0].Port: true, runs[1].Worktree.Ports[0].Port: true}
	values := map[string]bool{runs[0].Worktree.Separate["REDIS_DB"]: true, runs[1].Worktree.Separate["REDIS_DB"]: true}
	if !ports[f.base+100] || !ports[f.base+200] || !values["11"] || !values["12"] {
		t.Fatalf("ports=%v values=%v", ports, values)
	}
	// İki değer de tutulurken üçüncü worktree reddedilir.
	third := f.addWorktree("third")
	if _, err := f.m.StartWorktree(context.Background(), f.c.ID, WorktreeStart{Path: third}); !errors.Is(err, ErrWorktree) || !strings.Contains(err.Error(), "en fazla 2 ") {
		t.Fatalf("third err=%v", err)
	}
	f.stop(runs[0].ID)
	f.stop(runs[1].ID)
	// Aynı worktree'ye eşzamanlı iki istek tek çalışma açar.
	runs, errs = both(third, third)
	refused := 0
	for _, err := range errs {
		if errors.Is(err, ErrAlreadyRunning) {
			refused++
		} else if err != nil {
			t.Fatal(err)
		}
	}
	if refused != 1 || runs[0].ID != runs[1].ID || len(f.activeWorktreeRuns()) != 1 {
		t.Fatalf("refused=%d runs=%s %s", refused, runs[0].ID, runs[1].ID)
	}
}

func TestStartWorktreeRefusals(t *testing.T) {
	f := newStartFixture(t)
	ctx := context.Background()
	f.hold()
	upstream := func(id, commandID string, status domain.RunStatus, record *domain.WorktreeRun) {
		f.seed(domain.Run{ID: id, CommandDefinitionID: commandID, Status: status, Worktree: record})
	}
	moved := func(base int) *domain.WorktreeRun {
		return &domain.WorktreeRun{Path: "/tmp/gw", Ports: []domain.WorktreeMovedPort{{Base: base, Port: base + 100}}}
	}
	upstream("up_stopped", "gw", domain.RunStopped, moved(2222))
	upstream("up_foreign", "other", domain.RunRunning, moved(2222))
	upstream("up_main", "gw", domain.RunRunning, nil)
	upstream("up_unmoved", "gw", domain.RunRunning, moved(9999))
	foreign := realTempDir(t)
	f.git(foreign, "init", "-q")
	f.git(foreign, "commit", "-q", "--allow-empty", "-m", "init")

	cases := []struct {
		name      string
		change    func(*domain.CommandDefinition)
		path      string
		upstreams map[string]string
		is        error
		want      string
	}{
		{name: "blok yok", change: func(c *domain.CommandDefinition) { c.Worktree = nil }, want: "worktree ayarı yok"},
		{name: "launcher docker'a dönmüş", change: func(c *domain.CommandDefinition) { c.Driver = domain.DriverDocker }, want: "driver"},
		{name: "launcher external'a dönmüş", change: func(c *domain.CommandDefinition) { c.LifecycleMode, c.StopCommand = "external", "true" }, want: "lifecycle_mode"},
		{name: "precheck", change: func(c *domain.CommandDefinition) { c.Worktree.Precheck = "echo mock-eksik; exit 1" }, want: "mock-eksik"},
		{name: "başka repo", path: foreign, want: "başka bir git deposuna"},
		{name: "blokta olmayan upstream", upstreams: map[string]string{"other": "up_foreign"}, want: "upstream"},
		{name: "durmuş upstream", upstreams: map[string]string{"gw": "up_stopped"}, want: "etkin"},
		{name: "başka launcher'ın upstream'i", upstreams: map[string]string{"gw": "up_foreign"}, want: "etkin"},
		{name: "ana çalışma upstream", upstreams: map[string]string{"gw": "up_main"}, want: "etkin"},
		{name: "olmayan upstream", upstreams: map[string]string{"gw": "up_yok"}, want: "up_yok"},
		{name: "upstream portu taşımamış", upstreams: map[string]string{"gw": "up_unmoved"}, want: "2222"},
		{name: "parametre eksik", change: func(c *domain.CommandDefinition) {
			c.Parameters = []domain.CommandParameter{{Key: "token", Label: "Token", Type: "text", Required: true, Binding: "env", EnvVar: "TOKEN"}}
		}, is: domain.ErrInvalidCommandParameters, want: "token"},
	}
	refused := func(t *testing.T, path string, upstreams map[string]string, is error, want string) {
		t.Helper()
		run, err := f.m.StartWorktree(ctx, f.c.ID, WorktreeStart{Path: path, Upstreams: upstreams})
		if run != nil || !errors.Is(err, is) || !strings.Contains(err.Error(), want) {
			t.Fatalf("run=%+v err=%v", run, err)
		}
		if runs, listErr := f.s.RunsForCommand(ctx, f.c.ID, 10); listErr != nil || len(runs) != 0 {
			t.Fatalf("runs=%+v err=%v", runs, listErr)
		}
		if _, linkErr := os.Lstat(filepath.Join(f.linked, ".env")); !os.IsNotExist(linkErr) {
			t.Fatalf(".env link left behind: %v", linkErr)
		}
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.change != nil {
				f.change(tc.change)
				defer f.save(f.c)
			}
			path, is := tc.path, tc.is
			if path == "" {
				path = f.linked
			}
			if is == nil {
				is = ErrWorktree
			}
			refused(t, path, tc.upstreams, is, tc.want)
		})
	}
	t.Run("sabit port dinlenmiyor", func(t *testing.T) {
		f.release()
		defer f.hold()
		refused(t, f.linked, nil, ErrWorktree, "önce ana servisi başlat")
	})
	if _, err := f.m.StartWorktree(ctx, "yok", WorktreeStart{Path: f.linked}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown launcher err=%v", err)
	}
	// Aynı istek engeller kalkınca başlar ve bağlantıyı kurar: yukarıdaki "bağlantı yok" denetimi anlamlıdır.
	f.start(f.linked)
	if _, err := os.Readlink(filepath.Join(f.linked, ".env")); err != nil {
		t.Fatal(err)
	}
}

func TestStartWorktreeUpstream(t *testing.T) {
	f := newStartFixture(t)
	f.hold()
	f.seed(domain.Run{ID: "gw_run", CommandDefinitionID: "gw", Status: domain.RunRunning,
		Worktree: &domain.WorktreeRun{Path: "/tmp/gw", Ports: []domain.WorktreeMovedPort{{Base: 2222, Port: 2322}}}})
	chosen, err := f.m.StartWorktree(context.Background(), f.c.ID, WorktreeStart{Path: f.linked, Upstreams: map[string]string{"gw": "gw_run"}})
	if err != nil {
		t.Fatal(err)
	}
	if want := []domain.WorktreeRunUpstream{{CommandID: "gw", RunID: "gw_run", Port: 2322}}; chosen.Env["GATEWAY_ADDRESS"] != "localhost:2322" || !reflect.DeepEqual(chosen.Worktree.Upstreams, want) {
		t.Fatalf("env=%v upstreams=%+v", chosen.Env, chosen.Worktree.Upstreams)
	}
	waitOutput(t, f.m, chosen.ID, "gw=localhost:2322 ")

	shared := f.start(f.addWorktree("other"))
	_, set := shared.Env["GATEWAY_ADDRESS"]
	if want := []domain.WorktreeRunUpstream{{CommandID: "gw", Shared: true, Port: 2222}}; set || !reflect.DeepEqual(shared.Worktree.Upstreams, want) {
		t.Fatalf("env=%v upstreams=%+v", shared.Env, shared.Worktree.Upstreams)
	}
}

func TestMainActionsLeaveWorktreeRunAlone(t *testing.T) {
	f := newStartFixture(t)
	ctx := context.Background()
	f.hold()
	tree := f.requireActive(f.start(f.linked).ID)
	// Worktree hazır (taşınan portu dinliyor): ana servis onu beklemeden yeniden başlayabilir.
	listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(tree.Worktree.Ports[0].Port)))
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	// Sabit portu tutan "ana servis" çekilir: ana launcher kendi portlarıyla başlayabilsin.
	f.release()
	now := time.Now().UTC()
	stack := domain.Stack{ID: "stack", Name: "Arama", StartStrategy: "parallel", FailurePolicy: "stop", Members: []domain.StackMember{{CommandID: f.c.ID, WaitFor: "spawn"}}, CreatedAt: now, UpdatedAt: now}
	if err := f.s.SaveStack(ctx, &stack); err != nil {
		t.Fatal(err)
	}
	untouched := func(action string, wantMain int) {
		t.Helper()
		got := f.requireActive(tree.ID)
		if got.RootPID != tree.RootPID || got.StopReason != "" || !reflect.DeepEqual(got.Env, tree.Env) {
			t.Fatalf("%s changed the worktree run: %+v", action, got)
		}
		deadline := time.Now().Add(5 * time.Second)
		for {
			main, err := f.s.ActiveRunsForCommand(ctx, f.c.ID)
			if err != nil {
				t.Fatal(err)
			}
			if len(main) == wantMain {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: active main runs=%d want=%d", action, len(main), wantMain)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	if _, err := f.m.StartCommand(ctx, f.c.ID, ""); err != nil {
		t.Fatal(err)
	}
	untouched("StartCommand", 1)
	if _, err := f.m.RestartCommand(ctx, f.c.ID); err != nil {
		t.Fatal(err)
	}
	untouched("RestartCommand", 1)
	if _, err := f.m.StopCommand(ctx, f.c.ID); err != nil {
		t.Fatal(err)
	}
	untouched("StopCommand", 0)
	if _, err := f.m.StartStack(ctx, stack.ID); err != nil {
		t.Fatal(err)
	}
	untouched("StartStack", 1)
	if _, err := f.m.StopStack(ctx, stack.ID); err != nil {
		t.Fatal(err)
	}
	untouched("StopStack", 0)
}

func TestRestartWorktreeRun(t *testing.T) {
	f := newStartFixture(t)
	ctx := context.Background()
	f.hold()
	first := f.start(f.linked)

	second, err := f.m.Restart(ctx, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	old := waitInactive(t, f.s, first.ID)
	saved := f.requireActive(second.ID)
	if old.Status != domain.RunStopped || second.ID == first.ID || saved.RestartOfRunID != first.ID || saved.Cwd != old.Cwd || saved.Label != old.Label ||
		!reflect.DeepEqual(saved.Env, old.Env) || !reflect.DeepEqual(saved.Worktree, old.Worktree) || !reflect.DeepEqual(saved.ExpectedPorts, old.ExpectedPorts) {
		t.Fatalf("old=%+v new=%+v", old, saved)
	}
	waitOutput(t, f.m, second.ID, "port="+strconv.Itoa(f.base+100)+" db=11 ")

	refused := func(t *testing.T, want string) {
		t.Helper()
		run, err := f.m.Restart(ctx, second.ID)
		if run != nil || !errors.Is(err, ErrWorktree) || !strings.Contains(err.Error(), want) {
			t.Fatalf("run=%+v err=%v", run, err)
		}
		if got := f.requireActive(second.ID); got.RootPID != saved.RootPID {
			t.Fatalf("old run changed: %+v", got)
		}
		if active := f.activeWorktreeRuns(); len(active) != 1 {
			t.Fatalf("active=%+v", active)
		}
	}
	t.Run("sabit port dinlenmiyor", func(t *testing.T) {
		f.release()
		defer f.hold()
		refused(t, "önce ana servisi başlat")
	})
	for _, tc := range []struct {
		name, want string
		change     func(*domain.CommandDefinition)
	}{
		{"precheck", "mock-eksik", func(c *domain.CommandDefinition) { c.Worktree.Precheck = "echo mock-eksik; exit 1" }},
		{"blok kaldırılmış", "worktree ayarı yok", func(c *domain.CommandDefinition) { c.Worktree = nil }},
		{"launcher docker'a dönmüş", "driver", func(c *domain.CommandDefinition) { c.Driver = domain.DriverDocker }},
		{"parametreli launcher", "durdurup worktree'den yeniden başlatın", func(c *domain.CommandDefinition) {
			c.Parameters = []domain.CommandParameter{{Key: "token", Label: "Token", Type: "text", Binding: "env", EnvVar: "TOKEN"}}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.change(tc.change)
			defer f.save(f.c)
			refused(t, tc.want)
		})
	}
	t.Run("worktree dizini silinmiş", func(t *testing.T) {
		if err := os.RemoveAll(f.linked); err != nil {
			t.Fatal(err)
		}
		refused(t, f.linked)
	})
	t.Run("worktree yolu artık dosya", func(t *testing.T) {
		writeFile(t, f.linked, "x")
		refused(t, "dizini açılamadı")
	})
}

func TestRestartEndedWorktreeRun(t *testing.T) {
	f := newStartFixture(t)
	ctx := context.Background()
	f.hold()
	ended := f.start(f.linked)
	f.stop(ended.ID)
	port := ended.Worktree.Ports[0].Port

	refused := func(t *testing.T, is error, want string) *domain.Run {
		t.Helper()
		before, err := f.s.RunsForCommand(ctx, f.c.ID, 20)
		if err != nil {
			t.Fatal(err)
		}
		run, err := f.m.Restart(ctx, ended.ID)
		if !errors.Is(err, is) || !strings.Contains(err.Error(), want) {
			t.Fatalf("run=%+v err=%v", run, err)
		}
		after, err := f.s.RunsForCommand(ctx, f.c.ID, 20)
		if err != nil || len(after) != len(before) {
			t.Fatalf("a run was started: %+v err=%v", after, err)
		}
		return run
	}
	// other etkin bir worktree çalışması tohumlar ve alt testin sonunda bitirir.
	other := func(t *testing.T, id string, r domain.Run) {
		t.Helper()
		r.ID, r.Status = id, domain.RunRunning
		f.seed(r)
		t.Cleanup(func() {
			r.Status = domain.RunCompleted
			f.seed(r)
		})
	}
	t.Run("port açık", func(t *testing.T) {
		listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err != nil {
			t.Fatal(err)
		}
		defer listener.Close()
		refused(t, ErrWorktree, strconv.Itoa(port))
	})
	t.Run("port başka çalışmada", func(t *testing.T) {
		other(t, "other_port", domain.Run{CommandDefinitionID: "else", ExpectedPorts: []domain.ExpectedPort{{Port: port}}, Worktree: &domain.WorktreeRun{Path: "/tmp/else"}})
		refused(t, ErrWorktree, strconv.Itoa(port))
	})
	t.Run("port kayıtlı bir launcher'ın", func(t *testing.T) {
		claimer := domain.CommandDefinition{ID: "claimer", Name: "claimer", Command: "true", Cwd: f.main, Kind: "service", ConcurrencyPolicy: "forbid", ExpectedPorts: []domain.ExpectedPort{{Port: port}}}
		f.save(claimer)
		defer func() {
			if err := f.s.DeleteCommand(ctx, claimer.ID); err != nil {
				t.Fatal(err)
			}
		}()
		refused(t, ErrWorktree, strconv.Itoa(port))
	})
	t.Run("ayrı değer başka çalışmada", func(t *testing.T) {
		other(t, "other_value", domain.Run{CommandDefinitionID: f.c.ID, Worktree: &domain.WorktreeRun{Path: "/tmp/else", Separate: map[string]string{"REDIS_DB": "11"}}})
		refused(t, ErrWorktree, "REDIS_DB=11")
	})
	t.Run("aynı worktree zaten çalışıyor", func(t *testing.T) {
		other(t, "other_same", domain.Run{CommandDefinitionID: f.c.ID, Worktree: &domain.WorktreeRun{Path: f.linked}})
		if run := refused(t, ErrAlreadyRunning, "already running"); run == nil || run.ID != "other_same" {
			t.Fatalf("run=%+v", run)
		}
	})

	restarted, err := f.m.Restart(ctx, ended.ID)
	if err != nil {
		t.Fatal(err)
	}
	if saved := f.requireActive(restarted.ID); saved.RestartOfRunID != ended.ID || !reflect.DeepEqual(saved.Worktree, ended.Worktree) {
		t.Fatalf("restarted=%+v", saved)
	}
}

func TestConcurrentWorktreeRestartsOpenOneRun(t *testing.T) {
	f := newStartFixture(t)
	f.hold()
	first := f.start(f.linked)
	race := func(id string) string {
		t.Helper()
		var runs [2]*domain.Run
		var errs [2]error
		var group sync.WaitGroup
		for i := range runs {
			group.Add(1)
			go func() {
				defer group.Done()
				runs[i], errs[i] = f.m.Restart(context.Background(), id)
			}()
		}
		group.Wait()
		refused := 0
		for _, err := range errs {
			if errors.Is(err, ErrAlreadyRunning) {
				refused++
			} else if err != nil {
				t.Fatal(err)
			}
		}
		active := f.activeWorktreeRuns()
		if refused != 1 || len(active) != 1 || runs[0].ID != active[0].ID || runs[1].ID != active[0].ID {
			t.Fatalf("refused=%d active=%+v", refused, active)
		}
		return active[0].ID
	}
	current := race(first.ID) // çalışan Run
	f.stop(current)
	race(current) // bitmiş Run
}

func TestWorktreePrecheck(t *testing.T) {
	m, _ := testManager(t, 200*time.Millisecond)
	ctx := context.Background()
	dir := t.TempDir()
	if err := m.runPrecheck(ctx, "  ", dir, nil); err != nil {
		t.Fatal(err)
	}
	// Arka planda süreç bırakan başarılı precheck beklemede kalmaz.
	if err := m.runPrecheck(ctx, "sleep 30 & true", dir, nil); err != nil {
		t.Fatal(err)
	}
	err := m.runPrecheck(ctx, `printf BASLANGIC; for i in $(seq 1 300); do printf xxxxxxxxxx; done; printf SON; exit 3`, dir, nil)
	if !errors.Is(err, ErrWorktree) || !strings.HasSuffix(err.Error(), "xSON") || strings.Contains(err.Error(), "BASLANGIC") || len(err.Error()) > 2200 {
		t.Fatalf("err=%v", err)
	}
	m.SetSecretValuesProvider(func() []string { return []string{"cok-gizli-deger"} })
	if err = m.runPrecheck(ctx, "echo cok-gizli-deger; exit 1", dir, nil); err == nil || strings.Contains(err.Error(), "cok-gizli-deger") {
		t.Fatalf("secret not masked: %v", err)
	}
	short, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	started := time.Now()
	err = m.runPrecheck(short, "sleep 30; true", dir, nil)
	if !errors.Is(err, ErrWorktree) || !errors.Is(err, context.DeadlineExceeded) || time.Since(started) > 10*time.Second {
		t.Fatalf("err=%v after %s", err, time.Since(started))
	}
}

func TestMemberUpEnoughIgnoresWorktreeRuns(t *testing.T) {
	m, s := testManager(t, 200*time.Millisecond)
	ctx := context.Background()
	now := time.Now().UTC()
	c := domain.CommandDefinition{ID: "ext", Name: "ext", Command: "true", StopCommand: "true", LifecycleMode: "external", Cwd: t.TempDir(), Kind: "service", ConcurrencyPolicy: "forbid", CreatedAt: now, UpdatedAt: now}
	if err := s.SaveCommand(ctx, &c); err != nil {
		t.Fatal(err)
	}
	r := domain.Run{ID: "tree", CommandDefinitionID: c.ID, Status: domain.RunCompleted, LifecycleAction: "start", CreatedAt: now, Worktree: &domain.WorktreeRun{Path: "/tmp/worktree"}}
	if err := s.SaveRun(ctx, &r); err != nil {
		t.Fatal(err)
	}
	up, err := m.memberUpEnough(ctx, c.ID)
	if err != nil || up {
		t.Fatalf("up=%v err=%v", up, err)
	}
}

// Precheck sürerken durdurulan Run geri açılmaz: yeniden başlatmayı bekleyen istek kullanıcının durdurmasını ezmemeli.
func TestRestartRefusesRunStoppedDuringPrecheck(t *testing.T) {
	f := newStartFixture(t)
	f.hold()
	run := f.start(f.linked)
	waiting, release := f.blockPrecheck()
	result := make(chan error, 1)
	go func() {
		_, err := f.m.Restart(context.Background(), run.ID)
		result <- err
	}()
	waiting()
	f.stop(run.ID)
	release()
	if err := <-result; !errors.Is(err, ErrWorktree) || !strings.Contains(err.Error(), "durdu") {
		t.Fatalf("err=%v", err)
	}
	if active := f.activeWorktreeRuns(); len(active) != 0 {
		t.Fatalf("stopped run came back: %+v", active)
	}
	// Bitmiş Run bilerek yeniden başlatılabilir.
	f.save(f.c)
	restarted, err := f.m.Restart(context.Background(), run.ID)
	if err != nil {
		t.Fatal(err)
	}
	f.requireActive(restarted.ID)
}

// blockPrecheck launcher'ın precheck'ini release çağrılana dek bekletir; waiting precheck başlayınca döner.
func (f *startFixture) blockPrecheck() (waiting, release func()) {
	f.t.Helper()
	marks := f.t.TempDir()
	started, gate := filepath.Join(marks, "started"), filepath.Join(marks, "release")
	release = func() { writeFile(f.t, gate, "") }
	f.t.Cleanup(release)
	f.change(func(c *domain.CommandDefinition) {
		c.Worktree.Precheck = `touch "` + started + `"; while [ ! -f "` + gate + `" ]; do sleep 0.05; done`
	})
	return func() {
		f.t.Helper()
		waitUntil(f.t, "precheck did not start", func() bool {
			_, err := os.Stat(started)
			return err == nil
		})
	}, release
}

func waitUntil(t *testing.T, message string, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !done() {
		if time.Now().After(deadline) {
			t.Fatal(message)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestWorktreeEnvWinsOverPackageEnv(t *testing.T) {
	f := newStartFixture(t)
	ctx := context.Background()
	f.m.SetPackageEnvResolver(func(context.Context, []string) (map[string]string, error) {
		return map[string]string{"HTTP_PORT": "1", "REDIS_DB": "99", "GATEWAY_ADDRESS": "paket:1", "AGENTSHELL_BIN_DIR": "/paket", "FOO": "paket", "PKG_ONLY": "gizli-paket-degeri"}, nil
	})
	f.c.PackageEnv = []string{"instance"}
	f.c.Command = `echo "port=$HTTP_PORT db=$REDIS_DB gw=$GATEWAY_ADDRESS bin=$AGENTSHELL_BIN_DIR foo=$FOO pkg=$PKG_ONLY."; sleep 30`
	f.save(f.c)
	f.hold()
	check := func(run *domain.Run, gateway string) {
		t.Helper()
		waitOutput(t, f.m, run.ID, "port="+strconv.Itoa(run.Worktree.Ports[0].Port)+" db=11 gw="+gateway+" bin="+run.Env["AGENTSHELL_BIN_DIR"]+" foo=paket pkg=gizli-paket-degeri.")
		// Paket env'i saklanmaz: gizli değer taşıyabilir.
		saved, err := f.s.Run(ctx, run.ID)
		if err != nil || saved.Env["PKG_ONLY"] != "" || saved.Env["FOO"] != "bar" {
			t.Fatalf("stored env=%v err=%v", saved.Env, err)
		}
	}
	startAndRestart := func(path, gateway string, upstreams map[string]string) {
		t.Helper()
		run, err := f.m.StartWorktree(ctx, f.c.ID, WorktreeStart{Path: path, Upstreams: upstreams})
		if err != nil {
			t.Fatal(err)
		}
		check(run, gateway)
		restarted, err := f.m.Restart(ctx, run.ID)
		if err != nil {
			t.Fatal(err)
		}
		check(restarted, gateway)
		f.stop(restarted.ID)
	}
	// Upstream seçilmediyse worktree o env'i yazmaz: paketinki geçerlidir.
	startAndRestart(f.linked, "paket:1", nil)
	f.seed(domain.Run{ID: "gw_run", CommandDefinitionID: "gw", Status: domain.RunRunning,
		Worktree: &domain.WorktreeRun{Path: "/tmp/gw", Ports: []domain.WorktreeMovedPort{{Base: 2222, Port: 2322}}}})
	startAndRestart(f.addWorktree("other"), "localhost:2322", map[string]string{"gw": "gw_run"})

	// Açıkça verilen parametre worktree değerini ezer; verilmeyen parametrenin varsayılanı ezmez.
	f.c.Parameters = []domain.CommandParameter{
		{Key: "port", Label: "Port", Type: "text", Binding: "env", EnvVar: "HTTP_PORT"},
		{Key: "db", Label: "DB", Type: "text", Default: "5", Binding: "env", EnvVar: "REDIS_DB"},
	}
	f.save(f.c)
	run, err := f.m.StartWorktree(ctx, f.c.ID, WorktreeStart{Path: f.linked, Parameters: map[string]string{"port": "1234"}})
	if err != nil {
		t.Fatal(err)
	}
	waitOutput(t, f.m, run.ID, "port=1234 db=11 ")
}

func TestStartWorktreeFailedStartRemovesItsEnvLink(t *testing.T) {
	f := newStartFixture(t)
	ctx := context.Background()
	f.hold()
	link := filepath.Join(f.linked, ".env")
	fail := func() {
		t.Helper()
		f.change(func(c *domain.CommandDefinition) { c.Shell = "/olmayan/sh" })
		defer f.save(f.c)
		if _, err := f.m.StartWorktree(ctx, f.c.ID, WorktreeStart{Path: f.linked}); err == nil || !strings.Contains(err.Error(), "shell") {
			t.Fatalf("err=%v", err)
		}
	}
	fail()
	if _, err := os.Lstat(link); !os.IsNotExist(err) {
		t.Fatalf("link left behind: %v", err)
	}
	f.stop(f.start(f.linked).ID)
	// Önceden var olan bağlantı bu çağrının değildir.
	fail()
	if _, err := os.Readlink(link); err != nil {
		t.Fatalf("existing link removed: %v", err)
	}
}

func TestRestartWorktreeRunSurvivesCancelAfterStop(t *testing.T) {
	f := newStartFixture(t)
	f.c.Command = `trap '' TERM; echo ready; sleep 30`
	f.save(f.c)
	f.hold()
	run := f.start(f.linked)
	waitOutput(t, f.m, run.ID, "ready")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var restarted *domain.Run
	result := make(chan error, 1)
	go func() {
		var err error
		restarted, err = f.m.Restart(ctx, run.ID)
		result <- err
	}()
	waitUntil(t, "old run was not asked to stop", func() bool {
		r, err := f.s.Run(context.Background(), run.ID)
		return err == nil && r.Status != domain.RunRunning
	})
	cancel()
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	f.requireActive(restarted.ID)
}

func TestStartWorktreeRefusesLauncherChangedDuringPrecheck(t *testing.T) {
	ctx := context.Background()
	for name, edit := range map[string]func(*testing.T, *startFixture){
		"değişti": func(_ *testing.T, f *startFixture) {
			f.change(func(c *domain.CommandDefinition) { c.Description = "yeni" })
		},
		"silindi": func(t *testing.T, f *startFixture) {
			if err := f.s.DeleteCommand(ctx, f.c.ID); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newStartFixture(t)
			f.hold()
			waiting, release := f.blockPrecheck()
			result := make(chan error, 1)
			go func() {
				_, err := f.m.StartWorktree(ctx, f.c.ID, WorktreeStart{Path: f.linked})
				result <- err
			}()
			waiting()
			edit(t, f)
			release()
			if err := <-result; !errors.Is(err, ErrWorktree) || !strings.Contains(err.Error(), "tekrar deneyin") {
				t.Fatalf("err=%v", err)
			}
			if runs, err := f.s.RunsForCommand(ctx, f.c.ID, 10); err != nil || len(runs) != 0 {
				t.Fatalf("runs=%+v err=%v", runs, err)
			}
			if _, err := os.Lstat(filepath.Join(f.linked, ".env")); !os.IsNotExist(err) {
				t.Fatalf("link left behind: %v", err)
			}
		})
	}
}

func TestRestartRefusesLauncherChangedDuringPrecheck(t *testing.T) {
	f := newStartFixture(t)
	f.hold()
	run := f.requireActive(f.start(f.linked).ID)
	waiting, release := f.blockPrecheck()
	result := make(chan error, 1)
	go func() {
		_, err := f.m.Restart(context.Background(), run.ID)
		result <- err
	}()
	waiting()
	f.change(func(c *domain.CommandDefinition) { c.Description = "yeni" })
	release()
	if err := <-result; !errors.Is(err, ErrWorktree) || !strings.Contains(err.Error(), "tekrar deneyin") {
		t.Fatalf("err=%v", err)
	}
	if got := f.requireActive(run.ID); got.RootPID != run.RootPID || len(f.activeWorktreeRuns()) != 1 {
		t.Fatalf("old run changed: %+v", got)
	}
}

func TestSeparateValuesAreSharedAcrossLaunchers(t *testing.T) {
	f := newStartFixture(t)
	f.hold()
	f.seed(domain.Run{ID: "foreign", CommandDefinitionID: "other", Status: domain.RunRunning, Worktree: &domain.WorktreeRun{Path: "/tmp/else", Separate: map[string]string{"REDIS_DB": "11"}}})
	if run := f.start(f.linked); run.Worktree.Separate["REDIS_DB"] != "12" {
		t.Fatalf("separate=%v", run.Worktree.Separate)
	}
}

// TestHelperListenPort gerçek bir servis gibi HTTP_PORT'u dinler; yalnız bir launcher'ın alt süreci olarak koşar.
func TestHelperListenPort(t *testing.T) {
	if os.Getenv("AGENTSHELL_TEST_LISTEN") != "1" {
		t.Skip("yalnız alt süreç olarak koşar")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:"+os.Getenv("HTTP_PORT"))
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	time.Sleep(time.Minute)
}

func TestRestartWorktreeRunThatHoldsItsPort(t *testing.T) {
	f := newStartFixture(t)
	f.c.Env["AGENTSHELL_TEST_LISTEN"] = "1"
	f.c.Command = `exec "` + os.Args[0] + `" -test.run='^TestHelperListenPort$'`
	f.save(f.c)
	f.hold()
	run := f.start(f.linked)
	port := run.Worktree.Ports[0].Port
	listening := func() bool { return platform.PortOpen(port, "tcp") }
	waitUntil(t, "worktree process did not bind its port", listening)
	restarted, err := f.m.Restart(context.Background(), run.ID)
	if err != nil {
		t.Fatal(err)
	}
	waitInactive(t, f.s, run.ID)
	waitUntil(t, "restarted process did not bind its port", listening)
	f.requireActive(restarted.ID)
}

func TestRestartWorktreeRunRefreshesBranch(t *testing.T) {
	f := newStartFixture(t)
	f.hold()
	run := f.start(f.linked)
	f.git(f.linked, "checkout", "-q", "-b", "feature/y")
	restarted, err := f.m.Restart(context.Background(), run.ID)
	if err != nil {
		t.Fatal(err)
	}
	old := waitInactive(t, f.s, run.ID)
	saved := f.requireActive(restarted.ID)
	want := *old.Worktree
	want.Branch = "feature/y"
	if old.Worktree.Branch != "feature/x" || old.Label != "svc · feature/x" || saved.Label != "svc · feature/y" || !reflect.DeepEqual(*saved.Worktree, want) {
		t.Fatalf("old=%q %+v new=%q %+v", old.Label, old.Worktree, saved.Label, saved.Worktree)
	}
}

func TestWorktreePrecheckOutputIsBounded(t *testing.T) {
	tail := &tailBuffer{limit: 10}
	for _, chunk := range []string{"0123", "456789abc", strings.Repeat("x", 100), "son"} {
		if n, err := tail.Write([]byte(chunk)); err != nil || n != len(chunk) || len(tail.data) > 10 {
			t.Fatalf("n=%d err=%v len=%d", n, err, len(tail.data))
		}
	}
	if string(tail.data) != "xxxxxxxson" {
		t.Fatalf("data=%q", tail.data)
	}
	// Maskeleme çıktıyı kısaltır; kesim bir gizli değeri bölse bile parçası mesaja girmemeli.
	m, _ := testManager(t, 200*time.Millisecond)
	m.SetSecretValuesProvider(func() []string { return []string{"cok-gizli-deger"} })
	// Sondaki dolgu kesimi gizli değerin her konumuna kaydırır.
	for padding := range len("cok-gizli-deger") {
		command := `for i in $(seq 1 3000); do printf cok-gizli-deger; done; printf ` + strings.Repeat("z", padding) + `SON; exit 1`
		err := m.runPrecheck(context.Background(), command, t.TempDir(), nil)
		if !errors.Is(err, ErrWorktree) || !strings.HasSuffix(err.Error(), "SON") || strings.Contains(err.Error(), "gizli") || strings.Contains(err.Error(), "deger") || len([]rune(err.Error())) > 2100 {
			t.Fatalf("padding=%d err=%v", padding, err)
		}
	}
}

// .git dosyasını yitiren iç içe worktree ana checkout'a çözülür: yeniden başlatma başka ağacın kodunu koşmamalı.
func TestRestartWorktreeRunRefusesPathResolvingElsewhere(t *testing.T) {
	f := newStartFixture(t)
	f.hold()
	nested := filepath.Join(f.main, "nested")
	f.git(f.main, "worktree", "add", "-q", "-b", "nested", nested)
	writeFile(t, filepath.Join(nested, ".gitignore"), ".env\n")
	run := f.requireActive(f.start(nested).ID)
	if err := os.Remove(filepath.Join(nested, ".git")); err != nil {
		t.Fatal(err)
	}
	restarted, err := f.m.Restart(context.Background(), run.ID)
	if restarted != nil || !errors.Is(err, ErrWorktree) || !strings.Contains(err.Error(), "artık ayrı bir worktree değil") {
		t.Fatalf("restarted=%+v err=%v", restarted, err)
	}
	if got := f.requireActive(run.ID); got.RootPID != run.RootPID || len(f.activeWorktreeRuns()) != 1 {
		t.Fatalf("old run changed: %+v", got)
	}
}

// Derlemesi süren worktree çalışması sabit portu henüz denememiştir: ana servis portu bırakırsa o alır ve ana servis bir
// daha hazır olamaz. Ana başlatma, hiçbir şey durdurulmadan reddedilir.
func TestMainStartRefusedWhileWorktreeIsStillBuilding(t *testing.T) {
	f := newStartFixture(t)
	ctx := context.Background()
	now := time.Now().UTC()
	launcher := func(id, command string, ports ...int) domain.CommandDefinition {
		c := domain.CommandDefinition{ID: id, Name: id, Command: command, Cwd: f.main, Kind: "service", ConcurrencyPolicy: "forbid", CreatedAt: now, UpdatedAt: now}
		for _, port := range ports {
			c.ExpectedPorts = append(c.ExpectedPorts, domain.ExpectedPort{Port: port})
		}
		return c
	}
	replacer := launcher("replacer", "sleep 31", f.held)
	replacer.ConcurrencyPolicy = "replace"
	jwt := launcher("jwt", "sleep 32", f.held)              // aynı portları kullanan ikinci launcher
	gateway := launcher("gateway", "sleep 33", freeBase(t)) // sabit portu yalnız bloğunda
	gateway.Worktree = &domain.WorktreeSpec{HeldPorts: []int{f.held}}
	side := launcher("side", "sleep 34")
	other := launcher("other", "sleep 35")
	task := launcher("task", "sleep 36", f.held)
	task.Kind = "task"
	for _, c := range []domain.CommandDefinition{replacer, jwt, gateway, side, other, task} {
		f.save(c)
	}
	stack := func(id string, members ...string) string {
		s := domain.Stack{ID: id, Name: id, StartStrategy: "sequential", FailurePolicy: "continue", CreatedAt: now, UpdatedAt: now}
		for i, member := range members {
			s.Members = append(s.Members, domain.StackMember{CommandID: member, Position: i, WaitFor: "spawn"})
		}
		if err := f.s.SaveStack(ctx, &s); err != nil {
			t.Fatal(err)
		}
		return s.ID
	}
	running := stack("running", "side", f.c.ID)
	fresh := stack("fresh", "other", "jwt")

	must := func(run *domain.Run, err error) *domain.Run {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return run
	}
	main := f.requireActive(must(f.m.StartCommand(ctx, f.c.ID, "")).ID)
	old := f.requireActive(must(f.m.StartCommand(ctx, "replacer", "")).ID)
	sideRun := f.requireActive(must(f.m.StartCommand(ctx, "side", "")).ID)
	f.hold()
	tree := f.start(f.linked) // moved portu hiç dinlemiyor: hâlâ derleniyor

	blocked := func(action string, err error) {
		t.Helper()
		if !errors.Is(err, ErrMainBlocked) || !strings.Contains(err.Error(), tree.Label) || !strings.Contains(err.Error(), strconv.Itoa(f.held)) {
			t.Fatalf("%s: err=%v", action, err)
		}
	}
	untouched := func(action string, before domain.Run) {
		t.Helper()
		if got := f.requireActive(before.ID); got.RootPID != before.RootPID || got.StopReason != "" {
			t.Fatalf("%s stopped %s: %+v", action, before.Label, got)
		}
	}
	_, err := f.m.RestartCommand(ctx, f.c.ID)
	blocked("RestartCommand", err)
	untouched("RestartCommand", main)
	_, err = f.m.Restart(ctx, main.ID)
	blocked("Restart run", err)
	untouched("Restart run", main)
	_, err = f.m.StartCommand(ctx, "replacer", "")
	blocked("replace start", err)
	untouched("replace start", old)
	if _, err = f.m.StartCommand(ctx, f.c.ID, ""); !errors.Is(err, ErrAlreadyRunning) {
		t.Fatalf("running launcher: err=%v", err)
	}
	_, err = f.m.RestartStack(ctx, running)
	blocked("RestartStack", err)
	untouched("RestartStack", main)
	untouched("RestartStack", sideRun)

	f.release() // ana servis portu bıraktı
	f.stop(main.ID)
	for _, id := range []string{f.c.ID, "jwt", "gateway"} {
		_, err = f.m.StartCommand(ctx, id, "")
		blocked("StartCommand "+id, err)
	}
	_, err = f.m.StartStack(ctx, fresh)
	blocked("StartStack", err)
	if active, _ := f.s.ActiveRunsForCommand(ctx, "other"); len(active) != 0 {
		t.Fatalf("stack partially started: %+v", active)
	}
	_, err = f.m.RunCheck(ctx, domain.CheckDefinition{ID: "check", Name: "check", OwnerType: "command", OwnerID: "task", Kind: "command", CommandID: "task"}, nil)
	blocked("command check", err)
	_, err = f.m.StartLinked(ctx, domain.StartSpec{Command: "sleep 37", Cwd: f.main, CommandDefinitionID: "jwt"})
	blocked("linked run", err)
	// Sabit portu kullanmayan başlatma etkilenmez.
	must(f.m.StartCommand(ctx, "other", ""))
	must(f.m.StartLinked(ctx, domain.StartSpec{Command: "sleep 38", Cwd: f.main}))

	// Taşınan port dinlenince worktree hazırdır ve ana servis başlayabilir.
	listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(tree.Worktree.Ports[0].Port)))
	if err != nil {
		t.Fatal(err)
	}
	f.stop(must(f.m.StartCommand(ctx, f.c.ID, "")).ID)
	_ = listener.Close()
	_, err = f.m.StartCommand(ctx, f.c.ID, "")
	blocked("not listening again", err)
	f.stop(tree.ID)
	f.requireActive(must(f.m.StartCommand(ctx, f.c.ID, "")).ID)
}

// Yığın yeniden başlatılırken denetim ile başlatma arasına worktree başlatması giremez.
func TestWorktreeStartRefusedDuringMainStackRestart(t *testing.T) {
	f := newStartFixture(t)
	ctx := context.Background()
	now := time.Now().UTC()
	// Sabit portu bloğunda tutan ve hiç hazır olmayan üye: yığın yeniden başlatması onu beklerken sürer.
	gateway := domain.CommandDefinition{ID: "gateway", Name: "gateway", Command: "sleep 33", Cwd: f.main, Kind: "service", ConcurrencyPolicy: "forbid", ExpectedPorts: []domain.ExpectedPort{{Port: freeBase(t)}}, Worktree: &domain.WorktreeSpec{HeldPorts: []int{f.held}}, CreatedAt: now, UpdatedAt: now}
	f.save(gateway)
	stack := domain.Stack{ID: "stack", Name: "stack", StartStrategy: "parallel", FailurePolicy: "stop", Members: []domain.StackMember{{CommandID: "gateway", WaitFor: "ready", WaitTimeoutMS: 3000}}, CreatedAt: now, UpdatedAt: now}
	if err := f.s.SaveStack(ctx, &stack); err != nil {
		t.Fatal(err)
	}
	f.hold()
	result := make(chan error, 1)
	go func() {
		_, err := f.m.RestartStack(ctx, stack.ID)
		result <- err
	}()
	waitUntil(t, "stack member did not start", func() bool {
		active, err := f.s.ActiveRunsForCommand(ctx, "gateway")
		return err == nil && len(active) == 1
	})
	if _, err := f.m.StartWorktree(ctx, f.c.ID, WorktreeStart{Path: f.linked}); !errors.Is(err, ErrWorktree) || !strings.Contains(err.Error(), "yeniden başlatılıyor") {
		t.Fatalf("err=%v", err)
	}
	<-result
	f.start(f.linked)
}

// TestHelperTakePort derlemesi bittikten sonra sabit portu alan bir servisi taklit eder; yalnız alt süreç olarak koşar.
func TestHelperTakePort(t *testing.T) {
	port := os.Getenv("AGENTSHELL_TEST_TAKE")
	if port == "" {
		t.Skip("yalnız alt süreç olarak koşar")
	}
	for _, err := os.Stat(os.Getenv("AGENTSHELL_TEST_GATE")); err != nil; _, err = os.Stat(os.Getenv("AGENTSHELL_TEST_GATE")) {
		time.Sleep(20 * time.Millisecond)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:"+port)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	time.Sleep(time.Minute)
}

func TestWorktreeRunTakingAHeldPortIsStopped(t *testing.T) {
	f := newStartFixture(t, 500*time.Millisecond)
	gate := filepath.Join(t.TempDir(), "built")
	f.c.Env["AGENTSHELL_TEST_TAKE"] = strconv.Itoa(f.held)
	f.c.Env["AGENTSHELL_TEST_GATE"] = gate
	f.c.Command = `exec "` + os.Args[0] + `" -test.run='^TestHelperTakePort$'`
	f.save(f.c)
	f.hold()
	run := f.start(f.linked)
	f.release() // ana servis durdu
	writeFile(t, gate, "")
	stopped := waitInactive(t, f.s, run.ID)
	if stopped.Status != domain.RunStopped && stopped.Status != domain.RunKilled {
		t.Fatalf("status=%s", stopped.Status)
	}
	want := "sabit " + strconv.Itoa(f.held) + " portunu aldı"
	if !strings.Contains(stopped.StopReason, want) {
		t.Fatalf("reason=%q", stopped.StopReason)
	}
	waitOutput(t, f.m, run.ID, want)
}

func TestNoWorktreeProcessStartsAfterClose(t *testing.T) {
	for _, action := range []string{"start", "restart"} {
		t.Run(action, func(t *testing.T) {
			f := newStartFixture(t)
			ctx := context.Background()
			f.hold()
			var run *domain.Run
			if action == "restart" {
				run = f.start(f.linked)
				f.stop(run.ID) // bitmiş Run: "durdu" reddi devreye girmez
			}
			before, err := f.s.RunsForCommand(ctx, f.c.ID, 10)
			if err != nil {
				t.Fatal(err)
			}
			waiting, release := f.blockPrecheck()
			result := make(chan error, 1)
			go func() {
				var err error
				if action == "start" {
					_, err = f.m.StartWorktree(ctx, f.c.ID, WorktreeStart{Path: f.linked})
				} else {
					_, err = f.m.Restart(ctx, run.ID)
				}
				result <- err
			}()
			waiting()
			f.m.Close()
			release()
			if err = <-result; !errors.Is(err, ErrWorktree) || !strings.Contains(err.Error(), "kapanıyor") {
				t.Fatalf("err=%v", err)
			}
			if after, listErr := f.s.RunsForCommand(ctx, f.c.ID, 10); listErr != nil || len(after) != len(before) {
				t.Fatalf("a process was started: %+v err=%v", after, listErr)
			}
		})
	}
}

func TestRestartWorktreeRunRecreatesEnvLink(t *testing.T) {
	f := newStartFixture(t)
	ctx := context.Background()
	f.hold()
	link := filepath.Join(f.linked, ".env")
	run := f.start(f.linked)
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	restarted, err := f.m.Restart(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if target, linkErr := os.Readlink(link); linkErr != nil || target != filepath.Join(f.main, ".env") {
		t.Fatalf("target=%s err=%v", target, linkErr)
	}
	// Bağlantı kurulamıyorsa eski Run çalışmaya devam eder.
	if err = os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(filepath.Join(f.linked, ".gitignore")); err != nil {
		t.Fatal(err)
	}
	current := f.requireActive(restarted.ID)
	if _, err = f.m.Restart(ctx, restarted.ID); !errors.Is(err, ErrWorktree) || !strings.Contains(err.Error(), "ignore etmiyor") {
		t.Fatalf("err=%v", err)
	}
	if got := f.requireActive(restarted.ID); got.RootPID != current.RootPID || len(f.activeWorktreeRuns()) != 1 {
		t.Fatalf("old run changed: %+v", got)
	}
}

// commandMu'yu 10 dakikaya dek compose up bekleyen docker başlatması tutabilir ve o görevi Close durdurur.
func TestCloseDoesNotWaitForCommandLock(t *testing.T) {
	m, _ := testManager(t, 200*time.Millisecond)
	m.commandMu.Lock()
	defer m.commandMu.Unlock()
	done := make(chan struct{})
	go func() {
		m.Close()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Close waited for commandMu")
	}
}

// Denetimi geçip Start içinde olan worktree başlatmasını Close bekler: doğan süreç kapanışın listesine girer ve durdurulur.
func TestCloseStopsAWorktreeStartInFlight(t *testing.T) {
	m, s := testManager(t, 200*time.Millisecond)
	release, err := m.holdSpawn()
	if err != nil {
		t.Fatal(err)
	}
	reached := make(chan struct{})
	m.OnClose(func() { close(reached) })
	done := make(chan struct{})
	go func() {
		m.Close()
		close(done)
	}()
	<-reached
	run, err := m.Start(context.Background(), domain.StartSpec{Command: "sleep 30", Cwd: t.TempDir()})
	release()
	if err != nil {
		t.Fatal(err)
	}
	<-done
	if saved := waitInactive(t, s, run.ID); saved.StopReason != "AgentShell Runtime shutting down" {
		t.Fatalf("run=%+v", saved)
	}
	if _, err = m.holdSpawn(); !errors.Is(err, ErrWorktree) || !strings.Contains(err.Error(), "kapanıyor") {
		t.Fatalf("spawn after close: %v", err)
	}
}

// Kilit beklerken vazgeçilen yeniden başlatma, durdurma beklemesi boyunca kilidi tutmaz ve Run'a dokunmaz.
func TestRestartAbandonedWhileWaitingForTheCommandLock(t *testing.T) {
	m, s := testManager(t, 3*time.Second)
	ctx := context.Background()
	now := time.Now().UTC()
	c := domain.CommandDefinition{ID: "cmd", Name: "svc", Command: "sleep 30", Cwd: t.TempDir(), Kind: "service", ConcurrencyPolicy: "forbid", CreatedAt: now, UpdatedAt: now}
	if err := s.SaveCommand(ctx, &c); err != nil {
		t.Fatal(err)
	}
	run, err := m.StartCommand(ctx, c.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	m.commandMu.Lock()
	locked := true
	defer func() {
		if locked {
			m.commandMu.Unlock()
		}
	}()
	abandoned, cancel := context.WithCancel(ctx)
	defer cancel()
	result := make(chan error, 1)
	go func() {
		_, err := m.Restart(abandoned, run.ID)
		result <- err
	}()
	// İsteğin gerçekten kilitte beklediği yığın izinden anlaşılır.
	waitUntil(t, "restart did not reach the command lock", func() bool {
		stacks := make([]byte, 1<<20)
		for _, goroutine := range strings.Split(string(stacks[:runtime.Stack(stacks, true)]), "\n\n") {
			if strings.Contains(goroutine, "sync.(*Mutex).Lock") && strings.Contains(goroutine, "(*Manager).Restart(") {
				return true
			}
		}
		return false
	})
	cancel()
	m.commandMu.Unlock()
	locked = false
	unlocked := time.Now()
	if err = <-result; !errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v", err)
	}
	if held := time.Since(unlocked); held > 2*time.Second {
		t.Fatalf("lock held for %s after the request was abandoned", held)
	}
	saved, err := s.Run(ctx, run.ID)
	if err != nil || saved.Status != domain.RunRunning || saved.RootPID != run.RootPID {
		t.Fatalf("run changed: %+v err=%v", saved, err)
	}
}

// Kapanış yeniden başlatmanın durdurması ile başlatması arasında başlarsa yeni süreç doğmaz.
func TestRestartDoesNotStartWhenShutdownBeginsWhileStopping(t *testing.T) {
	f := newStartFixture(t)
	f.c.Command = `trap '' TERM; echo ready; sleep 30`
	f.save(f.c)
	f.hold()
	run := f.start(f.linked)
	waitOutput(t, f.m, run.ID, "ready")
	result := make(chan error, 1)
	go func() {
		_, err := f.m.Restart(context.Background(), run.ID)
		result <- err
	}()
	waitUntil(t, "old run was not asked to stop", func() bool {
		r, err := f.s.Run(context.Background(), run.ID)
		return err == nil && r.Status != domain.RunRunning
	})
	f.m.Close()
	if err := <-result; !errors.Is(err, ErrWorktree) || !strings.Contains(err.Error(), "kapanıyor") {
		t.Fatalf("err=%v", err)
	}
	if active := f.activeWorktreeRuns(); len(active) != 0 {
		t.Fatalf("a process was started: %+v", active)
	}
}
