package runtime

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/dockerapi"
	"github.com/agentshell/agentshell/internal/domain"
)

// saveProcessCommand stack testleri için sıradan bir süreç launcher'ı kaydeder.
func (r *dockerRig) saveProcessCommand(id, command string) domain.CommandDefinition {
	r.t.Helper()
	now := time.Now().UTC()
	c := domain.CommandDefinition{ID: id, Name: id, Command: command, Cwd: r.dir, Kind: "service", ConcurrencyPolicy: "forbid", CreatedAt: now, UpdatedAt: now}
	if err := r.st.SaveCommand(context.Background(), &c); err != nil {
		r.t.Fatal(err)
	}
	return c
}

func (r *dockerRig) saveStack(id string, members ...domain.StackMember) domain.Stack {
	r.t.Helper()
	now := time.Now().UTC()
	for i := range members {
		members[i].Position = i
	}
	s := domain.Stack{ID: id, Name: id, Environment: "local", StartStrategy: "parallel", FailurePolicy: "continue", Members: members, CreatedAt: now, UpdatedAt: now}
	if err := r.st.SaveStack(context.Background(), &s); err != nil {
		r.t.Fatal(err)
	}
	return s
}

// keptVaultStack Vault (keep) docker launcher'ı ve bir süreç launcher'ından oluşan stack kurar.
func (r *dockerRig) keptVaultStack() (vault, api domain.CommandDefinition, stack domain.Stack) {
	r.addContainer("v1", "hotel-vault-1", "hotel", "vault", "healthy", true)
	vault = r.saveCommand("vault", "docker: vault", domain.DockerSpec{ComposeProject: "hotel", ComposeServices: []string{"vault"}, StopPolicy: domain.DockerStopPolicyKeep})
	api = r.saveProcessCommand("api", "sleep 30")
	stack = r.saveStack("infra",
		domain.StackMember{CommandID: vault.ID, WaitFor: "ready", WaitTimeoutMS: 3000},
		domain.StackMember{CommandID: api.ID, DependsOn: []string{vault.ID}, WaitFor: "spawn"},
	)
	return vault, api, stack
}

func TestStopStackSkipsKeepMember(t *testing.T) {
	rig := newWatchedDockerRig(t)
	vault, api, stack := rig.keptVaultStack()
	ctx := context.Background()
	if _, err := rig.m.StartStack(ctx, stack.ID); err != nil {
		t.Fatal(err)
	}
	if len(rig.liveRuns(vault.ID)) != 1 {
		t.Fatalf("vault must be running: %+v", rig.serviceRuns(vault.ID))
	}
	stopped, err := rig.m.StopStack(ctx, stack.ID)
	if err != nil {
		t.Fatal(err)
	}
	if rig.hasCall("POST /containers/v1/stop") {
		t.Fatal("a keep launcher must not receive a stop call when its stack stops")
	}
	if live := rig.liveRuns(vault.ID); len(live) != 1 {
		t.Fatalf("the kept launcher stays running: %+v", live)
	}
	waitFor(t, "the process member to stop", func() bool {
		active, _ := rig.st.ActiveRunsForCommand(ctx, api.ID)
		return len(active) == 0
	})
	// Atlanan üye yığın durdurma Run'ının günlüğüne yazılır.
	var note *domain.Run
	for i := range stopped {
		if stopped[i].Shell == stackNoteShell {
			note = &stopped[i]
		}
	}
	if note == nil {
		t.Fatalf("a stop note run is expected among %+v", stopped)
	}
	log, err := rig.m.Log(ctx, note.ID, "combined", 20)
	if err != nil || !strings.Contains(log, "vault kept running (stop_policy=keep)") {
		t.Fatalf("log = %q err=%v", log, err)
	}
	if note.Status != domain.RunCompleted || note.StackRunID == "" {
		t.Fatalf("note run = %+v", note)
	}
}

func TestStopStackWithoutKeptMembersAddsNoNoteRun(t *testing.T) {
	rig := newWatchedDockerRig(t)
	rig.addContainer("p1", "hotel-php", "", "", "", true)
	web := rig.saveCommand("web", "docker: hotel-php", domain.DockerSpec{Containers: []string{"hotel-php"}})
	stack := rig.saveStack("web-stack", domain.StackMember{CommandID: web.ID, WaitFor: "spawn"})
	if _, err := rig.m.StartStack(context.Background(), stack.ID); err != nil {
		t.Fatal(err)
	}
	stopped, err := rig.m.StopStack(context.Background(), stack.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, run := range stopped {
		if run.Shell == stackNoteShell {
			t.Fatalf("no note is needed when nothing was skipped: %+v", run)
		}
	}
	if !rig.hasCall("POST /containers/p1/stop") {
		t.Fatal("a stop policy launcher stops with its stack")
	}
}

func TestStopStackDoesNotClaimAKeptLauncherThatIsNotRunning(t *testing.T) {
	rig := newWatchedDockerRig(t)
	// Container çalışmıyor: izleyici onu sahiplenmez, Run yoktur.
	rig.addContainer("v1", "hotel-vault-1", "hotel", "vault", "healthy", false)
	vault := rig.saveCommand("vault", "docker: vault", domain.DockerSpec{ComposeProject: "hotel", ComposeServices: []string{"vault"}, StopPolicy: domain.DockerStopPolicyKeep})
	stack := rig.saveStack("infra", domain.StackMember{CommandID: vault.ID, WaitFor: "spawn"})
	stopped, err := rig.m.StopStack(context.Background(), stack.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, run := range stopped {
		if run.Shell == stackNoteShell {
			t.Fatalf("vault has no run, so nothing was kept running: %+v", run)
		}
	}
}

func TestStartMissingWithKeptDockerMember(t *testing.T) {
	rig := newWatchedDockerRig(t)
	vault, api, stack := rig.keptVaultStack()
	ctx := context.Background()
	if _, err := rig.m.StartStack(ctx, stack.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := rig.m.StopStack(ctx, stack.ID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the process member to stop", func() bool {
		active, _ := rig.st.ActiveRunsForCommand(ctx, api.ID)
		return len(active) == 0
	})
	before := rig.liveRuns(vault.ID)
	composeCalls := len(rig.argvLines())
	started, err := rig.m.StartStack(ctx, stack.ID)
	if err != nil {
		t.Fatalf("the kept member is already running and the stack must continue: %v", err)
	}
	active, _ := rig.st.ActiveRunsForCommand(ctx, api.ID)
	if len(active) != 1 {
		t.Fatalf("the process member must start again: %+v", started)
	}
	after := rig.liveRuns(vault.ID)
	if len(after) != 1 || len(before) != 1 || after[0].ID != before[0].ID {
		t.Fatalf("vault must keep its run: %+v vs %+v", before, after)
	}
	if lines := rig.argvLines(); len(lines) != composeCalls {
		t.Fatalf("compose must not run again for an already running member: %q", lines)
	}
}

func TestRestartStackKeepsTheKeptMemberUntouched(t *testing.T) {
	rig := newWatchedDockerRig(t)
	vault, api, stack := rig.keptVaultStack()
	ctx := context.Background()
	if _, err := rig.m.StartStack(ctx, stack.ID); err != nil {
		t.Fatal(err)
	}
	first, _ := rig.st.ActiveRunsForCommand(ctx, api.ID)
	began := time.Now()
	if _, err := rig.m.RestartStack(ctx, stack.ID); err != nil {
		t.Fatalf("restart must not wait for the kept member to stop: %v", err)
	}
	if time.Since(began) > 5*time.Second {
		t.Fatalf("restart took %s", time.Since(began))
	}
	if rig.hasCall("POST /containers/v1/stop") {
		t.Fatal("restart_stack must not stop (and so not re-seal) a keep launcher")
	}
	second, _ := rig.st.ActiveRunsForCommand(ctx, api.ID)
	if len(first) != 1 || len(second) != 1 || first[0].ID == second[0].ID {
		t.Fatalf("the process member must have been restarted: %+v -> %+v", first, second)
	}
	if len(rig.liveRuns(vault.ID)) != 1 {
		t.Fatal("vault keeps running")
	}
}

func TestDockerMemberWaitForReady(t *testing.T) {
	rig := newWatchedDockerRig(t)
	rig.addContainer("v1", "hotel-vault-1", "hotel", "vault", "starting", true)
	vault := rig.saveCommand("vault", "docker: vault", domain.DockerSpec{ComposeProject: "hotel", ComposeServices: []string{"vault"}})
	stack := rig.saveStack("infra", domain.StackMember{CommandID: vault.ID, WaitFor: "ready", WaitTimeoutMS: 5000})
	go func() {
		time.Sleep(200 * time.Millisecond)
		rig.fake.Update("v1", func(info *dockerapi.ContainerInfo) { info.State.Health.Status = "healthy" })
		rig.fake.Emit(dockerapi.Event{Action: "health_status: healthy", ContainerID: "v1"})
	}()
	began := time.Now()
	runs, err := rig.m.StartStack(context.Background(), stack.ID)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if time.Since(began) < 150*time.Millisecond {
		t.Fatalf("the member must wait for the healthcheck, returned after %s", time.Since(began))
	}
	var service *domain.Run
	for i := range runs {
		if runs[i].Shell == dockerShell {
			service = &runs[i]
		}
	}
	if service == nil || rig.run(service.ID).Readiness != domain.ReadinessReady {
		t.Fatalf("service run = %+v", service)
	}
}

func TestDockerMemberWaitForReadyTimesOutWhileUnhealthy(t *testing.T) {
	rig := newWatchedDockerRig(t)
	rig.addContainer("v1", "hotel-vault-1", "hotel", "vault", "starting", true)
	vault := rig.saveCommand("vault", "docker: vault", domain.DockerSpec{ComposeProject: "hotel", ComposeServices: []string{"vault"}})
	stack := rig.saveStack("infra", domain.StackMember{CommandID: vault.ID, WaitFor: "ready", WaitTimeoutMS: 300})
	// failure_policy=stop: bir üyenin zaman aşımı yığın başlatmayı başarısız kılar.
	stack.FailurePolicy = "stop"
	if err := rig.st.SaveStack(context.Background(), &stack); err != nil {
		t.Fatal(err)
	}
	_, err := rig.m.StartStack(context.Background(), stack.ID)
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("err = %v", err)
	}
}
