package runtime

import (
	"context"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

func TestWorktreeRunStaysOutOfMainLifecycle(t *testing.T) {
	m, s := testManager(t, 200*time.Millisecond)
	ctx := context.Background()
	now := time.Now().UTC()
	c := domain.CommandDefinition{ID: "cmd", Name: "svc", Command: "sleep 30", Cwd: t.TempDir(), Kind: "service", ConcurrencyPolicy: "forbid", CreatedAt: now, UpdatedAt: now}
	if err := s.SaveCommand(ctx, &c); err != nil {
		t.Fatal(err)
	}
	tree, err := m.Start(ctx, domain.StartSpec{Command: c.Command, Cwd: t.TempDir(), CommandDefinitionID: c.ID, Worktree: &domain.WorktreeRun{Path: "/tmp/worktree", Branch: "feature/x"}})
	if err != nil {
		t.Fatal(err)
	}
	main, err := m.StartCommand(ctx, c.ID, "")
	if err != nil || main.ID == tree.ID || main.Worktree != nil {
		t.Fatalf("main=%+v err=%v", main, err)
	}
	stopped, err := m.StopCommand(ctx, c.ID)
	if err != nil || len(stopped) != 1 || stopped[0].ID != main.ID {
		t.Fatalf("stopped=%+v err=%v", stopped, err)
	}
	_ = waitInactive(t, s, main.ID)

	restarted, err := m.Restart(ctx, tree.ID)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := s.Run(ctx, restarted.ID)
	if err != nil || saved.Worktree == nil || saved.Worktree.Path != "/tmp/worktree" || saved.Worktree.Branch != "feature/x" {
		t.Fatalf("restarted=%+v err=%v", saved, err)
	}
	_, _ = m.Stop(ctx, restarted.ID)
	_ = waitInactive(t, s, restarted.ID)
}

func TestExternalStartedIgnoresWorktreeRuns(t *testing.T) {
	m, s := testManager(t, 200*time.Millisecond)
	ctx := context.Background()
	r := domain.Run{ID: "tree", CommandDefinitionID: "cmd", Status: domain.RunCompleted, LifecycleAction: "start", CreatedAt: time.Now().UTC(), Worktree: &domain.WorktreeRun{Path: "/tmp/worktree"}}
	if err := s.SaveRun(ctx, &r); err != nil {
		t.Fatal(err)
	}
	started, last, err := m.externalStarted(ctx, "cmd")
	if err != nil || started || last != nil {
		t.Fatalf("started=%v last=%+v err=%v", started, last, err)
	}
}
