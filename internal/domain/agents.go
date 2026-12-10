package domain

import "time"

// Ajan oturumunun durumları. Durum, oturumdaki son hook olayından türetilir;
// stale ve dormant sessizlikten hesaplanır (bkz. EffectiveAgentState).
const (
	AgentWorking       = "working"
	AgentNeedsApproval = "needs_approval"
	AgentYourTurn      = "your_turn"
	AgentEnded         = "ended"
	AgentStale         = "stale"
	AgentDormant       = "dormant"
)

// Olay türleri: Kind alanı, ham hook olayından çıkarılan anlamlı iş adımını söyler.
const (
	EventKindActivity       = "activity"
	EventKindEnvUp          = "env_up"
	EventKindTestRun        = "test_run"
	EventKindBrowserTest    = "browser_test"
	EventKindCommit         = "commit"
	EventKindPush           = "push"
	EventKindMR             = "mr"
	EventKindPipeline       = "pipeline"
	EventKindTag            = "tag"
	EventKindDeploy         = "deploy"
	EventKindJiraTransition = "jira_transition"
	EventKindItemUpdate     = "item_update"
	// EventKindPermissionMode sohbetin izin kipi değişti ("İzin modu: Plan"); mesaj metni taşımaz.
	EventKindPermissionMode = "permission_mode"
)

const (
	// AgentStaleAfter çalışıyor görünen oturumun bu kadar sessizlikten sonra takılmış sayıldığı süredir.
	AgentStaleAfter = 30 * time.Minute
	// AgentDormantAfter bitmemiş oturumun bu kadar sessizlikten sonra uykuda sayıldığı süredir.
	AgentDormantAfter = 24 * time.Hour
)

// AgentSession bir kodlama ajanı oturumudur (ör. bir Claude Code oturumu).
type AgentSession struct {
	ID             string     `json:"id"`
	Client         string     `json:"client"`
	Title          string     `json:"title"`
	TitleSource    string     `json:"title_source,omitempty"`
	Cwd            string     `json:"cwd,omitempty"`
	RepoRoot       string     `json:"repo_root,omitempty"`
	Branch         string     `json:"branch,omitempty"`
	Worktree       bool       `json:"worktree"`
	Model          string     `json:"model,omitempty"`
	State          string     `json:"state"`
	StateSince     time.Time  `json:"state_since"`
	StartedAt      time.Time  `json:"started_at"`
	LastEventAt    time.Time  `json:"last_event_at"`
	EndedAt        *time.Time `json:"ended_at,omitempty"`
	EndReason      string     `json:"end_reason,omitempty"`
	TranscriptPath string     `json:"-"`
	WorkItem       string     `json:"work_item,omitempty"`
	// Tracked oturumun kullanıcı tarafından takibe alındığını söyler; takipsiz oturumun olayları saklanmaz.
	// Takip öncesinde yazılmış satırlar takipte sayılır.
	// WebRun oturumun AgentShell'in çalıştırdığı bir sohbet olduğunu söyler (panelden başlatıldı ya da panelden devam ettirildi); konuşma dosyası bu yüzden okunabilir.
	WebRun bool `json:"web_run"`
	// PermissionMode panelden seçilen izin kipidir (default, acceptEdits, plan); boşsa varsayılan. Sonraki süreç başlatmada --permission-mode olarak geçer.
	PermissionMode string             `json:"permission_mode,omitempty"`
	Tracked        bool               `json:"tracked"`
	TrackedAt      *time.Time         `json:"tracked_at,omitempty"`
	UntrackedAt    *time.Time         `json:"untracked_at,omitempty"`
	Repos          []AgentSessionRepo `json:"repos,omitempty"`
	Subagents      []AgentSubagent    `json:"subagents,omitempty"`
}

// AgentSessionRepo oturumun dokunduğu bir repoyu ve o andaki dalı tutar.
type AgentSessionRepo struct {
	RepoRoot   string    `json:"repo_root"`
	Branch     string    `json:"branch,omitempty"`
	Worktree   bool      `json:"worktree"`
	LastSeenAt time.Time `json:"last_seen_at"`
	// WroteAt konuşmanın bu repoda en son YAZDIĞI andır (dosya düzenleme, commit, push gibi); yalnız okunan repoda nildir.
	// İş maddesi bağı yalnız yazılan reponun dalından ve worktree klasöründen türetilir.
	WroteAt *time.Time `json:"wrote_at,omitempty"`
}

// AgentSubagent oturumun başlattığı bir alt ajandır.
type AgentSubagent struct {
	AgentID   string     `json:"agent_id"`
	AgentType string     `json:"agent_type,omitempty"`
	StartedAt time.Time  `json:"started_at"`
	StoppedAt *time.Time `json:"stopped_at,omitempty"`
	ToolCount int        `json:"tool_count"`
}

// AgentEvent oturumun zaman çizelgesindeki tek kayıttır. Refs, olaya özgü bağlantıları
// (commit SHA, MR numarası, run id vb.) serbest biçimde taşır.
type AgentEvent struct {
	ID         string         `json:"id"`
	SessionID  string         `json:"session_id"`
	AgentID    string         `json:"agent_id,omitempty"`
	At         time.Time      `json:"at"`
	HookEvent  string         `json:"hook_event,omitempty"`
	ToolName   string         `json:"tool_name,omitempty"`
	MCPServer  string         `json:"mcp_server,omitempty"`
	OK         bool           `json:"ok"`
	DurationMS int64          `json:"duration_ms,omitempty"`
	Kind       string         `json:"kind"`
	Summary    string         `json:"summary,omitempty"`
	Refs       map[string]any `json:"refs,omitempty"`
	WorkItem   string         `json:"work_item,omitempty"`
}

// EffectiveAgentState kayıtlı durumu sessizliğe göre düzeltir: bitmemiş oturum 24 saat sessizse dormant,
// working oturum 30 dakika sessizse stale; aksi hâlde kayıtlı durum olduğu gibi döner.
func EffectiveAgentState(s AgentSession, now time.Time) string {
	silent := now.Sub(s.LastEventAt)
	if s.State != AgentEnded && silent >= AgentDormantAfter {
		return AgentDormant
	}
	if s.State == AgentWorking && silent >= AgentStaleAfter {
		return AgentStale
	}
	return s.State
}

// PermissionModeLabel izin kipinin kullanıcıya gösterilen Türkçe adıdır (default, acceptEdits, plan).
func PermissionModeLabel(mode string) string {
	switch mode {
	case "acceptEdits":
		return "Düzenlemeleri kabul et"
	case "plan":
		return "Plan"
	case "auto":
		return "Otomatik"
	case "dontAsk":
		return "Yalnız izinliler"
	default:
		return "Varsayılan"
	}
}
