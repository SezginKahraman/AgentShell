package runtime

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestRunTaskRecordsAVisibleRunAndReturnsItsOutput(t *testing.T) {
	m, s := testManager(t, time.Second)
	ctx := context.Background()
	out, err := m.RunTask(ctx, "claude plugin list", "echo merhaba; echo ikinci")
	if err != nil || !strings.Contains(out, "merhaba") || !strings.Contains(out, "ikinci") {
		t.Fatalf("out=%q err=%v", out, err)
	}
	runs, err := s.Runs(ctx, 10)
	if err != nil || len(runs) != 1 {
		t.Fatalf("runs=%v err=%v", runs, err)
	}
	run := runs[0]
	if run.Source != "agentshell" || run.Kind != "task" || run.Label != "claude plugin list" || run.Command != "echo merhaba; echo ikinci" || run.Active() {
		t.Fatalf("run = %+v", run)
	}
}

func TestRunTaskReportsFailureWithTheOutput(t *testing.T) {
	m, s := testManager(t, time.Second)
	out, err := m.RunTask(context.Background(), "başarısız", "echo sebep; exit 3")
	if err == nil || !strings.Contains(out, "sebep") || !strings.Contains(err.Error(), "3") {
		t.Fatalf("out=%q err=%v", out, err)
	}
	if runs, _ := s.Runs(context.Background(), 10); len(runs) != 1 || runs[0].ExitCode == nil || *runs[0].ExitCode != 3 {
		t.Fatalf("runs=%+v", runs)
	}
}
