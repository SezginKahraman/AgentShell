package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

var workNow = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

func TestWorkItemUpsertRoundTripKeepsNoteOwnedFields(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	changed := workNow.Add(-time.Hour)
	item := domain.WorkItem{Key: "HOT-38017", Title: "Yatak tipi", TitleSource: "observed", Status: "Testing", StatusCategory: "in_progress", IssueType: "Epic", ParentKey: "HOT-1",
		Priority: "High", Blocked: true, BlockedReason: "SQL Request bekliyor", Hidden: false, Source: "observed", StatusChangedAt: changed}
	if err := s.UpsertWorkItem(ctx, &item); err != nil {
		t.Fatal(err)
	}
	got, err := s.WorkItem(ctx, "HOT-38017")
	if err != nil || got.Title != "Yatak tipi" || got.Status != "Testing" || !got.Blocked || got.BlockedReason != "SQL Request bekliyor" || got.ParentKey != "HOT-1" ||
		!got.StatusChangedAt.Equal(changed) || got.UpdatedAt.IsZero() || got.Source != "observed" || got.TitleSource != "observed" {
		t.Fatalf("got = %+v err=%v", got, err)
	}
	if _, err = s.WorkItem(ctx, "NOPE-1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("olmayan madde: %v", err)
	}
	// Notlar tarayıcısının sahip olduğu alanlar (in_notes, note_name) maddenin sonraki yazmalarında ezilmez.
	if err = s.SetWorkItemNotes(ctx, map[string]string{"HOT-38017": "HOT-38017 Yatak Tipi ve Adedi"}); err != nil {
		t.Fatal(err)
	}
	item.Status = "Code Review"
	item.InNotes, item.NoteName = false, ""
	if err = s.UpsertWorkItem(ctx, &item); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.WorkItem(ctx, "HOT-38017"); got.Status != "Code Review" || !got.InNotes || got.NoteName != "HOT-38017 Yatak Tipi ve Adedi" {
		t.Fatalf("not alanları korunmalı: %+v", got)
	}
}

func TestSetWorkItemNotesSetsAndClears(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	if err := s.UpsertWorkItem(ctx, &domain.WorkItem{Key: "HOT-1", Title: "Bir", Source: "observed"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetWorkItemNotes(ctx, map[string]string{"HOT-1": "HOT-1 Bir", "HOT-2": "HOT-2 Iki"}); err != nil {
		t.Fatal(err)
	}
	// Kayıtlı olmayan anahtar için de satır oluşur (not kaynaklı), var olanın başlığına dokunulmaz.
	one, _ := s.WorkItem(ctx, "HOT-1")
	two, err := s.WorkItem(ctx, "HOT-2")
	if err != nil || !one.InNotes || one.Title != "Bir" || one.Source != "observed" || !two.InNotes || two.Source != "note" || two.NoteName != "HOT-2 Iki" {
		t.Fatalf("one=%+v two=%+v err=%v", one, two, err)
	}
	// Notlarda artık olmayan anahtarın in_notes'u temizlenir ama satır ve geçmiş kalır.
	if err = s.SetWorkItemNotes(ctx, map[string]string{"HOT-2": "HOT-2 Iki"}); err != nil {
		t.Fatal(err)
	}
	one, err = s.WorkItem(ctx, "HOT-1")
	if err != nil || one.InNotes || one.NoteName != "" || one.Title != "Bir" {
		t.Fatalf("one = %+v err=%v", one, err)
	}
	if err = s.SetWorkItemNotes(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if two, _ = s.WorkItem(ctx, "HOT-2"); two.InNotes {
		t.Fatalf("boş küme hepsini temizlemeli: %+v", two)
	}
}

func TestWorkItemsFilter(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	for _, it := range []domain.WorkItem{{Key: "B-2", Source: "observed"}, {Key: "A-1", Source: "observed"}, {Key: "C-3", Source: "observed", Hidden: true}} {
		it := it
		if err := s.UpsertWorkItem(ctx, &it); err != nil {
			t.Fatal(err)
		}
	}
	all, err := s.WorkItems(ctx, WorkItemFilter{IncludeHidden: true})
	if err != nil || len(all) != 3 || all[0].Key != "A-1" || all[2].Key != "C-3" {
		t.Fatalf("hepsi anahtara göre sıralı gelmeli: %+v %v", all, err)
	}
	visible, _ := s.WorkItems(ctx, WorkItemFilter{})
	if len(visible) != 2 {
		t.Fatalf("gizli madde varsayılan listede olmamalı: %+v", visible)
	}
	some, _ := s.WorkItems(ctx, WorkItemFilter{Keys: []string{"B-2", "C-3", "ZZ-9"}, IncludeHidden: true})
	if len(some) != 2 || some[0].Key != "B-2" || some[1].Key != "C-3" {
		t.Fatalf("anahtar süzgeci: %+v", some)
	}
}

func TestWorkItemTransitionsAreKeptInOrder(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	for i, to := range []string{"Development", "Code Review", "Testing"} {
		tr := domain.WorkItemTransition{Key: "HOT-1", At: workNow.Add(time.Duration(i) * time.Hour), FromStatus: "x", ToStatus: to, Actor: "3f9c21ab", Source: "observed"}
		if err := s.InsertWorkItemTransition(ctx, &tr); err != nil || tr.ID == 0 {
			t.Fatalf("id=%d err=%v", tr.ID, err)
		}
	}
	if err := s.InsertWorkItemTransition(ctx, &domain.WorkItemTransition{Key: "HOT-2", At: workNow, ToStatus: "Done", Source: "manual"}); err != nil {
		t.Fatal(err)
	}
	list, err := s.WorkItemTransitions(ctx, "HOT-1")
	if err != nil || len(list) != 3 || list[0].ToStatus != "Development" || list[2].ToStatus != "Testing" || list[0].Actor != "3f9c21ab" || list[0].Source != "observed" {
		t.Fatalf("list = %+v err=%v", list, err)
	}
	if none, _ := s.WorkItemTransitions(ctx, "HOT-9"); none == nil || len(none) != 0 {
		t.Fatalf("geçişi olmayan madde boş dizi vermeli: %#v", none)
	}
}

func TestOpenLinkClosesPrevious(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	if _, err := s.CurrentWorkItemLink(ctx, "s1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("bağ yokken: %v", err)
	}
	first, err := s.OpenWorkItemLink(ctx, "s1", "HOT-1", "title", workNow)
	if err != nil || first.ID == 0 || first.To != nil || first.Key != "HOT-1" || first.Source != "title" {
		t.Fatalf("first = %+v err=%v", first, err)
	}
	// Başka bir oturumun bağı etkilenmez.
	if _, err = s.OpenWorkItemLink(ctx, "s2", "HOT-1", "branch", workNow); err != nil {
		t.Fatal(err)
	}
	// Aynı anahtar ve kaynakla yeniden açmak yeni satır üretmez.
	same, err := s.OpenWorkItemLink(ctx, "s1", "HOT-1", "title", workNow.Add(time.Minute))
	if err != nil || same.ID != first.ID {
		t.Fatalf("aynı bağ yinelenmemeli: %+v %v", same, err)
	}
	later := workNow.Add(time.Hour)
	second, err := s.OpenWorkItemLink(ctx, "s1", "HOT-2", "explicit", later)
	if err != nil || second.Key != "HOT-2" || second.To != nil {
		t.Fatalf("second = %+v err=%v", second, err)
	}
	current, err := s.CurrentWorkItemLink(ctx, "s1")
	if err != nil || current.ID != second.ID {
		t.Fatalf("güncel bağ HOT-2 olmalı: %+v %v", current, err)
	}
	links, err := s.WorkItemLinks(ctx, "HOT-1")
	if err != nil || len(links) != 2 {
		t.Fatalf("HOT-1 bağları: %+v %v", links, err)
	}
	var s1Link *domain.WorkItemLink
	for i := range links {
		if links[i].SessionID == "s1" {
			s1Link = &links[i]
		}
	}
	if s1Link == nil || s1Link.To == nil || !s1Link.To.Equal(later) {
		t.Fatalf("önceki bağ yeni bağın başladığı anda kapanmalı: %+v", s1Link)
	}
	// Oturum başına tek açık bağ: veritabanı da bunu zorlar.
	open := 0
	for _, key := range []string{"HOT-1", "HOT-2"} {
		ls, _ := s.WorkItemLinks(ctx, key)
		for _, l := range ls {
			if l.SessionID == "s1" && l.To == nil {
				open++
			}
		}
	}
	if open != 1 {
		t.Fatalf("s1 için %d açık bağ", open)
	}
	// Bağı temizlemek açık aralığı kapatır ve başka bir şey açmaz; tekrarı zararsızdır.
	if err = s.CloseWorkItemLink(ctx, "s1", later.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CurrentWorkItemLink(ctx, "s1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("temizlenen bağ güncel olmamalı: %v", err)
	}
	if err = s.CloseWorkItemLink(ctx, "s1", later.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
}

func TestActiveLinkedWorkItemKeysCountTrackedLiveSessionsAndRecentlyEndedOnes(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	mk := func(id, state string, last time.Time, tracked bool) {
		sess := domain.AgentSession{ID: id, State: state, StartedAt: last, LastEventAt: last, StateSince: last}
		if state == domain.AgentEnded {
			sess.EndedAt = &last
		}
		if err := s.UpsertAgentSession(ctx, &sess); err != nil {
			t.Fatal(err)
		}
		if err := s.SetAgentTracking(ctx, id, tracked, last); err != nil {
			t.Fatal(err)
		}
	}
	mk("live", domain.AgentWorking, workNow.Add(-time.Hour), true)
	mk("waiting", domain.AgentYourTurn, workNow.Add(-23*time.Hour), true)
	mk("stale", domain.AgentWorking, workNow.Add(-2*time.Hour), true) // takılmış ama uykuda değil
	mk("dormant", domain.AgentYourTurn, workNow.Add(-25*time.Hour), true)
	mk("ended-23h", domain.AgentEnded, workNow.Add(-23*time.Hour), true)
	mk("ended-25h", domain.AgentEnded, workNow.Add(-25*time.Hour), true)
	// Bitiş zamanı, son olaydan sonra olabilir: ended_at ölçüt alınır.
	endedLate := workNow.Add(-2 * time.Hour)
	if err := s.UpsertAgentSession(ctx, &domain.AgentSession{ID: "ended-late", State: domain.AgentEnded, StartedAt: workNow.Add(-90 * time.Hour), LastEventAt: workNow.Add(-90 * time.Hour), StateSince: endedLate, EndedAt: &endedLate}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetAgentTracking(ctx, "ended-late", true, endedLate); err != nil {
		t.Fatal(err)
	}
	mk("untracked", domain.AgentWorking, workNow.Add(-time.Hour), false)
	for session, key := range map[string]string{"live": "K-LIVE", "waiting": "K-WAIT", "stale": "K-STALE", "dormant": "K-DORMANT", "ended-23h": "K-ENDED-23", "ended-25h": "K-ENDED-25", "ended-late": "K-ENDED-LATE", "untracked": "K-UNTRACKED"} {
		if _, err := s.OpenWorkItemLink(ctx, session, key, "branch", workNow.Add(-time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	// Kapalı bağ sayılmaz.
	if _, err := s.OpenWorkItemLink(ctx, "live", "K-NEXT", "explicit", workNow); err != nil {
		t.Fatal(err)
	}
	keys, err := s.ActiveLinkedWorkItemKeys(ctx, workNow)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"K-NEXT": true, "K-WAIT": true, "K-STALE": true, "K-ENDED-23": true, "K-ENDED-LATE": true}
	if len(keys) != len(want) {
		t.Fatalf("keys = %v", keys)
	}
	for k := range want {
		if !keys[k] {
			t.Errorf("%s eksik: %v", k, keys)
		}
	}
}

func TestWorkNotesDirSettingDefaultsToTheTakipFolder(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	home := t.TempDir()
	t.Setenv("HOME", home)
	if got := s.WorkNotesDir(ctx); got != filepath.Join(home, "notes", "takip", "maddeler") {
		t.Fatalf("varsayılan = %q", got)
	}
	if err := s.SetWorkNotesDir(ctx, "~/baska/klasor"); err != nil {
		t.Fatal(err)
	}
	if got := s.WorkNotesDir(ctx); got != filepath.Join(home, "baska", "klasor") {
		t.Fatalf("~ açılmalı: %q", got)
	}
	if err := s.SetWorkNotesDir(ctx, "/mutlak/yol"); err != nil || s.WorkNotesDir(ctx) != "/mutlak/yol" {
		t.Fatalf("mutlak yol: %q %v", s.WorkNotesDir(ctx), err)
	}
	if err := s.SetWorkNotesDir(ctx, "   "); err != nil || s.WorkNotesDir(ctx) != filepath.Join(home, "notes", "takip", "maddeler") {
		t.Fatalf("boş değer varsayılana dönmeli: %q", s.WorkNotesDir(ctx))
	}
}

func TestUpdateWorkItemLinkSourceChangesTheOpenRangeInPlace(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	link, err := s.OpenWorkItemLink(ctx, "s1", "HOT-1", "title", workNow)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.UpdateWorkItemLinkSource(ctx, link.ID, "branch"); err != nil {
		t.Fatal(err)
	}
	links, _ := s.WorkItemLinks(ctx, "HOT-1")
	if len(links) != 1 || links[0].ID != link.ID || links[0].Source != "branch" || links[0].To != nil || !links[0].From.Equal(workNow) {
		t.Fatalf("aralık yerinde güncellenmeli: %+v", links)
	}
	// Kapalı bağ ya da olmayan kimlik güncellenmez.
	if err = s.CloseWorkItemLink(ctx, "s1", workNow.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err = s.UpdateWorkItemLinkSource(ctx, link.ID, "commit"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("kapalı bağ: %v", err)
	}
	if err = s.UpdateWorkItemLinkSource(ctx, 9999, "commit"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("olmayan bağ: %v", err)
	}
}
