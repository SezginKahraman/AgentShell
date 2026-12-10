package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

func sp(v string) *string { return &v }
func bp(v bool) *bool     { return &v }

func TestApplyRecordCreatesItemAndUpdate(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	at := workNow
	update, changed, err := s.ApplyWorkItemRecord(ctx, "HOT-1", domain.WorkItemRecordPatch{
		Title: sp("Yatak tipi"), StatusNote: sp("Testte"), NextStep: sp("PM onayı"),
		AddRefs: []domain.WorkItemRef{{URL: "https://jira/HOT-1", Label: "Jira", Kind: "jira", Note: "ana bilet"}},
	}, domain.UpdateSourceAgent, "sess-1", at)
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	// Yeni madde için de ayarlanan alanlar listelenir; sıra sabittir.
	if update.Summary != "Başlık, Durum, Sıradaki, Linkler güncellendi" || update.ID == 0 || update.SessionID != "sess-1" || update.Source != "agent" {
		t.Fatalf("update = %+v", update)
	}
	got, err := s.WorkItem(ctx, "HOT-1")
	if err != nil || got.Title != "Yatak tipi" || got.TitleSource != domain.WorkItemTitleManual || got.Source != domain.WorkItemSourceManual ||
		got.StatusNote != "Testte" || got.NextStep != "PM onayı" || !got.UpdatedAt.Equal(at) {
		t.Fatalf("item = %+v err=%v", got, err)
	}
	refs, _ := s.WorkItemRefs(ctx, "HOT-1")
	if len(refs) != 1 || refs[0].Label != "Jira" || refs[0].Kind != "jira" || refs[0].Note != "ana bilet" || refs[0].SessionID != "sess-1" || !refs[0].AddedAt.Equal(at) {
		t.Fatalf("refs = %+v", refs)
	}
	rows, err := s.WorkItemUpdates(ctx, "HOT-1", time.Time{}, 10)
	if err != nil || len(rows) != 1 || rows[0].ID != update.ID || len(rows[0].Changes) != 4 {
		t.Fatalf("rows = %+v err=%v", rows, err)
	}
	var statusChange domain.WorkItemFieldChange
	for _, c := range rows[0].Changes {
		if c.Field == "status_note" {
			statusChange = c
		}
		if c.Field == "refs" && (c.Before != "0 link" || c.After != "1 link") {
			t.Errorf("refs change = %+v", c)
		}
	}
	if statusChange.Before != "" || statusChange.After != "Testte" {
		t.Errorf("status change = %+v", statusChange)
	}
	// Var olan Jira başlığı olan madde: oluşturma yok, başlık manuel olur.
	if err = s.UpsertWorkItem(ctx, &domain.WorkItem{Key: "HOT-2", Title: "Jira", TitleSource: domain.WorkItemTitleObserved, Source: domain.WorkItemSourceObserved}); err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.ApplyWorkItemRecord(ctx, "HOT-2", domain.WorkItemRecordPatch{Title: sp("Benim")}, domain.UpdateSourceUser, "", at); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.WorkItem(ctx, "HOT-2"); got.Title != "Benim" || got.TitleSource != domain.WorkItemTitleManual || got.Source != domain.WorkItemSourceManual {
		t.Fatalf("item = %+v", got)
	}
}

// Eski not içe aktarmasından kalan (source note) madde, kaydı yazılınca panoya giren manual madde olur.
func TestApplyRecordPromotesNoteSourceToManual(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	if err := s.UpsertWorkItem(ctx, &domain.WorkItem{Key: "HOT-3", Title: "Not", Source: "note"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.ApplyWorkItemRecord(ctx, "HOT-3", domain.WorkItemRecordPatch{StatusNote: sp("Canlıda")}, domain.UpdateSourceAgent, "", workNow); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.WorkItem(ctx, "HOT-3"); got.Source != domain.WorkItemSourceManual {
		t.Fatalf("source = %q", got.Source)
	}
}

func TestApplyRecordNoChangeNoRow(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	patch := domain.WorkItemRecordPatch{StatusNote: sp("Aynı"), AddRefs: []domain.WorkItemRef{{URL: "u", Label: "L", Kind: "doc"}}}
	if _, changed, err := s.ApplyWorkItemRecord(ctx, "HOT-1", patch, "agent", "s", workNow); err != nil || !changed {
		t.Fatalf("ilk yazım: %v %v", changed, err)
	}
	for i := 0; i < 2; i++ {
		update, changed, err := s.ApplyWorkItemRecord(ctx, "HOT-1", patch, "agent", "s", workNow.Add(time.Minute))
		if err != nil || changed || update.ID != 0 {
			t.Fatalf("değişmeyen yazım satır bırakmamalı: %+v %v %v", update, changed, err)
		}
	}
	// Boşluk farkı değişiklik sayılmaz; boş yama hiçbir şey yapmaz.
	if _, changed, _ := s.ApplyWorkItemRecord(ctx, "HOT-1", domain.WorkItemRecordPatch{StatusNote: sp("  Aynı \n")}, "agent", "s", workNow); changed {
		t.Error("kenar boşluğu değişiklik değil")
	}
	if _, changed, _ := s.ApplyWorkItemRecord(ctx, "HOT-1", domain.WorkItemRecordPatch{}, "agent", "s", workNow); changed {
		t.Error("boş yama değişiklik değil")
	}
	rows, _ := s.WorkItemUpdates(ctx, "HOT-1", time.Time{}, 10)
	if len(rows) != 1 {
		t.Fatalf("tek satır olmalı: %d", len(rows))
	}
	// Yalnız anahtar verilen yeni madde oluşur ama satır yazılmaz.
	if _, changed, err := s.ApplyWorkItemRecord(ctx, "HOT-9", domain.WorkItemRecordPatch{}, "agent", "", workNow); err != nil || changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	if item, err := s.WorkItem(ctx, "HOT-9"); err != nil || item.Source != domain.WorkItemSourceManual {
		t.Fatalf("madde oluşmalı: %+v %v", item, err)
	}
	if rows, _ = s.WorkItemUpdates(ctx, "HOT-9", time.Time{}, 10); len(rows) != 0 {
		t.Fatalf("satır olmamalı: %+v", rows)
	}
}

func TestApplyRecordClearField(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	long := strings.Repeat("ş", 500)
	if _, _, err := s.ApplyWorkItemRecord(ctx, "HOT-1", domain.WorkItemRecordPatch{NextStep: sp("Bekle"), OpenPoints: sp(long), Details: sp("d")}, "agent", "", workNow); err != nil {
		t.Fatal(err)
	}
	// Saklanan değer kesilmez; yalnız changes JSON'daki önceki/sonraki 300 karaktere iner.
	if got, _ := s.WorkItem(ctx, "HOT-1"); len([]rune(got.OpenPoints)) != 500 {
		t.Fatalf("saklanan alan kesildi: %d", len([]rune(got.OpenPoints)))
	}
	update, changed, err := s.ApplyWorkItemRecord(ctx, "HOT-1", domain.WorkItemRecordPatch{NextStep: sp(""), OpenPoints: sp("")}, "user", "", workNow.Add(time.Minute))
	if err != nil || !changed || update.Summary != "Sıradaki, Açık konular güncellendi" {
		t.Fatalf("update = %+v changed=%v err=%v", update, changed, err)
	}
	got, _ := s.WorkItem(ctx, "HOT-1")
	if got.NextStep != "" || got.OpenPoints != "" || got.Details != "d" {
		t.Fatalf("item = %+v", got)
	}
	for _, c := range update.Changes {
		if c.Field == "open_points" && (len([]rune(c.Before)) != 300 || c.After != "") {
			t.Errorf("before 300 karaktere inmeli: %d", len([]rune(c.Before)))
		}
		if c.Field == "next_step" && (c.Before != "Bekle" || c.After != "") {
			t.Errorf("next_step = %+v", c)
		}
	}
}

func TestApplyRecordRefsUpsertAndRemove(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	add := func(at time.Time, session string, refs ...domain.WorkItemRef) (domain.WorkItemUpdate, bool) {
		u, ch, err := s.ApplyWorkItemRecord(ctx, "HOT-1", domain.WorkItemRecordPatch{AddRefs: refs}, "agent", session, at)
		if err != nil {
			t.Fatal(err)
		}
		return u, ch
	}
	add(workNow, "s1", domain.WorkItemRef{URL: "https://a", Label: "A", Kind: "mr"}, domain.WorkItemRef{URL: "/Users/x/notes/a.md", Label: "not", Kind: "bogus"}, domain.WorkItemRef{URL: "  "})
	refs, _ := s.WorkItemRefs(ctx, "HOT-1")
	if len(refs) != 2 {
		t.Fatalf("refs = %+v", refs)
	}
	byURL := map[string]domain.WorkItemRef{}
	for _, r := range refs {
		byURL[r.URL] = r
	}
	if byURL["/Users/x/notes/a.md"].Kind != "other" {
		t.Errorf("tanınmayan tür other olmalı: %+v", byURL)
	}
	// Aynı URL: etiket, tür ve not güncellenir; eklenme zamanı ve konuşma kalır; tek "Linkler" değişikliği, sayı aynı.
	u, changed := add(workNow.Add(time.Hour), "s2", domain.WorkItemRef{URL: "https://a", Label: "A2", Kind: "build", Note: "ne işe yarar"})
	if !changed || u.Summary != "Linkler güncellendi" || u.Changes[0].Before != "2 link" || u.Changes[0].After != "2 link" {
		t.Fatalf("u = %+v changed=%v", u, changed)
	}
	refs, _ = s.WorkItemRefs(ctx, "HOT-1")
	for _, r := range refs {
		if r.URL == "https://a" && (r.Label != "A2" || r.Kind != "build" || r.Note != "ne işe yarar" || r.SessionID != "s1" || !r.AddedAt.Equal(workNow)) {
			t.Fatalf("güncellenen link = %+v", r)
		}
	}
	if _, changed = add(workNow, "s2", domain.WorkItemRef{URL: "https://a", Label: "A2", Kind: "build", Note: "ne işe yarar"}); changed {
		t.Error("aynı link değişiklik değil")
	}
	// Silme: URL ile; olmayan URL etkisiz; iki değişiklik tek Linkler alanıdır.
	u, changed, err := s.ApplyWorkItemRecord(ctx, "HOT-1", domain.WorkItemRecordPatch{RemoveRefs: []string{"https://a", "https://yok"}, AddRefs: []domain.WorkItemRef{{URL: "https://b"}}}, "user", "", workNow.Add(2*time.Hour))
	if err != nil || !changed || u.Summary != "Linkler güncellendi" || len(u.Changes) != 1 || u.Changes[0].Before != "2 link" || u.Changes[0].After != "2 link" {
		t.Fatalf("u = %+v changed=%v err=%v", u, changed, err)
	}
	refs, _ = s.WorkItemRefs(ctx, "HOT-1")
	if len(refs) != 2 {
		t.Fatalf("refs = %+v", refs)
	}
	if u, changed, _ = s.ApplyWorkItemRecord(ctx, "HOT-1", domain.WorkItemRecordPatch{RemoveRefs: []string{"https://yok"}}, "user", "", workNow); changed {
		t.Errorf("olmayan linki silmek değişiklik değil: %+v", u)
	}
}

func TestBlockedByImpliesBlocked(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	update, _, err := s.ApplyWorkItemRecord(ctx, "HOT-1", domain.WorkItemRecordPatch{BlockedBy: sp("DEV-21407")}, "agent", "", workNow)
	if err != nil || update.Summary != "Blokaj, Kim blokluyor güncellendi" {
		t.Fatalf("update = %+v err=%v", update, err)
	}
	got, _ := s.WorkItem(ctx, "HOT-1")
	if !got.Blocked || got.BlockedBy != "DEV-21407" {
		t.Fatalf("item = %+v", got)
	}
	// Blokaj açıkça kapatılırsa neden de temizlenir; blocked_by'a dokunulmaz.
	if _, _, err = s.ApplyWorkItemRecord(ctx, "HOT-1", domain.WorkItemRecordPatch{BlockedReason: sp("SQL bekliyor")}, "agent", "", workNow); err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.ApplyWorkItemRecord(ctx, "HOT-1", domain.WorkItemRecordPatch{Blocked: bp(false)}, "user", "", workNow); err != nil {
		t.Fatal(err)
	}
	got, _ = s.WorkItem(ctx, "HOT-1")
	if got.Blocked || got.BlockedReason != "" || got.BlockedBy != "" {
		t.Fatalf("açık blocked=false neden ve blocked_by'ı da temizler: %+v", got)
	}
}

func TestUnblockClearsBlockedBy(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	if _, _, err := s.ApplyWorkItemRecord(ctx, "HOT-1", domain.WorkItemRecordPatch{BlockedBy: sp("DEV-1"), BlockedReason: sp("SQL")}, "agent", "", workNow); err != nil {
		t.Fatal(err)
	}
	update, changed, err := s.ApplyWorkItemRecord(ctx, "HOT-1", domain.WorkItemRecordPatch{Blocked: bp(false)}, "user", "", workNow)
	if err != nil || !changed || update.Summary != "Blokaj, Kim blokluyor güncellendi" {
		t.Fatalf("update = %+v changed=%v err=%v", update, changed, err)
	}
	if got, _ := s.WorkItem(ctx, "HOT-1"); got.Blocked || got.BlockedBy != "" || got.BlockedReason != "" {
		t.Fatalf("item = %+v", got)
	}
	// Aynı yazımda verilen alanlar korunur; blocked verilmezse dolu blocked_by bloklu yapar.
	if _, _, err = s.ApplyWorkItemRecord(ctx, "HOT-1", domain.WorkItemRecordPatch{Blocked: bp(false), BlockedBy: sp("DEV-2")}, "user", "", workNow); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.WorkItem(ctx, "HOT-1"); got.Blocked || got.BlockedBy != "DEV-2" {
		t.Fatalf("aynı yazımda verilen blocked_by kalır: %+v", got)
	}
	if _, _, err = s.ApplyWorkItemRecord(ctx, "HOT-1", domain.WorkItemRecordPatch{BlockedBy: sp("DEV-3")}, "agent", "", workNow); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.WorkItem(ctx, "HOT-1"); !got.Blocked || got.BlockedBy != "DEV-3" {
		t.Fatalf("item = %+v", got)
	}
}

func TestUpdateRowsPageAndSessionIsSetOnce(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	var ids []int64
	for i := 0; i < 5; i++ {
		u, _, err := s.ApplyWorkItemRecord(ctx, "HOT-1", domain.WorkItemRecordPatch{NextStep: sp(strings.Repeat("x", i+1))}, "agent", "", workNow.Add(time.Duration(i)*time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, u.ID)
	}
	page, _ := s.WorkItemUpdates(ctx, "HOT-1", time.Time{}, 2)
	if len(page) != 2 || page[0].ID != ids[4] || page[1].ID != ids[3] {
		t.Fatalf("page = %+v", page)
	}
	older, _ := s.WorkItemUpdates(ctx, "HOT-1", page[1].At, 10)
	if len(older) != 3 || older[0].ID != ids[2] {
		t.Fatalf("older = %+v", older)
	}
	if err := s.SetWorkItemUpdateSession(ctx, ids[0], "first"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetWorkItemUpdateSession(ctx, ids[0], "second"); err != nil {
		t.Fatal(err)
	}
	all, _ := s.WorkItemUpdates(ctx, "HOT-1", time.Time{}, 10)
	if all[4].SessionID != "first" {
		t.Fatalf("ilk yazan kazanır: %+v", all[4])
	}
	if err := s.SetWorkItemUpdateSession(ctx, 9999, "x"); !errors.Is(err, ErrNotFound) {
		t.Errorf("olmayan satır: %v", err)
	}
}

func TestRecordFieldsSurviveJiraUpserts(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	if _, _, err := s.ApplyWorkItemRecord(ctx, "HOT-1", domain.WorkItemRecordPatch{StatusNote: sp("Benim durumum"), Details: sp("Tablo")}, "agent", "", workNow); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertWorkItem(ctx, &domain.WorkItem{Key: "HOT-1", Title: "Jira", Status: "Testing", Source: domain.WorkItemSourceObserved}); err != nil {
		t.Fatal(err)
	}
	got, _ := s.WorkItem(ctx, "HOT-1")
	if got.StatusNote != "Benim durumum" || got.Details != "Tablo" || got.Status != "Testing" {
		t.Fatalf("Jira yazımı kaydı ezdi: %+v", got)
	}
	list, _ := s.WorkItems(ctx, WorkItemFilter{})
	if len(list) != 1 || list[0].StatusNote != "Benim durumum" {
		t.Fatalf("liste: %+v", list)
	}
}

func TestTimelineMergesUpdates(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	seedBoard(t, s, 1) // HOT-1000 için takipteki session-0 ve üç olay
	base := time.Now().UTC().Add(-time.Hour)
	// Aynı anda bir olay, bir geçiş ve iki güncelleme: sıra (zaman, önek, kimlik) ile belirlenir ve sayfalar arasında kaybolmaz.
	tie := base.Add(5 * time.Minute)
	if err := s.InsertAgentEvents(ctx, []domain.AgentEvent{{ID: "tie-ev", SessionID: "session-0", At: tie, Kind: domain.EventKindCommit, OK: true, WorkItem: "HOT-1000"},
		{ID: "ev-upd", SessionID: "session-0", At: tie, Kind: domain.EventKindItemUpdate, OK: true, WorkItem: "HOT-1000"}}); err != nil {
		t.Fatal(err)
	}
	tr := domain.WorkItemTransition{Key: "HOT-1000", At: tie, ToStatus: "Testing"}
	if err := s.InsertWorkItemTransition(ctx, &tr); err != nil {
		t.Fatal(err)
	}
	for i, session := range []string{"session-0", "", ""} {
		if _, _, err := s.ApplyWorkItemRecord(ctx, "HOT-1000", domain.WorkItemRecordPatch{NextStep: sp(strings.Repeat("a", i+1))}, domain.UpdateSourceAgent, session, tie); err != nil {
			t.Fatal(err)
		}
	}
	keys := []string{"HOT-1000"}
	whole, next, err := s.WorkItemTimeline(ctx, TimelineQuery{Keys: keys, Limit: 200})
	if err != nil || next != "" {
		t.Fatal(err, next)
	}
	var updates int
	for _, e := range whole {
		if e.Type == TimelineUpdate {
			updates++
			if e.Update == nil || e.Update.Summary != "Sıradaki güncellendi" || e.ID != updateSortID(e.Update.ID) {
				t.Errorf("update satırı: %+v", e)
			}
		}
		if e.Event != nil && e.Event.ID == "ev-upd" {
			t.Error("item_update olayı güncelleme satırıyla tekrarlanmamalı")
		}
	}
	if updates != 3 {
		t.Fatalf("3 güncelleme olmalı: %d", updates)
	}
	// Aynı zamandaki satırlar: güncellemeler (u) geçişten (t), geçiş olaydan (e) önce gelir.
	var order []string
	for _, e := range whole {
		if e.At.Equal(tie) {
			order = append(order, e.ID[:2])
		}
	}
	if strings.Join(order, "") != "u:u:u:t:e:" {
		t.Fatalf("eşit zamanda sıra: %v", order)
	}
	// 2'şerli sayfalar aynı sırayı ve satırların hepsini verir.
	var paged []string
	cursor := ""
	for i := 0; i < 20; i++ {
		page, nx, err := s.WorkItemTimeline(ctx, TimelineQuery{Keys: keys, Limit: 2, Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range page {
			paged = append(paged, e.ID)
		}
		if nx == "" {
			break
		}
		cursor = nx
	}
	if len(paged) != len(whole) {
		t.Fatalf("sayfalı %d != %d", len(paged), len(whole))
	}
	for i := range whole {
		if paged[i] != whole[i].ID {
			t.Fatalf("sıra farklı %d: %s != %s", i, paged[i], whole[i].ID)
		}
	}
	// Konuşma süzgeci: yalnız o konuşmanın güncellemesi; milestone süzgeci güncellemeleri tutar.
	only, _, _ := s.WorkItemTimeline(ctx, TimelineQuery{Keys: keys, SessionID: "session-0", Limit: 200})
	var own int
	for _, e := range only {
		if e.Type == TimelineUpdate {
			own++
			if e.Update.SessionID != "session-0" {
				t.Errorf("başka konuşmanın güncellemesi: %+v", e.Update)
			}
		}
	}
	if own != 1 {
		t.Fatalf("session-0'ın tek güncellemesi: %d", own)
	}
	milestones, _, _ := s.WorkItemTimeline(ctx, TimelineQuery{Keys: keys, MilestonesOnly: true, Limit: 200})
	var kept int
	for _, e := range milestones {
		if e.Type == TimelineUpdate {
			kept++
		}
	}
	if kept != 3 {
		t.Errorf("milestone görünümünde güncellemeler kalır: %d", kept)
	}
}

// TestRecordWritePromotesObservedItemsToManual: yalnız Jira gözleminden gelen madde, bir sohbet ya da kullanıcı kaydı yazınca kayıt maddesi (manual) olur;
// değişiklik olmayan yazım kaynağı değiştirmez, yeni madde manual oluşur.
func TestRecordWritePromotesObservedItemsToManual(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	for _, key := range []string{"O-1", "O-2"} {
		if err := s.UpsertWorkItem(ctx, &domain.WorkItem{Key: key, Title: "Jira başlığı", TitleSource: domain.WorkItemTitleObserved, Source: domain.WorkItemSourceObserved}); err != nil {
			t.Fatal(err)
		}
	}
	if _, changed, err := s.ApplyWorkItemRecord(ctx, "O-1", domain.WorkItemRecordPatch{StatusNote: sp("Durum")}, domain.UpdateSourceAgent, "s1", workNow); err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	if _, changed, err := s.ApplyWorkItemRecord(ctx, "O-2", domain.WorkItemRecordPatch{}, domain.UpdateSourceUser, "", workNow); err != nil || changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	if _, _, err := s.ApplyWorkItemRecord(ctx, "N-1", domain.WorkItemRecordPatch{Title: sp("Yeni")}, domain.UpdateSourceUser, "", workNow); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"O-1": domain.WorkItemSourceManual, "O-2": domain.WorkItemSourceObserved, "N-1": domain.WorkItemSourceManual}
	for key, source := range want {
		if got, _ := s.WorkItem(ctx, key); got.Source != source {
			t.Errorf("%s kaynağı %q, beklenen %q", key, got.Source, source)
		}
	}
}

func TestRefsCarryRelationOwnerSinceStatusTitleAndStableIDs(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	apply := func(patch domain.WorkItemRecordPatch) {
		t.Helper()
		if _, _, err := s.ApplyWorkItemRecord(ctx, "HOT-1", patch, "agent", "", workNow); err != nil {
			t.Fatal(err)
		}
	}
	apply(domain.WorkItemRecordPatch{AddRefs: []domain.WorkItemRef{
		{URL: "https://jira/AIHOT-912", Label: "AIHOT-912", Kind: "analysis", Relation: "related", Status: "in_review", Title: "AIDLC analiz kartı"},
		{URL: "/Users/x/sms.tr.yaml", Label: "sms.tr.yaml", Kind: "doc", Relation: "source"},
		{Label: "WhatsApp şablonları", Kind: "external", Relation: "blocked_by", Owner: "Meta onay ekibi", Since: "2026-12-02", Note: "Slack'ten soruldu"},
		{URL: "https://jira/HOT-2", Label: "HOT-2", Kind: "jira"},
	}})
	refs, _ := s.WorkItemRefs(ctx, "HOT-1")
	by := map[string]domain.WorkItemRef{}
	for _, r := range refs {
		by[r.Label] = r
		if r.RefID == "" || len(r.RefID) != 12 {
			t.Errorf("ref_id eksik: %+v", r)
		}
	}
	blocker := by["WhatsApp şablonları"]
	if blocker.URL != "" || blocker.Relation != "blocked_by" || blocker.Owner != "Meta onay ekibi" || blocker.Since != "2026-12-02" || blocker.Kind != "external" {
		t.Errorf("adressiz bloklayan = %+v", blocker)
	}
	if by["AIHOT-912"].Status != "in_review" || by["AIHOT-912"].Title != "AIDLC analiz kartı" || by["sms.tr.yaml"].Relation != "source" || by["HOT-2"].Relation != "related" {
		t.Errorf("ilişkiler = %+v", by)
	}
	// Bloklayan bağ maddeyi bloklu yapar ve boş "kim blokluyor"u doldurur.
	item, _ := s.WorkItem(ctx, "HOT-1")
	if !item.Blocked || item.BlockedBy != "WhatsApp şablonları" {
		t.Errorf("madde = %+v", item)
	}
	// Aynı ref_id kararlı: aynı adressiz etiket yeni satır açmaz, boş verilen alanlar korunur, verilenler güncellenir.
	apply(domain.WorkItemRecordPatch{AddRefs: []domain.WorkItemRef{{Label: "whatsapp şablonları", Kind: "external", Status: "bekliyor"}}})
	refs, _ = s.WorkItemRefs(ctx, "HOT-1")
	if len(refs) != 4 {
		t.Fatalf("yeni satır açıldı: %d", len(refs))
	}
	for _, r := range refs {
		if r.RefID == blocker.RefID && (r.Owner != "Meta onay ekibi" || r.Status != "bekliyor" || r.Relation != "blocked_by") {
			t.Errorf("güncellenen = %+v", r)
		}
	}
	// ref_id ile silinir; bloklayanı silmek blokajı kaldırmaz.
	apply(domain.WorkItemRecordPatch{RemoveRefs: []string{blocker.RefID}})
	refs, _ = s.WorkItemRefs(ctx, "HOT-1")
	if len(refs) != 3 {
		t.Fatalf("ref_id ile silinmedi: %d", len(refs))
	}
	item, _ = s.WorkItem(ctx, "HOT-1")
	if !item.Blocked {
		t.Error("bağı silmek maddeyi kendiliğinden açmamalı")
	}
	// URL ile silme eskisi gibi çalışır.
	apply(domain.WorkItemRecordPatch{RemoveRefs: []string{"https://jira/HOT-2"}})
	if refs, _ = s.WorkItemRefs(ctx, "HOT-1"); len(refs) != 2 {
		t.Errorf("url ile silinmedi: %d", len(refs))
	}
}

func TestBlockedByRefRespectsAnExplicitUnblockAndAnExistingBlockedByText(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	no, text := false, "DEV-21407"
	if _, _, err := s.ApplyWorkItemRecord(ctx, "HOT-1", domain.WorkItemRecordPatch{BlockedBy: &text, AddRefs: []domain.WorkItemRef{{Label: "DevOps", Kind: "external", Relation: "blocked_by"}}}, "agent", "", workNow); err != nil {
		t.Fatal(err)
	}
	item, _ := s.WorkItem(ctx, "HOT-1")
	if !item.Blocked || item.BlockedBy != "DEV-21407" {
		t.Errorf("var olan blocked_by metni korunmalı: %+v", item)
	}
	if _, _, err := s.ApplyWorkItemRecord(ctx, "HOT-2", domain.WorkItemRecordPatch{Blocked: &no, AddRefs: []domain.WorkItemRef{{Label: "Ekip", Kind: "external", Relation: "blocked_by"}}}, "user", "", workNow); err != nil {
		t.Fatal(err)
	}
	other, _ := s.WorkItem(ctx, "HOT-2")
	if other.Blocked {
		t.Errorf("açık blocked=false korunmalı: %+v", other)
	}
}

func TestRefValidationRejectsBadInput(t *testing.T) {
	s := agentStore(t)
	for name, ref := range map[string]domain.WorkItemRef{
		"urlsiz jira":        {Label: "x", Kind: "jira"},
		"etiketsiz external": {Kind: "external"},
		"geçersiz ilişki":    {URL: "https://a", Relation: "parent"},
		"uzun owner":         {URL: "https://a", Owner: strings.Repeat("o", 81)},
		"uzun status":        {URL: "https://a", Status: strings.Repeat("s", 61)},
		"uzun title":         {URL: "https://a", Title: strings.Repeat("t", 201)},
		"kötü since":         {URL: "https://a", Since: "dün"},
	} {
		// Boş adresli external olmayan girdi sessizce atlanır; bu yüzden adres dolu olanlar ve external için hata beklenir.
		if name == "urlsiz jira" {
			continue
		}
		if _, _, err := s.ApplyWorkItemRecord(context.Background(), "HOT-9", domain.WorkItemRecordPatch{AddRefs: []domain.WorkItemRef{ref}}, "agent", "", workNow); !errors.Is(err, domain.ErrWorkItemRef) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, ok := range []string{"2026-12-02", "2026-12-02T10:30:00Z"} {
		if _, _, err := s.ApplyWorkItemRecord(context.Background(), "HOT-9", domain.WorkItemRecordPatch{AddRefs: []domain.WorkItemRef{{URL: "https://a/" + ok, Since: ok}}}, "agent", "", workNow); err != nil {
			t.Errorf("since %s: %v", ok, err)
		}
	}
}

func TestOldRefsMigrateOnceToRelations(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err = s.db.ExecContext(ctx, `INSERT INTO work_items(key,source,updated_at) VALUES('HOT-1','manual','2026-12-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	// Eski satırlar: ilişki ve ref_id boş.
	for _, r := range [][]string{{"/Users/x/a.md", "doc"}, {"~/notes/b.md", "doc"}, {"https://git/mr/1", "mr"}, {"https://doc/x", "doc"}, {"/Users/x/c.sh", "other"}} {
		if _, err = s.db.ExecContext(ctx, `INSERT INTO work_item_refs(key,url,label,kind,added_at) VALUES('HOT-1',?,?,?,'2026-12-01T00:00:00Z')`, r[0], r[0], r[1]); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	refs, _ := s.WorkItemRefs(ctx, "HOT-1")
	got := map[string]string{}
	for _, r := range refs {
		got[r.URL] = r.Relation
		if r.RefID == "" {
			t.Errorf("ref_id doldurulmalı: %+v", r)
		}
	}
	want := map[string]string{"/Users/x/a.md": "source", "~/notes/b.md": "source", "https://git/mr/1": "related", "https://doc/x": "related", "/Users/x/c.sh": "related"}
	for url, relation := range want {
		if got[url] != relation {
			t.Errorf("%s = %q, istenen %q", url, got[url], relation)
		}
	}
	// İkinci açılış hiçbir şeye dokunmaz: elle değiştirilen ilişki korunur.
	if _, err = s.db.ExecContext(ctx, `UPDATE work_item_refs SET relation='blocks' WHERE url='https://doc/x'`); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if s, err = Open(path); err != nil {
		t.Fatal(err)
	}
	refs, _ = s.WorkItemRefs(ctx, "HOT-1")
	for _, r := range refs {
		if r.URL == "https://doc/x" && r.Relation != "blocks" {
			t.Errorf("geçiş ikinci kez çalıştı: %+v", r)
		}
	}
}

func TestApplyRecordPhaseSetsClearsAndRejectsInvalid(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	update, changed, err := s.ApplyWorkItemRecord(ctx, "HOT-8", domain.WorkItemRecordPatch{Phase: sp(" Development ")}, domain.UpdateSourceUser, "", workNow)
	if err != nil || !changed || update.Summary != "Faz güncellendi" || len(update.Changes) != 1 || update.Changes[0].After != "development" {
		t.Fatalf("update = %+v changed=%v err=%v", update, changed, err)
	}
	if got, _ := s.WorkItem(ctx, "HOT-8"); got.Phase != "development" {
		t.Fatalf("phase = %q", got.Phase)
	}
	// Aynı faz satır eklemez; geçersiz faz hata verir ve kaydı bozmaz.
	if _, changed, err = s.ApplyWorkItemRecord(ctx, "HOT-8", domain.WorkItemRecordPatch{Phase: sp("development")}, domain.UpdateSourceUser, "", workNow); err != nil || changed {
		t.Fatalf("aynı faz: changed=%v err=%v", changed, err)
	}
	if _, _, err = s.ApplyWorkItemRecord(ctx, "HOT-8", domain.WorkItemRecordPatch{Phase: sp("unknown")}, domain.UpdateSourceUser, "", workNow); !errors.Is(err, domain.ErrWorkItemPhase) {
		t.Fatalf("geçersiz faz: %v", err)
	}
	// Boş metin Jira'dan türetmeye döndürür.
	if _, changed, err = s.ApplyWorkItemRecord(ctx, "HOT-8", domain.WorkItemRecordPatch{Phase: sp("")}, domain.UpdateSourceAgent, "s1", workNow); err != nil || !changed {
		t.Fatalf("temizleme: changed=%v err=%v", changed, err)
	}
	if got, _ := s.WorkItem(ctx, "HOT-8"); got.Phase != "" {
		t.Fatalf("phase = %q", got.Phase)
	}
}

func stepTitles(steps []domain.WorkItemStep) string {
	var out []string
	for _, s := range steps {
		out = append(out, s.ID+":"+s.Title+":"+s.Status)
	}
	return strings.Join(out, "|")
}

// Adımlar: liste yazımı, başlığa göre eşleme (kimlik ve bitiş anı korunur), tek adım taşıma, tek current, doğrulama ve güncelleme satırı.
func TestApplyRecordStepsReplaceMoveAndValidate(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	at := workNow
	update, changed, err := s.ApplyWorkItemRecord(ctx, "HOT-40093", domain.WorkItemRecordPatch{SetSteps: true, Steps: []domain.WorkItemStepInput{
		{Title: "SQL Request 1", Status: "done"}, {Title: "Deployment", Status: "current", URL: "https://jenkins.example.com/job/1"}, {Title: "SQL Request 2"},
	}}, domain.UpdateSourceAgent, "s1", at)
	if err != nil || !changed || update.Summary != "Adımlar güncellendi" {
		t.Fatalf("yazım: %+v %v %v", update, changed, err)
	}
	if update.Changes[0].Field != "steps" || update.Changes[0].Before != "(adım yok)" || update.Changes[0].After != "SQL Request 1 ✓ · Deployment ● · SQL Request 2 ○" {
		t.Errorf("satır: %+v", update.Changes[0])
	}
	steps, _ := s.WorkItemSteps(ctx, "HOT-40093")
	if stepTitles(steps) != "1:SQL Request 1:done|2:Deployment:current|3:SQL Request 2:todo" || steps[0].DoneAt == nil || !steps[0].DoneAt.Equal(at) || steps[1].DoneAt != nil || steps[1].URL == "" || steps[2].Position != 3 {
		t.Fatalf("adımlar: %+v", steps)
	}
	// Aynı liste satır eklemez. Başlığa göre eşleme: kimlikler ve ilk bitiş anı korunur, yeni adım yeni kimlik alır.
	if _, changed, err = s.ApplyWorkItemRecord(ctx, "HOT-40093", domain.WorkItemRecordPatch{SetSteps: true, Steps: []domain.WorkItemStepInput{
		{Title: "SQL Request 1", Status: "done"}, {Title: "Deployment", Status: "current", URL: "https://jenkins.example.com/job/1"}, {Title: "SQL Request 2"},
	}}, domain.UpdateSourceAgent, "s1", at.Add(time.Hour)); err != nil || changed {
		t.Fatalf("aynı liste: %v %v", changed, err)
	}
	// Tek adımı taşı: Deployment bitti, SQL Request 2 current (önceki current todo'ya dönmez çünkü artık done).
	if _, _, err = s.ApplyWorkItemRecord(ctx, "HOT-40093", domain.WorkItemRecordPatch{Step: &domain.WorkItemStepMove{Title: "deployment", Status: "done"}}, domain.UpdateSourceUser, "", at.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.ApplyWorkItemRecord(ctx, "HOT-40093", domain.WorkItemRecordPatch{Step: &domain.WorkItemStepMove{ID: "3", Status: "current"}}, domain.UpdateSourceUser, "", at.Add(3*time.Hour)); err != nil {
		t.Fatal(err)
	}
	steps, _ = s.WorkItemSteps(ctx, "HOT-40093")
	if stepTitles(steps) != "1:SQL Request 1:done|2:Deployment:done|3:SQL Request 2:current" || !steps[0].DoneAt.Equal(at) || !steps[1].DoneAt.Equal(at.Add(2*time.Hour)) {
		t.Fatalf("taşıma: %+v", steps)
	}
	// Başka adım current olunca önceki current todo'ya döner (tek current).
	if _, _, err = s.ApplyWorkItemRecord(ctx, "HOT-40093", domain.WorkItemRecordPatch{Step: &domain.WorkItemStepMove{ID: "1", Status: "current"}}, domain.UpdateSourceUser, "", at.Add(4*time.Hour)); err != nil {
		t.Fatal(err)
	}
	steps, _ = s.WorkItemSteps(ctx, "HOT-40093")
	if stepTitles(steps) != "1:SQL Request 1:current|2:Deployment:done|3:SQL Request 2:todo" || steps[0].DoneAt != nil {
		t.Fatalf("tek current ve done'dan çıkış: %+v", steps)
	}
	// Liste yazımı sırayı ve yeni adımı uygular; boş liste planı siler.
	if _, _, err = s.ApplyWorkItemRecord(ctx, "HOT-40093", domain.WorkItemRecordPatch{SetSteps: true, Steps: []domain.WorkItemStepInput{{Title: "Deployment", Status: "done"}, {Title: "Doğrulama"}}}, domain.UpdateSourceAgent, "s1", at.Add(5*time.Hour)); err != nil {
		t.Fatal(err)
	}
	steps, _ = s.WorkItemSteps(ctx, "HOT-40093")
	if stepTitles(steps) != "2:Deployment:done|4:Doğrulama:todo" || steps[0].Position != 1 || steps[1].Position != 2 {
		t.Fatalf("yeniden yazım: %+v", steps)
	}
	if _, _, err = s.ApplyWorkItemRecord(ctx, "HOT-40093", domain.WorkItemRecordPatch{SetSteps: true}, domain.UpdateSourceAgent, "s1", at.Add(6*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if steps, _ = s.WorkItemSteps(ctx, "HOT-40093"); len(steps) != 0 {
		t.Fatalf("boş liste planı siler: %+v", steps)
	}
	// Doğrulama: geçersiz durum, boş başlık, bulunamayan adım, adım sayısı.
	var tooMany []domain.WorkItemStepInput
	for i := 0; i < 21; i++ {
		tooMany = append(tooMany, domain.WorkItemStepInput{Title: fmt.Sprintf("A%d", i)})
	}
	for name, patch := range map[string]domain.WorkItemRecordPatch{
		"durum":    {SetSteps: true, Steps: []domain.WorkItemStepInput{{Title: "A", Status: "bitti"}}},
		"başlık":   {SetSteps: true, Steps: []domain.WorkItemStepInput{{Title: " "}}},
		"yok":      {Step: &domain.WorkItemStepMove{Title: "Olmayan", Status: "done"}},
		"çok":      {SetSteps: true, Steps: tooMany},
		"durumsuz": {Step: &domain.WorkItemStepMove{Title: "A"}},
	} {
		if _, _, err = s.ApplyWorkItemRecord(ctx, "HOT-40093", patch, domain.UpdateSourceAgent, "s1", at); !errors.Is(err, domain.ErrWorkItemStep) {
			t.Errorf("%s: %v", name, err)
		}
	}
	all, err := s.WorkItemStepsAll(ctx)
	if err != nil || len(all["HOT-40093"]) != 0 {
		t.Errorf("tümü: %+v %v", all, err)
	}
}

// Link ağacı: üst link ham değerle (etiket, Jira anahtarı, adres, ref_id) çözülür, aynı yazımda eklenen üst de bulunur, "none" bağı kaldırır, silinen linkin altındakiler
// doğrudan maddeye bağlanır; bilinmeyen üst, döngü ve dördüncü düzey reddedilir ve hiçbir şey yazılmaz.
func TestApplyRecordRefParentsResolveNestDetachAndValidate(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	at := workNow
	ref := func(label, kind, parent string) domain.WorkItemRef {
		return domain.WorkItemRef{URL: "https://jira.example.com/browse/" + label, Label: label, Kind: kind, ParentRaw: parent}
	}
	// Çocuk, ebeveyninden önce listelenebilir: çözüm tüm yazımdan sonra yapılır.
	if _, _, err := s.ApplyWorkItemRecord(ctx, "HOT-40093", domain.WorkItemRecordPatch{AddRefs: []domain.WorkItemRef{ref("HOT-36500", "jira", "HOT-41748"), ref("HOT-41748", "jira", "")}}, domain.UpdateSourceAgent, "s1", at); err != nil {
		t.Fatal(err)
	}
	refs, _ := s.WorkItemRefs(ctx, "HOT-40093")
	byLabel := map[string]domain.WorkItemRef{}
	for _, r := range refs {
		byLabel[r.Label] = r
	}
	if byLabel["HOT-36500"].Parent != byLabel["HOT-41748"].RefID || byLabel["HOT-41748"].Parent != "" {
		t.Fatalf("üst bağ: %+v", refs)
	}
	// İkinci ve üçüncü düzey; dördüncü düzey reddedilir.
	if _, _, err := s.ApplyWorkItemRecord(ctx, "HOT-40093", domain.WorkItemRecordPatch{AddRefs: []domain.WorkItemRef{ref("HOT-1", "jira", "HOT-36500")}}, domain.UpdateSourceAgent, "s1", at); err != nil {
		t.Fatalf("üçüncü düzey: %v", err)
	}
	if _, _, err := s.ApplyWorkItemRecord(ctx, "HOT-40093", domain.WorkItemRecordPatch{AddRefs: []domain.WorkItemRef{ref("HOT-2", "jira", "HOT-1")}}, domain.UpdateSourceAgent, "s1", at); !errors.Is(err, domain.ErrWorkItemRef) {
		t.Fatalf("dördüncü düzey: %v", err)
	}
	// Reddedilen yazım hiçbir şey bırakmaz (işlem geri alınır).
	if after, _ := s.WorkItemRefs(ctx, "HOT-40093"); len(after) != 3 {
		t.Fatalf("geri alınmalı: %d link", len(after))
	}
	// Döngü ve bilinmeyen üst.
	if _, _, err := s.ApplyWorkItemRecord(ctx, "HOT-40093", domain.WorkItemRecordPatch{AddRefs: []domain.WorkItemRef{ref("HOT-41748", "jira", "HOT-1")}}, domain.UpdateSourceAgent, "s1", at); !errors.Is(err, domain.ErrWorkItemRef) {
		t.Fatalf("döngü: %v", err)
	}
	if _, _, err := s.ApplyWorkItemRecord(ctx, "HOT-40093", domain.WorkItemRecordPatch{AddRefs: []domain.WorkItemRef{ref("HOT-3", "jira", "HOT-999")}}, domain.UpdateSourceAgent, "s1", at); !errors.Is(err, domain.ErrWorkItemRef) {
		t.Fatalf("bilinmeyen üst: %v", err)
	}
	// Yalnız üst değişince "refs" satırı düşer; "none" bağı kaldırır.
	update, changed, err := s.ApplyWorkItemRecord(ctx, "HOT-40093", domain.WorkItemRecordPatch{AddRefs: []domain.WorkItemRef{ref("HOT-1", "jira", "none")}}, domain.UpdateSourceAgent, "s1", at)
	if err != nil || !changed || update.Changes[0].Field != "refs" || !strings.Contains(update.Changes[0].After, "iç içe") {
		t.Fatalf("kaldırma: %+v %v %v", update, changed, err)
	}
	// Aynı üstü tekrar yazmak satır eklemez; üst linki silmek çocuğu doğrudan maddeye bağlar.
	if _, changed, err = s.ApplyWorkItemRecord(ctx, "HOT-40093", domain.WorkItemRecordPatch{AddRefs: []domain.WorkItemRef{ref("HOT-36500", "jira", "HOT-41748")}}, domain.UpdateSourceAgent, "s1", at); err != nil || changed {
		t.Fatalf("aynı üst: %v %v", changed, err)
	}
	if _, _, err = s.ApplyWorkItemRecord(ctx, "HOT-40093", domain.WorkItemRecordPatch{RemoveRefs: []string{byLabel["HOT-41748"].RefID}}, domain.UpdateSourceAgent, "s1", at); err != nil {
		t.Fatal(err)
	}
	refs, _ = s.WorkItemRefs(ctx, "HOT-40093")
	for _, r := range refs {
		if r.Parent != "" {
			t.Errorf("silinen üstün altındakiler doğrudan maddeye bağlanmalı: %+v", r)
		}
	}
}

// Açık canlıya çıkış (live_at) ayrı bir sütundur: Jira Done'dan (done_at) bağımsız yazılır, güncelleme satırı "Canlıya çıkış" der, boş metin kaldırır, geçersiz tarih reddedilir.
func TestApplyRecordLiveAtIsSeparateFromDoneAt(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	at := workNow
	update, changed, err := s.ApplyWorkItemRecord(ctx, "HOT-60", domain.WorkItemRecordPatch{LiveAt: sp("2026-12-08")}, domain.UpdateSourceUser, "", at)
	if err != nil || !changed || update.Summary != "Canlıya çıkış güncellendi" || update.Changes[0].Field != "live_at" || update.Changes[0].Before != "" || update.Changes[0].After != "2026-12-08" {
		t.Fatalf("yazım: %+v %v %v", update, changed, err)
	}
	item, _ := s.WorkItem(ctx, "HOT-60")
	if item.LiveAtExplicit == "" || item.DoneAtExplicit != "" || item.StartedAtExplicit != "" {
		t.Fatalf("yalnız live_at yazılmalı: %+v", item)
	}
	// Aynı değer satır eklemez; Jira Done ayrı satırdır ve live_at'i değiştirmez.
	if _, changed, err = s.ApplyWorkItemRecord(ctx, "HOT-60", domain.WorkItemRecordPatch{LiveAt: sp("2026-12-08")}, domain.UpdateSourceUser, "", at); err != nil || changed {
		t.Fatalf("aynı değer: %v %v", changed, err)
	}
	update, _, err = s.ApplyWorkItemRecord(ctx, "HOT-60", domain.WorkItemRecordPatch{DoneAt: sp("2026-12-09")}, domain.UpdateSourceAgent, "s1", at)
	if err != nil || update.Summary != "Jira Done güncellendi" {
		t.Fatalf("done_at: %+v %v", update, err)
	}
	both, _ := s.WorkItem(ctx, "HOT-60")
	if both.LiveAtExplicit != item.LiveAtExplicit || both.DoneAtExplicit == "" {
		t.Fatalf("ikisi ayrı kalmalı: %+v", both)
	}
	// Boş metin yalnız live_at'i kaldırır; geçersiz tarih ErrWorkItemDate.
	if _, _, err = s.ApplyWorkItemRecord(ctx, "HOT-60", domain.WorkItemRecordPatch{LiveAt: sp("")}, domain.UpdateSourceUser, "", at); err != nil {
		t.Fatal(err)
	}
	cleared, _ := s.WorkItem(ctx, "HOT-60")
	if cleared.LiveAtExplicit != "" || cleared.DoneAtExplicit == "" {
		t.Fatalf("temizleme: %+v", cleared)
	}
	if _, _, err = s.ApplyWorkItemRecord(ctx, "HOT-60", domain.WorkItemRecordPatch{LiveAt: sp("dün")}, domain.UpdateSourceUser, "", at); !errors.Is(err, domain.ErrWorkItemDate) {
		t.Errorf("geçersiz tarih: %v", err)
	}
}

// Sütun eklemelidir: eski bir veritabanı (live_at sütunu yok) açılınca sütun eklenir, mevcut satırlar bozulmaz ve done_at'ten live_at türetilmez (boş kalır).
func TestLiveAtColumnIsAdditiveAndNotBackfilled(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "old.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err = s.UpsertWorkItem(ctx, &domain.WorkItem{Key: "HOT-61", Status: "Done", Source: domain.WorkItemSourceManual}); err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.ApplyWorkItemRecord(ctx, "HOT-61", domain.WorkItemRecordPatch{DoneAt: sp("2026-12-03")}, domain.UpdateSourceUser, "", workNow); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`ALTER TABLE work_items DROP COLUMN live_at`); err != nil {
		t.Skipf("sqlite bu sürümde DROP COLUMN desteklemiyor: %v", err)
	}
	s.Close()
	reopened, err := Open(path)
	if err != nil {
		t.Fatalf("eski veritabanı açılmalı: %v", err)
	}
	defer reopened.Close()
	item, err := reopened.WorkItem(ctx, "HOT-61")
	if err != nil || item.DoneAtExplicit == "" || item.LiveAtExplicit != "" {
		t.Fatalf("done_at korunmalı, live_at boş kalmalı: %+v %v", item, err)
	}
}

// Bağımlılıklar ("A, B'den sonra"), tür/renk/simge ve adımın linki: çözüm, tek yazımda zincir, boş dizi temizler, döngü ve bilinmeyen hedef reddedilir ve geri alınır,
// link silinince kenarları ve adımın bağı düşer, boş stil değeri korur ve "none" kaldırır.
func TestApplyRecordRefDependenciesStylesAndStepRefs(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	at := workNow
	ref := func(label, kind, typ string, deps *[]string) domain.WorkItemRef {
		r := domain.WorkItemRef{URL: "https://jira.example.com/browse/" + label, Label: label, Kind: kind, Type: typ}
		if kind == "external" {
			r.URL = ""
		}
		if deps != nil {
			r.SetDependsOn, r.DependsOnRaw = true, *deps
		}
		return r
	}
	list := func(items ...string) *[]string { return &items }
	// Zincir tek yazımda: 1 -> deployment -> 2; bağımlılık ardından gelen linkte yazılabilir (çözüm tüm yazımdan sonra yapılır).
	if _, _, err := s.ApplyWorkItemRecord(ctx, "HOT-40093", domain.WorkItemRecordPatch{AddRefs: []domain.WorkItemRef{
		ref("DEV-22078", "jira", "SQL Request", list("Deployment")), ref("Deployment", "external", "Deployment", list("DEV-22072")), ref("DEV-22072", "jira", "SQL Request", nil),
	}}, domain.UpdateSourceAgent, "s1", at); err != nil {
		t.Fatal(err)
	}
	byLabel := func() map[string]domain.WorkItemRef {
		refs, _ := s.WorkItemRefs(ctx, "HOT-40093")
		out := map[string]domain.WorkItemRef{}
		for _, r := range refs {
			out[r.Label] = r
		}
		return out
	}
	refs := byLabel()
	if len(refs["DEV-22078"].DependsOn) != 1 || refs["DEV-22078"].DependsOn[0] != refs["Deployment"].RefID || len(refs["Deployment"].DependsOn) != 1 || refs["Deployment"].DependsOn[0] != refs["DEV-22072"].RefID || len(refs["DEV-22072"].DependsOn) != 0 {
		t.Fatalf("zincir: %+v", refs)
	}
	if refs["Deployment"].Type != "Deployment" || refs["DEV-22072"].Type != "SQL Request" {
		t.Fatalf("tür: %+v", refs)
	}
	// Döngü, kendine bağımlılık ve bilinmeyen hedef reddedilir; hiçbir şey yazılmaz.
	for name, add := range map[string]domain.WorkItemRef{
		"döngü": ref("DEV-22072", "jira", "", list("DEV-22078")), "kendisi": ref("Deployment", "external", "", list("Deployment")), "bilinmeyen": ref("DEV-22072", "jira", "", list("HOT-999")),
	} {
		if _, _, err := s.ApplyWorkItemRecord(ctx, "HOT-40093", domain.WorkItemRecordPatch{AddRefs: []domain.WorkItemRef{add}}, domain.UpdateSourceAgent, "s1", at); !errors.Is(err, domain.ErrWorkItemRef) || !strings.Contains(err.Error(), "bağımlılık") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if after := byLabel(); len(after["DEV-22072"].DependsOn) != 0 || len(after["DEV-22078"].DependsOn) != 1 {
		t.Fatalf("reddedilen yazım geri alınmalı: %+v", after)
	}
	// Yalnız bağımlılık değişince "refs" satırı bunu söyler; aynı liste satır eklemez; boş dizi temizler.
	update, changed, err := s.ApplyWorkItemRecord(ctx, "HOT-40093", domain.WorkItemRecordPatch{AddRefs: []domain.WorkItemRef{ref("DEV-22078", "jira", "SQL Request", list())}}, domain.UpdateSourceAgent, "s1", at)
	if err != nil || !changed || !strings.Contains(update.Changes[0].After, "bağımlılıklar değişti") {
		t.Fatalf("temizleme: %+v %v %v", update, changed, err)
	}
	if _, changed, err = s.ApplyWorkItemRecord(ctx, "HOT-40093", domain.WorkItemRecordPatch{AddRefs: []domain.WorkItemRef{ref("DEV-22078", "jira", "SQL Request", list())}}, domain.UpdateSourceAgent, "s1", at); err != nil || changed {
		t.Fatalf("aynı liste: %v %v", changed, err)
	}
	// Stil: boş değer korur, renk ve simge verilir, none kaldırır.
	styled := ref("DEV-22078", "jira", "", nil)
	styled.Color, styled.Icon = "amber", "db"
	if _, _, err = s.ApplyWorkItemRecord(ctx, "HOT-40093", domain.WorkItemRecordPatch{AddRefs: []domain.WorkItemRef{styled}}, domain.UpdateSourceAgent, "s1", at); err != nil {
		t.Fatal(err)
	}
	if got := byLabel()["DEV-22078"]; got.Type != "SQL Request" || got.Color != "amber" || got.Icon != "db" {
		t.Fatalf("stil: %+v", got)
	}
	cleared := ref("DEV-22078", "jira", "none", nil)
	cleared.Color = "none"
	if _, _, err = s.ApplyWorkItemRecord(ctx, "HOT-40093", domain.WorkItemRecordPatch{AddRefs: []domain.WorkItemRef{cleared}}, domain.UpdateSourceAgent, "s1", at); err != nil {
		t.Fatal(err)
	}
	if got := byLabel()["DEV-22078"]; got.Type != "" || got.Color != "" || got.Icon != "db" {
		t.Fatalf("none kaldırır, boş korur: %+v", got)
	}
	bad := ref("DEV-22078", "jira", "", nil)
	bad.Color = "#ff0000"
	if _, _, err = s.ApplyWorkItemRecord(ctx, "HOT-40093", domain.WorkItemRecordPatch{AddRefs: []domain.WorkItemRef{bad}}, domain.UpdateSourceAgent, "s1", at); !errors.Is(err, domain.ErrWorkItemRef) {
		t.Errorf("hex renk: %v", err)
	}
	// Zinciri yeniden kur; adımları linklere bağla (etiket ve Jira anahtarı ile).
	if _, _, err = s.ApplyWorkItemRecord(ctx, "HOT-40093", domain.WorkItemRecordPatch{AddRefs: []domain.WorkItemRef{ref("DEV-22078", "jira", "", list("Deployment"))}}, domain.UpdateSourceAgent, "s1", at); err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.ApplyWorkItemRecord(ctx, "HOT-40093", domain.WorkItemRecordPatch{SetSteps: true, Steps: []domain.WorkItemStepInput{
		{Title: "SQL Request 1", Status: "done", Ref: "DEV-22072"}, {Title: "Deployment", Status: "current", Ref: "deployment"}, {Title: "SQL Request 2", Ref: "DEV-22078"}, {Title: "Not", Ref: "none"},
	}}, domain.UpdateSourceAgent, "s1", at); err != nil {
		t.Fatal(err)
	}
	refs = byLabel()
	steps, _ := s.WorkItemSteps(ctx, "HOT-40093")
	if steps[0].Ref != refs["DEV-22072"].RefID || steps[1].Ref != refs["Deployment"].RefID || steps[2].Ref != refs["DEV-22078"].RefID || steps[3].Ref != "" {
		t.Fatalf("adım linkleri: %+v", steps)
	}
	// Başlığa göre eşlenen adım, ref verilmezse bağını korur; bilinmeyen ref reddedilir.
	if _, _, err = s.ApplyWorkItemRecord(ctx, "HOT-40093", domain.WorkItemRecordPatch{SetSteps: true, Steps: []domain.WorkItemStepInput{{Title: "SQL Request 1", Status: "done"}}}, domain.UpdateSourceAgent, "s1", at); err != nil {
		t.Fatal(err)
	}
	if steps, _ = s.WorkItemSteps(ctx, "HOT-40093"); len(steps) != 1 || steps[0].Ref != refs["DEV-22072"].RefID {
		t.Fatalf("bağ korunmalı: %+v", steps)
	}
	if _, _, err = s.ApplyWorkItemRecord(ctx, "HOT-40093", domain.WorkItemRecordPatch{SetSteps: true, Steps: []domain.WorkItemStepInput{{Title: "X", Ref: "HOT-999"}}}, domain.UpdateSourceAgent, "s1", at); !errors.Is(err, domain.ErrWorkItemStep) {
		t.Errorf("bilinmeyen adım ref: %v", err)
	}
	// Link silinince iki yöndeki kenarları ve adımın bağı düşer.
	if _, _, err = s.ApplyWorkItemRecord(ctx, "HOT-40093", domain.WorkItemRecordPatch{RemoveRefs: []string{refs["DEV-22072"].RefID}}, domain.UpdateSourceAgent, "s1", at); err != nil {
		t.Fatal(err)
	}
	after := byLabel()
	if _, ok := after["DEV-22072"]; ok || len(after["Deployment"].DependsOn) != 0 || len(after["DEV-22078"].DependsOn) != 1 {
		t.Fatalf("silinen linkin kenarları düşmeli: %+v", after)
	}
	if steps, _ = s.WorkItemSteps(ctx, "HOT-40093"); steps[0].Ref != "" {
		t.Errorf("silinen linke bağlı adım bağsız kalmalı: %+v", steps)
	}
	var orphan int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM work_item_ref_deps WHERE key='HOT-40093' AND (ref_id=? OR depends_on_ref_id=?)`, refs["DEV-22072"].RefID, refs["DEV-22072"].RefID).Scan(&orphan)
	if orphan != 0 {
		t.Errorf("kenar tablosunda artık satır: %d", orphan)
	}
}

// Adresle upsert: verilmeyen alan mevcut değeri korur (kind, label, note, owner, since, status, title, relation, parent, type, color, icon, bağımlılıklar); yalnız açık temizleme siler.
func TestApplyRecordUpsertByURLKeepsEveryOmittedField(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	const key = "HOT-40093"
	url := "https://jira.example.com/browse/DEV-22072"
	seed := []domain.WorkItemRef{
		{URL: "https://jira.example.com/browse/HOT-1", Label: "HOT-1", Kind: "jira"},
		{URL: "https://jira.example.com/browse/DEV-1", Label: "DEV-1", Kind: "jira"},
		{URL: url, Label: "DEV-22072", Kind: "jira", Note: "SQL Request Adım 1", Relation: "blocked_by", Owner: "DevOps", Since: "2026-12-02", Status: "Open", Title: "Prod SQL", Type: "SQL", Color: "amber", Icon: "db", ParentRaw: "HOT-1", SetDependsOn: true, DependsOnRaw: []string{"DEV-1"}},
	}
	if _, _, err := s.ApplyWorkItemRecord(ctx, key, domain.WorkItemRecordPatch{AddRefs: seed}, domain.UpdateSourceAgent, "s1", workNow); err != nil {
		t.Fatal(err)
	}
	find := func() domain.WorkItemRef {
		refs, _ := s.WorkItemRefs(ctx, key)
		for _, r := range refs {
			if r.URL == url {
				return r
			}
		}
		t.Fatal("link yok")
		return domain.WorkItemRef{}
	}
	before := find()
	// Yalnız adres + tür + durum: başka hiçbir alan değişmez.
	if _, _, err := s.ApplyWorkItemRecord(ctx, key, domain.WorkItemRecordPatch{AddRefs: []domain.WorkItemRef{{URL: url, Type: "SQL Request", Status: "Done"}}}, domain.UpdateSourceAgent, "s1", workNow); err != nil {
		t.Fatal(err)
	}
	got := find()
	want := before
	want.Type, want.Status = "SQL Request", "Done"
	if got.Kind != want.Kind || got.Label != want.Label || got.Note != want.Note || got.Relation != want.Relation || got.Owner != want.Owner || got.Since != want.Since || got.Title != want.Title ||
		got.Type != want.Type || got.Status != want.Status || got.Color != want.Color || got.Icon != want.Icon || got.Parent != want.Parent || len(got.DependsOn) != 1 || got.DependsOn[0] != before.DependsOn[0] {
		t.Fatalf("alanlar korunmadı:\nönce %+v\nsonra %+v", before, got)
	}
	// Açık kind değişir; verilmeyen kind kalır.
	if _, _, err := s.ApplyWorkItemRecord(ctx, key, domain.WorkItemRecordPatch{AddRefs: []domain.WorkItemRef{{URL: url, Kind: "doc"}}}, domain.UpdateSourceAgent, "s1", workNow); err != nil {
		t.Fatal(err)
	}
	if got = find(); got.Kind != "doc" || got.Label != "DEV-22072" || got.Note != "SQL Request Adım 1" {
		t.Fatalf("açık kind: %+v", got)
	}
	// Açık temizleme: clear_fields seçili alanları boşaltır, diğerleri kalır; parent "none" ve boş depends_on önceki gibi çalışır.
	if _, _, err := s.ApplyWorkItemRecord(ctx, key, domain.WorkItemRecordPatch{AddRefs: []domain.WorkItemRef{{URL: url, ClearFields: []string{"note", "owner", "status"}, ParentRaw: "none", SetDependsOn: true, DependsOnRaw: []string{}}}}, domain.UpdateSourceAgent, "s1", workNow); err != nil {
		t.Fatal(err)
	}
	got = find()
	if got.Note != "" || got.Owner != "" || got.Status != "" || got.Parent != "" || len(got.DependsOn) != 0 || got.Title != "Prod SQL" || got.Since != "2026-12-02" || got.Type != "SQL Request" || got.Label != "DEV-22072" {
		t.Fatalf("temizleme: %+v", got)
	}
	// Temizlenemeyen alan adı ve aynı girdide hem değer hem temizleme reddedilir.
	for name, add := range map[string]domain.WorkItemRef{
		"label":   {URL: url, ClearFields: []string{"label"}},
		"çakışma": {URL: url, Note: "yeni", ClearFields: []string{"note"}},
	} {
		if _, _, err := s.ApplyWorkItemRecord(ctx, key, domain.WorkItemRecordPatch{AddRefs: []domain.WorkItemRef{add}}, domain.UpdateSourceAgent, "s1", workNow); !errors.Is(err, domain.ErrWorkItemRef) {
			t.Errorf("%s reddedilmeli: %v", name, err)
		}
	}
}

// depends_on, parent ve adım ref'i yazımdan sonraki duruma göre çözülür: aynı çağrıda eklenen linkin etiketi (büyük küçük harf önemsiz) ve adresindeki Jira anahtarı (kind ne olursa olsun) bulunur.
func TestApplyRecordResolvesAgainstTheStateAfterTheBatch(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	const key = "HOT-40093"
	if _, _, err := s.ApplyWorkItemRecord(ctx, key, domain.WorkItemRecordPatch{
		AddRefs: []domain.WorkItemRef{
			// Etiketsiz ve türsüz: yalnız adres (eski hata: kind other + boş etiket anahtarı bulunmaz yapıyordu).
			{URL: "https://jira.example.com/browse/DEV-22072", Type: "SQL Request"},
			{Label: "Deployment", Kind: "external", Type: "Deployment", SetDependsOn: true, DependsOnRaw: []string{"DEV-22072"}},
			{URL: "https://jira.example.com/browse/DEV-22078", Type: "SQL Request", SetDependsOn: true, DependsOnRaw: []string{"deployment"}},
			{URL: "https://git.example.com/hotel/-/merge_requests/7", Label: "hotel !7", ParentRaw: "DEV-22072"},
		},
		SetSteps: true,
		Steps:    []domain.WorkItemStepInput{{Title: "SQL Request 1", Ref: "DEV-22072"}, {Title: "Deployment", Ref: "DEPLOYMENT"}, {Title: "SQL Request 2", Ref: "https://jira.example.com/browse/DEV-22078"}},
	}, domain.UpdateSourceAgent, "s1", workNow); err != nil {
		t.Fatal(err)
	}
	refs, _ := s.WorkItemRefs(ctx, key)
	id := map[string]string{}
	for _, r := range refs {
		switch {
		case strings.HasSuffix(r.URL, "DEV-22072"):
			id["1"] = r.RefID
		case r.Label == "Deployment":
			id["d"] = r.RefID
		case strings.HasSuffix(r.URL, "DEV-22078"):
			id["2"] = r.RefID
		case r.Label == "hotel !7":
			id["mr"] = r.RefID
		}
	}
	for _, r := range refs {
		switch r.RefID {
		case id["d"]:
			if len(r.DependsOn) != 1 || r.DependsOn[0] != id["1"] {
				t.Errorf("Deployment anahtarla bağlanmadı: %+v", r)
			}
		case id["2"]:
			if len(r.DependsOn) != 1 || r.DependsOn[0] != id["d"] {
				t.Errorf("DEV-22078 etiketle bağlanmadı: %+v", r)
			}
		case id["mr"]:
			if r.Parent != id["1"] {
				t.Errorf("parent anahtarla çözülmedi: %+v", r)
			}
		}
	}
	steps, _ := s.WorkItemSteps(ctx, key)
	if len(steps) != 3 || steps[0].Ref != id["1"] || steps[1].Ref != id["d"] || steps[2].Ref != id["2"] {
		t.Fatalf("adım linkleri: %+v", steps)
	}
	// Çözüm sırası: etiket adresten önce gelir; belirsiz değer ref_id ister.
	if _, _, err := s.ApplyWorkItemRecord(ctx, key, domain.WorkItemRecordPatch{AddRefs: []domain.WorkItemRef{
		{URL: "https://jira.example.com/browse/DEV-22072", SetDependsOn: true, DependsOnRaw: []string{"HOT-999"}},
	}}, domain.UpdateSourceAgent, "s1", workNow); !errors.Is(err, domain.ErrWorkItemRef) {
		t.Fatalf("bilinmeyen anahtar reddedilmeli: %v", err)
	}
}
