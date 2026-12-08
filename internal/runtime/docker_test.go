package runtime

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/dockerapi"
	"github.com/agentshell/agentshell/internal/dockerapi/dockertest"
	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/events"
	"github.com/agentshell/agentshell/internal/store"
)

type dockerRig struct {
	t       *testing.T
	m       *Manager
	bus     *events.Bus
	st      *store.Store
	fake    *dockertest.Server
	dir     string
	argvLog string
	script  string
}

// newDockerRig sahte bir Engine API, argv'yi kaydeden sahte bir compose ikilisi ve ikisine bağlı bir Manager kurar.
// Olay izleyicisi kapalıdır: sürücü testleri eylemlerin sonucunu izleyicinin müdahalesi olmadan görür.
func newDockerRig(t *testing.T) *dockerRig { return newDockerRigWith(t, false) }

// newWatchedDockerRig aynısını olay izleyicisi açık kurar; bekleme adımları testlerde milisaniyelerdir.
func newWatchedDockerRig(t *testing.T) *dockerRig { return newDockerRigWith(t, true) }

// testDockerConfig sahte Docker'a bağlı bir Manager yapılandırması döner.
func (r *dockerRig) testDockerConfig(watch bool) Config {
	return Config{
		DataDir: r.dir, StopGrace: 50 * time.Millisecond, PollInterval: time.Hour, DockerSocket: r.fake.Socket(), DockerBinary: r.script,
		dockerNoWatcher: !watch, dockerBackoff: []time.Duration{5 * time.Millisecond, 10 * time.Millisecond}, dockerTick: 20 * time.Millisecond,
	}
}

func newDockerRigWith(t *testing.T, watch bool) *dockerRig {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "docker.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	fake := dockertest.NewServer(t)
	rig := &dockerRig{t: t, st: st, fake: fake, dir: dir, argvLog: filepath.Join(dir, "argv.log"), script: filepath.Join(dir, "docker")}
	script := "#!/bin/sh\n" +
		"printf '%s | DOCKER_HOST=%s\\n' \"$*\" \"$DOCKER_HOST\" >> '" + rig.argvLog + "'\n" +
		"[ -f '" + dir + "/stderr' ] && cat '" + dir + "/stderr' >&2\n" +
		"[ -f '" + dir + "/exit' ] && exit $(cat '" + dir + "/exit')\n" +
		"exit 0\n"
	if err = os.WriteFile(rig.script, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	rig.bus = events.New()
	rig.m = NewManager(st, rig.bus, rig.testDockerConfig(watch))
	t.Cleanup(rig.m.Close)
	return rig
}

func (r *dockerRig) argvLines() []string {
	raw, err := os.ReadFile(r.argvLog)
	if err != nil {
		return nil
	}
	return strings.Split(strings.TrimSpace(string(raw)), "\n")
}

// addContainer sahteye bir container ekler; project doluysa compose etiketleri konur.
func (r *dockerRig) addContainer(id, name, project, service, health string, running bool) {
	var info dockerapi.ContainerInfo
	info.ID, info.Name = id, "/"+name
	info.Config.Labels = map[string]string{}
	if project != "" {
		info.Config.Labels[dockerapi.ComposeProjectLabel] = project
		info.Config.Labels[dockerapi.ComposeServiceLabel] = service
	}
	info.State.Running = running
	info.State.Status = "exited"
	if running {
		info.State.Status = "running"
	}
	if health != "" {
		info.State.Health = &struct {
			Status string `json:"Status"`
			Log    []struct {
				Output string `json:"Output"`
			} `json:"Log"`
		}{Status: health}
	}
	r.fake.AddContainer(info)
}

func (r *dockerRig) saveCommand(id, summary string, spec domain.DockerSpec) domain.CommandDefinition {
	r.t.Helper()
	now := time.Now().UTC()
	command := domain.CommandDefinition{ID: id, Name: id, Command: summary, Cwd: r.dir, Kind: "service", ConcurrencyPolicy: "forbid", Driver: domain.DriverDocker, Docker: &spec, CreatedAt: now, UpdatedAt: now}
	if err := r.st.SaveCommand(context.Background(), &command); err != nil {
		r.t.Fatal(err)
	}
	return command
}

func (r *dockerRig) serviceRuns(commandID string) []domain.Run {
	r.t.Helper()
	runs, err := r.st.RunsForCommand(context.Background(), commandID, 50)
	if err != nil {
		r.t.Fatal(err)
	}
	var out []domain.Run
	for _, run := range runs {
		if run.Shell == dockerShell {
			out = append(out, run)
		}
	}
	return out
}

func (r *dockerRig) hasCall(call string) bool {
	for _, item := range r.fake.Calls() {
		if item == call {
			return true
		}
	}
	return false
}

func waitFor(t *testing.T, what string, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestDockerStartComposeRunsUpThenAttaches(t *testing.T) {
	rig := newDockerRig(t)
	rig.addContainer("v1", "hotel-vault-1", "hotel", "vault", "starting", true)
	command := rig.saveCommand("vault", "docker: vault", domain.DockerSpec{ComposeProject: "hotel", ComposeServices: []string{"vault"}})
	ctx := context.Background()
	run, err := rig.m.StartCommand(ctx, command.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if run.Shell != dockerShell || !run.Active() || run.Command != "docker: vault" || run.Kind != "service" || run.LifecycleAction != "start" || run.ProcessGroupID != 0 || run.CommandDefinitionID != command.ID {
		t.Fatalf("service run = %+v", run)
	}
	if run.Readiness != domain.ReadinessWaiting || len(run.Containers) != 1 || run.Containers[0].Health != "starting" {
		t.Fatalf("a starting healthcheck keeps the run waiting: %+v", run)
	}
	// Oluşturma görevi normal bir task Run'dır ve compose'a keşfedilen soketi verir.
	runs, _ := rig.st.RunsForCommand(ctx, command.ID, 10)
	var creation *domain.Run
	for i := range runs {
		if runs[i].Shell != dockerShell {
			creation = &runs[i]
		}
	}
	if creation == nil || creation.Kind != "task" || creation.Status != domain.RunCompleted || !strings.Contains(creation.Command, "up -d --no-deps vault") {
		t.Fatalf("creation run = %+v", creation)
	}
	lines := rig.argvLines()
	if len(lines) != 1 || !strings.Contains(lines[0], "compose up -d --no-deps vault") || !strings.Contains(lines[0], "DOCKER_HOST=unix://"+rig.fake.Socket()) {
		t.Fatalf("compose invocations = %q", lines)
	}

	rig.fake.Update("v1", func(info *dockerapi.ContainerInfo) { info.State.Health.Status = "healthy" })
	refreshed, err := rig.m.refreshDockerRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if refreshed.Readiness != domain.ReadinessReady || refreshed.Containers[0].Health != "healthy" {
		t.Fatalf("after the health update: %+v", refreshed)
	}
	stored, _ := rig.st.Run(ctx, run.ID)
	if stored.Readiness != domain.ReadinessReady {
		t.Fatalf("stored readiness = %s", stored.Readiness)
	}
}

func TestDockerStartAlreadyRunningReturnsSameRun(t *testing.T) {
	rig := newDockerRig(t)
	rig.addContainer("v1", "hotel-vault-1", "hotel", "vault", "", true)
	command := rig.saveCommand("vault", "docker: vault", domain.DockerSpec{ComposeProject: "hotel", ComposeServices: []string{"vault"}})
	first, err := rig.m.StartCommand(context.Background(), command.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	second, err := rig.m.StartCommand(context.Background(), command.ID, "")
	if !errors.Is(err, ErrAlreadyRunning) || second == nil || second.ID != first.ID {
		t.Fatalf("second start = %+v err=%v", second, err)
	}
	if lines := rig.argvLines(); len(lines) != 1 {
		t.Fatalf("compose must not run twice: %q", lines)
	}
}

func TestDockerStartPlainContainersCallsAPI(t *testing.T) {
	rig := newDockerRig(t)
	rig.addContainer("p1", "hotel-php", "", "", "", false)
	rig.addContainer("n1", "nginx", "", "", "", false)
	command := rig.saveCommand("web", "docker: hotel-php, nginx", domain.DockerSpec{Containers: []string{"hotel-php", "nginx"}})
	run, err := rig.m.StartCommand(context.Background(), command.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if !rig.hasCall("POST /containers/hotel-php/start") || !rig.hasCall("POST /containers/nginx/start") {
		t.Fatalf("calls = %v", rig.fake.Calls())
	}
	if run.Command != "docker: hotel-php, nginx" || len(run.Containers) != 2 || run.Containers[0].Name != "hotel-php" || run.Containers[1].Name != "nginx" || run.Containers[0].State != "running" {
		t.Fatalf("run = %+v", run)
	}
	if lines := rig.argvLines(); len(lines) != 0 {
		t.Fatalf("plain containers must not invoke compose: %q", lines)
	}
}

func TestDockerStartMissingContainerFails(t *testing.T) {
	rig := newDockerRig(t)
	rig.addContainer("p1", "hotel-php", "", "", "", false)
	command := rig.saveCommand("web", "docker: hotel-php, nginx", domain.DockerSpec{Containers: []string{"hotel-php", "nginx"}})
	_, err := rig.m.StartCommand(context.Background(), command.ID, "")
	if err == nil || !strings.Contains(err.Error(), "nginx") {
		t.Fatalf("err = %v", err)
	}
	if len(rig.serviceRuns(command.ID)) != 0 {
		t.Fatal("a failed start must not leave a service run")
	}
	if rig.hasCall("POST /containers/hotel-php/start") {
		t.Fatal("nothing may be started when a member is missing")
	}
}

func TestDockerStopSavesStoppingBeforeAPI(t *testing.T) {
	rig := newDockerRig(t)
	rig.addContainer("p1", "hotel-php", "", "", "", true)
	rig.addContainer("n1", "nginx", "", "", "", true)
	command := rig.saveCommand("web", "docker: hotel-php, nginx", domain.DockerSpec{Containers: []string{"hotel-php", "nginx"}})
	run, err := rig.m.StartCommand(context.Background(), command.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	seen := map[string]domain.RunStatus{}
	for _, id := range []string{"p1", "n1"} {
		rig.fake.OnCall("POST", "/containers/"+id+"/stop", func() {
			stored, _ := rig.st.Run(context.Background(), run.ID)
			mu.Lock()
			seen[id] = stored.Status
			mu.Unlock()
		})
	}
	stopped, err := rig.m.StopCommand(context.Background(), command.ID)
	if err != nil || len(stopped) != 1 {
		t.Fatalf("stop = %+v err=%v", stopped, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if seen["p1"] != domain.RunStopping || seen["n1"] != domain.RunStopping {
		t.Fatalf("the run must be stored as stopping before the API is called: %v", seen)
	}
	final, _ := rig.st.Run(context.Background(), run.ID)
	if final.Status != domain.RunStopped || final.EndedAt == nil || final.Readiness != domain.ReadinessUnknown {
		t.Fatalf("final run = %+v", final)
	}
	// Container'lar üye sırasının tersiyle durdurulur.
	var order []string
	for _, call := range rig.fake.Calls() {
		if strings.HasSuffix(call, "/stop") {
			order = append(order, call)
		}
	}
	if len(order) != 2 || order[0] != "POST /containers/n1/stop" || order[1] != "POST /containers/p1/stop" {
		t.Fatalf("stop order = %v", order)
	}
}

func TestDockerStopRunDirectlyStopsTheLauncher(t *testing.T) {
	rig := newDockerRig(t)
	rig.addContainer("p1", "hotel-php", "", "", "", true)
	command := rig.saveCommand("web", "docker: hotel-php", domain.DockerSpec{Containers: []string{"hotel-php"}})
	run, err := rig.m.StartCommand(context.Background(), command.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	stopped, err := rig.m.Stop(context.Background(), run.ID)
	if err != nil || stopped.Status != domain.RunStopped || !rig.hasCall("POST /containers/p1/stop") {
		t.Fatalf("stopped = %+v err=%v calls=%v", stopped, err, rig.fake.Calls())
	}
	// Durmuş bir Run'ı yeniden durdurmak bir şey yapmaz.
	again, err := rig.m.Stop(context.Background(), run.ID)
	if err != nil || again.Status != domain.RunStopped {
		t.Fatalf("second stop = %+v err=%v", again, err)
	}
}

func TestDockerMatchesOnlyOwnProject(t *testing.T) {
	rig := newDockerRig(t)
	rig.addContainer("a1", "a-redis-1", "a", "redis", "", true)
	rig.addContainer("b1", "b-redis-1", "b", "redis", "", true)
	command := rig.saveCommand("redis", "docker: redis", domain.DockerSpec{ComposeProject: "a", ComposeServices: []string{"redis"}})
	run, err := rig.m.StartCommand(context.Background(), command.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(run.Containers) != 1 || run.Containers[0].ID != "a1" {
		t.Fatalf("a launcher must attach only to its own project: %+v", run.Containers)
	}
	if _, err = rig.m.Stop(context.Background(), run.ID); err != nil {
		t.Fatal(err)
	}
	if rig.hasCall("POST /containers/b1/stop") || !rig.hasCall("POST /containers/a1/stop") {
		t.Fatalf("calls = %v", rig.fake.Calls())
	}
}

func TestDockerRecreateAddsForceRecreate(t *testing.T) {
	rig := newDockerRig(t)
	rig.addContainer("v1", "hotel-vault-1", "hotel", "vault", "", true)
	command := rig.saveCommand("vault", "docker: vault", domain.DockerSpec{ComposeProject: "hotel", ComposeServices: []string{"vault"}})
	first, err := rig.m.StartCommand(context.Background(), command.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	second, err := rig.m.RecreateCommand(context.Background(), command.ID)
	if err != nil {
		t.Fatal(err)
	}
	lines := rig.argvLines()
	if len(lines) != 2 || strings.Contains(lines[0], "--force-recreate") || !strings.Contains(lines[1], "up -d --no-deps --force-recreate vault") {
		t.Fatalf("compose invocations = %q", lines)
	}
	if second.ID == first.ID || !second.Active() {
		t.Fatalf("recreate must attach a new run: %s vs %s", second.ID, first.ID)
	}
	old, _ := rig.st.Run(context.Background(), first.ID)
	if old.Active() || old.StopReason != "recreated" {
		t.Fatalf("the previous run must close: %+v", old)
	}
	if rig.hasCall("POST /containers/v1/stop") {
		t.Fatal("compose replaces the containers; AgentShell must not stop them first")
	}
}

func TestDockerRecreateRejectsPlainContainers(t *testing.T) {
	rig := newDockerRig(t)
	rig.addContainer("p1", "hotel-php", "", "", "", true)
	command := rig.saveCommand("web", "docker: hotel-php", domain.DockerSpec{Containers: []string{"hotel-php"}})
	if _, err := rig.m.RecreateCommand(context.Background(), command.ID); err == nil || !strings.Contains(err.Error(), "compose") {
		t.Fatalf("err = %v", err)
	}
}

func TestDockerStartUnreachableFails(t *testing.T) {
	rig := newDockerRig(t)
	missing := filepath.Join(rig.dir, "gone.sock")
	rig.m.cfg.DockerSocket = missing
	command := rig.saveCommand("vault", "docker: vault", domain.DockerSpec{ComposeProject: "hotel", ComposeServices: []string{"vault"}})
	run, err := rig.m.StartCommand(context.Background(), command.ID, "")
	if err == nil || !errors.Is(err, ErrDockerUnreachable) || err.Error() != "Docker is not reachable (tried "+missing+")" {
		t.Fatalf("err = %v", err)
	}
	if run != nil {
		t.Fatalf("no run may be created: %+v", run)
	}
	if runs, _ := rig.st.RunsForCommand(context.Background(), command.ID, 10); len(runs) != 0 {
		t.Fatalf("runs = %+v", runs)
	}
	if lines := rig.argvLines(); len(lines) != 0 {
		t.Fatalf("compose must not run without Docker: %q", lines)
	}
}

func TestDockerComposeCreatedNoContainer(t *testing.T) {
	rig := newDockerRig(t)
	command := rig.saveCommand("vault", "docker: vault", domain.DockerSpec{ComposeProject: "hotel", ComposeServices: []string{"vault"}})
	_, err := rig.m.StartCommand(context.Background(), command.ID, "")
	want := "compose created no container for service vault in " + rig.dir
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v, want %q", err, want)
	}
	if len(rig.serviceRuns(command.ID)) != 0 {
		t.Fatal("no service run may exist")
	}
}

func TestDockerComposeFailureReturnsItsOutputAndCreatesNoServiceRun(t *testing.T) {
	rig := newDockerRig(t)
	_ = os.WriteFile(filepath.Join(rig.dir, "stderr"), []byte("pull access denied for vault\n"), 0o644)
	_ = os.WriteFile(filepath.Join(rig.dir, "exit"), []byte("1"), 0o644)
	command := rig.saveCommand("vault", "docker: vault", domain.DockerSpec{ComposeProject: "hotel", ComposeServices: []string{"vault"}})
	creation, err := rig.m.StartCommand(context.Background(), command.ID, "")
	if err == nil || !strings.Contains(err.Error(), "pull access denied for vault") {
		t.Fatalf("err = %v", err)
	}
	if creation == nil || creation.Status != domain.RunFailed || creation.Shell == dockerShell {
		t.Fatalf("the failed creation task run is returned: %+v", creation)
	}
	if len(rig.serviceRuns(command.ID)) != 0 {
		t.Fatal("no service run may exist")
	}
}

func frame(stream byte, text string) []byte {
	out := []byte{stream, 0, 0, 0, 0, 0, 0, byte(len(text))}
	return append(out, text...)
}

func readStdout(t *testing.T, run *domain.Run) string {
	t.Helper()
	raw, _ := os.ReadFile(run.StdoutPath)
	return string(raw)
}

func TestDockerLogsPrefixedForMultipleContainers(t *testing.T) {
	rig := newDockerRig(t)
	rig.addContainer("m1", "redis-master", "hotel", "redis-master", "", true)
	rig.addContainer("s1", "redis-slave1", "hotel", "redis-slave1", "", true)
	rig.fake.SetLogs("m1", frame(1, "master ready\n"))
	rig.fake.SetLogs("s1", append(frame(1, "slave ready\n"), frame(2, "warn\n")...))
	command := rig.saveCommand("redis", "docker: redis-master, redis-slave1", domain.DockerSpec{ComposeProject: "hotel", ComposeServices: []string{"redis-master", "redis-slave1"}})
	run, err := rig.m.StartCommand(context.Background(), command.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "both log streams", func() bool {
		out := readStdout(t, run)
		return strings.Contains(out, "[redis-master] master ready\n") && strings.Contains(out, "[redis-slave1] slave ready\n") && strings.Contains(out, "[redis-slave1] warn\n")
	})
}

func TestDockerLogsSingleContainerIsNotPrefixed(t *testing.T) {
	rig := newDockerRig(t)
	rig.addContainer("v1", "hotel-vault-1", "hotel", "vault", "", true)
	rig.fake.SetLogs("v1", frame(1, "vault ready\n"))
	command := rig.saveCommand("vault", "docker: vault", domain.DockerSpec{ComposeProject: "hotel", ComposeServices: []string{"vault"}})
	run, err := rig.m.StartCommand(context.Background(), command.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the log line", func() bool { return strings.Contains(readStdout(t, run), "vault ready\n") })
	if strings.Contains(readStdout(t, run), "[") {
		t.Fatalf("a single container needs no prefix: %q", readStdout(t, run))
	}
	// Birleşik günlük de aynı satırı taşır (arayüz combined akışını okur).
	combined, _ := os.ReadFile(run.CombinedPath)
	if !strings.Contains(string(combined), "vault ready\n") {
		t.Fatalf("combined = %q", combined)
	}
}

func TestDockerRestartCommandCallsRestartPerContainer(t *testing.T) {
	rig := newDockerRig(t)
	rig.addContainer("p1", "hotel-php", "", "", "", true)
	rig.addContainer("n1", "nginx", "", "", "", true)
	command := rig.saveCommand("web", "docker: hotel-php, nginx", domain.DockerSpec{Containers: []string{"hotel-php", "nginx"}})
	first, err := rig.m.StartCommand(context.Background(), command.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	restarted, err := rig.m.RestartCommand(context.Background(), command.ID)
	if err != nil || restarted.ID != first.ID || !restarted.Active() {
		t.Fatalf("restart = %+v err=%v", restarted, err)
	}
	if !rig.hasCall("POST /containers/p1/restart") || !rig.hasCall("POST /containers/n1/restart") {
		t.Fatalf("calls = %v", rig.fake.Calls())
	}
	// Çalışmayan bir launcher'ı yeniden başlatmak onu başlatır.
	if _, err = rig.m.StopCommand(context.Background(), command.ID); err != nil {
		t.Fatal(err)
	}
	again, err := rig.m.RestartCommand(context.Background(), command.ID)
	if err != nil || again.ID == first.ID || !again.Active() {
		t.Fatalf("restart of a stopped launcher = %+v err=%v", again, err)
	}
}

func TestDockerCloseLeavesContainersRunning(t *testing.T) {
	rig := newDockerRig(t)
	rig.addContainer("p1", "hotel-php", "", "", "", true)
	command := rig.saveCommand("web", "docker: hotel-php", domain.DockerSpec{Containers: []string{"hotel-php"}})
	run, err := rig.m.StartCommand(context.Background(), command.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	rig.m.Close()
	if rig.hasCall("POST /containers/p1/stop") {
		t.Fatal("shutting the Runtime down must not stop containers")
	}
	stored, _ := rig.st.Run(context.Background(), run.ID)
	if !stored.Active() {
		t.Fatalf("the docker run stays active for the next Runtime to reattach: %+v", stored)
	}
}

func TestDockerRefreshClosesRunWhenContainersExit(t *testing.T) {
	rig := newDockerRig(t)
	rig.addContainer("p1", "hotel-php", "", "", "", true)
	command := rig.saveCommand("web", "docker: hotel-php", domain.DockerSpec{Containers: []string{"hotel-php"}})
	run, err := rig.m.StartCommand(context.Background(), command.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	rig.fake.Update("p1", func(info *dockerapi.ContainerInfo) {
		info.State.Running, info.State.Status, info.State.ExitCode = false, "exited", 137
	})
	closed, err := rig.m.refreshDockerRun(context.Background(), run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if closed.Status != domain.RunFailed || closed.StopReason != "container hotel-php exited (code 137)" || closed.EndedAt == nil {
		t.Fatalf("closed = %+v", closed)
	}
	if _, active := rig.m.dockerFollowing(run.ID); active {
		t.Fatal("log followers must stop when the run closes")
	}
}

func TestDockerContainersAreMissingAfterRemoval(t *testing.T) {
	rig := newDockerRig(t)
	rig.addContainer("v1", "hotel-vault-1", "hotel", "vault", "", true)
	command := rig.saveCommand("vault", "docker: vault", domain.DockerSpec{ComposeProject: "hotel", ComposeServices: []string{"vault"}})
	run, err := rig.m.StartCommand(context.Background(), command.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	rig.fake.Remove("v1")
	closed, err := rig.m.refreshDockerRun(context.Background(), run.ID)
	if err != nil || closed.Status != domain.RunFailed || closed.StopReason != "container hotel-vault-1 was removed outside AgentShell" {
		t.Fatalf("closed = %+v err=%v", closed, err)
	}
}
