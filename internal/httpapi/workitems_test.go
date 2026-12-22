package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
	runtimepkg "github.com/agentshell/agentshell/internal/runtime"
	"github.com/agentshell/agentshell/internal/store"
)

// seedItem maddeyi yazar; Source verilmezse Jira gözlemi (observed) olur ve panoya ancak aktif bir bağla girer. Panoda görünmesi gereken maddeler
// Source: domain.WorkItemSourceManual ile yazılır.
func seedItem(t *testing.T, m *runtimepkg.Manager, item domain.WorkItem) {
	t.Helper()
	if item.Title == "" {
		item.Title = item.Key + " başlığı"
	}
	if err := m.Store().UpsertWorkItem(context.Background(), &item); err != nil {
		t.Fatal(err)
	}
}

// seedLinked bir konuşmayı yazıp (takipte) key'e açık bağla bağlar.
func seedLinked(t *testing.T, m *runtimepkg.Manager, id, state, key string, lastEvent time.Time, repos ...string) {
	t.Helper()
	seedAgent(t, m, domain.AgentSession{ID: id, Client: "claude-code", Title: "Konuşma " + id, State: state, LastEventAt: lastEvent, StartedAt: lastEvent.Add(-time.Hour), WorkItem: key}, repos...)
	if key == "" {
		return
	}
	if _, err := m.Store().OpenWorkItemLink(context.Background(), id, key, domain.LinkSourceBranch, lastEvent.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
}

func seedEvent(t *testing.T, m *runtimepkg.Manager, e domain.AgentEvent) {
	t.Helper()
	if err := m.Store().InsertAgentEvents(context.Background(), []domain.AgentEvent{e}); err != nil {
		t.Fatal(err)
	}
}

type boardView struct {
	Groups []struct {
		ID    string `json:"id"`
		Label string `json:"label"`
		Items []struct {
			Key             string   `json:"key"`
			Title           string   `json:"title"`
			Phase           string   `json:"phase"`
			AgentShellPhase string   `json:"agentshell_phase"`
			JiraPhase       string   `json:"jira_phase"`
			StatusUnmapped  bool     `json:"status_unmapped"`
			SprintEvents    []string `json:"sprint_events"`
			Children        []string `json:"children"`
			URL             string   `json:"url"`
			Blocked         bool     `json:"blocked"`
			WaitingReason   string   `json:"waiting_reason"`
			QuietSince      *string  `json:"quiet_since"`
			LastMilestone   *struct {
				At      time.Time `json:"at"`
				Summary string    `json:"summary"`
				Kind    string    `json:"kind"`
				OK      bool      `json:"ok"`
			} `json:"last_milestone"`
			Conversations []struct {
				ID       string `json:"id"`
				Title    string `json:"title"`
				ShortID  string `json:"short_id"`
				State    string `json:"state"`
				Color    int    `json:"color"`
				ChildKey string `json:"child_key"`
			} `json:"conversations"`
		} `json:"items"`
	} `json:"groups"`
	Unlinked []struct {
		ID      string `json:"id"`
		ShortID string `json:"short_id"`
		Repos   []struct {
			RepoRoot string `json:"repo_root"`
		} `json:"repos"`
	} `json:"unlinked"`
	WaitingCount int `json:"waiting_count"`
	Sprint       *struct {
		ID string `json:"id"`
	} `json:"sprint"`
	Sprints []struct {
		ID      string `json:"id"`
		Current bool   `json:"current"`
	} `json:"sprints"`
}

func (b boardView) keys(group string) []string {
	for _, g := range b.Groups {
		if g.ID == group {
			var keys []string
			for _, item := range g.Items {
				keys = append(keys, item.Key)
			}
			return keys
		}
	}
	return nil
}

func TestBoardGroupsAndRollUp(t *testing.T) {
	srv, m := testServer(t)
	now := time.Now().UTC()
	seedItem(t, m, domain.WorkItem{Key: "HOT-1", Title: "Epik", Status: "In Development", StatusCategory: "in_progress", Source: domain.WorkItemSourceManual})
	seedItem(t, m, domain.WorkItem{Key: "HOT-2", Title: "Alt iş", Status: "Testing", ParentKey: "HOT-1"}) // notlarda değil: üstün altına girer
	seedItem(t, m, domain.WorkItem{Key: "HOT-3", Title: "Test", Status: "Testing", Source: domain.WorkItemSourceManual})
	seedItem(t, m, domain.WorkItem{Key: "HOT-4", Title: "UAT", Status: "UAT", Source: domain.WorkItemSourceManual})
	seedItem(t, m, domain.WorkItem{Key: "HOT-5", Title: "Yapılacak", Status: "To Do", StatusCategory: "todo", Source: domain.WorkItemSourceManual})
	seedItem(t, m, domain.WorkItem{Key: "HOT-6", Title: "Bitti", Status: "Done", StatusCategory: "done", Source: domain.WorkItemSourceManual, StatusChangedAt: now.Add(-24 * time.Hour)})
	seedItem(t, m, domain.WorkItem{Key: "HOT-7", Title: "Bloklu", Status: "Testing", Blocked: true, BlockedReason: "SQL Request bekliyor", Source: domain.WorkItemSourceManual})
	seedItem(t, m, domain.WorkItem{Key: "HOT-8", Title: "Gizli", Status: "Testing", Hidden: true, Source: domain.WorkItemSourceManual})
	seedItem(t, m, domain.WorkItem{Key: "HOT-9", Title: "Eski", Status: "Done", StatusCategory: "done", Source: domain.WorkItemSourceManual, StatusChangedAt: now.Add(-40 * 24 * time.Hour)})
	seedItem(t, m, domain.WorkItem{Key: "HOT-10", Title: "Konuşmasız ama aktif bağlı", Status: "In Progress", StatusCategory: "in_progress"})
	// Durumu hiç öğrenilmemiş madde (Jira okunmadı) "Yapılacak"a değil "Durum bilinmiyor"a düşer.
	seedItem(t, m, domain.WorkItem{Key: "HOT-11", Title: "Durumu bilinmeyen", Source: domain.WorkItemSourceManual})
	// HOT-4 (UAT) notlardan, HOT-10 yalnız aktif bağdan tahtaya girer.
	seedLinked(t, m, "s1-aaaaaaaa", domain.AgentWorking, "HOT-1", now.Add(-10*time.Minute), "/work/a")
	seedLinked(t, m, "s2-bbbbbbbb", domain.AgentNeedsApproval, "HOT-2", now.Add(-5*time.Minute), "/work/b")
	seedLinked(t, m, "s4-dddddddd", domain.AgentEnded, "HOT-3", now.Add(-2*time.Hour), "/work/c")
	seedLinked(t, m, "s5-eeeeeeee", domain.AgentYourTurn, "HOT-10", now.Add(-time.Minute), "/work/e")
	seedLinked(t, m, "s3-cccccccc", domain.AgentWorking, "", now.Add(-time.Minute), "/work/d") // maddesiz
	seedEvent(t, m, domain.AgentEvent{ID: "e1", SessionID: "s1-aaaaaaaa", At: now.Add(-30 * time.Minute), Kind: domain.EventKindCommit, OK: true, Summary: "commit HOT-1", WorkItem: "HOT-1"})
	seedEvent(t, m, domain.AgentEvent{ID: "e2", SessionID: "s2-bbbbbbbb", At: now.Add(-20 * time.Minute), Kind: domain.EventKindPush, OK: true, Summary: "push alt iş", WorkItem: "HOT-2"})
	seedEvent(t, m, domain.AgentEvent{ID: "e3", SessionID: "s2-bbbbbbbb", At: now.Add(-3 * time.Minute), Kind: domain.EventKindActivity, OK: true, Summary: "okuma", WorkItem: "HOT-2"})
	if err := m.Store().SetWorkItemURLTemplate(context.Background(), "https://jira.example.com/browse/{key}"); err != nil {
		t.Fatal(err)
	}

	var board boardView
	if status := request(t, srv.Client(), "GET", srv.URL+"/api/work-items", nil, &board); status != http.StatusOK {
		t.Fatalf("status %d", status)
	}
	var order []string
	for _, g := range board.Groups {
		order = append(order, g.ID)
	}
	if strings.Join(order, ",") != "blocked,development,testing,uat,unknown,todo,done" || board.Groups[1].Label != "Geliştirme · Code Review" || board.Groups[4].Label != "Durum bilinmiyor" || board.Groups[6].Label != "Tamamlananlar" {
		t.Fatalf("gruplar: %v", order)
	}
	for group, want := range map[string]string{
		"blocked": "HOT-7", "development": "HOT-1,HOT-10", "testing": "HOT-3", "uat": "HOT-4", "unknown": "HOT-11", "todo": "HOT-5", "done": "HOT-6",
	} {
		if got := strings.Join(board.keys(group), ","); got != want {
			t.Errorf("%s = %q, want %q", group, got, want)
		}
	}

	var epic = board.Groups[1].Items[0]
	if epic.Key != "HOT-1" || len(epic.Children) != 1 || epic.Children[0] != "HOT-2" || epic.URL != "https://jira.example.com/browse/HOT-1" {
		t.Fatalf("epic = %+v", epic)
	}
	// Çocuğun konuşması üstün altında, child_key ile; üstün kendi konuşmasında child_key yok. En yeni etkinlik önce.
	if len(epic.Conversations) != 2 || epic.Conversations[0].ID != "s2-bbbbbbbb" || epic.Conversations[0].ChildKey != "HOT-2" ||
		epic.Conversations[1].ID != "s1-aaaaaaaa" || epic.Conversations[1].ChildKey != "" || epic.Conversations[1].ShortID != "s1-aaaaa" {
		t.Fatalf("conversations = %+v", epic.Conversations)
	}
	// Son milestone çocuğun push'u (activity sayılmaz); onay bekleyen çocuk konuşma üste yansır.
	if epic.LastMilestone == nil || epic.LastMilestone.Kind != domain.EventKindPush || epic.LastMilestone.Summary != "push alt iş" {
		t.Fatalf("last_milestone = %+v", epic.LastMilestone)
	}
	if epic.WaitingReason != "Onay bekleyen chat" {
		t.Errorf("waiting_reason = %q", epic.WaitingReason)
	}
	// Bitmiş konuşma noktası listelenmez; maddesiz ve gizli/eski maddeler yok.
	if testing := board.Groups[2].Items[0]; len(testing.Conversations) != 0 {
		t.Errorf("bitmiş konuşma listelenmemeli: %+v", testing.Conversations)
	}
	for _, g := range board.Groups {
		for _, item := range g.Items {
			if item.Key == "HOT-2" || item.Key == "HOT-8" || item.Key == "HOT-9" {
				t.Errorf("%s tahtada kendi kartıyla olmamalı", item.Key)
			}
		}
	}
	blocked := board.Groups[0].Items[0]
	if !blocked.Blocked || blocked.WaitingReason != "SQL Request bekliyor" {
		t.Errorf("blocked = %+v", blocked)
	}
	if board.WaitingCount != 2 {
		t.Errorf("waiting_count = %d (onay + bloklu)", board.WaitingCount)
	}
	var phases []string
	for _, g := range board.Groups {
		for _, item := range g.Items {
			if item.Key == "HOT-11" {
				phases = append(phases, item.Phase)
			}
		}
	}
	if len(phases) != 1 || phases[0] != "unknown" {
		t.Errorf("HOT-11 fazı: %v", phases)
	}
	if len(board.Unlinked) != 1 || board.Unlinked[0].ID != "s3-cccccccc" || board.Unlinked[0].ShortID != "s3-ccccc" || len(board.Unlinked[0].Repos) != 1 {
		t.Fatalf("unlinked = %+v", board.Unlinked)
	}
}

func TestBoardWorkspaceFilter(t *testing.T) {
	srv, m := testServer(t)
	now := time.Now().UTC()
	if err := m.Store().SaveProject(context.Background(), &domain.Project{ID: "p1", Name: "Proje", RootPath: "/work/proj", Kind: "product", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	seedItem(t, m, domain.WorkItem{Key: "HOT-1", Status: "Testing", Source: domain.WorkItemSourceManual})
	seedItem(t, m, domain.WorkItem{Key: "HOT-2", Status: "Testing", Source: domain.WorkItemSourceManual})
	seedItem(t, m, domain.WorkItem{Key: "HOT-3", Status: "Testing", Source: domain.WorkItemSourceManual}) // konuşmasız: yalnız Tüm Çalışma Alanları'nda
	seedLinked(t, m, "in-proj", domain.AgentWorking, "HOT-1", now, "/work/proj/service")
	seedLinked(t, m, "elsewhere", domain.AgentWorking, "HOT-2", now, "/other/repo")
	seedLinked(t, m, "loose-in", domain.AgentWorking, "", now, "/work/proj")
	seedLinked(t, m, "loose-out", domain.AgentWorking, "", now, "/other/repo")

	var all, filtered boardView
	request(t, srv.Client(), "GET", srv.URL+"/api/work-items", nil, &all)
	if got := strings.Join(all.keys("testing"), ","); got != "HOT-1,HOT-2,HOT-3" || len(all.Unlinked) != 2 {
		t.Fatalf("süzgeçsiz: %s unlinked=%d", got, len(all.Unlinked))
	}
	if status := request(t, srv.Client(), "GET", srv.URL+"/api/work-items?project_id=p1", nil, &filtered); status != http.StatusOK {
		t.Fatalf("status %d", status)
	}
	if got := strings.Join(filtered.keys("testing"), ","); got != "HOT-1" {
		t.Errorf("süzgeçli kartlar: %q", got)
	}
	if len(filtered.Unlinked) != 1 || filtered.Unlinked[0].ID != "loose-in" {
		t.Errorf("süzgeçli maddesizler: %+v", filtered.Unlinked)
	}
	if status := request(t, srv.Client(), "GET", srv.URL+"/api/work-items?project_id=missing", nil, nil); status != http.StatusNotFound {
		t.Errorf("bilinmeyen proje: %d", status)
	}
}

func TestBoardQueryCount(t *testing.T) {
	// Sorgu sayısını store testi sayar (TestWorkBoardSnapshotQueryCountDoesNotGrowWithItems); burada 100 maddelik tahta uçtan uca doğru ve hızlı kurulur.
	srv, m := testServer(t)
	now := time.Now().UTC()
	for i := 0; i < 100; i++ {
		key := fmt.Sprintf("HOT-%d", 100+i)
		seedItem(t, m, domain.WorkItem{Key: key, Status: "Testing", Source: domain.WorkItemSourceManual})
		seedLinked(t, m, fmt.Sprintf("session-%03d", i), domain.AgentWorking, key, now.Add(-time.Duration(i)*time.Second), "/work/a")
		seedEvent(t, m, domain.AgentEvent{ID: fmt.Sprintf("ev-%03d", i), SessionID: fmt.Sprintf("session-%03d", i), At: now.Add(-time.Minute), Kind: domain.EventKindTestRun, OK: i%2 == 0, WorkItem: key})
	}
	started := time.Now()
	var board boardView
	if status := request(t, srv.Client(), "GET", srv.URL+"/api/work-items", nil, &board); status != http.StatusOK {
		t.Fatalf("status %d", status)
	}
	if len(board.keys("testing")) != 100 || board.WaitingCount != 50 {
		t.Fatalf("100 madde: %d kart, %d bekleyen", len(board.keys("testing")), board.WaitingCount)
	}
	for _, item := range board.Groups[2].Items {
		if len(item.Conversations) != 1 || item.LastMilestone == nil {
			t.Fatalf("kart eksik: %+v", item)
		}
	}
	if elapsed := time.Since(started); elapsed > 3*time.Second {
		t.Errorf("tahta çok yavaş: %v", elapsed)
	}
}

func TestWaitingReasons(t *testing.T) {
	srv, m := testServer(t)
	now := time.Now().UTC()
	seedItem(t, m, domain.WorkItem{Key: "HOT-1", Status: "Testing", Source: domain.WorkItemSourceManual})                                                            // son test düştü
	seedItem(t, m, domain.WorkItem{Key: "HOT-2", Status: "Testing", Source: domain.WorkItemSourceManual})                                                            // son deploy düştü
	seedItem(t, m, domain.WorkItem{Key: "HOT-3", Status: "Testing", Source: domain.WorkItemSourceManual})                                                            // eski test düştü ama son test geçti
	seedItem(t, m, domain.WorkItem{Key: "HOT-4", Status: "Testing", Source: domain.WorkItemSourceManual})                                                            // 2 gündür sessiz
	seedItem(t, m, domain.WorkItem{Key: "HOT-5", Status: "Testing", Source: domain.WorkItemSourceManual})                                                            // çalışıyor: bekleme yok
	seedItem(t, m, domain.WorkItem{Key: "HOT-6", Status: "Done", StatusCategory: "done", Source: domain.WorkItemSourceManual, StatusChangedAt: now.Add(-time.Hour)}) // biten hiç beklemez
	old := now.Add(-72 * time.Hour)
	seedLinked(t, m, "c1", domain.AgentWorking, "HOT-1", now, "/w/a")
	seedLinked(t, m, "c2", domain.AgentWorking, "HOT-2", now, "/w/a")
	seedLinked(t, m, "c3", domain.AgentWorking, "HOT-3", now, "/w/a")
	seedLinked(t, m, "c4", domain.AgentWorking, "HOT-4", old, "/w/a")
	seedLinked(t, m, "c5", domain.AgentWorking, "HOT-5", now, "/w/a")
	seedLinked(t, m, "c6", domain.AgentNeedsApproval, "HOT-6", old, "/w/a")
	seedEvent(t, m, domain.AgentEvent{ID: "r1", SessionID: "c1", At: now.Add(-time.Minute), Kind: domain.EventKindTestRun, OK: false, WorkItem: "HOT-1"})
	seedEvent(t, m, domain.AgentEvent{ID: "r2", SessionID: "c2", At: now.Add(-time.Minute), Kind: domain.EventKindDeploy, OK: false, WorkItem: "HOT-2"})
	seedEvent(t, m, domain.AgentEvent{ID: "r3", SessionID: "c3", At: now.Add(-2 * time.Hour), Kind: domain.EventKindTestRun, OK: false, WorkItem: "HOT-3"})
	seedEvent(t, m, domain.AgentEvent{ID: "r4", SessionID: "c3", At: now.Add(-time.Hour), Kind: domain.EventKindTestRun, OK: true, WorkItem: "HOT-3"})

	var board boardView
	request(t, srv.Client(), "GET", srv.URL+"/api/work-items", nil, &board)
	reasons := map[string]string{}
	var quiet *string
	for _, g := range board.Groups {
		for _, item := range g.Items {
			reasons[item.Key] = item.WaitingReason
			if item.Key == "HOT-4" {
				quiet = item.QuietSince
			}
		}
	}
	want := map[string]string{"HOT-1": "Son test düştü", "HOT-2": "Son deploy düştü", "HOT-3": "", "HOT-4": "2 gündür sessiz", "HOT-5": "", "HOT-6": ""}
	for key, reason := range want {
		if reasons[key] != reason {
			t.Errorf("%s: %q, want %q", key, reasons[key], reason)
		}
	}
	if quiet == nil {
		t.Error("sessiz maddede quiet_since dolu olmalı")
	}
	if board.WaitingCount != 3 {
		t.Errorf("waiting_count = %d", board.WaitingCount)
	}
}

func TestWorkItemDetailShowsConversationsAndPhaseDurations(t *testing.T) {
	srv, m := testServer(t)
	ctx := context.Background()
	now := time.Now().UTC()
	seedItem(t, m, domain.WorkItem{Key: "HOT-1", Title: "Epik", Status: "Testing", Source: domain.WorkItemSourceManual})
	seedItem(t, m, domain.WorkItem{Key: "HOT-2", Title: "Alt", Status: "Testing", ParentKey: "HOT-1"})
	seedLinked(t, m, "own-chat", domain.AgentWorking, "HOT-1", now, "/w/a")
	seedLinked(t, m, "child-chat", domain.AgentWorking, "HOT-2", now, "/w/a")
	seedLinked(t, m, "past-chat", domain.AgentEnded, "", now.Add(-24*time.Hour), "/w/a")
	// past-chat HOT-1'e bağlıydı, sonra bağ kapandı: kapalı bağlar da görünür.
	if _, err := m.Store().OpenWorkItemLink(ctx, "past-chat", "HOT-1", domain.LinkSourceTitle, now.Add(-48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := m.Store().CloseWorkItemLink(ctx, "past-chat", now.Add(-30*time.Hour)); err != nil {
		t.Fatal(err)
	}
	// Takipsiz konuşma da listelenir (takip kaydı kapatır, geçmişi gizlemez) ve tracked:false işaretlenir.
	seedLinked(t, m, "untracked-chat", domain.AgentWorking, "HOT-1", now.Add(-time.Minute), "/w/a")
	if err := m.Store().SetAgentTracking(ctx, "untracked-chat", false, now); err != nil {
		t.Fatal(err)
	}
	if err := m.Store().UpsertAgentSubagent(ctx, "own-chat", domain.AgentSubagent{AgentID: "sub-1", AgentType: "Explore", StartedAt: now.Add(-time.Minute)}); err != nil {
		t.Fatal(err)
	}
	for _, tr := range []domain.WorkItemTransition{
		{Key: "HOT-1", At: now.Add(-10 * time.Hour), FromStatus: "Open", ToStatus: "In Development"},
		{Key: "HOT-1", At: now.Add(-4 * time.Hour), FromStatus: "In Development", ToStatus: "Testing"},
	} {
		tr := tr
		if err := m.Store().InsertWorkItemTransition(ctx, &tr); err != nil {
			t.Fatal(err)
		}
	}

	var detail struct {
		Item struct {
			Key        string `json:"key"`
			Title      string `json:"title"`
			Phase      string `json:"phase"`
			PhaseLabel string `json:"phase_label"`
			URL        string `json:"url"`
		} `json:"item"`
		Children      []string `json:"children"`
		Conversations []struct {
			Links []struct {
				Key string  `json:"key"`
				To  *string `json:"to"`
			} `json:"links"`
			Agent struct {
				ID             string `json:"id"`
				ShortID        string `json:"short_id"`
				Tracked        bool   `json:"tracked"`
				EffectiveState string `json:"effective_state"`
				Subagents      []struct {
					AgentID string `json:"agent_id"`
				} `json:"subagents"`
				Repos []struct {
					Branch string `json:"branch"`
				} `json:"repos"`
			} `json:"agent"`
		} `json:"conversations"`
		PhaseDurations []struct {
			Phase   string `json:"phase"`
			Label   string `json:"label"`
			Seconds int64  `json:"seconds"`
			Current bool   `json:"current"`
		} `json:"phase_durations"`
	}
	if status := request(t, srv.Client(), "GET", srv.URL+"/api/work-items/HOT-1", nil, &detail); status != http.StatusOK {
		t.Fatalf("status %d", status)
	}
	if detail.Item.Key != "HOT-1" || detail.Item.Phase != "testing" || detail.Item.PhaseLabel != "Testing" || detail.Item.URL != "" || len(detail.Children) != 1 {
		t.Fatalf("item = %+v children=%v", detail.Item, detail.Children)
	}
	ids := map[string]bool{}
	for _, c := range detail.Conversations {
		ids[c.Agent.ID] = true
		if c.Agent.ID == "own-chat" && (len(c.Agent.Subagents) != 1 || len(c.Agent.Repos) != 1 || c.Agent.Repos[0].Branch != "master" || c.Agent.ShortID != "own-chat") {
			t.Errorf("alt ajan ve dal gelmeli: %+v", c.Agent)
		}
		if c.Agent.ID == "past-chat" && (len(c.Links) != 1 || c.Links[0].To == nil || c.Agent.EffectiveState != domain.AgentEnded || !c.Agent.Tracked) {
			t.Errorf("bitmiş konuşma ended görünmeli, kapalı bağı olmalı: %+v", c)
		}
		if c.Agent.ID == "untracked-chat" && (c.Agent.Tracked || len(c.Links) != 1 || c.Links[0].To != nil) {
			t.Errorf("takipsiz konuşma tracked:false ile listelenmeli: %+v", c)
		}
	}
	if !ids["own-chat"] || !ids["child-chat"] || !ids["past-chat"] || !ids["untracked-chat"] || len(detail.Conversations) != 4 {
		t.Errorf("konuşmalar: %v", ids)
	}
	// Etkin olanlar önce (son olaya göre), bitmiş en sonda.
	var order []string
	for _, c := range detail.Conversations {
		order = append(order, c.Agent.ID)
	}
	if order[3] != "past-chat" || order[2] != "untracked-chat" {
		t.Errorf("sıra: %v", order)
	}
	// Bir konuşma aynı maddeye iki kez bağlandıysa tek satırda iki aralık görünür.
	if _, err := m.Store().OpenWorkItemLink(ctx, "past-chat", "HOT-1", domain.LinkSourceBranch, now.Add(-20*time.Hour)); err != nil {
		t.Fatal(err)
	}
	var again struct {
		Conversations []struct {
			Links []struct{} `json:"links"`
			Agent struct {
				ID string `json:"id"`
			} `json:"agent"`
		} `json:"conversations"`
	}
	request(t, srv.Client(), "GET", srv.URL+"/api/work-items/HOT-1", nil, &again)
	if len(again.Conversations) != 4 {
		t.Errorf("konuşma tekrarlanmamalı: %d", len(again.Conversations))
	}
	for _, c := range again.Conversations {
		if c.Agent.ID == "past-chat" && len(c.Links) != 2 {
			t.Errorf("past-chat iki aralıkla gelmeli: %d", len(c.Links))
		}
	}
	if len(detail.PhaseDurations) != 2 || detail.PhaseDurations[0].Phase != "development" || detail.PhaseDurations[0].Seconds != 6*3600 ||
		detail.PhaseDurations[1].Phase != "testing" || !detail.PhaseDurations[1].Current || detail.PhaseDurations[1].Label != "Testing" {
		t.Errorf("phase_durations = %+v", detail.PhaseDurations)
	}
	if status := request(t, srv.Client(), "GET", srv.URL+"/api/work-items/NOPE-1", nil, nil); status != http.StatusNotFound {
		t.Errorf("olmayan madde: %d", status)
	}
}

type timelineView struct {
	Entries []struct {
		Type  string `json:"type"`
		ID    string `json:"id"`
		Event *struct {
			ID   string `json:"id"`
			Kind string `json:"kind"`
		} `json:"event"`
		Transition *struct {
			ID       int64  `json:"id"`
			ToStatus string `json:"to_status"`
		} `json:"transition"`
	} `json:"entries"`
	NextCursor string `json:"next_cursor"`
}

func TestTimelineMergesTransitionsAndPages(t *testing.T) {
	srv, m := testServer(t)
	ctx := context.Background()
	base := time.Now().UTC().Add(-3 * time.Hour)
	seedItem(t, m, domain.WorkItem{Key: "HOT-1", Status: "Testing", Source: domain.WorkItemSourceManual})
	seedItem(t, m, domain.WorkItem{Key: "HOT-2", Status: "Testing", ParentKey: "HOT-1"})
	seedItem(t, m, domain.WorkItem{Key: "HOT-3", Status: "Testing", Source: domain.WorkItemSourceManual})
	seedLinked(t, m, "chat-a", domain.AgentWorking, "HOT-1", base, "/w/a")
	// 120 olay (uzun ömürlü madde): her 4.'sü çocuğa, her 3.'sü activity; 5 geçiş araya serpilir.
	for i := 0; i < 120; i++ {
		key, kind := "HOT-1", domain.EventKindCommit
		if i%4 == 0 {
			key = "HOT-2"
		}
		if i%3 == 0 {
			kind = domain.EventKindActivity
		}
		seedEvent(t, m, domain.AgentEvent{ID: fmt.Sprintf("ev-%03d", i), SessionID: "chat-a", At: base.Add(time.Duration(i) * time.Minute), Kind: kind, OK: true, WorkItem: key})
	}
	seedEvent(t, m, domain.AgentEvent{ID: "other", SessionID: "chat-a", At: base, Kind: domain.EventKindCommit, OK: true, WorkItem: "HOT-3"})
	for i := 0; i < 5; i++ {
		tr := domain.WorkItemTransition{Key: "HOT-1", At: base.Add(time.Duration(i*20+5) * time.Minute), ToStatus: fmt.Sprintf("S%d", i), Actor: "chat-a"}
		if err := m.Store().InsertWorkItemTransition(ctx, &tr); err != nil {
			t.Fatal(err)
		}
	}
	childTransition := domain.WorkItemTransition{Key: "HOT-2", At: base.Add(30 * time.Minute), ToStatus: "ÇocukDurum"}
	if err := m.Store().InsertWorkItemTransition(ctx, &childTransition); err != nil {
		t.Fatal(err)
	}

	var ids []string
	cursor, pages := "", 0
	for {
		var page timelineView
		path := "/api/work-items/HOT-1/timeline?limit=25"
		if cursor != "" {
			path += "&cursor=" + url.QueryEscape(cursor)
		}
		if status := request(t, srv.Client(), "GET", srv.URL+path, nil, &page); status != http.StatusOK {
			t.Fatalf("status %d", status)
		}
		if len(page.Entries) > 25 {
			t.Fatalf("sayfa sınırı aşıldı: %d", len(page.Entries))
		}
		for _, e := range page.Entries {
			ids = append(ids, e.ID)
		}
		pages++
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
		if pages > 20 {
			t.Fatal("imleç ilerlemiyor")
		}
	}
	// 120 olay + 5 geçiş + çocuğun geçişi; başka maddenin olayı yok; tekrar yok.
	if len(ids) != 126 || pages != 6 {
		t.Fatalf("%d satır, %d sayfa", len(ids), pages)
	}
	seen := map[string]bool{}
	transitions := 0
	for _, id := range ids {
		if seen[id] {
			t.Fatalf("tekrar: %s", id)
		}
		seen[id] = true
		if strings.HasPrefix(id, "t:") {
			transitions++
		}
	}
	if transitions != 6 || seen["e:other"] {
		t.Errorf("geçişler=%d other=%v", transitions, seen["e:other"])
	}

	// En yeni önce ve geçişler olaylarla zaman sırasında karışık: ilk sayfa en yeni olayla başlar.
	var first timelineView
	request(t, srv.Client(), "GET", srv.URL+"/api/work-items/HOT-1/timeline?limit=1", nil, &first)
	if len(first.Entries) != 1 || first.Entries[0].ID != "e:ev-119" || first.NextCursor == "" {
		t.Fatalf("first = %+v", first)
	}
	// Yalnız milestone'lar: activity olayları çıkar, geçişler kalır.
	var milestones timelineView
	request(t, srv.Client(), "GET", srv.URL+"/api/work-items/HOT-1/timeline?milestones=1&limit=200", nil, &milestones)
	for _, e := range milestones.Entries {
		if e.Event != nil && e.Event.Kind == domain.EventKindActivity {
			t.Fatalf("activity çıkmalı: %+v", e.Event)
		}
	}
	if len(milestones.Entries) != 126-40 { // 120 olayın 40'ı (i%3==0) activity
		t.Errorf("milestone sayısı %d", len(milestones.Entries))
	}
	if status := request(t, srv.Client(), "GET", srv.URL+"/api/work-items/HOT-1/timeline?cursor=bozuk", nil, nil); status != http.StatusBadRequest {
		t.Errorf("bozuk imleç: %d", status)
	}
	if status := request(t, srv.Client(), "GET", srv.URL+"/api/work-items/NOPE-1/timeline", nil, nil); status != http.StatusNotFound {
		t.Errorf("olmayan madde: %d", status)
	}
	var capped timelineView
	request(t, srv.Client(), "GET", srv.URL+"/api/work-items/HOT-1/timeline?limit=100000", nil, &capped)
	if len(capped.Entries) != 126 && len(capped.Entries) != 200 {
		t.Errorf("limit 200'e kırpılır: %d", len(capped.Entries))
	}
	if len(capped.Entries) > 200 {
		t.Errorf("limit aşıldı: %d", len(capped.Entries))
	}
}

func TestTimelineSessionFilter(t *testing.T) {
	srv, m := testServer(t)
	ctx := context.Background()
	base := time.Now().UTC().Add(-time.Hour)
	seedItem(t, m, domain.WorkItem{Key: "HOT-1", Status: "Testing", Source: domain.WorkItemSourceManual})
	seedLinked(t, m, "chat-aaaaaaaa", domain.AgentWorking, "HOT-1", base, "/w/a")
	seedLinked(t, m, "chat-bbbbbbbb", domain.AgentWorking, "", base, "/w/a")
	seedEvent(t, m, domain.AgentEvent{ID: "a1", SessionID: "chat-aaaaaaaa", At: base.Add(time.Minute), Kind: domain.EventKindCommit, OK: true, WorkItem: "HOT-1"})
	seedEvent(t, m, domain.AgentEvent{ID: "b1", SessionID: "chat-bbbbbbbb", At: base.Add(2 * time.Minute), Kind: domain.EventKindPush, OK: true, WorkItem: "HOT-1"})
	for _, tr := range []domain.WorkItemTransition{
		{Key: "HOT-1", At: base.Add(3 * time.Minute), ToStatus: "A'nın geçişi", Actor: "chat-aaa"},
		{Key: "HOT-1", At: base.Add(4 * time.Minute), ToStatus: "B'nin geçişi", Actor: "chat-bbb"},
		{Key: "HOT-1", At: base.Add(5 * time.Minute), ToStatus: "Gözlenen geçiş"},
	} {
		tr := tr
		if err := m.Store().InsertWorkItemTransition(ctx, &tr); err != nil {
			t.Fatal(err)
		}
	}
	var all, onlyA timelineView
	request(t, srv.Client(), "GET", srv.URL+"/api/work-items/HOT-1/timeline", nil, &all)
	if len(all.Entries) != 5 {
		t.Fatalf("hepsi: %d", len(all.Entries))
	}
	request(t, srv.Client(), "GET", srv.URL+"/api/work-items/HOT-1/timeline?session=chat-aaaaaaaa", nil, &onlyA)
	var got []string
	for _, e := range onlyA.Entries {
		got = append(got, e.ID)
	}
	if len(onlyA.Entries) != 2 || onlyA.Entries[0].Transition == nil || onlyA.Entries[0].Transition.ToStatus != "A'nın geçişi" || onlyA.Entries[1].ID != "e:a1" {
		t.Fatalf("yalnız A: %v", got)
	}
}

func TestExplicitLinkEndpoint(t *testing.T) {
	srv, m := testServer(t)
	ctx := context.Background()
	now := time.Now().UTC()
	seedAgent(t, m, domain.AgentSession{ID: "chat-aaaaaaaa", Client: "claude-code", Title: "Bir konuşma", LastEventAt: now})
	seedAgent(t, m, domain.AgentSession{ID: "untracked", Client: "claude-code", Title: "Takipsiz", LastEventAt: now})
	if err := m.Store().SetAgentTracking(ctx, "untracked", false, now); err != nil {
		t.Fatal(err)
	}
	seedEvent(t, m, domain.AgentEvent{ID: "pre", SessionID: "chat-aaaaaaaa", At: now.Add(-time.Minute), Kind: domain.EventKindActivity, OK: true})

	var view struct {
		ID       string `json:"id"`
		WorkItem string `json:"work_item"`
		ShortID  string `json:"short_id"`
	}
	if status := request(t, srv.Client(), "PUT", srv.URL+"/api/agents/chat-aaaaaaaa/work-item", map[string]string{"key": "HOT-77"}, &view); status != http.StatusOK || view.WorkItem != "HOT-77" || view.ShortID != "chat-aaa" {
		t.Fatalf("bağlama: %d %+v", status, view)
	}
	link, err := m.Store().CurrentWorkItemLink(ctx, "chat-aaaaaaaa")
	if err != nil || link.Key != "HOT-77" || link.Source != domain.LinkSourceExplicit {
		t.Fatalf("link = %+v %v", link, err)
	}
	if item, err := m.Store().WorkItem(ctx, "HOT-77"); err != nil || item.Key != "HOT-77" {
		t.Errorf("madde satırı oluşmalı: %+v %v", item, err)
	}
	// Mevcut maddesiz olay maddeye taşınır.
	if events, _, _ := m.Store().AgentEvents(ctx, "chat-aaaaaaaa", "", 10); len(events) != 1 || events[0].WorkItem != "HOT-77" {
		t.Errorf("olay maddeye taşınmalı: %+v", events)
	}
	// Başka maddeye açık bağ eskisini kapatır.
	request(t, srv.Client(), "PUT", srv.URL+"/api/agents/chat-aaaaaaaa/work-item", map[string]string{"key": "HOT-78"}, &view)
	if view.WorkItem != "HOT-78" {
		t.Errorf("view = %+v", view)
	}
	// Boş anahtar açık bağı temizler (omitempty alanlar eski değeri ezmesin diye görünüm sıfırlanır).
	view.WorkItem = ""
	view.ID = ""
	if status := request(t, srv.Client(), "PUT", srv.URL+"/api/agents/chat-aaaaaaaa/work-item", map[string]string{"key": ""}, &view); status != http.StatusOK || view.WorkItem != "" {
		t.Fatalf("temizleme: %d %+v", status, view)
	}
	if _, err := m.Store().CurrentWorkItemLink(ctx, "chat-aaaaaaaa"); err == nil {
		t.Error("açık bağ kapanmalı")
	}
	// Hatalar: geçersiz anahtar 400, bilinmeyen konuşma 404, takipsiz konuşma 409, yanlış yöntem 405, bilinmeyen alan 400.
	for _, c := range []struct {
		method, path string
		body         any
		want         int
	}{
		{"PUT", "/api/agents/chat-aaaaaaaa/work-item", map[string]string{"key": "bozuk anahtar"}, http.StatusBadRequest},
		{"PUT", "/api/agents/chat-aaaaaaaa/work-item", map[string]string{"key": "hoıt-1"}, http.StatusBadRequest}, // Türkçe harf anahtar değildir (büyük harfe çevrilmez)
		{"PUT", "/api/agents/chat-aaaaaaaa/work-item", map[string]string{"key": "hot-1"}, http.StatusOK},          // küçük harf normalleşir
		{"PUT", "/api/agents/ghost/work-item", map[string]string{"key": "HOT-1"}, http.StatusNotFound},
		{"PUT", "/api/agents/untracked/work-item", map[string]string{"key": "HOT-1"}, http.StatusConflict},
		{"PUT", "/api/agents/chat-aaaaaaaa/work-item", map[string]string{"anahtar": "HOT-1"}, http.StatusBadRequest},
		{"GET", "/api/agents/chat-aaaaaaaa/work-item", nil, http.StatusMethodNotAllowed},
	} {
		if status := request(t, srv.Client(), c.method, srv.URL+c.path, c.body, nil); status != c.want {
			t.Errorf("%s %s %v: %d, want %d", c.method, c.path, c.body, status, c.want)
		}
	}
	if _, err := m.Store().CurrentWorkItemLink(ctx, "untracked"); err == nil {
		t.Error("takipsiz konuşma bağlanmamalı")
	}
}

func TestWorkItemPatchEndpoint(t *testing.T) {
	srv, m := testServer(t)
	ctx := context.Background()
	seedItem(t, m, domain.WorkItem{Key: "HOT-1", Title: "Jira başlığı", TitleSource: domain.WorkItemTitleObserved, Status: "Testing", Source: domain.WorkItemSourceManual})
	var detail struct {
		Item struct {
			Title         string `json:"title"`
			TitleSource   string `json:"title_source"`
			Blocked       bool   `json:"blocked"`
			BlockedReason string `json:"blocked_reason"`
			Hidden        bool   `json:"hidden"`
		} `json:"item"`
		WaitingReason string `json:"waiting_reason"`
	}
	status := request(t, srv.Client(), "PUT", srv.URL+"/api/work-items/HOT-1", map[string]any{"title": "Benim başlığım", "blocked": true, "blocked_reason": "SQL Request bekliyor"}, &detail)
	if status != http.StatusOK || detail.Item.Title != "Benim başlığım" || detail.Item.TitleSource != domain.WorkItemTitleManual || !detail.Item.Blocked || detail.WaitingReason != "SQL Request bekliyor" {
		t.Fatalf("patch: %d %+v", status, detail)
	}
	// Elle başlık, sonradan gelen gözlemle ezilmez (başlık önceliği: manuel > not > gözlem).
	got, _ := m.Store().WorkItem(ctx, "HOT-1")
	if got.TitleSource != domain.WorkItemTitleManual {
		t.Fatalf("title_source = %q", got.TitleSource)
	}
	detail.Item.BlockedReason, detail.WaitingReason = "", ""
	request(t, srv.Client(), "PUT", srv.URL+"/api/work-items/HOT-1", map[string]any{"blocked": false}, &detail)
	if detail.Item.Blocked || detail.Item.BlockedReason != "" || detail.WaitingReason != "" {
		t.Errorf("blok kalktı: %+v", detail)
	}
	request(t, srv.Client(), "PUT", srv.URL+"/api/work-items/HOT-1", map[string]any{"hidden": true}, &detail)
	var board boardView
	request(t, srv.Client(), "GET", srv.URL+"/api/work-items", nil, &board)
	if len(board.keys("testing")) != 0 {
		t.Errorf("gizlenen madde tahtadan çıkmalı: %v", board.keys("testing"))
	}
	for _, c := range []struct {
		path string
		body any
		want int
	}{
		{"/api/work-items/HOT-1", map[string]any{"title": "  "}, http.StatusBadRequest},
		{"/api/work-items/HOT-1", map[string]any{"bilinmeyen": 1}, http.StatusBadRequest},
		{"/api/work-items/NOPE-1", map[string]any{"hidden": true}, http.StatusNotFound},
	} {
		if status := request(t, srv.Client(), "PUT", srv.URL+c.path, c.body, nil); status != c.want {
			t.Errorf("%s %v: %d, want %d", c.path, c.body, status, c.want)
		}
	}
	if status := request(t, srv.Client(), "DELETE", srv.URL+"/api/work-items/HOT-1", nil, nil); status != http.StatusMethodNotAllowed {
		t.Errorf("DELETE: %d", status)
	}
}

func TestWorkItemURLTemplateSetting(t *testing.T) {
	srv, m := testServer(t)
	seedItem(t, m, domain.WorkItem{Key: "HOT-1", Status: "Testing", Source: domain.WorkItemSourceManual})
	var settings map[string]any
	if status := request(t, srv.Client(), "PUT", srv.URL+"/api/settings", map[string]any{"work_item_url_template": "https://jira.example.com/browse/{key}"}, &settings); status != http.StatusOK || settings["work_item_url_template"] != "https://jira.example.com/browse/{key}" {
		t.Fatalf("ayar: %d %v", status, settings)
	}
	var board boardView
	request(t, srv.Client(), "GET", srv.URL+"/api/work-items", nil, &board)
	if board.Groups[2].Items[0].URL != "https://jira.example.com/browse/HOT-1" {
		t.Errorf("url = %q", board.Groups[2].Items[0].URL)
	}
	for _, bad := range []string{"javascript:alert(1)//{key}", "https://jira.example.com/browse/"} {
		if status := request(t, srv.Client(), "PUT", srv.URL+"/api/settings", map[string]any{"work_item_url_template": bad}, nil); status != http.StatusBadRequest {
			t.Errorf("%q: %d", bad, status)
		}
	}
	request(t, srv.Client(), "PUT", srv.URL+"/api/settings", map[string]any{"work_item_url_template": ""}, &settings)
	board = boardView{}
	request(t, srv.Client(), "GET", srv.URL+"/api/work-items", nil, &board)
	if board.Groups[2].Items[0].URL != "" {
		t.Errorf("şablon kalkınca url boş olmalı: %q", board.Groups[2].Items[0].URL)
	}
}

func TestTimelineKeepsPastEventsOfUntrackedConversations(t *testing.T) {
	srv, m := testServer(t)
	ctx := context.Background()
	base := time.Now().UTC().Add(-time.Hour)
	seedItem(t, m, domain.WorkItem{Key: "HOT-1", Status: "Testing", Source: domain.WorkItemSourceManual})
	seedLinked(t, m, "old-chat", domain.AgentEnded, "HOT-1", base, "/w/a")
	seedEvent(t, m, domain.AgentEvent{ID: "past", SessionID: "old-chat", At: base.Add(time.Minute), Kind: domain.EventKindCommit, OK: true, WorkItem: "HOT-1"})
	if err := m.Store().SetAgentTracking(ctx, "old-chat", false, base.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	var page timelineView
	request(t, srv.Client(), "GET", srv.URL+"/api/work-items/HOT-1/timeline", nil, &page)
	if len(page.Entries) != 1 || page.Entries[0].ID != "e:past" {
		t.Fatalf("takipsiz konuşmanın geçmiş olayı çizelgede kalmalı: %+v", page.Entries)
	}
}

func TestWorkItemWithoutStatusIsUnknownNotTodo(t *testing.T) {
	srv, m := testServer(t)
	seedItem(t, m, domain.WorkItem{Key: "HOT-1", Title: "Durumsuz", Source: domain.WorkItemSourceManual})
	seedItem(t, m, domain.WorkItem{Key: "HOT-2", Title: "Gerçekten yapılacak", Status: "To Do", StatusCategory: "todo", Source: domain.WorkItemSourceManual})
	var detail struct {
		Item struct {
			Phase      string `json:"phase"`
			PhaseLabel string `json:"phase_label"`
		} `json:"item"`
	}
	request(t, srv.Client(), "GET", srv.URL+"/api/work-items/HOT-1", nil, &detail)
	if detail.Item.Phase != "unknown" || detail.Item.PhaseLabel != "Durum bilinmiyor" {
		t.Errorf("detail = %+v", detail.Item)
	}
	var board boardView
	request(t, srv.Client(), "GET", srv.URL+"/api/work-items", nil, &board)
	if got := strings.Join(board.keys("unknown"), ","); got != "HOT-1" {
		t.Errorf("unknown = %q", got)
	}
	if got := strings.Join(board.keys("todo"), ","); got != "HOT-2" {
		t.Errorf("todo = %q", got)
	}
}

type recordDetail struct {
	Item struct {
		Key         string `json:"key"`
		Title       string `json:"title"`
		TitleSource string `json:"title_source"`
		Blocked     bool   `json:"blocked"`
		BlockedBy   string `json:"blocked_by"`
	} `json:"item"`
	Record map[string]string `json:"record"`
	Refs   []struct {
		URL       string `json:"url"`
		Label     string `json:"label"`
		Kind      string `json:"kind"`
		Note      string `json:"note"`
		SessionID string `json:"session_id"`
	} `json:"refs"`
	Updates []struct {
		ID        int64  `json:"id"`
		SessionID string `json:"session_id"`
		Source    string `json:"source"`
		Summary   string `json:"summary"`
		Changes   []struct {
			Field  string `json:"field"`
			Before string `json:"before"`
			After  string `json:"after"`
		} `json:"changes"`
	} `json:"updates"`
}

func TestPutRecordWritesUserUpdate(t *testing.T) {
	srv, m := testServer(t)
	seedItem(t, m, domain.WorkItem{Key: "HOT-1", Title: "Jira başlığı", TitleSource: domain.WorkItemTitleObserved, Status: "Testing", Source: domain.WorkItemSourceManual})
	var detail recordDetail
	status := request(t, srv.Client(), "PUT", srv.URL+"/api/work-items/HOT-1", map[string]any{
		"title": "Benim başlığım", "status_note": "Stage'de test ediliyor", "next_step": "PM onayı", "blocked_by": "DEV-21407", "open_points": "- SQL Request\n- UAT", "details": "## Ortam\nstage",
		"add_refs": []map[string]string{{"url": "https://jira.example.com/browse/HOT-1", "label": "Jira", "kind": "jira", "note": "ana bilet"}},
	}, &detail)
	if status != http.StatusOK {
		t.Fatalf("status %d", status)
	}
	if detail.Item.Title != "Benim başlığım" || detail.Item.TitleSource != domain.WorkItemTitleManual || !detail.Item.Blocked || detail.Item.BlockedBy != "DEV-21407" {
		t.Fatalf("item = %+v", detail.Item)
	}
	if detail.Record["status_note"] != "Stage'de test ediliyor" || detail.Record["next_step"] != "PM onayı" || detail.Record["open_points"] != "- SQL Request\n- UAT" || detail.Record["details"] != "## Ortam\nstage" || detail.Record["blocked_by"] != "DEV-21407" {
		t.Fatalf("record = %+v", detail.Record)
	}
	if len(detail.Refs) != 1 || detail.Refs[0].Label != "Jira" || detail.Refs[0].Kind != "jira" || detail.Refs[0].Note != "ana bilet" || detail.Refs[0].SessionID != "" {
		t.Fatalf("refs = %+v", detail.Refs)
	}
	// Kullanıcı yazımı kaynak "user", konuşmasız bir güncelleme satırı bırakır.
	if len(detail.Updates) != 1 || detail.Updates[0].Source != "user" || detail.Updates[0].SessionID != "" ||
		detail.Updates[0].Summary != "Başlık, Durum, Sıradaki, Blokaj, Kim blokluyor, Açık konular, Ayrıntılar, Linkler güncellendi" {
		t.Fatalf("updates = %+v", detail.Updates)
	}
	// Aynı yazım satır eklemez; temizleme boş metinle olur; link kaldırma URL ile.
	var again recordDetail
	request(t, srv.Client(), "PUT", srv.URL+"/api/work-items/HOT-1", map[string]any{"next_step": "PM onayı"}, &again)
	if len(again.Updates) != 1 {
		t.Errorf("değişiklik yoksa satır yok: %d", len(again.Updates))
	}
	var cleared recordDetail
	request(t, srv.Client(), "PUT", srv.URL+"/api/work-items/HOT-1", map[string]any{"next_step": "", "remove_refs": []string{"https://jira.example.com/browse/HOT-1"}}, &cleared)
	if cleared.Record["next_step"] != "" || len(cleared.Refs) != 0 || len(cleared.Updates) != 2 || cleared.Updates[0].Summary != "Sıradaki, Linkler güncellendi" {
		t.Fatalf("cleared = %+v", cleared)
	}
	// Açık blocked=false blokajı kaldırır, blocked_by'ı da temizler.
	var unblocked recordDetail
	request(t, srv.Client(), "PUT", srv.URL+"/api/work-items/HOT-1", map[string]any{"blocked": false}, &unblocked)
	if unblocked.Item.Blocked || unblocked.Record["blocked_by"] != "" {
		t.Fatalf("unblocked = %+v", unblocked)
	}
	// İstek bir konuşma kimliği iddia edemez; bilinmeyen alan reddedilir.
	for _, body := range []map[string]any{{"session_id": "s1", "next_step": "x"}, {"source": "agent"}, {"updates": []int{}}} {
		if status := request(t, srv.Client(), "PUT", srv.URL+"/api/work-items/HOT-1", body, nil); status != http.StatusBadRequest {
			t.Errorf("%v: %d", body, status)
		}
	}
	if status := request(t, srv.Client(), "PUT", srv.URL+"/api/work-items/NOPE-1", map[string]any{"next_step": "x"}, nil); status != http.StatusNotFound {
		t.Errorf("olmayan madde: %d", status)
	}
}

func TestPostWorkItemCreates(t *testing.T) {
	srv, m := testServer(t)
	ctx := context.Background()
	var created recordDetail
	if status := request(t, srv.Client(), "POST", srv.URL+"/api/work-items", map[string]string{"key": "HOT-500", "title": "Yeni madde"}, &created); status != http.StatusCreated {
		t.Fatalf("status %d", status)
	}
	if created.Item.Key != "HOT-500" || created.Item.Title != "Yeni madde" || created.Item.TitleSource != domain.WorkItemTitleManual {
		t.Fatalf("created = %+v", created)
	}
	item, err := m.Store().WorkItem(ctx, "HOT-500")
	if err != nil || item.Source != domain.WorkItemSourceManual {
		t.Fatalf("item = %+v %v", item, err)
	}
	// Var olan görünür madde 409; gizli madde gizlemesi kaldırılarak 200 döner; geçersiz anahtar ve boş başlık 400.
	if status := request(t, srv.Client(), "POST", srv.URL+"/api/work-items", map[string]string{"key": "HOT-500", "title": "Tekrar"}, nil); status != http.StatusConflict {
		t.Errorf("var olan: %d", status)
	}
	hidden := true
	if err = m.Store().PatchWorkItem(ctx, "HOT-500", store.WorkItemPatch{Hidden: &hidden}); err != nil {
		t.Fatal(err)
	}
	if status := request(t, srv.Client(), "POST", srv.URL+"/api/work-items", map[string]string{"key": "HOT-500", "title": "Tekrar"}, nil); status != http.StatusOK {
		t.Errorf("gizli madde: %d", status)
	}
	if item, _ = m.Store().WorkItem(ctx, "HOT-500"); item.Hidden || item.Title != "Yeni madde" {
		t.Errorf("gizleme kalkmalı, başlık korunmalı: %+v", item)
	}
	for _, body := range []map[string]string{{"key": "hoıt-1", "title": "x"}, {"key": "HOT-501", "title": "  "}, {"key": "", "title": "x"}} {
		if status := request(t, srv.Client(), "POST", srv.URL+"/api/work-items", body, nil); status != http.StatusBadRequest {
			t.Errorf("%v: %d", body, status)
		}
	}
	if status := request(t, srv.Client(), "DELETE", srv.URL+"/api/work-items", nil, nil); status != http.StatusMethodNotAllowed {
		t.Errorf("DELETE: %d", status)
	}
}

func TestAgentUpdateEndpointWritesAgentSourceWithoutSession(t *testing.T) {
	srv, _ := testServer(t)
	var out struct {
		Key      string            `json:"key"`
		UpdateID int64             `json:"update_id"`
		Summary  string            `json:"summary"`
		Record   map[string]string `json:"record"`
		Refs     []struct {
			URL string `json:"url"`
		} `json:"refs"`
	}
	body := map[string]any{"status_note": "Testte", "add_refs": []map[string]string{{"url": "https://mr/1", "kind": "mr"}}}
	if status := request(t, srv.Client(), "POST", srv.URL+"/api/work-items/HOT-77/agent-update", body, &out); status != http.StatusOK {
		t.Fatalf("status %d", status)
	}
	if out.Key != "HOT-77" || out.UpdateID == 0 || out.Summary != "Durum, Linkler güncellendi" || out.Record["status_note"] != "Testte" || len(out.Refs) != 1 {
		t.Fatalf("out = %+v", out)
	}
	var detail recordDetail
	request(t, srv.Client(), "GET", srv.URL+"/api/work-items/HOT-77", nil, &detail)
	if len(detail.Updates) != 1 || detail.Updates[0].Source != "agent" || detail.Updates[0].SessionID != "" || detail.Updates[0].ID != out.UpdateID {
		t.Fatalf("updates = %+v", detail.Updates)
	}
	// Değişiklik olmayan çağrı update_id 0 döner; geçersiz anahtar 400; konuşma kimliği iddiası reddedilir.
	var again struct {
		UpdateID int64 `json:"update_id"`
	}
	request(t, srv.Client(), "POST", srv.URL+"/api/work-items/HOT-77/agent-update", map[string]any{"status_note": "Testte"}, &again)
	if again.UpdateID != 0 {
		t.Errorf("update_id = %d", again.UpdateID)
	}
	if status := request(t, srv.Client(), "POST", srv.URL+"/api/work-items/bozuk/agent-update", map[string]any{}, nil); status != http.StatusBadRequest {
		t.Errorf("bozuk anahtar: %d", status)
	}
	if status := request(t, srv.Client(), "POST", srv.URL+"/api/work-items/HOT-77/agent-update", map[string]any{"session_id": "s1"}, nil); status != http.StatusBadRequest {
		t.Errorf("session_id: %d", status)
	}
	if status := request(t, srv.Client(), "GET", srv.URL+"/api/work-items/HOT-77/agent-update", nil, nil); status != http.StatusMethodNotAllowed {
		t.Errorf("GET: %d", status)
	}
}

func TestTimelineMergesUpdates(t *testing.T) {
	srv, m := testServer(t)
	ctx := context.Background()
	base := time.Now().UTC().Add(-time.Hour)
	seedItem(t, m, domain.WorkItem{Key: "HOT-1", Status: "Testing", Source: domain.WorkItemSourceManual})
	seedLinked(t, m, "chat-aaaaaaaa", domain.AgentWorking, "HOT-1", base, "/w/a")
	seedEvent(t, m, domain.AgentEvent{ID: "ev1", SessionID: "chat-aaaaaaaa", At: base.Add(time.Minute), Kind: domain.EventKindCommit, OK: true, WorkItem: "HOT-1"})
	write := func(at time.Time, session, source, text string) {
		t.Helper()
		if _, _, err := m.Store().ApplyWorkItemRecord(ctx, "HOT-1", domain.WorkItemRecordPatch{StatusNote: &text}, source, session, at); err != nil {
			t.Fatal(err)
		}
	}
	write(base.Add(2*time.Minute), "chat-aaaaaaaa", domain.UpdateSourceAgent, "Konuşmanın yazdığı")
	write(base.Add(3*time.Minute), "", domain.UpdateSourceUser, "Kullanıcının yazdığı")
	var page struct {
		Entries []map[string]any `json:"entries"`
	}
	request(t, srv.Client(), "GET", srv.URL+"/api/work-items/HOT-1/timeline", nil, &page)
	var types []string
	var withSession, withoutSession map[string]any
	for _, e := range page.Entries {
		types = append(types, e["type"].(string))
		if e["type"] == "update" {
			if e["session"] == nil {
				withoutSession = e
			} else {
				withSession = e
			}
		}
	}
	if strings.Join(types, ",") != "update,update,event" {
		t.Fatalf("sıra yeniden eskiye olmalı: %v", types)
	}
	session := withSession["session"].(map[string]any)
	if session["id"] != "chat-aaaaaaaa" || session["title"] != "Konuşma chat-aaaaaaaa" || session["color"] == nil || withSession["source"] != "agent" || withSession["summary"] != "Durum güncellendi" {
		t.Fatalf("konuşmalı satır: %+v", withSession)
	}
	changes := withSession["changes"].([]any)[0].(map[string]any)
	if changes["field"] != "status_note" || changes["after"] != "Konuşmanın yazdığı" {
		t.Errorf("changes = %+v", changes)
	}
	if v, present := withoutSession["session"]; !present || v != nil || withoutSession["source"] != "user" {
		t.Errorf("konuşmasız satırda session null olmalı: %+v", withoutSession)
	}
	// Konuşma süzgeci yalnız o konuşmanın güncellemesini ve olaylarını verir; milestone görünümü güncellemeleri tutar.
	var only struct {
		Entries []map[string]any `json:"entries"`
	}
	request(t, srv.Client(), "GET", srv.URL+"/api/work-items/HOT-1/timeline?session=chat-aaaaaaaa", nil, &only)
	if len(only.Entries) != 2 {
		t.Errorf("süzgeçli satırlar: %+v", only.Entries)
	}
	var milestones struct {
		Entries []map[string]any `json:"entries"`
	}
	request(t, srv.Client(), "GET", srv.URL+"/api/work-items/HOT-1/timeline?milestones=1", nil, &milestones)
	if len(milestones.Entries) != 3 {
		t.Errorf("milestone görünümü: %d", len(milestones.Entries))
	}
}

// TestBoardMembershipAndCardRecordFields: pano yalnız kayıt maddelerini (manual) ve aktif bağlı maddeleri gösterir (eski "note" kaynaklı satırlar girmez);
// kart Durum'un ilk satırını, Bloklu kartı Kim blokluyor alanını taşır.
func TestBoardMembershipAndCardRecordFields(t *testing.T) {
	srv, m := testServer(t)
	ctx := context.Background()
	seedItem(t, m, domain.WorkItem{Key: "HOT-1", Title: "Kayıt maddesi", Status: "Testing", Source: domain.WorkItemSourceManual})
	seedItem(t, m, domain.WorkItem{Key: "HOT-2", Title: "Yalnız gözlenen", Status: "Testing", Source: domain.WorkItemSourceObserved})
	seedItem(t, m, domain.WorkItem{Key: "HOT-9", Title: "Eski not satırı", Status: "Testing", Source: "note"})
	seedItem(t, m, domain.WorkItem{Key: "HOT-3", Title: "Gizli", Status: "Testing", Source: domain.WorkItemSourceManual, Hidden: true})
	var board boardView
	request(t, srv.Client(), "GET", srv.URL+"/api/work-items", nil, &board)
	if got := strings.Join(board.keys("testing"), ","); got != "HOT-1" {
		t.Fatalf("üyeler: %s", got)
	}
	// Elle eklenen madde panoya girer; bir sohbetin yazdığı kayıt gözlenen maddeyi de kayıt maddesi yapar.
	request(t, srv.Client(), "POST", srv.URL+"/api/work-items", map[string]string{"key": "HOT-50", "title": "Elle eklendi"}, nil)
	text := "Durum yazıldı"
	if _, _, err := m.Store().ApplyWorkItemRecord(ctx, "HOT-2", domain.WorkItemRecordPatch{StatusNote: &text}, domain.UpdateSourceAgent, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	request(t, srv.Client(), "GET", srv.URL+"/api/work-items", nil, &board)
	if got := strings.Join(board.keys("testing"), ","); got != "HOT-1,HOT-2" {
		t.Errorf("testing: %s", got)
	}
	if got := strings.Join(board.keys("unknown"), ","); got != "HOT-50" {
		t.Errorf("elle eklenen madde durumsuz gruptadır: %q", got)
	}
	multi := "İlk satır\nİkinci satır"
	by := "DEV-21407"
	if _, _, err := m.Store().ApplyWorkItemRecord(ctx, "HOT-1", domain.WorkItemRecordPatch{StatusNote: &multi, BlockedBy: &by}, domain.UpdateSourceUser, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	var cards struct {
		Groups []struct {
			ID    string `json:"id"`
			Items []struct {
				Key        string `json:"key"`
				StatusNote string `json:"status_note"`
				BlockedBy  string `json:"blocked_by"`
			} `json:"items"`
		} `json:"groups"`
	}
	request(t, srv.Client(), "GET", srv.URL+"/api/work-items", nil, &cards)
	var found bool
	for _, g := range cards.Groups {
		for _, item := range g.Items {
			if item.Key == "HOT-1" {
				found = true
				if g.ID != "blocked" || item.StatusNote != "İlk satır" || item.BlockedBy != "DEV-21407" {
					t.Errorf("kart = %s %+v", g.ID, item)
				}
			}
		}
	}
	if !found {
		t.Error("HOT-1 kartı yok")
	}
	if status := request(t, srv.Client(), "POST", srv.URL+"/api/work-items/import-notes", map[string]any{"confirm": true}, nil); status != http.StatusNotFound && status != http.StatusBadRequest && status != http.StatusMethodNotAllowed {
		t.Errorf("içe aktarma ucu kalmamalı: %d", status)
	}
}

func TestWorkItemRefsCarryRelationsOverHTTP(t *testing.T) {
	srv, m := testServer(t)
	seedItem(t, m, domain.WorkItem{Key: "HOT-3", Title: "Madde", Source: domain.WorkItemSourceManual})
	var detail struct {
		Item struct {
			Blocked   bool   `json:"blocked"`
			BlockedBy string `json:"blocked_by"`
		} `json:"item"`
		Refs []struct {
			RefID    string `json:"ref_id"`
			URL      string `json:"url"`
			Label    string `json:"label"`
			Kind     string `json:"kind"`
			Relation string `json:"relation"`
			Owner    string `json:"owner"`
			Since    string `json:"since"`
			Status   string `json:"status"`
		} `json:"refs"`
	}
	status := request(t, srv.Client(), "PUT", srv.URL+"/api/work-items/HOT-3", map[string]any{"add_refs": []map[string]string{
		{"label": "Meta onayı", "kind": "external", "relation": "blocked_by", "owner": "WhatsApp ekibi", "since": "2026-12-02"},
		{"url": "https://jira/AIHOT-912", "kind": "analysis", "relation": "related", "status": "in_review"},
	}}, &detail)
	if status != http.StatusOK || len(detail.Refs) != 2 {
		t.Fatalf("status %d refs %+v", status, detail.Refs)
	}
	var blocker string
	for _, ref := range detail.Refs {
		if ref.Kind == "external" {
			blocker = ref.RefID
			if ref.URL != "" || ref.Relation != "blocked_by" || ref.Owner != "WhatsApp ekibi" || ref.Since != "2026-12-02" {
				t.Errorf("bloklayan = %+v", ref)
			}
		}
	}
	if !detail.Item.Blocked || detail.Item.BlockedBy != "Meta onayı" || blocker == "" {
		t.Fatalf("madde = %+v blocker=%q", detail.Item, blocker)
	}
	// Geçersiz girdi 400: ilişki, since biçimi ve uzunluk sınırı.
	for _, ref := range []map[string]string{{"url": "https://a", "relation": "parent"}, {"url": "https://a", "since": "dün"}, {"url": "https://a", "owner": strings.Repeat("o", 81)}, {"kind": "external"}} {
		if status = request(t, srv.Client(), "PUT", srv.URL+"/api/work-items/HOT-3", map[string]any{"add_refs": []map[string]string{ref}}, nil); status != http.StatusBadRequest {
			t.Errorf("%v: %d", ref, status)
		}
	}
	// ref_id ile silinir (adressiz bağ için tek yol); agent ucu da aynı alanları taşır.
	status = request(t, srv.Client(), "PUT", srv.URL+"/api/work-items/HOT-3", map[string]any{"remove_refs": []string{blocker}}, &detail)
	if status != http.StatusOK || len(detail.Refs) != 1 || !detail.Item.Blocked {
		t.Fatalf("silme: %d %+v", status, detail)
	}
	var agent struct {
		Refs []struct {
			Relation string `json:"relation"`
			Owner    string `json:"owner"`
		} `json:"refs"`
	}
	status = request(t, srv.Client(), "POST", srv.URL+"/api/work-items/HOT-3/agent-update", map[string]any{"add_refs": []map[string]string{{"label": "DevOps", "kind": "external", "relation": "blocked_by", "owner": "DevOps"}}}, &agent)
	if status != http.StatusOK || len(agent.Refs) != 2 {
		t.Fatalf("agent: %d %+v", status, agent)
	}
}

func TestJourneyPicksTheLatestMRPipelineAndDeployPerEnvironment(t *testing.T) {
	at := func(m int) time.Time { return time.Date(2026, 12, 10, 12, m, 0, 0, time.UTC) }
	// Yeniden eskiye sıralı.
	got := journeyOf([]domain.AgentEvent{
		{Kind: "deploy", At: at(50), OK: true, Summary: "Deploy etti: prod-deployer #9 ✓", Refs: map[string]any{"job": "prod-deployer", "version": "v16.3.43"}},
		{Kind: "mr", At: at(40), OK: true, Summary: "MR açtı: hotel !7861", Refs: map[string]any{"url": "https://git/mr/7861"}},
		{Kind: "deploy", At: at(30), OK: false, Summary: "Stage deploy düştü: stage-deployer #8 ✗", Refs: map[string]any{"job": "stage-deployer", "env": "stage", "version": "v16.3.42-stage"}},
		{Kind: "deploy", At: at(20), OK: true, Summary: "Stage'e deploy etti: stage-deployer #7 ✓", Refs: map[string]any{"job": "stage-deployer"}},
		{Kind: "mr", At: at(10), OK: true, Summary: "MR açtı: hotel !7000"},
		{Kind: "deploy", At: at(5), OK: true, Summary: "Deploy etti: bilinmeyen #1 ✓", Refs: map[string]any{"job": "hot/deployer"}},
	})
	if got["mr"] == nil || got["mr"].Summary != "MR açtı: hotel !7861" || got["mr"].URL != "https://git/mr/7861" {
		t.Errorf("mr = %+v", got["mr"])
	}
	if got["deploy_prod"] == nil || got["deploy_prod"].Version != "v16.3.43" {
		t.Errorf("prod = %+v", got["deploy_prod"])
	}
	if got["deploy_stage"] == nil || got["deploy_stage"].OK || got["deploy_stage"].Version != "v16.3.42-stage" {
		t.Errorf("stage son olay (düşen) olmalı: %+v", got["deploy_stage"])
	}
	if got["pipeline"] != nil || len(got) != 3 {
		t.Errorf("olmayan ve bilinmeyen ortamlar şeride konmamalı: %+v", got)
	}
}

// AgentShell fazı doluysa tahta ve madde sayfası onu kullanır, boşsa Jira'dan türer; ikisi ayrı sunulur ve geçersiz faz 400 alır.
func TestAgentShellPhaseOverridesJiraPhaseOverHTTP(t *testing.T) {
	srv, m := testServer(t)
	seedItem(t, m, domain.WorkItem{Key: "HOT-9", Title: "Backlog'daki ama kodlanan", Status: "Backlog", Source: domain.WorkItemSourceManual})
	var detail struct {
		Item struct {
			Phase           string   `json:"phase"`
			AgentShellPhase string   `json:"agentshell_phase"`
			SprintEvents    []string `json:"sprint_events"`
			JiraPhase       string   `json:"jira_phase"`
			JiraPhaseLabel  string   `json:"jira_phase_label"`
		} `json:"item"`
		Updates []struct {
			Source  string `json:"source"`
			Summary string `json:"summary"`
			Changes []struct {
				Field  string `json:"field"`
				Before string `json:"before"`
				After  string `json:"after"`
			} `json:"changes"`
		} `json:"updates"`
	}
	request(t, srv.Client(), "GET", srv.URL+"/api/work-items/HOT-9", nil, &detail)
	if detail.Item.Phase != "todo" || detail.Item.AgentShellPhase != "" || detail.Item.JiraPhase != "todo" {
		t.Fatalf("boş faz Jira'dan türemeli: %+v", detail.Item)
	}
	if status := request(t, srv.Client(), "PUT", srv.URL+"/api/work-items/HOT-9", map[string]any{"phase": "development"}, &detail); status != http.StatusOK {
		t.Fatalf("status %d", status)
	}
	if detail.Item.Phase != "development" || detail.Item.AgentShellPhase != "development" || detail.Item.JiraPhase != "todo" || detail.Item.JiraPhaseLabel != "Yapılacak" {
		t.Fatalf("override kazanmalı, Jira fazı ayrı kalmalı: %+v", detail.Item)
	}
	if len(detail.Updates) != 1 || detail.Updates[0].Source != "user" || detail.Updates[0].Summary != "Faz güncellendi" || detail.Updates[0].Changes[0].Field != "phase" || detail.Updates[0].Changes[0].After != "development" {
		t.Fatalf("faz güncelleme satırı: %+v", detail.Updates)
	}
	var board boardView
	request(t, srv.Client(), "GET", srv.URL+"/api/work-items", nil, &board)
	if keys := board.keys("development"); len(keys) != 1 || keys[0] != "HOT-9" {
		t.Fatalf("tahta override ile gruplanmalı: %+v", board)
	}
	for _, group := range board.Groups {
		for _, item := range group.Items {
			if item.Key == "HOT-9" && (item.Phase != "development" || item.AgentShellPhase != "development" || item.JiraPhase != "todo") {
				t.Fatalf("kart iki fazı da taşımalı: %+v", item)
			}
		}
	}
	// Geçersiz faz 400 (PUT ve ajan ucu); ajan ucu kaynağı agent yazar; boş faz Jira'ya döner.
	for _, path := range []string{"/api/work-items/HOT-9", "/api/work-items/HOT-9/agent-update"} {
		method := "PUT"
		if strings.HasSuffix(path, "agent-update") {
			method = "POST"
		}
		if status := request(t, srv.Client(), method, srv.URL+path, map[string]any{"phase": "done"}, nil); status != http.StatusBadRequest {
			t.Errorf("%s geçersiz faz: %d", path, status)
		}
	}
	var agent struct {
		Phase string `json:"phase"`
	}
	request(t, srv.Client(), "POST", srv.URL+"/api/work-items/HOT-9/agent-update", map[string]any{"phase": ""}, &agent)
	if agent.Phase != "todo" {
		t.Errorf("boş faz Jira'ya dönmeli: %q", agent.Phase)
	}
	cleared := detail
	cleared.Item.AgentShellPhase = ""
	request(t, srv.Client(), "GET", srv.URL+"/api/work-items/HOT-9", nil, &cleared)
	detail = cleared
	if detail.Item.Phase != "todo" || detail.Item.AgentShellPhase != "" || len(detail.Updates) != 2 || detail.Updates[0].Source != "agent" {
		t.Fatalf("temizleme: %+v", detail)
	}
}

// Durum eşlemesi Ayarlar'dan düzenlenir (yalnız panelden), yerleşik adlarla tohumlanır ve eşlemede olmayan ad kartta "bilinmeyen statü" işaretlenir.
func TestPhaseMapSettingSeedsEditsAndFlagsUnmappedStatus(t *testing.T) {
	srv, m := testServer(t)
	seedItem(t, m, domain.WorkItem{Key: "HOT-1", Status: "Doğrulamaya Hazır", Source: domain.WorkItemSourceManual})
	seedItem(t, m, domain.WorkItem{Key: "HOT-2", Status: "Kontrol Bekliyor", StatusCategory: "in_progress", Source: domain.WorkItemSourceManual})
	seedItem(t, m, domain.WorkItem{Key: "HOT-3", Status: "", Source: domain.WorkItemSourceManual})
	var settings struct {
		PhaseMap map[string]string `json:"work_item_phase_map"`
	}
	request(t, srv.Client(), "GET", srv.URL+"/api/settings", nil, &settings)
	if settings.PhaseMap["Doğrulamaya Hazır"] != "uat" || settings.PhaseMap["Backlog"] != "todo" || settings.PhaseMap["Resolved"] != "live" {
		t.Fatalf("tohum eşleme: %v", settings.PhaseMap)
	}
	var board boardView
	request(t, srv.Client(), "GET", srv.URL+"/api/work-items", nil, &board)
	find := func(key string) (phase string, unmapped bool) {
		for _, group := range board.Groups {
			for _, item := range group.Items {
				if item.Key == key {
					return item.Phase, item.StatusUnmapped
				}
			}
		}
		t.Fatalf("%s tahtada yok", key)
		return
	}
	if phase, unmapped := find("HOT-1"); phase != "uat" || unmapped {
		t.Errorf("Doğrulamaya Hazır uat olmalı: %s %v", phase, unmapped)
	}
	// Eşlemede olmayan ad kategoriye düşer ve işaretlenir; boş durum "eşle" çipi almaz (o başka bir durumdur).
	if phase, unmapped := find("HOT-2"); phase != "development" || !unmapped {
		t.Errorf("eşlenmemiş ad kategoriye düşmeli ve işaretlenmeli: %s %v", phase, unmapped)
	}
	if phase, unmapped := find("HOT-3"); phase != "unknown" || unmapped {
		t.Errorf("boş durum unknown, eşle çipi yok: %s %v", phase, unmapped)
	}
	// Panel dışı istek 403; geçersiz eşleme 400; panelden yazılınca board yeni eşlemeyi kullanır.
	custom := map[string]any{"work_item_phase_map": map[string]string{"Kontrol Bekliyor": "testing", "Doğrulamaya Hazır": "uat"}}
	if status, _ := panelDo(t, srv, http.MethodPut, "/api/settings", custom, map[string]string{}); status != http.StatusForbidden {
		t.Errorf("panel dışı: %d", status)
	}
	for _, bad := range []map[string]string{{"": "todo"}, {"A": "done"}, {"A": ""}, {"A": "todo", " a ": "live"}} {
		if status, _ := panelDo(t, srv, http.MethodPut, "/api/settings", map[string]any{"work_item_phase_map": bad}, nil); status != http.StatusBadRequest {
			t.Errorf("%v: %d", bad, status)
		}
	}
	if status, raw := panelDo(t, srv, http.MethodPut, "/api/settings", custom, nil); status != http.StatusOK {
		t.Fatalf("panel: %d %s", status, raw)
	}
	board = boardView{}
	request(t, srv.Client(), "GET", srv.URL+"/api/work-items", nil, &board)
	if phase, unmapped := find("HOT-2"); phase != "testing" || unmapped {
		t.Errorf("eşleme yazılınca testing ve işaretsiz olmalı: %s %v", phase, unmapped)
	}
	// Eşlemeden çıkarılan ad artık bilinmeyen statüdür.
	if status, _ := panelDo(t, srv, http.MethodPut, "/api/settings", map[string]any{"work_item_phase_map": map[string]string{"Testing": "testing"}}, nil); status != http.StatusOK {
		t.Fatal("eşleme yazılamadı")
	}
	board = boardView{}
	request(t, srv.Client(), "GET", srv.URL+"/api/work-items", nil, &board)
	if _, unmapped := find("HOT-1"); !unmapped {
		t.Error("eşlemeden çıkan ad işaretlenmeli")
	}
	var detail struct {
		Item struct {
			StatusUnmapped bool     `json:"status_unmapped"`
			SprintEvents   []string `json:"sprint_events"`
		} `json:"item"`
	}
	request(t, srv.Client(), "GET", srv.URL+"/api/work-items/HOT-1", nil, &detail)
	if !detail.Item.StatusUnmapped {
		t.Error("madde sayfası da işaretlemeli")
	}
}

// Jira durumu boş madde için update_work_item yanıtı uyarı taşır; durumu bilinen maddede uyarı yoktur.
func TestAgentUpdateWarnsWhenJiraStatusIsUnknown(t *testing.T) {
	srv, m := testServer(t)
	seedItem(t, m, domain.WorkItem{Key: "HOT-5", Status: "Testing", Source: domain.WorkItemSourceManual})
	var empty, known struct {
		Warning string `json:"warning"`
	}
	request(t, srv.Client(), "POST", srv.URL+"/api/work-items/HOT-6/agent-update", map[string]any{"status_note": "x"}, &empty)
	if empty.Warning != "Jira durumu bilinmiyor, jira_get_issue(HOT-6) çağır" {
		t.Errorf("warning = %q", empty.Warning)
	}
	request(t, srv.Client(), "POST", srv.URL+"/api/work-items/HOT-5/agent-update", map[string]any{"status_note": "x"}, &known)
	if known.Warning != "" {
		t.Errorf("durumu bilinen maddede uyarı olmamalı: %q", known.Warning)
	}
}

// Sprint süzgeci: aralıkta bir şey olan ya da o sırada açık olan maddeler üyedir; biten madde yalnız bittiği sprintte (ve açıktaydığı sprintlerde) görünür,
// kartlar "bu sprintte başladı / bitti" çipi taşır ve diğer süzgeçler (faz, başlangıç, bitiş) birlikte çalışır.
func TestBoardSprintFilterMembershipChipsAndDateFilters(t *testing.T) {
	srv, m := testServer(t)
	ctx := context.Background()
	now := time.Now()
	thisMonth := func(day int) time.Time { return time.Date(now.Year(), now.Month(), day, 10, 0, 0, 0, time.Local) }
	lastMonth := func(day int) time.Time { return time.Date(now.Year(), now.Month()-1, day, 10, 0, 0, 0, time.Local) }
	transition := func(key, from, to string, at time.Time) {
		tr := domain.WorkItemTransition{Key: key, At: at, FromStatus: from, ToStatus: to}
		if err := m.Store().InsertWorkItemTransition(ctx, &tr); err != nil {
			t.Fatal(err)
		}
	}
	// A: bu ay başladı, bu ay hâlâ açık. B: geçen ay başlayıp geçen ay bitti. C: geçen ay başladı, hâlâ açık. D: hiç geçmişi olmayan taze madde.
	seedItem(t, m, domain.WorkItem{Key: "A-1", Status: "In Development", Source: domain.WorkItemSourceManual, UpdatedAt: thisMonth(16)})
	transition("A-1", "To Do", "In Development", thisMonth(15))
	seedItem(t, m, domain.WorkItem{Key: "B-1", Status: "Done", Source: domain.WorkItemSourceManual, StatusChangedAt: lastMonth(12), UpdatedAt: lastMonth(12)})
	transition("B-1", "To Do", "In Progress", lastMonth(5))
	transition("B-1", "In Progress", "Done", lastMonth(12))
	seedItem(t, m, domain.WorkItem{Key: "C-1", Status: "Testing", Source: domain.WorkItemSourceManual, UpdatedAt: lastMonth(20)})
	transition("C-1", "To Do", "In Development", lastMonth(6))
	seedItem(t, m, domain.WorkItem{Key: "D-1", Status: "Backlog", Source: domain.WorkItemSourceManual, UpdatedAt: now})

	keysOf := func(query string) (board boardView, keys map[string]bool) {
		t.Helper()
		board = boardView{}
		if status := request(t, srv.Client(), "GET", srv.URL+"/api/work-items"+query, nil, &board); status != http.StatusOK {
			t.Fatalf("%s: %d", query, status)
		}
		keys = map[string]bool{}
		for _, group := range board.Groups {
			for _, item := range group.Items {
				keys[item.Key] = true
			}
		}
		return
	}
	_, current := keysOf("?sprint=current")
	if !current["A-1"] || !current["C-1"] || !current["D-1"] || current["B-1"] {
		t.Errorf("bu sprint: %v", current)
	}
	previousID := lastMonth(1).Format("2006-01")
	_, previous := keysOf("?sprint=" + previousID)
	if !previous["B-1"] || !previous["C-1"] || previous["A-1"] || previous["D-1"] {
		t.Errorf("geçen sprint (B bitti, C açıktaydı): %v", previous)
	}
	// Süzgeçsiz tahta değişmez (eski biten madde 30 günlük pencereyi aşmış olabilir) ve "all" süzgeç sayılmaz.
	_, all := keysOf("?sprint=all")
	if !all["A-1"] || !all["D-1"] {
		t.Errorf("all: %v", all)
	}
	// Çipler ve tarihler: geçen sprintte B hem başladı hem bitti, bu sprintte A başladı.
	prevBoard, _ := keysOf("?sprint=" + previousID)
	var chips map[string][]string = map[string][]string{}
	for _, group := range prevBoard.Groups {
		for _, item := range group.Items {
			chips[item.Key] = item.SprintEvents
		}
	}
	if got := chips["B-1"]; len(got) != 3 || got[0] != "started" || got[1] != "live" || got[2] != "done" {
		t.Errorf("B çipleri: %v", got)
	}
	if got := chips["C-1"]; len(got) != 1 || got[0] != "started" {
		t.Errorf("C çipleri: %v", got)
	}
	if prevBoard.Sprint == nil || prevBoard.Sprint.ID != previousID || len(prevBoard.Sprints) != 4 || !prevBoard.Sprints[3].Current {
		t.Errorf("sprint bilgisi: %+v %+v", prevBoard.Sprint, prevBoard.Sprints)
	}
	// Diğer süzgeçler.
	_, byPhase := keysOf("?phase=testing")
	if !byPhase["C-1"] || byPhase["A-1"] {
		t.Errorf("faz: %v", byPhase)
	}
	_, started := keysOf("?started_from=" + thisMonth(1).Format("2006-01-02") + "&started_to=" + thisMonth(28).Format("2006-01-02"))
	if !started["A-1"] || started["C-1"] || started["B-1"] {
		t.Errorf("başlangıç aralığı: %v", started)
	}
	_, done := keysOf("?done_from=" + lastMonth(1).Format("2006-01-02") + "&done_to=" + lastMonth(28).Format("2006-01-02"))
	if !done["B-1"] || len(done) != 1 {
		t.Errorf("bitiş aralığı: %v", done)
	}
	for _, bad := range []string{"?sprint=nisan", "?phase=bitti", "?started_from=dun", "?blocked_in=2026-13"} {
		if status := request(t, srv.Client(), "GET", srv.URL+"/api/work-items"+bad, nil, nil); status != http.StatusBadRequest {
			t.Errorf("%s: %d", bad, status)
		}
	}
}

// Madde sayfası türetilmiş tarihleri, bloklu dönemleri ve faz geçmişini verir; açık başlangıç ve bitiş türetilenin yerine geçer ve güncelleme satırına yazılır.
func TestItemDetailDatesBlockedPeriodsAndExplicitOverride(t *testing.T) {
	srv, m := testServer(t)
	ctx := context.Background()
	seedItem(t, m, domain.WorkItem{Key: "HOT-5", Status: "Testing", Source: domain.WorkItemSourceManual})
	at := time.Date(2026, 12, 2, 10, 0, 0, 0, time.Local)
	for i, to := range []string{"In Development", "Testing"} {
		tr := domain.WorkItemTransition{Key: "HOT-5", At: at.AddDate(0, 0, i*2), ToStatus: to}
		if err := m.Store().InsertWorkItemTransition(ctx, &tr); err != nil {
			t.Fatal(err)
		}
	}
	// Bloklan ve çöz: iki güncelleme satırı.
	if _, _, err := m.Store().ApplyWorkItemRecord(ctx, "HOT-5", domain.WorkItemRecordPatch{BlockedBy: strPtr("DEV-1")}, domain.UpdateSourceAgent, "", at.AddDate(0, 0, 1)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := m.Store().ApplyWorkItemRecord(ctx, "HOT-5", domain.WorkItemRecordPatch{Blocked: boolRef(false)}, domain.UpdateSourceUser, "", at.AddDate(0, 0, 3)); err != nil {
		t.Fatal(err)
	}
	type view struct {
		StartedAt       *time.Time `json:"started_at"`
		DoneAt          *time.Time `json:"done_at"`
		StartedExplicit bool       `json:"started_explicit"`
		Blocked         []struct {
			Start time.Time  `json:"start"`
			End   *time.Time `json:"end"`
			Days  float64    `json:"days"`
		} `json:"blocked_periods"`
		BlockedTotal float64 `json:"blocked_total_days"`
		History      []struct {
			Phase  string `json:"phase"`
			Source string `json:"source"`
		} `json:"phase_history"`
	}
	var got view
	request(t, srv.Client(), "GET", srv.URL+"/api/work-items/HOT-5", nil, &got)
	if got.StartedAt == nil || !got.StartedAt.Equal(at) || got.DoneAt != nil || got.StartedExplicit {
		t.Errorf("türetilmiş: %+v", got)
	}
	if len(got.Blocked) != 1 || got.Blocked[0].End == nil || got.Blocked[0].Days != 2 || got.BlockedTotal != 2 {
		t.Errorf("bloklu dönem: %+v", got.Blocked)
	}
	if len(got.History) != 2 || got.History[0].Phase != "development" || got.History[1].Phase != "testing" || got.History[0].Source != "jira" {
		t.Errorf("faz geçmişi: %+v", got.History)
	}
	// Açık başlangıç/bitiş (PUT: kullanıcı) kazanır; geçersiz tarih 400; boş metin türetilene döndürür.
	var explicit view
	if status := request(t, srv.Client(), "PUT", srv.URL+"/api/work-items/HOT-5", map[string]any{"started_at": "2026-11-20", "live_at": "2026-12-08", "done_at": "2026-12-09T08:00:00Z"}, &explicit); status != http.StatusOK {
		t.Fatalf("PUT: %d", status)
	}
	if explicit.StartedAt == nil || explicit.StartedAt.In(time.Local).Format("2006-01-02") != "2026-11-20" || !explicit.StartedExplicit || explicit.DoneAt == nil {
		t.Errorf("açık değer: %+v", explicit)
	}
	if status := request(t, srv.Client(), "PUT", srv.URL+"/api/work-items/HOT-5", map[string]any{"started_at": "dün"}, nil); status != http.StatusBadRequest {
		t.Errorf("geçersiz tarih: %d", status)
	}
	var updates struct {
		Updates []struct {
			Summary string `json:"summary"`
		} `json:"updates"`
	}
	request(t, srv.Client(), "GET", srv.URL+"/api/work-items/HOT-5", nil, &updates)
	if updates.Updates[0].Summary != "Başlangıç, Canlıya çıkış, Jira Done güncellendi" {
		t.Errorf("satır: %q", updates.Updates[0].Summary)
	}
	var cleared view
	request(t, srv.Client(), "PUT", srv.URL+"/api/work-items/HOT-5", map[string]any{"started_at": "", "done_at": ""}, &cleared)
	if cleared.StartedExplicit || cleared.StartedAt == nil || !cleared.StartedAt.Equal(at) || cleared.DoneAt != nil {
		t.Errorf("temizleme: %+v", cleared)
	}
}

// Sprint değişiklikleri yalnız panelden yazılır, doğrulanır ve liste uçunda görünür.
func TestWorkSprintsSettingAndList(t *testing.T) {
	srv, _ := testServer(t)
	now := time.Now()
	id := now.Format("2006-01")
	override := map[string]any{"work_sprints": map[string]any{id: map[string]string{"name": "Odak sprinti"}}}
	if status, _ := panelDo(t, srv, http.MethodPut, "/api/settings", override, map[string]string{}); status != http.StatusForbidden {
		t.Errorf("panel dışı: %d", status)
	}
	for _, bad := range []map[string]any{{"work_sprints": map[string]any{"aralik": map[string]string{}}}, {"work_sprints": map[string]any{id: map[string]string{"start": "x"}}}} {
		if status, _ := panelDo(t, srv, http.MethodPut, "/api/settings", bad, nil); status != http.StatusBadRequest {
			t.Errorf("%v: %d", bad, status)
		}
	}
	if status, raw := panelDo(t, srv, http.MethodPut, "/api/settings", override, nil); status != http.StatusOK {
		t.Fatalf("panel: %d %s", status, raw)
	}
	var list struct {
		Sprints []struct {
			ID         string `json:"id"`
			Name       string `json:"name"`
			Overridden bool   `json:"overridden"`
			Current    bool   `json:"current"`
		} `json:"sprints"`
	}
	request(t, srv.Client(), "GET", srv.URL+"/api/work-sprints", nil, &list)
	if len(list.Sprints) != 10 {
		t.Fatalf("liste: %+v", list.Sprints)
	}
	current := list.Sprints[6]
	if current.ID != id || !current.Current || !current.Overridden || current.Name != "Odak sprinti" || list.Sprints[5].Overridden {
		t.Errorf("güncel: %+v", current)
	}
	// Boş nesne hepsini varsayılana döndürür.
	panelDo(t, srv, http.MethodPut, "/api/settings", map[string]any{"work_sprints": map[string]any{}}, nil)
	request(t, srv.Client(), "GET", srv.URL+"/api/work-sprints", nil, &list)
	if list.Sprints[6].Overridden || list.Sprints[6].Name == "Odak sprinti" {
		t.Errorf("sıfırlama: %+v", list.Sprints[6])
	}
}

func strPtr(v string) *string { return &v }

// Adımlar ve iç içe linkler HTTP üzerinden: PUT ve agent-update aynı alanları alır; tahta kartı "Adım 2/3" bilgisini, madde sayfası adımları ve linklerin üstünü taşır.
func TestItemStepsAndNestedRefsOverHTTP(t *testing.T) {
	srv, m := testServer(t)
	seedItem(t, m, domain.WorkItem{Key: "HOT-40093", Status: "In Development", Source: domain.WorkItemSourceManual})
	body := map[string]any{
		"steps": []map[string]string{{"title": "SQL Request 1", "status": "done"}, {"title": "Deployment", "status": "current"}, {"title": "SQL Request 2"}},
		"add_refs": []map[string]string{
			{"url": "https://jira.example.com/browse/HOT-36500", "label": "HOT-36500", "kind": "jira", "parent": "HOT-41748"},
			{"url": "https://jira.example.com/browse/HOT-41748", "label": "HOT-41748", "kind": "jira"},
		},
	}
	var agent struct {
		Summary string `json:"summary"`
	}
	if status := request(t, srv.Client(), "POST", srv.URL+"/api/work-items/HOT-40093/agent-update", body, &agent); status != http.StatusOK || agent.Summary != "Adımlar, Linkler güncellendi" {
		t.Fatalf("agent-update: %d %q", status, agent.Summary)
	}
	type detailView struct {
		Steps []struct {
			ID       string `json:"id"`
			Position int    `json:"position"`
			Title    string `json:"title"`
			Status   string `json:"status"`
		} `json:"steps"`
		Refs []struct {
			RefID  string `json:"ref_id"`
			Label  string `json:"label"`
			Parent string `json:"parent"`
		} `json:"refs"`
	}
	var detail detailView
	request(t, srv.Client(), "GET", srv.URL+"/api/work-items/HOT-40093", nil, &detail)
	if len(detail.Steps) != 3 || detail.Steps[1].Title != "Deployment" || detail.Steps[1].Status != "current" {
		t.Fatalf("adımlar: %+v", detail.Steps)
	}
	parents := map[string]string{}
	ids := map[string]string{}
	for _, ref := range detail.Refs {
		ids[ref.Label] = ref.RefID
		parents[ref.Label] = ref.Parent
	}
	if parents["HOT-36500"] != ids["HOT-41748"] || parents["HOT-41748"] != "" {
		t.Fatalf("üst bağ: %+v", detail.Refs)
	}
	// Tahta kartı "Adım 2/3 · Deployment".
	var board struct {
		Groups []struct {
			Items []struct {
				Key        string `json:"key"`
				StepsTotal int    `json:"steps_total"`
				StepIndex  int    `json:"step_index"`
				StepTitle  string `json:"step_title"`
			} `json:"items"`
		} `json:"groups"`
	}
	request(t, srv.Client(), "GET", srv.URL+"/api/work-items", nil, &board)
	found := false
	for _, group := range board.Groups {
		for _, item := range group.Items {
			if item.Key == "HOT-40093" {
				found = true
				if item.StepsTotal != 3 || item.StepIndex != 2 || item.StepTitle != "Deployment" {
					t.Errorf("kart: %+v", item)
				}
			}
		}
	}
	if !found {
		t.Fatal("kart yok")
	}
	// Tek adımı taşı (PUT = kullanıcı); geçersizler 400.
	if status := request(t, srv.Client(), "PUT", srv.URL+"/api/work-items/HOT-40093", map[string]any{"step": map[string]string{"title": "deployment", "status": "done"}}, nil); status != http.StatusOK {
		t.Fatalf("PUT step: %d", status)
	}
	var moved detailView
	request(t, srv.Client(), "GET", srv.URL+"/api/work-items/HOT-40093", nil, &moved)
	if moved.Steps[1].Status != "done" {
		t.Errorf("taşıma: %+v", moved.Steps)
	}
	for name, bad := range map[string]map[string]any{
		"adım durumu":    {"steps": []map[string]string{{"title": "A", "status": "bitti"}}},
		"bulunamayan":    {"step": map[string]string{"title": "Yok", "status": "done"}},
		"bilinmeyen üst": {"add_refs": []map[string]string{{"url": "https://x/1", "label": "x", "kind": "other", "parent": "HOT-999"}}},
		"döngü":          {"add_refs": []map[string]string{{"url": "https://jira.example.com/browse/HOT-41748", "label": "HOT-41748", "kind": "jira", "parent": "HOT-36500"}}},
	} {
		if status := request(t, srv.Client(), "PUT", srv.URL+"/api/work-items/HOT-40093", bad, nil); status != http.StatusBadRequest {
			t.Errorf("%s: %d", name, status)
		}
	}
}

// update_work_item'ın jira_status alanı jira_get_issue gözlemi gibi yazılır: durum ve kategori, değişince geçiş satırı, aynı değerde satır yok; fazı değiştirmez ve uyarı kalkar.
func TestAgentUpdateWritesObservedJiraStatus(t *testing.T) {
	srv, m := testServer(t)
	ctx := context.Background()
	type response struct {
		Warning      string `json:"warning"`
		JiraStatus   string `json:"jira_status"`
		TransitionID int64  `json:"jira_transition_id"`
		Phase        string `json:"phase"`
		UpdateID     int64  `json:"update_id"`
	}
	post := func(body map[string]any) (int, response) {
		var out response
		status := request(t, srv.Client(), "POST", srv.URL+"/api/work-items/HOT-77/agent-update", body, &out)
		return status, out
	}
	// Durumu bilinmeyen madde uyarı alır; jira_status yazılınca uyarı kalkar, geçiş satırı yoktur (önceki durum yoktu) ve değişiklik satırı da.
	if _, out := post(map[string]any{"status_note": "x"}); out.Warning == "" {
		t.Fatal("durumsuz maddede uyarı beklenir")
	}
	if status, out := post(map[string]any{"jira_status": "Backlog", "jira_status_category": "todo"}); status != http.StatusOK || out.Warning != "" || out.JiraStatus != "Backlog" || out.TransitionID != 0 || out.UpdateID != 0 {
		t.Fatalf("ilk durum: %d %+v", status, out)
	}
	item, _ := m.Store().WorkItem(ctx, "HOT-77")
	if item.Status != "Backlog" || item.StatusCategory != "todo" || item.StatusChangedAt.IsZero() {
		t.Fatalf("madde: %+v", item)
	}
	// Faz AgentShell'in kararıdır: durum yazmak ona dokunmaz.
	if _, out := post(map[string]any{"phase": "development"}); out.Phase != "development" {
		t.Fatalf("faz: %+v", out)
	}
	status, out := post(map[string]any{"jira_status": "In Development", "jira_status_category": "in_progress"})
	if status != http.StatusOK || out.TransitionID == 0 || out.Phase != "development" {
		t.Fatalf("değişim: %d %+v", status, out)
	}
	transitions, _ := m.Store().WorkItemTransitions(ctx, "HOT-77")
	if len(transitions) != 1 || transitions[0].FromStatus != "Backlog" || transitions[0].ToStatus != "In Development" || transitions[0].Actor != "" || transitions[0].Source != domain.TransitionSourceObserved {
		t.Fatalf("geçişler: %+v", transitions)
	}
	if after, _ := m.Store().WorkItem(ctx, "HOT-77"); after.Phase != "development" || after.Status != "In Development" || after.StatusCategory != "in_progress" {
		t.Fatalf("faz korunmalı, durum yazılmalı: %+v", after)
	}
	// Aynı değer ikinci geçiş yazmaz; yalnız kategori verilirse kategori güncellenir.
	if _, out := post(map[string]any{"jira_status": "In Development"}); out.TransitionID != 0 {
		t.Errorf("aynı durum satır yazmamalı: %+v", out)
	}
	if again, _ := m.Store().WorkItemTransitions(ctx, "HOT-77"); len(again) != 1 {
		t.Errorf("geçiş sayısı: %d", len(again))
	}
	post(map[string]any{"jira_status": "In Development", "jira_status_category": "done"})
	if after, _ := m.Store().WorkItem(ctx, "HOT-77"); after.StatusCategory != "done" {
		t.Errorf("kategori: %q", after.StatusCategory)
	}
	// Doğrulama: 60 karakterden uzun durum ve geçersiz kategori 400.
	for name, body := range map[string]map[string]any{
		"uzun durum":        {"jira_status": strings.Repeat("x", 61)},
		"geçersiz kategori": {"jira_status": "Done", "jira_status_category": "bitti"},
	} {
		if status, _ := post(body); status != http.StatusBadRequest {
			t.Errorf("%s: %d", name, status)
		}
	}
	// PUT (kullanıcı) bu alanı kabul etmez.
	if status := request(t, srv.Client(), "PUT", srv.URL+"/api/work-items/HOT-77", map[string]any{"jira_status": "Done"}, nil); status != http.StatusBadRequest {
		t.Errorf("PUT jira_status: %d", status)
	}
}

// "Canlıya çıkış" (live_at) ve "Jira Done" (done_at) ayrı tutulur: biri faz geçmişinden (AgentShell fazı dahil), öteki Jira geçişinden türer; açık değerler birbirini etkilemez;
// kartlar ve sprint çipleri ikisini ayrı taşır ve live_from/live_to süzgeci yalnız canlıya çıkışa bakar.
func TestLiveAtAndJiraDoneStaySeparate(t *testing.T) {
	srv, m := testServer(t)
	ctx := context.Background()
	now := time.Now()
	thisMonth := func(day int) time.Time { return time.Date(now.Year(), now.Month(), day, 10, 0, 0, 0, time.Local) }
	seedItem(t, m, domain.WorkItem{Key: "HOT-70", Status: "Done", StatusChangedAt: thisMonth(12), Source: domain.WorkItemSourceManual, UpdatedAt: thisMonth(12)})
	tr := domain.WorkItemTransition{Key: "HOT-70", At: thisMonth(5), ToStatus: "In Development"}
	if err := m.Store().InsertWorkItemTransition(ctx, &tr); err != nil {
		t.Fatal(err)
	}
	done := domain.WorkItemTransition{Key: "HOT-70", At: thisMonth(12), FromStatus: "In Development", ToStatus: "Done"}
	if err := m.Store().InsertWorkItemTransition(ctx, &done); err != nil {
		t.Fatal(err)
	}
	// Prod'a Jira Done'dan önce çıkıldı: AgentShell fazı 9'unda live oldu.
	if _, _, err := m.Store().ApplyWorkItemRecord(ctx, "HOT-70", domain.WorkItemRecordPatch{Phase: strPtr("live")}, domain.UpdateSourceUser, "", thisMonth(9)); err != nil {
		t.Fatal(err)
	}
	type view struct {
		LiveAt       *time.Time `json:"live_at"`
		DoneAt       *time.Time `json:"done_at"`
		LiveExplicit bool       `json:"live_explicit"`
		DoneExplicit bool       `json:"done_explicit"`
		Item         struct {
			LiveAtExplicit string `json:"live_at_explicit"`
		} `json:"item"`
	}
	var got view
	request(t, srv.Client(), "GET", srv.URL+"/api/work-items/HOT-70", nil, &got)
	if got.LiveAt == nil || !got.LiveAt.Equal(thisMonth(9)) || got.DoneAt == nil || !got.DoneAt.Equal(thisMonth(12)) || got.LiveExplicit || got.DoneExplicit {
		t.Fatalf("türetilmiş ayrı tarihler: live=%v done=%v %+v", got.LiveAt, got.DoneAt, got)
	}
	// Açık canlıya çıkış yalnız live_at'i değiştirir; Jira Done yerinde kalır, açık Jira Done da live_at'e dokunmaz.
	var explicit view
	if status := request(t, srv.Client(), "PUT", srv.URL+"/api/work-items/HOT-70", map[string]any{"live_at": thisMonth(7).Format("2006-01-02")}, &explicit); status != http.StatusOK {
		t.Fatalf("PUT live_at: %d", status)
	}
	if explicit.LiveAt == nil || explicit.LiveAt.In(time.Local).Format("2006-01-02") != thisMonth(7).Format("2006-01-02") || !explicit.LiveExplicit || explicit.DoneAt == nil || !explicit.DoneAt.Equal(thisMonth(12)) || explicit.DoneExplicit {
		t.Fatalf("açık canlıya çıkış: %+v", explicit)
	}
	var doneOnly view
	request(t, srv.Client(), "PUT", srv.URL+"/api/work-items/HOT-70", map[string]any{"done_at": thisMonth(14).Format("2006-01-02")}, &doneOnly)
	if !doneOnly.DoneExplicit || !doneOnly.LiveExplicit || doneOnly.LiveAt.In(time.Local).Format("2006-01-02") != thisMonth(7).Format("2006-01-02") {
		t.Fatalf("açık Jira Done live_at'e dokunmamalı: %+v", doneOnly)
	}
	// Güncelleme satırı "Canlıya çıkış" yazar; boş metin türetilene döndürür.
	var rows struct {
		Updates []struct {
			Summary string `json:"summary"`
		} `json:"updates"`
	}
	request(t, srv.Client(), "GET", srv.URL+"/api/work-items/HOT-70", nil, &rows)
	if len(rows.Updates) < 2 || rows.Updates[1].Summary != "Canlıya çıkış güncellendi" || rows.Updates[0].Summary != "Jira Done güncellendi" {
		t.Errorf("satırlar: %+v", rows.Updates)
	}
	var cleared view
	request(t, srv.Client(), "PUT", srv.URL+"/api/work-items/HOT-70", map[string]any{"live_at": "", "done_at": ""}, &cleared)
	if cleared.LiveExplicit || cleared.DoneExplicit || !cleared.LiveAt.Equal(thisMonth(9)) || !cleared.DoneAt.Equal(thisMonth(12)) {
		t.Fatalf("temizleme: %+v", cleared)
	}
	if status := request(t, srv.Client(), "PUT", srv.URL+"/api/work-items/HOT-70", map[string]any{"live_at": "dün"}, nil); status != http.StatusBadRequest {
		t.Errorf("geçersiz canlıya çıkış: %d", status)
	}
	// Tahta: süzgeçle kart ikisini ayrı taşır, sprint çipleri "live" ve "done" ayrı; live_from/live_to yalnız canlıya çıkışa bakar.
	var board struct {
		Groups []struct {
			Items []struct {
				Key          string     `json:"key"`
				LiveAt       *time.Time `json:"live_at"`
				DoneAt       *time.Time `json:"done_at"`
				SprintEvents []string   `json:"sprint_events"`
			} `json:"items"`
		} `json:"groups"`
	}
	request(t, srv.Client(), "GET", srv.URL+"/api/work-items?sprint=current", nil, &board)
	found := false
	for _, group := range board.Groups {
		for _, item := range group.Items {
			if item.Key == "HOT-70" {
				found = true
				if item.LiveAt == nil || item.DoneAt == nil || item.LiveAt.Equal(*item.DoneAt) {
					t.Errorf("kart ayrı tarih taşımalı: %+v", item)
				}
				if len(item.SprintEvents) != 3 || item.SprintEvents[1] != "live" || item.SprintEvents[2] != "done" {
					t.Errorf("çipler: %v", item.SprintEvents)
				}
			}
		}
	}
	if !found {
		t.Fatal("kart yok")
	}
	keys := func(query string) map[string]bool {
		var b boardView
		request(t, srv.Client(), "GET", srv.URL+"/api/work-items"+query, nil, &b)
		out := map[string]bool{}
		for _, group := range b.Groups {
			for _, item := range group.Items {
				out[item.Key] = true
			}
		}
		return out
	}
	if got := keys("?live_from=" + thisMonth(8).Format("2006-01-02") + "&live_to=" + thisMonth(10).Format("2006-01-02")); !got["HOT-70"] {
		t.Errorf("live aralığı canlıya çıkışı (9'u) bulmalı: %v", got)
	}
	if got := keys("?live_from=" + thisMonth(11).Format("2006-01-02") + "&live_to=" + thisMonth(20).Format("2006-01-02")); got["HOT-70"] {
		t.Errorf("Jira Done (12'si) canlıya çıkış aralığında sayılmamalı: %v", got)
	}
	if got := keys("?done_from=" + thisMonth(11).Format("2006-01-02") + "&done_to=" + thisMonth(20).Format("2006-01-02")); !got["HOT-70"] {
		t.Errorf("done aralığı Jira Done'ı (12'si) bulmalı: %v", got)
	}
	if status := request(t, srv.Client(), "GET", srv.URL+"/api/work-items?live_from=bozuk", nil, nil); status != http.StatusBadRequest {
		t.Errorf("geçersiz live_from: %d", status)
	}
}

// Sprint üyeliği çalışma aralığına bağlıdır, kayıt işlemlerine değil: Kasım'da Jira Done olan madde, Aralık'ta içe aktarılıp kaydı düzenlense ve durumu gözlense de
// Aralık'ta değildir; kayıt yazan MCP çağrıları da sayılmaz. Bitmiş maddede o ay gerçekten çalışan bir konuşma varsa sayılır; Kasım'da başlayan açık madde Aralık'tadır.
func TestSprintMembershipFollowsTheWorkIntervalNotBookkeepingWrites(t *testing.T) {
	srv, m := testServer(t)
	ctx := context.Background()
	now := time.Now()
	thisMonth := func(day int) time.Time { return time.Date(now.Year(), now.Month(), day, 10, 0, 0, 0, time.Local) }
	lastMonth := func(day int) time.Time { return time.Date(now.Year(), now.Month()-1, day, 10, 0, 0, 0, time.Local) }
	explicitDone := func(key string) {
		if _, _, err := m.Store().ApplyWorkItemRecord(ctx, key, domain.WorkItemRecordPatch{DoneAt: strPtr(lastMonth(23).Format("2006-01-02"))}, domain.UpdateSourceAgent, "", lastMonth(23)); err != nil {
			t.Fatal(err)
		}
	}
	bookkeeping := func(key string) {
		if _, _, err := m.Store().ApplyWorkItemRecord(ctx, key, domain.WorkItemRecordPatch{StatusNote: strPtr("içe aktarıldı"), Step: nil}, domain.UpdateSourceAgent, "", now); err != nil {
			t.Fatal(err)
		}
		if _, err := m.Store().ObserveWorkItemStatus(ctx, key, "Done", "done", now); err != nil {
			t.Fatal(err)
		}
	}
	// A: geçen ay Done, bugün içe aktarma işlemleri ve yalnız AgentShell/Jira araç çağrıları. B: aynısı ama bu ay gerçek bir iş etkinliği (Bash) var. C: geçen ay başlamış açık madde.
	seedItem(t, m, domain.WorkItem{Key: "IMP-1", Status: "Done", Source: domain.WorkItemSourceManual, UpdatedAt: now})
	seedItem(t, m, domain.WorkItem{Key: "IMP-2", Status: "Done", Source: domain.WorkItemSourceManual, UpdatedAt: now})
	for _, key := range []string{"IMP-1", "IMP-2"} {
		explicitDone(key)
		bookkeeping(key)
	}
	event := func(id, key, tool, kind string) {
		seedEvent(t, m, domain.AgentEvent{ID: id, SessionID: "s-" + id, At: thisMonth(5), Kind: kind, ToolName: tool, WorkItem: key, OK: true})
	}
	event("e1", "IMP-1", "mcp__agentshell__update_work_item", "item_update")
	event("e2", "IMP-1", "mcp__agentshell__get_work_item", "activity")
	event("e3", "IMP-1", "mcp__weg-jira__jira_get_issue", "activity")
	event("e4", "IMP-2", "Bash", "activity")
	seedItem(t, m, domain.WorkItem{Key: "OPEN-1", Status: "In Progress", Source: domain.WorkItemSourceManual, UpdatedAt: now})
	tr := domain.WorkItemTransition{Key: "OPEN-1", At: lastMonth(8), ToStatus: "In Progress"}
	if err := m.Store().InsertWorkItemTransition(ctx, &tr); err != nil {
		t.Fatal(err)
	}
	keys := func(sprint string) map[string]bool {
		var b boardView
		if status := request(t, srv.Client(), "GET", srv.URL+"/api/work-items?sprint="+sprint, nil, &b); status != http.StatusOK {
			t.Fatalf("%s: %d", sprint, status)
		}
		out := map[string]bool{}
		for _, group := range b.Groups {
			for _, item := range group.Items {
				out[item.Key] = true
			}
		}
		return out
	}
	current := keys("current")
	previous := keys(lastMonth(1).Format("2006-01"))
	if current["IMP-1"] {
		t.Errorf("kayıt işlemleri ve araç çağrıları üyelik vermemeli: %v", current)
	}
	if !current["IMP-2"] {
		t.Errorf("bitmiş maddede bu ay gerçek çalışma varsa sayılmalı: %v", current)
	}
	if !current["OPEN-1"] || !previous["OPEN-1"] {
		t.Errorf("geçen ay başlayan açık madde iki ayda da: current=%v previous=%v", current, previous)
	}
	if !previous["IMP-1"] || !previous["IMP-2"] {
		t.Errorf("geçen ay biten maddeler geçen ayda: %v", previous)
	}
}

// Bağımlılıklar, tür/renk/simge ve adım linki HTTP üzerinden: agent-update ve PUT aynı alanları alır, madde sayfası hepsini taşır, geçersiz değerler 400 olur.
func TestRefDependenciesStylesAndStepRefsOverHTTP(t *testing.T) {
	srv, m := testServer(t)
	seedItem(t, m, domain.WorkItem{Key: "HOT-40093", Status: "In Development", Source: domain.WorkItemSourceManual})
	chain := map[string]any{
		"add_refs": []map[string]any{
			{"url": "https://jira.example.com/browse/DEV-22072", "label": "DEV-22072", "kind": "jira", "type": "SQL Request"},
			{"label": "Deployment", "kind": "external", "type": "Deployment", "depends_on": []string{"DEV-22072"}},
			{"url": "https://jira.example.com/browse/DEV-22078", "label": "DEV-22078", "kind": "jira", "type": "SQL Request", "color": "pink", "icon": "lock", "depends_on": []string{"Deployment"}},
		},
		"steps": []map[string]string{{"title": "SQL Request 1", "status": "done", "ref": "DEV-22072"}, {"title": "Deployment", "status": "current", "ref": "Deployment"}, {"title": "SQL Request 2", "ref": "DEV-22078"}},
	}
	if status := request(t, srv.Client(), "POST", srv.URL+"/api/work-items/HOT-40093/agent-update", chain, nil); status != http.StatusOK {
		t.Fatalf("agent-update: %d", status)
	}
	type detailView struct {
		Refs []struct {
			RefID     string   `json:"ref_id"`
			Label     string   `json:"label"`
			Type      string   `json:"type"`
			Color     string   `json:"color"`
			Icon      string   `json:"icon"`
			DependsOn []string `json:"depends_on"`
		} `json:"refs"`
		Steps []struct {
			Title string `json:"title"`
			Ref   string `json:"ref"`
		} `json:"steps"`
	}
	var detail detailView
	request(t, srv.Client(), "GET", srv.URL+"/api/work-items/HOT-40093", nil, &detail)
	ids := map[string]string{}
	deps := map[string][]string{}
	for _, r := range detail.Refs {
		ids[r.Label] = r.RefID
		deps[r.Label] = r.DependsOn
		if r.Label == "DEV-22078" && (r.Type != "SQL Request" || r.Color != "pink" || r.Icon != "lock") {
			t.Errorf("stil: %+v", r)
		}
	}
	if len(deps["Deployment"]) != 1 || deps["Deployment"][0] != ids["DEV-22072"] || len(deps["DEV-22078"]) != 1 || deps["DEV-22078"][0] != ids["Deployment"] {
		t.Fatalf("zincir: %+v", detail.Refs)
	}
	if len(detail.Steps) != 3 || detail.Steps[0].Ref != ids["DEV-22072"] || detail.Steps[1].Ref != ids["Deployment"] || detail.Steps[2].Ref != ids["DEV-22078"] {
		t.Fatalf("adım linkleri: %+v", detail.Steps)
	}
	// PUT (kullanıcı) aynı alanları alır: tür/renk/simge düzenleme, "none" ile kaldırma.
	edit := map[string]any{"add_refs": []map[string]any{{"url": "https://jira.example.com/browse/DEV-22072", "label": "DEV-22072", "kind": "jira", "color": "teal", "icon": "db"}}}
	if status := request(t, srv.Client(), "PUT", srv.URL+"/api/work-items/HOT-40093", edit, nil); status != http.StatusOK {
		t.Fatalf("PUT stil: %d", status)
	}
	var edited detailView
	request(t, srv.Client(), "GET", srv.URL+"/api/work-items/HOT-40093", nil, &edited)
	for _, r := range edited.Refs {
		if r.Label == "DEV-22072" && (r.Color != "teal" || r.Icon != "db" || r.Type != "SQL Request") {
			t.Errorf("düzenleme (tür korunmalı): %+v", r)
		}
	}
	// Geçersizler 400: hex renk (izin verilen adlar mesajda), bilinmeyen simge, döngü, bilinmeyen bağımlılık, bilinmeyen adım linki.
	for name, tc := range map[string]struct {
		body map[string]any
		want string
	}{
		"hex renk":   {map[string]any{"add_refs": []map[string]any{{"url": "https://x/1", "label": "x", "kind": "other", "color": "#ff0000"}}}, "blue, green, orange, purple, red, grey, teal, amber, pink, indigo"},
		"simge":      {map[string]any{"add_refs": []map[string]any{{"url": "https://x/1", "label": "x", "kind": "other", "icon": "star"}}}, "db, rocket"},
		"uzun tür":   {map[string]any{"add_refs": []map[string]any{{"url": "https://x/1", "label": "x", "kind": "other", "type": strings.Repeat("t", 41)}}}, "en çok 40"},
		"döngü":      {map[string]any{"add_refs": []map[string]any{{"url": "https://jira.example.com/browse/DEV-22072", "label": "DEV-22072", "kind": "jira", "depends_on": []string{"DEV-22078"}}}}, "döngü"},
		"bilinmeyen": {map[string]any{"add_refs": []map[string]any{{"url": "https://jira.example.com/browse/DEV-22072", "label": "DEV-22072", "kind": "jira", "depends_on": []string{"HOT-999"}}}}, "bağımlılık"},
		"adım linki": {map[string]any{"steps": []map[string]string{{"title": "A", "ref": "HOT-999"}}}, "adımın linki"},
	} {
		var out struct {
			Error string `json:"error"`
		}
		if status := request(t, srv.Client(), "PUT", srv.URL+"/api/work-items/HOT-40093", tc.body, &out); status != http.StatusBadRequest || !strings.Contains(out.Error, tc.want) {
			t.Errorf("%s: %d %q", name, status, out.Error)
		}
	}
}

// Adresle güncelleme (yalnız url + tür) kind, etiket ve notu korur; clear_fields açıkça temizler; depends_on aynı çağrıdaki linkin Jira anahtarıyla çözülür.
func TestRefUpsertKeepsOmittedFieldsAndResolvesJiraKeysOverHTTP(t *testing.T) {
	srv, m := testServer(t)
	seedItem(t, m, domain.WorkItem{Key: "HOT-40093", Status: "In Development", Source: domain.WorkItemSourceManual})
	url := "https://jira.example.com/browse/DEV-22072"
	first := map[string]any{"add_refs": []map[string]any{{"url": url, "label": "DEV-22072", "kind": "jira", "note": "SQL Request Adım 1"}}}
	if status := request(t, srv.Client(), "POST", srv.URL+"/api/work-items/HOT-40093/agent-update", first, nil); status != http.StatusOK {
		t.Fatalf("ilk yazım: %d", status)
	}
	second := map[string]any{"add_refs": []map[string]any{
		{"url": url, "type": "SQL Request", "status": "Done"},
		{"label": "Deployment", "kind": "external", "depends_on": []string{"DEV-22072"}},
	}}
	if status := request(t, srv.Client(), "POST", srv.URL+"/api/work-items/HOT-40093/agent-update", second, nil); status != http.StatusOK {
		t.Fatalf("upsert: %d", status)
	}
	type view struct {
		Refs []struct {
			RefID     string   `json:"ref_id"`
			URL       string   `json:"url"`
			Label     string   `json:"label"`
			Kind      string   `json:"kind"`
			Note      string   `json:"note"`
			Type      string   `json:"type"`
			Status    string   `json:"status"`
			DependsOn []string `json:"depends_on"`
		} `json:"refs"`
	}
	var detail view
	request(t, srv.Client(), "GET", srv.URL+"/api/work-items/HOT-40093", nil, &detail)
	var head, deployment int = -1, -1
	for i, r := range detail.Refs {
		if r.URL == url {
			head = i
		}
		if r.Label == "Deployment" {
			deployment = i
		}
	}
	if head < 0 || deployment < 0 {
		t.Fatalf("linkler: %+v", detail.Refs)
	}
	if r := detail.Refs[head]; r.Kind != "jira" || r.Label != "DEV-22072" || r.Note != "SQL Request Adım 1" || r.Type != "SQL Request" || r.Status != "Done" {
		t.Errorf("korunmadı: %+v", r)
	}
	if deps := detail.Refs[deployment].DependsOn; len(deps) != 1 || deps[0] != detail.Refs[head].RefID {
		t.Errorf("Jira anahtarı çözülmedi: %+v", detail.Refs[deployment])
	}
	// clear_fields: not boşalır, etiket ve tür kalır; geçersiz ad 400.
	clearNote := map[string]any{"add_refs": []map[string]any{{"url": url, "clear_fields": []string{"note"}}}}
	if status := request(t, srv.Client(), "PUT", srv.URL+"/api/work-items/HOT-40093", clearNote, nil); status != http.StatusOK {
		t.Fatalf("clear_fields: %d", status)
	}
	var cleared view // yeni değişken: boş alan yanıttan düştüğü için eski yapıya çözmek eski değeri bırakırdı
	request(t, srv.Client(), "GET", srv.URL+"/api/work-items/HOT-40093", nil, &cleared)
	for _, r := range cleared.Refs {
		if r.URL == url && (r.Note != "" || r.Label != "DEV-22072" || r.Type != "SQL Request") {
			t.Errorf("temizleme: %+v", r)
		}
	}
	var out struct {
		Error string `json:"error"`
	}
	bad := map[string]any{"add_refs": []map[string]any{{"url": url, "clear_fields": []string{"label"}}}}
	if status := request(t, srv.Client(), "PUT", srv.URL+"/api/work-items/HOT-40093", bad, &out); status != http.StatusBadRequest || !strings.Contains(out.Error, "note, owner") {
		t.Errorf("geçersiz alan: %d %q", status, out.Error)
	}
}

// Anahtar yolda da normalleşir ("hot-1" HOT-1'dir) ve 32 karakter sınırı uygulanır; PUT, GET, zaman çizelgesi ve agent-update aynı kuralı paylaşır.
func TestWorkItemRoutesNormaliseTheKey(t *testing.T) {
	srv, m := testServer(t)
	seedItem(t, m, domain.WorkItem{Key: "HOT-1", Title: "Madde", Status: "Testing", Source: domain.WorkItemSourceManual})
	var detail struct {
		Item struct {
			Key string `json:"key"`
		} `json:"item"`
	}
	if status := request(t, srv.Client(), "GET", srv.URL+"/api/work-items/hot-1", nil, &detail); status != http.StatusOK || detail.Item.Key != "HOT-1" {
		t.Fatalf("GET hot-1: %d %+v", status, detail)
	}
	if status := request(t, srv.Client(), "GET", srv.URL+"/api/work-items/hot-1/timeline", nil, nil); status != http.StatusOK {
		t.Errorf("timeline hot-1: %d", status)
	}
	var updated struct {
		Key string `json:"key"`
	}
	if status := request(t, srv.Client(), "POST", srv.URL+"/api/work-items/hot-2/agent-update", map[string]any{"status_note": "x"}, &updated); status != http.StatusOK || updated.Key != "HOT-2" {
		t.Errorf("agent-update hot-2: %d %+v", status, updated)
	}
	if status := request(t, srv.Client(), "POST", srv.URL+"/api/work-items", map[string]any{"key": " hot-3 ", "title": "Yeni"}, nil); status != http.StatusCreated && status != http.StatusOK {
		t.Errorf("oluşturma hot-3: %d", status)
	}
	if _, err := m.Store().WorkItem(context.Background(), "HOT-3"); err != nil {
		t.Errorf("HOT-3 oluşmalı: %v", err)
	}
	long := "HOT-" + strings.Repeat("9", 29)
	if status := request(t, srv.Client(), "POST", srv.URL+"/api/work-items/"+long+"/agent-update", map[string]any{}, nil); status != http.StatusBadRequest {
		t.Errorf("33 karakterli anahtar agent-update: %d, want 400", status)
	}
	if status := request(t, srv.Client(), "POST", srv.URL+"/api/work-items/hoıt-1/agent-update", map[string]any{}, nil); status != http.StatusBadRequest {
		t.Errorf("Türkçe harfli anahtar agent-update: %d, want 400", status)
	}
}

// Detay yanıtı Jira linklerinin ve üst, alt, kardeş maddelerin türünü taşır; panoda olmayan anahtarın türü de bilinir.
func TestWorkItemDetailCarriesIssueTypes(t *testing.T) {
	srv, m := testServer(t)
	st := m.Store()
	ctx := context.Background()
	for _, item := range []domain.WorkItem{{Key: "HOT-1", ParentKey: "HOT-9"}, {Key: "HOT-2", ParentKey: "HOT-9", IssueType: "Bug"}, {Key: "HOT-9", IssueType: "Epic"}} {
		if err := st.UpsertWorkItem(ctx, &item); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.SetJiraIssueTypes(ctx, map[string]string{"DEV-5": "SQL Request"}); err != nil {
		t.Fatal(err)
	}
	refs := []map[string]any{{"url": "https://jira.example.com/browse/DEV-5", "kind": "jira"}, {"url": "https://jira.example.com/browse/DEV-6", "kind": "jira"}}
	if status := request(t, srv.Client(), "PUT", srv.URL+"/api/work-items/HOT-1", map[string]any{"add_refs": refs}, nil); status >= 300 {
		t.Fatalf("put = %d", status)
	}
	var detail struct {
		Refs       []domain.WorkItemRef `json:"refs"`
		IssueTypes map[string]string    `json:"issue_types"`
	}
	request(t, srv.Client(), "GET", srv.URL+"/api/work-items/HOT-1", nil, &detail)
	if len(detail.Refs) != 2 || detail.Refs[0].IssueType != "SQL Request" || detail.Refs[1].IssueType != "" {
		t.Fatalf("refs = %+v", detail.Refs)
	}
	if detail.IssueTypes["HOT-9"] != "Epic" || detail.IssueTypes["HOT-2"] != "Bug" || detail.IssueTypes["DEV-5"] != "SQL Request" {
		t.Fatalf("issue_types = %v", detail.IssueTypes)
	}
}
