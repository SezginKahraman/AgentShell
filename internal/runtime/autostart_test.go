package runtime

import (
	"context"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

func TestOnlyTaggedServicesStartWithTheServer(t *testing.T) {
	m, s := testManager(t, time.Second)
	ctx := context.Background()
	for _, c := range []domain.CommandDefinition{
		{ID: "a", Name: "nöbetçi", Command: "sleep 30", Kind: "service", Tags: []string{AutostartTag}},
		{ID: "b", Name: "etiketsiz", Command: "sleep 31", Kind: "service"},
		{ID: "c", Name: "görev", Command: "sleep 32", Kind: "task", Tags: []string{AutostartTag}},
		{ID: "d", Name: "girdi isteyen", Command: "sleep 33", Kind: "service", Tags: []string{AutostartTag}, Parameters: []domain.CommandParameter{{Key: "x", Label: "X", Type: "text", Binding: "env", EnvVar: "X"}}},
	} {
		c.Cwd, c.ConcurrencyPolicy = t.TempDir(), "forbid"
		if err := s.SaveCommand(ctx, &c); err != nil {
			t.Fatal(err)
		}
	}
	m.StartTagged(ctx)
	m.StartTagged(ctx) // ikinci çağrı ikinci kopya açmaz
	runs, err := s.Runs(ctx, 20)
	if err != nil || len(runs) != 1 || runs[0].CommandDefinitionID != "a" {
		t.Fatalf("çalışanlar = %+v %v", runs, err)
	}
}
