package chat

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

// CLI kaynakları (CLIInfo.Source).
const (
	SourceSetting = "setting"
	SourceVSCode  = "vscode"
	SourcePath    = "path"
	SourceDesktop = "desktop"
)

// CLIInfo çözülen claude ikilisidir: yol, nereden geldiği, `--version` çıktısı ve çözülemediyse hata. Ayarlar sayfası bunu gösterir.
type CLIInfo struct {
	Path    string `json:"path"`
	Source  string `json:"source"`
	Version string `json:"version,omitempty"`
	Error   string `json:"error,omitempty"`
}

// ErrCLINotFound hiçbir claude ikilisi bulunamadığında döner.
var ErrCLINotFound = errors.New("claude bulunamadı")

var vscodeExtension = regexp.MustCompile(`^anthropic\.claude-code-(\d+(?:\.\d+)*)-`)

// ResolveCLI claude ikilisini çözer. Sıra: claude_cli_path ayarı (verilmişse tek başına geçerlidir, çalıştırılabilir olmalı), ~/.vscode/extensions altındaki en yeni
// anthropic.claude-code-<sürüm>-<platform>/resources/native-binary/claude, sonra PATH'teki `claude`, en son Claude Desktop'ın kendi indirdiği ikili. lookPath testler içindir (nil ise exec.LookPath).
func ResolveCLI(setting, home string, lookPath func(string) (string, error)) (path, source string, err error) {
	if setting = strings.TrimSpace(setting); setting != "" {
		if !filepath.IsAbs(setting) || !executableFile(setting) {
			return "", SourceSetting, fmt.Errorf("%w: ayarlı yol çalıştırılabilir bir dosya değil: %s", ErrCLINotFound, setting)
		}
		return setting, SourceSetting, nil
	}
	if home != "" {
		if best := newestVSCodeBinary(filepath.Join(home, ".vscode", "extensions")); best != "" {
			return best, SourceVSCode, nil
		}
	}
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	if found, lookErr := lookPath("claude"); lookErr == nil && found != "" {
		return found, SourcePath, nil
	}
	if best := newestDesktopBinary(home); best != "" {
		return best, SourceDesktop, nil
	}
	return "", SourcePath, ErrCLINotFound
}

func executableFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0
}

// newestVSCodeBinary uzantı klasörlerinden sürümü en yüksek olanın çalıştırılabilir claude ikilisini döner; yoksa boş.
func newestVSCodeBinary(extensions string) string {
	entries, err := os.ReadDir(extensions)
	if err != nil {
		return ""
	}
	best, bestVersion := "", []int(nil)
	for _, entry := range entries {
		match := vscodeExtension.FindStringSubmatch(entry.Name())
		if match == nil {
			continue
		}
		binary := filepath.Join(extensions, entry.Name(), "resources", "native-binary", "claude")
		if !executableFile(binary) {
			continue
		}
		version := parseVersion(match[1])
		if best == "" || compareVersions(version, bestVersion) > 0 {
			best, bestVersion = binary, version
		}
	}
	return best
}

// newestDesktopBinary Claude Desktop'ın ~/Library/Application Support/Claude/claude-code/<sürüm>/ altına indirdiği en yeni claude ikilisidir; yoksa boş.
// Yeni sürümler araya bir özet klasörü koyar.
func newestDesktopBinary(home string) string {
	if home == "" {
		return ""
	}
	root := filepath.Join(home, "Library", "Application Support", "Claude", "claude-code")
	best, bestVersion := "", []int(nil)
	for _, middle := range []string{"*", filepath.Join("*", "*")} {
		found, _ := filepath.Glob(filepath.Join(root, middle, "claude.app", "Contents", "MacOS", "claude"))
		for _, binary := range found {
			relative, _ := filepath.Rel(root, binary)
			name, _, _ := strings.Cut(relative, string(filepath.Separator))
			if version := parseVersion(name); executableFile(binary) && (best == "" || compareVersions(version, bestVersion) > 0) {
				best, bestVersion = binary, version
			}
		}
	}
	return best
}

// DefaultApp nereden açıldığı bilinmeyen sohbetin açılacağı uygulamadır: VS Code eklentisi yoksa ve Claude Desktop varsa Desktop, yoksa VS Code.
func DefaultApp(home string) string {
	if newestVSCodeBinary(filepath.Join(home, ".vscode", "extensions")) == "" && newestDesktopBinary(home) != "" {
		return domain.AppDesktop
	}
	return domain.AppVSCode
}

func parseVersion(text string) []int {
	var out []int
	for _, part := range strings.Split(text, ".") {
		n, _ := strconv.Atoi(part)
		out = append(out, n)
	}
	return out
}

func compareVersions(a, b []int) int {
	for i := 0; i < len(a) || i < len(b); i++ {
		var x, y int
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		if x != y {
			if x > y {
				return 1
			}
			return -1
		}
	}
	return 0
}

// CLIVersion `<yol> --version` çıktısının ilk satırını döner (5 sn sınırla).
func CLIVersion(ctx context.Context, path string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "--version").Output()
	if err != nil {
		return "", err
	}
	line, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	return strings.TrimSpace(line), nil
}

// CLIInfo şu an çözülen claude ikilisini ve sürümünü döner; çözülemezse Error dolu olur (Ayarlar sayfası gösterir).
func (r *Runner) CLIInfo(ctx context.Context) CLIInfo {
	path, source, err := r.cfg.CLI(ctx)
	info := CLIInfo{Path: path, Source: source}
	if err != nil {
		info.Error = err.Error()
		return info
	}
	if version, versionErr := CLIVersion(ctx, path); versionErr != nil {
		info.Error = versionErr.Error()
	} else {
		info.Version = version
	}
	return info
}
