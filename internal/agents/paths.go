package agents

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

var (
	// Komutun başındaki "cd <dir> &&" (ya da ";") hedefi.
	leadingCdPattern = regexp.MustCompile(`^\s*cd\s+("[^"]+"|'[^']+'|[^\s;&|]+)\s*(?:&&|;)`)
	// "git -C <dir>" hedefleri; komutun neresinde olursa olsun.
	gitDirPattern = regexp.MustCompile(`\bgit\s+-C\s+("[^"]+"|'[^']+'|[^\s;&|]+)`)
)

// ToolDirs bir araç çağrısının dokunduğu mutlak dizinleri döner: tool_input.file_path'in dizini,
// tool_input.cwd, tool_input.path ve Bash komutundaki yazan git çağrısının dizini, `git -C <dir>` ile baştaki `cd <dir> &&` hedefi.
// Göreli yollar h.Cwd'ye eklenir, `~` ev dizinine açılır; tekrarlar atılır, sıra korunur.
func ToolDirs(h HookInput) []string {
	var input map[string]any
	if len(h.ToolInput) == 0 || json.Unmarshal(h.ToolInput, &input) != nil {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	add := func(dir string) {
		dir = absDir(dir, h.Cwd)
		if dir != "" && !seen[dir] {
			seen[dir] = true
			out = append(out, dir)
		}
	}
	if p, ok := input["file_path"].(string); ok && p != "" {
		if abs := absDir(p, h.Cwd); abs != "" {
			add(filepath.Dir(abs))
		}
	}
	for _, key := range []string{"cwd", "path"} {
		if p, ok := input[key].(string); ok {
			add(p)
		}
	}
	if command, ok := input["command"].(string); ok && h.ToolName == "Bash" {
		// Yazan git çağrısının dizini önce gelir: "cd /a && ...; cd /b && git commit" /b'ye yazar.
		if dir := gitCallDir(command, h.Cwd, gitWritePattern); dir != h.Cwd {
			add(dir)
		}
		if m := leadingCdPattern.FindStringSubmatch(command); m != nil {
			add(unquote(m[1]))
		}
		for _, m := range gitDirPattern.FindAllStringSubmatch(command, -1) {
			add(unquote(m[1]))
		}
	}
	return out
}

func unquote(s string) string {
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') {
		return s[1 : len(s)-1]
	}
	return s
}

// absDir yolu mutlaklaştırır; göreli yol için cwd yoksa boş döner.
func absDir(p, cwd string) string {
	if p == "" {
		return ""
	}
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		p = filepath.Join(home, strings.TrimPrefix(p, "~"))
	}
	if !filepath.IsAbs(p) {
		if cwd == "" {
			return ""
		}
		p = filepath.Join(cwd, p)
	}
	return filepath.Clean(p)
}

// GitFacts bir dizinin içinde bulunduğu git deposunu anlatır.
type GitFacts struct {
	RepoRoot string
	Branch   string
	Worktree bool
}

type gitRoot struct {
	facts   GitFacts
	expires time.Time
}

type gitDir struct {
	root    string
	ok      bool
	expires time.Time
}

// GitResolver dizinden depo kökünü, dalı ve worktree olup olmadığını bulur. Sonuçlar dizin başına
// ve kök başına ttl süresince önbelleklenir; repo olmayan dizin de önbelleklenir.
type GitResolver struct {
	run func(dir string, args ...string) (string, error)
	ttl time.Duration
	now func() time.Time

	mu    sync.Mutex
	dirs  map[string]gitDir
	roots map[string]gitRoot
}

// NewGitResolver run ile git çalıştıran bir çözücü kurar (üretimde NewExecGitRunner, ttl 60 sn).
func NewGitResolver(run func(dir string, args ...string) (string, error), ttl time.Duration) *GitResolver {
	return &GitResolver{run: run, ttl: ttl, now: time.Now, dirs: map[string]gitDir{}, roots: map[string]gitRoot{}}
}

// Resolve dizinin git bilgisini döner; dizin bir depo içinde değilse ok false olur.
func (r *GitResolver) Resolve(dir string) (GitFacts, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	d, cached := r.dirs[dir]
	if !cached || !now.Before(d.expires) {
		top, err := r.run(dir, "rev-parse", "--show-toplevel")
		top = strings.TrimSpace(top)
		d = gitDir{root: top, ok: err == nil && top != "", expires: now.Add(r.ttl)}
		r.dirs[dir] = d
	}
	if !d.ok {
		return GitFacts{}, false
	}
	if c, ok := r.roots[d.root]; ok && now.Before(c.expires) {
		return c.facts, true
	}
	facts := GitFacts{RepoRoot: d.root}
	if branch, err := r.run(d.root, "rev-parse", "--abbrev-ref", "HEAD"); err == nil {
		facts.Branch = strings.TrimSpace(branch)
	}
	if common, err := r.run(d.root, "rev-parse", "--git-common-dir"); err == nil {
		common = strings.TrimSpace(common)
		if !filepath.IsAbs(common) {
			common = filepath.Join(d.root, common)
		}
		facts.Worktree = filepath.Clean(common) != filepath.Join(d.root, ".git")
	}
	r.roots[d.root] = gitRoot{facts: facts, expires: now.Add(r.ttl)}
	return facts, true
}

// gitTimeout tek bir git çağrısının üst süre sınırıdır; hook yolunu yavaşlatmamak için kısa tutulur.
const gitTimeout = 2 * time.Second

// NewExecGitRunner `git -C dir args...` çalıştırıp kırpılmış stdout'u döner; 2 sn sonra iptal eder.
func NewExecGitRunner() func(dir string, args ...string) (string, error) {
	return func(dir string, args ...string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
		defer cancel()
		out, err := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...).Output()
		return strings.TrimSpace(string(out)), err
	}
}
