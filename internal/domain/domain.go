package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type RunStatus string

const (
	RunStarting  RunStatus = "starting"
	RunRunning   RunStatus = "running"
	RunStopping  RunStatus = "stopping"
	RunCompleted RunStatus = "completed"
	RunFailed    RunStatus = "failed"
	RunStopped   RunStatus = "stopped"
	RunKilled    RunStatus = "killed"
	RunUnknown   RunStatus = "unknown"
)

type Readiness string

const (
	ReadinessUnknown Readiness = "unknown"
	ReadinessWaiting Readiness = "waiting"
	ReadinessReady   Readiness = "ready"
)

type ExpectedPort struct {
	Port     int    `json:"port"`
	Name     string `json:"name,omitempty"`
	Protocol string `json:"protocol,omitempty"`
	Service  string `json:"service,omitempty"`
}

type Process struct {
	PID         int     `json:"pid"`
	PPID        int     `json:"ppid,omitempty"`
	PGID        int     `json:"pgid,omitempty"`
	Command     string  `json:"command,omitempty"`
	CPUPercent  float64 `json:"cpu_percent,omitempty"`
	MemoryBytes int64   `json:"memory_bytes,omitempty"`
}

type Listener struct {
	Port        int    `json:"port"`
	Address     string `json:"address,omitempty"`
	Transport   string `json:"transport,omitempty"`
	PID         int    `json:"pid"`
	Name        string `json:"name,omitempty"`
	Protocol    string `json:"protocol,omitempty"`
	RunID       string `json:"run_id,omitempty"`
	RunLabel    string `json:"run_label,omitempty"`
	Status      string `json:"status,omitempty"`
	Attribution string `json:"attribution,omitempty"`
	Confidence  string `json:"confidence,omitempty"`
}

// PortVerification records observable evidence for an expected port without
// claiming process ownership. Managed listeners are attributed through their
// process group; external listeners are inferred from a closed -> listening
// transition around a lifecycle action.
type PortVerification struct {
	Port       int       `json:"port"`
	Name       string    `json:"name,omitempty"`
	Protocol   string    `json:"protocol,omitempty"`
	Service    string    `json:"service,omitempty"`
	Before     string    `json:"before"`
	After      string    `json:"after,omitempty"`
	Current    string    `json:"current,omitempty"`
	Status     string    `json:"status"`
	Confidence string    `json:"confidence,omitempty"`
	CheckedAt  time.Time `json:"checked_at"`
}

// ExternalObservation describes what AgentShell can currently infer about a
// detached resource without claiming process ownership. State is one of
// running, stopped, checking, or unknown. Confidence explains whether the
// state came from current port evidence or only a completed lifecycle action.
type ExternalObservation struct {
	State      string
	Confidence string
}

type Run struct {
	ID                  string             `json:"id"`
	Label               string             `json:"label"`
	Command             string             `json:"command"`
	Cwd                 string             `json:"cwd"`
	Shell               string             `json:"shell"`
	Kind                string             `json:"kind"`
	Source              string             `json:"source"`
	Status              RunStatus          `json:"status"`
	Readiness           Readiness          `json:"readiness"`
	RootPID             int                `json:"root_pid,omitempty"`
	ProcessGroupID      int                `json:"process_group_id,omitempty"`
	ProcessStartToken   string             `json:"process_start_token,omitempty"`
	ExitCode            *int               `json:"exit_code,omitempty"`
	StopReason          string             `json:"stop_reason,omitempty"`
	CreatedAt           time.Time          `json:"created_at"`
	StartedAt           *time.Time         `json:"started_at,omitempty"`
	EndedAt             *time.Time         `json:"ended_at,omitempty"`
	ExpectedPorts       []ExpectedPort     `json:"expected_ports,omitempty"`
	PortVerifications   []PortVerification `json:"port_verifications,omitempty"`
	Processes           []Process          `json:"processes,omitempty"`
	Listeners           []Listener         `json:"listeners,omitempty"`
	CPUPercent          float64            `json:"cpu_percent"`
	MemoryBytes         int64              `json:"memory_bytes"`
	StdoutPath          string             `json:"-"`
	StderrPath          string             `json:"-"`
	CombinedPath        string             `json:"-"`
	Env                 map[string]string  `json:"-"`
	CommandDefinitionID string             `json:"command_definition_id,omitempty"`
	StackRunID          string             `json:"stack_run_id,omitempty"`
	RestartOfRunID      string             `json:"restart_of_run_id,omitempty"`
	ProjectID           string             `json:"project_id,omitempty"`
	LifecycleAction     string             `json:"lifecycle_action,omitempty"`
	CheckDefinitionID   string             `json:"check_definition_id,omitempty"`
	CheckOwnerType      string             `json:"check_owner_type,omitempty"`
	CheckOwnerID        string             `json:"check_owner_id,omitempty"`
	Containers          []ContainerState   `json:"containers,omitempty"`
	DockerNote          string             `json:"docker_note,omitempty"`
	// Argv bu Run kabuksuz (doğrudan exec) başlatıldıysa argüman listesidir; kalıcıdır. Command yalnız gösterim dizgesidir (kabuk-tırnaklı): yeniden başlatma Argv'yi kullanır, Argv ile başlamış bir Run asla
	// Command'ın kabuğa verilmesiyle yeniden çalıştırılmaz.
	Argv           []string `json:"-"`
	AgentSessionID string   `json:"agent_session_id,omitempty"`
	// Test bu Run'ın bir deneme kurulumundan (package_test) doğduğunu söyler: oluşturulurken işaretlenir, kalıcıdır (deneme örneği silinse de) ve Run/geçmiş listelerinden varsayılan olarak süzülür.
	Test bool `json:"test,omitempty"`
	// Worktree doluysa Run bir worktree çalışmasıdır: ana Run sorguları ve launcher durumu onu görmez.
	Worktree *WorktreeRun `json:"worktree,omitempty"`
}

func (r Run) Active() bool {
	return r.Status == RunStarting || r.Status == RunRunning || r.Status == RunStopping
}

// ObserveExternalRun converts lifecycle action and expected-port evidence into
// a user-facing current state. Pre-existing listeners prove availability but
// are never attributed to the launcher.
func ObserveExternalRun(run Run) ExternalObservation {
	if run.Active() {
		return ExternalObservation{State: "checking", Confidence: "action"}
	}
	if run.LifecycleAction != "start" && run.LifecycleAction != "restart" && run.LifecycleAction != "stop" {
		return ExternalObservation{State: "unknown", Confidence: "unknown"}
	}
	listening, closed, pending := 0, 0, 0
	for _, verification := range run.PortVerifications {
		switch verification.Current {
		case "listening":
			listening++
			continue
		case "closed":
			closed++
			continue
		}
		switch verification.Status {
		case "verified", "preexisting", "still_listening":
			listening++
		case "stopped", "unavailable":
			closed++
		case "pending":
			pending++
		}
	}
	if pending > 0 {
		return ExternalObservation{State: "checking", Confidence: "observed"}
	}
	if run.LifecycleAction == "stop" {
		if listening > 0 {
			return ExternalObservation{State: "running", Confidence: "observed"}
		}
		if run.Status == RunCompleted && (len(run.PortVerifications) == 0 || closed == len(run.PortVerifications)) {
			confidence := "high"
			if len(run.PortVerifications) == 0 {
				confidence = "action"
			}
			return ExternalObservation{State: "stopped", Confidence: confidence}
		}
		return ExternalObservation{State: "unknown", Confidence: "unknown"}
	}
	if len(run.PortVerifications) == 0 {
		return ExternalObservation{State: "unknown", Confidence: "action"}
	}
	if listening == len(run.PortVerifications) {
		confidence := "high"
		for _, verification := range run.PortVerifications {
			if verification.Status != "verified" {
				confidence = "observed"
				break
			}
		}
		return ExternalObservation{State: "running", Confidence: confidence}
	}
	if closed == len(run.PortVerifications) {
		return ExternalObservation{State: "stopped", Confidence: "high"}
	}
	return ExternalObservation{State: "unknown", Confidence: "observed"}
}

type Project struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	RootPath  string     `json:"root_path"`
	Kind      string     `json:"kind,omitempty"`
	ArchiveAt *time.Time `json:"archive_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

type Collection struct {
	ID        string    `json:"id"`
	ProjectID string    `json:"project_id,omitempty"`
	Name      string    `json:"name"`
	ParentID  string    `json:"parent_id,omitempty"`
	SortOrder int       `json:"sort_order"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// CommandParameter describes a value that must be supplied when a saved
// launcher starts. Definitions are durable catalog metadata; parameter values
// are deliberately transient and must never be persisted on a Command or Run.
type CommandParameter struct {
	Key           string   `json:"key"`
	Label         string   `json:"label"`
	Description   string   `json:"description,omitempty"`
	Type          string   `json:"type"`
	Required      bool     `json:"required,omitempty"`
	Default       string   `json:"default,omitempty"`
	Placeholder   string   `json:"placeholder,omitempty"`
	Options       []string `json:"options,omitempty"`
	Binding       string   `json:"binding"`
	EnvVar        string   `json:"env_var,omitempty"`
	AppendNewline bool     `json:"append_newline,omitempty"`
}

type CommandDefinition struct {
	ID                string             `json:"id"`
	ProjectID         string             `json:"project_id,omitempty"`
	VisibleIn         []string           `json:"visible_in,omitempty"`
	CollectionID      string             `json:"collection_id,omitempty"`
	Name              string             `json:"name"`
	Description       string             `json:"description,omitempty"`
	Command           string             `json:"command"`
	Cwd               string             `json:"cwd"`
	Shell             string             `json:"shell,omitempty"`
	Kind              string             `json:"kind"`
	ConcurrencyPolicy string             `json:"concurrency_policy"`
	Env               map[string]string  `json:"env,omitempty"`
	ExpectedPorts     []ExpectedPort     `json:"expected_ports,omitempty"`
	Tags              []string           `json:"tags,omitempty"`
	Favorite          bool               `json:"favorite"`
	CreatedBy         string             `json:"created_by,omitempty"`
	CreatedFromRunID  string             `json:"created_from_run_id,omitempty"`
	DiscoverySource   string             `json:"discovery_source,omitempty"`
	Fingerprint       string             `json:"fingerprint,omitempty"`
	StableKey         string             `json:"stable_key,omitempty"`
	LifecycleMode     string             `json:"lifecycle_mode,omitempty"`
	StopCommand       string             `json:"stop_command,omitempty"`
	RestartCommand    string             `json:"restart_command,omitempty"`
	Parameters        []CommandParameter `json:"parameters,omitempty"`
	Driver            string             `json:"driver,omitempty"`
	Docker            *DockerSpec        `json:"docker,omitempty"`
	// PackageEnv pazar yeri örneklerinin kimlikleridir: başlatılırken örneklerin bağlantı çıktıları (gizliler dahil) sürecin ortamına verilir. Değerler hiçbir yerde saklanmaz ve ajana dönmez.
	PackageEnv []string `json:"package_env,omitempty"`
	// Worktree launcher'ın başka bir worktree'den ikinci kopya olarak başlatılabilmesi için ayarıdır; yoksa worktree başlatma reddedilir.
	Worktree  *WorktreeSpec `json:"worktree,omitempty"`
	CreatedAt time.Time     `json:"created_at"`
	UpdatedAt time.Time     `json:"updated_at"`
}

type StackMember struct {
	CommandID     string            `json:"command_id"`
	Position      int               `json:"position"`
	DependsOn     []string          `json:"depends_on,omitempty"`
	WaitFor       string            `json:"wait_for,omitempty"`
	WaitTimeoutMS int               `json:"wait_timeout_ms,omitempty"`
	Environment   string            `json:"environment,omitempty"`
	Env           map[string]string `json:"env,omitempty"`
}

// StackPrerequisite is a start-time dependency on another stack, including
// stacks owned by a different project.
type StackPrerequisite struct {
	StackID       string `json:"stack_id"`
	WaitTimeoutMS int    `json:"wait_timeout_ms,omitempty"`
}

const DefaultStackPrerequisiteTimeoutMS = 90000

type Stack struct {
	ID                  string                       `json:"id"`
	ProjectID           string                       `json:"project_id,omitempty"`
	VisibleIn           []string                     `json:"visible_in,omitempty"`
	CollectionID        string                       `json:"collection_id,omitempty"`
	StableKey           string                       `json:"stable_key,omitempty"`
	Name                string                       `json:"name"`
	Description         string                       `json:"description,omitempty"`
	StartStrategy       string                       `json:"start_strategy"`
	FailurePolicy       string                       `json:"failure_policy"`
	Favorite            bool                         `json:"favorite"`
	Members             []StackMember                `json:"members"`
	DependsOnStacks     []StackPrerequisite          `json:"depends_on_stacks,omitempty"`
	Environment         string                       `json:"environment,omitempty"`
	Env                 map[string]map[string]string `json:"env,omitempty"`
	ResolvedEnvironment string                       `json:"resolved_environment,omitempty"`
	CreatedAt           time.Time                    `json:"created_at"`
	UpdatedAt           time.Time                    `json:"updated_at"`
}

// PrerequisiteMemberReady is the v1 gate for a prerequisite stack member.
// started unverified (external unknown + canStop) counts as up enough.
func PrerequisiteMemberReady(lifecycleMode, observedState string, canStop bool) bool {
	if lifecycleMode != "external" {
		return canStop
	}
	if observedState == "running" || observedState == "checking" {
		return true
	}
	return observedState == "unknown" && canStop
}

func NormalizeStackPrerequisites(edges []StackPrerequisite) []StackPrerequisite {
	out := make([]StackPrerequisite, 0, len(edges))
	for _, edge := range edges {
		id := strings.TrimSpace(edge.StackID)
		if id == "" {
			continue
		}
		if edge.WaitTimeoutMS == 0 {
			edge.WaitTimeoutMS = DefaultStackPrerequisiteTimeoutMS
		}
		edge.StackID = id
		out = append(out, edge)
	}
	return out
}

// StackPrerequisiteCycle reports a stack id that participates in a cycle, or empty.
// graph maps existing stacks to their prerequisite ids. edges are the candidate
// prerequisites of start.
func StackPrerequisiteCycle(start string, edges []StackPrerequisite, graph map[string][]string) string {
	deps := make(map[string][]string, len(graph)+1)
	for id, next := range graph {
		deps[id] = append([]string(nil), next...)
	}
	ids := make([]string, 0, len(edges))
	for _, edge := range edges {
		ids = append(ids, edge.StackID)
	}
	deps[start] = ids
	visiting, visited := map[string]bool{}, map[string]bool{}
	var visit func(string) string
	visit = func(id string) string {
		if visiting[id] {
			return id
		}
		if visited[id] {
			return ""
		}
		visiting[id] = true
		for _, next := range deps[id] {
			if found := visit(next); found != "" {
				return found
			}
		}
		delete(visiting, id)
		visited[id] = true
		return ""
	}
	return visit(start)
}

// HTTPFolder groups HTTP collections in the dashboard. It does not own requests.
// ParentID nests this folder inside another HTTP folder.
type HTTPFolder struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	ProjectID string    `json:"project_id,omitempty"`
	ParentID  string    `json:"parent_id,omitempty"`
	SortOrder int       `json:"sort_order"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// HTTPCollection is a Postman-like group of independent HTTP requests.
// It is not a catalog Collection (launcher folder) and not a CheckDefinition.
type HTTPCollection struct {
	ID          string        `json:"id"`
	Name        string        `json:"name"`
	Description string        `json:"description,omitempty"`
	ProjectID   string        `json:"project_id,omitempty"`
	StackID     string        `json:"stack_id,omitempty"`
	Environment string        `json:"environment,omitempty"`
	FolderID    string        `json:"folder_id,omitempty"`
	SortOrder   int           `json:"sort_order"`
	Requests    []HTTPRequest `json:"requests,omitempty"`
	CreatedAt   time.Time     `json:"created_at"`
	UpdatedAt   time.Time     `json:"updated_at"`
}

// HTTPRequest is one saved API call inside an HTTPCollection.
type HTTPRequest struct {
	ID            string             `json:"id"`
	CollectionID  string             `json:"collection_id"`
	Name          string             `json:"name"`
	Method        string             `json:"method"`
	URL           string             `json:"url"`
	Headers       map[string]string  `json:"headers,omitempty"`
	Body          string             `json:"body,omitempty"`
	BodyTemplates []HTTPBodyTemplate `json:"body_templates,omitempty"`
	ActiveBodyID  string             `json:"active_body_id,omitempty"`
	PreScript     string             `json:"pre_script,omitempty"`
	PostScript    string             `json:"post_script,omitempty"`
	TimeoutMS     int                `json:"timeout_ms,omitempty"`
	SortOrder     int                `json:"sort_order"`
	// PackageEnv pazar yeri örneklerinin kimlikleridir: gönderimde örneklerin bağlantı çıktıları {{ÇIKTI_ADI}} değişkenleri olur (yalnız o gönderim için, geçici). Değer hiçbir kayıtta tutulmaz.
	PackageEnv []string    `json:"package_env,omitempty"`
	LastResult *HTTPResult `json:"last_result,omitempty"`
	CreatedAt  time.Time   `json:"created_at"`
	UpdatedAt  time.Time   `json:"updated_at"`
}

// HTTPBodyTemplate is a named saved body for one HTTPRequest. Send and curl use Body.
type HTTPBodyTemplate struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Body string `json:"body"`
}

// HTTPResult is the last send of an HTTPRequest. It is not a process Run.
type HTTPResult struct {
	Status      int               `json:"status,omitempty"`
	URL         string            `json:"url,omitempty"`
	Method      string            `json:"method,omitempty"`
	Headers     map[string]string `json:"headers,omitempty"`
	Body        string            `json:"body,omitempty"`
	Truncated   bool              `json:"truncated,omitempty"`
	DurationMS  int               `json:"duration_ms,omitempty"`
	Error       string            `json:"error,omitempty"`
	ScriptLog   string            `json:"script_log,omitempty"`
	Environment string            `json:"environment,omitempty"`
	SentAt      time.Time         `json:"sent_at"`
}

// CheckDefinition is an executable verification attached to a saved stack,
// command, or an individual historical Run. Native HTTP checks declare an
// explicit local or remote network scope. Command checks reference an existing
// task launcher so shell scripts keep the normal process and log lifecycle.
// HTTPRequestID bir HTTP check'i kayıtlı bir HTTPRequest'e bağlar: istek her
// çalıştırmada o isteğin güncel hâlinden kurulur, http_url/http_method boş kalabilir.
// Assertions yanıt gövdesindeki JSON alanlarına beklenti koyar.
// Check tetikleyicileri: elle, yığın başlamadan önce (geçmezse yığın başlamaz) ve yığın hazır olduktan sonra.
const (
	CheckManual      = "manual"
	CheckBeforeStart = "before_start"
	CheckAfterReady  = "after_ready"
)

type CheckDefinition struct {
	ID             string            `json:"id"`
	OwnerType      string            `json:"owner_type"`
	OwnerID        string            `json:"owner_id"`
	VisibleIn      []string          `json:"visible_in,omitempty"`
	Name           string            `json:"name"`
	Description    string            `json:"description,omitempty"`
	Kind           string            `json:"kind"`
	CommandID      string            `json:"command_id,omitempty"`
	HTTPMethod     string            `json:"http_method,omitempty"`
	HTTPURL        string            `json:"http_url,omitempty"`
	HTTPScope      string            `json:"http_scope,omitempty"`
	HTTPHeaders    map[string]string `json:"http_headers,omitempty"`
	HTTPBody       string            `json:"http_body,omitempty"`
	ExpectedStatus []int             `json:"expected_status,omitempty"`
	BodyContains   string            `json:"body_contains,omitempty"`
	HTTPRequestID  string            `json:"http_request_id,omitempty"`
	Assertions     []CheckAssertion  `json:"assertions,omitempty"`
	TimeoutMS      int               `json:"timeout_ms,omitempty"`
	Trigger        string            `json:"trigger"`
	Tags           []string          `json:"tags,omitempty"`
	CreatedBy      string            `json:"created_by,omitempty"`
	CreatedAt      time.Time         `json:"created_at"`
	UpdatedAt      time.Time         `json:"updated_at"`
}

type StartSpec struct {
	Command             string            `json:"command"`
	Cwd                 string            `json:"cwd"`
	Label               string            `json:"label,omitempty"`
	Shell               string            `json:"shell,omitempty"`
	Env                 map[string]string `json:"env,omitempty"`
	ExpectedPorts       []ExpectedPort    `json:"expected_ports,omitempty"`
	Kind                string            `json:"kind,omitempty"`
	Source              string            `json:"source,omitempty"`
	CommandDefinitionID string            `json:"command_definition_id,omitempty"`
	StackRunID          string            `json:"stack_run_id,omitempty"`
	WaitFor             string            `json:"wait_for,omitempty"`
	WaitTimeoutMS       *int              `json:"wait_timeout_ms,omitempty"`
	RunTimeoutMS        *int              `json:"run_timeout_ms,omitempty"`
	ProjectID           string            `json:"project_id,omitempty"`
	LifecycleAction     string            `json:"lifecycle_action,omitempty"`
	CheckDefinitionID   string            `json:"check_definition_id,omitempty"`
	CheckOwnerType      string            `json:"check_owner_type,omitempty"`
	CheckOwnerID        string            `json:"check_owner_id,omitempty"`
	TransientEnv        map[string]string `json:"-"`
	// PackageEnv pazar yeri örnek kimlikleridir (yalnız istek gövdesinde): uç, örneklerin bağlantı çıktılarını TransientEnv'e çözer; Run kaydına ve yanıta yazılmaz.
	PackageEnv []string `json:"package_env,omitempty"`
	// CleanEnv doluysa süreç ana makinenin ortamını MİRAS ALMAZ: yalnız PATH, HOME, DOCKER_HOST, DOCKER_CONTEXT (varsa) ile Env/TransientEnv görür ve giriş kabuğu (-l) kullanılmaz.
	CleanEnv bool   `json:"-"`
	Stdin    []byte `json:"-"`
	// Argv doluysa komut kabuk olmadan doğrudan çalıştırılır (Command yalnız gösterimdir); stdio MCP bağlayıcıları için.
	Argv []string `json:"-"`
	// Pipes doluysa süreç stdin/stdout'u borulanır: stdout günlüğe YAZILMAZ (JSON-RPC kanalıdır), stderr her zamanki gibi maskelenip günlüğe gider. Start dönünce alanlar doludur.
	Pipes *StdioPipes `json:"-"`
	// Test Run'ı deneme kurulumundan doğan olarak işaretler (API'ye alınmaz).
	Test bool `json:"-"`
	// Worktree Run kaydına aynen kopyalanır (API'ye alınmaz: yalnız çalışma zamanı doldurur).
	Worktree *WorktreeRun `json:"-"`
}

// StdioPipes bir sürecin stdin (yazma) ve stdout (okuma) uçlarıdır; Start doldurur.
type StdioPipes struct {
	Stdin  io.WriteCloser
	Stdout io.ReadCloser
}

var (
	ErrInvalidCommandParameters = errors.New("invalid command parameters")
	parameterKeyPattern         = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
	envVarPattern               = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// ValidateCommandParameters validates only the durable schema. Secret values
// never belong in this schema: secret defaults are explicitly rejected.
func ValidateCommandParameters(parameters []CommandParameter) error {
	seen := make(map[string]struct{}, len(parameters))
	stdinCount := 0
	for i, parameter := range parameters {
		prefix := fmt.Sprintf("parameters[%d]", i)
		if !parameterKeyPattern.MatchString(parameter.Key) {
			return fmt.Errorf("%s.key must match %s", prefix, parameterKeyPattern.String())
		}
		if _, exists := seen[parameter.Key]; exists {
			return fmt.Errorf("%s.key %q is duplicated", prefix, parameter.Key)
		}
		seen[parameter.Key] = struct{}{}
		if strings.TrimSpace(parameter.Label) == "" {
			return fmt.Errorf("%s.label is required", prefix)
		}
		switch parameter.Type {
		case "text", "secret", "number", "boolean", "choice":
		default:
			return fmt.Errorf("%s.type must be text, secret, number, boolean, or choice", prefix)
		}
		if parameter.Type == "secret" && parameter.Default != "" {
			return fmt.Errorf("%s.default is forbidden for secret parameters", prefix)
		}
		if len(parameter.Default) > 64<<10 {
			return fmt.Errorf("%s.default is too large", prefix)
		}
		if parameter.Type == "choice" {
			if len(parameter.Options) == 0 {
				return fmt.Errorf("%s.options is required for choice parameters", prefix)
			}
			options := map[string]struct{}{}
			for _, option := range parameter.Options {
				if option == "" {
					return fmt.Errorf("%s.options must not contain empty values", prefix)
				}
				if _, exists := options[option]; exists {
					return fmt.Errorf("%s.options contains duplicate %q", prefix, option)
				}
				options[option] = struct{}{}
			}
			if parameter.Default != "" {
				if _, exists := options[parameter.Default]; !exists {
					return fmt.Errorf("%s.default must be one of options", prefix)
				}
			}
		} else if len(parameter.Options) > 0 {
			return fmt.Errorf("%s.options is only valid for choice parameters", prefix)
		}
		if parameter.Default != "" {
			if err := validateCommandParameterValue(parameter, parameter.Default); err != nil {
				return fmt.Errorf("%s.default: %w", prefix, err)
			}
		}
		switch parameter.Binding {
		case "env":
			if !envVarPattern.MatchString(parameter.EnvVar) {
				return fmt.Errorf("%s.env_var must be a valid environment variable name", prefix)
			}
			if parameter.AppendNewline {
				return fmt.Errorf("%s.append_newline is only valid for stdin binding", prefix)
			}
		case "stdin":
			stdinCount++
			if stdinCount > 1 {
				return fmt.Errorf("only one stdin-bound parameter is supported")
			}
			if parameter.EnvVar != "" {
				return fmt.Errorf("%s.env_var is only valid for env binding", prefix)
			}
		case "":
			return fmt.Errorf("%s.binding is required", prefix)
		default:
			return fmt.Errorf("%s.binding must be env or stdin", prefix)
		}
	}
	return nil
}

// ResolveCommandParameters validates start-time values and turns them into
// process-only environment and stdin data. Callers must discard both after
// starting the child and must never attach them to a Run or log message.
func ResolveCommandParameters(parameters []CommandParameter, values map[string]string) (map[string]string, []byte, error) {
	if err := ValidateCommandParameters(parameters); err != nil {
		return nil, nil, err
	}
	allowed := make(map[string]struct{}, len(parameters))
	transientEnv := map[string]string{}
	var stdin []byte
	for _, parameter := range parameters {
		allowed[parameter.Key] = struct{}{}
		value, provided := values[parameter.Key]
		if !provided && parameter.Default != "" {
			value, provided = parameter.Default, true
		}
		if !provided {
			if parameter.Required {
				return nil, nil, fmt.Errorf("parameter %q is required", parameter.Key)
			}
			continue
		}
		if len(value) > 64<<10 {
			return nil, nil, fmt.Errorf("parameter %q is too large", parameter.Key)
		}
		if parameter.Required && value == "" {
			return nil, nil, fmt.Errorf("parameter %q must not be empty", parameter.Key)
		}
		if err := validateCommandParameterValue(parameter, value); err != nil {
			return nil, nil, fmt.Errorf("parameter %q: %w", parameter.Key, err)
		}
		if parameter.Binding == "stdin" {
			stdin = []byte(value)
			if parameter.AppendNewline {
				stdin = append(stdin, '\n')
			}
		} else {
			transientEnv[parameter.EnvVar] = value
		}
	}
	for key := range values {
		if _, exists := allowed[key]; !exists {
			return nil, nil, fmt.Errorf("unknown parameter %q", key)
		}
	}
	if len(transientEnv) == 0 {
		transientEnv = nil
	}
	return transientEnv, stdin, nil
}

func validateCommandParameterValue(parameter CommandParameter, value string) error {
	switch parameter.Type {
	case "number":
		if _, err := strconv.ParseFloat(value, 64); err != nil {
			return errors.New("must be a number")
		}
	case "boolean":
		if value != "true" && value != "false" {
			return errors.New("must be true or false")
		}
	case "choice":
		for _, option := range parameter.Options {
			if value == option {
				return nil
			}
		}
		return errors.New("must be one of the configured options")
	}
	return nil
}

// CommandFingerprint is stable across display-only catalog edits. Environment
// values and provenance are deliberately excluded so fingerprints never expose
// or derive identity from secrets.
func CommandFingerprint(c CommandDefinition) string {
	shell := strings.TrimSpace(c.Shell)
	if shell == "" {
		shell = "/bin/sh"
	}
	kind := strings.TrimSpace(c.Kind)
	if kind == "" {
		kind = "service"
	}
	parts := []string{strings.TrimSpace(c.ProjectID), strings.TrimSpace(c.Cwd), shell, strings.Join(strings.Fields(c.Command), " "), kind, strings.TrimSpace(c.LifecycleMode), strings.Join(strings.Fields(c.StopCommand), " "), strings.Join(strings.Fields(c.RestartCommand), " ")}
	// package_env farklı iki komutu ayırır (yalnız doluysa eklenir: var olan komutların parmak izi değişmez).
	if len(c.PackageEnv) > 0 {
		ids := append([]string(nil), c.PackageEnv...)
		sort.Strings(ids)
		parts = append(parts, "package_env:"+strings.Join(ids, ","))
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:])
}

// MaxPackageEnvIDs bir istekte, komutta ya da HTTP isteğinde `package_env` ile verilebilecek en çok örnek sayısıdır.
const MaxPackageEnvIDs = 20

// NormalizePackageEnvIDs `package_env` kimlik listesini denetler ve kırpılmış kopyasını döner: en çok MaxPackageEnvIDs, boş olmayan, en çok 64 karakter. Örneklerin VAR OLUP OLMADIĞINA
// bakmaz (kimlik çalışma anında çözülür; bilinmeyen kimlik gönderimde/başlatmada hata verir).
func NormalizePackageEnvIDs(ids []string) ([]string, error) {
	if len(ids) > MaxPackageEnvIDs {
		return nil, fmt.Errorf("package_env en çok %d örnek alır", MaxPackageEnvIDs)
	}
	if len(ids) == 0 {
		return ids, nil
	}
	out := make([]string, len(ids))
	for i, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || len(id) > 64 {
			return nil, errors.New("package_env örnek kimlikleri içermeli (en çok 64 karakter)")
		}
		out[i] = id
	}
	return out, nil
}
