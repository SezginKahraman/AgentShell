package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

// queryCounter sorgu sayısını sayan bir sürücü sarmalayıcısıdır: tahta sorgularının madde sayısından bağımsız olduğunu kanıtlamak içindir.
var queryCounter atomic.Int64

type countingDriver struct{ inner driver.Driver }

func (d countingDriver) Open(name string) (driver.Conn, error) {
	conn, err := d.inner.Open(name)
	if err != nil {
		return nil, err
	}
	return &countingConn{conn}, nil
}

type countingConn struct{ driver.Conn }

func (c *countingConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	q, ok := c.Conn.(driver.QueryerContext)
	if !ok {
		return nil, driver.ErrSkip
	}
	queryCounter.Add(1)
	return q.QueryContext(ctx, query, args)
}

func (c *countingConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	e, ok := c.Conn.(driver.ExecerContext)
	if !ok {
		return nil, driver.ErrSkip
	}
	return e.ExecContext(ctx, query, args)
}

func (c *countingConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	if p, ok := c.Conn.(driver.ConnPrepareContext); ok {
		return p.PrepareContext(ctx, query)
	}
	return c.Conn.Prepare(query)
}

func (c *countingConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	if b, ok := c.Conn.(driver.ConnBeginTx); ok {
		return b.BeginTx(ctx, opts)
	}
	return c.Conn.Begin()
}

func init() {
	base, err := sql.Open("sqlite", "")
	if err != nil {
		panic(err)
	}
	sql.Register("sqlite-counting", countingDriver{inner: base.Driver()})
	_ = base.Close()
}

func countingStore(t *testing.T) *Store {
	t.Helper()
	db, err := sql.Open("sqlite-counting", "file:"+filepath.Join(t.TempDir(), "count.db")+"?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	if err = s.migrate(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// seedBoard n maddeyi, her biri için takipteki bir konuşmayı, açık bağı, repoyu ve birkaç olayı yazar.
func seedBoard(t *testing.T, s *Store, n int) {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC()
	for i := 0; i < n; i++ {
		key := fmt.Sprintf("HOT-%d", 1000+i)
		id := fmt.Sprintf("session-%d", i)
		if err := s.UpsertWorkItem(ctx, &domain.WorkItem{Key: key, Title: key, Status: "Testing", Source: domain.WorkItemSourceManual}); err != nil {
			t.Fatal(err)
		}
		session := domain.AgentSession{ID: id, Client: "claude", Title: key, State: domain.AgentWorking, StartedAt: now.Add(-time.Hour), LastEventAt: now, StateSince: now, WorkItem: key}
		if err := s.UpsertAgentSession(ctx, &session); err != nil {
			t.Fatal(err)
		}
		if err := s.SetAgentTracking(ctx, id, true, now.Add(-time.Hour)); err != nil {
			t.Fatal(err)
		}
		if err := s.UpsertAgentSessionRepo(ctx, id, domain.AgentSessionRepo{RepoRoot: "/work/" + key, Branch: "master", LastSeenAt: now}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.OpenWorkItemLink(ctx, id, key, domain.LinkSourceBranch, now.Add(-time.Hour)); err != nil {
			t.Fatal(err)
		}
		events := []domain.AgentEvent{
			{ID: fmt.Sprintf("ev-%d-a", i), SessionID: id, At: now.Add(-30 * time.Minute), Kind: domain.EventKindCommit, OK: true, Summary: "commit", WorkItem: key},
			{ID: fmt.Sprintf("ev-%d-b", i), SessionID: id, At: now.Add(-20 * time.Minute), Kind: domain.EventKindTestRun, OK: i%2 == 0, Summary: "test", WorkItem: key},
			{ID: fmt.Sprintf("ev-%d-c", i), SessionID: id, At: now.Add(-10 * time.Minute), Kind: domain.EventKindActivity, OK: true, Summary: "okuma", WorkItem: key},
		}
		if err := s.InsertAgentEvents(ctx, events); err != nil {
			t.Fatal(err)
		}
	}
}

func TestWorkBoardSnapshotQueryCountDoesNotGrowWithItems(t *testing.T) {
	counts := map[int]int64{}
	for _, n := range []int{1, 100} {
		s := countingStore(t)
		seedBoard(t, s, n)
		queryCounter.Store(0)
		snap, err := s.WorkBoardSnapshot(context.Background(), time.Now())
		if err != nil {
			t.Fatal(err)
		}
		counts[n] = queryCounter.Load()
		if len(snap.Items) != n || len(snap.Sessions) != n || len(snap.OpenLinks) != n || len(snap.LastMilestones) != n || len(snap.LastResults) != n {
			t.Fatalf("n=%d: items=%d sessions=%d links=%d milestones=%d results=%d", n, len(snap.Items), len(snap.Sessions), len(snap.OpenLinks), len(snap.LastMilestones), len(snap.LastResults))
		}
		if len(snap.Sessions[0].Repos) != 1 {
			t.Fatalf("repolar yüklenmedi: %+v", snap.Sessions[0])
		}
		if m := snap.LastMilestones["HOT-1000"]; m.Kind != domain.EventKindTestRun || m.ID != "ev-0-b" {
			t.Fatalf("son milestone activity olamaz: %+v", m)
		}
		if r, ok := snap.LastResults["HOT-1001"][domain.EventKindTestRun]; n > 1 && (!ok || r.OK || r.ID != "ev-1-b") {
			t.Fatalf("son test sonucu: %+v", r)
		}
	}
	if counts[1] != counts[100] || counts[100] < 5 || counts[100] > 10 {
		t.Fatalf("sorgu sayısı madde sayısına bağlı olmamalı: %v", counts)
	}
}

func TestWorkBoardSnapshotLeavesOutUntrackedConversationsButKeepsTheirHistory(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	seedBoard(t, s, 2)
	if err := s.SetAgentTracking(ctx, "session-1", false, time.Now()); err != nil {
		t.Fatal(err)
	}
	snap, err := s.WorkBoardSnapshot(ctx, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Sessions) != 1 || len(snap.OpenLinks) != 1 || snap.Sessions[0].ID != "session-0" {
		t.Fatalf("takipsiz konuşma tahtaya girmemeli: sessions=%+v links=%+v", snap.Sessions, snap.OpenLinks)
	}
	// Takip bayrağı geçmişi gizlemez: takipsiz konuşmanın kayıtlı olayları kartın son milestone ve sonucunda kalır.
	if m := snap.LastMilestones["HOT-1001"]; m.ID != "ev-1-b" {
		t.Errorf("takipsiz konuşmanın kayıtlı milestone'u kalmalı: %+v", m)
	}
	if r, ok := snap.LastResults["HOT-1001"][domain.EventKindTestRun]; !ok || r.ID != "ev-1-b" {
		t.Errorf("takipsiz konuşmanın kayıtlı test sonucu kalmalı: %+v", r)
	}
	if snap.Active["HOT-1001"] {
		t.Error("takipsiz konuşma maddeyi aktif yapamaz")
	}
}

func TestWorkItemTimelinePagesAndMergesTransitions(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	base := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	seedBoard(t, s, 1)
	if err := s.UpsertWorkItem(ctx, &domain.WorkItem{Key: "HOT-2000", Title: "Çocuk", ParentKey: "HOT-1000"}); err != nil {
		t.Fatal(err)
	}
	var evs []domain.AgentEvent
	for i := 0; i < 10; i++ {
		key := "HOT-1000"
		if i%3 == 0 {
			key = "HOT-2000"
		}
		kind := domain.EventKindActivity
		if i%2 == 0 {
			kind = domain.EventKindCommit
		}
		evs = append(evs, domain.AgentEvent{ID: fmt.Sprintf("t-%02d", i), SessionID: "session-0", At: base.Add(time.Duration(i) * time.Minute), Kind: kind, OK: true, Summary: fmt.Sprintf("olay %d", i), WorkItem: key})
	}
	// Aynı anda bir olay ve iki geçiş: sıra (zaman, kimlik) ile belirlenir.
	evs = append(evs, domain.AgentEvent{ID: "t-tie", SessionID: "session-0", At: base.Add(5 * time.Minute), Kind: domain.EventKindCommit, OK: true, WorkItem: "HOT-1000"})
	// Başarılı jira_transition olayı geçiş satırıyla tekrar olmasın diye çıkar; başarısızı kalır.
	evs = append(evs,
		domain.AgentEvent{ID: "t-jira-ok", SessionID: "session-0", At: base.Add(6 * time.Minute), Kind: domain.EventKindJiraTransition, OK: true, WorkItem: "HOT-1000"},
		domain.AgentEvent{ID: "t-jira-bad", SessionID: "session-0", At: base.Add(6 * time.Minute), Kind: domain.EventKindJiraTransition, OK: false, WorkItem: "HOT-1000"})
	if err := s.InsertAgentEvents(ctx, evs); err != nil {
		t.Fatal(err)
	}
	for i, at := range []time.Duration{5 * time.Minute, 5 * time.Minute, 20 * time.Minute} {
		tr := domain.WorkItemTransition{Key: "HOT-1000", At: base.Add(at), ToStatus: fmt.Sprintf("S%d", i), Actor: "session-"}
		if err := s.InsertWorkItemTransition(ctx, &tr); err != nil {
			t.Fatal(err)
		}
	}
	// Başka bir maddenin satırları karışmaz.
	other := domain.WorkItemTransition{Key: "HOT-9999", At: base, ToStatus: "X"}
	if err := s.InsertWorkItemTransition(ctx, &other); err != nil {
		t.Fatal(err)
	}

	keys := []string{"HOT-1000", "HOT-2000"}
	var all []string
	cursor := ""
	pages := 0
	for {
		entries, next, err := s.WorkItemTimeline(ctx, TimelineQuery{Keys: keys, Cursor: cursor, Limit: 4})
		if err != nil {
			t.Fatal(err)
		}
		pages++
		for _, e := range entries {
			all = append(all, e.ID)
		}
		if next == "" {
			break
		}
		cursor = next
		if pages > 10 {
			t.Fatal("imleç ilerlemiyor")
		}
	}
	// 11 olay (seedBoard'un 3'ü dahil değil: o oturumun olayları HOT-1000'e yazılı) + jira-bad + 3 geçiş; hepsi tam bir kez ve sıralı.
	seen := map[string]bool{}
	for _, id := range all {
		if seen[id] {
			t.Fatalf("satır tekrar etti: %s in %v", id, all)
		}
		seen[id] = true
	}
	if seen["e:t-jira-ok"] || !seen["e:t-jira-bad"] {
		t.Errorf("jira_transition ok olayı çıkmalı, başarısızı kalmalı: %v", all)
	}
	for _, want := range []string{"e:t-00", "e:t-09", "e:t-tie", transitionSortID(1), transitionSortID(2), transitionSortID(3)} {
		if !seen[want] {
			t.Errorf("eksik satır %s: %v", want, all)
		}
	}
	if seen[transitionSortID(4)] {
		t.Error("başka maddenin geçişi karışmamalı")
	}
	// Tek sayfada okunan sıra ile sayfa sayfa okunan sıra aynıdır.
	whole, next, err := s.WorkItemTimeline(ctx, TimelineQuery{Keys: keys, Limit: 200})
	if err != nil || next != "" {
		t.Fatalf("whole: %v next=%q", err, next)
	}
	for i, e := range whole {
		if e.ID != all[i] {
			t.Fatalf("sayfalı sıra farklı: %d %s != %s", i, e.ID, all[i])
		}
		if i > 0 && whole[i-1].At.Before(e.At) {
			t.Fatalf("yeniden eskiye değil: %v", whole)
		}
	}
	if len(whole) != len(all) {
		t.Fatalf("%d != %d", len(whole), len(all))
	}

	// Yalnız milestone'lar: activity olayları çıkar.
	milestones, _, err := s.WorkItemTimeline(ctx, TimelineQuery{Keys: keys, MilestonesOnly: true, Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range milestones {
		if e.Event != nil && e.Event.Kind == domain.EventKindActivity {
			t.Fatalf("activity çıkmalıydı: %+v", e.Event)
		}
	}
	if len(milestones) >= len(whole) {
		t.Errorf("milestone listesi daha kısa olmalı: %d >= %d", len(milestones), len(whole))
	}
	if _, _, err = s.WorkItemTimeline(ctx, TimelineQuery{Keys: keys, Cursor: "bozuk"}); !errors.Is(err, ErrInvalidCursor) {
		t.Errorf("bozuk imleç: %v", err)
	}
}

func TestWorkItemTimelineKeepsHistoryOfUntrackedConversations(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	seedBoard(t, s, 1)
	if err := s.SetAgentTracking(ctx, "session-0", false, time.Now()); err != nil {
		t.Fatal(err)
	}
	// Takip bayrağı kaydı kapatır, geçmişi gizlemez.
	entries, _, _ := s.WorkItemTimeline(ctx, TimelineQuery{Keys: []string{"HOT-1000"}, Limit: 50})
	if len(entries) != 3 {
		t.Fatalf("takipsiz konuşmanın kayıtlı olayları okunur: %d", len(entries))
	}
}

func TestPatchWorkItem(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	if err := s.UpsertWorkItem(ctx, &domain.WorkItem{Key: "HOT-1", Title: "Jira başlığı", TitleSource: domain.WorkItemTitleObserved, Blocked: true, BlockedReason: "eski"}); err != nil {
		t.Fatal(err)
	}
	title, hidden := "  Elle başlık ", true
	if err := s.PatchWorkItem(ctx, "HOT-1", WorkItemPatch{Title: &title, Hidden: &hidden}); err != nil {
		t.Fatal(err)
	}
	got, _ := s.WorkItem(ctx, "HOT-1")
	if got.Title != "Elle başlık" || got.TitleSource != domain.WorkItemTitleManual || !got.Hidden || !got.Blocked || got.BlockedReason != "eski" {
		t.Fatalf("got = %+v", got)
	}
	off := false
	if err := s.PatchWorkItem(ctx, "HOT-1", WorkItemPatch{Blocked: &off}); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.WorkItem(ctx, "HOT-1"); got.Blocked || got.BlockedReason != "" {
		t.Fatalf("blok kalkınca neden temizlenir: %+v", got)
	}
	on, reason := true, "SQL Request bekliyor"
	if err := s.PatchWorkItem(ctx, "HOT-1", WorkItemPatch{Blocked: &on, BlockedReason: &reason}); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.WorkItem(ctx, "HOT-1"); !got.Blocked || got.BlockedReason != reason {
		t.Fatalf("got = %+v", got)
	}
	empty := "   "
	if err := s.PatchWorkItem(ctx, "HOT-1", WorkItemPatch{Title: &empty}); !errors.Is(err, ErrInvalidWorkItemPatch) {
		t.Errorf("boş başlık: %v", err)
	}
	if err := s.PatchWorkItem(ctx, "NOPE-1", WorkItemPatch{Hidden: &on}); !errors.Is(err, ErrNotFound) {
		t.Errorf("olmayan madde: %v", err)
	}
}

func TestWorkItemURLTemplateSetting(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	if got := s.WorkItemURLTemplate(ctx); got != "" {
		t.Fatalf("varsayılan boş: %q", got)
	}
	if err := s.SetWorkItemURLTemplate(ctx, " https://jira.example.com/browse/{key} "); err != nil {
		t.Fatal(err)
	}
	if got := s.WorkItemURLTemplate(ctx); got != "https://jira.example.com/browse/{key}" {
		t.Fatalf("got %q", got)
	}
	settings, _ := s.Settings(ctx)
	if settings.WorkItemURLTemplate != "https://jira.example.com/browse/{key}" {
		t.Fatalf("settings = %+v", settings)
	}
	for _, bad := range []string{"javascript:alert({key})", "https://jira.example.com/browse/", "ftp://x/{key}"} {
		if err := s.SetWorkItemURLTemplate(ctx, bad); !errors.Is(err, domain.ErrWorkItemURLTemplate) {
			t.Errorf("%q kabul edildi: %v", bad, err)
		}
	}
	if err := s.SetWorkItemURLTemplate(ctx, ""); err != nil || s.WorkItemURLTemplate(ctx) != "" {
		t.Errorf("boş şablon kaldırır: %v", err)
	}
}
