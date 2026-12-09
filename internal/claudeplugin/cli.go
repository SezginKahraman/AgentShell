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
type ExecCLI struct{ Tasks TaskRunner }

func (c ExecCLI) Run(ctx context.Context, args ...string) (string, error) {
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = shellQuote(a)
	}
	return c.Tasks.RunTask(ctx, "claude "+strings.Join(args, " "), "claude "+strings.Join(quoted, " "))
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
func ProbeCLI(ctx context.Context) (version string, found bool) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, "/bin/sh", "-lc", "command -v claude >/dev/null 2>&1 && claude --version")
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return "", false
	}
	line, _, _ := strings.Cut(strings.TrimSpace(out.String()), "\n")
	return strings.TrimSpace(line), line != ""
}
