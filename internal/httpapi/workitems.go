package httpapi

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"path/filepath"
	"slices"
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
	ID      string `json:"id"`
	Title   string `json:"title"`
	ShortID string `json:"short_id"`
	State   string `json:"state"`
	Color   int    `json:"color"`
	// WebRun konuşmanın AgentShell sohbet çalıştırıcısıyla yürüdüğünü söyler (panelden mesaj gönderilebilir); "Jira'yı oku" bunu kullanır.
	WebRun   bool   `json:"web_run,omitempty"`
	ChildKey string `json:"child_key,omitempty"`
}

type boardMilestone struct {
	At      time.Time `json:"at"`
	Summary string    `json:"summary"`
	Kind    string    `json:"kind"`
	OK      bool      `json:"ok"`
}

type boardItem struct {
	Key    string `json:"key"`
	Title  string `json:"title"`
	Status string `json:"status"`
	// Phase etkin fazdır (tahta bununla gruplanır): AgentShell fazı doluysa o, değilse Jira durumundan türeyen. AgentShellPhase ve JiraPhase ikisini ayrı verir;
	// kart farklıysa "AgentShell: Geliştirme · Jira: Backlog" yazar.
	Phase           string `json:"phase"`
	AgentShellPhase string `json:"agentshell_phase,omitempty"`
	JiraPhase       string `json:"jira_phase"`
	// StatusUnmapped Jira durum adı doluyken durum eşlemesinde yoksa true (kart "Bilinmeyen statü: X · eşle" der).
	StatusUnmapped bool     `json:"status_unmapped,omitempty"`
	IssueType      string   `json:"issue_type,omitempty"`
	ParentKey      string   `json:"parent_key,omitempty"`
	Children       []string `json:"children"`
	Blocked        bool     `json:"blocked"`
	BlockedReason  string   `json:"blocked_reason,omitempty"`
	URL            string   `json:"url,omitempty"`
	// StatusNote maddenin Durum alanının ilk satırıdır; BlockedBy Kim blokluyor alanıdır (Bloklu grubunda gösterilir).
	StatusNote    string              `json:"status_note,omitempty"`
	BlockedBy     string              `json:"blocked_by,omitempty"`
	LastMilestone *boardMilestone     `json:"last_milestone"`
	Conversations []boardConversation `json:"conversations"`
	WaitingReason string              `json:"waiting_reason,omitempty"`
	QuietSince    *time.Time          `json:"quiet_since,omitempty"`
	// Holder açık maddenin kimde beklediğidir; biten maddede boştur.
	Holder *workitems.Holder `json:"holder,omitempty"`
	// StartedAt, DoneAt ve SprintEvents yalnız süzgeç verildiğinde dolar: kartın tarihleri ve "bu sprintte başladı / bitti / bloklandı" çipleri (started, done, blocked).
	StartedAt    *time.Time `json:"started_at,omitempty"`
	LiveAt       *time.Time `json:"live_at,omitempty"`
	DoneAt       *time.Time `json:"done_at,omitempty"`
	SprintEvents []string   `json:"sprint_events,omitempty"`
	// StepsTotal, StepIndex ve StepTitle maddenin planındaki şu anki adımdır ("Adım 2/3 · Deployment"): yalnız planı ve current bir adımı varsa dolar.
	StepsTotal int    `json:"steps_total,omitempty"`
	StepIndex  int    `json:"step_index,omitempty"`
	StepTitle  string `json:"step_title,omitempty"`
}

// jiraGap Jira durumu gerçeğe uymayan bir maddedir (alt maddeler dahil).
type jiraGap struct {
	Key    string `json:"key"`
	Title  string `json:"title"`
	Reason string `json:"reason"`
	URL    string `json:"url,omitempty"`
	// SessionID maddenin son konuşmasıdır; düzeltme ona sorulur.
	SessionID string `json:"session_id,omitempty"`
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
	WaitingCount int       `json:"waiting_count"`
	JiraGaps     []jiraGap `json:"jira_gaps"`
	// Sprint süzgeçteki sprinttir (sprint verilmediyse yok); Sprints seçici için bugünün ayı ve önceki üç aydır (eskiden yeniye).
	Sprint  *workitems.Sprint  `json:"sprint,omitempty"`
	Sprints []workitems.Sprint `json:"sprints"`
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
	if len(rest) > 0 {
		rest[0] = domain.NormalizeWorkItemKey(rest[0]) // "hot-123" yolda da HOT-123'tür (ortak kural: domain.NormalizeWorkItemKey)
	}
	switch {
	case len(rest) == 0 && r.Method == http.MethodPost:
		s.workItemCreate(w, r)
	case len(rest) == 0:
		if r.Method != http.MethodGet {
			method(w)
			return
		}
		s.workItemBoard(w, r)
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

	phases := s.store.WorkItemPhaseMap(ctx)
	overrides := s.store.WorkSprintOverrides(ctx)
	filter, err := workitems.ParseFilter(r.URL.Query(), now, overrides, time.Local)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	// Süzgeç verildiyse eski biten maddeler de aranabilir (30 günlük "Tamamlananlar" penceresi uygulanmaz) ve her maddenin geçmişi bir seferde okunur.
	window := workitems.CompletedWindow
	var allFacts map[string]*workitems.Facts
	if filter.Active() {
		window = 0
		from, to := filter.SprintRange()
		if allFacts, err = s.store.WorkItemFacts(ctx, from, to); err != nil {
			fail(w, err)
			return
		}
	}
	stepsByKey, err := s.store.WorkItemStepsAll(ctx)
	if err != nil {
		fail(w, err)
		return
	}
	entries := workitems.BoardWithin(phases, now, snap.Items, snap.Active, window)
	entryByKey := make(map[string]workitems.BoardEntry, len(entries))
	for _, entry := range entries {
		entryByKey[entry.Item.Key] = entry
	}
	factsOf := func(key string) workitems.Facts {
		if f, ok := allFacts[key]; ok {
			return *f
		}
		return workitems.Facts{}
	}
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
			Key: entry.Item.Key, Title: entry.Item.Title, Status: entry.Item.Status, Phase: string(entry.Phase), AgentShellPhase: entry.Item.Phase, JiraPhase: string(phases.PhaseOf(entry.Item.Status, entry.Item.StatusCategory)), StatusUnmapped: entry.Item.Status != "" && !phases.Known(entry.Item.Status), IssueType: entry.Item.IssueType,
			ParentKey: entry.Item.ParentKey, Children: append([]string{}, childKeys[entry.Item.Key]...), Blocked: entry.Blocked,
			BlockedReason: entry.Item.BlockedReason, URL: workItemURL(template, entry.Item.Key), Conversations: []boardConversation{},
			StatusNote: firstLine(entry.Item.StatusNote), BlockedBy: entry.Item.BlockedBy,
		}
		if steps := stepsByKey[entry.Item.Key]; len(steps) > 0 {
			item.StepsTotal = len(steps)
			for _, step := range steps {
				if step.Status == domain.StepCurrent {
					item.StepIndex, item.StepTitle = step.Position, step.Title
					break
				}
			}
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
				view := boardConversation{ID: session.ID, Title: session.Title, ShortID: shortID(session.ID), State: domain.EffectiveAgentState(session, now), Color: agentColor(session.ID), WebRun: session.WebRun}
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
		if !entry.Completed {
			holder := workitems.HolderOf(entry.Item, entry.Phase, snap.Refs[entry.Item.Key])
			item.Holder = &holder
		}
		if wait.Reason != "" {
			item.WaitingReason = wait.Reason
			waitingCount++
		}
		if !wait.QuietSince.IsZero() {
			quiet := wait.QuietSince
			item.QuietSince = &quiet
		}
		if filter.Active() {
			// Üst kart, kendisi ya da çocuklarından biri süzgeci geçiyorsa kalır; kartın tarihleri ve sprint çipleri üst maddenindir.
			keep := false
			for _, key := range keys {
				member := entryByKey[key]
				d := phases.Dates(member.Item, factsOf(key), now)
				if filter.Match(member.Phase, member.Item, d, factsOf(key), now) {
					keep = true
				}
			}
			if !keep {
				continue
			}
			d := phases.Dates(entry.Item, factsOf(entry.Item.Key), now)
			if d.StartedAt != nil {
				item.StartedAt = d.StartedAt
			}
			if d.LiveAt != nil {
				item.LiveAt = d.LiveAt
			}
			if d.DoneAt != nil {
				item.DoneAt = d.DoneAt
			}
			if filter.Sprint != nil {
				from, to := filter.SprintRange()
				item.SprintEvents = workitems.SprintEvents(from, to, d)
			}
		}
		group := groupIndex[workitems.GroupOf(entry)]
		groups[group].Items = append(groups[group].Items, item)
	}

	gaps := []jiraGap{}
	for _, entry := range entries {
		key := entry.Item.Key
		reason := workitems.JiraGap(entry.Item, phases.PhaseOf(entry.Item.Status, entry.Item.StatusCategory), snap.Refs[key])
		if reason == "" || filtered && !slices.ContainsFunc(sessionsByKey[key], func(session domain.AgentSession) bool { return agentInProject(session, root) }) {
			continue
		}
		gap := jiraGap{Key: key, Title: entry.Item.Title, Reason: reason, URL: workItemURL(template, key)}
		if mine := sessionsByKey[key]; len(mine) > 0 {
			gap.SessionID = slices.MaxFunc(mine, func(a, b domain.AgentSession) int { return a.LastEventAt.Compare(b.LastEventAt) }).ID
		}
		gaps = append(gaps, gap)
	}

	unlinked := []workItemAgentView{}
	for _, session := range snap.Sessions {
		if linked[session.ID] || session.State == domain.AgentEnded || (filtered && !agentInProject(session, root)) {
			continue
		}
		unlinked = append(unlinked, newWorkItemAgentView(session, now))
	}
	recent := workitems.Sprints(now, overrides, time.Local, 3, 0)
	writeJSON(w, http.StatusOK, boardResponse{Groups: groups, Unlinked: unlinked, WaitingCount: waitingCount, JiraGaps: gaps, Sprint: filter.Sprint, Sprints: recent})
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
	// JiraPhase Jira durumundan türeyen fazdır (AgentShell fazından bağımsız); AgentShell fazı gömülü WorkItem'dan agentshell_phase olarak gelir.
	JiraPhase      string `json:"jira_phase"`
	JiraPhaseLabel string `json:"jira_phase_label"`
	StatusUnmapped bool   `json:"status_unmapped,omitempty"`
	URL            string `json:"url,omitempty"`
}

// blockedPeriodView bir bloklu dönemdir; End yoksa dönem sürüyor. Days gündür (bir ondalık; sürüyorsa şimdiye kadar).
type blockedPeriodView struct {
	Start time.Time  `json:"start"`
	End   *time.Time `json:"end,omitempty"`
	Days  float64    `json:"days"`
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

// issueTypes sayfadaki Jira işlerinin (linkler, üst, alt ve kardeş maddeler) bilinen türlerini döner ve linklerin IssueType alanını doldurur.
func (s *Server) issueTypes(ctx context.Context, item domain.WorkItem, children []string, refs []domain.WorkItemRef) (map[string]string, error) {
	keys := append([]string{}, children...)
	if item.ParentKey != "" {
		siblings, err := s.store.WorkItemChildKeys(ctx, item.ParentKey)
		if err != nil {
			return nil, err
		}
		keys = append(append(keys, item.ParentKey), siblings...)
	}
	for _, ref := range refs {
		if key := domain.JiraBrowseKey(ref.URL); ref.Kind == domain.RefKindJira && key != "" {
			keys = append(keys, key)
		}
	}
	types, err := s.store.JiraIssueTypes(ctx, keys)
	if err != nil {
		return nil, err
	}
	for i := range refs {
		if refs[i].Kind == domain.RefKindJira {
			refs[i].IssueType = types[domain.JiraBrowseKey(refs[i].URL)]
		}
	}
	return types, nil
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

	phases := s.store.WorkItemPhaseMap(ctx)
	phase := phases.EffectivePhase(item)
	jiraPhase := phases.PhaseOf(item.Status, item.StatusCategory)
	durations := []phaseDurationView{}
	for _, span := range workitems.PhaseDurationsWith(phases, item.Status, item.StatusCategory, transitions, now) {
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
	issueTypes, err := s.issueTypes(ctx, item, children, refs)
	if err != nil {
		fail(w, err)
		return
	}
	followUps, err := s.manager.FollowUps(ctx, key)
	if err != nil {
		fail(w, err)
		return
	}
	pages, err := s.store.LoungePages(ctx, key)
	if err != nil {
		fail(w, err)
		return
	}
	updates, err := s.store.WorkItemUpdates(ctx, key, time.Time{}, detailUpdates)
	if err != nil {
		fail(w, err)
		return
	}
	journeyEvents, err := s.store.WorkItemJourneyEvents(ctx, keys, 60)
	if err != nil {
		fail(w, err)
		return
	}
	response := map[string]any{
		"journey":  journeyOf(journeyEvents),
		"item":     workItemView{WorkItem: item, Phase: string(phase), PhaseLabel: phase.Label(), JiraPhase: string(jiraPhase), JiraPhaseLabel: jiraPhase.Label(), StatusUnmapped: item.Status != "" && !phases.Known(item.Status), URL: workItemURL(s.store.WorkItemURLTemplate(ctx), key)},
		"children": children, "conversations": conversations, "phase_durations": durations, "waiting_reason": wait.Reason,
		"record": recordOf(item), "refs": refs, "updates": updates, "issue_types": issueTypes, "follow_ups": followUps, "pages": pages,
	}
	if !wait.QuietSince.IsZero() {
		response["quiet_since"] = wait.QuietSince
	}
	itemFacts, err := s.store.WorkItemFactsFor(ctx, key)
	if err != nil {
		fail(w, err)
		return
	}
	dates := phases.Dates(item, itemFacts, now)
	periods := make([]blockedPeriodView, 0, len(dates.Blocked))
	for _, period := range dates.Blocked {
		periods = append(periods, blockedPeriodView{Start: period.Start, End: period.End, Days: math.Round(period.Days(now)*10) / 10})
	}
	// done_at Jira Done tarihidir, live_at canlıya çıkıştır; ikisi ayrı tutulur.
	response["started_at"], response["live_at"], response["done_at"] = dates.StartedAt, dates.LiveAt, dates.DoneAt
	response["started_explicit"], response["live_explicit"], response["done_explicit"] = dates.StartedExplicit, dates.LiveExplicit, dates.DoneExplicit
	response["blocked_periods"], response["blocked_total_days"] = periods, math.Round(dates.BlockedTotalDays(now)*10)/10
	response["phase_history"] = dates.History
	steps, err := s.store.WorkItemSteps(ctx, key)
	if err != nil {
		fail(w, err)
		return
	}
	response["steps"] = steps
	writeJSON(w, status, response)
}

// journeyEvent Yolculuk panelinde gösterilen son MR, pipeline ve deploy olayının özetidir.
type journeyEvent struct {
	At      time.Time `json:"at"`
	Summary string    `json:"summary"`
	OK      bool      `json:"ok"`
	Version string    `json:"version,omitempty"`
	URL     string    `json:"url,omitempty"`
}

// journeyOf yeniden eskiye sıralı olaylardan son MR'ı, son pipeline'ı ve ortam başına son deploy'u seçer. Deploy ortamı olayın env ref'inden gelir; eski olaylarda
// (env yok) özetteki "Stage" ve iş adındaki stage/prod ipucu kullanılır, bilinmeyen ortamdaki deploy hiçbir şeride konmaz (uydurma yok).
func journeyOf(events []domain.AgentEvent) map[string]*journeyEvent {
	out := map[string]*journeyEvent{}
	view := func(e domain.AgentEvent) *journeyEvent {
		version, _ := e.Refs["version"].(string)
		url, _ := e.Refs["url"].(string)
		return &journeyEvent{At: e.At, Summary: e.Summary, OK: e.OK, Version: version, URL: url}
	}
	for _, e := range events {
		switch e.Kind {
		case domain.EventKindMR, domain.EventKindPipeline:
			if out[e.Kind] == nil {
				out[e.Kind] = view(e)
			}
		case domain.EventKindDeploy:
			env, _ := e.Refs["env"].(string)
			job, _ := e.Refs["job"].(string)
			switch {
			case env != "":
			case strings.Contains(strings.ToLower(job), "prod"):
				env = "prod"
			case strings.Contains(e.Summary, "Stage") || strings.Contains(strings.ToLower(job), "stage"):
				env = "stage"
			}
			if env != "" && out["deploy_"+env] == nil {
				out["deploy_"+env] = view(e)
			}
		}
	}
	return out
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

// timelineUpdateEntry madde kaydı güncellemesinin zaman çizelgesi satırıdır; session konuşma yoksa (kullanıcı, bilinmeyen sohbet) null'dır.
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
	URL      string `json:"url"`
	Label    string `json:"label"`
	Kind     string `json:"kind"`
	Note     string `json:"note"`
	Relation string `json:"relation"`
	Owner    string `json:"owner"`
	Since    string `json:"since"`
	Status   string `json:"status"`
	Title    string `json:"title"`
	// Parent bu linkin bağlı olduğu başka bir link (ref_id, etiket, adres ya da Jira anahtarı); "none" bağı kaldırır, boş değer mevcut bağı korur.
	Parent string `json:"parent"`
	// DependsOn bu linkin ardından geldiği linkler (ref_id, etiket, adres ya da Jira anahtarı); verilirse liste tümüyle değişir, boş liste temizler. Type, Color ve Icon düğümün
	// rozeti, palet adı ve simge adıdır ("none" kaldırır, boş değer korur).
	DependsOn *[]string `json:"depends_on"`
	Type      string    `json:"type"`
	Color     string    `json:"color"`
	Icon      string    `json:"icon"`
	// ClearFields adresle güncellemede açıkça boşaltılacak alanlardır (note, owner, since, status, title, type, color, icon); verilmeyen alan mevcut değeri korur.
	ClearFields []string `json:"clear_fields"`
}

// recordStep ve recordStepMove adım yazımının istekteki biçimidir.
type recordStep struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"`
	URL    string `json:"url"`
	Note   string `json:"note"`
	// Ref adımı bir linke bağlar (ref_id, etiket, adres ya da Jira anahtarı); "none" kaldırır.
	Ref string `json:"ref"`
}

type recordStepMove struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"`
}

// recordFields madde kaydını değiştiren istek alanlarıdır; nil alana dokunulmaz, boş metin alanı temizler.
type recordFields struct {
	Title         *string `json:"title"`
	StatusNote    *string `json:"status_note"`
	NextStep      *string `json:"next_step"`
	Blocked       *bool   `json:"blocked"`
	BlockedReason *string `json:"blocked_reason"`
	BlockedBy     *string `json:"blocked_by"`
	OpenPoints    *string `json:"open_points"`
	WaitingOn     *string `json:"waiting_on"`
	Details       *string `json:"details"`
	// Phase AgentShell fazıdır (todo, development, review, testing, uat, live); boş metin Jira'dan türetmeye döner.
	Phase *string `json:"phase"`
	// StartedAt, LiveAt (canlıya çıkış) ve DoneAt (Jira Done) açık tarihlerdir (2026-12-03 ya da RFC3339); boş metin kaldırır ve türetilene döner. Açık değer türetilenin yerine geçer.
	StartedAt *string `json:"started_at"`
	DoneAt    *string `json:"done_at"`
	LiveAt    *string `json:"live_at"`
	// Steps maddenin sıralı planının tamamını değiştirir (boş liste planı siler); Step tek adımın durumunu değiştirir (adım id ya da başlıkla seçilir).
	Steps      *[]recordStep   `json:"steps"`
	Step       *recordStepMove `json:"step"`
	AddRefs    []recordRef     `json:"add_refs"`
	RemoveRefs []string        `json:"remove_refs"`
}

func (f recordFields) patch() (domain.WorkItemRecordPatch, error) {
	patch := domain.WorkItemRecordPatch{
		Title: f.Title, StatusNote: f.StatusNote, NextStep: f.NextStep, Blocked: f.Blocked, BlockedReason: f.BlockedReason,
		BlockedBy: f.BlockedBy, WaitingOn: f.WaitingOn, OpenPoints: f.OpenPoints, Details: f.Details, Phase: f.Phase, StartedAt: f.StartedAt, LiveAt: f.LiveAt, DoneAt: f.DoneAt, RemoveRefs: f.RemoveRefs,
	}
	if f.Steps != nil {
		patch.SetSteps = true
		for _, step := range *f.Steps {
			patch.Steps = append(patch.Steps, domain.WorkItemStepInput{ID: step.ID, Title: step.Title, Status: step.Status, URL: step.URL, Note: step.Note, Ref: step.Ref})
		}
	}
	if f.Step != nil {
		patch.Step = &domain.WorkItemStepMove{ID: f.Step.ID, Title: f.Step.Title, Status: f.Step.Status}
	}
	if f.Phase != nil {
		if _, ok := workitems.ParsePhase(*f.Phase); !ok {
			return patch, fmt.Errorf("%w: faz todo, development, review, testing, uat, live ya da boş olmalı", domain.ErrWorkItemPhase)
		}
	}
	for _, ref := range f.AddRefs {
		add := domain.WorkItemRef{URL: ref.URL, Label: ref.Label, Kind: ref.Kind, Note: ref.Note, Relation: ref.Relation, Owner: ref.Owner, Since: ref.Since, Status: ref.Status, Title: ref.Title, ParentRaw: ref.Parent, Type: ref.Type, Color: ref.Color, Icon: ref.Icon, ClearFields: ref.ClearFields}
		if ref.DependsOn != nil {
			add.SetDependsOn, add.DependsOnRaw = true, *ref.DependsOn
		}
		// Girdi burada doğrulanır (hata 400); depo aynı kuralları yazarken yeniden uygular.
		if _, err := domain.NormalizeRef(add); err != nil {
			return patch, fmt.Errorf("%w: %v", domain.ErrWorkItemRef, err)
		}
		patch.AddRefs = append(patch.AddRefs, add)
	}
	return patch, nil
}

// recordOf maddenin kayıt alanlarını (Durum, Sıradaki, Kim blokluyor, Açık konular, Ayrıntılar) boş olsalar da sunar.
func recordOf(item domain.WorkItem) map[string]string {
	return map[string]string{"status_note": item.StatusNote, "next_step": item.NextStep, "blocked_by": item.BlockedBy, "waiting_on": item.WaitingOn, "open_points": item.OpenPoints, "details": item.Details}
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
	patch, err := input.patch()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, _, err = s.store.ApplyWorkItemRecord(ctx, key, patch, domain.UpdateSourceUser, "", time.Now()); err != nil {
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
	var input struct {
		recordFields
		// JiraStatus bir konuşmanın Jira'dan az önce okuduğu durum adıdır (tahmin değil); jira_get_issue'nun hook ile gözlenmesi gibi yazılır ve fazı değiştirmez.
		JiraStatus         *string `json:"jira_status"`
		JiraStatusCategory *string `json:"jira_status_category"`
	}
	if !decode(w, r, &input) {
		return
	}
	ctx := r.Context()
	patch, err := input.patch()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	jiraStatus, jiraCategory := "", ""
	if input.JiraStatus != nil {
		if jiraStatus = strings.TrimSpace(*input.JiraStatus); len([]rune(jiraStatus)) > 60 {
			writeError(w, http.StatusBadRequest, "jira_status en çok 60 karakter olabilir")
			return
		}
	}
	if input.JiraStatusCategory != nil {
		jiraCategory = strings.TrimSpace(*input.JiraStatusCategory)
		if jiraCategory != "" && jiraCategory != "todo" && jiraCategory != "in_progress" && jiraCategory != "done" {
			writeError(w, http.StatusBadRequest, "jira_status_category todo, in_progress ya da done olmalı")
			return
		}
	}
	update, changed, err := s.store.ApplyWorkItemRecord(ctx, key, patch, domain.UpdateSourceAgent, "", time.Now())
	if err != nil {
		fail(w, err)
		return
	}
	var transitionID int64
	if jiraStatus != "" {
		if transitionID, err = s.store.ObserveWorkItemStatus(ctx, key, jiraStatus, jiraCategory, time.Now()); err != nil {
			fail(w, err)
			return
		}
		changed = true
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
	response := map[string]any{
		"key": key, "title": item.Title, "phase": string(s.store.WorkItemPhaseMap(ctx).EffectivePhase(item)), "blocked": item.Blocked, "blocked_reason": item.BlockedReason, "record": recordOf(item), "refs": refs,
		"update_id": update.ID, "summary": update.Summary, "jira_status": item.Status,
	}
	if transitionID > 0 {
		response["jira_transition_id"] = transitionID
	}
	// Jira durumu hiç okunmadıysa konuşma bunu hemen düzeltsin: madde "Durum bilinmiyor" grubunda kalır.
	if strings.TrimSpace(item.Status) == "" {
		response["warning"] = fmt.Sprintf("Jira durumu bilinmiyor, jira_get_issue(%s) çağır", key)
	}
	writeJSON(w, http.StatusOK, response)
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
	key, title := domain.NormalizeWorkItemKey(input.Key), strings.TrimSpace(input.Title)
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

// workSprintsAPI GET /api/work-sprints: Ayarlar'ın "Sprintler" listesi (son altı ay, bu ay ve gelecek üç ay; değişiklikler uygulanmış, değiştirilenler işaretli).
// Yazma /api/settings'teki work_sprints ile yapılır (yalnız panel).
func (s *Server) workSprintsAPI(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		method(w)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sprints": workitems.Sprints(time.Now(), s.store.WorkSprintOverrides(r.Context()), time.Local, 6, 3)})
}
