package domain

import (
	"reflect"
	"strings"
	"testing"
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
