// Package teamtest ekip kayıt defteri testleri için yerel git depoları kurar (yalnız testlerden içe aktarılır; üretim ikilisine girmez).
package teamtest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Repo bir yerel git deposudur (çalışma ağacı olan, "main" dallı).
type Repo struct {
	t   *testing.T
	Dir string
}

// Isolate git'in kullanıcı yapılandırmasından etkilenmemesi için HOME'u boş bir klasöre çevirir ve onu döner (testin kendi ev klasörü).
func Isolate(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, ".gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	return home
}

// New files içeriğiyle bir depo oluşturur ve ilk işlemeyi yapar.
func New(t *testing.T, files map[string]string) *Repo {
	t.Helper()
	repo := &Repo{t: t, Dir: t.TempDir()}
	repo.git("init", "-q", "-b", "main")
	repo.Commit(files, "ilk")
	return repo
}

func (r *Repo) git(args ...string) string {
	r.t.Helper()
	full := append([]string{"-c", "user.name=test", "-c", "user.email=test@example.test", "-c", "commit.gpgsign=false", "-c", "protocol.file.allow=always", "-c", "core.hooksPath=/dev/null"}, args...)
	cmd := exec.Command("git", full...)
	cmd.Dir = r.Dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// Git deponun içinde ham bir git komutu çalıştırır.
func (r *Repo) Git(args ...string) string { return r.git(args...) }

// Write dosyaları çalışma ağacına yazar (içerik "" ise dosyayı siler); işleme yapmaz.
func (r *Repo) Write(files map[string]string) {
	r.t.Helper()
	for name, content := range files {
		path := filepath.Join(r.Dir, filepath.FromSlash(name))
		if content == "" {
			_ = os.RemoveAll(path)
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			r.t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			r.t.Fatal(err)
		}
	}
}

// Symlink çalışma ağacında bir sembolik bağ oluşturur.
func (r *Repo) Symlink(name, target string) {
	r.t.Helper()
	path := filepath.Join(r.Dir, filepath.FromSlash(name))
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	_ = os.RemoveAll(path)
	if err := os.Symlink(target, path); err != nil {
		r.t.Fatal(err)
	}
}

// Commit dosyaları yazar ve hepsini işler.
func (r *Repo) Commit(files map[string]string, message string) {
	r.t.Helper()
	r.Write(files)
	r.git("add", "-A")
	r.git("commit", "-q", "--allow-empty", "-m", message)
}

// Branch yeni bir dal açar ve ona geçer; Checkout dala döner; Tag mevcut işlemeye etiket koyar.
func (r *Repo) Branch(name string)   { r.t.Helper(); r.git("checkout", "-q", "-b", name) }
func (r *Repo) Checkout(name string) { r.t.Helper(); r.git("checkout", "-q", name) }
func (r *Repo) Tag(name string)      { r.t.Helper(); r.git("tag", name) }

// URL deponun file:// adresidir (yalnız test kipinde kabul edilir).
func (r *Repo) URL() string { return "file://" + r.Dir }

// Run korumasız, düz bir git komutu çalıştırır (kullanıcı yapılandırması etkindir): korumanın anlamlı olduğunu karşılaştırmak içindir.
func Run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}
