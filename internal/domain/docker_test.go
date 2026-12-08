package domain

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestValidateDockerCommand(t *testing.T) {
	services := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = "svc" + string(rune('a'+i%26)) + strings.Repeat("x", i/26)
		}
		return out
	}
	docker := func(spec DockerSpec) CommandDefinition {
		return CommandDefinition{Driver: DriverDocker, Docker: &spec}
	}
	cases := []struct {
		name    string
		command CommandDefinition
		want    string
	}{
		{"both services and containers", docker(DockerSpec{ComposeServices: []string{"vault"}, Containers: []string{"nginx"}}), "set exactly one of compose_services or containers"},
		{"neither services nor containers", docker(DockerSpec{}), "set exactly one of compose_services or containers"},
		{"33 services", docker(DockerSpec{ComposeServices: services(33)}), "at most 32 entries"},
		{"33 containers", docker(DockerSpec{Containers: services(33)}), "at most 32 entries"},
		{"invalid service name", docker(DockerSpec{ComposeServices: []string{"bad name"}}), `invalid name "bad name"`},
		{"invalid container name", docker(DockerSpec{Containers: []string{"-leading"}}), `invalid name "-leading"`},
		{"unknown stop policy", docker(DockerSpec{ComposeServices: []string{"vault"}, StopPolicy: "never"}), "stop_policy must be stop or keep"},
		{"stop command set", func() CommandDefinition {
			c := docker(DockerSpec{ComposeServices: []string{"vault"}})
			c.StopCommand = "docker compose stop vault"
			return c
		}(), "stop_command and restart_command are not used by the docker driver"},
		{"restart command set", func() CommandDefinition {
			c := docker(DockerSpec{ComposeServices: []string{"vault"}})
			c.RestartCommand = "docker compose restart vault"
			return c
		}(), "stop_command and restart_command are not used by the docker driver"},
		{"docker block missing", CommandDefinition{Driver: DriverDocker}, "docker block is required for the docker driver"},
		{"valid compose", docker(DockerSpec{ComposeServices: []string{"redis-master", "redis_slave.1"}, ComposeProfiles: []string{"dev"}, StopPolicy: DockerStopPolicyKeep}), ""},
		{"valid compose with empty policy", docker(DockerSpec{ComposeServices: []string{"vault"}}), ""},
		{"valid containers", docker(DockerSpec{Containers: []string{"hotel-php", "nginx"}, StopPolicy: DockerStopPolicyStop}), ""},
		{"32 services are allowed", docker(DockerSpec{ComposeServices: services(32)}), ""},
		{"process launcher is untouched", CommandDefinition{StopCommand: "kill 1"}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateDockerCommand(tc.command)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestNormalizeDockerSpec(t *testing.T) {
	spec := DockerSpec{
		ComposeFiles:    []string{" a.yml ", "", "  "},
		ComposeProfiles: []string{"dev", " "},
		ComposeProject:  " hotel ",
		ComposeServices: []string{" vault ", ""},
		Containers:      []string{"  "},
	}
	NormalizeDockerSpec(&spec)
	want := DockerSpec{ComposeFiles: []string{"a.yml"}, ComposeProfiles: []string{"dev"}, ComposeProject: "hotel", ComposeServices: []string{"vault"}, StopPolicy: DockerStopPolicyStop}
	if !reflect.DeepEqual(spec, want) {
		t.Fatalf("normalized = %+v, want %+v", spec, want)
	}
	keep := DockerSpec{StopPolicy: " keep "}
	NormalizeDockerSpec(&keep)
	if keep.StopPolicy != DockerStopPolicyKeep {
		t.Fatalf("stop policy = %q", keep.StopPolicy)
	}
	NormalizeDockerSpec(nil)
}

func TestDeriveDockerRunState(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) *time.Time { v := now.Add(-d); return &v }
	running := func(name, health string) ContainerState {
		return ContainerState{ID: name + "-id", Name: name, State: "running", Health: health}
	}
	exited := func(name string, code int) ContainerState {
		return ContainerState{ID: name + "-id", Name: name, State: "exited", Health: "none", ExitCode: code}
	}
	cases := []struct {
		name       string
		containers []ContainerState
		ownStop    bool
		want       DockerRunState
	}{
		{"all running and healthy", []ContainerState{running("a", "healthy"), running("b", "healthy")}, false,
			DockerRunState{Status: RunRunning, Readiness: ReadinessReady}},
		{"one health starting", []ContainerState{running("a", "healthy"), running("b", "starting")}, false,
			DockerRunState{Status: RunRunning, Readiness: ReadinessWaiting}},
		{"one unhealthy", []ContainerState{running("a", "healthy"), {ID: "b", Name: "b", State: "running", Health: "unhealthy", HealthLog: "connection refused"}}, false,
			DockerRunState{Status: RunRunning, Readiness: ReadinessWaiting, Note: "unhealthy: b: connection refused"}},
		{"unhealthy without a log line", []ContainerState{{ID: "b", Name: "b", State: "running", Health: "unhealthy"}}, false,
			DockerRunState{Status: RunRunning, Readiness: ReadinessWaiting, Note: "unhealthy: b"}},
		{"running without a healthcheck is ready", []ContainerState{running("a", "none")}, false,
			DockerRunState{Status: RunRunning, Readiness: ReadinessReady}},
		{"created is still waiting", []ContainerState{{ID: "a", Name: "a", State: "created", Health: "none"}}, false,
			DockerRunState{Status: RunRunning, Readiness: ReadinessWaiting}},
		{"one of four exited", []ContainerState{running("redis-master", "none"), running("redis-slave1", "none"), exited("redis-slave2", 1), running("redis-sentinel", "none")}, false,
			DockerRunState{Status: RunRunning, Readiness: ReadinessWaiting, Note: "degraded: redis-slave2 exited (code 1)"}},
		{"two of four exited are both named", []ContainerState{running("redis-master", "none"), exited("redis-slave1", 0), exited("redis-slave2", 1), running("redis-sentinel", "none")}, false,
			DockerRunState{Status: RunRunning, Readiness: ReadinessWaiting, Note: "degraded: redis-slave1 exited (code 0), redis-slave2 exited (code 1)"}},
		{"all exited after our own stop", []ContainerState{exited("a", 0), exited("b", 0)}, true,
			DockerRunState{Status: RunStopped, Readiness: ReadinessUnknown, Closed: true}},
		{"all exited on their own with code 137", []ContainerState{exited("redis-master", 137), exited("redis-slave1", 1)}, false,
			DockerRunState{Status: RunFailed, Readiness: ReadinessUnknown, Closed: true, StopReason: "container redis-master exited (code 137)"}},
		{"restart policy within the grace window", []ContainerState{{ID: "a", Name: "a", State: "exited", Health: "none", ExitCode: 1, RestartCount: 2, RestartPolicy: "always", DiedAt: ago(10 * time.Second)}}, false,
			DockerRunState{Status: RunRunning, Readiness: ReadinessWaiting, Note: "restarting (2)"}},
		{"restart policy past the grace window", []ContainerState{{ID: "a", Name: "a", State: "exited", Health: "none", ExitCode: 1, RestartPolicy: "always", DiedAt: ago(31 * time.Second)}}, false,
			DockerRunState{Status: RunFailed, Readiness: ReadinessUnknown, Closed: true, StopReason: "container a exited (code 1)"}},
		{"on-failure does not restart a clean exit", []ContainerState{{ID: "a", Name: "a", State: "exited", Health: "none", ExitCode: 0, RestartPolicy: "on-failure", DiedAt: ago(2 * time.Second)}}, false,
			DockerRunState{Status: RunFailed, Readiness: ReadinessUnknown, Closed: true, StopReason: "container a stopped outside AgentShell"}},
		{"unless-stopped that Docker left exited fails at once", []ContainerState{{ID: "a", Name: "a", State: "exited", ExitCode: 3, RestartPolicy: "unless-stopped", DiedAt: ago(5 * time.Second)}}, false,
			DockerRunState{Status: RunFailed, Readiness: ReadinessUnknown, Closed: true, StopReason: "container a exited (code 3)"}},
		{"unless-stopped that Docker is restarting keeps waiting", []ContainerState{{ID: "a", Name: "a", State: "restarting", RestartCount: 2, RestartPolicy: "unless-stopped"}}, false,
			DockerRunState{Status: RunRunning, Readiness: ReadinessWaiting, Note: "restarting (2)"}},
		{"always keeps the grace even when exited", []ContainerState{{ID: "a", Name: "a", State: "exited", ExitCode: 0, RestartCount: 5, RestartPolicy: "always", DiedAt: ago(5 * time.Second)}}, false,
			DockerRunState{Status: RunRunning, Readiness: ReadinessWaiting, Note: "restarting (5)"}},
		{"on-failure with retries left is restarting", []ContainerState{{ID: "a", Name: "a", State: "exited", ExitCode: 1, RestartCount: 2, RestartMax: 3, RestartPolicy: "on-failure", DiedAt: ago(2 * time.Second)}}, false,
			DockerRunState{Status: RunRunning, Readiness: ReadinessWaiting, Note: "restarting (2)"}},
		{"on-failure with the retry limit reached fails at once", []ContainerState{{ID: "a", Name: "a", State: "exited", ExitCode: 1, RestartCount: 3, RestartMax: 3, RestartPolicy: "on-failure", DiedAt: ago(time.Second)}}, false,
			DockerRunState{Status: RunFailed, Readiness: ReadinessUnknown, Closed: true, StopReason: "container a exited (code 1)"}},
		{"on-failure without a retry limit never runs out", []ContainerState{{ID: "a", Name: "a", State: "exited", ExitCode: 1, RestartCount: 50, RestartMax: 0, RestartPolicy: "on-failure", DiedAt: ago(time.Second)}}, false,
			DockerRunState{Status: RunRunning, Readiness: ReadinessWaiting, Note: "restarting (50)"}},
		{"restart policy no fails at once", []ContainerState{{ID: "a", Name: "a", State: "exited", ExitCode: 1, RestartPolicy: "no", DiedAt: ago(time.Second)}}, false,
			DockerRunState{Status: RunFailed, Readiness: ReadinessUnknown, Closed: true, StopReason: "container a exited (code 1)"}},
		{"exhausted on-failure beside a healthy container only degrades", []ContainerState{running("web", "none"), {ID: "a", Name: "worker", State: "exited", ExitCode: 1, RestartCount: 3, RestartMax: 3, RestartPolicy: "on-failure", DiedAt: ago(time.Second)}}, false,
			DockerRunState{Status: RunRunning, Readiness: ReadinessWaiting, Note: "degraded: worker exited (code 1)"}},
		{"docker reports the container as restarting", []ContainerState{{ID: "a", Name: "a", State: "restarting", RestartCount: 4, RestartPolicy: "always"}}, false,
			DockerRunState{Status: RunRunning, Readiness: ReadinessWaiting, Note: "restarting (4)"}},
		{"our own stop ignores the restart policy", []ContainerState{{ID: "a", Name: "a", State: "exited", RestartPolicy: "always", DiedAt: ago(time.Second)}}, true,
			DockerRunState{Status: RunStopped, Readiness: ReadinessUnknown, Closed: true}},
		{"removed container", []ContainerState{{ID: "a", Name: "vault", State: "removed"}}, false,
			DockerRunState{Status: RunFailed, Readiness: ReadinessUnknown, Closed: true, StopReason: "container vault was removed outside AgentShell"}},
		{"removed container during our own stop is a plain stop", []ContainerState{{ID: "a", Name: "vault", State: "removed"}}, true,
			DockerRunState{Status: RunStopped, Readiness: ReadinessUnknown, Closed: true}},
		{"one removed while another runs", []ContainerState{running("a", "none"), {ID: "b", Name: "b", State: "removed"}}, false,
			DockerRunState{Status: RunRunning, Readiness: ReadinessWaiting, Note: "degraded: b was removed"}},
		{"no containers at all", nil, false,
			DockerRunState{Status: RunFailed, Readiness: ReadinessUnknown, Closed: true, StopReason: "no containers found"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := DeriveDockerRunState(tc.containers, tc.ownStop, now)
			if got != tc.want {
				t.Fatalf("state = %+v\nwant   %+v", got, tc.want)
			}
		})
	}
}

func TestParseDockerConversion(t *testing.T) {
	rabbit := `export PATH="$HOME/.orbstack/bin:$PATH"; docker compose up -d rabbitmq && { i=0; until [ "$(docker inspect -f '{{.State.Health.Status}}' hotel-rabbitmq)" = healthy ]; do i=$((i+1)); [ $i -gt 60 ] && exit 1; sleep 2; done; }`
	cases := []struct {
		name    string
		command string
		want    DockerSpec
		ok      bool
	}{
		{"vault with an export prefix", `export PATH="$HOME/.orbstack/bin:$PATH"; docker compose up -d vault`,
			DockerSpec{ComposeServices: []string{"vault"}, StopPolicy: DockerStopPolicyStop}, true},
		{"redis with four services", `export PATH="$HOME/.orbstack/bin:$PATH"; docker compose up -d redis-master redis-slave1 redis-slave2 redis-sentinel`,
			DockerSpec{ComposeServices: []string{"redis-master", "redis-slave1", "redis-slave2", "redis-sentinel"}, StopPolicy: DockerStopPolicyStop}, true},
		{"rabbitmq drops the readiness loop", rabbit,
			DockerSpec{ComposeServices: []string{"rabbitmq"}, StopPolicy: DockerStopPolicyStop}, true},
		{"plain containers with an inline PATH", `PATH="$HOME/.orbstack/bin:$PATH" docker start hotel-php nginx`,
			DockerSpec{Containers: []string{"hotel-php", "nginx"}, StopPolicy: DockerStopPolicyStop}, true},
		{"compose file flag", `docker compose -f other.yml up -d x`,
			DockerSpec{ComposeFiles: []string{"other.yml"}, ComposeServices: []string{"x"}, StopPolicy: DockerStopPolicyStop}, true},
		{"profile and long flags", `docker compose --file a.yml -f b.yml --profile dev up --detach svc`,
			DockerSpec{ComposeFiles: []string{"a.yml", "b.yml"}, ComposeProfiles: []string{"dev"}, ComposeServices: []string{"svc"}, StopPolicy: DockerStopPolicyStop}, true},
		{"quoted file with a space", `docker compose -f "my compose.yml" up -d x`,
			DockerSpec{ComposeFiles: []string{"my compose.yml"}, ComposeServices: []string{"x"}, StopPolicy: DockerStopPolicyStop}, true},
		{"multi-line composer script", "set -e\ncomposer install\nphp artisan migrate", DockerSpec{}, false},
		{"another command after the docker call", `docker compose up -d vault && curl localhost`, DockerSpec{}, false},
		{"a command before the docker call", `make build; docker compose up -d vault`, DockerSpec{}, false},
		{"up without detach", `docker compose up vault`, DockerSpec{}, false},
		{"up with no services", `docker compose up -d`, DockerSpec{}, false},
		{"an unknown flag", `docker compose up -d --build vault`, DockerSpec{}, false},
		{"docker run is not a launcher we can convert", `docker run -d redis`, DockerSpec{}, false},
		{"no docker at all", `go run ./cmd/api`, DockerSpec{}, false},
		{"an invalid container name", `docker start 'bad name'`, DockerSpec{}, false},
		{"empty", `   `, DockerSpec{}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ParseDockerConversion(CommandDefinition{Command: tc.command})
			if ok != tc.ok {
				t.Fatalf("ok = %v, want %v (spec %+v)", ok, tc.ok, got)
			}
			if ok && !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("spec = %+v\nwant   %+v", got, tc.want)
			}
		})
	}
}

func TestDockerSpecMemberKeys(t *testing.T) {
	compose := DockerSpec{ComposeProject: "hotel", ComposeServices: []string{"redis-master", "vault"}}
	if got := compose.MemberKeys(); !reflect.DeepEqual(got, []string{"service:hotel/redis-master", "service:hotel/vault"}) {
		t.Fatalf("compose keys = %v", got)
	}
	plain := DockerSpec{Containers: []string{"hotel-php", "nginx"}}
	if got := plain.MemberKeys(); !reflect.DeepEqual(got, []string{"container:hotel-php", "container:nginx"}) {
		t.Fatalf("plain keys = %v", got)
	}
	if got := (DockerSpec{}).MemberKeys(); len(got) != 0 {
		t.Fatalf("empty spec keys = %v", got)
	}
}
