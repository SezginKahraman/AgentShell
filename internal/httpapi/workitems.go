package httpapi

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/events"
	runtimepkg "github.com/agentshell/agentshell/internal/runtime"
	"github.com/agentshell/agentshell/internal/store"
	"github.com/agentshell/agentshell/internal/workitems"
)

const (
	timelineDefault = 50
	timelineMax     = 200
	// detailUpdates madde sayfasının döndüğü son güncelleme sayısıdır; daha eskisi zaman çizelgesinden okunur.
	detailUpdates = 20
)

// workItemAgentView bir konuşmayı kısa kimliğiyle birlikte sunar (panel kısa kimliği satırda gösterir).
type workItemAgentView struct {
	agentView
	ShortID string `json:"short_id"`
}

func newWorkItemAgentView(session domain.AgentSession, now time.Time) workItemAgentView {
	return workItemAgentView{agentView: newAgentView(session, now), ShortID: shortID(session.ID)}
}

func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// boardConversation tahta satırındaki bir konuşma noktasıdır. ChildKey konuşma üst maddenin altına toplanmış bir çocuk maddeye bağlıysa o anahtardır.
type boardConversation struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	ShortID  string `json:"short_id"`
	State    string `json:"state"`
	Color    int    `json:"color"`
	ChildKey string `json:"child_key,omitempty"`
}

type boardMilestone struct {
	At      time.Time `json:"at"`
	Summary string    `json:"summary"`
	Kind    string    `json:"kind"`
	OK      bool      `json:"ok"`
}

type boardItem struct {
	Key           string   `json:"key"`
	Title         string   `json:"title"`
	Status        string   `json:"status"`
	Phase         string   `json:"phase"`
	IssueType     string   `json:"issue_type,omitempty"`
	ParentKey     string   `json:"parent_key,omitempty"`
	Children      []string `json:"children"`
	Blocked       bool     `json:"blocked"`
	BlockedReason string   `json:"blocked_reason,omitempty"`
	URL           string   `json:"url,omitempty"`
	// StatusNote maddenin Durum alanının ilk satırıdır; BlockedBy Kim blokluyor alanıdır (Bloklu grubunda gösterilir).
	StatusNote    string              `json:"status_note,omitempty"`
	BlockedBy     string              `json:"blocked_by,omitempty"`
	LastMilestone *boardMilestone     `json:"last_milestone"`
	Conversations []boardConversation `json:"conversations"`
	WaitingReason string              `json:"waiting_reason,omitempty"`
	QuietSince    *time.Time          `json:"quiet_since,omitempty"`
}

type boardGroup struct {
	ID    string      `json:"id"`
	Label string      `json:"label"`
	Items []boardItem `json:"items"`
}

type boardResponse struct {
	Groups   []boardGroup        `json:"groups"`
	Unlinked []workItemAgentView `json:"unlinked"`
	// WaitingCount kenar çubuğu rozetidir: bekleme nedeni olan kart sayısı.
	WaitingCount int `json:"waiting_count"`
	// NotesImported notlardan içe aktarma tamamlandıysa true'dur (arayüz "Notlardan içe al" düğmesini gizler).
	NotesImported bool `json:"notes_imported"`
}

// workItemURL şablondaki {key}'i değiştirir; şablon boşsa boş döner.
func workItemURL(template, key string) string {
	if template == "" {
		return ""
	}
	return strings.ReplaceAll(template, "{key}", key)
}

// projectRoot project_id süzgecinin kökünü döner; "" kök tanımsız demektir (hiçbir konuşma eşleşmez, agentList ile aynı).
func (s *Server) projectRoot(ctx context.Context, projectID string) (string, error) {
	project, err := s.store.Project(ctx, projectID)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(project.RootPath) == "" {
		return "", nil
	}
	return filepath.Clean(project.RootPath), nil
}

// workItemsAPI /api/work-items yollarını sunar: pano, madde oluşturma, tek madde, zaman çizelgesi, elle düzenleme ve MCP köprüsünün ajan güncellemesi.
func (s *Server) workItemsAPI(w http.ResponseWriter, r *http.Request, rest []string) {
	switch {
	case len(rest) == 0 && r.Method == http.MethodPost:
		s.workItemCreate(w, r)
	case len(rest) == 0:
		if r.Method != http.MethodGet {
			method(w)
			return
		}
		s.workItemBoard(w, r)
	case len(rest) == 1 && rest[0] == "import-notes":
		if r.Method != http.MethodPost {
			method(w)
			return
		}
		s.workItemImportNotes(w, r)
	case len(rest) == 2 && rest[1] == "agent-update":
		if r.Method != http.MethodPost {
			method(w)
			return
		}
		s.workItemAgentUpdate(w, r, rest[0])
	case len(rest) == 1 && r.Method == http.MethodPut:
		s.workItemPatch(w, r, rest[0])
	case len(rest) == 1:
		if r.Method != http.MethodGet {
			method(w)
			return
		}
		s.workItemDetail(w, r, rest[0])
	case len(rest) == 2 && rest[1] == "timeline":
		if r.Method != http.MethodGet {
			method(w)
			return
		}
		s.workItemTimeline(w, r, rest[0])
	default:
		writeError(w, http.StatusNotFound, "not found")
	}
}

// workItemBoard GET /api/work-items: tahta üyeliğini workitems.Board ile hesaplar, çocukları üst kartın altına toplar ve kartların
// konuşmalarını, son milestone'unu ve bekleme nedenini ekler. Madde ya da konuşma başına sorgu yoktur (bkz. store.WorkBoardSnapshot).
func (s *Server) workItemBoard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	now := time.Now()
	root, filtered := "", r.URL.Query().Has("project_id")
	if filtered {
		var err error
		if root, err = s.projectRoot(ctx, r.URL.Query().Get("project_id")); err != nil {
			fail(w, err)
			return
		}
	}
	snap, err := s.store.WorkBoardSnapshot(ctx, now)
	if err != nil {
		fail(w, err)
		return
	}
	template := snap.URLTemplate

	sessions := make(map[string]domain.AgentSession, len(snap.Sessions))
	for _, session := range snap.Sessions {
		sessions[session.ID] = session
	}
	linked := map[string]bool{}
	sessionsByKey := map[string][]domain.AgentSession{}
	for _, link := range snap.OpenLinks {
		session, ok := sessions[link.SessionID]
		if !ok {
			continue
		}
		linked[session.ID] = true
		sessionsByKey[link.Key] = append(sessionsByKey[link.Key], session)
	}

	entries := workitems.BoardFor(now, snap.Items, snap.Active, !snap.NotesImported)
	top, childKeys, _ := workitems.RollUp(entries)
	groups := make([]boardGroup, len(workitems.Groups))
	groupIndex := map[string]int{}
	for i, g := range workitems.Groups {
		groups[i] = boardGroup{ID: g.ID, Label: g.Label, Items: []boardItem{}}
		groupIndex[g.ID] = i
	}
	waitingCount := 0
	for _, entry := range top {
		keys := append([]string{entry.Item.Key}, childKeys[entry.Item.Key]...)
		item := boardItem{
			Key: entry.Item.Key, Title: entry.Item.Title, Status: entry.Item.Status, Phase: string(entry.Phase), IssueType: entry.Item.IssueType,
			ParentKey: entry.Item.ParentKey, Children: append([]string{}, childKeys[entry.Item.Key]...), Blocked: entry.Blocked,
			BlockedReason: entry.Item.BlockedReason, URL: workItemURL(template, entry.Item.Key), Conversations: []boardConversation{},
			StatusNote: firstLine(entry.Item.StatusNote), BlockedBy: entry.Item.BlockedBy,
		}
		var facts []workitems.ConversationFact
		inProject := false
		seen := map[string]bool{}
		for _, key := range keys {
			for _, session := range sessionsByKey[key] {
				if seen[session.ID] {
					continue
				}
				seen[session.ID] = true
				facts = append(facts, workitems.ConversationFact{State: domain.EffectiveAgentState(session, now), LastEventAt: session.LastEventAt})
				inProject = inProject || agentInProject(session, root)
				if session.State == domain.AgentEnded {
					continue
				}
				view := boardConversation{ID: session.ID, Title: session.Title, ShortID: shortID(session.ID), State: domain.EffectiveAgentState(session, now), Color: agentColor(session.ID)}
				if key != entry.Item.Key {
					view.ChildKey = key
				}
				item.Conversations = append(item.Conversations, view)
			}
		}
		if filtered && !inProject {
			continue
		}
		var lastDeploy, lastTest *bool
		var latestDeploy, latestTest time.Time
		for _, key := range keys {
			if e, ok := snap.LastMilestones[key]; ok && (item.LastMilestone == nil || e.At.After(item.LastMilestone.At)) {
				item.LastMilestone = &boardMilestone{At: e.At, Summary: e.Summary, Kind: e.Kind, OK: e.OK}
			}
			if e, ok := snap.LastResults[key][domain.EventKindDeploy]; ok && e.At.After(latestDeploy) {
				latestDeploy, lastDeploy = e.At, boolRef(e.OK)
			}
			if e, ok := snap.LastResults[key][domain.EventKindTestRun]; ok && e.At.After(latestTest) {
				latestTest, lastTest = e.At, boolRef(e.OK)
			}
		}
		sort.SliceStable(item.Conversations, func(i, j int) bool {
			return sessions[item.Conversations[i].ID].LastEventAt.After(sessions[item.Conversations[j].ID].LastEventAt)
		})
		wait := workitems.WaitingFor(workitems.WaitInput{
			Now: now, Completed: entry.Completed, Blocked: entry.Blocked, BlockedReason: entry.Item.BlockedReason,
			Conversations: facts, LastDeployOK: lastDeploy, LastTestOK: lastTest,
		})
		if wait.Reason != "" {
			item.WaitingReason = wait.Reason
			waitingCount++
		}
		if !wait.QuietSince.IsZero() {
			quiet := wait.QuietSince
			item.QuietSince = &quiet
		}
		group := groupIndex[workitems.GroupOf(entry)]
		groups[group].Items = append(groups[group].Items, item)
	}

	unlinked := []workItemAgentView{}
	for _, session := range snap.Sessions {
		if linked[session.ID] || session.State == domain.AgentEnded || (filtered && !agentInProject(session, root)) {
			continue
		}
		unlinked = append(unlinked, newWorkItemAgentView(session, now))
	}
	writeJSON(w, http.StatusOK, boardResponse{Groups: groups, Unlinked: unlinked, WaitingCount: waitingCount, NotesImported: snap.NotesImported})
}

func boolRef(v bool) *bool { return &v }

// firstLine metnin ilk dolu satırını döner (tahta kartı Durum'un yalnız ilk satırını gösterir).
func firstLine(text string) string {
	for _, line := range strings.Split(text, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

type workItemView struct {
	domain.WorkItem
	Phase      string `json:"phase"`
	PhaseLabel string `json:"phase_label"`
	URL        string `json:"url,omitempty"`
}

type phaseDurationView struct {
	Phase   string `json:"phase"`
	Label   string `json:"label"`
	Seconds int64  `json:"seconds"`
	Current bool   `json:"current"`
}

// itemConversationView maddeye (ya da toplanan çocuklarına) hiç bağlanmış bir konuşmadır; Links o konuşmanın bu anahtarlardaki bütün bağ aralıklarıdır.
// Konuşmanın takip durumu Agent.tracked, durumu Agent.effective_state alanındadır.
type itemConversationView struct {
	Links []domain.WorkItemLink `json:"links"`
	Agent workItemAgentView     `json:"agent"`
}

// workItemDetail GET /api/work-items/{key}: madde, çocukları, maddeye hiç bağlanmış her konuşma (alt ajanlar ve dalla; bitmiş ve takipsizler dahil) ve faz süreleri.
func (s *Server) workItemDetail(w http.ResponseWriter, r *http.Request, key string) {
	s.writeWorkItemDetail(w, r, key, http.StatusOK)
}

// writeWorkItemDetail maddenin sayfa verisini verilen durum koduyla yazar (oluşturmada 201).
func (s *Server) writeWorkItemDetail(w http.ResponseWriter, r *http.Request, key string, status int) {
	ctx := r.Context()
	now := time.Now()
	item, err := s.store.WorkItem(ctx, key)
	if err != nil {
		fail(w, err)
		return
	}
	children, err := s.store.WorkItemChildKeys(ctx, key)
	if err != nil {
		fail(w, err)
		return
	}
	keys := append([]string{key}, children...)
	links, err := s.store.WorkItemsLinks(ctx, keys)
	if err != nil {
		fail(w, err)
		return
	}
	transitions, err := s.store.WorkItemTransitions(ctx, key)
	if err != nil {
		fail(w, err)
		return
	}
	results, err := s.store.WorkItemLastResults(ctx, keys)
	if err != nil {
		fail(w, err)
		return
	}

	// Takip bayrağı yalnız kaydı kapatır, geçmişi gizlemez: maddeye hiç bağlanmış her konuşma (bitmiş ve takipsiz olanlar dahil) listelenir.
	// Bekleme hesabına yalnız takipteki ve bağı hâlâ açık konuşmalar girer (tahtayla aynı).
	byID := map[string]*itemConversationView{}
	var order []string
	var facts []workitems.ConversationFact
	factSeen := map[string]bool{}
	for _, link := range links {
		view, ok := byID[link.SessionID]
		if !ok {
			session, loadErr := s.store.AgentSession(ctx, link.SessionID)
			if loadErr != nil {
				continue // oturum satırı silinmiş
			}
			view = &itemConversationView{Agent: newWorkItemAgentView(session, now)}
			byID[link.SessionID] = view
			order = append(order, link.SessionID)
		}
		view.Links = append(view.Links, link)
		if link.To == nil && view.Agent.Tracked && !factSeen[link.SessionID] {
			factSeen[link.SessionID] = true
			facts = append(facts, workitems.ConversationFact{State: view.Agent.EffectiveState, LastEventAt: view.Agent.LastEventAt})
		}
	}
	conversations := make([]itemConversationView, 0, len(order))
	for _, id := range order {
		conversations = append(conversations, *byID[id])
	}
	// Etkin olanlar (bitmemiş) önce, sonra son olay zamanına göre yeniden eskiye.
	sort.SliceStable(conversations, func(i, j int) bool {
		a, b := conversations[i].Agent, conversations[j].Agent
		if endedA, endedB := a.EffectiveState == domain.AgentEnded, b.EffectiveState == domain.AgentEnded; endedA != endedB {
			return !endedA
		}
		return a.LastEventAt.After(b.LastEventAt)
	})

	phase := workitems.PhaseOf(item.Status, item.StatusCategory)
	durations := []phaseDurationView{}
	for _, span := range workitems.PhaseDurations(item.Status, item.StatusCategory, transitions, now) {
		durations = append(durations, phaseDurationView{Phase: string(span.Phase), Label: span.Phase.Label(), Seconds: span.Seconds, Current: span.Current})
	}
	var lastDeploy, lastTest *bool
	var latestDeploy, latestTest time.Time
	for _, k := range keys {
		if e, ok := results[k][domain.EventKindDeploy]; ok && e.At.After(latestDeploy) {
			latestDeploy, lastDeploy = e.At, boolRef(e.OK)
		}
		if e, ok := results[k][domain.EventKindTestRun]; ok && e.At.After(latestTest) {
			latestTest, lastTest = e.At, boolRef(e.OK)
		}
	}
	wait := workitems.WaitingFor(workitems.WaitInput{
		Now: now, Completed: phase == workitems.PhaseLive, Blocked: item.Blocked, BlockedReason: item.BlockedReason,
		Conversations: facts, LastDeployOK: lastDeploy, LastTestOK: lastTest,
	})
	refs, err := s.store.WorkItemRefs(ctx, key)
	if err != nil {
		fail(w, err)
		return
	}
	updates, err := s.store.WorkItemUpdates(ctx, key, time.Time{}, detailUpdates)
	if err != nil {
		fail(w, err)
		return
	}
	response := map[string]any{
		"item":     workItemView{WorkItem: item, Phase: string(phase), PhaseLabel: phase.Label(), URL: workItemURL(s.store.WorkItemURLTemplate(ctx), key)},
		"children": children, "conversations": conversations, "phase_durations": durations, "waiting_reason": wait.Reason,
		"record": recordOf(item), "refs": refs, "updates": updates,
	}
	if !wait.QuietSince.IsZero() {
		response["quiet_since"] = wait.QuietSince
	}
	writeJSON(w, status, response)
}

// workItemTimeline GET /api/work-items/{key}/timeline: maddenin ve çocuklarının olayları ile geçişleri, yeniden eskiye, imleçli sayfalar.
// session bir konuşmaya, milestones=1 yalnız milestone olaylarına ve geçişlere daraltır.
func (s *Server) workItemTimeline(w http.ResponseWriter, r *http.Request, key string) {
	ctx := r.Context()
	if _, err := s.store.WorkItem(ctx, key); err != nil {
		fail(w, err)
		return
	}
	children, err := s.store.WorkItemChildKeys(ctx, key)
	if err != nil {
		fail(w, err)
		return
	}
	query := r.URL.Query()
	limit, _ := strconv.Atoi(query.Get("limit"))
	if limit <= 0 {
		limit = timelineDefault
	}
	if limit > timelineMax {
		limit = timelineMax
	}
	milestones := query.Get("milestones")
	entries, next, err := s.store.WorkItemTimeline(ctx, store.TimelineQuery{
		Keys: append([]string{key}, children...), SessionID: query.Get("session"), MilestonesOnly: milestones == "1" || milestones == "true",
		Cursor: query.Get("cursor"), Limit: limit,
	})
	if errors.Is(err, store.ErrInvalidCursor) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": s.timelineEntries(ctx, entries), "next_cursor": next})
}

// timelineSession bir güncelleme satırını yazan konuşmanın kimliği, başlığı ve rengidir.
type timelineSession struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Color int    `json:"color"`
}

// timelineUpdateEntry madde kaydı güncellemesinin zaman çizelgesi satırıdır; session konuşma yoksa (kullanıcı, içe aktarma, bilinmeyen sohbet) null'dır.
type timelineUpdateEntry struct {
	Type    string                       `json:"type"`
	ID      string                       `json:"id"`
	At      time.Time                    `json:"at"`
	Session *timelineSession             `json:"session"`
	Source  string                       `json:"source"`
	Summary string                       `json:"summary"`
	Changes []domain.WorkItemFieldChange `json:"changes"`
}

// timelineEntries olay ve geçiş satırlarını olduğu gibi, güncelleme satırlarını konuşma bilgisiyle (başlık, renk) sunar.
func (s *Server) timelineEntries(ctx context.Context, entries []store.TimelineEntry) []any {
	titles := map[string]*timelineSession{}
	out := make([]any, 0, len(entries))
	for _, entry := range entries {
		if entry.Type != store.TimelineUpdate || entry.Update == nil {
			out = append(out, entry)
			continue
		}
		update := entry.Update
		var session *timelineSession
		if update.SessionID != "" {
			var ok bool
			if session, ok = titles[update.SessionID]; !ok {
				session = &timelineSession{ID: update.SessionID, Color: agentColor(update.SessionID)}
				if loaded, err := s.store.AgentSession(ctx, update.SessionID); err == nil {
					session.Title = loaded.Title
				}
				titles[update.SessionID] = session
			}
		}
		out = append(out, timelineUpdateEntry{Type: store.TimelineUpdate, ID: entry.ID, At: entry.At, Session: session, Source: update.Source, Summary: update.Summary, Changes: update.Changes})
	}
	return out
}

// recordRef bir linkin istekteki biçimidir; session_id istekle verilemez (konuşmayı sunucu yazar).
type recordRef struct {
	URL   string `json:"url"`
	Label string `json:"label"`
	Kind  string `json:"kind"`
	Note  string `json:"note"`
}

// recordFields madde kaydını değiştiren istek alanlarıdır; nil alana dokunulmaz, boş metin alanı temizler.
type recordFields struct {
	Title         *string     `json:"title"`
	StatusNote    *string     `json:"status_note"`
	NextStep      *string     `json:"next_step"`
	Blocked       *bool       `json:"blocked"`
	BlockedReason *string     `json:"blocked_reason"`
	BlockedBy     *string     `json:"blocked_by"`
	OpenPoints    *string     `json:"open_points"`
	Details       *string     `json:"details"`
	AddRefs       []recordRef `json:"add_refs"`
	RemoveRefs    []string    `json:"remove_refs"`
}

func (f recordFields) patch() domain.WorkItemRecordPatch {
	patch := domain.WorkItemRecordPatch{
		Title: f.Title, StatusNote: f.StatusNote, NextStep: f.NextStep, Blocked: f.Blocked, BlockedReason: f.BlockedReason,
		BlockedBy: f.BlockedBy, OpenPoints: f.OpenPoints, Details: f.Details, RemoveRefs: f.RemoveRefs,
	}
	for _, ref := range f.AddRefs {
		patch.AddRefs = append(patch.AddRefs, domain.WorkItemRef{URL: ref.URL, Label: ref.Label, Kind: ref.Kind, Note: ref.Note})
	}
	return patch
}

// recordOf maddenin kayıt alanlarını (Durum, Sıradaki, Kim blokluyor, Açık konular, Ayrıntılar) boş olsalar da sunar.
func recordOf(item domain.WorkItem) map[string]string {
	return map[string]string{"status_note": item.StatusNote, "next_step": item.NextStep, "blocked_by": item.BlockedBy, "open_points": item.OpenPoints, "details": item.Details}
}

func (s *Server) publishWorkItem(key string) {
	s.bus.Publish(events.Event{Type: "agent", Data: map[string]any{"session_ids": []string{}, "work_items": []string{key}}})
}

// workItemPatch PUT /api/work-items/{key}: kullanıcının madde kaydını (başlık, durum, sıradaki, blokaj, açık konular, ayrıntılar, linkler) ve
// gizleme bayrağını düzenler. Yazım kaynağı her zaman "user"dır ve konuşma kimliği alınmaz. Başlık verilirse title_source manual olur; boş başlık 400.
func (s *Server) workItemPatch(w http.ResponseWriter, r *http.Request, key string) {
	var input struct {
		recordFields
		Hidden *bool `json:"hidden"`
	}
	if !decode(w, r, &input) {
		return
	}
	ctx := r.Context()
	if _, err := s.store.WorkItem(ctx, key); err != nil {
		fail(w, err)
		return
	}
	if input.Title != nil && strings.TrimSpace(*input.Title) == "" {
		writeError(w, http.StatusBadRequest, "başlık boş olamaz")
		return
	}
	if input.Hidden != nil {
		if err := s.store.PatchWorkItem(ctx, key, store.WorkItemPatch{Hidden: input.Hidden}); err != nil {
			fail(w, err)
			return
		}
	}
	if _, _, err := s.store.ApplyWorkItemRecord(ctx, key, input.patch(), domain.UpdateSourceUser, "", time.Now()); err != nil {
		fail(w, err)
		return
	}
	s.publishWorkItem(key)
	s.workItemDetail(w, r, key)
}

// workItemAgentUpdate POST /api/work-items/{key}/agent-update: MCP köprüsünün update_work_item çağrısı için ayrı uçtur (PUT kullanıcıya aittir).
// Kaynak "agent", konuşma boştur (sahibi, aynı çağrının PostToolUse olayından çalışma zamanı yazar). Madde yoksa oluşur. Yanıt güncel kaydı,
// linkleri ve update_id'yi (değişiklik olmadıysa 0) taşır.
func (s *Server) workItemAgentUpdate(w http.ResponseWriter, r *http.Request, key string) {
	if !runtimepkg.ValidWorkItemKey(key) {
		writeError(w, http.StatusBadRequest, "madde anahtarı HOT-123 biçiminde olmalı")
		return
	}
	var input recordFields
	if !decode(w, r, &input) {
		return
	}
	ctx := r.Context()
	update, changed, err := s.store.ApplyWorkItemRecord(ctx, key, input.patch(), domain.UpdateSourceAgent, "", time.Now())
	if err != nil {
		fail(w, err)
		return
	}
	item, err := s.store.WorkItem(ctx, key)
	if err != nil {
		fail(w, err)
		return
	}
	refs, err := s.store.WorkItemRefs(ctx, key)
	if err != nil {
		fail(w, err)
		return
	}
	if changed {
		s.publishWorkItem(key)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"key": key, "title": item.Title, "blocked": item.Blocked, "blocked_reason": item.BlockedReason, "record": recordOf(item), "refs": refs,
		"update_id": update.ID, "summary": update.Summary,
	})
}

// workItemCreate POST /api/work-items {key, title}: elle madde oluşturur (kaynak manual). Madde zaten varsa ve gizli değilse 409, gizliyse gizlemeyi kaldırır (200).
func (s *Server) workItemCreate(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Key   string `json:"key"`
		Title string `json:"title"`
	}
	if !decode(w, r, &input) {
		return
	}
	key, title := strings.TrimSpace(input.Key), strings.TrimSpace(input.Title)
	if !runtimepkg.ValidWorkItemKey(key) {
		writeError(w, http.StatusBadRequest, "madde anahtarı HOT-123 biçiminde olmalı")
		return
	}
	if title == "" {
		writeError(w, http.StatusBadRequest, "başlık boş olamaz")
		return
	}
	ctx := r.Context()
	existing, err := s.store.WorkItem(ctx, key)
	switch {
	case err == nil && !existing.Hidden:
		writeError(w, http.StatusConflict, "madde zaten var")
		return
	case err == nil:
		if err = s.store.PatchWorkItem(ctx, key, store.WorkItemPatch{Hidden: boolRef(false)}); err != nil {
			fail(w, err)
			return
		}
		s.publishWorkItem(key)
		s.workItemDetail(w, r, key)
		return
	case !errors.Is(err, store.ErrNotFound):
		fail(w, err)
		return
	}
	if _, _, err = s.store.ApplyWorkItemRecord(ctx, key, domain.WorkItemRecordPatch{Title: &title}, domain.UpdateSourceUser, "", time.Now()); err != nil {
		fail(w, err)
		return
	}
	s.publishWorkItem(key)
	s.writeWorkItemDetail(w, r, key, http.StatusCreated)
}

// agentWorkItem PUT /api/agents/{id}/work-item: konuşmayı bir maddeye açıkça bağlar; key boşsa açık bağı temizler.
// Takipte olmayan konuşma 409 alır (Phase 2: yalnız takipteki konuşmalar katılır).
func (s *Server) agentWorkItem(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPut {
		method(w)
		return
	}
	var input struct {
		Key string `json:"key"`
	}
	if !decode(w, r, &input) {
		return
	}
	session, err := s.store.AgentSession(r.Context(), id)
	if err != nil {
		fail(w, err)
		return
	}
	if !session.Tracked {
		writeError(w, http.StatusConflict, "konuşma takipte değil")
		return
	}
	err = s.manager.SetExplicitWorkItem(r.Context(), id, strings.TrimSpace(input.Key))
	if errors.Is(err, runtimepkg.ErrInvalidWorkItemKey) {
		writeError(w, http.StatusBadRequest, "madde anahtarı HOT-123 biçiminde olmalı")
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	session, err = s.store.AgentSession(r.Context(), id)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, newWorkItemAgentView(session, time.Now()))
}

// importItem içe aktarma önizlemesinin ve sonucunun bir maddesidir. Fields içe aktarmanın dolduracağı alanlardır (dolu alanlar ezilmez).
type importItem struct {
	Key      string   `json:"key"`
	Title    string   `json:"title"`
	Fields   []string `json:"fields"`
	Refs     int      `json:"refs"`
	Warnings []string `json:"warnings"`
	// Changed yalnız onaylı içe aktarmada dolar: madde için bir güncelleme satırı yazıldı mı.
	Changed *bool `json:"changed,omitempty"`
}

// importFields yamadan hangi alanların depodaki duruma göre doldurulacağını ve kaç yeni link ekleneceğini hesaplar (ApplyWorkItemRecord'un içe aktarma kuralı).
func (s *Server) importFields(ctx context.Context, key string, patch domain.WorkItemRecordPatch) ([]string, int, error) {
	current, err := s.store.WorkItem(ctx, key)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, 0, err
	}
	fields := []string{}
	fill := func(name string, value *string, stored string) {
		if value != nil && strings.TrimSpace(*value) != "" && strings.TrimSpace(stored) == "" {
			fields = append(fields, name)
		}
	}
	fill("title", patch.Title, current.Title)
	fill("status_note", patch.StatusNote, current.StatusNote)
	fill("next_step", patch.NextStep, current.NextStep)
	fill("open_points", patch.OpenPoints, current.OpenPoints)
	fill("details", patch.Details, current.Details)
	refs, err := s.store.WorkItemRefs(ctx, key)
	if err != nil {
		return nil, 0, err
	}
	known := map[string]bool{}
	for _, ref := range refs {
		known[ref.URL] = true
	}
	added := 0
	for _, ref := range patch.AddRefs {
		if !known[ref.URL] {
			added++
		}
	}
	if added > 0 {
		fields = append(fields, "refs")
	}
	return fields, added, nil
}

// workItemImportNotes POST /api/work-items/import-notes: not klasöründeki takip notlarını madde kaydına aktarır. {"dry_run": true} yalnız ne aktarılacağını listeler;
// {"confirm": true} kaynak "import" ile uygular (dolu alanlar ezilmez, yeniden çalıştırmak değişiklik üretmez) ve work_notes_import_done ayarını yazar.
// Notlara hiçbir şey yazılmaz. Not klasörü (work_notes_dir ayarı) yoksa 409.
func (s *Server) workItemImportNotes(w http.ResponseWriter, r *http.Request) {
	var input struct {
		DryRun  bool `json:"dry_run"`
		Confirm bool `json:"confirm"`
	}
	if !decode(w, r, &input) {
		return
	}
	if input.DryRun == input.Confirm {
		writeError(w, http.StatusBadRequest, "dry_run ya da confirm'den tam biri verilmeli")
		return
	}
	ctx := r.Context()
	dir := s.store.WorkNotesDir(ctx)
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		writeError(w, http.StatusConflict, "Notlar klasörü bulunamadı: "+dir)
		return
	}
	records, err := workitems.ReadNoteRecords(dir)
	if err != nil {
		fail(w, err)
		return
	}
	items := make([]importItem, 0, len(records))
	for _, record := range records {
		fields, added, fieldsErr := s.importFields(ctx, record.Key, record.Patch)
		if fieldsErr != nil {
			fail(w, fieldsErr)
			return
		}
		item := importItem{Key: record.Key, Fields: fields, Refs: added, Warnings: append([]string{}, record.Warnings...)}
		if record.Patch.Title != nil {
			item.Title = *record.Patch.Title
		}
		if input.Confirm {
			_, changed, applyErr := s.store.ApplyWorkItemRecord(ctx, record.Key, record.Patch, domain.UpdateSourceImport, "", time.Now())
			if applyErr != nil {
				fail(w, applyErr)
				return
			}
			item.Changed = &changed
		}
		items = append(items, item)
	}
	if !input.Confirm {
		writeJSON(w, http.StatusOK, items)
		return
	}
	if err = s.store.SetWorkNotesImportDone(ctx, true); err != nil {
		fail(w, err)
		return
	}
	s.bus.Publish(events.Event{Type: "agent", Data: map[string]any{"session_ids": []string{}}})
	writeJSON(w, http.StatusOK, map[string]any{"imported": items, "done": true})
}
