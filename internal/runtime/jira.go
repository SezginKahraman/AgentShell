package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/agents"
	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/store"
	"github.com/agentshell/agentshell/internal/workitems"
)

// transitionMapTTL bir jira_get_transitions yanıtının hatırlandığı süredir: jira_transition_issue yalnız geçiş kimliğini taşır,
// hedef durumun adı daha önceki bir jira_get_transitions yanıtındadır.
const transitionMapTTL = time.Hour

type rememberedTransitions struct {
	at   time.Time
	byID map[string]workitems.JiraStatus
}

// jiraToolName MCP araç adından (mcp__<sunucu>__<araç>) araç kısmını döner; sunucu adında "jira" geçmiyorsa boş.
func jiraToolName(toolName string) string {
	rest, ok := strings.CutPrefix(toolName, "mcp__")
	if !ok {
		return ""
	}
	i := strings.LastIndex(rest, "__")
	if i < 0 || !strings.Contains(strings.ToLower(rest[:i]), "jira") {
		return ""
	}
	return rest[i+2:]
}

func shortSessionID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// lookupTransition konuşmanın o issue için hatırladığı geçiş eşlemesinden geçiş kimliğinin hedef durumunu bulur; eşleme bir saatten
// eskiyse ya da kimlik yoksa false döner.
func (a *agentIngest) lookupTransition(sessionID, issueKey, transitionID string, now time.Time) (workitems.JiraStatus, bool) {
	a.linkMu.Lock()
	remembered, ok := a.transitionMaps[sessionID][issueKey]
	a.linkMu.Unlock()
	if !ok || now.Sub(remembered.at) >= transitionMapTTL {
		return workitems.JiraStatus{}, false
	}
	status, found := remembered.byID[transitionID]
	return status, found
}

// observeJira takipteki bir konuşmanın kendi Jira araç çağrılarından (sunucu adında "jira" geçen herhangi bir MCP sunucusu) madde
// verisini gözler: jira_get_issue maddeyi ve üstünü günceller, jira_search yalnız işlerin türünü öğretir, jira_get_transitions geçiş eşlemesini bir saat hatırlar,
// başarılı jira_transition_issue bir geçiş yazar. Yalnız anahtar, özet, durum, kategori, tür ve üst anahtar okunur; kişisel alanlar
// ve yorumlar ayrıştırıcıya hiç girmez. Anlaşılmayan ya da hatalı yanıtlar hiçbir şey saklamaz. cls geçiş olayının özetini ve refs'ini
// zenginleştirmek için güncellenebilir.
func (a *agentIngest) observeJira(ctx context.Context, sessionID string, h agents.HookInput, cls *agents.Classification, at time.Time) {
	tool := jiraToolName(h.ToolName)
	if tool == "" || h.HookEventName != "PostToolUse" {
		return
	}
	switch {
	case strings.HasSuffix(tool, "get_issue"):
		issue, ok := workitems.ParseJiraIssue(h.ToolResponse)
		if !ok {
			return
		}
		a.recordJiraRead(sessionID, issue.Key, at)
		setJiraKey(cls, issue.Key)
		types := map[string]string{issue.Key: issue.IssueType}
		if issue.Parent != nil {
			types[issue.Parent.Key] = issue.Parent.IssueType
		}
		a.learnIssueTypes(ctx, types)
		parentKey := ""
		if issue.Parent != nil {
			parentKey = issue.Parent.Key
			a.upsertObserved(ctx, issue.Parent.Key, issue.Parent.Summary, issue.Parent.Status, issue.Parent.StatusCategory, issue.Parent.IssueType, "", at)
		}
		a.upsertObserved(ctx, issue.Key, issue.Summary, issue.Status, issue.StatusCategory, issue.IssueType, parentKey, at)
	case strings.HasSuffix(tool, "search"):
		a.learnIssueTypes(ctx, workitems.ParseJiraSearchTypes(h.ToolResponse))
	case strings.HasSuffix(tool, "get_transitions"):
		var input struct {
			IssueKey string `json:"issue_key"`
		}
		_ = json.Unmarshal(h.ToolInput, &input)
		byID := workitems.ParseJiraTransitions(h.ToolResponse)
		input.IssueKey = normalizeWorkItemKey(input.IssueKey)
		if !ValidWorkItemKey(input.IssueKey) || len(byID) == 0 {
			return
		}
		a.linkMu.Lock()
		if a.transitionMaps[sessionID] == nil {
			a.transitionMaps[sessionID] = map[string]rememberedTransitions{}
		}
		a.transitionMaps[sessionID][input.IssueKey] = rememberedTransitions{at: at, byID: byID}
		a.linkMu.Unlock()
	case strings.HasSuffix(tool, "transition_issue"):
		if cls.Kind == domain.EventKindJiraTransition && cls.OK {
			a.observeTransition(ctx, sessionID, h, cls, at)
		}
	}
}

// learnIssueTypes okunan işlerin türünü saklar (Jira linkleri epik, task ve hatayı bununla ayırır); bozuk anahtar yazılmaz.
func (a *agentIngest) learnIssueTypes(ctx context.Context, types map[string]string) {
	valid := map[string]string{}
	for key, issueType := range types {
		if key = normalizeWorkItemKey(key); ValidWorkItemKey(key) {
			valid[key] = issueType
		}
	}
	_ = a.m.store.SetJiraIssueTypes(ctx, valid)
}

// upsertObserved gözlenen bir maddeyi yazar. Başlık önceliği elle > not > gözlenen'dir: gözlenen özet yalnız boş ya da gözlenen
// başlığı doldurur. Durum değiştiyse (ve önceki durum biliniyorsa) gözlenen bir geçiş yazılır (actor boş: bu konuşmanın yaptığı değil),
// status_changed_at güncellenir. Verilmeyen alanlar (ör. üst anahtar) var olan değeri korur; not/elle kaynaklı satırın kaynağı değişmez.
func (a *agentIngest) upsertObserved(ctx context.Context, key, summary, status, category, issueType, parentKey string, at time.Time) {
	// Anahtar araç yanıtından gelir (ajan girdisi): biçimi bozuksa madde yazılmaz, bozuk üst anahtar yok sayılır.
	key, parentKey = normalizeWorkItemKey(key), normalizeWorkItemKey(parentKey)
	if !ValidWorkItemKey(key) {
		return
	}
	if parentKey != "" && !ValidWorkItemKey(parentKey) {
		parentKey = ""
	}
	st := a.m.store
	item, err := st.WorkItem(ctx, key)
	switch {
	case errors.Is(err, store.ErrNotFound):
		item = domain.WorkItem{Key: key, Source: domain.WorkItemSourceObserved}
	case err != nil:
		return
	}
	previousStatus := item.Status
	// Başlık önceliği: elle > gözlenen. Gözlenen başlık, elle yazılmamış her başlığın (boş, gözlenen ya da eski veritabanından kalan not başlığı) yerine geçer.
	if summary != "" && item.TitleSource != domain.WorkItemTitleManual {
		item.Title, item.TitleSource = summary, domain.WorkItemTitleObserved
	}
	if issueType != "" {
		item.IssueType = issueType
	}
	if parentKey != "" {
		item.ParentKey = parentKey
	}
	if status != "" {
		if status != previousStatus {
			if previousStatus != "" {
				_ = st.InsertWorkItemTransition(ctx, &domain.WorkItemTransition{Key: key, At: at, FromStatus: previousStatus, ToStatus: status, Source: domain.TransitionSourceObserved})
			}
			item.StatusChangedAt = at
			item.StatusCategory = category
		} else if category != "" {
			item.StatusCategory = category
		}
		item.Status = status
	}
	item.UpdatedAt = time.Time{}
	_ = st.UpsertWorkItem(ctx, &item)
}

// observeTransition başarılı bir jira_transition_issue çağrısını kaydeder: geçiş, konuşmanın kısa kimliğiyle (actor) ve hedef durum
// hatırlanan eşlemede varsa onunla yazılır (yoksa hedef boş: "bilinmeyen"); hedef biliniyorsa maddenin durumu da güncellenir.
func (a *agentIngest) observeTransition(ctx context.Context, sessionID string, h agents.HookInput, cls *agents.Classification, at time.Time) {
	var input struct {
		IssueKey     string `json:"issue_key"`
		TransitionID string `json:"transition_id"`
	}
	_ = json.Unmarshal(h.ToolInput, &input)
	input.IssueKey = normalizeWorkItemKey(input.IssueKey)
	if !ValidWorkItemKey(input.IssueKey) {
		return // bozuk ya da boş anahtar: madde, geçiş satırı ve kanıt oluşmaz
	}
	st := a.m.store
	_ = st.EnsureWorkItem(ctx, input.IssueKey, domain.WorkItemSourceObserved)
	item, err := st.WorkItem(ctx, input.IssueKey)
	if err != nil {
		return
	}
	target, known := a.lookupTransition(sessionID, input.IssueKey, input.TransitionID, at)
	_ = st.InsertWorkItemTransition(ctx, &domain.WorkItemTransition{
		Key: input.IssueKey, At: at, FromStatus: item.Status, ToStatus: target.Name, Actor: shortSessionID(sessionID), Source: domain.TransitionSourceObserved,
	})
	a.recordJiraRead(sessionID, input.IssueKey, at)
	setJiraKey(cls, input.IssueKey)
	if !known {
		return
	}
	from := item.Status
	if target.Name != item.Status {
		item.StatusChangedAt = at
	}
	item.Status = target.Name
	item.StatusCategory = target.Category
	item.UpdatedAt = time.Time{}
	_ = st.UpsertWorkItem(ctx, &item)
	cls.Refs["to"] = target.Name
	if from != "" {
		cls.Refs["from"] = from
		cls.Summary = "Jira: " + from + " → " + target.Name
	} else {
		cls.Summary = "Jira: " + input.IssueKey + " → " + target.Name
	}
}

// setJiraKey okunan ya da geçişi yapılan anahtarı olayın refs'ine yazar (jira_key): okuma kanıtı süreç belleğinde kaybolmasın,
// yeniden başlatınca olaylardan kurulabilsin (bkz. ensureEvidence).
func setJiraKey(cls *agents.Classification, key string) {
	key = normalizeWorkItemKey(key)
	if !ValidWorkItemKey(key) {
		return // bozuk anahtar kalıcı olaya yazılmaz
	}
	if cls.Refs == nil {
		cls.Refs = map[string]any{}
	}
	cls.Refs["jira_key"] = key
}
