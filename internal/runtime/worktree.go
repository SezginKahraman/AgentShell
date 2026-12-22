package runtime

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/agentshell/agentshell/internal/agents"
	"github.com/agentshell/agentshell/internal/domain"
)

// ErrWorktree worktree çalışmasının neden başlatılamadığını saran hatadır; HTTP katmanı 409 döner.
var ErrWorktree = errors.New("worktree başlatılamadı")

// WorktreeInfo bir git worktree'sinin kök yolu ve dalıdır; detached HEAD'de dal yerine kısa commit yazılır.
type WorktreeInfo struct {
	Path   string `json:"path"`
	Branch string `json:"branch"`
	Main   bool   `json:"main"`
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

// pickSeparate her env için etkin çalışmaların tutmadığı ilk değeri seçer.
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
			return nil, fmt.Errorf("%w: %s için boş değer kalmadı; bu launcher aynı anda en fazla %d worktree çalışması açabilir", ErrWorktree, spec.Env, len(spec.Values))
		}
		picked[spec.Env] = spec.Values[i]
	}
	return picked, nil
}

// linkEnvFile worktree'de .env yoksa ana checkout'takine bağlantı kurar. Dosya hiç açılmaz; bağlantı yalnız git
// .env'i worktree'de yok sayıyorsa kurulur, yoksa sırlar commit'e girebilir.
func linkEnvFile(git gitRunner, mainRoot, worktreeRoot string) error {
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
