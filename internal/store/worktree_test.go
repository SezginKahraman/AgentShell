package store

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

func worktreeStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "worktree.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func worktreeSpec() *domain.WorktreeSpec {
	return &domain.WorktreeSpec{
		Ports:     []domain.WorktreePort{{Port: 8081, Env: "HTTP_PORT"}},
		HeldPorts: []int{6161},
		Separate:  []domain.WorktreeSeparate{{Env: "REDIS_CACHE_DB", Values: []string{"11", "12"}}},
		Precheck:  "test -d vendor",
		Upstreams: []domain.WorktreeUpstream{{CommandID: "gateway", Port: 2222, Env: "GATEWAY_ADDRESS", Format: "localhost:{port}"}},
	}
}

func worktreeRun() *domain.WorktreeRun {
	return &domain.WorktreeRun{
		Path:      "/tmp/worktree",
		Branch:    "feature/x",
		Ports:     []domain.WorktreeMovedPort{{Base: 8081, Port: 8181}},
		Separate:  map[string]string{"REDIS_CACHE_DB": "11"},
		Upstreams: []domain.WorktreeRunUpstream{{CommandID: "gateway", Shared: false, RunID: "run_gw", Port: 2322}},
	}
}

func TestWorktreeFieldsRoundTrip(t *testing.T) {
	s := worktreeStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	for _, tc := range []struct {
		id   string
		spec *domain.WorktreeSpec
		run  *domain.WorktreeRun
	}{{"with", worktreeSpec(), worktreeRun()}, {"without", nil, nil}} {
		c := domain.CommandDefinition{ID: tc.id, Name: tc.id, Command: "sleep " + tc.id, Cwd: "/tmp", Kind: "service", ConcurrencyPolicy: "forbid", Worktree: tc.spec, CreatedAt: now, UpdatedAt: now}
		if err := s.SaveCommand(ctx, &c); err != nil {
			t.Fatal(err)
		}
		got, err := s.Command(ctx, tc.id)
		if err != nil || !reflect.DeepEqual(got.Worktree, tc.spec) {
			t.Fatalf("%s: command worktree=%+v err=%v", tc.id, got.Worktree, err)
		}
		r := domain.Run{ID: "run_" + tc.id, CommandDefinitionID: tc.id, Status: domain.RunRunning, CreatedAt: now, Worktree: tc.run}
		if err = s.SaveRun(ctx, &r); err != nil {
			t.Fatal(err)
		}
		// İkinci kayıt güncelleme yolundan geçer.
		r.Status = domain.RunCompleted
		if err = s.SaveRun(ctx, &r); err != nil {
			t.Fatal(err)
		}
		saved, err := s.Run(ctx, r.ID)
		if err != nil || !reflect.DeepEqual(saved.Worktree, tc.run) {
			t.Fatalf("%s: run worktree=%+v err=%v", tc.id, saved, err)
		}
	}
}

func TestActiveRunsForCommandExcludesWorktreeRuns(t *testing.T) {
	s := worktreeStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	for i, r := range []domain.Run{
		{ID: "main", CommandDefinitionID: "cmd", Status: domain.RunRunning},
		{ID: "tree", CommandDefinitionID: "cmd", Status: domain.RunRunning, Worktree: worktreeRun()},
		{ID: "tree_done", CommandDefinitionID: "cmd", Status: domain.RunStopped, Worktree: worktreeRun()},
		{ID: "other_tree", CommandDefinitionID: "other", Status: domain.RunStarting, Worktree: worktreeRun()},
	} {
		r.CreatedAt = now.Add(time.Duration(i) * time.Second)
		if err := s.SaveRun(ctx, &r); err != nil {
			t.Fatal(err)
		}
	}
	ids := func(runs []domain.Run, err error) []string {
		if err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, r := range runs {
			out = append(out, r.ID)
		}
		return out
	}
	for _, tc := range []struct {
		name      string
		got, want []string
	}{
		{"main only", ids(s.ActiveRunsForCommand(ctx, "cmd")), []string{"main"}},
		{"worktree only", ids(s.ActiveWorktreeRuns(ctx, "cmd")), []string{"tree"}},
		{"all launchers", ids(s.ActiveWorktreeRuns(ctx, "")), []string{"other_tree", "tree"}},
		{"history keeps both", ids(s.RunsForCommand(ctx, "cmd", 10)), []string{"tree_done", "tree", "main"}},
	} {
		if !reflect.DeepEqual(tc.got, tc.want) {
			t.Fatalf("%s: got=%v want=%v", tc.name, tc.got, tc.want)
		}
	}
}

func TestApplyCatalogKeepsWorktreeSpec(t *testing.T) {
	s := worktreeStore(t)
	ctx := context.Background()
	root := t.TempDir()
	bundle := CatalogBundle{
		Project:  domain.Project{Name: "Workspace", RootPath: root},
		Commands: []CatalogCommand{{Key: "api", Definition: domain.CommandDefinition{Name: "API", Command: "go run .", Cwd: root, Kind: "service", ConcurrencyPolicy: "forbid", Env: map[string]string{}, ExpectedPorts: []domain.ExpectedPort{{Port: 8081}}}}},
	}
	if _, err := s.ApplyCatalog(ctx, bundle, false); err != nil {
		t.Fatal(err)
	}
	commands, err := s.Commands(ctx)
	if err != nil || len(commands) != 1 {
		t.Fatalf("commands=%v err=%v", commands, err)
	}
	c := commands[0]
	c.Worktree = worktreeSpec()
	if err = s.SaveCommand(ctx, &c); err != nil {
		t.Fatal(err)
	}
	// Katalog bloğu bilmez: blok yerinde kalır ve değişmeyen launcher "reused" sayılır.
	result, err := s.ApplyCatalog(ctx, bundle, false)
	if err != nil || len(result.Updated) != 0 {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	// Değişen bir katalog girdisi de bloğu silmez.
	bundle.Commands[0].Definition.Description = "changed"
	if _, err = s.ApplyCatalog(ctx, bundle, false); err != nil {
		t.Fatal(err)
	}
	got, err := s.Command(ctx, c.ID)
	if err != nil || got.Description != "changed" || !reflect.DeepEqual(got.Worktree, worktreeSpec()) {
		t.Fatalf("got=%+v worktree=%+v err=%v", got, got.Worktree, err)
	}
}
