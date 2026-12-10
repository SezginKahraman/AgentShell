package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// folderExec yerel bir komutu kabuksuz çalıştırır; testler sahtesini verir (WithFolderExec).
type folderExec struct {
	run      func(ctx context.Context, name string, args ...string) error
	lookPath func(name string) (string, error)
	goos     string
}

func defaultFolderExec() folderExec {
	return folderExec{
		run: func(ctx context.Context, name string, args ...string) error {
			ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			return exec.CommandContext(ctx, name, args...).Run()
		},
		lookPath: exec.LookPath,
		goos:     runtime.GOOS,
	}
}

// WithFolderExec klasör açma komutunun çalıştırıcısını, `code` aramasını ve işletim sistemini değiştirir (yalnız testler içindir).
func WithFolderExec(run func(ctx context.Context, name string, args ...string) error, lookPath func(string) (string, error), goos string) Option {
	return func(server *Server) { server.folders = folderExec{run: run, lookPath: lookPath, goos: goos} }
}

// openFolderInput hangi kayıtlı klasörün açılacağını söyler; istekte yol yoktur. which cwd (oturumun çalışma klasörü) ya da repo (en son dokunulan repo kökü),
// with boş (dosya yöneticisi) ya da code (VS Code).
type openFolderInput struct {
	Which string `json:"which"`
	With  string `json:"with"`
}

// agentOpenFolder POST /api/agents/{id}/open-folder: oturumun AgentShell'in zaten kaydettiği klasörünü (cwd ya da repo kökü) yerel makinede açar.
// Yol istekten gelmez; sembolik bağlar çözüldükten sonra var olan bir klasör olmalıdır. Komut kabuksuz çalışır: darwin `open <klasör>`, linux `xdg-open <klasör>`,
// `with=code` ise `code <klasör>` (PATH'te yoksa 400). Yalnız panelden çağrılabilir.
func (s *Server) agentOpenFolder(w http.ResponseWriter, r *http.Request, id string) {
	if !s.dashboardOnly(w, r) {
		return
	}
	if r.Method != http.MethodPost {
		method(w)
		return
	}
	var in openFolderInput
	if !decode(w, r, &in) {
		return
	}
	if in.Which == "" {
		in.Which = "cwd"
	}
	if (in.Which != "cwd" && in.Which != "repo") || (in.With != "" && in.With != "code") {
		writeError(w, http.StatusBadRequest, "which cwd ya da repo, with boş ya da code olmalı")
		return
	}
	session, err := s.store.AgentSession(r.Context(), id)
	if err != nil {
		fail(w, err)
		return
	}
	dir := session.Cwd
	if in.Which == "repo" {
		dir = session.RepoRoot
		if len(session.Repos) > 0 {
			dir = session.Repos[0].RepoRoot
		}
	}
	if dir == "" {
		writeError(w, http.StatusNotFound, "bu oturum için kayıtlı klasör yok")
		return
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err == nil && !filepath.IsAbs(resolved) {
		err = errors.New("mutlak değil")
	}
	if err != nil {
		writeError(w, http.StatusNotFound, "klasör artık yok: "+dir)
		return
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.IsDir() {
		writeError(w, http.StatusNotFound, "kayıtlı yol bir klasör değil: "+dir)
		return
	}
	// macOS `open` bir uygulama paketini (Foo.app) klasör gibi açmaz, çalıştırır; paket içeren yol açılmaz.
	if isBundlePath(resolved) {
		writeError(w, http.StatusBadRequest, "uygulama paketi klasör olarak açılmaz: "+dir)
		return
	}
	run := s.folders
	if run.run == nil {
		run = defaultFolderExec()
	}
	name, args, err := folderCommand(run, in.With, resolved)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := run.run(r.Context(), name, args...); err != nil {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("klasör açılamadı: %v", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "path": resolved})
}

// isBundlePath yolun herhangi bir parçası macOS paketi (.app, .bundle, .framework, .plugin, .kext, .prefPane, .appex) mı diye bakar.
func isBundlePath(path string) bool {
	for _, part := range strings.Split(path, string(filepath.Separator)) {
		switch strings.ToLower(filepath.Ext(part)) {
		case ".app", ".bundle", ".framework", ".plugin", ".kext", ".prefpane", ".appex":
			return true
		}
	}
	return false
}

// folderCommand açılacak komutu ve argümanlarını seçer; tek argüman çözülmüş mutlak klasör yoludur ("/" ile başladığı için bayrak olarak okunamaz).
func folderCommand(run folderExec, with, dir string) (string, []string, error) {
	if with == "code" {
		path, err := run.lookPath("code")
		if err != nil {
			return "", nil, errors.New("`code` PATH'te bulunamadı")
		}
		return path, []string{dir}, nil
	}
	switch run.goos {
	case "darwin":
		return "open", []string{dir}, nil
	case "linux":
		return "xdg-open", []string{dir}, nil
	}
	return "", nil, fmt.Errorf("klasör açma %s üzerinde desteklenmiyor", run.goos)
}

// chatCapabilities GET /api/chats/capabilities: panelin hangi yerel eylemleri gösterebileceği. open_folder bu işletim sisteminde klasör açma komutu var mı,
// code `code` komutu PATH'te mi ("VS Code'da aç" yalnız o zaman gösterilir).
func (s *Server) chatCapabilities(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		method(w)
		return
	}
	run := s.folders
	if run.run == nil {
		run = defaultFolderExec()
	}
	_, _, openErr := folderCommand(run, "", "/")
	_, codeErr := run.lookPath("code")
	writeJSON(w, http.StatusOK, map[string]bool{"open_folder": openErr == nil, "code": codeErr == nil})
}
