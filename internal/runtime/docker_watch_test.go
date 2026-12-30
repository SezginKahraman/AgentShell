package runtime

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/dockerapi"
	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/events"
)

func (r *dockerRig) run(id string) *domain.Run {
	r.t.Helper()
	run, err := r.st.Run(context.Background(), id)
	if err != nil {
		r.t.Fatal(err)
	}
	return run
}

func (r *dockerRig) waitRun(id, what string, condition func(*domain.Run) bool) *domain.Run {
	r.t.Helper()
	var last *domain.Run
	waitFor(r.t, what, func() bool {
		last = r.run(id)
		return condition(last)
	})
	return last
}

func (r *dockerRig) liveRuns(commandID string) []domain.Run {
	var out []domain.Run
	for _, run := range r.serviceRuns(commandID) {
		if run.Active() || run.Status == domain.RunUnknown {
			out = append(out, run)
		}
	}
	return out
}

func exitContainer(code int, finished time.Time) func(*dockerapi.ContainerInfo) {
	return func(info *dockerapi.ContainerInfo) {
		info.State.Running, info.State.Status, info.State.ExitCode = false, "exited", code
		info.State.FinishedAt = finished.UTC().Format(time.RFC3339Nano)
	}
}

func TestDockerOutsideStopFailsRun(t *testing.T) {
	rig := newWatchedDockerRig(t)
	rig.addContainer("p1", "hotel-php", "", "", "", true)
	command := rig.saveCommand("web", "docker: hotel-php", domain.DockerSpec{Containers: []string{"hotel-php"}})
	run, err := rig.m.StartCommand(context.Background(), command.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	rig.fake.Update("p1", exitContainer(0, time.Now()))
	rig.fake.Emit(dockerapi.Event{Action: "die", ContainerID: "p1"})
	closed := rig.waitRun(run.ID, "the outside stop", func(r *domain.Run) bool { return !r.Active() })
	if closed.Status != domain.RunFailed || !strings.Contains(closed.StopReason, "stopped outside AgentShell") || closed.EndedAt == nil {
		t.Fatalf("closed = %+v", closed)
	}
	if _, following := rig.m.dockerFollowing(run.ID); following {
		t.Fatal("log followers must stop with the run")
	}
}

func TestDockerOwnStopNotReportedAsOutside(t *testing.T) {
	rig := newWatchedDockerRig(t)
	rig.addContainer("p1", "hotel-php", "", "", "", true)
	command := rig.saveCommand("web", "docker: hotel-php", domain.DockerSpec{Containers: []string{"hotel-php"}})
	run, err := rig.m.StartCommand(context.Background(), command.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	// Dayanıklı niyet: Run "stopping" olarak kayıtlıyken gelen die kendi durdurmamızdır.
	stored := rig.run(run.ID)
	stored.Status, stored.StopReason = domain.RunStopping, "requested"
	if err = rig.st.SaveRun(context.Background(), stored); err != nil {
		t.Fatal(err)
	}
	rig.fake.Update("p1", exitContainer(137, time.Now()))
	rig.fake.Emit(dockerapi.Event{Action: "die", ContainerID: "p1"})
	closed := rig.waitRun(run.ID, "the own stop to close", func(r *domain.Run) bool { return !r.Active() })
	if closed.Status != domain.RunStopped || closed.StopReason != "requested" {
		t.Fatalf("an own stop must not look like a failure: %+v", closed)
	}
}

func TestDockerStoppingRunResolvedByRecreatedManager(t *testing.T) {
	rig := newDockerRig(t)
	rig.addContainer("p1", "hotel-php", "", "", "", true)
	command := rig.saveCommand("web", "docker: hotel-php", domain.DockerSpec{Containers: []string{"hotel-php"}})
	run, err := rig.m.StartCommand(context.Background(), command.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	// Runtime /stop çağrısından sonra, kaydı kapatmadan çöker: Run "stopping", container ölü.
	stored := rig.run(run.ID)
	stored.Status, stored.StopReason = domain.RunStopping, "requested"
	if err = rig.st.SaveRun(context.Background(), stored); err != nil {
		t.Fatal(err)
	}
	rig.fake.Update("p1", exitContainer(137, time.Now()))
	rig.m.Close()
	second := NewManager(rig.st, events.New(), rig.testDockerConfig(true))
	t.Cleanup(second.Close)
	closed := rig.waitRun(run.ID, "the new manager to settle the run", func(r *domain.Run) bool { return !r.Active() })
	if closed.Status != domain.RunStopped || closed.StopReason != "requested" {
		t.Fatalf("closed = %+v", closed)
	}
}

func TestDockerRestartPolicyGrace(t *testing.T) {
	rig := newWatchedDockerRig(t)
	rig.addContainer("p1", "hotel-php", "", "", "", true)
	rig.fake.Update("p1", func(info *dockerapi.ContainerInfo) { info.HostConfig.RestartPolicy.Name = "always" })
	command := rig.saveCommand("web", "docker: hotel-php", domain.DockerSpec{Containers: []string{"hotel-php"}})
	run, err := rig.m.StartCommand(context.Background(), command.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	// Docker çöken container'ı yeniden başlatırken: "restarting" durumu ve artan sayaç.
	rig.fake.Update("p1", func(info *dockerapi.ContainerInfo) {
		info.State.Status, info.State.ExitCode, info.RestartCount = "restarting", 1, 1
	})
	rig.fake.Emit(dockerapi.Event{Action: "die", ContainerID: "p1"})
	waiting := rig.waitRun(run.ID, "the restarting note", func(r *domain.Run) bool { return r.DockerNote == "restarting (1)" })
	if !waiting.Active() || waiting.Readiness != domain.ReadinessWaiting || waiting.Containers[0].RestartCount != 1 {
		t.Fatalf("a restarting container keeps the run active: %+v", waiting)
	}
	rig.fake.Update("p1", func(info *dockerapi.ContainerInfo) { info.State.Status, info.State.ExitCode = "running", 0 })
	rig.fake.Emit(dockerapi.Event{Action: "start", ContainerID: "p1"})
	back := rig.waitRun(run.ID, "the container to be running again", func(r *domain.Run) bool { return r.DockerNote == "" && r.Readiness == domain.ReadinessReady })
	if !back.Active() || back.Containers[0].RestartCount != 1 {
		t.Fatalf("back = %+v", back)
	}

	// Container ölü kalır: grace içinde Run açık, süre dolunca (zamanlayıcı) başarısız kapanır.
	rig.fake.Update("p1", exitContainer(1, time.Now().Add(-5*time.Second)))
	rig.fake.Emit(dockerapi.Event{Action: "die", ContainerID: "p1"})
	rig.waitRun(run.ID, "the grace note", func(r *domain.Run) bool { return strings.HasPrefix(r.DockerNote, "restarting") })
	if !rig.run(run.ID).Active() {
		t.Fatal("the run must stay active inside the grace window")
	}
	rig.fake.Update("p1", exitContainer(1, time.Now().Add(-31*time.Second)))
	closed := rig.waitRun(run.ID, "the grace window to expire", func(r *domain.Run) bool { return !r.Active() })
	if closed.Status != domain.RunFailed || closed.StopReason != "container hotel-php exited (code 1)" {
		t.Fatalf("closed = %+v", closed)
	}
}

func TestDockerAdoptsRunningContainers(t *testing.T) {
	rig := newWatchedDockerRig(t)
	rig.addContainer("p1", "hotel-php", "", "", "", true)
	rig.addContainer("n1", "nginx", "", "", "", true)
	command := rig.saveCommand("web", "docker: hotel-php, nginx", domain.DockerSpec{Containers: []string{"hotel-php", "nginx"}})
	if err := rig.m.resyncDocker(context.Background()); err != nil {
		t.Fatal(err)
	}
	live := rig.liveRuns(command.ID)
	if len(live) != 1 {
		t.Fatalf("live runs = %+v", live)
	}
	adopted := live[0]
	if adopted.Source != "docker" || adopted.LifecycleAction != "start" || adopted.Command != "docker: hotel-php, nginx" || adopted.Shell != dockerShell || adopted.DockerNote != "started outside AgentShell" || len(adopted.Containers) != 2 || adopted.CommandDefinitionID != command.ID {
		t.Fatalf("adopted = %+v", adopted)
	}
	if _, following := rig.m.dockerFollowing(adopted.ID); !following {
		t.Fatal("an adopted run gets log followers")
	}
	if err := rig.m.resyncDocker(context.Background()); err != nil {
		t.Fatal(err)
	}
	if again := rig.liveRuns(command.ID); len(again) != 1 || again[0].ID != adopted.ID {
		t.Fatalf("a second resync must not create another run: %+v", again)
	}
	// Adoption notu sonraki yenilemelerde de görünür kalır.
	rig.fake.Update("n1", func(info *dockerapi.ContainerInfo) {
		info.State.Health = &struct {
			Status string `json:"Status"`
			Log    []struct {
				Output string `json:"Output"`
			} `json:"Log"`
		}{Status: "starting"}
	})
	refreshed, err := rig.m.refreshDockerRun(context.Background(), adopted.ID)
	if err != nil || refreshed.DockerNote != "started outside AgentShell" || refreshed.Readiness != domain.ReadinessWaiting {
		t.Fatalf("refreshed = %+v err=%v", refreshed, err)
	}
}

func TestDockerStartEventAdoptsAndStrangersAreIgnored(t *testing.T) {
	rig := newWatchedDockerRig(t)
	rig.addContainer("p1", "hotel-php", "", "", "", false)
	rig.addContainer("x1", "stranger", "", "", "", true)
	command := rig.saveCommand("web", "docker: hotel-php", domain.DockerSpec{Containers: []string{"hotel-php"}})
	if err := rig.m.resyncDocker(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(rig.liveRuns(command.ID)) != 0 {
		t.Fatal("a stopped container is not adopted, and a stranger belongs to no launcher")
	}
	rig.fake.Update("p1", func(info *dockerapi.ContainerInfo) { info.State.Running, info.State.Status = true, "running" })
	rig.fake.Emit(dockerapi.Event{Action: "start", ContainerID: "p1"})
	waitFor(t, "the start event to adopt the container", func() bool { return len(rig.liveRuns(command.ID)) == 1 })
	runs, _ := rig.st.Runs(context.Background(), 50)
	for _, run := range runs {
		if run.CommandDefinitionID != command.ID {
			t.Fatalf("no run may exist for the stranger: %+v", run)
		}
	}
}

func TestDockerReconcileReattaches(t *testing.T) {
	rig := newDockerRig(t)
	rig.addContainer("p1", "hotel-php", "", "", "", true)
	command := rig.saveCommand("web", "docker: hotel-php", domain.DockerSpec{Containers: []string{"hotel-php"}})
	run, err := rig.m.StartCommand(context.Background(), command.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	rig.m.Close() // Runtime kapanır; container'lar ve Run kaydı yerinde kalır.
	rig.fake.SetLogs("p1", frame(1, "after restart\n"))
	second := NewManager(rig.st, events.New(), rig.testDockerConfig(true))
	t.Cleanup(second.Close)
	if got := rig.run(run.ID); !got.Active() {
		t.Fatalf("reconcile must not touch a docker run before the first resync: %+v", got)
	}
	waitFor(t, "the log followers to reattach", func() bool {
		_, following := second.dockerFollowing(run.ID)
		return following
	})
	waitFor(t, "the log line", func() bool { return strings.Contains(readStdout(t, rig.run(run.ID)), "after restart\n") })
	if got := rig.run(run.ID); got.Status != domain.RunRunning {
		t.Fatalf("the run stays running, not unknown: %+v", got)
	}
}

func TestUnchangedContainersAreNotPublishedAgain(t *testing.T) {
	rig := newDockerRig(t)
	rig.addContainer("p1", "hotel-php", "", "", "", true)
	command := rig.saveCommand("web", "docker: hotel-php", domain.DockerSpec{Containers: []string{"hotel-php"}})
	run, err := rig.m.StartCommand(context.Background(), command.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if err = rig.m.resyncDocker(context.Background()); err != nil {
		t.Fatal(err)
	}
	updates, cancel := rig.bus.SubscribeTypes("run")
	defer cancel()
	// Başka bir container'ın başlaması bütün container'ları yeniden okutur.
	if err = rig.m.resyncDocker(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err = rig.m.refreshDockerRun(context.Background(), run.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case e := <-updates:
		t.Fatalf("değişmeyen container yayımlandı: %+v", e)
	case <-time.After(200 * time.Millisecond):
	}
	rig.fake.Update("p1", exitContainer(0, time.Now()))
	if _, err = rig.m.refreshDockerRun(context.Background(), run.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-updates:
	case <-time.After(5 * time.Second):
		t.Fatal("kapanan container yayımlanmalı")
	}
}

func TestDockerReconcileClosesStopped(t *testing.T) {
	rig := newDockerRig(t)
	rig.addContainer("p1", "hotel-php", "", "", "", true)
	command := rig.saveCommand("web", "docker: hotel-php", domain.DockerSpec{Containers: []string{"hotel-php"}})
	run, err := rig.m.StartCommand(context.Background(), command.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	rig.m.Close()
	rig.fake.Update("p1", exitContainer(0, time.Now()))
	second := NewManager(rig.st, events.New(), rig.testDockerConfig(true))
	t.Cleanup(second.Close)
	closed := rig.waitRun(run.ID, "the offline stop to close the run", func(r *domain.Run) bool { return !r.Active() })
	if closed.StopReason != "stopped while the Runtime was offline" || closed.EndedAt == nil {
		t.Fatalf("closed = %+v", closed)
	}
}

func TestDockerStatusIsUncheckedUntilTheFirstPing(t *testing.T) {
	idle := newDockerRig(t)
	if status := idle.m.DockerStatus(); status.Checked || status.Reachable {
		t.Fatalf("a manager that never pinged Docker must report unchecked: %+v", status)
	}
	watched := newWatchedDockerRig(t)
	waitFor(t, "the first ping to be recorded", func() bool { return watched.m.DockerStatus().Checked })
	if status := watched.m.DockerStatus(); !status.Reachable {
		t.Fatalf("status = %+v", status)
	}
	watched.fake.Stop()
	waitFor(t, "the loss to be recorded", func() bool { s := watched.m.DockerStatus(); return !s.Reachable && s.Checked })
}

func TestDockerUnreachableMarksUnknown(t *testing.T) {
	rig := newWatchedDockerRig(t)
	rig.addContainer("p1", "hotel-php", "", "", "", true)
	command := rig.saveCommand("web", "docker: hotel-php", domain.DockerSpec{Containers: []string{"hotel-php"}})
	run, err := rig.m.StartCommand(context.Background(), command.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the watcher to see Docker", func() bool { return rig.m.DockerStatus().Reachable })
	updates, cancel := rig.bus.Subscribe()
	defer cancel()

	rig.fake.Stop()
	unknown := rig.waitRun(run.ID, "the run to become unknown", func(r *domain.Run) bool { return r.Status == domain.RunUnknown })
	if !strings.Contains(unknown.DockerNote, "Docker is not reachable") || unknown.EndedAt != nil {
		t.Fatalf("unknown = %+v", unknown)
	}
	status := rig.m.DockerStatus()
	if status.Reachable || !strings.Contains(status.Error, "Docker is not reachable") || len(status.Tried) == 0 {
		t.Fatalf("status = %+v", status)
	}
	if got := rig.run(run.ID); got.Status == domain.RunFailed || strings.Contains(got.StopReason, "outside AgentShell") {
		t.Fatalf("losing Docker must not look like an outside stop: %+v", got)
	}

	rig.fake.Restart()
	back := rig.waitRun(run.ID, "the resync to restore the run", func(r *domain.Run) bool { return r.Status == domain.RunRunning })
	if back.DockerNote != "" || back.StopReason != "" || !rig.m.DockerStatus().Reachable {
		t.Fatalf("restored = %+v status=%+v", back, rig.m.DockerStatus())
	}
	flips := 0
	deadline := time.After(2 * time.Second)
	for flips < 2 {
		select {
		case ev := <-updates:
			if data, ok := ev.Data.(map[string]any); ev.Type == "catalog" && ok && data["action"] == "docker.reachability" {
				flips++
			}
		case <-deadline:
			t.Fatalf("a catalog event must be published on every reachability change, saw %d", flips)
		}
	}
}

func TestDockerDestroyClosesRunWithoutLoop(t *testing.T) {
	rig := newWatchedDockerRig(t)
	rig.addContainer("p1", "hotel-php", "", "", "", true)
	command := rig.saveCommand("web", "docker: hotel-php", domain.DockerSpec{Containers: []string{"hotel-php"}})
	run, err := rig.m.StartCommand(context.Background(), command.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	rig.fake.Remove("p1")
	rig.fake.Emit(dockerapi.Event{Action: "destroy", ContainerID: "p1"})
	closed := rig.waitRun(run.ID, "the destroy to close the run", func(r *domain.Run) bool { return !r.Active() })
	if closed.Status != domain.RunFailed || !strings.Contains(closed.StopReason, "was removed outside AgentShell") {
		t.Fatalf("closed = %+v", closed)
	}
	if err = rig.m.resyncDocker(context.Background()); err != nil {
		t.Fatal(err)
	}
	if live := rig.liveRuns(command.ID); len(live) != 0 {
		t.Fatalf("a removed container must not be adopted: %+v", live)
	}
	if all := rig.serviceRuns(command.ID); len(all) != 1 {
		t.Fatalf("exactly one run exists: %d", len(all))
	}
}

func TestDockerOwnRestartEventsDoNotFailTheRun(t *testing.T) {
	rig := newWatchedDockerRig(t)
	rig.addContainer("p1", "hotel-php", "", "", "", true)
	command := rig.saveCommand("web", "docker: hotel-php", domain.DockerSpec{Containers: []string{"hotel-php"}})
	run, err := rig.m.StartCommand(context.Background(), command.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	// /restart sırasında Docker önce die yayımlar; izleyici bunu dış durdurma sanmamalı.
	rig.fake.OnCall("POST", "/containers/p1/restart", func() {
		rig.fake.Update("p1", exitContainer(0, time.Now()))
		rig.fake.Emit(dockerapi.Event{Action: "die", ContainerID: "p1"})
		time.Sleep(100 * time.Millisecond)
	})
	restarted, err := rig.m.RestartCommand(context.Background(), command.ID)
	if err != nil || restarted.ID != run.ID || !restarted.Active() {
		t.Fatalf("restart = %+v err=%v", restarted, err)
	}
	time.Sleep(50 * time.Millisecond)
	if final := rig.run(run.ID); !final.Active() || final.StopReason != "" {
		t.Fatalf("an own restart must not close the run: %+v", final)
	}
}

func TestDockerNoWatcherLeavesRunsAlone(t *testing.T) {
	rig := newDockerRig(t)
	rig.addContainer("p1", "hotel-php", "", "", "", true)
	command := rig.saveCommand("web", "docker: hotel-php", domain.DockerSpec{Containers: []string{"hotel-php"}})
	if err := rig.m.resyncDocker(context.Background()); err != nil {
		t.Fatal(err)
	}
	// resync elle çağrılınca izleyici kapalı olsa da çalışır; yalnız otomatik başlatma kapalıdır.
	if len(rig.liveRuns(command.ID)) != 1 {
		t.Fatal("an explicit resync still adopts")
	}
	if _, err := os.Stat(rig.dir); err != nil {
		t.Fatal(err)
	}
}
