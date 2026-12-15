package dockerapi

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func readFixture(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "compose-config.json"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestParseComposeConfig(t *testing.T) {
	project, err := ParseComposeConfig(readFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	if project.Name != "hotel-docker" || len(project.Services) != 3 {
		t.Fatalf("project = %+v", project)
	}
	rabbit := project.Services["rabbitmq"]
	if rabbit.Image != "rabbitmq:3.13-management" || !rabbit.Healthcheck || !reflect.DeepEqual(rabbit.Ports, []int{5672, 15672}) {
		t.Fatalf("rabbitmq = %+v", rabbit)
	}
	vault := project.Services["vault"]
	if vault.Healthcheck || !reflect.DeepEqual(vault.Ports, []int{8200}) || vault.ContainerName != "" {
		t.Fatalf("vault = %+v", vault)
	}
	redis := project.Services["redis-master"]
	if redis.ContainerName != "hotel-redis-master" || redis.Healthcheck || len(redis.Ports) != 0 {
		t.Fatalf("redis-master = %+v", redis)
	}
}

func TestParseComposeConfigEdgeCases(t *testing.T) {
	project, err := ParseComposeConfig([]byte(`{"name":"p","services":{
		"disabled":{"image":"a","healthcheck":{"disable":true}},
		"none":{"image":"b","healthcheck":{"test":["NONE"]}},
		"range":{"image":"c","ports":[{"published":"9000-9002","target":80},{"published":"","target":81},{"target":82},{"published":"x","target":83},{"published":"9001","target":84}]},
		"nullservice":null
	}}`))
	if err != nil {
		t.Fatal(err)
	}
	if project.Services["disabled"].Healthcheck || project.Services["none"].Healthcheck {
		t.Fatal("a disabled healthcheck is no healthcheck")
	}
	if got := project.Services["range"].Ports; !reflect.DeepEqual(got, []int{9000, 9001, 9002}) {
		t.Fatalf("ports = %v", got)
	}
	if _, err = ParseComposeConfig([]byte(`{"services":{}}`)); err == nil {
		t.Fatal("a config without a project name must be rejected")
	}
	if _, err = ParseComposeConfig([]byte(`not json`)); err == nil {
		t.Fatal("invalid JSON must be rejected")
	}
}

func TestUpCommandQuoting(t *testing.T) {
	c := Compose{Binary: "/opt/my tools/docker"}
	got := c.UpCommand([]string{"my compose.yml", "o'brien.yml"}, []string{"dev"}, []string{"redis-slave2", "redis-master"}, false)
	want := `'/opt/my tools/docker' compose -f 'my compose.yml' -f 'o'\''brien.yml' --profile dev up -d --no-deps redis-slave2 redis-master`
	if got != want {
		t.Fatalf("up command =\n%s\nwant\n%s", got, want)
	}
	plain := Compose{Binary: "/usr/bin/docker"}.UpCommand(nil, nil, []string{"vault"}, true)
	if plain != "/usr/bin/docker compose up -d --no-deps --force-recreate vault" {
		t.Fatalf("plain = %q", plain)
	}
	// Kabuk için tehlikeli karakterler tek tırnakla etkisizleşir.
	hostile := Compose{Binary: "docker"}.UpCommand([]string{"a;rm -rf x.yml"}, nil, []string{"$(whoami)"}, false)
	if !strings.Contains(hostile, `-f 'a;rm -rf x.yml'`) || !strings.Contains(hostile, `'$(whoami)'`) {
		t.Fatalf("hostile = %q", hostile)
	}
}

func TestFindBinaryFallback(t *testing.T) {
	home := t.TempDir()
	fail := func(string) (string, error) { return "", errors.New("not in PATH") }
	if _, err := FindBinary(fail, home); err == nil {
		t.Fatal("no docker anywhere must be an error")
	}
	fallback := filepath.Join(home, ".orbstack", "bin", "docker")
	if err := os.MkdirAll(filepath.Dir(fallback), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fallback, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := FindBinary(fail, home)
	if err != nil || got != fallback {
		t.Fatalf("fallback = %q err=%v", got, err)
	}
	found := func(name string) (string, error) { return "/usr/local/bin/" + name, nil }
	if got, err = FindBinary(found, home); err != nil || got != "/usr/local/bin/docker" {
		t.Fatalf("PATH lookup = %q err=%v", got, err)
	}
	// Çalıştırılamayan bir dosya geri dönüş sayılmaz.
	if err = os.Chmod(fallback, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err = FindBinary(fail, home); err == nil {
		t.Fatal("a non-executable fallback must not be used")
	}
}

// fakeDocker argümanlarını, çalışma dizinini ve DOCKER_HOST'u kaydedip fixture'ı basan bir betik yazar.
func fakeDocker(t *testing.T, exitCode int, stderr string) (binary, logFile string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.json"), readFixture(t), 0o644); err != nil {
		t.Fatal(err)
	}
	logFile = filepath.Join(dir, "log")
	script := "#!/bin/sh\n" +
		"printf '%s\\n' \"$*\" > '" + logFile + "'\n" +
		"pwd >> '" + logFile + "'\n" +
		"printf '%s\\n' \"$DOCKER_HOST\" >> '" + logFile + "'\n"
	if exitCode != 0 {
		script += "printf '%s' '" + stderr + "' >&2\nexit " + string(rune('0'+exitCode)) + "\n"
	} else {
		script += "cat '" + filepath.Join(dir, "config.json") + "'\n"
	}
	binary = filepath.Join(dir, "docker")
	if err := os.WriteFile(binary, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return binary, logFile
}

func TestComposeConfigRunsTheCLI(t *testing.T) {
	binary, logFile := fakeDocker(t, 0, "")
	cwd, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	project, err := Compose{Binary: binary, Socket: "/tmp/dk/s"}.Config(ctx, cwd, []string{"a.yml", "b.yml"}, []string{"dev", "ops"})
	if err != nil {
		t.Fatal(err)
	}
	if project.Name != "hotel-docker" || len(project.Services) != 3 {
		t.Fatalf("project = %+v", project)
	}
	raw, _ := os.ReadFile(logFile)
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 3 {
		t.Fatalf("log = %q", raw)
	}
	if lines[0] != "compose -f a.yml -f b.yml --profile dev --profile ops config --format json" || lines[1] != cwd || lines[2] != "unix:///tmp/dk/s" {
		t.Fatalf("argv/cwd/env = %q", lines)
	}
}

func TestComposeConfigWithoutSocketKeepsInheritedHost(t *testing.T) {
	t.Setenv("DOCKER_HOST", "unix:///inherited.sock")
	binary, logFile := fakeDocker(t, 0, "")
	if _, err := (Compose{Binary: binary}).Config(context.Background(), t.TempDir(), nil, nil); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(logFile)
	if !strings.HasSuffix(strings.TrimSpace(string(raw)), "unix:///inherited.sock") {
		t.Fatalf("without a socket the inherited DOCKER_HOST must stay: %q", raw)
	}
}

func TestComposeConfigErrorCarriesStderr(t *testing.T) {
	binary, _ := fakeDocker(t, 1, "  service \"web\" refers to undefined network  \n")
	_, err := Compose{Binary: binary}.Config(context.Background(), t.TempDir(), nil, nil)
	if err == nil || err.Error() != `service "web" refers to undefined network` {
		t.Fatalf("err = %v", err)
	}
}

func TestHostPortReadsThePublishedMapping(t *testing.T) {
	var info ContainerInfo
	info.NetworkSettings.Ports = map[string][]struct {
		HostIP   string `json:"HostIp"`
		HostPort string `json:"HostPort"`
	}{
		"5432/tcp": {{HostIP: "127.0.0.1", HostPort: "49153"}},
		"1025/tcp": {{HostIP: "127.0.0.1", HostPort: ""}, {HostIP: "::1", HostPort: "50001"}},
		"8025/tcp": nil,
	}
	if port, ok := info.HostPort(5432); !ok || port != 49153 {
		t.Fatalf("%d %v", port, ok)
	}
	if port, ok := info.HostPort(1025); !ok || port != 50001 {
		t.Fatalf("geçerli ilk bağlama: %d %v", port, ok)
	}
	for _, missing := range []int{8025, 80, 543} {
		if _, ok := info.HostPort(missing); ok {
			t.Errorf("%d yayınlanmamış", missing)
		}
	}
}

func TestComposeDownOnlyTouchesOwnedProjectsAndNeverUsesSecretsInArgv(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "argv.log")
	script := filepath.Join(dir, "docker")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho \"$PWD|$*\" >> "+log+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	compose := Compose{Binary: script}
	for _, bad := range []string{"", "hotel-docker", "as-", "as-AB", "AS-abcd12", "as-abc;rm", "as-ab", "as-a b cdef", "as-api", "as-prod", "as-a1b2c34", "as-a1b2c", "as-A1B2C3", "as-ghijkl"} {
		if err := compose.Down(context.Background(), dir, []string{"compose.yaml"}, bad, false); err == nil {
			t.Errorf("%q reddedilmeli", bad)
		}
	}
	if data, _ := os.ReadFile(log); len(data) != 0 {
		t.Fatalf("reddedilen projeler komut çalıştırmamalı: %s", data)
	}
	if err := compose.Down(context.Background(), dir, []string{"compose.yaml"}, "as-a1b2c3", false); err != nil {
		t.Fatal(err)
	}
	if err := compose.Down(context.Background(), dir, []string{"compose.yaml"}, "as-a1b2c3", true); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(log)
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	real, _ := filepath.EvalSymlinks(dir)
	if len(lines) != 2 || !strings.HasSuffix(lines[0], "|compose -f compose.yaml -p as-a1b2c3 down --remove-orphans") || !strings.HasSuffix(lines[1], "|compose -f compose.yaml -p as-a1b2c3 down --remove-orphans --volumes") || !strings.HasPrefix(lines[0], real+"|") {
		t.Fatalf("%v", lines)
	}
	if !OwnedProject("as-a1b2c3") || !OwnedProject("as-test-a1b2c3") || OwnedProject("hotel") || OwnedProject("as-test-") || OwnedProject("as-test-zzzzzz") {
		t.Fatal("OwnedProject")
	}
}

func TestComposeCleanEnvDropsHostVariables(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "must-not-leak")
	t.Setenv("DOCKER_CONTEXT", "orbstack")
	dir := t.TempDir()
	out := filepath.Join(dir, "env.out")
	script := filepath.Join(dir, "docker")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nenv > "+out+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := (Compose{Binary: script, Socket: "/tmp/x.sock", CleanEnv: true}).Down(context.Background(), dir, []string{"compose.yaml"}, "as-a1b2c3", false); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(out)
	got := string(data)
	if strings.Contains(got, "ANTHROPIC_API_KEY") || strings.Contains(got, "must-not-leak") {
		t.Errorf("temiz ortam sızdırdı: %s", got)
	}
	for _, want := range []string{"DOCKER_HOST=unix:///tmp/x.sock", "DOCKER_CONTEXT=orbstack", "PATH=", "HOME="} {
		if !strings.Contains(got, want) {
			t.Errorf("%s bekleniyordu: %s", want, got)
		}
	}
	if err := (Compose{Binary: script}).Down(context.Background(), dir, []string{"compose.yaml"}, "as-a1b2c3", false); err != nil {
		t.Fatal(err)
	}
	if data, _ = os.ReadFile(out); !strings.Contains(string(data), "ANTHROPIC_API_KEY=must-not-leak") {
		t.Error("CleanEnv kapalıyken ortam miras alınmalı")
	}
}

func TestComposeCleanEnvPutsTheBinaryDirectoryFirstInPATH(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "env.out")
	script := filepath.Join(dir, "docker")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nenv > "+out+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", "/usr/bin:/bin")
	if err := (Compose{Binary: script, CleanEnv: true}).Down(context.Background(), dir, []string{"compose.yaml"}, "as-a1b2c3", false); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(out)
	if !strings.Contains(string(data), "PATH="+dir+":/usr/bin:/bin\n") {
		t.Errorf("ikili klasörü PATH'in başında olmalı: %s", data)
	}
}
