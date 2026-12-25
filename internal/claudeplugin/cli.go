package claudeplugin

import (
	"bytes"
	"context"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// CLI `claude` komutunu çalıştırır ve çıktısını döner. Üretimde ExecCLI, testlerde sahte bir uygulama kullanılır.
type CLI interface {
	Run(ctx context.Context, args ...string) (output string, err error)
}

// TaskRunner bir kabuk komutunu görünür bir AgentShell görev Run'ı olarak çalıştırıp bitmesini bekler.
// runtime.Manager bunu karşılar; paket runtime'a bağlanmasın diye arayüz burada durur.
type TaskRunner interface {
	RunTask(ctx context.Context, label, command string) (output string, err error)
}

// ExecCLI her `claude` çağrısını TaskRunner üzerinden bir görev Run'ı olarak yürütür. Komut kullanıcının oturum
// kabuğuyla (sh -lc) çalıştığından `claude` oturum PATH'inde bulunur, daemon'un PATH'inde olması gerekmez.
// Find, `claude` oturum PATH'inde yoksa kullanılacak ikilinin yoludur (VS Code eklentisinin ya da Claude Desktop'ın kendi ikilisi); boş dönebilir.
type ExecCLI struct {
	Tasks TaskRunner
	Find  func(ctx context.Context) string
}

// withFallback PATH'te claude yoksa adı verilen ikiliye bağlar.
func withFallback(ctx context.Context, find func(ctx context.Context) string, command string) string {
	if find == nil {
		return command
	}
	path := find(ctx)
	if path == "" {
		return command
	}
	return "command -v claude >/dev/null 2>&1 || claude() { " + shellQuote(path) + ` "$@"; }; ` + command
}

func (c ExecCLI) Run(ctx context.Context, args ...string) (string, error) {
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = shellQuote(a)
	}
	return c.Tasks.RunTask(ctx, "claude "+strings.Join(args, " "), withFallback(ctx, c.Find, "claude "+strings.Join(quoted, " ")))
}

var safeShellWord = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)

// shellQuote argümanı sh için tek tırnakla korur; güvenli karakterlerden oluşuyorsa olduğu gibi bırakır.
func shellQuote(arg string) string {
	if safeShellWord.MatchString(arg) {
		return arg
	}
	return "'" + strings.ReplaceAll(arg, "'", `'\''`) + "'"
}

// ProbeCLI `claude` komutunu kullanıcının oturum kabuğuyla arar ve sürüm satırını döner. Salt okunur bir yoklamadır:
// Ayarlar durumu her okunduğunda Run kaydı oluşmasın diye görev Run'ı olarak kaydedilmez.
func ProbeCLI(ctx context.Context, find func(ctx context.Context) string) (version string, found bool) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, "/bin/sh", "-lc", withFallback(ctx, find, "command -v claude >/dev/null 2>&1 && claude --version"))
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return "", false
	}
	line, _, _ := strings.Cut(strings.TrimSpace(out.String()), "\n")
	return strings.TrimSpace(line), line != ""
}
