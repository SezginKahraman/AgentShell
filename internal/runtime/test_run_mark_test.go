package runtime

import (
	"context"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

// Deneme kurulumundan (deneme etiketli komut tanımı ya da açık StartSpec.Test) doğan Run oluşturulurken Test işaretini taşır; sıradan komutlar taşımaz.
func TestRunsFromTestLaunchersAreMarkedAtCreation(t *testing.T) {
	m, st := testManager(t, time.Second)
	ctx := context.Background()
	now := time.Now().UTC()
	dir := t.TempDir()
	for _, command := range []domain.CommandDefinition{
		{ID: "cmd_test", Name: "deneme", Command: "echo deneme", Cwd: dir, Kind: "task", ConcurrencyPolicy: "allow", Tags: []string{"marketplace", domain.TestLauncherTag}, CreatedAt: now, UpdatedAt: now},
		{ID: "cmd_real", Name: "gercek", Command: "true", Cwd: dir, Kind: "task", ConcurrencyPolicy: "allow", Tags: []string{"marketplace"}, CreatedAt: now, UpdatedAt: now},
	} {
		command := command
		if err := st.SaveCommand(ctx, &command); err != nil {
			t.Fatal(err)
		}
	}
	start := func(spec domain.StartSpec) *domain.Run {
		spec.Cwd, spec.Kind = dir, "task"
		run, err := m.Start(ctx, spec)
		if err != nil {
			t.Fatal(err)
		}
		return run
	}
	byTag := start(domain.StartSpec{Command: "true", CommandDefinitionID: "cmd_test"})
	byReal := start(domain.StartSpec{Command: "true", CommandDefinitionID: "cmd_real"})
	byFlag := start(domain.StartSpec{Command: "true", Test: true})
	plain := start(domain.StartSpec{Command: "true"})
	for id, want := range map[string]bool{byTag.ID: true, byReal.ID: false, byFlag.ID: true, plain.ID: false} {
		got, err := st.Run(ctx, id)
		if err != nil || got.Test != want {
			t.Errorf("%s: test=%v beklenen %v (%v)", id, got != nil && got.Test, want, err)
		}
	}
}
