package dockerapi_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/dockerapi"
	"github.com/agentshell/agentshell/internal/dockerapi/dockertest"
)

func container(id, name string, labels map[string]string) dockerapi.ContainerInfo {
	var info dockerapi.ContainerInfo
	info.ID, info.Name = id, "/"+name
	info.State.Status, info.State.Running = "running", true
	info.Config.Labels = labels
	return info
}

func ctxWithTimeout(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return ctx
}

// shortHome unix soket yolu ~104 baytı aşmasın diye t.TempDir yerine kısa bir dizin açar.
func shortHome(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "dh")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func TestDiscoverOrder(t *testing.T) {
	srv := dockertest.NewServer(t)
	home := shortHome(t)
	link := filepath.Join(home, ".orbstack", "run", "docker.sock")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(srv.Socket(), link); err != nil {
		t.Fatal(err)
	}
	getenv := func(key string) string {
		if key == "DOCKER_HOST" {
			return "unix:///nope"
		}
		return ""
	}
	socket, tried, err := dockerapi.Discover(ctxWithTimeout(t), getenv, home)
	if err != nil {
		t.Fatal(err)
	}
	if socket != link {
		t.Fatalf("socket = %q, want %q", socket, link)
	}
	if len(tried) != 2 || tried[0] != "/nope" || tried[1] != link {
		t.Fatalf("tried = %v", tried)
	}

	// unix:// dışındaki DOCKER_HOST değerleri atlanır ve denenenler arasında görünmez.
	tcp := func(key string) string {
		if key == "DOCKER_HOST" {
			return "tcp://127.0.0.1:2375"
		}
		return ""
	}
	socket, tried, err = dockerapi.Discover(ctxWithTimeout(t), tcp, home)
	if err != nil || socket != link || len(tried) != 1 {
		t.Fatalf("tcp host: socket=%q tried=%v err=%v", socket, tried, err)
	}
}

func TestDiscoverUnreachable(t *testing.T) {
	home := shortHome(t)
	getenv := func(key string) string {
		if key == "DOCKER_HOST" {
			return "unix://" + filepath.Join(home, "missing.sock")
		}
		return ""
	}
	socket, tried, err := dockerapi.Discover(ctxWithTimeout(t), getenv, home)
	if err == nil {
		t.Skipf("a real Docker answers on %s; the unreachable path cannot be tested on this machine", socket)
	}
	if !strings.HasPrefix(err.Error(), "Docker is not reachable (tried ") || !strings.Contains(err.Error(), filepath.Join(home, "missing.sock")) || len(tried) < 3 {
		t.Fatalf("err = %v tried = %v", err, tried)
	}
}

func TestPing(t *testing.T) {
	srv := dockertest.NewServer(t)
	if err := dockerapi.New(srv.Socket()).Ping(ctxWithTimeout(t)); err != nil {
		t.Fatal(err)
	}
	if err := dockerapi.New(filepath.Join(shortHome(t), "none.sock")).Ping(ctxWithTimeout(t)); err == nil {
		t.Fatal("a missing socket must not answer")
	}
}

func TestListFiltersByLabels(t *testing.T) {
	srv := dockertest.NewServer(t)
	label := func(project, service string) map[string]string {
		return map[string]string{dockerapi.ComposeProjectLabel: project, dockerapi.ComposeServiceLabel: service}
	}
	srv.AddContainer(container("aaa1", "a-redis-1", label("a", "redis")))
	srv.AddContainer(container("aaa2", "a-vault-1", label("a", "vault")))
	srv.AddContainer(container("bbb1", "b-redis-1", label("b", "redis")))
	srv.AddContainer(container("plain1", "hotel-php", nil))
	srv.AddContainer(container("plain2", "hotel-php-extra", nil))
	client := dockerapi.New(srv.Socket())

	got, err := client.List(ctxWithTimeout(t), map[string]string{dockerapi.ComposeProjectLabel: "a", dockerapi.ComposeServiceLabel: "redis"}, nil)
	if err != nil || len(got) != 1 || got[0].ID != "aaa1" {
		t.Fatalf("project a redis = %+v err=%v", got, err)
	}
	if state := got[0].ToState(); state.Service != "redis" || state.Name != "a-redis-1" {
		t.Fatalf("state = %+v", state)
	}
	all, err := client.List(ctxWithTimeout(t), nil, nil)
	if err != nil || len(all) != 5 {
		t.Fatalf("all = %d err=%v", len(all), err)
	}
	projectA, err := client.List(ctxWithTimeout(t), map[string]string{dockerapi.ComposeProjectLabel: "a"}, nil)
	if err != nil || len(projectA) != 2 {
		t.Fatalf("project a = %d err=%v", len(projectA), err)
	}

	// Ad eşleşmesi birebirdir: "hotel-php" "hotel-php-extra"yı getirmez; baştaki "/" önemsizdir.
	named, err := client.List(ctxWithTimeout(t), nil, []string{"/hotel-php"})
	if err != nil || len(named) != 1 || named[0].ID != "plain1" {
		t.Fatalf("named = %+v err=%v", named, err)
	}
}

func TestInspectNotFound(t *testing.T) {
	srv := dockertest.NewServer(t)
	client := dockerapi.New(srv.Socket())
	if _, err := client.Inspect(ctxWithTimeout(t), "ghost"); !errors.Is(err, dockerapi.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	srv.AddContainer(container("abc123", "vault", nil))
	byName, err := client.Inspect(ctxWithTimeout(t), "vault")
	if err != nil || byName.ID != "abc123" {
		t.Fatalf("inspect by name = %+v err=%v", byName, err)
	}
}

func TestStartStopRestart(t *testing.T) {
	srv := dockertest.NewServer(t)
	srv.AddContainer(container("c1", "vault", nil))
	client := dockerapi.New(srv.Socket())
	ctx := ctxWithTimeout(t)
	if err := client.Stop(ctx, "c1", 10*time.Second); err != nil {
		t.Fatal(err)
	}
	if info, _ := client.Inspect(ctx, "c1"); info.State.Running || info.State.Status != "exited" {
		t.Fatalf("after stop: %+v", info.State)
	}
	if err := client.Start(ctx, "c1"); err != nil {
		t.Fatal(err)
	}
	if err := client.Restart(ctx, "c1"); err != nil {
		t.Fatal(err)
	}
	if err := client.Start(ctx, "ghost"); !errors.Is(err, dockerapi.ErrNotFound) {
		t.Fatalf("start of a missing container: %v", err)
	}
	calls := strings.Join(srv.Calls(), "\n")
	for _, want := range []string{"POST /containers/c1/stop", "POST /containers/c1/start", "POST /containers/c1/restart"} {
		if !strings.Contains(calls, want) {
			t.Fatalf("calls missing %q:\n%s", want, calls)
		}
	}
}

func TestStopAlreadyStopped304(t *testing.T) {
	srv := dockertest.NewServer(t)
	info := container("c1", "vault", nil)
	info.State.Status, info.State.Running = "exited", false
	srv.AddContainer(info)
	client := dockerapi.New(srv.Socket())
	if err := client.Stop(ctxWithTimeout(t), "c1", 10*time.Second); err != nil {
		t.Fatalf("stopping a stopped container must succeed: %v", err)
	}
	// Çalışan bir container'a Start da 304 döner ve başarıdır.
	srv.AddContainer(container("c2", "nginx", nil))
	if err := client.Start(ctxWithTimeout(t), "c2"); err != nil {
		t.Fatalf("starting a running container must succeed: %v", err)
	}
}

func TestEventsStream(t *testing.T) {
	srv := dockertest.NewServer(t)
	client := dockerapi.New(srv.Socket())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	events, errs := client.Events(ctx)
	srv.Emit(dockerapi.Event{Action: "die", ContainerID: "c1", Attributes: map[string]string{"exitCode": "137"}})
	srv.Emit(dockerapi.Event{Action: "health_status: healthy", ContainerID: "c2"})
	next := func() dockerapi.Event {
		select {
		case ev, ok := <-events:
			if !ok {
				t.Fatal("event channel closed early")
			}
			return ev
		case err := <-errs:
			t.Fatalf("stream error: %v", err)
		case <-time.After(3 * time.Second):
			t.Fatal("event did not arrive")
		}
		return dockerapi.Event{}
	}
	first := next()
	if first.Action != "die" || first.ContainerID != "c1" || first.Attributes["exitCode"] != "137" || first.Time.IsZero() {
		t.Fatalf("first = %+v", first)
	}
	if second := next(); second.Action != "health_status" || second.ContainerID != "c2" {
		t.Fatalf("second = %+v", second)
	}
	cancel()
	select {
	case _, ok := <-events:
		if ok {
			t.Fatal("no more events expected")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cancelling the context must close the event channel")
	}
	select {
	case err, ok := <-errs:
		if ok && err != nil {
			t.Fatalf("cancellation is not an error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the error channel must close too")
	}
}

func TestEventsReportsDroppedStream(t *testing.T) {
	srv := dockertest.NewServer(t)
	events, errs := dockerapi.New(srv.Socket()).Events(context.Background())
	srv.Close()
	select {
	case err := <-errs:
		if err == nil {
			t.Fatal("expected an error when the engine goes away")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("a dropped stream must be reported")
	}
	if _, ok := <-events; ok {
		t.Fatal("the event channel must close")
	}
}

func TestEventsUnreachable(t *testing.T) {
	client := dockerapi.New(filepath.Join(shortHome(t), "none.sock"))
	events, errs := client.Events(ctxWithTimeout(t))
	if err := <-errs; err == nil {
		t.Fatal("expected a connection error")
	}
	if _, ok := <-events; ok {
		t.Fatal("the event channel must be closed")
	}
}

func TestLogsDemux(t *testing.T) {
	srv := dockertest.NewServer(t)
	srv.AddContainer(container("c1", "vault", nil))
	srv.SetLogs("c1", []byte("\x01\x00\x00\x00\x00\x00\x00\x05hello\x02\x00\x00\x00\x00\x00\x00\x04err\n"))
	var out bytes.Buffer
	if err := dockerapi.New(srv.Socket()).Logs(ctxWithTimeout(t), "c1", time.Time{}, false, &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "helloerr\n" {
		t.Fatalf("demuxed = %q", out.String())
	}
}

func TestLogsTTYRaw(t *testing.T) {
	srv := dockertest.NewServer(t)
	info := container("c1", "tty-box", nil)
	info.Config.Tty = true
	srv.AddContainer(info)
	srv.SetLogs("c1", []byte("abc\n"))
	var out bytes.Buffer
	if err := dockerapi.New(srv.Socket()).Logs(ctxWithTimeout(t), "c1", time.Now().Add(-time.Minute), true, &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "abc\n" {
		t.Fatalf("tty logs must be copied raw, got %q", out.String())
	}
}

func TestLogsMissingContainer(t *testing.T) {
	srv := dockertest.NewServer(t)
	var out bytes.Buffer
	if err := dockerapi.New(srv.Socket()).Logs(ctxWithTimeout(t), "ghost", time.Time{}, false, &out); !errors.Is(err, dockerapi.ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestToStateNoHealthcheck(t *testing.T) {
	info := container("c1", "plain", map[string]string{dockerapi.ComposeServiceLabel: "web"})
	state := info.ToState()
	if state.Health != "none" || state.State != "running" || state.Name != "plain" || state.Service != "web" || state.ID != "c1" {
		t.Fatalf("state = %+v", state)
	}
}

func TestToStateHealthPortsAndExit(t *testing.T) {
	info := container("c1", "rabbit", nil)
	info.State.Status, info.State.Running, info.State.ExitCode = "exited", false, 137
	info.State.FinishedAt = "2026-12-08T10:00:00.5Z"
	info.RestartCount = 3
	info.HostConfig.RestartPolicy.Name = "on-failure"
	info.HostConfig.RestartPolicy.MaximumRetryCount = 3
	info.State.Health = &struct {
		Status string `json:"Status"`
		Log    []struct {
			Output string `json:"Output"`
		} `json:"Log"`
	}{Status: "unhealthy", Log: []struct {
		Output string `json:"Output"`
	}{{Output: "first"}, {Output: "  " + strings.Repeat("x", 400) + "\n"}}}
	info.NetworkSettings.Ports = map[string][]struct {
		HostIP   string `json:"HostIp"`
		HostPort string `json:"HostPort"`
	}{"5672/tcp": {{HostIP: "0.0.0.0", HostPort: "5672"}, {HostIP: "::", HostPort: "5672"}}, "15672/tcp": {{HostPort: "15672"}}, "4369/tcp": nil}
	state := info.ToState()
	if state.Health != "unhealthy" || state.ExitCode != 137 || state.RestartCount != 3 || state.RestartPolicy != "on-failure" || state.RestartMax != 3 {
		t.Fatalf("state = %+v", state)
	}
	if len(state.HealthLog) != 300 || strings.TrimSpace(state.HealthLog) != state.HealthLog {
		t.Fatalf("health log = %d bytes", len(state.HealthLog))
	}
	if len(state.Ports) != 2 || state.Ports[0] != 5672 || state.Ports[1] != 15672 {
		t.Fatalf("ports = %v", state.Ports)
	}
	if state.DiedAt == nil || state.DiedAt.Format(time.RFC3339Nano) != "2026-12-08T10:00:00.5Z" {
		t.Fatalf("died at = %v", state.DiedAt)
	}
	running := container("c2", "up", nil)
	running.State.FinishedAt = "0001-01-01T00:00:00Z"
	if running.ToState().DiedAt != nil {
		t.Fatal("a running container has no death time")
	}
}

func TestVolumesListsOnlyTheProjectsVolumes(t *testing.T) {
	srv := dockertest.NewServer(t)
	srv.SetVolumes("as-a1b2c3", "as-a1b2c3_pgdata", "as-a1b2c3_extra")
	srv.SetVolumes("hotel-docker", "hotel-docker_mysql")
	client := dockerapi.New(srv.Socket())
	names, err := client.Volumes(ctxWithTimeout(t), "as-a1b2c3")
	if err != nil || len(names) != 2 || names[0] != "as-a1b2c3_extra" || names[1] != "as-a1b2c3_pgdata" {
		t.Fatalf("%v %v", names, err)
	}
	if none, err := client.Volumes(ctxWithTimeout(t), "as-zzzzzz"); err != nil || len(none) != 0 {
		t.Fatalf("%v %v", none, err)
	}
}

func TestLogsTailAndHostPorts(t *testing.T) {
	srv := dockertest.NewServer(t)
	info := container("c1", "pg", nil)
	info.NetworkSettings.Ports = map[string][]struct {
		HostIP   string `json:"HostIp"`
		HostPort string `json:"HostPort"`
	}{"5432/tcp": {{HostIP: "127.0.0.1", HostPort: "54321"}}, "8025/tcp": {{HostIP: "127.0.0.1", HostPort: "58025"}}, "9999/udp": nil}
	srv.AddContainer(info)
	srv.SetLogs("c1", []byte("\x01\x00\x00\x00\x00\x00\x00\x05hello\x02\x00\x00\x00\x00\x00\x00\x04err\n"))
	client := dockerapi.New(srv.Socket())
	text, err := client.LogsTail(ctxWithTimeout(t), "c1", 20, false)
	if err != nil || text != "helloerr\n" {
		t.Fatalf("%q %v", text, err)
	}
	got, err := client.Inspect(ctxWithTimeout(t), "c1")
	if err != nil {
		t.Fatal(err)
	}
	ports := got.HostPorts()
	if len(ports) != 2 || ports[5432] != 54321 || ports[8025] != 58025 {
		t.Fatalf("%v", ports)
	}
}
