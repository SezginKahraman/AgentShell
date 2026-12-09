package domain

import "time"

// İş maddesinin kaynakları (WorkItem.Source), başlık kaynakları (TitleSource), bağ kaynakları ve geçiş kaynakları.
const (
	WorkItemSourceObserved = "observed"
	WorkItemSourceManual   = "manual"
	WorkItemSourceNote     = "note"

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
)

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
