package store

import (
	"context"
	"errors"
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
