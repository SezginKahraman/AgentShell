package store

import (
	"context"
	"errors"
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
	if got, _ = s.WorkItem(ctx, "HOT-2"); got.Title != "Benim" || got.TitleSource != domain.WorkItemTitleManual || got.Source != domain.WorkItemSourceObserved {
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

func TestImportSourceFillsOnlyEmpty(t *testing.T) {
	s := agentStore(t)
	ctx := context.Background()
	if _, _, err := s.ApplyWorkItemRecord(ctx, "HOT-1", domain.WorkItemRecordPatch{StatusNote: sp("Benim durumum"), AddRefs: []domain.WorkItemRef{{URL: "https://a", Label: "Benim", Note: "benim notum", Kind: "doc"}}}, "user", "", workNow); err != nil {
		t.Fatal(err)
	}
	update, changed, err := s.ApplyWorkItemRecord(ctx, "HOT-1", domain.WorkItemRecordPatch{
		Title: sp("Notlardan başlık"), StatusNote: sp("Notlardaki durum"), NextStep: sp("Notlardan sıradaki"), Details: sp("Ayrıntı"),
		AddRefs:    []domain.WorkItemRef{{URL: "https://a", Label: "Notlar", Note: "ezmesin", Kind: "mr"}, {URL: "https://yeni", Label: "Yeni"}},
		RemoveRefs: []string{"https://a"},
	}, domain.UpdateSourceImport, "", workNow.Add(time.Hour))
	if err != nil || !changed || update.Source != "import" {
		t.Fatalf("update = %+v changed=%v err=%v", update, changed, err)
	}
	got, _ := s.WorkItem(ctx, "HOT-1")
	if got.StatusNote != "Benim durumum" || got.NextStep != "Notlardan sıradaki" || got.Title != "Notlardan başlık" || got.TitleSource != domain.WorkItemTitleNote || got.Details != "Ayrıntı" {
		t.Fatalf("item = %+v", got)
	}
	refs, _ := s.WorkItemRefs(ctx, "HOT-1")
	if len(refs) != 2 {
		t.Fatalf("refs = %+v", refs)
	}
	for _, r := range refs {
		if r.URL == "https://a" && (r.Label != "Benim" || r.Note != "benim notum" || r.Kind != "doc") {
			t.Errorf("var olan link ezildi: %+v", r)
		}
	}
	for _, c := range update.Changes {
		if c.Field == "status_note" {
			t.Errorf("dolu alan değişmemeli: %+v", c)
		}
	}
	// Tekrar içe aktarma değişiklik üretmez; yeni madde imported olarak oluşur.
	if _, changed, _ = s.ApplyWorkItemRecord(ctx, "HOT-1", domain.WorkItemRecordPatch{NextStep: sp("Başka"), StatusNote: sp("x")}, domain.UpdateSourceImport, "", workNow); changed {
		t.Error("dolu alanlar içe aktarmada değişmez")
	}
	if _, _, err = s.ApplyWorkItemRecord(ctx, "HOT-5", domain.WorkItemRecordPatch{Title: sp("T")}, domain.UpdateSourceImport, "", workNow); err != nil {
		t.Fatal(err)
	}
	if item, _ := s.WorkItem(ctx, "HOT-5"); item.Source != domain.WorkItemSourceImported {
		t.Fatalf("source = %q", item.Source)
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
	if got.Blocked || got.BlockedReason != "" || got.BlockedBy != "DEV-21407" {
		t.Fatalf("item = %+v", got)
	}
	// blocked_by temizlenirken blocked kendiliğinden kapanmaz; açık blocked verilirse o geçerlidir.
	if _, _, err = s.ApplyWorkItemRecord(ctx, "HOT-1", domain.WorkItemRecordPatch{BlockedBy: sp("")}, "agent", "", workNow); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.WorkItem(ctx, "HOT-1"); got.BlockedBy != "" || got.Blocked {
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
