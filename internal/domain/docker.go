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
	// CleanEnv compose çağrısının ana makine ortamını miras almamasını sağlar (pazar yeri örnekleri: parametreler yalnız örneğin .env dosyasından gelir).
	CleanEnv bool `json:"clean_env,omitempty"`
}

// ContainerState Docker'ın bildirdiği tek bir container'ın anlık durumudur.
// State: created|running|restarting|paused|exited|dead|removed. Health: healthy|starting|unhealthy|none.
type ContainerState struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Service       string `json:"service,omitempty"`
	State         string `json:"state"`
	Health        string `json:"health,omitempty"`
	ExitCode      int    `json:"exit_code"`
	RestartCount  int    `json:"restart_count"`
	RestartPolicy string `json:"restart_policy,omitempty"`
	// RestartMax on-failure:N politikasındaki N'dir (MaximumRetryCount); 0 sınırsız demektir.
	RestartMax int        `json:"restart_max,omitempty"`
	HealthLog  string     `json:"health_log,omitempty"`
	Ports      []int      `json:"ports,omitempty"`
	DiedAt     *time.Time `json:"died_at,omitempty"`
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

// DockerRunState container durumlarından türetilen Run durumudur. Closed true ise Run kapanır:
// Status stopped ya da failed olur ve StopReason nedeni taşır.
type DockerRunState struct {
	Status     RunStatus
	Readiness  Readiness
	Note       string
	StopReason string
	Closed     bool
}

// containerRestarting container'ın Docker'ın yeniden başlatma politikası nedeniyle toparlanıyor sayılıp
// sayılmayacağını söyler: Docker "restarting" diyorsa, ya da politikası olan bir container yakın zamanda
// (DockerRestartGrace içinde) öldüyse. Docker'ın yeniden başlatmayacağı durumlar toparlanma sayılmaz:
// on-failure temiz (0) çıkışta ya da deneme sınırı (RestartMax) dolunca, unless-stopped ise exited kaldığında
// (yeniden başlatacak container "restarting" görünür; exited elle durdurma demektir). always için süre tanınır:
// Docker daemon'ı yeniden başlayınca onu yine başlatır.
func containerRestarting(c ContainerState, now time.Time) bool {
	if c.State == "restarting" {
		return true
	}
	if c.State != "exited" && c.State != "dead" {
		return false
	}
	switch c.RestartPolicy {
	case "always":
	case "on-failure":
		if c.ExitCode == 0 || (c.RestartMax > 0 && c.RestartCount >= c.RestartMax) {
			return false
		}
	default:
		return false
	}
	return c.DiedAt != nil && now.Sub(*c.DiedAt) < DockerRestartGrace
}

// DeriveDockerRunState Docker'ın bildirdiği container durumlarından Run durumunu çıkarır (spec'teki durum tabloları).
// ownStop AgentShell'in kendi durdurması sürüyorsa true'dur: bu durumda ölen container'lar dış durdurma sayılmaz.
func DeriveDockerRunState(containers []ContainerState, ownStop bool, now time.Time) DockerRunState {
	if len(containers) == 0 {
		return DockerRunState{Status: RunFailed, Readiness: ReadinessUnknown, Closed: true, StopReason: "no containers found"}
	}
	alive, ready := 0, true
	var degraded, restarting, unhealthy []string
	restartCount := 0
	firstRemoved, firstDown := "", ""
	for _, c := range containers {
		switch {
		case c.State == "removed":
			if firstRemoved == "" {
				firstRemoved = c.Name
			}
			degraded = append(degraded, c.Name+" was removed")
		case ownStop && (c.State == "exited" || c.State == "dead"):
			// Kendi durdurmamız: ölen container normal kapanıştır.
		case containerRestarting(c, now):
			alive++
			ready = false
			restartCount = c.RestartCount
			restarting = append(restarting, c.Name)
		case c.State == "exited" || c.State == "dead":
			if firstDown == "" {
				// Temiz (0) çıkış AgentShell dışından verilen bir durdurma sayılır.
				if c.ExitCode == 0 {
					firstDown = "container " + c.Name + " stopped outside AgentShell"
				} else {
					firstDown = fmt.Sprintf("container %s exited (code %d)", c.Name, c.ExitCode)
				}
			}
			degraded = append(degraded, fmt.Sprintf("%s exited (code %d)", c.Name, c.ExitCode))
		default:
			alive++
			if c.State != "running" {
				ready = false
			}
			switch c.Health {
			case "starting":
				ready = false
			case "unhealthy":
				ready = false
				if c.HealthLog != "" {
					unhealthy = append(unhealthy, c.Name+": "+c.HealthLog)
				} else {
					unhealthy = append(unhealthy, c.Name)
				}
			}
		}
	}
	if alive == 0 {
		switch {
		case ownStop:
			return DockerRunState{Status: RunStopped, Readiness: ReadinessUnknown, Closed: true}
		case firstRemoved != "":
			return DockerRunState{Status: RunFailed, Readiness: ReadinessUnknown, Closed: true, StopReason: "container " + firstRemoved + " was removed outside AgentShell"}
		default:
			return DockerRunState{Status: RunFailed, Readiness: ReadinessUnknown, Closed: true, StopReason: firstDown}
		}
	}
	var notes []string
	if len(degraded) > 0 {
		ready = false
		notes = append(notes, "degraded: "+strings.Join(degraded, ", "))
	}
	if len(restarting) > 0 {
		notes = append(notes, fmt.Sprintf("restarting (%d)", restartCount))
	}
	if len(unhealthy) > 0 {
		notes = append(notes, "unhealthy: "+strings.Join(unhealthy, ", "))
	}
	state := DockerRunState{Status: RunRunning, Readiness: ReadinessWaiting, Note: strings.Join(notes, "; ")}
	if ready {
		state.Readiness = ReadinessReady
	}
	return state
}

var shellAssignment = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

// splitShellSegments tek satırlık bir kabuk komutunu üst düzeydeki ";" ve "&&" ayraçlarından böler. Tırnak içi
// ve süslü parantez grubu ("{ ...; }") içindeki ayraçlar bölmez.
func splitShellSegments(command string) ([]string, bool) {
	var segments []string
	var current strings.Builder
	inSingle, inDouble, depth := false, false, 0
	runes := []rune(command)
	atWordStart := func(i int) bool {
		return i == 0 || strings.ContainsRune(" \t;&", runes[i-1])
	}
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case r == '\\' && !inSingle && i+1 < len(runes):
			current.WriteRune(r)
			i++
			current.WriteRune(runes[i])
			continue
		case r == '\'' && !inDouble:
			inSingle = !inSingle
		case r == '"' && !inSingle:
			inDouble = !inDouble
		case !inSingle && !inDouble && r == '{' && atWordStart(i) && i+1 < len(runes) && (runes[i+1] == ' ' || runes[i+1] == '\t'):
			depth++
		case !inSingle && !inDouble && r == '}' && depth > 0 && atWordStart(i) && (i+1 == len(runes) || strings.ContainsRune(" \t;&", runes[i+1])):
			depth--
		case !inSingle && !inDouble && depth == 0 && r == ';':
			segments = append(segments, current.String())
			current.Reset()
			continue
		case !inSingle && !inDouble && depth == 0 && r == '&' && i+1 < len(runes) && runes[i+1] == '&':
			segments = append(segments, current.String())
			current.Reset()
			i++
			continue
		}
		current.WriteRune(r)
	}
	if inSingle || inDouble || depth != 0 {
		return nil, false
	}
	return append(segments, current.String()), true
}

// shellWords bir komut parçasını tırnakları çözerek sözcüklere ayırır; dengesiz tırnakta ok=false döner.
func shellWords(segment string) ([]string, bool) {
	var words []string
	var current strings.Builder
	inWord, inSingle, inDouble := false, false, false
	runes := []rune(segment)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case inSingle:
			if r == '\'' {
				inSingle = false
			} else {
				current.WriteRune(r)
			}
		case inDouble:
			if r == '"' {
				inDouble = false
			} else if r == '\\' && i+1 < len(runes) && (runes[i+1] == '"' || runes[i+1] == '\\') {
				i++
				current.WriteRune(runes[i])
			} else {
				current.WriteRune(r)
			}
		case r == '\'':
			inSingle, inWord = true, true
		case r == '"':
			inDouble, inWord = true, true
		case r == ' ' || r == '\t':
			if inWord {
				words = append(words, current.String())
				current.Reset()
				inWord = false
			}
		default:
			current.WriteRune(r)
			inWord = true
		}
	}
	if inSingle || inDouble {
		return nil, false
	}
	if inWord {
		words = append(words, current.String())
	}
	return words, true
}

// ParseDockerConversion eski tarz (external) bir launcher'ın komutu tanınan bir "docker compose up -d <servisler>"
// ya da "docker start <container'lar>" ise karşılık gelen DockerSpec'i döner. Başında PATH ayarı ("export PATH=...;"
// ya da "PATH=... docker ..."), sonunda "&& { ... }" hazır-olma döngüsü olabilir; döngü atılır çünkü sürücü sağlığı
// kendisi okur. Çok satırlı betikler, başka komutlar içeren zincirler ve tanınmayan bayraklar dönüştürülemez.
func ParseDockerConversion(c CommandDefinition) (DockerSpec, bool) {
	command := strings.TrimSpace(c.Command)
	if command == "" || strings.ContainsAny(command, "\n\r") {
		return DockerSpec{}, false
	}
	segments, ok := splitShellSegments(command)
	if !ok {
		return DockerSpec{}, false
	}
	var dockerArgs []string
	for _, segment := range segments {
		segment = strings.TrimSpace(segment)
		if segment == "" {
			continue
		}
		if strings.HasPrefix(segment, "{") {
			// Hazır-olma döngüsü yalnız docker çağrısından sonra gelebilir.
			if dockerArgs == nil {
				return DockerSpec{}, false
			}
			continue
		}
		words, ok := shellWords(segment)
		if !ok || len(words) == 0 {
			return DockerSpec{}, false
		}
		if dockerArgs != nil {
			return DockerSpec{}, false
		}
		if words[0] == "export" {
			for _, word := range words[1:] {
				if !shellAssignment.MatchString(word) {
					return DockerSpec{}, false
				}
			}
			continue
		}
		for len(words) > 0 && shellAssignment.MatchString(words[0]) {
			words = words[1:]
		}
		if len(words) < 2 || words[0] != "docker" {
			return DockerSpec{}, false
		}
		dockerArgs = words[1:]
	}
	if dockerArgs == nil {
		return DockerSpec{}, false
	}
	return parseDockerArgs(dockerArgs)
}

func parseDockerArgs(args []string) (DockerSpec, bool) {
	spec := DockerSpec{StopPolicy: DockerStopPolicyStop}
	validNames := func(names []string) bool {
		if len(names) == 0 {
			return false
		}
		for _, name := range names {
			if !dockerNamePattern.MatchString(name) {
				return false
			}
		}
		return true
	}
	switch args[0] {
	case "start":
		spec.Containers = args[1:]
		return spec, validNames(spec.Containers)
	case "compose":
		i := 1
		for i < len(args) && args[i] != "up" {
			arg := args[i]
			value := ""
			switch {
			case arg == "-f" || arg == "--file" || arg == "--profile":
				if i+1 >= len(args) {
					return DockerSpec{}, false
				}
				value = args[i+1]
				i += 2
			case strings.HasPrefix(arg, "--file=") || strings.HasPrefix(arg, "--profile="):
				value = arg[strings.IndexByte(arg, '=')+1:]
				arg = arg[:strings.IndexByte(arg, '=')]
				i++
			default:
				return DockerSpec{}, false
			}
			if value == "" {
				return DockerSpec{}, false
			}
			if arg == "--profile" {
				spec.ComposeProfiles = append(spec.ComposeProfiles, value)
			} else {
				spec.ComposeFiles = append(spec.ComposeFiles, value)
			}
		}
		if i >= len(args) {
			return DockerSpec{}, false
		}
		detached := false
		for _, arg := range args[i+1:] {
			switch {
			case arg == "-d" || arg == "--detach":
				detached = true
			case arg == "--no-deps":
			case strings.HasPrefix(arg, "-"):
				return DockerSpec{}, false
			default:
				spec.ComposeServices = append(spec.ComposeServices, arg)
			}
		}
		return spec, detached && validNames(spec.ComposeServices)
	default:
		return DockerSpec{}, false
	}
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
