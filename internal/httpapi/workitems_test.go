package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
	runtimepkg "github.com/agentshell/agentshell/internal/runtime"
	"github.com/agentshell/agentshell/internal/store"
)

// seededNotes her manager için not üyesi yapılan maddelerdir: SetWorkItemNotes listede olmayanların üyeliğini kapattığı için birikimli yazılır.
var seededNotes = map[*runtimepkg.Manager]map[string]string{}

func seedItem(t *testing.T, m *runtimepkg.Manager, item domain.WorkItem) {
	t.Helper()
	if item.Title == "" {
		item.Title = item.Key + " başlığı"
	}
	if err := m.Store().UpsertWorkItem(context.Background(), &item); err != nil {
		t.Fatal(err)
	}
	if item.InNotes {
		// UpsertWorkItem not üyeliğini yazmaz; notlar tarayıcısının yaptığı gibi SetWorkItemNotes ile açılır.
		if seededNotes[m] == nil {
			seededNotes[m] = map[string]string{}
		}
		seededNotes[m][item.Key] = item.Key + " notu"
		if err := m.Store().SetWorkItemNotes(context.Background(), seededNotes[m]); err != nil {
			t.Fatal(err)
		}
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
			Key           string   `json:"key"`
			Title         string   `json:"title"`
			Phase         string   `json:"phase"`
			Children      []string `json:"children"`
			URL           string   `json:"url"`
			Blocked       bool     `json:"blocked"`
			WaitingReason string   `json:"waiting_reason"`
			QuietSince    *string  `json:"quiet_since"`
			LastMilestone *struct {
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
	WaitingCount  int  `json:"waiting_count"`
	NotesImported bool `json:"notes_imported"`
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
	seedItem(t, m, domain.WorkItem{Key: "HOT-1", Title: "Epik", Status: "In Development", StatusCategory: "in_progress", InNotes: true})
	seedItem(t, m, domain.WorkItem{Key: "HOT-2", Title: "Alt iş", Status: "Testing", ParentKey: "HOT-1"}) // notlarda değil: üstün altına girer
	seedItem(t, m, domain.WorkItem{Key: "HOT-3", Title: "Test", Status: "Testing", InNotes: true})
	seedItem(t, m, domain.WorkItem{Key: "HOT-4", Title: "UAT", Status: "UAT", InNotes: true})
	seedItem(t, m, domain.WorkItem{Key: "HOT-5", Title: "Yapılacak", Status: "To Do", StatusCategory: "todo", InNotes: true})
	seedItem(t, m, domain.WorkItem{Key: "HOT-6", Title: "Bitti", Status: "Done", StatusCategory: "done", InNotes: true, StatusChangedAt: now.Add(-24 * time.Hour)})
	seedItem(t, m, domain.WorkItem{Key: "HOT-7", Title: "Bloklu", Status: "Testing", Blocked: true, BlockedReason: "SQL Request bekliyor", InNotes: true})
	seedItem(t, m, domain.WorkItem{Key: "HOT-8", Title: "Gizli", Status: "Testing", Hidden: true, InNotes: true})
	seedItem(t, m, domain.WorkItem{Key: "HOT-9", Title: "Eski", Status: "Done", StatusCategory: "done", InNotes: true, StatusChangedAt: now.Add(-40 * 24 * time.Hour)})
	seedItem(t, m, domain.WorkItem{Key: "HOT-10", Title: "Konuşmasız ama aktif bağlı", Status: "In Progress", StatusCategory: "in_progress"})
	// Durumu hiç öğrenilmemiş madde (Jira okunmadı) "Yapılacak"a değil "Durum bilinmiyor"a düşer.
	seedItem(t, m, domain.WorkItem{Key: "HOT-11", Title: "Durumu bilinmeyen", InNotes: true})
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
	seedItem(t, m, domain.WorkItem{Key: "HOT-1", Status: "Testing", InNotes: true})
	seedItem(t, m, domain.WorkItem{Key: "HOT-2", Status: "Testing", InNotes: true})
	seedItem(t, m, domain.WorkItem{Key: "HOT-3", Status: "Testing", InNotes: true}) // konuşmasız: yalnız Tüm Çalışma Alanları'nda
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
		seedItem(t, m, domain.WorkItem{Key: key, Status: "Testing", InNotes: true})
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
	seedItem(t, m, domain.WorkItem{Key: "HOT-1", Status: "Testing", InNotes: true})                                                            // son test düştü
	seedItem(t, m, domain.WorkItem{Key: "HOT-2", Status: "Testing", InNotes: true})                                                            // son deploy düştü
	seedItem(t, m, domain.WorkItem{Key: "HOT-3", Status: "Testing", InNotes: true})                                                            // eski test düştü ama son test geçti
	seedItem(t, m, domain.WorkItem{Key: "HOT-4", Status: "Testing", InNotes: true})                                                            // 2 gündür sessiz
	seedItem(t, m, domain.WorkItem{Key: "HOT-5", Status: "Testing", InNotes: true})                                                            // çalışıyor: bekleme yok
	seedItem(t, m, domain.WorkItem{Key: "HOT-6", Status: "Done", StatusCategory: "done", InNotes: true, StatusChangedAt: now.Add(-time.Hour)}) // biten hiç beklemez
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
	seedItem(t, m, domain.WorkItem{Key: "HOT-1", Title: "Epik", Status: "Testing", InNotes: true})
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
	seedItem(t, m, domain.WorkItem{Key: "HOT-1", Status: "Testing", InNotes: true})
	seedItem(t, m, domain.WorkItem{Key: "HOT-2", Status: "Testing", ParentKey: "HOT-1"})
	seedItem(t, m, domain.WorkItem{Key: "HOT-3", Status: "Testing", InNotes: true})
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
	seedItem(t, m, domain.WorkItem{Key: "HOT-1", Status: "Testing", InNotes: true})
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
		{"PUT", "/api/agents/chat-aaaaaaaa/work-item", map[string]string{"key": "hot-1"}, http.StatusBadRequest},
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
	seedItem(t, m, domain.WorkItem{Key: "HOT-1", Title: "Jira başlığı", TitleSource: domain.WorkItemTitleObserved, Status: "Testing", InNotes: true})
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
	seedItem(t, m, domain.WorkItem{Key: "HOT-1", Status: "Testing", InNotes: true})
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
	seedItem(t, m, domain.WorkItem{Key: "HOT-1", Status: "Testing", InNotes: true})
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
	seedItem(t, m, domain.WorkItem{Key: "HOT-1", Title: "Durumsuz", InNotes: true})
	seedItem(t, m, domain.WorkItem{Key: "HOT-2", Title: "Gerçekten yapılacak", Status: "To Do", StatusCategory: "todo", InNotes: true})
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
	seedItem(t, m, domain.WorkItem{Key: "HOT-1", Title: "Jira başlığı", TitleSource: domain.WorkItemTitleObserved, Status: "Testing", InNotes: true})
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
	for _, body := range []map[string]string{{"key": "hot-1", "title": "x"}, {"key": "HOT-501", "title": "  "}, {"key": "", "title": "x"}} {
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
	seedItem(t, m, domain.WorkItem{Key: "HOT-1", Status: "Testing", InNotes: true})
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
	write(base.Add(4*time.Minute), "", domain.UpdateSourceImport, "İçe aktarılan") // dolu alanı ezmez, satır bırakmaz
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

func writeNote(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

const noteOne = `---
tags: [takip]
---
# HOT-1 · Birinci madde

**Durum (2026-12-07):** Canlıda.
**Sıradaki:** PM onayı bekleniyor.
**Claude oturumu:** yok

## Linkler
| Link | Ne işe yarıyor |
|---|---|
| [Jira HOT-1](https://jira.example.com/browse/HOT-1) | Epik |
| [hotel !1](https://git.example.com/hotel/-/merge_requests/1) | Kod |
| düz metin | linksiz |

## Açık konular
- bir şey

## Gelişmeler
- **2026-12-07:** bitti

İlgili: [[Takip Panosu]]
`

func importFixture(t *testing.T, m *runtimepkg.Manager) string {
	t.Helper()
	dir := t.TempDir()
	writeNote(t, dir, "HOT-1 Birinci.md", noteOne)
	writeNote(t, dir, "HOT-2 Ikinci.md", "# HOT-2 · İkinci madde\n\n**Durum:** Notlardaki durum\n")
	writeNote(t, dir, "Stage Tagleri.md", "# etiket\n")
	if err := m.Store().SetWorkNotesDir(context.Background(), dir); err != nil {
		t.Fatal(err)
	}
	return dir
}

type importPreview []struct {
	Key      string   `json:"key"`
	Title    string   `json:"title"`
	Fields   []string `json:"fields"`
	Refs     int      `json:"refs"`
	Warnings []string `json:"warnings"`
}

func TestDryRunWritesNothing(t *testing.T) {
	srv, m := testServer(t)
	ctx := context.Background()
	dir := importFixture(t, m)
	before, _ := os.ReadFile(filepath.Join(dir, "HOT-1 Birinci.md"))
	var preview importPreview
	if status := request(t, srv.Client(), "POST", srv.URL+"/api/work-items/import-notes", map[string]any{"dry_run": true}, &preview); status != http.StatusOK {
		t.Fatalf("status %d", status)
	}
	if len(preview) != 2 || preview[0].Key != "HOT-1" || preview[0].Title != "Birinci madde" || preview[0].Refs != 2 || preview[1].Key != "HOT-2" {
		t.Fatalf("preview = %+v", preview)
	}
	if got := strings.Join(preview[0].Fields, ","); got != "title,status_note,next_step,open_points,details,refs" {
		t.Errorf("fields = %s", got)
	}
	if len(preview[0].Warnings) != 1 || !strings.Contains(preview[0].Warnings[0], "Linki olmayan satır atlandı: düz metin") {
		t.Errorf("warnings = %v", preview[0].Warnings)
	}
	// Hiçbir şey yazılmadı: madde yok, güncelleme yok, bayrak yok, notlar aynı.
	if _, err := m.Store().WorkItem(ctx, "HOT-1"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("önizleme madde oluşturmamalı: %v", err)
	}
	if m.Store().WorkNotesImportDone(ctx) {
		t.Error("önizleme bayrağı yazmamalı")
	}
	after, _ := os.ReadFile(filepath.Join(dir, "HOT-1 Birinci.md"))
	if string(before) != string(after) {
		t.Error("notlar değişmemeli")
	}
	// Dolu alan önizlemede dolduruluyor görünmez.
	statusNote := "Benim durumum"
	if _, _, err := m.Store().ApplyWorkItemRecord(ctx, "HOT-2", domain.WorkItemRecordPatch{StatusNote: &statusNote}, domain.UpdateSourceUser, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	request(t, srv.Client(), "POST", srv.URL+"/api/work-items/import-notes", map[string]any{"dry_run": true}, &preview)
	if got := strings.Join(preview[1].Fields, ","); got != "title" {
		t.Errorf("HOT-2 dolu durumu ezmez: %s", got)
	}
}

func TestImportTwiceNoChange(t *testing.T) {
	srv, m := testServer(t)
	ctx := context.Background()
	dir := importFixture(t, m)
	var first struct {
		Done     bool `json:"done"`
		Imported []struct {
			Key     string `json:"key"`
			Changed *bool  `json:"changed"`
		} `json:"imported"`
	}
	if status := request(t, srv.Client(), "POST", srv.URL+"/api/work-items/import-notes", map[string]any{"confirm": true}, &first); status != http.StatusOK {
		t.Fatalf("status %d", status)
	}
	if !first.Done || len(first.Imported) != 2 || first.Imported[0].Changed == nil || !*first.Imported[0].Changed {
		t.Fatalf("first = %+v", first)
	}
	item, err := m.Store().WorkItem(ctx, "HOT-1")
	if err != nil || item.Source != domain.WorkItemSourceImported || item.Title != "Birinci madde" || item.TitleSource != domain.WorkItemTitleNote ||
		item.StatusNote != "(2026-12-07) Canlıda." || item.NextStep != "PM onayı bekleniyor." || item.OpenPoints != "- bir şey" ||
		!strings.HasPrefix(item.Details, "**Claude oturumu:** yok\n\n## Linkler (içe aktarılamayan satırlar)\n| düz metin | linksiz |\n\n## Gelişmeler") || strings.Contains(item.Details, "İlgili:") {
		t.Fatalf("item = %+v err=%v", item, err)
	}
	refs, _ := m.Store().WorkItemRefs(ctx, "HOT-1")
	if len(refs) != 2 || refs[0].Kind != "jira" || refs[1].Kind != "mr" || refs[0].Note != "Epik" {
		t.Fatalf("refs = %+v", refs)
	}
	updates, _ := m.Store().WorkItemUpdates(ctx, "HOT-1", time.Time{}, 10)
	if len(updates) != 1 || updates[0].Source != domain.UpdateSourceImport || updates[0].SessionID != "" ||
		updates[0].Summary != "Başlık, Durum, Sıradaki, Açık konular, Ayrıntılar, Linkler güncellendi" {
		t.Fatalf("updates = %+v", updates)
	}
	if !m.Store().WorkNotesImportDone(ctx) {
		t.Error("onaydan sonra work_notes_import_done yazılmalı")
	}
	// İkinci çalıştırma hiçbir değişiklik üretmez; kullanıcı düzenlemesi ve notlar da bozulmaz.
	next := "Kullanıcının sıradaki"
	if _, _, err = m.Store().ApplyWorkItemRecord(ctx, "HOT-1", domain.WorkItemRecordPatch{NextStep: &next}, domain.UpdateSourceUser, "", time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	var second struct {
		Imported []struct {
			Changed *bool `json:"changed"`
		} `json:"imported"`
	}
	request(t, srv.Client(), "POST", srv.URL+"/api/work-items/import-notes", map[string]any{"confirm": true}, &second)
	for _, it := range second.Imported {
		if it.Changed == nil || *it.Changed {
			t.Fatalf("ikinci çalıştırma değişiklik üretmemeli: %+v", second)
		}
	}
	updates, _ = m.Store().WorkItemUpdates(ctx, "HOT-1", time.Time{}, 10)
	if len(updates) != 2 || updates[0].Source != domain.UpdateSourceUser {
		t.Fatalf("ikinci çalıştırma satır eklememeli: %+v", updates)
	}
	if item, _ = m.Store().WorkItem(ctx, "HOT-1"); item.NextStep != "Kullanıcının sıradaki" {
		t.Errorf("kullanıcı düzenlemesi ezilmemeli: %q", item.NextStep)
	}
	if body, _ := os.ReadFile(filepath.Join(dir, "HOT-1 Birinci.md")); string(body) != noteOne {
		t.Error("notlar değişmemeli")
	}
}

func TestImportErrors(t *testing.T) {
	srv, m := testServer(t)
	if err := m.Store().SetWorkNotesDir(context.Background(), filepath.Join(t.TempDir(), "yok")); err != nil {
		t.Fatal(err)
	}
	for _, body := range []map[string]any{{"dry_run": true}, {"confirm": true}} {
		var failure map[string]string
		if status := request(t, srv.Client(), "POST", srv.URL+"/api/work-items/import-notes", body, &failure); status != http.StatusConflict || !strings.HasPrefix(failure["error"], "Notlar klasörü bulunamadı") {
			t.Errorf("%v: %d %v", body, status, failure)
		}
	}
	if m.Store().WorkNotesImportDone(context.Background()) {
		t.Error("hatalı içe aktarma bayrağı yazmamalı")
	}
	for _, body := range []map[string]any{{}, {"dry_run": true, "confirm": true}, {"bilinmeyen": 1}} {
		if status := request(t, srv.Client(), "POST", srv.URL+"/api/work-items/import-notes", body, nil); status != http.StatusBadRequest {
			t.Errorf("%v: %d", body, status)
		}
	}
	if status := request(t, srv.Client(), "GET", srv.URL+"/api/work-items/import-notes", nil, nil); status != http.StatusMethodNotAllowed {
		t.Errorf("GET: %d", status)
	}
}

func TestBoardAfterImportIgnoresNotes(t *testing.T) {
	srv, m := testServer(t)
	ctx := context.Background()
	dir := importFixture(t, m)
	// HOT-1 ve HOT-2 notlardan gelip tarayıcıyla "note" kaynaklı satır olmuştu; HOT-9 yalnız eski bir not üyeliğidir (dosyası yok).
	seedItem(t, m, domain.WorkItem{Key: "HOT-1", Title: "Birinci madde", Status: "Testing", Source: domain.WorkItemSourceNote, InNotes: true})
	seedItem(t, m, domain.WorkItem{Key: "HOT-2", Title: "İkinci madde", Status: "Testing", Source: domain.WorkItemSourceNote, InNotes: true})
	seedItem(t, m, domain.WorkItem{Key: "HOT-9", Title: "Dosyası yok", Status: "Testing", Source: domain.WorkItemSourceNote, InNotes: true})
	var before boardView
	request(t, srv.Client(), "GET", srv.URL+"/api/work-items", nil, &before)
	if got := strings.Join(before.keys("testing"), ","); got != "HOT-1,HOT-2,HOT-9" {
		t.Fatalf("içe aktarmadan önce notlar üyelik verir: %s", got)
	}
	request(t, srv.Client(), "POST", srv.URL+"/api/work-items/import-notes", map[string]any{"confirm": true}, nil)
	for _, key := range []string{"HOT-1", "HOT-2"} {
		if item, _ := m.Store().WorkItem(ctx, key); item.Source != domain.WorkItemSourceImported {
			t.Errorf("%s kaynağı imported olmalı: %q", key, item.Source)
		}
	}
	if before.NotesImported {
		t.Error("içe aktarmadan önce notes_imported false olmalı")
	}
	// Kullanıcı bir maddeyi elle ekler; notlar artık tahtayı belirlemez (HOT-9 düşer), içe aktarılanlar ve elle eklenen kalır.
	request(t, srv.Client(), "POST", srv.URL+"/api/work-items", map[string]string{"key": "HOT-50", "title": "Elle eklendi"}, nil)
	writeNote(t, dir, "HOT-60 Sonradan Yazilan Not.md", "# HOT-60 · Sonradan notlara yazıldı\n")
	var after boardView
	request(t, srv.Client(), "GET", srv.URL+"/api/work-items", nil, &after)
	if !after.NotesImported {
		t.Error("içe aktarmadan sonra notes_imported true olmalı")
	}
	todo := strings.Join(after.keys("unknown"), ",")
	if todo != "HOT-50" {
		t.Errorf("elle eklenen madde durumsuz gruptadır: %q", todo)
	}
	if got := strings.Join(after.keys("testing"), ","); got != "HOT-1,HOT-2" {
		t.Errorf("içe aktarmadan sonra yalnız kayıt maddeleri kalır: %s", got)
	}
	// Kart: Durum'un ilk satırı ve Kim blokluyor (Bloklu grubunda).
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
}
