package agents

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func toolInput(t *testing.T, tool, cwd string, input map[string]any) HookInput {
	t.Helper()
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	return HookInput{HookEventName: "PostToolUse", ToolName: tool, Cwd: cwd, ToolInput: raw}
}

func TestToolDirs(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		in   HookInput
		want []string
	}{
		{"edit file_path", toolInput(t, "Edit", "/p", map[string]any{"file_path": "/a/b/c.go"}), []string{"/a/b"}},
		{"agentshell run cwd", toolInput(t, "mcp__agentshell__run", "/p", map[string]any{"cwd": "/x", "command": "ls"}), []string{"/x"}},
		{"grep path", toolInput(t, "Grep", "/p", map[string]any{"path": "/src", "pattern": "x"}), []string{"/src"}},
		{"bash cd", toolInput(t, "Bash", "/p", map[string]any{"command": "cd /repo && go test ./..."}), []string{"/repo"}},
		{"bash cd semicolon quoted", toolInput(t, "Bash", "/p", map[string]any{"command": `cd "/my repo"; ls`}), []string{"/my repo"}},
		{"bash git -C relative", toolInput(t, "Bash", "/p/q", map[string]any{"command": "git -C ../hotel status"}), []string{"/p/hotel"}},
		{"bash git -C after pipe", toolInput(t, "Bash", "/p", map[string]any{"command": "git -C /a log | head && git -C /b status"}), []string{"/a", "/b"}},
		{"bash plain", toolInput(t, "Bash", "/p", map[string]any{"command": "ls"}), nil},
		{"bash cd not leading", toolInput(t, "Bash", "/p", map[string]any{"command": "echo hi && cd /nope"}), nil},
		{"relative file_path", toolInput(t, "Read", "/p/q", map[string]any{"file_path": "src/x.go"}), []string{"/p/q/src"}},
		{"tilde", toolInput(t, "Glob", "/p", map[string]any{"path": "~/projects"}), []string{filepath.Join(home, "projects")}},
		{"dedupe keeps order", toolInput(t, "mcp__agentshell__run", "/p", map[string]any{"cwd": "/x", "file_path": "/x/f", "path": "/y"}), []string{"/x", "/y"}},
		{"relative without cwd skipped", toolInput(t, "Read", "", map[string]any{"file_path": "x.go"}), nil},
		{"no tool_input", HookInput{Cwd: "/p"}, nil},
		{"malformed tool_input", HookInput{Cwd: "/p", ToolInput: json.RawMessage(`[1,2]`)}, nil},
	}
	for _, c := range cases {
		got := ToolDirs(c.in)
		if len(got) == 0 && len(c.want) == 0 {
			continue
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

type fakeGit struct {
	calls  int
	root   string
	common string
	branch string
	err    error
}

func (f *fakeGit) run(dir string, args ...string) (string, error) {
	f.calls++
	if f.err != nil {
		return "", f.err
	}
	switch strings.Join(args, " ") {
	case "rev-parse --show-toplevel":
		return f.root, nil
	case "rev-parse --abbrev-ref HEAD":
		return f.branch, nil
	case "rev-parse --git-common-dir":
		return f.common, nil
	}
	return "", errors.New("unexpected git args: " + strings.Join(args, " "))
}

func TestGitResolverCaches(t *testing.T) {
	f := &fakeGit{root: "/repo", common: ".git", branch: "feature/HOT-1-x"}
	r := NewGitResolver(f.run, time.Minute)
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	r.now = func() time.Time { return now }

	facts, ok := r.Resolve("/repo/sub")
	if !ok || facts.RepoRoot != "/repo" || facts.Branch != "feature/HOT-1-x" || facts.Worktree {
		t.Fatalf("facts=%+v ok=%v", facts, ok)
	}
	first := f.calls
	if first == 0 {
		t.Fatal("git hiç çağrılmadı")
	}
	if _, ok = r.Resolve("/repo/sub"); !ok || f.calls != first {
		t.Fatalf("aynı dizin ttl içinde yeniden çözüldü: %d != %d", f.calls, first)
	}
	// Başka dizin aynı kökte: yalnız kök bulma çağrısı yapılır, dal/ortak dizin kökten önbellekten gelir.
	if _, ok = r.Resolve("/repo/other"); !ok || f.calls != first+1 {
		t.Fatalf("kök önbelleği kullanılmadı: %d, beklenen %d", f.calls, first+1)
	}
	now = now.Add(2 * time.Minute)
	if _, ok = r.Resolve("/repo/sub"); !ok || f.calls <= first+1 {
		t.Fatalf("ttl sonrası yeniden çağrılmalıydı: %d", f.calls)
	}
}

func TestGitResolverNotARepo(t *testing.T) {
	f := &fakeGit{err: errors.New("fatal: not a git repository")}
	r := NewGitResolver(f.run, time.Minute)
	if _, ok := r.Resolve("/tmp/none"); ok {
		t.Fatal("repo olmayan dizin ok=true döndü")
	}
	calls := f.calls
	if _, ok := r.Resolve("/tmp/none"); ok || f.calls != calls {
		t.Fatalf("olumsuz sonuç önbelleklenmedi: ok=%v calls=%d/%d", ok, f.calls, calls)
	}
}

func TestGitResolverWorktree(t *testing.T) {
	f := &fakeGit{root: "/wt", common: "/main/.git", branch: "feature/x"}
	r := NewGitResolver(f.run, time.Minute)
	facts, ok := r.Resolve("/wt")
	if !ok || !facts.Worktree || facts.RepoRoot != "/wt" {
		t.Fatalf("facts=%+v ok=%v", facts, ok)
	}
}

func TestExecGitRunnerAgainstRealRepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git yok")
	}
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	main := filepath.Join(base, "main")
	wt := filepath.Join(base, "wt")
	git := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-C", dir}, args...)...)
		if out, runErr := cmd.CombinedOutput(); runErr != nil {
			t.Fatalf("git %v: %v\n%s", args, runErr, out)
		}
	}
	if err = os.MkdirAll(main, 0o755); err != nil {
		t.Fatal(err)
	}
	git(main, "init", "-q", "-b", "master")
	git(main, "commit", "-q", "--allow-empty", "-m", "init")
	git(main, "worktree", "add", "-q", "-b", "feature/HOT-9-x", wt)

	r := NewGitResolver(NewExecGitRunner(), time.Minute)
	m, ok := r.Resolve(main)
	if !ok || m.RepoRoot != main || m.Branch != "master" || m.Worktree {
		t.Fatalf("main: %+v ok=%v", m, ok)
	}
	w, ok := r.Resolve(wt)
	if !ok || w.RepoRoot != wt || w.Branch != "feature/HOT-9-x" || !w.Worktree {
		t.Fatalf("worktree: %+v ok=%v", w, ok)
	}
	if _, ok = r.Resolve(base); ok {
		t.Fatal("repo dışı dizin ok=true döndü")
	}
}
