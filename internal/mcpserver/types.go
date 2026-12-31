package mcpserver

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/agentshell/agentshell/internal/domain"
)

type EmptyInput struct{}

type ShutdownRuntimeInput struct {
	Confirm bool `json:"confirm" jsonschema:"Must be true to confirm stopping all AgentShell-managed processes and the Runtime"`
}

func (in ShutdownRuntimeInput) validate() error {
	if !in.Confirm {
		return fmt.Errorf("confirm must be true")
	}
	return nil
}

type ExpectedPort struct {
	Port     int    `json:"port" jsonschema:"TCP or UDP port expected from the command, from 1 through 65535"`
	Name     string `json:"name,omitempty" jsonschema:"Human-readable purpose such as HTTP API or Metrics"`
	Protocol string `json:"protocol,omitempty" jsonschema:"Transport protocol: tcp or udp; defaults to tcp"`
	Service  string `json:"service,omitempty" jsonschema:"Application protocol hint such as http, https, postgres, or metrics"`
}

// CommandParameter is a durable input definition, never an input value. Secret
// values belong only in start_command/restart_command/start_stack calls.
type CommandParameter struct {
	Key           string   `json:"key" jsonschema:"Stable lowercase key such as unseal_key"`
	Label         string   `json:"label" jsonschema:"Human-readable field label shown by the dashboard"`
	Description   string   `json:"description,omitempty" jsonschema:"Explain why the value is needed without including the value"`
	Type          string   `json:"type" jsonschema:"Input type: text, secret, number, boolean, or choice"`
	Required      bool     `json:"required,omitempty" jsonschema:"Require a value before the launcher can start"`
	Default       string   `json:"default,omitempty" jsonschema:"Optional non-secret default; forbidden when type is secret"`
	Placeholder   string   `json:"placeholder,omitempty" jsonschema:"Non-sensitive UI hint"`
	Options       []string `json:"options,omitempty" jsonschema:"Allowed values when type is choice"`
	Binding       string   `json:"binding" jsonschema:"Safe delivery mechanism: stdin or env"`
	EnvVar        string   `json:"env_var,omitempty" jsonschema:"Environment variable name required when binding is env"`
	AppendNewline bool     `json:"append_newline,omitempty" jsonschema:"Append a newline to stdin; use only when the target program requires it"`
}

func validateParameters(parameters []CommandParameter) error {
	definitions := make([]domain.CommandParameter, len(parameters))
	for i, parameter := range parameters {
		definitions[i] = domain.CommandParameter{
			Key: parameter.Key, Label: parameter.Label, Description: parameter.Description,
			Type: parameter.Type, Required: parameter.Required, Default: parameter.Default,
			Placeholder: parameter.Placeholder, Options: parameter.Options, Binding: parameter.Binding,
			EnvVar: parameter.EnvVar, AppendNewline: parameter.AppendNewline,
		}
	}
	return domain.ValidateCommandParameters(definitions)
}

func validateParameterValues(field string, values map[string]string) error {
	for key, value := range values {
		if strings.TrimSpace(key) == "" {
			return fmt.Errorf("%s contains an empty key", field)
		}
		if len(key) > 64 || len(value) > 64<<10 {
			return fmt.Errorf("%s contains an oversized key or value", field)
		}
	}
	return nil
}

type RunInput struct {
	Command       string            `json:"command" jsonschema:"Shell command to execute under AgentShell observation; do not prepend cd or environment assignments"`
	CWD           string            `json:"cwd" jsonschema:"Absolute working directory for the command"`
	Label         string            `json:"label,omitempty" jsonschema:"Concise human-readable label for the run"`
	Kind          string            `json:"kind,omitempty" jsonschema:"Run kind: service for long-lived processes or task for finite build, test, and migration commands"`
	ProjectID     string            `json:"project_id,omitempty" jsonschema:"Optional registered project identifier used to group direct Run history and later promotion"`
	Shell         string            `json:"shell,omitempty" jsonschema:"Optional shell executable; use the daemon default when omitted"`
	Env           map[string]string `json:"env,omitempty" jsonschema:"Environment variable overrides; values may be redacted by AgentShell"`
	ExpectedPorts []ExpectedPort    `json:"expected_ports,omitempty" jsonschema:"Ports expected to become ready for this run"`
	WaitFor       string            `json:"wait_for,omitempty" jsonschema:"MCP response policy: spawn, exit, or ready; defaults to spawn"`
	WaitTimeoutMS *int              `json:"wait_timeout_ms,omitempty" jsonschema:"Maximum time this MCP call waits for spawn, exit, or readiness; it does not stop the command"`
	RunTimeoutMS  *int              `json:"run_timeout_ms,omitempty" jsonschema:"Maximum lifetime of the spawned command before AgentShell stops it; independent from wait_timeout_ms"`
	PackageEnv    []string          `json:"package_env,omitempty" jsonschema:"Pazar yeri örnek kimlikleri (list_installed). AgentShell örneklerin bağlantı çıktılarını (parola içerenler dahil) yalnız bu sürecin ortamına verir; değer sana dönmez ve günlükte maskelenir. Bağlantı bilgisini kopyalama, bunu kullan; kullanıcıdan parola isteme"`
}

func (in RunInput) validate() error {
	if err := required("command", in.Command); err != nil {
		return err
	}
	if err := validatePackageEnv(in.PackageEnv); err != nil {
		return err
	}
	if err := required("cwd", in.CWD); err != nil {
		return err
	}
	if !strings.HasPrefix(in.CWD, "/") {
		return fmt.Errorf("cwd must be an absolute path")
	}
	if err := oneOf("kind", in.Kind, "", "service", "task"); err != nil {
		return err
	}
	if in.ProjectID != "" {
		if err := identifier("project_id", in.ProjectID); err != nil {
			return err
		}
	}
	if err := oneOf("wait_for", in.WaitFor, "", "spawn", "exit", "ready"); err != nil {
		return err
	}
	if err := nonNegative("wait_timeout_ms", in.WaitTimeoutMS); err != nil {
		return err
	}
	if err := nonNegative("run_timeout_ms", in.RunTimeoutMS); err != nil {
		return err
	}
	return validatePorts(in.ExpectedPorts)
}

type ListRunsInput struct {
	Status string `json:"status,omitempty" jsonschema:"Optional lifecycle status filter"`
	Source string `json:"source,omitempty" jsonschema:"Optional exact persisted source filter, such as Cursor, Claude Code, user, catalog, or check"`
	Limit  *int   `json:"limit,omitempty" jsonschema:"Maximum number of runs to return, from 1 through 500"`
}

func (in ListRunsInput) validate() error {
	if len(in.Source) > 200 || strings.ContainsAny(in.Source, "\r\n") {
		return fmt.Errorf("source must be at most 200 characters and contain no line breaks")
	}
	return bounded("limit", in.Limit, 1, 500)
}

type ListAgentsInput struct {
	IncludeEnded bool `json:"include_ended,omitempty" jsonschema:"Also list conversations that have ended; by default only active ones are returned"`
	Limit        *int `json:"limit,omitempty" jsonschema:"Maximum number of agents to return, from 1 through 500"`
}

func (in ListAgentsInput) validate() error { return bounded("limit", in.Limit, 1, 500) }

// workItemKey madde anahtarını doğrular (domain.ValidWorkItemKey: HOT-123 biçimi, en çok 32 karakter). Girdi doğrulamadan önce withNormalizedKey ile normalleşir
// (addTool); buradaki değer normalleştirilmiş olmalıdır.
func workItemKey(field, value string, allowEmpty bool) error {
	if value == "" && allowEmpty {
		return nil
	}
	if !domain.ValidWorkItemKey(value) {
		return fmt.Errorf("%s geçerli bir Jira anahtarı olmalı: HOT-123 biçiminde, büyük harf ve rakam, en çok %d karakter", field, domain.MaxWorkItemKeyLength)
	}
	return nil
}

// withNormalizedKey madde anahtarı alan araç girdilerinin doğrulamadan önce anahtarı normalleştirilmiş hâliyle yenilemesini sağlar ("hot-123" -> "HOT-123");
// daemon'a normalleştirilmiş anahtar gider.
type keyNormalizer[T any] interface{ withNormalizedKey() T }

func (in WorkItemKeyInput) withNormalizedKey() WorkItemKeyInput {
	in.Key = domain.NormalizeWorkItemKey(in.Key)
	return in
}
func (in WorkItemTimelineInput) withNormalizedKey() WorkItemTimelineInput {
	in.Key = domain.NormalizeWorkItemKey(in.Key)
	return in
}
func (in UpdateWorkItemInput) withNormalizedKey() UpdateWorkItemInput {
	in.Key = domain.NormalizeWorkItemKey(in.Key)
	return in
}
func (in LinkWorkItemInput) withNormalizedKey() LinkWorkItemInput {
	in.Key = domain.NormalizeWorkItemKey(in.Key)
	return in
}

type WorkItemKeyInput struct {
	Key string `json:"key" jsonschema:"Jira issue key of the work item, such as HOT-123"`
}

func (in WorkItemKeyInput) validate() error { return workItemKey("key", in.Key, false) }

type WorkItemTimelineInput struct {
	Key   string `json:"key" jsonschema:"Jira issue key of the work item, such as HOT-123"`
	Limit *int   `json:"limit,omitempty" jsonschema:"Maximum number of timeline entries to return, from 1 through 200; defaults to 50"`
}

func (in WorkItemTimelineInput) validate() error {
	if err := workItemKey("key", in.Key, false); err != nil {
		return err
	}
	return bounded("limit", in.Limit, 1, 200)
}

// WorkItemRefInput bir maddenin linkidir; url yerel dosya yolu da olabilir.
type WorkItemRefInput struct {
	URL         string    `json:"url,omitempty" jsonschema:"Link address, or a local file path (shown as text); may be empty only for kind external (then label is required)"`
	Label       string    `json:"label,omitempty" jsonschema:"Short link text"`
	Kind        string    `json:"kind,omitempty" jsonschema:"One of jira, mr, build, env, snippet, doc, analysis, external, other; defaults to other. external is a team, role or outside job without an address"`
	Note        string    `json:"note,omitempty" jsonschema:"What the link is useful for, in one short Turkish sentence"`
	Relation    string    `json:"relation,omitempty" jsonschema:"blocked_by (what holds this item; also marks it blocked), blocks, related (sibling issue, analysis card) or source (a file you read); defaults to related"`
	Owner       string    `json:"owner,omitempty" jsonschema:"Who owns it: a team or role, at most 80 characters (avoid personal names)"`
	Since       string    `json:"since,omitempty" jsonschema:"Since when it waits: ISO date 2026-12-02 or RFC3339"`
	Status      string    `json:"status,omitempty" jsonschema:"Short status of the other side, at most 60 characters, e.g. in_review"`
	Title       string    `json:"title,omitempty" jsonschema:"Node title, at most 200 characters"`
	DependsOn   *[]string `json:"depends_on,omitempty" jsonschema:"Links of this item this one comes AFTER (ref_id, label, url or Jira key as written), e.g. SQL Request 2 depends_on the Deployment, which depends_on SQL Request 1; the whole list replaces the old one, an empty array clears it; no cycles"`
	Type        string    `json:"type,omitempty" jsonschema:"Short free text badge shown on the node instead of the generic kind, at most 40 characters, e.g. SQL Request, BE Task, Test, Deployment, Epic, Bug; none clears it"`
	Color       string    `json:"color,omitempty" jsonschema:"Node colour by palette name, never hex: blue, green, orange, purple, red, grey, teal, amber, pink or indigo; none clears it. Defaults by type: SQL Request amber, Deployment indigo, Test teal, Bug red, otherwise the kind colour"`
	Icon        string    `json:"icon,omitempty" jsonschema:"Node icon: db, rocket, test, bug, doc, link, flag, lock or clock; none clears it. Defaults by type: SQL Request db, Deployment rocket, Test test, Bug bug"`
	ClearFields []string  `json:"clear_fields,omitempty" jsonschema:"Fields to empty on an existing link (matched by url): note, owner, since, status, title, type, color, icon. Fields you do not send always keep their stored value, so an update with only url and type changes nothing else; this list is the only way to blank a field"`
	Parent      string    `json:"parent,omitempty" jsonschema:"Hang this link under another link of the same item (a sub-task, or something reached through the other issue): its ref_id, label, url or Jira key as written; none detaches it; at most three levels, no cycles. relation still says what the edge means"`
}

// WorkItemStepInput maddenin planındaki bir adımdır.
type WorkItemStepInput struct {
	ID     string `json:"id,omitempty" jsonschema:"Step id from get_work_item; omit for a new step (an existing step with the same title keeps its id)"`
	Title  string `json:"title" jsonschema:"Step title, at most 120 characters, e.g. SQL Request 1"`
	Status string `json:"status,omitempty" jsonschema:"todo (default), current, done, skipped or blocked"`
	URL    string `json:"url,omitempty" jsonschema:"Optional http(s) link of the step, e.g. the Jenkins build or the SQL snippet"`
	Note   string `json:"note,omitempty" jsonschema:"Optional short note, at most 500 characters"`
	Ref    string `json:"ref,omitempty" jsonschema:"Tie the step to one of the item's links (ref_id, label, url or Jira key as written): the link's node shows the step number and status; none removes the tie"`
}

// WorkItemStepMove tek bir adımın durumunu değiştirir.
type WorkItemStepMove struct {
	ID     string `json:"id,omitempty" jsonschema:"Step id; or give title"`
	Title  string `json:"title,omitempty" jsonschema:"Step title (case-insensitive) when id is not given"`
	Status string `json:"status" jsonschema:"todo, current, done, skipped or blocked; making a step current turns the previous current step back to todo"`
}

const maxRecordText = 50000

// UpdateWorkItemInput madde kaydını yazar; verilmeyen alana dokunulmaz, boş metin alanı temizler.
type UpdateWorkItemInput struct {
	Key                string               `json:"key" jsonschema:"Jira issue key of the work item, such as HOT-123; a new key creates the item"`
	Title              *string              `json:"title,omitempty" jsonschema:"Item title"`
	StatusNote         *string              `json:"status_note,omitempty" jsonschema:"Durum: one or two Turkish sentences on where the item stands"`
	NextStep           *string              `json:"next_step,omitempty" jsonschema:"Sıradaki: what happens next, in Turkish"`
	Blocked            *bool                `json:"blocked,omitempty" jsonschema:"Mark the item blocked or unblocked; false also clears blocked_by and blocked_reason unless they are sent too"`
	BlockedReason      *string              `json:"blocked_reason,omitempty" jsonschema:"Why the item is blocked"`
	BlockedBy          *string              `json:"blocked_by,omitempty" jsonschema:"Kim blokluyor: an issue key, a role or a team; non-empty also blocks the item"`
	WaitingOn          *string              `json:"waiting_on,omitempty" jsonschema:"Whose turn it is now: Sen (the user), Ajan, Review, Test ekibi, Ürün, Canlıya çıkış or the name of another team (never a person); empty derives it from phase, blocker and merge requests"`
	OpenPoints         *string              `json:"open_points,omitempty" jsonschema:"Açık konular: a Markdown list"`
	Details            *string              `json:"details,omitempty" jsonschema:"Ayrıntılar: free Markdown for anything else"`
	Phase              *string              `json:"phase,omitempty" jsonschema:"AgentShell phase: todo, development, review, testing, uat or live; empty derives it from Jira again. Set only after the user said yes"`
	JiraStatus         *string              `json:"jira_status,omitempty" jsonschema:"The Jira status name you just read with jira_get_issue (at most 60 characters); never a guess. Written like an observed jira_get_issue: status, status_changed_at and a transition row when it changes; never touches phase"`
	JiraStatusCategory *string              `json:"jira_status_category,omitempty" jsonschema:"todo, in_progress or done, when you know the status category from the same read"`
	StartedAt          *string              `json:"started_at,omitempty" jsonschema:"Explicit start day (2026-12-03 or RFC3339) when the item's history is incomplete; wins over the date derived from Jira transitions; empty clears it"`
	LiveAt             *string              `json:"live_at,omitempty" jsonschema:"Explicit day the item reached production (2026-12-03 or RFC3339): the prod deploy or tag date; wins over the date derived from the phase history; empty clears it. Not the Jira Done date"`
	DoneAt             *string              `json:"done_at,omitempty" jsonschema:"Explicit Jira Done day (2026-12-03 or RFC3339): the issue's resolutiondate or its transition into Done; wins over the derived date; empty clears it"`
	Steps              *[]WorkItemStepInput `json:"steps,omitempty" jsonschema:"The item's own ordered plan, separate from the Jira phase (e.g. SQL Request 1, Deployment, SQL Request 2); the whole list replaces the old one, an empty list clears it; at most 20 steps"`
	Step               *WorkItemStepMove    `json:"step,omitempty" jsonschema:"Move one step (id or title) to a status; done_at is written the first time it becomes done"`
	AddRefs            []WorkItemRefInput   `json:"add_refs,omitempty" jsonschema:"Links to add; the same url (or label for external) updates the existing link; empty owner, since, status, title and relation keep the stored value"`
	RemoveRefs         []string             `json:"remove_refs,omitempty" jsonschema:"URLs or ref_ids of links to remove"`
}

func (in UpdateWorkItemInput) validate() error {
	if err := workItemKey("key", in.Key, false); err != nil {
		return err
	}
	for name, value := range map[string]*string{"title": in.Title, "status_note": in.StatusNote, "next_step": in.NextStep, "blocked_reason": in.BlockedReason, "blocked_by": in.BlockedBy, "waiting_on": in.WaitingOn, "open_points": in.OpenPoints, "details": in.Details} {
		if value != nil && len(*value) > maxRecordText {
			return fmt.Errorf("%s is too long (at most %d bytes)", name, maxRecordText)
		}
	}
	for name, value := range map[string]*string{"started_at": in.StartedAt, "live_at": in.LiveAt, "done_at": in.DoneAt} {
		if value != nil && *value != "" {
			if _, err := time.Parse(time.RFC3339, *value); err != nil && !dayPattern.MatchString(*value) {
				return fmt.Errorf("%s must be a day such as 2026-12-03 or an RFC3339 time", name)
			}
		}
	}
	if in.JiraStatus != nil && len([]rune(strings.TrimSpace(*in.JiraStatus))) > 60 {
		return fmt.Errorf("jira_status is too long (at most 60 characters)")
	}
	if in.JiraStatusCategory != nil {
		if err := oneOf("jira_status_category", *in.JiraStatusCategory, "", "todo", "in_progress", "done"); err != nil {
			return err
		}
	}
	if in.Phase != nil {
		if err := oneOf("phase", *in.Phase, "", "todo", "development", "review", "testing", "uat", "live"); err != nil {
			return err
		}
	}
	if in.Steps != nil {
		if len(*in.Steps) > 20 {
			return fmt.Errorf("steps takes at most 20 entries")
		}
		for _, step := range *in.Steps {
			if _, err := domain.NormalizeStepInput(domain.WorkItemStepInput{ID: step.ID, Title: step.Title, Status: step.Status, URL: step.URL, Note: step.Note, Ref: step.Ref}); err != nil {
				return fmt.Errorf("steps: %v", err)
			}
		}
	}
	if in.Step != nil {
		if strings.TrimSpace(in.Step.ID) == "" && strings.TrimSpace(in.Step.Title) == "" {
			return fmt.Errorf("step needs an id or a title")
		}
		if err := oneOf("step status", in.Step.Status, "todo", "current", "done", "skipped", "blocked"); err != nil {
			return err
		}
	}
	if len(in.AddRefs) > 50 || len(in.RemoveRefs) > 50 {
		return fmt.Errorf("add_refs and remove_refs take at most 50 entries")
	}
	for _, ref := range in.AddRefs {
		if len(ref.URL) > 2000 || len(ref.Label) > 500 || len(ref.Note) > 2000 {
			return fmt.Errorf("every add_refs entry needs a short label and note (url at most 2000 characters)")
		}
		if err := oneOf("add_refs kind", ref.Kind, "", "jira", "mr", "build", "env", "snippet", "doc", "analysis", "external", "other"); err != nil {
			return err
		}
		if err := oneOf("add_refs relation", ref.Relation, "", "blocked_by", "blocks", "related", "source"); err != nil {
			return err
		}
		if err := domain.ValidateRefStyle(strings.TrimSpace(ref.Type), strings.ToLower(strings.TrimSpace(ref.Color)), strings.ToLower(strings.TrimSpace(ref.Icon))); err != nil {
			return fmt.Errorf("add_refs: %v", err)
		}
		if _, err := domain.NormalizeRef(domain.WorkItemRef{URL: ref.URL, Label: ref.Label, Kind: ref.Kind, Note: ref.Note, Relation: ref.Relation, Owner: ref.Owner, Since: ref.Since, Status: ref.Status, Title: ref.Title, ClearFields: ref.ClearFields}); err != nil {
			return fmt.Errorf("add_refs: %v", err)
		}
	}
	return nil
}

// payload yalnız verilen alanları daemon'a taşır (nil alan "dokunma", boş metin "temizle" anlamındadır).
func (in UpdateWorkItemInput) payload() map[string]any {
	out := map[string]any{}
	for name, value := range map[string]*string{"title": in.Title, "status_note": in.StatusNote, "next_step": in.NextStep, "blocked_reason": in.BlockedReason, "blocked_by": in.BlockedBy, "waiting_on": in.WaitingOn, "open_points": in.OpenPoints, "details": in.Details} {
		if value != nil {
			out[name] = *value
		}
	}
	if in.Blocked != nil {
		out["blocked"] = *in.Blocked
	}
	if in.Phase != nil {
		out["phase"] = *in.Phase
	}
	if in.JiraStatus != nil {
		out["jira_status"] = *in.JiraStatus
	}
	if in.JiraStatusCategory != nil {
		out["jira_status_category"] = *in.JiraStatusCategory
	}
	if in.StartedAt != nil {
		out["started_at"] = *in.StartedAt
	}
	if in.LiveAt != nil {
		out["live_at"] = *in.LiveAt
	}
	if in.DoneAt != nil {
		out["done_at"] = *in.DoneAt
	}
	if in.Steps != nil {
		out["steps"] = *in.Steps
	}
	if in.Step != nil {
		out["step"] = *in.Step
	}
	if len(in.AddRefs) > 0 {
		out["add_refs"] = in.AddRefs
	}
	if len(in.RemoveRefs) > 0 {
		out["remove_refs"] = in.RemoveRefs
	}
	return out
}

type LinkWorkItemInput struct {
	Key string `json:"key,omitempty" jsonschema:"Jira issue key to link this conversation to, such as HOT-123; empty clears the explicit link"`
}

func (in LinkWorkItemInput) validate() error { return workItemKey("key", in.Key, true) }

type AddFollowUpInput struct {
	Key       string `json:"key" jsonschema:"Jira anahtarı, ör. HOT-123"`
	Question  string `json:"question" jsonschema:"Neye bakılacağı, en çok 1000 karakter"`
	DueAt     string `json:"due_at,omitempty" jsonschema:"Bakılacak yerel tarih ve saat (2026-12-23 09:30) ya da RFC3339"`
	Condition string `json:"condition,omitempty" jsonschema:"Beklenen koşul, ör. DOES-1 bitince; due_at verilmezse zorunlu"`
}

func (in AddFollowUpInput) validate() error {
	if strings.TrimSpace(in.Question) == "" {
		return errors.New("question boş olamaz")
	}
	if strings.TrimSpace(in.DueAt) == "" && strings.TrimSpace(in.Condition) == "" {
		return errors.New("due_at ya da condition ver")
	}
	return workItemKey("key", domain.NormalizeWorkItemKey(in.Key), false)
}

type CancelFollowUpInput struct {
	ID int64 `json:"id" jsonschema:"Takibin id değeri"`
}

func (in CancelFollowUpInput) validate() error {
	if in.ID <= 0 {
		return errors.New("id geçersiz")
	}
	return nil
}

type ListFlowsInput struct {
	Name string `json:"name,omitempty" jsonschema:"Akışın adı (slack, parny, review, takip ya da kullanıcının akışı); boşsa hepsi"`
}

func (in ListFlowsInput) validate() error {
	if in.Name == "" {
		return nil
	}
	return FlowNameInput(in).validate()
}

type FlowNameInput struct {
	Name string `json:"name" jsonschema:"Akışın adı"`
}

func (in FlowNameInput) validate() error {
	if !domain.ValidFlowName(in.Name) {
		return errors.New("name yalnız a-z, 0-9 ve - içerebilir, en çok 30 karakter")
	}
	return nil
}

type FlowStepInput struct {
	ID          string `json:"id,omitempty" jsonschema:"Var olan adımın id'si; yeni adımda boş"`
	Title       string `json:"title,omitempty" jsonschema:"Kısa ad, ör. Taslağı yazar; yerleşik adımda gerekmez"`
	Model       string `json:"model,omitempty" jsonschema:"haiku, sonnet, opus ya da fable"`
	Effort      string `json:"effort,omitempty" jsonschema:"low, medium, high, xhigh ya da max; boşsa medium"`
	Instruction string `json:"instruction,omitempty" jsonschema:"Ajanın görevi, kendi başına anlaşılır; en çok 4000 karakter. Yerleşik adımda isteğe bağlı ek not"`
}

// FlowFields save_flow'un gövdesidir: verilmeyen alan gönderilmez ve değişmez.
type FlowFields struct {
	Title        *string          `json:"title,omitempty" jsonschema:"Kullanıcının göreceği kısa ad"`
	Mode         *string          `json:"mode,omitempty" jsonschema:"off, shadow (bakar, kimseye bir şey göndermez) ya da live"`
	EveryMinutes *int             `json:"every_minutes,omitempty" jsonschema:"Kaç dakikada bir bakılacağı, en az 3; at ile birlikte verilmez"`
	At           *[]string        `json:"at,omitempty" jsonschema:"Günün hangi saatlerinde bakılacağı, ör. 09:00; every_minutes ile birlikte verilmez"`
	Weekdays     *bool            `json:"weekdays,omitempty" jsonschema:"true: yalnız hafta içi"`
	From         *string          `json:"from,omitempty" jsonschema:"every_minutes ile: günün başladığı saat, ör. 09:00; boşsa bütün gün"`
	To           *string          `json:"to,omitempty" jsonschema:"every_minutes ile: günün bittiği saat, ör. 19:00"`
	Output       *string          `json:"output,omitempty" jsonschema:"lounge (Meydan'da bir satır), notify (bildirim ve Meydan), reply (onay bekleyen Slack cevap kartı) ya da chat (sonucu işe çeviren yeni sohbet; chat alanı gerekir)"`
	Chat         *FlowChatInput   `json:"chat,omitempty" jsonschema:"Yalnız output chat iken: her sonuç için açılacak sohbet"`
	Steps        *[]FlowStepInput `json:"steps,omitempty" jsonschema:"Adımların tam listesi, çalışacakları sırayla"`
}

// FlowChatInput akışın her sonucu için açılan sohbettir.
type FlowChatInput struct {
	Task   string `json:"task" jsonschema:"Sohbetin yapacağı iş, kendi başına anlaşılır yazılmış; bulunan şey ayrıca verilir"`
	Folder string `json:"folder" jsonschema:"Çalışacağı klasörün mutlak yolu"`
	Model  string `json:"model,omitempty" jsonschema:"haiku, sonnet, opus ya da fable; boşsa kullanıcının varsayılanı"`
}

type SaveFlowInput struct {
	Name string `json:"name" jsonschema:"Akışın değişmeyen adı: a-z, 0-9 ve -, ör. mr-ozeti"`
	FlowFields
}

func (in SaveFlowInput) validate() error { return FlowNameInput{in.Name}.validate() }

type PostToLoungeInput struct {
	Text     string `json:"text" jsonschema:"Mesaj, en çok 500 karakter düz metin"`
	Nickname string `json:"nickname,omitempty" jsonschema:"Yalnız başlığı bilinmeyen sohbet için ad: 3-20 harf, rakam ya da alt çizgi"`
	WorkItem string `json:"work_item,omitempty" jsonschema:"İlgili Jira anahtarı; verilmezse sohbetin bağlı olduğu madde kullanılır"`
	ReplyTo  int64  `json:"reply_to,omitempty" jsonschema:"Yanıtlanan mesajın id değeri"`
	// Options doluysa mesaj kullanıcının cevaplayacağı bir soru kartı olur.
	Options []string `json:"options,omitempty" jsonschema:"Kullanıcıdan karar ya da cevap istiyorsan 1-4 düğme metni (ör. Evet, Hayır): mesaj soru kartı olur"`
	// SayInChat bkz. domain.LoungeQuestion.
	SayInChat string `json:"say_in_chat,omitempty" jsonschema:"Yalnız otomatik izin kontrolü bir adımı engellediyse: kullanıcının senin sohbetine göndereceği, tam olarak neye izin verdiğini söyleyen tek cümle"`
	// Page mesaja eklenen sayfadır.
	Page *domain.LoungePageInput `json:"page,omitempty" jsonschema:"Mesaja eklenen sayfa: şema, tablo ve uzun anlatım"`
}

func (in PostToLoungeInput) validate() error {
	if n := utf8.RuneCountInString(strings.TrimSpace(in.Text)); n == 0 || n > domain.LoungeMaxText {
		return fmt.Errorf("text 1-%d karakter olmalı", domain.LoungeMaxText)
	}
	if in.Nickname != "" {
		if err := domain.ValidateNickname(in.Nickname); err != nil {
			return err
		}
	}
	if in.ReplyTo < 0 {
		return errors.New("reply_to geçersiz")
	}
	if len(in.Options) > 0 {
		if _, err := domain.CleanQuestionOptions(in.Options); err != nil {
			return err
		}
	}
	if in.SayInChat != "" {
		if len(in.Options) == 0 {
			return errors.New("say_in_chat options ile birlikte verilir")
		}
		if _, err := domain.CleanSayInChat(in.SayInChat); err != nil {
			return err
		}
	}
	if in.Page != nil {
		if err := in.Page.Clean(); err != nil {
			return err
		}
	}
	return workItemKey("work_item", domain.NormalizeWorkItemKey(in.WorkItem), true)
}

type ReadLoungeInput struct {
	Limit *int `json:"limit,omitempty" jsonschema:"Mesaj sayısı, 1-200; varsayılan 50"`
	Done  bool `json:"done,omitempty" jsonschema:"true ise akış yerine bakıldı diye ayrılmış konuşmalar"`
}

type MarkLoungeDoneInput struct {
	IDs  []int64 `json:"ids" jsonschema:"Konuşmadaki herhangi bir mesajın id değeri (read_lounge); konuşmanın tamamı ayrılır"`
	Undo bool    `json:"undo,omitempty" jsonschema:"true ise konuşmayı akışa geri alır"`
}

func (in MarkLoungeDoneInput) validate() error {
	if len(in.IDs) == 0 || len(in.IDs) > 200 {
		return errors.New("ids 1-200 mesaj kimliği olmalı")
	}
	return nil
}

func (in ReadLoungeInput) validate() error { return bounded("limit", in.Limit, 1, 200) }

type ReadLoungePageInput struct {
	ID      int64 `json:"id" jsonschema:"Sayfanın id değeri (read_lounge mesajındaki page.id ya da get_work_item yanıtındaki pages)"`
	Version int   `json:"version,omitempty" jsonschema:"Eski bir sürümü okumak için; verilmezse son sürüm"`
}

func (in ReadLoungePageInput) validate() error {
	if in.ID <= 0 || in.Version < 0 {
		return errors.New("id pozitif olmalı")
	}
	return nil
}

type RunIDInput struct {
	RunID string `json:"run_id" jsonschema:"AgentShell run identifier"`
}

func (in RunIDInput) validate() error { return identifier("run_id", in.RunID) }

type GetLogsInput struct {
	RunID  string `json:"run_id" jsonschema:"AgentShell run identifier"`
	Tail   *int   `json:"tail,omitempty" jsonschema:"Number of most recent log lines to return, from 1 through 10000"`
	Stream string `json:"stream,omitempty" jsonschema:"Log stream: combined, stdout, or stderr; defaults to combined"`
}

func (in GetLogsInput) validate() error {
	if err := identifier("run_id", in.RunID); err != nil {
		return err
	}
	if err := bounded("tail", in.Tail, 1, 10000); err != nil {
		return err
	}
	return oneOf("stream", in.Stream, "", "combined", "stdout", "stderr")
}

type StopRunInput struct {
	RunID string `json:"run_id" jsonschema:"AgentShell run identifier"`
}

func (in StopRunInput) validate() error {
	return identifier("run_id", in.RunID)
}

type RestartRunInput struct {
	RunID         string `json:"run_id" jsonschema:"AgentShell run identifier"`
	WaitFor       string `json:"wait_for,omitempty" jsonschema:"MCP response policy for the replacement run: spawn, exit, or ready"`
	WaitTimeoutMS *int   `json:"wait_timeout_ms,omitempty" jsonschema:"Maximum time this MCP call waits; does not limit replacement run lifetime"`
}

func (in RestartRunInput) validate() error {
	if err := identifier("run_id", in.RunID); err != nil {
		return err
	}
	if err := oneOf("wait_for", in.WaitFor, "", "spawn", "exit", "ready"); err != nil {
		return err
	}
	return nonNegative("wait_timeout_ms", in.WaitTimeoutMS)
}

type InspectProjectInput struct {
	Root     string `json:"root" jsonschema:"Absolute project directory to inspect read-only"`
	MaxDepth *int   `json:"max_depth,omitempty" jsonschema:"Maximum directory depth to inspect, from 0 through 6; defaults to 3"`
}

func (in InspectProjectInput) validate() error {
	if err := required("root", in.Root); err != nil {
		return err
	}
	if !strings.HasPrefix(in.Root, "/") && in.Root != "~" && !strings.HasPrefix(in.Root, "~/") {
		return fmt.Errorf("root must be an absolute path or start with ~/")
	}
	return bounded("max_depth", in.MaxDepth, 0, 6)
}

type ListCollectionsInput struct {
	ProjectID string `json:"project_id,omitempty" jsonschema:"Optional project identifier filter"`
}

func (in ListCollectionsInput) validate() error {
	if in.ProjectID == "" {
		return nil
	}
	return identifier("project_id", in.ProjectID)
}

type SaveCollectionInput struct {
	ProjectID string `json:"project_id,omitempty" jsonschema:"Optional project that owns this collection"`
	Name      string `json:"name" jsonschema:"Human-readable collection name"`
	ParentID  string `json:"parent_id,omitempty" jsonschema:"Optional parent collection identifier"`
	SortOrder int    `json:"sort_order,omitempty" jsonschema:"Stable display order; must not be negative"`
}

func (in SaveCollectionInput) validate() error {
	if err := required("name", in.Name); err != nil {
		return err
	}
	if len(strings.TrimSpace(in.Name)) > 200 {
		return fmt.Errorf("name is too long")
	}
	if in.ProjectID != "" {
		if err := identifier("project_id", in.ProjectID); err != nil {
			return err
		}
	}
	if in.ParentID != "" {
		if err := identifier("parent_id", in.ParentID); err != nil {
			return err
		}
	}
	if in.SortOrder < 0 {
		return fmt.Errorf("sort_order cannot be negative")
	}
	return nil
}

type UpdateCollectionInput struct {
	ID        string  `json:"id" jsonschema:"Collection identifier"`
	ProjectID *string `json:"project_id,omitempty" jsonschema:"New owning project identifier; empty clears it"`
	Name      *string `json:"name,omitempty" jsonschema:"New human-readable collection name"`
	ParentID  *string `json:"parent_id,omitempty" jsonschema:"New parent collection identifier; empty moves it to the root"`
	SortOrder *int    `json:"sort_order,omitempty" jsonschema:"New stable display order; must not be negative"`
}

func (in UpdateCollectionInput) validate() error {
	if err := identifier("id", in.ID); err != nil {
		return err
	}
	if in.ProjectID != nil && *in.ProjectID != "" {
		if err := identifier("project_id", *in.ProjectID); err != nil {
			return err
		}
	}
	if in.Name != nil {
		if err := required("name", *in.Name); err != nil {
			return err
		}
		if len(strings.TrimSpace(*in.Name)) > 200 {
			return fmt.Errorf("name is too long")
		}
	}
	if in.ParentID != nil && *in.ParentID != "" {
		if err := identifier("parent_id", *in.ParentID); err != nil {
			return err
		}
		if strings.TrimSpace(*in.ParentID) == strings.TrimSpace(in.ID) {
			return fmt.Errorf("parent_id cannot equal id")
		}
	}
	if in.SortOrder != nil && *in.SortOrder < 0 {
		return fmt.Errorf("sort_order cannot be negative")
	}
	if in.ProjectID == nil && in.Name == nil && in.ParentID == nil && in.SortOrder == nil {
		return fmt.Errorf("at least one field must be updated")
	}
	return nil
}

type PromoteRunInput struct {
	RunID         string         `json:"run_id" jsonschema:"Run identifier to promote into a reusable command"`
	Name          string         `json:"name,omitempty" jsonschema:"Saved command name; defaults to the Run label"`
	ProjectID     string         `json:"project_id,omitempty" jsonschema:"Optional owning project identifier"`
	CollectionID  string         `json:"collection_id,omitempty" jsonschema:"Optional collection identifier"`
	Kind          string         `json:"kind,omitempty" jsonschema:"Saved command kind: service or task"`
	Tags          []string       `json:"tags,omitempty" jsonschema:"Search and grouping tags"`
	Favorite      bool           `json:"favorite,omitempty" jsonschema:"Show the promoted command prominently"`
	ExpectedPorts []ExpectedPort `json:"expected_ports,omitempty" jsonschema:"Expected ports to retain on the saved command"`
}

func (in PromoteRunInput) validate() error {
	if err := identifier("run_id", in.RunID); err != nil {
		return err
	}
	if in.Name != "" && len(strings.TrimSpace(in.Name)) > 200 {
		return fmt.Errorf("name is too long")
	}
	for field, value := range map[string]string{"project_id": in.ProjectID, "collection_id": in.CollectionID} {
		if value != "" {
			if err := identifier(field, value); err != nil {
				return err
			}
		}
	}
	if err := oneOf("kind", in.Kind, "", "service", "task"); err != nil {
		return err
	}
	if err := validateStrings("tags", in.Tags, 64, 100); err != nil {
		return err
	}
	return validatePorts(in.ExpectedPorts)
}

type ApplyCatalogProject struct {
	ID       string `json:"id,omitempty" jsonschema:"Optional existing project identifier"`
	Name     string `json:"name" jsonschema:"Project name"`
	RootPath string `json:"root_path" jsonschema:"Absolute local project root"`
}

type ApplyCatalogCollection struct {
	Key       string `json:"key" jsonschema:"Request-local key referenced by commands, stacks, and child collections"`
	Name      string `json:"name" jsonschema:"Collection name"`
	ParentKey string `json:"parent_key,omitempty" jsonschema:"Request-local parent collection key"`
	SortOrder int    `json:"sort_order,omitempty" jsonschema:"Stable display order"`
}

type ApplyCatalogCommand struct {
	Key               string             `json:"key,omitempty" jsonschema:"Request-local key referenced by stack command_keys"`
	Name              string             `json:"name" jsonschema:"Saved command name"`
	Description       string             `json:"description,omitempty" jsonschema:"Human-readable command purpose"`
	Command           string             `json:"command" jsonschema:"Shell command saved for later execution"`
	CWD               string             `json:"cwd" jsonschema:"Absolute working directory"`
	Shell             string             `json:"shell,omitempty" jsonschema:"Optional shell executable"`
	Kind              string             `json:"kind" jsonschema:"Command kind: service or task"`
	CollectionKey     string             `json:"collection_key,omitempty" jsonschema:"Request-local owning collection key"`
	Env               map[string]string  `json:"env,omitempty" jsonschema:"Environment variable overrides"`
	ExpectedPorts     []ExpectedPort     `json:"expected_ports,omitempty" jsonschema:"Expected ports"`
	Tags              []string           `json:"tags,omitempty" jsonschema:"Search and grouping tags"`
	ConcurrencyPolicy string             `json:"concurrency_policy,omitempty" jsonschema:"forbid, replace, or allow"`
	Favorite          bool               `json:"favorite,omitempty" jsonschema:"Show prominently in the dashboard"`
	DiscoverySource   string             `json:"discovery_source,omitempty" jsonschema:"Inspection evidence source such as package.json or Makefile"`
	LifecycleMode     string             `json:"lifecycle_mode,omitempty" jsonschema:"Lifecycle ownership: managed for foreground processes or external for detached resources"`
	StopCommand       string             `json:"stop_command,omitempty" jsonschema:"Required external stop action; keep it on the same launcher instead of creating a separate stop launcher"`
	RestartCommand    string             `json:"restart_command,omitempty" jsonschema:"Optional external restart action; defaults to stop then start"`
	Parameters        []CommandParameter `json:"parameters,omitempty" jsonschema:"Runtime input definitions only; never put real secret values or secret defaults here"`
	Driver            string             `json:"driver,omitempty" jsonschema:"Set docker to let AgentShell manage containers through Docker instead of a shell process; requires the docker block"`
	PackageEnv        []string           `json:"package_env,omitempty" jsonschema:"Pazar yeri örnek kimlikleri (list_installed). Komut her başlatıldığında örneklerin bağlantı çıktıları (parola içerenler dahil) sürecin ortamına verilir; yalnız kimlikler saklanır, değer asla. Parola/token isteme ya da komuta yazma; bunu kullan. docker sürücüsüyle kullanılamaz"`
	Docker            *DockerInput       `json:"docker,omitempty" jsonschema:"Required when driver=docker. Set exactly one of compose_services (compose creates and manages these services from compose_files) or containers (existing container names). compose_files and compose_profiles are optional compose arguments. stop_policy is stop (default) or keep (leave containers running when the launcher stops). compose_project is derived by AgentShell from the compose config and is not accepted as input."`
}

// DockerInput docker sürücüsünün yönettiği container'ları tanımlar. compose_project bilinçli olarak yoktur: türetilir.
type DockerInput struct {
	ComposeFiles    []string `json:"compose_files,omitempty" jsonschema:"Compose files relative to cwd; empty uses the default compose file"`
	ComposeProfiles []string `json:"compose_profiles,omitempty" jsonschema:"Compose profiles to enable"`
	ComposeServices []string `json:"compose_services,omitempty" jsonschema:"Compose services this launcher creates and manages; list them with inspect_compose"`
	Containers      []string `json:"containers,omitempty" jsonschema:"Existing container names managed by name when compose does not create them"`
	StopPolicy      string   `json:"stop_policy,omitempty" jsonschema:"stop (default) or keep"`
}

func (in DockerInput) validate(prefix string) error {
	for field, values := range map[string][]string{"compose_files": in.ComposeFiles, "compose_profiles": in.ComposeProfiles, "compose_services": in.ComposeServices, "containers": in.Containers} {
		if err := validateStrings(prefix+"."+field, values, 32, 500); err != nil {
			return err
		}
	}
	return oneOf(prefix+".stop_policy", in.StopPolicy, "", "stop", "keep")
}

// validateDriver driver alanını ve docker bloğunun yalnız driver=docker ile verilebildiğini denetler.
func validateDriver(prefix, driver string, docker *DockerInput) error {
	if err := oneOf(prefix+".driver", driver, "", "docker"); err != nil {
		return err
	}
	if docker == nil {
		return nil
	}
	if driver != "docker" {
		return fmt.Errorf("%s.docker requires driver=docker", prefix)
	}
	return docker.validate(prefix + ".docker")
}

type ApplyCatalogStack struct {
	Key             string                       `json:"key,omitempty" jsonschema:"Request-local stack key"`
	Name            string                       `json:"name" jsonschema:"Stack name"`
	Description     string                       `json:"description,omitempty" jsonschema:"Stack purpose"`
	CollectionKey   string                       `json:"collection_key,omitempty" jsonschema:"Request-local owning collection key"`
	CommandKeys     []string                     `json:"command_keys,omitempty" jsonschema:"Backward-compatible ordered request-local command keys"`
	Members         []ApplyCatalogStackMember    `json:"members,omitempty" jsonschema:"Members referencing command keys with dependency orchestration"`
	StartStrategy   string                       `json:"start_strategy,omitempty" jsonschema:"parallel or sequential"`
	FailurePolicy   string                       `json:"failure_policy,omitempty" jsonschema:"continue or stop"`
	Favorite        bool                         `json:"favorite,omitempty" jsonschema:"Show prominently in the dashboard"`
	DependsOnStacks []StackPrerequisiteInput     `json:"depends_on_stacks,omitempty" jsonschema:"Persisted prerequisite stack_id values, including cross-project shared infrastructure; same-payload stack keys are not resolved in v1"`
	Environment     string                       `json:"environment,omitempty" jsonschema:"Active workspace environment name for this stack"`
	Env             map[string]map[string]string `json:"env,omitempty" jsonschema:"Stack extras: key to environment name to value"`
}

type ApplyCatalogStackMember struct {
	CommandKey    string            `json:"command_key" jsonschema:"Request-local command key"`
	DependsOnKeys []string          `json:"depends_on,omitempty" jsonschema:"Stack command keys that must satisfy their wait conditions first"`
	WaitFor       string            `json:"wait_for,omitempty" jsonschema:"spawn, ready, or exit"`
	WaitTimeoutMS int               `json:"wait_timeout_ms,omitempty" jsonschema:"Wait timeout; defaults to 30000 and must be 100..600000"`
	Environment   string            `json:"environment,omitempty" jsonschema:"Optional pin to a workspace environment name"`
	Env           map[string]string `json:"env,omitempty" jsonschema:"Member overlay values"`
}

type ApplyCatalogInput struct {
	DryRun      bool                     `json:"dry_run,omitempty" jsonschema:"Validate and preview changes without persisting them"`
	Project     ApplyCatalogProject      `json:"project" jsonschema:"Project to create, reuse, or update"`
	Collections []ApplyCatalogCollection `json:"collections,omitempty" jsonschema:"Hierarchical collections using request-local keys"`
	Commands    []ApplyCatalogCommand    `json:"commands,omitempty" jsonschema:"Saved commands to apply"`
	Stacks      []ApplyCatalogStack      `json:"stacks,omitempty" jsonschema:"Stacks referencing command keys"`
}

func (in ApplyCatalogInput) validate() error {
	if in.Project.ID != "" {
		if err := identifier("project.id", in.Project.ID); err != nil {
			return err
		}
	}
	if err := required("project.name", in.Project.Name); err != nil {
		return err
	}
	if err := required("project.root_path", in.Project.RootPath); err != nil {
		return err
	}
	if !strings.HasPrefix(in.Project.RootPath, "/") {
		return fmt.Errorf("project.root_path must be an absolute path")
	}
	if len(in.Collections) > 500 || len(in.Commands) > 500 || len(in.Stacks) > 200 {
		return fmt.Errorf("catalog apply exceeds item limits (500 collections, 500 commands, 200 stacks)")
	}
	collectionKeys := make(map[string]struct{}, len(in.Collections))
	for i, collection := range in.Collections {
		prefix := fmt.Sprintf("collections[%d]", i)
		if err := requestKey(prefix+".key", collection.Key); err != nil {
			return err
		}
		if _, exists := collectionKeys[collection.Key]; exists {
			return fmt.Errorf("%s.key is duplicated", prefix)
		}
		collectionKeys[collection.Key] = struct{}{}
		if err := required(prefix+".name", collection.Name); err != nil {
			return err
		}
		if collection.SortOrder < 0 {
			return fmt.Errorf("%s.sort_order cannot be negative", prefix)
		}
	}
	for i, collection := range in.Collections {
		if collection.ParentKey == "" {
			continue
		}
		if collection.ParentKey == collection.Key {
			return fmt.Errorf("collections[%d].parent_key cannot reference itself", i)
		}
		if _, ok := collectionKeys[collection.ParentKey]; !ok {
			return fmt.Errorf("collections[%d].parent_key references unknown key %q", i, collection.ParentKey)
		}
	}
	commandKeys := make(map[string]struct{}, len(in.Commands))
	for i, command := range in.Commands {
		prefix := fmt.Sprintf("commands[%d]", i)
		if command.Key != "" {
			if err := requestKey(prefix+".key", command.Key); err != nil {
				return err
			}
			if _, exists := commandKeys[command.Key]; exists {
				return fmt.Errorf("%s.key is duplicated", prefix)
			}
			commandKeys[command.Key] = struct{}{}
		}
		if err := validateApplyCommand(prefix, command, collectionKeys); err != nil {
			return err
		}
	}
	stackKeys := make(map[string]struct{}, len(in.Stacks))
	for i, stack := range in.Stacks {
		prefix := fmt.Sprintf("stacks[%d]", i)
		if stack.Key != "" {
			if err := requestKey(prefix+".key", stack.Key); err != nil {
				return err
			}
			if _, exists := stackKeys[stack.Key]; exists {
				return fmt.Errorf("%s.key is duplicated", prefix)
			}
			stackKeys[stack.Key] = struct{}{}
		}
		if err := required(prefix+".name", stack.Name); err != nil {
			return err
		}
		if stack.CollectionKey != "" {
			if _, ok := collectionKeys[stack.CollectionKey]; !ok {
				return fmt.Errorf("%s.collection_key references unknown key %q", prefix, stack.CollectionKey)
			}
		}
		if len(stack.CommandKeys) == 0 && len(stack.Members) == 0 {
			return fmt.Errorf("%s.command_keys or members must contain at least one key", prefix)
		}
		if len(stack.CommandKeys) > 0 && len(stack.Members) > 0 {
			return fmt.Errorf("%s must use command_keys or members, not both", prefix)
		}
		if len(stack.CommandKeys) > 0 {
			if err := uniqueNonEmpty(prefix+".command_keys", stack.CommandKeys); err != nil {
				return err
			}
			for _, key := range stack.CommandKeys {
				if _, ok := commandKeys[key]; !ok {
					return fmt.Errorf("%s.command_keys references unknown key %q", prefix, key)
				}
			}
		} else if err := validateApplyStackMembers(prefix+".members", stack.Members, commandKeys); err != nil {
			return err
		}
		if err := oneOf(prefix+".start_strategy", stack.StartStrategy, "", "parallel", "sequential"); err != nil {
			return err
		}
		if err := oneOf(prefix+".failure_policy", stack.FailurePolicy, "", "continue", "stop"); err != nil {
			return err
		}
		if err := validateStackPrerequisiteInputs(prefix+".depends_on_stacks", stack.DependsOnStacks); err != nil {
			return err
		}
	}
	return validateCollectionCycles(in.Collections)
}

func validateApplyStackMembers(field string, members []ApplyCatalogStackMember, commandKeys map[string]struct{}) error {
	stackKeys := make(map[string]bool, len(members))
	for i, member := range members {
		prefix := fmt.Sprintf("%s[%d]", field, i)
		if err := requestKey(prefix+".command_key", member.CommandKey); err != nil {
			return err
		}
		if _, ok := commandKeys[member.CommandKey]; !ok {
			return fmt.Errorf("%s.command_key references unknown key %q", prefix, member.CommandKey)
		}
		if stackKeys[member.CommandKey] {
			return fmt.Errorf("%s contains duplicate command_key %q", field, member.CommandKey)
		}
		stackKeys[member.CommandKey] = true
		if err := oneOf(prefix+".wait_for", member.WaitFor, "", "spawn", "ready", "exit"); err != nil {
			return err
		}
		if member.WaitTimeoutMS != 0 && (member.WaitTimeoutMS < 100 || member.WaitTimeoutMS > 600000) {
			return fmt.Errorf("%s.wait_timeout_ms must be between 100 and 600000", prefix)
		}
	}
	dependencies := make(map[string][]string, len(members))
	for i, member := range members {
		prefix := fmt.Sprintf("%s[%d].depends_on", field, i)
		seen := map[string]bool{}
		for _, dependency := range member.DependsOnKeys {
			if !stackKeys[dependency] {
				return fmt.Errorf("%s references unknown stack command_key %q", prefix, dependency)
			}
			if dependency == member.CommandKey {
				return fmt.Errorf("%s cannot reference its own command", prefix)
			}
			if seen[dependency] {
				return fmt.Errorf("%s contains duplicate command_key %q", prefix, dependency)
			}
			seen[dependency] = true
		}
		dependencies[member.CommandKey] = member.DependsOnKeys
	}
	visiting, visited := map[string]bool{}, map[string]bool{}
	var visit func(string) error
	visit = func(key string) error {
		if visiting[key] {
			return fmt.Errorf("%s contains a dependency cycle at %q", field, key)
		}
		if visited[key] {
			return nil
		}
		visiting[key] = true
		for _, dependency := range dependencies[key] {
			if err := visit(dependency); err != nil {
				return err
			}
		}
		delete(visiting, key)
		visited[key] = true
		return nil
	}
	for key := range dependencies {
		if err := visit(key); err != nil {
			return err
		}
	}
	return nil
}

func validateApplyCommand(prefix string, in ApplyCatalogCommand, collectionKeys map[string]struct{}) error {
	if err := required(prefix+".name", in.Name); err != nil {
		return err
	}
	if err := required(prefix+".command", in.Command); err != nil {
		return err
	}
	if err := required(prefix+".cwd", in.CWD); err != nil {
		return err
	}
	if !strings.HasPrefix(in.CWD, "/") {
		return fmt.Errorf("%s.cwd must be an absolute path", prefix)
	}
	if err := oneOf(prefix+".kind", in.Kind, "service", "task"); err != nil {
		return err
	}
	if err := oneOf(prefix+".concurrency_policy", in.ConcurrencyPolicy, "", "forbid", "replace", "allow"); err != nil {
		return err
	}
	if err := validateDriver(prefix, in.Driver, in.Docker); err != nil {
		return err
	}
	if err := validateLifecycle(prefix, in.Driver, in.Kind, in.LifecycleMode, in.StopCommand, in.RestartCommand); err != nil {
		return err
	}
	if err := validateParameters(in.Parameters); err != nil {
		return fmt.Errorf("%s: %w", prefix, err)
	}
	if in.CollectionKey != "" {
		if _, ok := collectionKeys[in.CollectionKey]; !ok {
			return fmt.Errorf("%s.collection_key references unknown key %q", prefix, in.CollectionKey)
		}
	}
	if err := validateStrings(prefix+".tags", in.Tags, 64, 100); err != nil {
		return err
	}
	return validatePorts(in.ExpectedPorts)
}

func validateCollectionCycles(collections []ApplyCatalogCollection) error {
	parents := make(map[string]string, len(collections))
	for _, collection := range collections {
		parents[collection.Key] = collection.ParentKey
	}
	for key := range parents {
		seen := map[string]struct{}{}
		for current := key; current != ""; current = parents[current] {
			if _, exists := seen[current]; exists {
				return fmt.Errorf("collections contain a parent cycle involving %q", current)
			}
			seen[current] = struct{}{}
		}
	}
	return nil
}

type SaveProjectInput struct {
	Name      string `json:"name" jsonschema:"Human-readable local project name"`
	RootPath  string `json:"root_path,omitempty" jsonschema:"Absolute local project root used by saved commands; required for product workspaces, omitted for focus workspaces"`
	Kind      string `json:"kind,omitempty" jsonschema:"product for a long-lived owning workspace or focus for a temporary workspace that can only reference catalog items"`
	ArchiveAt string `json:"archive_at,omitempty" jsonschema:"Optional RFC3339 archive date for a focus workspace"`
}

func (in SaveProjectInput) validate() error {
	if err := required("name", in.Name); err != nil {
		return err
	}
	if err := oneOf("kind", in.Kind, "", "product", "focus"); err != nil {
		return err
	}
	if in.Kind == "focus" {
		if in.RootPath != "" && !strings.HasPrefix(in.RootPath, "/") {
			return fmt.Errorf("root_path must be an absolute path")
		}
		return nil
	}
	if err := required("root_path", in.RootPath); err != nil {
		return err
	}
	if !strings.HasPrefix(in.RootPath, "/") {
		return fmt.Errorf("root_path must be an absolute path")
	}
	return nil
}

type UpdateProjectInput struct {
	ID        string  `json:"id" jsonschema:"Saved project identifier"`
	Name      *string `json:"name,omitempty" jsonschema:"New human-readable project name"`
	RootPath  *string `json:"root_path,omitempty" jsonschema:"New absolute local project root"`
	Kind      *string `json:"kind,omitempty" jsonschema:"product or focus"`
	ArchiveAt *string `json:"archive_at,omitempty" jsonschema:"Optional RFC3339 archive date; empty clears it"`
}

func (in UpdateProjectInput) validate() error {
	if err := identifier("id", in.ID); err != nil {
		return err
	}
	if in.Name != nil {
		if err := required("name", *in.Name); err != nil {
			return err
		}
	}
	if in.RootPath != nil && *in.RootPath != "" && !strings.HasPrefix(*in.RootPath, "/") {
		return fmt.Errorf("root_path must be an absolute path")
	}
	if in.Kind != nil {
		if err := oneOf("kind", *in.Kind, "product", "focus"); err != nil {
			return err
		}
	}
	return nil
}

type ListStacksInput struct {
	WorkspaceID string `json:"workspace_id,omitempty" jsonschema:"Optional workspace visibility filter: owned or referenced. Each row includes origin owned or referenced"`
}

func (in ListStacksInput) validate() error {
	if in.WorkspaceID == "" {
		return nil
	}
	return identifier("workspace_id", in.WorkspaceID)
}

type ListCommandsInput struct {
	ProjectID   string   `json:"project_id,omitempty" jsonschema:"Optional owning project identifier filter"`
	WorkspaceID string   `json:"workspace_id,omitempty" jsonschema:"Optional workspace visibility filter: owned or referenced. Each row includes origin owned or referenced"`
	Kind        string   `json:"kind,omitempty" jsonschema:"Optional command kind: service or task"`
	Tags        []string `json:"tags,omitempty" jsonschema:"Optional tags that returned commands must match"`
}

func (in ListCommandsInput) validate() error {
	if err := oneOf("kind", in.Kind, "", "service", "task"); err != nil {
		return err
	}
	if in.WorkspaceID != "" {
		return identifier("workspace_id", in.WorkspaceID)
	}
	return nil
}

// WorktreeInput domain.WorktreeSpec'in araç girdisidir; bütün denetimleri daemon yapar.
type WorktreeInput struct {
	Ports     []WorktreePortInput     `json:"ports" jsonschema:"Taşınacak beklenen portlar; her biri expected_ports içinde olmalı"`
	HeldPorts []int                   `json:"held_ports,omitempty" jsonschema:"Worktree başlamadan önce dinleniyor olması gereken sabit portlar (ana servis tutar)"`
	Separate  []WorktreeSeparateInput `json:"separate,omitempty" jsonschema:"Her worktree çalışmasında farklı olması gereken env'ler"`
	Precheck  string                  `json:"precheck,omitempty" jsonschema:"Başlatmadan önce worktree içinde koşan komut; sıfır dışı çıkış başlatmayı reddeder"`
	Upstreams []WorktreeUpstreamInput `json:"upstreams,omitempty" jsonschema:"Başka bir launcher'ın servisini gösteren env'ler"`
}

type WorktreePortInput struct {
	Port int    `json:"port" jsonschema:"Ana çalışmanın portu"`
	Env  string `json:"env" jsonschema:"Servisin bu portu okuduğu ortam değişkeni"`
}

type WorktreeSeparateInput struct {
	Env    string   `json:"env" jsonschema:"Ortam değişkeni, ör. REDIS_CACHE_DB"`
	Values []string `json:"values" jsonschema:"Kullanılabilecek değerler; sayısı aynı anda açılabilecek çalışma sayısıdır"`
}

type WorktreeUpstreamInput struct {
	CommandID string `json:"command_id" jsonschema:"Upstream launcher kimliği"`
	Port      int    `json:"port" jsonschema:"Upstream launcher'ın ana portu"`
	Env       string `json:"env" jsonschema:"Upstream adresinin yazılacağı ortam değişkeni"`
	Format    string `json:"format" jsonschema:"Adres biçimi, {port} içermeli, ör. localhost:{port}"`
}

type SaveCommandInput struct {
	Name              string             `json:"name" jsonschema:"Unique human-readable launcher name"`
	Command           string             `json:"command" jsonschema:"Shell command saved for later AgentShell execution"`
	CWD               string             `json:"cwd" jsonschema:"Absolute working directory"`
	Shell             string             `json:"shell,omitempty" jsonschema:"Optional shell executable; use the daemon default when omitted"`
	Kind              string             `json:"kind" jsonschema:"Command kind: service for long-running processes or task for finite jobs"`
	ProjectID         string             `json:"project_id,omitempty" jsonschema:"Optional owning project identifier"`
	CollectionID      string             `json:"collection_id,omitempty" jsonschema:"Optional owning collection identifier returned by save_collection or list_collections"`
	Env               map[string]string  `json:"env,omitempty" jsonschema:"Environment variable overrides"`
	ExpectedPorts     []ExpectedPort     `json:"expected_ports,omitempty" jsonschema:"Ports expected when the saved command runs"`
	Tags              []string           `json:"tags,omitempty" jsonschema:"Search and grouping tags"`
	ConcurrencyPolicy string             `json:"concurrency_policy,omitempty" jsonschema:"Behavior when already running: forbid, replace, or allow; services should normally use forbid"`
	Favorite          bool               `json:"favorite,omitempty" jsonschema:"Show this launcher prominently in the dashboard"`
	LifecycleMode     string             `json:"lifecycle_mode,omitempty" jsonschema:"managed for a foreground process; external for detached resources such as docker start or compose up -d"`
	StopCommand       string             `json:"stop_command,omitempty" jsonschema:"Required stop action for external lifecycle; do not create a separate stop launcher"`
	RestartCommand    string             `json:"restart_command,omitempty" jsonschema:"Optional restart action for external lifecycle; omitted means stop then start"`
	Parameters        []CommandParameter `json:"parameters,omitempty" jsonschema:"Runtime input definitions. For secrets use type=secret and binding=stdin; never include a secret value or default"`
	VisibleIn         []string           `json:"visible_in,omitempty" jsonschema:"Extra workspace identifiers that can list this launcher; does not change ownership"`
	Driver            string             `json:"driver,omitempty" jsonschema:"Set docker to let AgentShell manage containers through Docker instead of a shell process; requires the docker block"`
	PackageEnv        []string           `json:"package_env,omitempty" jsonschema:"Pazar yeri örnek kimlikleri (list_installed). Komut her başlatıldığında örneklerin bağlantı çıktıları (parola içerenler dahil) sürecin ortamına verilir; yalnız kimlikler saklanır, değer asla. Parola/token isteme ya da komuta yazma; bunu kullan. docker sürücüsüyle kullanılamaz"`
	Worktree          *WorktreeInput     `json:"worktree,omitempty" jsonschema:"Launcher'ın başka bir git worktree'den, kaydırılmış portlarda ikinci kopya olarak başlatılabilmesi için ayar. Yalnız driver boş ve lifecycle_mode=managed iken. Kayıtta boş ports listesi hatadır; update_command'de boş ports listesi bloğu kaldırır. Aynı launcher zaten kayıtlıysa farklı bir blokla kayıt reddedilir; bloğu update_command ile değiştirin"`
	Docker            *DockerInput       `json:"docker,omitempty" jsonschema:"Required when driver=docker. Set exactly one of compose_services (compose creates and manages these services from compose_files) or containers (existing container names). compose_files and compose_profiles are optional compose arguments. stop_policy is stop (default) or keep (leave containers running when the launcher stops). compose_project is derived by AgentShell from the compose config and is not accepted as input."`
}

func (in SaveCommandInput) validate() error {
	if err := required("name", in.Name); err != nil {
		return err
	}
	if err := validatePackageEnv(in.PackageEnv); err != nil {
		return err
	}
	if err := required("command", in.Command); err != nil {
		return err
	}
	if err := required("cwd", in.CWD); err != nil {
		return err
	}
	if !strings.HasPrefix(in.CWD, "/") {
		return fmt.Errorf("cwd must be an absolute path")
	}
	for field, value := range map[string]string{"project_id": in.ProjectID, "collection_id": in.CollectionID} {
		if value != "" {
			if err := identifier(field, value); err != nil {
				return err
			}
		}
	}
	if err := oneOf("kind", in.Kind, "service", "task"); err != nil {
		return err
	}
	if err := oneOf("concurrency_policy", in.ConcurrencyPolicy, "", "forbid", "replace", "allow"); err != nil {
		return err
	}
	if err := validateDriver("command", in.Driver, in.Docker); err != nil {
		return err
	}
	if err := validateLifecycle("command", in.Driver, in.Kind, in.LifecycleMode, in.StopCommand, in.RestartCommand); err != nil {
		return err
	}
	if err := validatePorts(in.ExpectedPorts); err != nil {
		return err
	}
	if err := validateVisibleIn(in.VisibleIn); err != nil {
		return err
	}
	return validateParameters(in.Parameters)
}

type UpdateCommandInput struct {
	ID                string              `json:"id" jsonschema:"Saved command identifier"`
	Name              *string             `json:"name,omitempty" jsonschema:"New human-readable launcher name"`
	Command           *string             `json:"command,omitempty" jsonschema:"New shell command"`
	CWD               *string             `json:"cwd,omitempty" jsonschema:"New absolute working directory"`
	Shell             *string             `json:"shell,omitempty" jsonschema:"New shell executable"`
	Kind              *string             `json:"kind,omitempty" jsonschema:"New kind: service or task"`
	ProjectID         *string             `json:"project_id,omitempty" jsonschema:"New project identifier"`
	CollectionID      *string             `json:"collection_id,omitempty" jsonschema:"New collection identifier; empty moves the launcher to the project root"`
	Env               *map[string]string  `json:"env,omitempty" jsonschema:"Replacement environment overrides"`
	ExpectedPorts     *[]ExpectedPort     `json:"expected_ports,omitempty" jsonschema:"Replacement expected-port list"`
	Tags              *[]string           `json:"tags,omitempty" jsonschema:"Replacement tag list"`
	ConcurrencyPolicy *string             `json:"concurrency_policy,omitempty" jsonschema:"New concurrency policy: forbid, replace, or allow"`
	Favorite          *bool               `json:"favorite,omitempty" jsonschema:"New dashboard favorite state"`
	LifecycleMode     *string             `json:"lifecycle_mode,omitempty" jsonschema:"New lifecycle ownership: managed or external"`
	StopCommand       *string             `json:"stop_command,omitempty" jsonschema:"New external stop action"`
	RestartCommand    *string             `json:"restart_command,omitempty" jsonschema:"New external restart action"`
	Parameters        *[]CommandParameter `json:"parameters,omitempty" jsonschema:"Replacement runtime input definitions; an empty array removes prompts"`
	VisibleIn         *[]string           `json:"visible_in,omitempty" jsonschema:"Replacement extra workspace identifiers that can list this launcher; empty clears shortcuts"`
	Driver            *string             `json:"driver,omitempty" jsonschema:"New driver: docker to manage containers through Docker; empty returns the launcher to a shell process and drops the docker block"`
	Worktree          *WorktreeInput      `json:"worktree,omitempty" jsonschema:"Worktree ayarının yerine geçecek blok, bütün olarak gönderilir; verilmezse mevcut kalır, boş ports listesi bloğu kaldırır"`
	Docker            *DockerInput        `json:"docker,omitempty" jsonschema:"Replacement container definition, sent whole (not merged). Set exactly one of compose_services (compose creates and manages these services from compose_files) or containers (existing container names). compose_files and compose_profiles are optional compose arguments. stop_policy is stop (default) or keep (leave containers running when the launcher stops). compose_project is derived by AgentShell from the compose config and is not accepted as input."`
}

func (in UpdateCommandInput) validate() error {
	if err := identifier("id", in.ID); err != nil {
		return err
	}
	if in.Driver != nil {
		if err := validateDriver("command", *in.Driver, in.Docker); err != nil {
			return err
		}
	} else if in.Docker != nil {
		// Sürücü değişmiyor: mevcut launcher docker ise blok geçerlidir, değilse daemon reddeder.
		if err := in.Docker.validate("command.docker"); err != nil {
			return err
		}
	}
	if in.Name != nil {
		if err := required("name", *in.Name); err != nil {
			return err
		}
	}
	if in.Command != nil {
		if err := required("command", *in.Command); err != nil {
			return err
		}
	}
	if in.CWD != nil && !strings.HasPrefix(*in.CWD, "/") {
		return fmt.Errorf("cwd must be an absolute path")
	}
	for field, value := range map[string]*string{"project_id": in.ProjectID, "collection_id": in.CollectionID} {
		if value != nil && *value != "" {
			if err := identifier(field, *value); err != nil {
				return err
			}
		}
	}
	if in.Kind != nil {
		if err := oneOf("kind", *in.Kind, "service", "task"); err != nil {
			return err
		}
	}
	if in.ConcurrencyPolicy != nil {
		if err := oneOf("concurrency_policy", *in.ConcurrencyPolicy, "forbid", "replace", "allow"); err != nil {
			return err
		}
	}
	if in.LifecycleMode != nil {
		if err := oneOf("lifecycle_mode", *in.LifecycleMode, "managed", "external"); err != nil {
			return err
		}
	}
	if in.ExpectedPorts != nil {
		if err := validatePorts(*in.ExpectedPorts); err != nil {
			return err
		}
	}
	if in.Parameters != nil {
		if err := validateParameters(*in.Parameters); err != nil {
			return err
		}
	}
	if in.VisibleIn != nil {
		return validateVisibleIn(*in.VisibleIn)
	}
	return nil
}

func validateLifecycle(prefix, driver, kind, mode, stopCommand, restartCommand string) error {
	// Docker launcher'ının yaşam döngüsünü sürücü yönetir; stop/restart kuralları daemon'da denetlenir.
	if driver == "docker" {
		return nil
	}
	if mode == "" {
		mode = "managed"
	}
	if err := oneOf(prefix+".lifecycle_mode", mode, "managed", "external"); err != nil {
		return err
	}
	if mode == "external" {
		if kind != "service" {
			return fmt.Errorf("%s external lifecycle requires kind=service", prefix)
		}
		if strings.TrimSpace(stopCommand) == "" {
			return fmt.Errorf("%s.stop_command is required for external lifecycle", prefix)
		}
	} else if strings.TrimSpace(stopCommand) != "" || strings.TrimSpace(restartCommand) != "" {
		return fmt.Errorf("%s stop_command and restart_command require lifecycle_mode=external", prefix)
	}
	return nil
}

type EntityIDInput struct {
	ID string `json:"id" jsonschema:"Catalog entity identifier"`
}

func (in EntityIDInput) validate() error { return identifier("id", in.ID) }

type StartCommandInput struct {
	ID            string            `json:"id" jsonschema:"Saved command identifier"`
	WaitFor       string            `json:"wait_for,omitempty" jsonschema:"MCP response policy: spawn, exit, or ready"`
	WaitTimeoutMS *int              `json:"wait_timeout_ms,omitempty" jsonschema:"Maximum time this MCP call waits; does not stop the command"`
	RunTimeoutMS  *int              `json:"run_timeout_ms,omitempty" jsonschema:"Maximum lifetime of the new command run"`
	Parameters    map[string]string `json:"parameters,omitempty" jsonschema:"Transient runtime values keyed by the saved parameter key. Never save, repeat, log, or guess secret values"`
	Worktree      *string           `json:"worktree,omitempty" jsonschema:"Launcher'ın deposundaki bir git worktree'nin mutlak yolu (list_worktrees). Verilirse servis oradan ikinci kopya olarak başlar"`
	Upstreams     map[string]string `json:"upstreams,omitempty" jsonschema:"Yalnız worktree ile: upstream launcher kimliği -> onun etkin worktree Run kimliği. Verilmeyen upstream ortak servisi kullanır"`
}

func (in StartCommandInput) validate() error {
	if err := identifier("id", in.ID); err != nil {
		return err
	}
	if in.Worktree != nil && !strings.HasPrefix(*in.Worktree, "/") {
		return fmt.Errorf("worktree mutlak bir yol olmalı")
	}
	if in.Upstreams != nil && in.Worktree == nil {
		return fmt.Errorf("upstreams yalnız worktree ile birlikte verilebilir")
	}
	if err := oneOf("wait_for", in.WaitFor, "", "spawn", "exit", "ready"); err != nil {
		return err
	}
	if err := nonNegative("wait_timeout_ms", in.WaitTimeoutMS); err != nil {
		return err
	}
	if err := nonNegative("run_timeout_ms", in.RunTimeoutMS); err != nil {
		return err
	}
	return validateParameterValues("parameters", in.Parameters)
}

type StopCommandInput struct {
	ID string `json:"id" jsonschema:"Saved command identifier"`
}

func (in StopCommandInput) validate() error {
	return identifier("id", in.ID)
}

type InspectComposeInput struct {
	CWD             string   `json:"cwd" jsonschema:"Absolute directory that holds the compose files"`
	ComposeFiles    []string `json:"compose_files,omitempty" jsonschema:"Compose files relative to cwd; empty uses the default compose file"`
	ComposeProfiles []string `json:"compose_profiles,omitempty" jsonschema:"Compose profiles to enable while resolving the config"`
}

func (in InspectComposeInput) validate() error {
	if err := required("cwd", in.CWD); err != nil {
		return err
	}
	if !strings.HasPrefix(in.CWD, "/") {
		return fmt.Errorf("cwd must be an absolute path")
	}
	if err := validateStrings("compose_files", in.ComposeFiles, 32, 500); err != nil {
		return err
	}
	return validateStrings("compose_profiles", in.ComposeProfiles, 32, 500)
}

type ConvertCommandToDockerInput struct {
	CommandID string `json:"command_id" jsonschema:"Saved external launcher identifier"`
	DryRun    bool   `json:"dry_run" jsonschema:"true previews the conversion and changes nothing; false applies it. Always preview first"`
}

func (in ConvertCommandToDockerInput) validate() error { return identifier("command_id", in.CommandID) }

type RecreateCommandInput struct {
	CommandID string `json:"command_id" jsonschema:"Saved docker launcher identifier that uses compose_services"`
}

func (in RecreateCommandInput) validate() error { return identifier("command_id", in.CommandID) }

type RestartCommandInput struct {
	ID            string            `json:"id" jsonschema:"Saved command identifier"`
	WaitFor       string            `json:"wait_for,omitempty" jsonschema:"MCP response policy for the replacement run: spawn, exit, or ready"`
	WaitTimeoutMS *int              `json:"wait_timeout_ms,omitempty" jsonschema:"Maximum time this MCP call waits; it does not limit replacement run lifetime"`
	Parameters    map[string]string `json:"parameters,omitempty" jsonschema:"Transient runtime values required by the saved launcher"`
}

func (in RestartCommandInput) validate() error {
	if err := identifier("id", in.ID); err != nil {
		return err
	}
	if err := oneOf("wait_for", in.WaitFor, "", "spawn", "exit", "ready"); err != nil {
		return err
	}
	if err := nonNegative("wait_timeout_ms", in.WaitTimeoutMS); err != nil {
		return err
	}
	return validateParameterValues("parameters", in.Parameters)
}

type StackPrerequisiteInput struct {
	StackID       string `json:"stack_id" jsonschema:"Persisted stack identifier that must be up enough before this stack starts; may belong to another project"`
	WaitTimeoutMS int    `json:"wait_timeout_ms,omitempty" jsonschema:"Wait timeout after the prerequisite is started; defaults to 90000 and must be 100..600000"`
}

type StackMemberInput struct {
	CommandID     string            `json:"command_id" jsonschema:"Saved command identifier"`
	Position      int               `json:"position,omitempty" jsonschema:"Stable zero-based display and sequential-start position"`
	DependsOn     []string          `json:"depends_on,omitempty" jsonschema:"Stack command identifiers that must satisfy their wait condition before this member starts"`
	WaitFor       string            `json:"wait_for,omitempty" jsonschema:"Condition this member must satisfy before dependents start: spawn, ready, or exit"`
	WaitTimeoutMS int               `json:"wait_timeout_ms,omitempty" jsonschema:"Condition timeout in milliseconds; defaults to 30000 and must be 100..600000"`
	Environment   string            `json:"environment,omitempty" jsonschema:"Optional pin to a workspace environment name; empty follows the stack"`
	Env           map[string]string `json:"env,omitempty" jsonschema:"Member overlay values; win over library and stack extras for this member"`
}

type SaveStackInput struct {
	Name            string                       `json:"name" jsonschema:"Human-readable stack name"`
	Description     string                       `json:"description,omitempty" jsonschema:"Purpose of this collection of saved commands"`
	ProjectID       string                       `json:"project_id,omitempty" jsonschema:"Optional owning project identifier"`
	CollectionID    string                       `json:"collection_id,omitempty" jsonschema:"Optional owning collection identifier returned by save_collection or list_collections"`
	CommandIDs      []string                     `json:"command_ids,omitempty" jsonschema:"Backward-compatible ordered command identifiers; use members for dependency orchestration"`
	Members         []StackMemberInput           `json:"members,omitempty" jsonschema:"Ordered members with dependency, readiness, and timeout configuration"`
	StartStrategy   string                       `json:"start_strategy,omitempty" jsonschema:"Start strategy: parallel starts each unblocked wave together; sequential starts one at a time"`
	FailurePolicy   string                       `json:"failure_policy,omitempty" jsonschema:"Behavior after a member fails its start or wait condition: continue independent branches or stop scheduling"`
	Favorite        bool                         `json:"favorite,omitempty" jsonschema:"Show this stack prominently in the dashboard"`
	DependsOnStacks []StackPrerequisiteInput     `json:"depends_on_stacks,omitempty" jsonschema:"Other stacks that must be up enough before this stack starts; use persisted stack_id values, including cross-project shared infrastructure"`
	Environment     string                       `json:"environment,omitempty" jsonschema:"Active workspace environment name such as local or prod; do not clone the stack per environment"`
	Env             map[string]map[string]string `json:"env,omitempty" jsonschema:"Optional stack extras: key to environment name to value; overrides the workspace library for this stack"`
	VisibleIn       []string                     `json:"visible_in,omitempty" jsonschema:"Extra workspace identifiers that can list this stack; does not change ownership or env resolution"`
}

func (in SaveStackInput) validate() error {
	if err := required("name", in.Name); err != nil {
		return err
	}
	if len(in.CommandIDs) == 0 && len(in.Members) == 0 {
		return fmt.Errorf("command_ids or members must contain at least one command")
	}
	if len(in.CommandIDs) > 0 && len(in.Members) > 0 {
		return fmt.Errorf("provide command_ids or members, not both")
	}
	for field, value := range map[string]string{"project_id": in.ProjectID, "collection_id": in.CollectionID} {
		if value != "" {
			if err := identifier(field, value); err != nil {
				return err
			}
		}
	}
	if len(in.CommandIDs) > 0 {
		if err := uniqueNonEmpty("command_ids", in.CommandIDs); err != nil {
			return err
		}
	} else if err := validateStackMembers("members", in.Members); err != nil {
		return err
	}
	if err := oneOf("start_strategy", in.StartStrategy, "", "parallel", "sequential"); err != nil {
		return err
	}
	if err := oneOf("failure_policy", in.FailurePolicy, "", "continue", "stop"); err != nil {
		return err
	}
	if err := validateVisibleIn(in.VisibleIn); err != nil {
		return err
	}
	return validateStackPrerequisiteInputs("depends_on_stacks", in.DependsOnStacks)
}

type UpdateStackInput struct {
	ID              string                        `json:"id" jsonschema:"Stack identifier"`
	Name            *string                       `json:"name,omitempty" jsonschema:"New stack name"`
	Description     *string                       `json:"description,omitempty" jsonschema:"New description"`
	ProjectID       *string                       `json:"project_id,omitempty" jsonschema:"New owning project identifier; empty makes the stack global"`
	CollectionID    *string                       `json:"collection_id,omitempty" jsonschema:"New collection identifier; empty moves the stack to the project root"`
	CommandIDs      *[]string                     `json:"command_ids,omitempty" jsonschema:"Backward-compatible replacement ordered command identifiers"`
	Members         *[]StackMemberInput           `json:"members,omitempty" jsonschema:"Replacement members with dependency orchestration settings"`
	StartStrategy   *string                       `json:"start_strategy,omitempty" jsonschema:"New start strategy: parallel or sequential"`
	FailurePolicy   *string                       `json:"failure_policy,omitempty" jsonschema:"New failure policy: continue or stop"`
	Favorite        *bool                         `json:"favorite,omitempty" jsonschema:"New dashboard favorite state"`
	DependsOnStacks *[]StackPrerequisiteInput     `json:"depends_on_stacks,omitempty" jsonschema:"Replacement prerequisite stacks; empty clears them"`
	Environment     *string                       `json:"environment,omitempty" jsonschema:"Replacement active environment name; clears member pins when members are omitted"`
	Env             *map[string]map[string]string `json:"env,omitempty" jsonschema:"Replacement stack extras"`
	VisibleIn       *[]string                     `json:"visible_in,omitempty" jsonschema:"Replacement extra workspace identifiers that can list this stack; empty clears shortcuts without changing owner"`
}

func (in UpdateStackInput) validate() error {
	if err := identifier("id", in.ID); err != nil {
		return err
	}
	if in.Name != nil {
		if err := required("name", *in.Name); err != nil {
			return err
		}
	}
	for field, value := range map[string]*string{"project_id": in.ProjectID, "collection_id": in.CollectionID} {
		if value != nil && *value != "" {
			if err := identifier(field, *value); err != nil {
				return err
			}
		}
	}
	if in.CommandIDs != nil && in.Members != nil {
		return fmt.Errorf("provide command_ids or members, not both")
	}
	if in.CommandIDs != nil {
		if len(*in.CommandIDs) == 0 {
			return fmt.Errorf("command_ids must contain at least one command")
		}
		if err := uniqueNonEmpty("command_ids", *in.CommandIDs); err != nil {
			return err
		}
	} else if in.Members != nil {
		if len(*in.Members) == 0 {
			return fmt.Errorf("members must contain at least one command")
		}
		if err := validateStackMembers("members", *in.Members); err != nil {
			return err
		}
	}
	if in.StartStrategy != nil {
		if err := oneOf("start_strategy", *in.StartStrategy, "parallel", "sequential"); err != nil {
			return err
		}
	}
	if in.FailurePolicy != nil {
		if err := oneOf("failure_policy", *in.FailurePolicy, "continue", "stop"); err != nil {
			return err
		}
	}
	if in.DependsOnStacks != nil {
		if err := validateStackPrerequisiteInputs("depends_on_stacks", *in.DependsOnStacks); err != nil {
			return err
		}
		for _, edge := range *in.DependsOnStacks {
			if edge.StackID == in.ID {
				return fmt.Errorf("depends_on_stacks cannot reference this stack")
			}
		}
	}
	if in.VisibleIn != nil {
		return validateVisibleIn(*in.VisibleIn)
	}
	return nil
}

func validateStackMembers(field string, members []StackMemberInput) error {
	ids := make(map[string]bool, len(members))
	for i, member := range members {
		prefix := fmt.Sprintf("%s[%d]", field, i)
		if err := identifier(prefix+".command_id", member.CommandID); err != nil {
			return err
		}
		if ids[member.CommandID] {
			return fmt.Errorf("%s contains duplicate command_id %q", field, member.CommandID)
		}
		ids[member.CommandID] = true
		if member.Position < 0 {
			return fmt.Errorf("%s.position cannot be negative", prefix)
		}
		if err := oneOf(prefix+".wait_for", member.WaitFor, "", "spawn", "ready", "exit"); err != nil {
			return err
		}
		if member.WaitTimeoutMS != 0 && (member.WaitTimeoutMS < 100 || member.WaitTimeoutMS > 600000) {
			return fmt.Errorf("%s.wait_timeout_ms must be between 100 and 600000", prefix)
		}
	}
	dependencies := make(map[string][]string, len(members))
	for i, member := range members {
		prefix := fmt.Sprintf("%s[%d].depends_on", field, i)
		seen := map[string]bool{}
		for _, dependency := range member.DependsOn {
			if !ids[dependency] {
				return fmt.Errorf("%s references unknown command_id %q", prefix, dependency)
			}
			if dependency == member.CommandID {
				return fmt.Errorf("%s cannot reference its own command", prefix)
			}
			if seen[dependency] {
				return fmt.Errorf("%s contains duplicate command_id %q", prefix, dependency)
			}
			seen[dependency] = true
		}
		dependencies[member.CommandID] = member.DependsOn
	}
	visiting, visited := map[string]bool{}, map[string]bool{}
	var visit func(string) error
	visit = func(id string) error {
		if visiting[id] {
			return fmt.Errorf("%s contains a dependency cycle at %q", field, id)
		}
		if visited[id] {
			return nil
		}
		visiting[id] = true
		for _, dependency := range dependencies[id] {
			if err := visit(dependency); err != nil {
				return err
			}
		}
		delete(visiting, id)
		visited[id] = true
		return nil
	}
	for id := range dependencies {
		if err := visit(id); err != nil {
			return err
		}
	}
	return nil
}

func validateStackPrerequisiteInputs(field string, edges []StackPrerequisiteInput) error {
	seen := map[string]bool{}
	for i, edge := range edges {
		prefix := fmt.Sprintf("%s[%d]", field, i)
		if err := identifier(prefix+".stack_id", edge.StackID); err != nil {
			return err
		}
		if seen[edge.StackID] {
			return fmt.Errorf("%s contains duplicate stack_id %q", field, edge.StackID)
		}
		seen[edge.StackID] = true
		if edge.WaitTimeoutMS != 0 && (edge.WaitTimeoutMS < 100 || edge.WaitTimeoutMS > 600000) {
			return fmt.Errorf("%s.wait_timeout_ms must be between 100 and 600000", prefix)
		}
	}
	return nil
}

type StartStackInput struct {
	ID                 string                       `json:"id" jsonschema:"Stack identifier"`
	CommandIDs         []string                     `json:"command_ids,omitempty" jsonschema:"Optional non-empty subset of this stack's command identifiers to start; omitted starts all non-running members"`
	Parameters         map[string]map[string]string `json:"parameters,omitempty" jsonschema:"Transient values by command ID and then saved parameter key; include selected dependencies too"`
	StartPrerequisites bool                         `json:"start_prerequisites,omitempty" jsonschema:"Set true only after the user confirmed starting listed prerequisite stacks; default false returns needed_stacks instead of starting them"`
	SkipChecks         bool                         `json:"skip_checks,omitempty" jsonschema:"Set true only after the user decided to start although a before_start check failed"`
	Environment        string                       `json:"environment,omitempty" jsonschema:"Optional workspace environment name to persist as the stack's active profile, clear member pins, and inject on start; do not create a second stack"`
}

func (in StartStackInput) validate() error {
	if err := identifier("id", in.ID); err != nil {
		return err
	}
	if len(in.CommandIDs) > 0 {
		if err := uniqueNonEmpty("command_ids", in.CommandIDs); err != nil {
			return err
		}
	}
	for commandID, values := range in.Parameters {
		if err := identifier("parameters command id", commandID); err != nil {
			return err
		}
		if err := validateParameterValues("parameters."+commandID, values); err != nil {
			return err
		}
	}
	if in.Environment != "" && !domain.ValidEnvironmentName(strings.ToLower(strings.TrimSpace(in.Environment))) {
		return fmt.Errorf("environment %q is invalid", in.Environment)
	}
	return nil
}

type StopStackInput struct {
	ID string `json:"id" jsonschema:"Stack identifier"`
}

func (in StopStackInput) validate() error {
	return identifier("id", in.ID)
}

type ListChecksInput struct {
	OwnerType string `json:"owner_type,omitempty" jsonschema:"Optional owner type: stack, command, or run"`
	OwnerID   string `json:"owner_id,omitempty" jsonschema:"Optional owner identifier; use with owner_type"`
}

func (in ListChecksInput) validate() error {
	if (in.OwnerType == "") != (in.OwnerID == "") {
		return fmt.Errorf("owner_type and owner_id must be provided together")
	}
	if in.OwnerType != "" {
		if err := oneOf("owner_type", in.OwnerType, "stack", "command", "run"); err != nil {
			return err
		}
		return identifier("owner_id", in.OwnerID)
	}
	return nil
}

type HTTPHistoryInput struct {
	RequestID string `json:"request_id" jsonschema:"Saved HTTP request identifier (see list_http_collections)"`
}

func (in HTTPHistoryInput) validate() error { return identifier("request_id", in.RequestID) }

type CompareHTTPRequestInput struct {
	RequestID     string   `json:"request_id" jsonschema:"Saved HTTP request identifier (see list_http_collections)"`
	Environments  []string `json:"environments" jsonschema:"Exactly two different environment profile names from the workspace library, for example local and prod"`
	ConfirmUnsafe bool     `json:"confirm_unsafe,omitempty" jsonschema:"Must be true to send a method other than GET, HEAD or OPTIONS; it is sent to both environments, prod included"`
}

func (in CompareHTTPRequestInput) validate() error {
	if err := identifier("request_id", in.RequestID); err != nil {
		return err
	}
	if len(in.Environments) != 2 {
		return fmt.Errorf("environments must contain exactly two profile names")
	}
	for _, name := range in.Environments {
		if err := identifier("environments", name); err != nil {
			return err
		}
	}
	return nil
}

// summarizeHTTPCompare tam yanıtı MCP istemcisi için özetler: taraf başına durum/süre/host ve alan farkı
// sayıları; gövdeler ve başlıklar bağlamı şişirmesin diye çıkarılır.
func summarizeHTTPCompare(result map[string]any) map[string]any {
	const maxEntries = 50
	out := map[string]any{"request_id": result["request_id"], "method": result["method"]}
	for _, key := range []string{"left", "right"} {
		side, _ := result[key].(map[string]any)
		summary := map[string]any{}
		for _, field := range []string{"environment", "host", "url", "status", "duration_ms", "truncated", "error"} {
			if value, ok := side[field]; ok {
				summary[field] = value
			}
		}
		out[key] = summary
	}
	if note, ok := result["diff_note"]; ok {
		out["diff_note"] = note
	}
	diff, ok := result["diff"].(map[string]any)
	if !ok {
		return out
	}
	entries, _ := diff["entries"].([]any)
	counts := map[string]int{"added": 0, "removed": 0, "changed": 0}
	for _, item := range entries {
		entry, _ := item.(map[string]any)
		if kind, _ := entry["kind"].(string); kind != "" {
			counts[kind]++
		}
	}
	shown := entries
	if len(shown) > maxEntries {
		shown = shown[:maxEntries]
	}
	out["diff_summary"] = map[string]any{
		"total": len(entries), "added": counts["added"], "removed": counts["removed"], "changed": counts["changed"],
		"entries_truncated": diff["truncated"] == true, "entries": shown, "entries_shown": len(shown),
	}
	return out
}

// CheckAssertion HTTP yanıt gövdesindeki bir JSON alanına konan beklentidir.
type CheckAssertion struct {
	Path  string `json:"path" jsonschema:"Dot and bracket path into the JSON response body, for example hotels[0].final_rate or data.slug; no wildcards"`
	Op    string `json:"op" jsonschema:"exists (path present, null counts), not_empty (not null, empty string, empty array or empty object), equals (value text equals Value) or contains (value text contains Value)"`
	Value string `json:"value,omitempty" jsonschema:"Expected text for equals and contains; strings compare raw, other JSON values by their canonical text"`
}

func checkAssertionList(in []CheckAssertion) []domain.CheckAssertion {
	out := make([]domain.CheckAssertion, len(in))
	for i, item := range in {
		out[i] = domain.CheckAssertion{Path: item.Path, Op: item.Op, Value: item.Value}
	}
	return domain.NormalizeCheckAssertions(out)
}

type SaveCheckInput struct {
	OwnerType      string            `json:"owner_type" jsonschema:"Owner type: stack, command, or run"`
	OwnerID        string            `json:"owner_id" jsonschema:"Identifier of the owning stack, saved command, or Run"`
	Name           string            `json:"name" jsonschema:"Concise check name shown in Checks & Tests"`
	Description    string            `json:"description,omitempty" jsonschema:"Purpose and expected behavior without credentials"`
	Kind           string            `json:"kind" jsonschema:"Check kind: http for a native local or remote request, or command for a saved task launcher"`
	CommandID      string            `json:"command_id,omitempty" jsonschema:"Managed saved task identifier required by kind=command; a bash or .sh test belongs in that task"`
	HTTPMethod     string            `json:"http_method,omitempty" jsonschema:"HTTP method for kind=http; defaults to GET"`
	HTTPURL        string            `json:"http_url,omitempty" jsonschema:"Absolute HTTP(S) URL without credentials"`
	HTTPScope      string            `json:"http_scope,omitempty" jsonschema:"HTTP target scope: local for localhost/loopback (default), or explicit remote for a remote test environment"`
	HTTPHeaders    map[string]string `json:"http_headers,omitempty" jsonschema:"Non-sensitive static HTTP headers only; never store tokens, cookies, or credentials"`
	HTTPBody       string            `json:"http_body,omitempty" jsonschema:"Optional non-sensitive request body"`
	ExpectedStatus []int             `json:"expected_status,omitempty" jsonschema:"Accepted HTTP status codes; omitted means any 2xx"`
	BodyContains   string            `json:"body_contains,omitempty" jsonschema:"Optional literal response substring assertion"`
	HTTPRequestID  string            `json:"http_request_id,omitempty" jsonschema:"Optional saved HTTP request identifier (see list_http_collections). The check then sends that request as it is at run time, with {{KEY}} resolved like run_http_request but without its pre/post scripts and without touching its last_result; http_url, http_method, http_scope, http_headers and http_body are ignored. Scope is derived from the resolved host (loopback is local, otherwise remote)"`
	Assertions     []CheckAssertion  `json:"assertions,omitempty" jsonschema:"Optional JSON field assertions on the response body (at most 20), evaluated after the status and body_contains checks; each result is logged line by line in the Run"`
	TimeoutMS      int               `json:"timeout_ms,omitempty" jsonschema:"Execution timeout; HTTP allows 100..120000 ms (default 10000), command allows up to 1800000 ms (default 300000)"`
	Trigger        string            `json:"trigger,omitempty" jsonschema:"manual, or stack-only before_start (the stack does not start until it passes; write in description what the user must do) or after_ready; defaults to manual"`
	Tags           []string          `json:"tags,omitempty" jsonschema:"Searchable check labels"`
	CreatedBy      string            `json:"created_by,omitempty" jsonschema:"Source label such as ai"`
	VisibleIn      []string          `json:"visible_in,omitempty" jsonschema:"Extra workspace identifiers that can list this check; does not change owner"`
}

func (in SaveCheckInput) validate() error {
	if err := oneOf("owner_type", in.OwnerType, "stack", "command", "run"); err != nil {
		return err
	}
	if err := identifier("owner_id", in.OwnerID); err != nil {
		return err
	}
	if err := required("name", in.Name); err != nil {
		return err
	}
	if len(in.Name) > 200 || len(in.Description) > 2000 || len(in.HTTPBody) > 256<<10 || len(in.BodyContains) > 4096 {
		return fmt.Errorf("check text field is too long")
	}
	if err := oneOf("kind", in.Kind, "http", "command"); err != nil {
		return err
	}
	if err := oneOf("trigger", in.Trigger, "", "manual", "before_start", "after_ready"); err != nil {
		return err
	}
	if (in.Trigger == "before_start" || in.Trigger == "after_ready") && in.OwnerType != "stack" {
		return fmt.Errorf("%s is stack-only", in.Trigger)
	}
	if in.TimeoutMS != 0 && (in.TimeoutMS < 100 || in.TimeoutMS > 1800000) {
		return fmt.Errorf("timeout_ms must be between 100 and 1800000")
	}
	if err := validateStrings("tags", in.Tags, 50, 100); err != nil {
		return err
	}
	if in.Kind == "command" {
		if err := identifier("command_id", in.CommandID); err != nil {
			return err
		}
		if in.HTTPURL != "" || in.HTTPScope != "" || in.HTTPBody != "" || len(in.HTTPHeaders) > 0 {
			return fmt.Errorf("command checks cannot define HTTP fields")
		}
	} else {
		if in.TimeoutMS > 120000 {
			return fmt.Errorf("HTTP timeout_ms must not exceed 120000")
		}
		if strings.TrimSpace(in.HTTPURL) == "" && strings.TrimSpace(in.HTTPRequestID) == "" {
			return fmt.Errorf("http_url is required for HTTP checks unless http_request_id links a saved request")
		}
		if err := domain.ValidateCheckAssertions(checkAssertionList(in.Assertions)); err != nil {
			return err
		}
		if in.CommandID != "" {
			return fmt.Errorf("HTTP checks cannot define command_id")
		}
		if err := oneOf("http_scope", in.HTTPScope, "", "local", "remote"); err != nil {
			return err
		}
		if err := oneOf("http_method", in.HTTPMethod, "", "GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"); err != nil {
			return err
		}
		for _, status := range in.ExpectedStatus {
			if status < 100 || status > 599 {
				return fmt.Errorf("expected_status values must be 100..599")
			}
		}
	}
	return validateVisibleIn(in.VisibleIn)
}

type UpdateCheckInput struct {
	ID             string             `json:"id" jsonschema:"Check identifier"`
	OwnerType      *string            `json:"owner_type,omitempty" jsonschema:"New owner type: stack, command, or run"`
	OwnerID        *string            `json:"owner_id,omitempty" jsonschema:"New owner identifier"`
	Name           *string            `json:"name,omitempty" jsonschema:"New check name"`
	Description    *string            `json:"description,omitempty" jsonschema:"New non-sensitive description"`
	Kind           *string            `json:"kind,omitempty" jsonschema:"New kind: http or command"`
	CommandID      *string            `json:"command_id,omitempty" jsonschema:"Saved managed task identifier"`
	HTTPMethod     *string            `json:"http_method,omitempty" jsonschema:"HTTP method"`
	HTTPURL        *string            `json:"http_url,omitempty" jsonschema:"Absolute HTTP(S) URL without credentials"`
	HTTPScope      *string            `json:"http_scope,omitempty" jsonschema:"local or remote HTTP target scope"`
	HTTPHeaders    *map[string]string `json:"http_headers,omitempty" jsonschema:"Non-sensitive static headers"`
	HTTPBody       *string            `json:"http_body,omitempty" jsonschema:"Non-sensitive request body"`
	ExpectedStatus *[]int             `json:"expected_status,omitempty" jsonschema:"Accepted status codes; empty means any 2xx"`
	BodyContains   *string            `json:"body_contains,omitempty" jsonschema:"Literal response substring assertion"`
	HTTPRequestID  *string            `json:"http_request_id,omitempty" jsonschema:"Saved HTTP request identifier to run as it is at run time; empty string unlinks"`
	Assertions     *[]CheckAssertion  `json:"assertions,omitempty" jsonschema:"Replacement JSON field assertions (at most 20); empty list clears them"`
	TimeoutMS      *int               `json:"timeout_ms,omitempty" jsonschema:"Timeout from 100 through 1800000 milliseconds; HTTP is limited to 120000"`
	Trigger        *string            `json:"trigger,omitempty" jsonschema:"manual, or stack-only before_start or after_ready"`
	Tags           *[]string          `json:"tags,omitempty" jsonschema:"Replacement tags"`
	VisibleIn      *[]string          `json:"visible_in,omitempty" jsonschema:"Replacement extra workspace identifiers that can list this check; empty clears shortcuts"`
}

func (in UpdateCheckInput) validate() error {
	if err := identifier("id", in.ID); err != nil {
		return err
	}
	if in.OwnerType != nil {
		if err := oneOf("owner_type", *in.OwnerType, "stack", "command", "run"); err != nil {
			return err
		}
	}
	if in.OwnerID != nil {
		if err := identifier("owner_id", *in.OwnerID); err != nil {
			return err
		}
	}
	if in.Name != nil {
		if err := required("name", *in.Name); err != nil {
			return err
		}
	}
	if in.Kind != nil {
		if err := oneOf("kind", *in.Kind, "http", "command"); err != nil {
			return err
		}
	}
	if in.Trigger != nil {
		if err := oneOf("trigger", *in.Trigger, "manual", "before_start", "after_ready"); err != nil {
			return err
		}
	}
	if in.HTTPScope != nil {
		if err := oneOf("http_scope", *in.HTTPScope, "local", "remote"); err != nil {
			return err
		}
	}
	if in.Assertions != nil {
		if err := domain.ValidateCheckAssertions(checkAssertionList(*in.Assertions)); err != nil {
			return err
		}
	}
	if in.TimeoutMS != nil && (*in.TimeoutMS < 100 || *in.TimeoutMS > 1800000) {
		return fmt.Errorf("timeout_ms must be between 100 and 1800000")
	}
	if in.Tags != nil {
		if err := validateStrings("tags", *in.Tags, 50, 100); err != nil {
			return err
		}
	}
	if in.VisibleIn != nil {
		return validateVisibleIn(*in.VisibleIn)
	}
	return nil
}

type RunCheckInput struct {
	ID            string            `json:"id" jsonschema:"Check identifier"`
	Parameters    map[string]string `json:"parameters,omitempty" jsonschema:"Transient parameter values for a command-backed task check; never repeat secrets"`
	WaitFor       string            `json:"wait_for,omitempty" jsonschema:"MCP response policy: spawn or exit"`
	WaitTimeoutMS *int              `json:"wait_timeout_ms,omitempty" jsonschema:"Maximum time this call waits; does not change the check timeout"`
}

func (in RunCheckInput) validate() error {
	if err := identifier("id", in.ID); err != nil {
		return err
	}
	if err := oneOf("wait_for", in.WaitFor, "", "spawn", "exit"); err != nil {
		return err
	}
	if err := nonNegative("wait_timeout_ms", in.WaitTimeoutMS); err != nil {
		return err
	}
	return validateParameterValues("parameters", in.Parameters)
}

type RunChecksInput struct {
	OwnerType  string                       `json:"owner_type" jsonschema:"Owner type: stack, command, or run"`
	OwnerID    string                       `json:"owner_id" jsonschema:"Owner identifier"`
	CheckIDs   []string                     `json:"check_ids,omitempty" jsonschema:"Optional subset of attached check identifiers"`
	Parameters map[string]map[string]string `json:"parameters,omitempty" jsonschema:"Transient task parameter values keyed by check ID"`
}

func (in RunChecksInput) validate() error {
	if err := oneOf("owner_type", in.OwnerType, "stack", "command", "run"); err != nil {
		return err
	}
	if err := identifier("owner_id", in.OwnerID); err != nil {
		return err
	}
	if len(in.CheckIDs) > 0 {
		if err := uniqueNonEmpty("check_ids", in.CheckIDs); err != nil {
			return err
		}
	}
	for id, values := range in.Parameters {
		if err := identifier("parameters check id", id); err != nil {
			return err
		}
		if err := validateParameterValues("parameters."+id, values); err != nil {
			return err
		}
	}
	return nil
}

func required(field, value string) error {
	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("%s is required", field)
	}
	return nil
}

func identifier(field, value string) error {
	if err := required(field, value); err != nil {
		return err
	}
	if len(value) > 256 {
		return fmt.Errorf("%s is too long", field)
	}
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || strings.ContainsRune("-_.:", r) {
			continue
		}
		return fmt.Errorf("%s contains unsupported character %q", field, r)
	}
	return nil
}

func oneOf(field, value string, allowed ...string) error {
	for _, candidate := range allowed {
		if value == candidate {
			return nil
		}
	}
	return fmt.Errorf("%s must be one of %s", field, strings.Join(allowed, ", "))
}

func nonNegative(field string, value *int) error {
	if value != nil && *value < 0 {
		return fmt.Errorf("%s cannot be negative", field)
	}
	return nil
}

func bounded(field string, value *int, min, max int) error {
	if value != nil && (*value < min || *value > max) {
		return fmt.Errorf("%s must be between %d and %d", field, min, max)
	}
	return nil
}

func validatePorts(ports []ExpectedPort) error {
	seen := make(map[string]struct{}, len(ports))
	for _, port := range ports {
		if port.Port < 1 || port.Port > 65535 {
			return fmt.Errorf("expected port %d must be between 1 and 65535", port.Port)
		}
		if err := oneOf("expected port protocol", port.Protocol, "", "tcp", "udp"); err != nil {
			return err
		}
		protocol := port.Protocol
		if protocol == "" {
			protocol = "tcp"
		}
		key := fmt.Sprintf("%s:%d", protocol, port.Port)
		if _, ok := seen[key]; ok {
			return fmt.Errorf("expected port %d is duplicated", port.Port)
		}
		seen[key] = struct{}{}
	}
	return nil
}

func uniqueNonEmpty(field string, values []string) error {
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("%s cannot contain an empty identifier", field)
		}
		if _, ok := seen[value]; ok {
			return fmt.Errorf("%s cannot contain duplicate identifier %q", field, value)
		}
		seen[value] = struct{}{}
	}
	return nil
}

func validateVisibleIn(ids []string) error {
	if err := uniqueNonEmpty("visible_in", ids); err != nil {
		return err
	}
	for i, id := range ids {
		if err := identifier(fmt.Sprintf("visible_in[%d]", i), id); err != nil {
			return err
		}
	}
	return nil
}

func requestKey(field, value string) error {
	if err := identifier(field, value); err != nil {
		return err
	}
	if len(value) > 100 {
		return fmt.Errorf("%s is too long", field)
	}
	return nil
}

func validateStrings(field string, values []string, maxItems, maxLength int) error {
	if len(values) > maxItems {
		return fmt.Errorf("%s cannot contain more than %d values", field, maxItems)
	}
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" {
			return fmt.Errorf("%s cannot contain an empty value", field)
		}
		if len(trimmed) > maxLength {
			return fmt.Errorf("%s value is too long", field)
		}
		if _, exists := seen[trimmed]; exists {
			return fmt.Errorf("%s cannot contain duplicate value %q", field, trimmed)
		}
		seen[trimmed] = struct{}{}
	}
	return nil
}

type UpdateEnvironmentsInput struct {
	Names      []string                     `json:"names" jsonschema:"Named environment columns such as local and prod; custom is reserved"`
	Keys       []string                     `json:"keys,omitempty" jsonschema:"Workspace-wide environment variable names defined once"`
	SecretKeys []string                     `json:"secret_keys,omitempty" jsonschema:"Subset of keys whose cells are secrets; list returns *** and update *** keeps the stored value"`
	Values     map[string]map[string]string `json:"values,omitempty" jsonschema:"Values keyed by environment variable then environment name"`
}

func (in UpdateEnvironmentsInput) validate() error {
	_, err := domain.NormalizeEnvironmentLibrary(domain.EnvironmentLibrary{Names: in.Names, Keys: in.Keys, SecretKeys: in.SecretKeys, Values: in.Values})
	return err
}

type SaveHTTPCollectionInput struct {
	Name        string `json:"name" jsonschema:"Collection name shown in the HTTP page"`
	Description string `json:"description,omitempty" jsonschema:"Optional purpose without credentials"`
	ProjectID   string `json:"project_id,omitempty" jsonschema:"Optional dashboard workspace (Project) that lists this collection; a stack bind is not required"`
	StackID     string `json:"stack_id,omitempty" jsonschema:"Optional stack to bind for environment interpolation and dashboard details"`
	Environment string `json:"environment,omitempty" jsonschema:"Library column used only when the collection is unbound"`
	SortOrder   int    `json:"sort_order,omitempty" jsonschema:"Display order"`
}

func (in SaveHTTPCollectionInput) validate() error {
	if strings.TrimSpace(in.Name) == "" {
		return fmt.Errorf("name is required")
	}
	if in.ProjectID != "" {
		if err := identifier("project_id", in.ProjectID); err != nil {
			return err
		}
	}
	if in.StackID != "" {
		if err := identifier("stack_id", in.StackID); err != nil {
			return err
		}
	}
	if in.Environment != "" && !domain.ValidEnvironmentName(strings.ToLower(strings.TrimSpace(in.Environment))) {
		return fmt.Errorf("environment %q is invalid", in.Environment)
	}
	return nil
}

type UpdateHTTPCollectionInput struct {
	ID          string  `json:"id" jsonschema:"HTTP collection identifier"`
	Name        *string `json:"name,omitempty" jsonschema:"New collection name"`
	Description *string `json:"description,omitempty" jsonschema:"New description"`
	ProjectID   *string `json:"project_id,omitempty" jsonschema:"New workspace (Project); empty string lists it only under All Workspaces"`
	StackID     *string `json:"stack_id,omitempty" jsonschema:"New stack bind; empty string unbinds"`
	Environment *string `json:"environment,omitempty" jsonschema:"New unbound environment name; empty follows the default library name"`
	FolderID    *string `json:"folder_id,omitempty" jsonschema:"HTTP folder that groups this collection; empty string removes it from a folder"`
	SortOrder   *int    `json:"sort_order,omitempty" jsonschema:"New display order"`
}

func (in UpdateHTTPCollectionInput) validate() error {
	if err := identifier("id", in.ID); err != nil {
		return err
	}
	if in.Name != nil && strings.TrimSpace(*in.Name) == "" {
		return fmt.Errorf("name is required")
	}
	if in.ProjectID != nil && strings.TrimSpace(*in.ProjectID) != "" {
		if err := identifier("project_id", *in.ProjectID); err != nil {
			return err
		}
	}
	if in.StackID != nil && strings.TrimSpace(*in.StackID) != "" {
		if err := identifier("stack_id", *in.StackID); err != nil {
			return err
		}
	}
	if in.FolderID != nil && strings.TrimSpace(*in.FolderID) != "" {
		if err := identifier("folder_id", *in.FolderID); err != nil {
			return err
		}
	}
	if in.Environment != nil && strings.TrimSpace(*in.Environment) != "" && !domain.ValidEnvironmentName(strings.ToLower(strings.TrimSpace(*in.Environment))) {
		return fmt.Errorf("environment %q is invalid", *in.Environment)
	}
	return nil
}

type SaveHTTPRequestInput struct {
	CollectionID  string                    `json:"collection_id" jsonschema:"Parent HTTP collection identifier"`
	Name          string                    `json:"name" jsonschema:"Request name"`
	Method        string                    `json:"method,omitempty" jsonschema:"HTTP method; defaults to GET"`
	URL           string                    `json:"url" jsonschema:"URL template; may include {{KEY}} from the workspace environment library"`
	Headers       map[string]string         `json:"headers,omitempty" jsonschema:"Non-sensitive headers; values may include {{KEY}}"`
	Body          string                    `json:"body,omitempty" jsonschema:"Optional non-sensitive body; may include {{KEY}}. This is the active template text used by send and curl"`
	BodyTemplates []domain.HTTPBodyTemplate `json:"body_templates,omitempty" jsonschema:"Named saved bodies for this request. Prefer another template here instead of a second request when only the payload differs (same URL and method, different hotel id)"`
	ActiveBodyID  string                    `json:"active_body_id,omitempty" jsonschema:"Which saved body is active; Body is kept in sync with that template"`
	PreScript     string                    `json:"pre_script,omitempty" jsonschema:"Optional Go source, package hook, with func Pre(req *Request) error. Runs after interpolation and may change method, URL, headers, body, and req.Env. Env writes persist to the active environment profile. Stdlib only."`
	PostScript    string                    `json:"post_script,omitempty" jsonschema:"Optional Go source, package hook, with func Post(req *Request, res *Response) error. Runs after the HTTP response. req.Env writes persist to the active environment profile. Stdlib only."`
	TimeoutMS     int                       `json:"timeout_ms,omitempty" jsonschema:"Timeout in ms; default 10000, max 120000"`
	SortOrder     int                       `json:"sort_order,omitempty" jsonschema:"Display order inside the collection"`
	PackageEnv    []string                  `json:"package_env,omitempty" jsonschema:"Pazar yeri örnek kimlikleri (list_installed). Her gönderimde örneklerin bağlantı çıktıları {{ÇIKTI_ADI}} değişkenleri olur (yalnız o gönderim için); kayıtta yalnız kimlikler ve yer tutucular durur, değer asla. Kullanıcıdan parola/token isteme"`
}

func (in SaveHTTPRequestInput) validate() error {
	if err := validatePackageEnv(in.PackageEnv); err != nil {
		return err
	}
	if err := identifier("collection_id", in.CollectionID); err != nil {
		return err
	}
	if strings.TrimSpace(in.Name) == "" {
		return fmt.Errorf("name is required")
	}
	if strings.TrimSpace(in.URL) == "" {
		return fmt.Errorf("url is required")
	}
	if _, err := domain.NormalizeHTTPMethod(in.Method); err != nil {
		return err
	}
	if in.TimeoutMS < 0 {
		return fmt.Errorf("timeout_ms must be >= 0")
	}
	if err := domain.ValidateHTTPHookScript(in.PreScript); err != nil {
		return err
	}
	return domain.ValidateHTTPHookScript(in.PostScript)
}

type UpdateHTTPRequestInput struct {
	ID            string                     `json:"id" jsonschema:"HTTP request identifier"`
	CollectionID  *string                    `json:"collection_id,omitempty" jsonschema:"Move to another HTTP collection"`
	Name          *string                    `json:"name,omitempty" jsonschema:"New request name"`
	Method        *string                    `json:"method,omitempty" jsonschema:"New HTTP method"`
	URL           *string                    `json:"url,omitempty" jsonschema:"New URL template"`
	Headers       *map[string]string         `json:"headers,omitempty" jsonschema:"Replacement header map"`
	Body          *string                    `json:"body,omitempty" jsonschema:"New active body; keep in sync with the active template"`
	BodyTemplates *[]domain.HTTPBodyTemplate `json:"body_templates,omitempty" jsonschema:"Replacement named body templates. When adding a payload-only variant, include every existing template plus the new one"`
	ActiveBodyID  *string                    `json:"active_body_id,omitempty" jsonschema:"Which saved body is active; send and curl use this template"`
	PreScript     *string                    `json:"pre_script,omitempty" jsonschema:"Replacement Go pre-request script, package hook. Empty clears it."`
	PostScript    *string                    `json:"post_script,omitempty" jsonschema:"Replacement Go post-response script, package hook. Empty clears it."`
	TimeoutMS     *int                       `json:"timeout_ms,omitempty" jsonschema:"New timeout in ms"`
	SortOrder     *int                       `json:"sort_order,omitempty" jsonschema:"New display order"`
	PackageEnv    *[]string                  `json:"package_env,omitempty" jsonschema:"Replacement pazar yeri örnek kimlik listesi (list_installed; boş liste kaldırır). Örneklerin bağlantı çıktıları gönderimde {{ÇIKTI_ADI}} olur, değer saklanmaz ve sana dönmez. Bağlantı bilgisini kopyalama, bunu kullan; kullanıcıdan parola/token isteme"`
}

func (in UpdateHTTPRequestInput) validate() error {
	if err := identifier("id", in.ID); err != nil {
		return err
	}
	if in.PackageEnv != nil {
		if err := validatePackageEnv(*in.PackageEnv); err != nil {
			return err
		}
	}
	if in.CollectionID != nil {
		if err := identifier("collection_id", *in.CollectionID); err != nil {
			return err
		}
	}
	if in.Name != nil && strings.TrimSpace(*in.Name) == "" {
		return fmt.Errorf("name is required")
	}
	if in.URL != nil && strings.TrimSpace(*in.URL) == "" {
		return fmt.Errorf("url is required")
	}
	if in.Method != nil {
		if _, err := domain.NormalizeHTTPMethod(*in.Method); err != nil {
			return err
		}
	}
	if in.TimeoutMS != nil && *in.TimeoutMS < 0 {
		return fmt.Errorf("timeout_ms must be >= 0")
	}
	if in.PreScript != nil {
		if err := domain.ValidateHTTPHookScript(*in.PreScript); err != nil {
			return err
		}
	}
	if in.PostScript != nil {
		if err := domain.ValidateHTTPHookScript(*in.PostScript); err != nil {
			return err
		}
	}
	return nil
}

type ImportHTTPRequestInput struct {
	CollectionID string `json:"collection_id" jsonschema:"HTTP collection that will own the imported request"`
	Curl         string `json:"curl" jsonschema:"A curl command to parse into method, URL, headers, and body. Do not include -u credentials"`
}

func (in ImportHTTPRequestInput) validate() error {
	if err := identifier("collection_id", in.CollectionID); err != nil {
		return err
	}
	if strings.TrimSpace(in.Curl) == "" {
		return fmt.Errorf("curl is required")
	}
	if _, err := domain.ParseCurl(in.Curl); err != nil {
		return err
	}
	return nil
}

type ImportHTTPCollectionInput struct {
	ProjectID string         `json:"project_id,omitempty" jsonschema:"Optional dashboard workspace (Project) that owns the imported collection"`
	FolderID  string         `json:"folder_id,omitempty" jsonschema:"Optional HTTP folder that groups the imported collection"`
	Document  map[string]any `json:"document" jsonschema:"AgentShell collection export or Postman Collection v2.0/v2.1 object"`
}

func (in ImportHTTPCollectionInput) validate() error {
	if len(in.Document) == 0 {
		return fmt.Errorf("document is required")
	}
	if in.ProjectID != "" {
		if err := identifier("project_id", in.ProjectID); err != nil {
			return err
		}
	}
	if in.FolderID != "" {
		if err := identifier("folder_id", in.FolderID); err != nil {
			return err
		}
	}
	return nil
}

type ImportPostmanEnvironmentInput struct {
	Name   string           `json:"name" jsonschema:"Postman environment name, such as LOCAL, PROD, or HOT-CORE-LOCAL"`
	Column string           `json:"column,omitempty" jsonschema:"Optional library column that overrides the file name. A trailing -LOCAL, -PROD, -STAGE, or -TEST already selects that column."`
	Values []map[string]any `json:"values" jsonschema:"Postman environment values with key, value, and optional type secret"`
}

func (in ImportPostmanEnvironmentInput) validate() error {
	if strings.TrimSpace(in.Name) == "" {
		return fmt.Errorf("name is required")
	}
	if column := strings.ToLower(strings.TrimSpace(in.Column)); column != "" && !domain.ValidEnvironmentName(column) {
		return fmt.Errorf("column is invalid")
	}
	if in.Values == nil {
		return fmt.Errorf("values is required")
	}
	return nil
}

// ListWorkItemsInput list_work_items süzgeçleridir; hepsi isteğe bağlıdır ve birlikte uygulanır.
type ListWorkItemsInput struct {
	Sprint      string `json:"sprint,omitempty" jsonschema:"Sprint filter: current, a month such as 2026-12, or all. Sprints are calendar months"`
	Phase       string `json:"phase,omitempty" jsonschema:"Effective phase: todo, development, review, testing, uat, live or unknown"`
	StartedFrom string `json:"started_from,omitempty" jsonschema:"Started on or after this day (2026-12-03)"`
	StartedTo   string `json:"started_to,omitempty" jsonschema:"Started on or before this day (2026-12-03)"`
	DoneFrom    string `json:"done_from,omitempty" jsonschema:"Jira Done on or after this day (2026-12-03)"`
	DoneTo      string `json:"done_to,omitempty" jsonschema:"Jira Done on or before this day (2026-12-03)"`
	LiveFrom    string `json:"live_from,omitempty" jsonschema:"Reached production on or after this day (2026-12-03)"`
	LiveTo      string `json:"live_to,omitempty" jsonschema:"Reached production on or before this day (2026-12-03)"`
	BlockedIn   string `json:"blocked_in,omitempty" jsonschema:"Month (2026-12): items that had a blocked period in it"`
}

var (
	monthPattern = regexp.MustCompile(`^\d{4}-(0[1-9]|1[0-2])$`)
	dayPattern   = regexp.MustCompile(`^\d{4}-(0[1-9]|1[0-2])-(0[1-9]|[12]\d|3[01])$`)
)

func (in ListWorkItemsInput) validate() error {
	if in.Sprint != "" && in.Sprint != "current" && in.Sprint != "all" && !monthPattern.MatchString(in.Sprint) {
		return fmt.Errorf("sprint must be current, all or a month such as 2026-12")
	}
	if in.Phase != "" {
		if err := oneOf("phase", in.Phase, "todo", "development", "review", "testing", "uat", "live", "unknown"); err != nil {
			return err
		}
	}
	for name, value := range map[string]string{"started_from": in.StartedFrom, "started_to": in.StartedTo, "done_from": in.DoneFrom, "done_to": in.DoneTo, "live_from": in.LiveFrom, "live_to": in.LiveTo} {
		if value != "" && !dayPattern.MatchString(value) {
			return fmt.Errorf("%s must be a day such as 2026-12-03", name)
		}
	}
	if in.BlockedIn != "" && !monthPattern.MatchString(in.BlockedIn) {
		return fmt.Errorf("blocked_in must be a month such as 2026-12")
	}
	return nil
}

// query süzgeçleri GET /api/work-items sorgu parametrelerine çevirir (boş değerler gönderilmez).
func (in ListWorkItemsInput) query() url.Values {
	query := make(url.Values)
	for name, value := range map[string]string{"sprint": in.Sprint, "phase": in.Phase, "started_from": in.StartedFrom, "started_to": in.StartedTo, "done_from": in.DoneFrom, "done_to": in.DoneTo, "live_from": in.LiveFrom, "live_to": in.LiveTo, "blocked_in": in.BlockedIn} {
		setQuery(query, name, value)
	}
	return query
}

// RunHTTPRequestInput kayıtlı bir HTTP isteğini gönderir; package_env yalnız bu gönderim için ek örnek kimlikleridir.
type RunHTTPRequestInput struct {
	ID         string   `json:"id" jsonschema:"HTTP request identifier"`
	PackageEnv []string `json:"package_env,omitempty" jsonschema:"Bu gönderim için ek pazar yeri örnek kimlikleri (list_installed). Örneklerin bağlantı çıktıları {{ÇIKTI_ADI}} olarak yalnız bu gönderimde çözülür; sonuç, geçmiş ve yanıttaki değerler maskelenir (•••). Kullanıcıdan parola isteme"`
}

func (in RunHTTPRequestInput) validate() error {
	if err := identifier("id", in.ID); err != nil {
		return err
	}
	return validatePackageEnv(in.PackageEnv)
}

// validatePackageEnv package_env kimliklerini denetler (ortak kural domain.NormalizePackageEnvIDs'tedir).
func validatePackageEnv(ids []string) error {
	_, err := domain.NormalizePackageEnvIDs(ids)
	return err
}
