package runtime

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
)

// AutostartTag bu etiketi taşıyan servis launcher'ını AgentShell açılınca başlatır.
const AutostartTag = "autostart"

// StartTagged etiketli servisleri başlatır. Çalışma anında girdi isteyen ve zaten çalışan atlanır; birinin hatası ötekileri durdurmaz.
func (m *Manager) StartTagged(ctx context.Context) {
	commands, err := m.store.Commands(ctx)
	if err != nil {
		return
	}
	for _, c := range commands {
		if c.Kind != "service" || len(c.Parameters) > 0 || !slices.Contains(c.Tags, AutostartTag) {
			continue
		}
		if _, err = m.StartCommand(ctx, c.ID, ""); err != nil && !errors.Is(err, ErrAlreadyRunning) {
			fmt.Fprintf(os.Stderr, "uyarı: %s kendiliğinden başlatılamadı: %v\n", c.Name, err)
		}
	}
}
