package domain

import "time"

// İş maddesinin kaynakları (WorkItem.Source), başlık kaynakları (TitleSource), bağ kaynakları ve geçiş kaynakları.
const (
	WorkItemSourceObserved = "observed"
	WorkItemSourceManual   = "manual"
	WorkItemSourceNote     = "note"
	// WorkItemSourceImported notlardan içe aktarılan maddedir.
	WorkItemSourceImported = "imported"

	WorkItemTitleNote     = "note"
	WorkItemTitleObserved = "observed"
	WorkItemTitleManual   = "manual"

	WorkItemCategoryTodo       = "todo"
	WorkItemCategoryInProgress = "in_progress"
	WorkItemCategoryDone       = "done"

	LinkSourceExplicit = "explicit"
	LinkSourceTitle    = "title"
	LinkSourceBranch   = "branch"
	LinkSourceWorktree = "worktree"
	LinkSourceCommit   = "commit"
	LinkSourceMention  = "mention"

	TransitionSourceObserved = "observed"
	TransitionSourceManual   = "manual"

	// Madde kaydı güncellemesinin kaynağı (WorkItemUpdate.Source).
	UpdateSourceAgent  = "agent"
	UpdateSourceUser   = "user"
	UpdateSourceImport = "import"

	// Link türleri (WorkItemRef.Kind).
	RefKindJira    = "jira"
	RefKindMR      = "mr"
	RefKindBuild   = "build"
	RefKindEnv     = "env"
	RefKindSnippet = "snippet"
	RefKindDoc     = "doc"
	RefKindOther   = "other"
)

// WorkItemRefKinds geçerli link türleridir; tanınmayan tür "other" sayılır.
var WorkItemRefKinds = []string{RefKindJira, RefKindMR, RefKindBuild, RefKindEnv, RefKindSnippet, RefKindDoc, RefKindOther}

// WorkItem tahtadaki bir iş maddesidir (Jira anahtarıyla). Not klasöründeki dosyadan, bir konuşmanın bağlandığı
// anahtardan ya da elle oluşur. InNotes ve NoteName'i yalnız notlar tarayıcısı değiştirir.
type WorkItem struct {
	Key            string `json:"key"`
	Title          string `json:"title"`
	TitleSource    string `json:"title_source,omitempty"`
	Status         string `json:"status,omitempty"`
	StatusCategory string `json:"status_category,omitempty"`
	IssueType      string `json:"issue_type,omitempty"`
	ParentKey      string `json:"parent_key,omitempty"`
	Priority       string `json:"priority,omitempty"`
	Blocked        bool   `json:"blocked"`
	BlockedReason  string `json:"blocked_reason,omitempty"`
	Hidden         bool   `json:"hidden"`
	InNotes        bool   `json:"in_notes"`
	NoteName       string `json:"note_name,omitempty"`
	Source         string `json:"source"`
	// Madde kaydı alanları (Markdown olabilir): Durum, Sıradaki, Kim blokluyor, Açık konular, Ayrıntılar.
	StatusNote string `json:"status_note,omitempty"`
	NextStep   string `json:"next_step,omitempty"`
	BlockedBy  string `json:"blocked_by,omitempty"`
	OpenPoints string `json:"open_points,omitempty"`
	Details    string `json:"details,omitempty"`
	// StatusChangedAt durumun son değiştiği an; bilinmiyorsa sıfır değerdir.
	StatusChangedAt time.Time `json:"status_changed_at,omitempty"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// WorkItemLink bir konuşmanın bir iş maddesine bağlı olduğu zaman aralığıdır. To nil iken bağ açıktır;
// bir oturumun en çok bir açık bağı olur.
type WorkItemLink struct {
	ID        int64      `json:"id"`
	SessionID string     `json:"session_id"`
	Key       string     `json:"key"`
	Source    string     `json:"source"`
	From      time.Time  `json:"from"`
	To        *time.Time `json:"to,omitempty"`
}

// WorkItemTransition bir maddenin durum geçişidir (zaman çizelgesinin mavi satırları ve faz çubuğu bundan beslenir).
// Actor geçişi yapan konuşmanın kısa kimliğidir, yoksa boştur.
type WorkItemTransition struct {
	ID         int64     `json:"id"`
	Key        string    `json:"key"`
	At         time.Time `json:"at"`
	FromStatus string    `json:"from_status,omitempty"`
	ToStatus   string    `json:"to_status"`
	Actor      string    `json:"actor,omitempty"`
	Source     string    `json:"source"`
}

// WorkItemRef bir maddenin bir linkidir (Jira, MR, build, ortam, snippet, doküman ya da yerel yol). (Key, URL) tekildir.
// SessionID linki ekleyen konuşmadır; kullanıcı eklediyse boştur.
type WorkItemRef struct {
	Key       string    `json:"key"`
	URL       string    `json:"url"`
	Label     string    `json:"label,omitempty"`
	Kind      string    `json:"kind"`
	Note      string    `json:"note,omitempty"`
	AddedAt   time.Time `json:"added_at"`
	SessionID string    `json:"session_id,omitempty"`
}

// WorkItemFieldChange bir alanın önceki ve sonraki değeridir (her değer 300 karaktere kesilir).
type WorkItemFieldChange struct {
	Field  string `json:"field"`
	Before string `json:"before"`
	After  string `json:"after"`
}

// WorkItemUpdate madde kaydındaki bir değişikliğin zaman çizelgesi satırıdır; yalnız bir şey değişen yazımlar satır bırakır.
type WorkItemUpdate struct {
	ID        int64                 `json:"id"`
	Key       string                `json:"key"`
	At        time.Time             `json:"at"`
	SessionID string                `json:"session_id,omitempty"`
	Source    string                `json:"source"`
	Changes   []WorkItemFieldChange `json:"changes"`
	Summary   string                `json:"summary"`
}

// WorkItemRecordPatch madde kaydına uygulanacak değişikliktir: nil alanlara dokunulmaz, boş metin alanı temizler.
// AddRefs aynı URL'yi güncelleyerek ekler, RemoveRefs URL ile siler.
type WorkItemRecordPatch struct {
	Title         *string
	StatusNote    *string
	NextStep      *string
	Blocked       *bool
	BlockedReason *string
	BlockedBy     *string
	OpenPoints    *string
	Details       *string
	AddRefs       []WorkItemRef
	RemoveRefs    []string
}
