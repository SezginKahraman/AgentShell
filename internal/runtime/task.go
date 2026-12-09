package runtime

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

// runTaskTimeout RunTask'ın bir komutu beklediği en uzun süredir (plugin komutları ağ çağırabilir).
const runTaskTimeout = 2 * time.Minute

// RunTask komutu kullanıcının oturum kabuğuyla (sh -lc), kaynağı "agentshell" olan görünür bir görev Run'ı olarak
// çalıştırır, bitmesini bekler ve birleşik çıktısını döner. Sıfırdan farklı çıkış kodu ya da zaman aşımı hata sayılır;
// çıktı yine de döner. Claude eklentisi komutları (claudeplugin.TaskRunner) bunu kullanır.
func (m *Manager) RunTask(ctx context.Context, label, command string) (string, error) {
	spec := domain.StartSpec{Command: command, Cwd: m.cfg.DataDir, Label: label, Kind: "task", Source: "agentshell"}
	run, err := m.Start(ctx, spec)
	if err != nil {
		return "", err
	}
	run, err = m.Wait(ctx, run.ID, "exit", runTaskTimeout)
	if err != nil {
		return "", err
	}
	output, _ := m.Log(ctx, run.ID, "combined", 200)
	output = strings.TrimSpace(output)
	if run.Active() {
		return output, fmt.Errorf("komut %s içinde bitmedi", runTaskTimeout)
	}
	if run.ExitCode != nil && *run.ExitCode != 0 {
		return output, fmt.Errorf("çıkış kodu %d", *run.ExitCode)
	}
	if run.Status == domain.RunFailed && run.ExitCode == nil {
		return output, fmt.Errorf("komut başlatılamadı")
	}
	return output, nil
}
