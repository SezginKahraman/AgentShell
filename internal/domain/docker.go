package domain

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

const (
	DriverDocker         = "docker"
	DockerStopPolicyStop = "stop"
	DockerStopPolicyKeep = "keep"
	// DockerRestartGrace restart politikası olan bir container'ın die sonrası yeniden başlamasını
	// bekleyeceğimiz süredir; geçerse Run başarısız kapanır.
	DockerRestartGrace = 30 * time.Second
	// MaxDockerMembers compose_services ya da containers listesindeki en çok girdi sayısıdır.
	MaxDockerMembers = 32
)

var dockerNamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)

// DockerSpec docker sürücüsünün hangi container'ları yönettiğini tanımlar. compose_services
// doluysa container'ları compose yaratır; containers doluysa compose'un yönetmediği hazır
// container'lar adıyla yönetilir. İkisinden tam biri dolu olmalıdır.
type DockerSpec struct {
	ComposeFiles    []string `json:"compose_files,omitempty"`
	ComposeProfiles []string `json:"compose_profiles,omitempty"`
	ComposeProject  string   `json:"compose_project,omitempty"`
	ComposeServices []string `json:"compose_services,omitempty"`
	Containers      []string `json:"containers,omitempty"`
	StopPolicy      string   `json:"stop_policy,omitempty"`
}

// ContainerState Docker'ın bildirdiği tek bir container'ın anlık durumudur.
// State: created|running|restarting|paused|exited|dead|removed. Health: healthy|starting|unhealthy|none.
type ContainerState struct {
	ID            string     `json:"id"`
	Name          string     `json:"name"`
	Service       string     `json:"service,omitempty"`
	State         string     `json:"state"`
	Health        string     `json:"health,omitempty"`
	ExitCode      int        `json:"exit_code"`
	RestartCount  int        `json:"restart_count"`
	RestartPolicy string     `json:"restart_policy,omitempty"`
	HealthLog     string     `json:"health_log,omitempty"`
	Ports         []int      `json:"ports,omitempty"`
	DiedAt        *time.Time `json:"died_at,omitempty"`
}

func trimNonEmpty(values []string) []string {
	var out []string
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			out = append(out, value)
		}
	}
	return out
}

// NormalizeDockerSpec girdileri kırpar, boşları atar ve boş stop_policy'yi "stop" yapar.
func NormalizeDockerSpec(spec *DockerSpec) {
	if spec == nil {
		return
	}
	spec.ComposeFiles = trimNonEmpty(spec.ComposeFiles)
	spec.ComposeProfiles = trimNonEmpty(spec.ComposeProfiles)
	spec.ComposeServices = trimNonEmpty(spec.ComposeServices)
	spec.Containers = trimNonEmpty(spec.Containers)
	spec.ComposeProject = strings.TrimSpace(spec.ComposeProject)
	spec.StopPolicy = strings.ToLower(strings.TrimSpace(spec.StopPolicy))
	if spec.StopPolicy == "" {
		spec.StopPolicy = DockerStopPolicyStop
	}
}

// ValidateDockerCommand docker sürücülü bir launcher'ın tanımını doğrular; sürücü docker değilse dokunmaz.
func ValidateDockerCommand(c CommandDefinition) error {
	if c.Driver != DriverDocker {
		return nil
	}
	if c.Docker == nil {
		return errors.New("docker block is required for the docker driver")
	}
	if strings.TrimSpace(c.StopCommand) != "" || strings.TrimSpace(c.RestartCommand) != "" {
		return errors.New("stop_command and restart_command are not used by the docker driver")
	}
	spec := c.Docker
	if (len(spec.ComposeServices) > 0) == (len(spec.Containers) > 0) {
		return errors.New("set exactly one of compose_services or containers")
	}
	for _, list := range []struct {
		field string
		names []string
	}{{"compose_services", spec.ComposeServices}, {"containers", spec.Containers}} {
		if len(list.names) > MaxDockerMembers {
			return fmt.Errorf("%s allows at most %d entries", list.field, MaxDockerMembers)
		}
		for _, name := range list.names {
			if !dockerNamePattern.MatchString(name) {
				return fmt.Errorf("invalid name %q", name)
			}
		}
	}
	if policy := spec.StopPolicy; policy != "" && policy != DockerStopPolicyStop && policy != DockerStopPolicyKeep {
		return errors.New("stop_policy must be stop or keep")
	}
	return nil
}

// MemberKeys üyeleri çakışma denetimi için anahtarlar: "service:<project>/<name>" ya da "container:<name>".
func (s DockerSpec) MemberKeys() []string {
	keys := make([]string, 0, len(s.ComposeServices)+len(s.Containers))
	for _, service := range s.ComposeServices {
		keys = append(keys, "service:"+s.ComposeProject+"/"+service)
	}
	for _, name := range s.Containers {
		keys = append(keys, "container:"+name)
	}
	return keys
}
