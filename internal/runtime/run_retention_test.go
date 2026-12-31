package runtime

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

func TestPruneRunsKeepsActiveRecentAndLastRuns(t *testing.T) {
	m, st := testManager(t, time.Second)
	ctx, now := context.Background(), time.Now()
	add := func(id string, days int, status domain.RunStatus, command, check string) {
		at := now.AddDate(0, 0, -days)
		run := &domain.Run{ID: id, Label: id, Kind: "task", Status: status, CreatedAt: at, CommandDefinitionID: command, CheckDefinitionID: check}
		if status != domain.RunRunning && status != domain.RunUnknown {
			run.EndedAt = &at
		}
		if err := st.SaveRun(ctx, run); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(m.cfg.DataDir, "runs", id), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(m.cfg.DataDir, "runs", id, "combined.log"), []byte("12345"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	add("run_old", 40, domain.RunCompleted, "", "")
	add("run_old_failed", 40, domain.RunFailed, "cmd", "")
	add("run_last", 35, domain.RunCompleted, "cmd", "")
	add("run_check_old", 50, domain.RunCompleted, "", "check")
	add("run_check_last", 45, domain.RunCompleted, "", "check")
	add("run_active", 60, domain.RunRunning, "", "")
	add("run_lost", 60, domain.RunUnknown, "", "")
	add("run_owner", 60, domain.RunCompleted, "", "")
	if err := st.SaveCheck(ctx, &domain.CheckDefinition{ID: "c1", OwnerType: "run", OwnerID: "run_owner", Name: "sağlık"}); err != nil {
		t.Fatal(err)
	}
	add("run_recent", 5, domain.RunCompleted, "", "")

	if count, bytes := m.RunStorage(); count != 9 || bytes != 45 {
		t.Fatalf("yer: %d kayıt, %d bayt", count, bytes)
	}
	if err := st.SetRunRetentionDays(ctx, 0); err != nil {
		t.Fatal(err)
	}
	if n := m.PruneRuns(ctx, now); n != 0 {
		t.Fatalf("0 gün hiçbir şey silmemeli: %d", n)
	}
	if err := st.SetRunRetentionDays(ctx, 1); err == nil {
		t.Fatal("listede olmayan süre kabul edilmemeli")
	}
	if err := st.SetRunRetentionDays(ctx, 30); err != nil {
		t.Fatal(err)
	}
	if n := m.PruneRuns(ctx, now); n != 3 {
		t.Fatalf("üç kayıt silinmeliydi: %d", n)
	}
	for id, kept := range map[string]bool{"run_old": false, "run_old_failed": false, "run_check_old": false, "run_last": true, "run_check_last": true, "run_active": true, "run_lost": true, "run_owner": true, "run_recent": true} {
		_, rowErr := st.Run(ctx, id)
		_, dirErr := os.Stat(filepath.Join(m.cfg.DataDir, "runs", id))
		if (rowErr == nil) != kept || (dirErr == nil) != kept {
			t.Errorf("%s: satır %v, klasör %v, kalmalı mı %v", id, rowErr, dirErr, kept)
		}
	}
	if n := m.PruneRuns(ctx, now); n != 0 {
		t.Fatalf("ikinci tur boş olmalı: %d", n)
	}
}
