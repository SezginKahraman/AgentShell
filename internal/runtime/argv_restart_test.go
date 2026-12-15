package runtime

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

// Kabuksuz (Argv ile) başlatılan bir Run yeniden başlatılırken Argv doğrudan exec edilir; Command dizgesi (yalnız gösterim) asla kabuğa verilmez.
func TestRestartOfAnArgvRunReusesTheArgvAndNeverShellsTheDisplayString(t *testing.T) {
	m, s := testManager(t, 100*time.Millisecond)
	ctx := context.Background()
	marker := filepath.Join(t.TempDir(), "pwn")
	hostile := "x$(touch " + marker + ")"
	// Gösterim dizgesi kasıtlı olarak kabuğun yorumlayacağı biçimde (tırnaksız): Argv doğru kullanılırsa hiçbir şey olmaz.
	run, err := m.Start(ctx, domain.StartSpec{Command: "echo " + hostile, Argv: []string{"/bin/echo", hostile}, Kind: "task", Source: "api"})
	if err != nil {
		t.Fatal(err)
	}
	waitInactive(t, s, run.ID)
	stored, _ := s.Run(ctx, run.ID)
	if len(stored.Argv) != 2 || stored.Argv[1] != hostile {
		t.Fatalf("Argv kalıcı olmalı: %+v", stored.Argv)
	}
	again, err := m.Restart(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	waitInactive(t, s, again.ID)
	if again2, _ := s.Run(ctx, again.ID); len(again2.Argv) != 2 || again2.Argv[1] != hostile {
		t.Errorf("yeniden başlatılan Run da Argv taşımalı: %+v", again2.Argv)
	}
	if _, statErr := os.Stat(marker); !os.IsNotExist(statErr) {
		t.Fatalf("komut kabuğa verildi: %v", statErr)
	}
}

// Bağlayıcı Run'ları Run kaydından yeniden başlatılamaz (yalnız bağlayıcı yöneticisi yönetir); Argv'si olmayan eski satırlar da reddedilir ve hiçbir şey çalışmaz.
func TestRestartRefusesConnectorRunsIncludingLegacyRowsWithoutArgv(t *testing.T) {
	m, s := testManager(t, 100*time.Millisecond)
	ctx := context.Background()
	marker := filepath.Join(t.TempDir(), "pwn")
	now := time.Now().UTC()
	for name, argv := range map[string][]string{"argv'li": {"/bin/echo", "x"}, "eski satır (argv yok)": nil} {
		id := "run_" + name[:3]
		legacy := &domain.Run{ID: id, Label: "connector fake", Command: "touch " + marker, Cwd: t.TempDir(), Shell: "/bin/sh", Kind: "connector", Source: "marketplace", Status: domain.RunCompleted, Readiness: domain.ReadinessUnknown, CreatedAt: now, Argv: argv}
		if err := s.SaveRun(ctx, legacy); err != nil {
			t.Fatal(err)
		}
		if _, err := m.Restart(ctx, id); !errors.Is(err, ErrConnectorRun) || err.Error() != "Bağlayıcı süreçleri bağlayıcı sayfasından yönetilir" {
			t.Errorf("%s: %v", name, err)
		}
	}
	time.Sleep(200 * time.Millisecond)
	if _, statErr := os.Stat(marker); !os.IsNotExist(statErr) {
		t.Fatalf("hiçbir şey çalıştırılmamalı: %v", statErr)
	}
	runs, _ := s.Runs(ctx, 10)
	if len(runs) != 2 {
		t.Errorf("reddedilen yeniden başlatma yeni Run açmamalı: %d", len(runs))
	}
}
