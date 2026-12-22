package runtime

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/agents"
	"github.com/agentshell/agentshell/internal/domain"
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

	restarted, err := m.Restart(ctx, tree.ID)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := s.Run(ctx, restarted.ID)
	if err != nil || saved.Worktree == nil || saved.Worktree.Path != "/tmp/worktree" || saved.Worktree.Branch != "feature/x" {
		t.Fatalf("restarted=%+v err=%v", saved, err)
	}
	_, _ = m.Stop(ctx, restarted.ID)
	_ = waitInactive(t, s, restarted.ID)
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
		"düz dizin":                 {main, t.TempDir(), "git"},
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
