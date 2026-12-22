package runtime

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

func TestBeforeStartCheckHoldsTheStack(t *testing.T) {
	m, s := testManager(t, 100*time.Millisecond)
	ctx := context.Background()
	var open atomic.Bool
	vault := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if !open.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer vault.Close()
	service := saveTestCommand(t, s, domain.CommandDefinition{ID: "gate-cmd", Name: "Gateway", Command: "sleep 30", Cwd: t.TempDir(), Kind: "service", ConcurrencyPolicy: "forbid"})
	stack := saveTestStack(t, s, domain.Stack{ID: "stack-gate", Name: "Arama", Members: []domain.StackMember{{CommandID: service.ID, WaitFor: "spawn", WaitTimeoutMS: 3000}}})
	now := time.Now().UTC()
	for _, check := range []domain.CheckDefinition{
		{ID: "gate", Name: "Vault açık mı", Description: "http://127.0.0.1:8200/ui üzerinden aç", Kind: "http", HTTPMethod: "GET", HTTPURL: vault.URL, ExpectedStatus: []int{200}, Trigger: domain.CheckBeforeStart, TimeoutMS: 2000},
		{ID: "elle", Name: "Elle", Kind: "http", HTTPMethod: "GET", HTTPURL: "http://127.0.0.1:1", Trigger: domain.CheckManual, TimeoutMS: 2000},
	} {
		check.OwnerType, check.OwnerID, check.CreatedAt, check.UpdatedAt = "stack", stack.ID, now, now
		if err := s.SaveCheck(ctx, &check); err != nil {
			t.Fatal(err)
		}
	}
	active := func() []domain.Run {
		t.Helper()
		runs, err := s.ActiveRunsForCommand(ctx, service.ID)
		if err != nil {
			t.Fatal(err)
		}
		return runs
	}
	_, err := m.StartStack(ctx, stack.ID)
	var gate *ErrStackGate
	if !errors.As(err, &gate) || len(gate.Failed) != 1 {
		t.Fatalf("err = %v", err)
	}
	if f := gate.Failed[0]; f.CheckID != "gate" || !strings.Contains(f.Reason, "503") || !strings.Contains(f.Description, "8200") || f.RunID == "" || f.StackName != "Arama" {
		t.Fatalf("%+v", f)
	}
	if len(active()) != 0 {
		t.Fatal("kontrol geçmeden servis başladı")
	}
	open.Store(true)
	if _, err = m.StartStack(ctx, stack.ID); err != nil || len(active()) != 1 {
		t.Fatalf("kontrol geçince başlamalı: %v", err)
	}
	// Yeniden başlatma: kontrol geçmezse çalışan servis durdurulmaz.
	before := active()[0].ID
	open.Store(false)
	if _, err = m.RestartStack(ctx, stack.ID); !errors.As(err, &gate) {
		t.Fatalf("err = %v", err)
	}
	if now := active(); len(now) != 1 || now[0].ID != before {
		t.Fatalf("çalışan servis etkilendi: %+v", now)
	}
	if _, err = m.RestartStack(WithSkippedStackChecks(ctx), stack.ID); err != nil {
		t.Fatal(err)
	}
	if now := active(); len(now) != 1 || now[0].ID == before {
		t.Fatalf("yine de başlat yeniden başlatmalı: %+v", now)
	}
}

func TestBeforeStartTaskCheckReportsItsExitCode(t *testing.T) {
	m, s := testManager(t, 100*time.Millisecond)
	ctx := context.Background()
	task := saveTestCommand(t, s, domain.CommandDefinition{ID: "gate-task", Name: "Kontrol", Command: "exit 3", Cwd: t.TempDir()})
	stack := saveTestStack(t, s, domain.Stack{ID: "stack-task", Name: "Yığın"})
	now := time.Now().UTC()
	check := domain.CheckDefinition{ID: "gate-task-check", OwnerType: "stack", OwnerID: stack.ID, Name: "Görev", Kind: "command", CommandID: task.ID, Trigger: domain.CheckBeforeStart, TimeoutMS: 5000, CreatedAt: now, UpdatedAt: now}
	if err := s.SaveCheck(ctx, &check); err != nil {
		t.Fatal(err)
	}
	_, err := m.StartStack(ctx, stack.ID)
	var gate *ErrStackGate
	if !errors.As(err, &gate) || gate.Failed[0].Reason != "çıkış kodu 3" {
		t.Fatalf("err = %v", err)
	}
}

// Ön koşul yığını kapalıyken yeniden başlatma: önce o başlar, sonra kontrol koşar; kontrol geçmezse çalışan yığın durdurulmaz.
func TestRefusedRestartWithPrerequisitesKeepsTheStackRunning(t *testing.T) {
	m, s := testManager(t, 100*time.Millisecond)
	ctx := context.Background()
	infraCmd := saveTestCommand(t, s, domain.CommandDefinition{ID: "r-infra", Name: "Altyapı", Command: "sleep 30", Cwd: t.TempDir(), Kind: "service", ConcurrencyPolicy: "forbid"})
	appCmd := saveTestCommand(t, s, domain.CommandDefinition{ID: "r-app", Name: "App", Command: "sleep 30", Cwd: t.TempDir(), Kind: "service", ConcurrencyPolicy: "forbid"})
	infra := saveTestStack(t, s, domain.Stack{ID: "r-stack-infra", Name: "Altyapı", Members: []domain.StackMember{{CommandID: infraCmd.ID, WaitFor: "spawn", WaitTimeoutMS: 3000}}})
	app := saveTestStack(t, s, domain.Stack{ID: "r-stack-app", Name: "App", Members: []domain.StackMember{{CommandID: appCmd.ID, WaitFor: "spawn", WaitTimeoutMS: 3000}}, DependsOnStacks: []domain.StackPrerequisite{{StackID: infra.ID, WaitTimeoutMS: 5000}}})
	if _, err := m.StartStackMembersWithPrerequisites(ctx, app.ID, nil, nil, true, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := m.StopStack(ctx, infra.ID); err != nil {
		t.Fatal(err)
	}
	if err := m.waitCommandStopped(ctx, infraCmd.ID); err != nil { // durdurma sinyalden sonra döner; süreç hâlâ açık olabilir
		t.Fatal(err)
	}
	now := time.Now().UTC()
	check := domain.CheckDefinition{ID: "r-gate", OwnerType: "stack", OwnerID: app.ID, Name: "Vault", Kind: "http", HTTPMethod: "GET", HTTPURL: "http://127.0.0.1:1", Trigger: domain.CheckBeforeStart, TimeoutMS: 2000, CreatedAt: now, UpdatedAt: now}
	if err := s.SaveCheck(ctx, &check); err != nil {
		t.Fatal(err)
	}
	running := func(id string) int {
		runs, _ := s.ActiveRunsForCommand(ctx, id)
		return len(runs)
	}
	before, _ := s.ActiveRunsForCommand(ctx, appCmd.ID)
	_, err := m.RestartStackWithPrerequisites(ctx, app.ID, nil, false, "")
	var needed *ErrPrerequisites
	if !errors.As(err, &needed) || running(appCmd.ID) != 1 {
		t.Fatalf("onaysız ön koşul yığını durdurmamalı: %v", err)
	}
	_, err = m.RestartStackWithPrerequisites(ctx, app.ID, nil, true, "")
	var gate *ErrStackGate
	if !errors.As(err, &gate) {
		t.Fatalf("err = %v", err)
	}
	after, _ := s.ActiveRunsForCommand(ctx, appCmd.ID)
	if len(before) != 1 || len(after) != 1 || after[0].ID != before[0].ID || running(infraCmd.ID) != 1 {
		t.Fatalf("çalışan yığın etkilendi: %+v -> %+v", before, after)
	}
}
