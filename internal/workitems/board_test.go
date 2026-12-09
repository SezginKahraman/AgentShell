package workitems

import (
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

var boardNow = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

func TestBoardMembership(t *testing.T) {
	days := func(n int) time.Time { return boardNow.Add(-time.Duration(n) * 24 * time.Hour) }
	items := []domain.WorkItem{
		{Key: "NOTE-1", Title: "Notlu", Source: domain.WorkItemSourceManual, Status: "Development", StatusChangedAt: days(2)},
		{Key: "LINK-1", Title: "Bağlı", Status: "Testing", StatusCategory: "in_progress"},
		{Key: "BOTH-1", Title: "İkisi de", Source: domain.WorkItemSourceManual, Status: "Code Review"},
		{Key: "HID-1", Title: "Gizli", Source: domain.WorkItemSourceManual, Hidden: true},
		{Key: "HIDLINK-1", Title: "Gizli bağlı", Hidden: true},
		{Key: "ORPHAN-1", Title: "Ne notta ne bağlı", Status: "Development"},
		{Key: "DONE-29", Title: "29 gün önce bitti", Source: domain.WorkItemSourceManual, Status: "Done", StatusChangedAt: days(29)},
		{Key: "DONE-31", Title: "31 gün önce bitti", Source: domain.WorkItemSourceManual, Status: "Done", StatusChangedAt: days(31)},
		{Key: "CLOSED-LINK", Title: "Bağlı ve kapandı", Status: "Closed", StatusChangedAt: days(1)},
		{Key: "DONE-NODATE", Title: "Tarihi bilinmeyen", Source: domain.WorkItemSourceManual, Status: "Done", UpdatedAt: days(40)},
		{Key: "BLOCKED-1", Title: "Bloklu", Source: domain.WorkItemSourceManual, Status: "Development", Blocked: true, BlockedReason: "SQL Request açılmadı"},
	}
	active := map[string]bool{"LINK-1": true, "BOTH-1": true, "HIDLINK-1": true, "CLOSED-LINK": true, "GONE-1": true}
	board := Board(boardNow, items, active)

	byKey := map[string]BoardEntry{}
	for _, e := range board {
		byKey[e.Item.Key] = e
	}
	for _, key := range []string{"NOTE-1", "LINK-1", "BOTH-1", "DONE-29", "CLOSED-LINK", "BLOCKED-1"} {
		if _, ok := byKey[key]; !ok {
			t.Errorf("%s tahtada olmalı: %v", key, keysOf(board))
		}
	}
	for _, key := range []string{"HID-1", "HIDLINK-1", "ORPHAN-1", "DONE-31", "DONE-NODATE", "GONE-1"} {
		if _, ok := byKey[key]; ok {
			t.Errorf("%s tahtada olmamalı", key)
		}
	}
	if len(board) != 6 {
		t.Fatalf("board = %v", keysOf(board))
	}
	// Fazlar ve tamamlananlar grubu.
	if byKey["NOTE-1"].Phase != PhaseDevelopment || byKey["BOTH-1"].Phase != PhaseReview || byKey["LINK-1"].Phase != PhaseTesting {
		t.Errorf("fazlar: %+v %+v %+v", byKey["NOTE-1"].Phase, byKey["BOTH-1"].Phase, byKey["LINK-1"].Phase)
	}
	for _, key := range []string{"DONE-29", "CLOSED-LINK"} {
		if !byKey[key].Completed || byKey[key].Phase != PhaseLive {
			t.Errorf("%s tamamlananlar grubunda olmalı: %+v", key, byKey[key])
		}
	}
	if byKey["NOTE-1"].Completed || byKey["LINK-1"].Completed {
		t.Error("açık maddeler tamamlanmış sayılmamalı")
	}
	// Sıra deterministik: anahtara göre.
	for i := 1; i < len(board); i++ {
		if board[i-1].Item.Key > board[i].Item.Key {
			t.Fatalf("anahtara göre sıralı olmalı: %v", keysOf(board))
		}
	}
	// Bloklu bayrağı maddeden gelir ve neden korunur.
	if !byKey["BLOCKED-1"].Blocked || byKey["BLOCKED-1"].Item.BlockedReason != "SQL Request açılmadı" || byKey["NOTE-1"].Blocked {
		t.Errorf("bloklu: %+v", byKey["BLOCKED-1"])
	}
}

func TestBoardCompletedWindowBoundary(t *testing.T) {
	at := func(d time.Duration) []domain.WorkItem {
		return []domain.WorkItem{{Key: "D-1", Source: domain.WorkItemSourceManual, Status: "Done", StatusChangedAt: boardNow.Add(-d)}}
	}
	if len(Board(boardNow, at(30*24*time.Hour-time.Second), nil)) != 1 {
		t.Error("30 günden kısa süre önce biten tahtada kalmalı")
	}
	if len(Board(boardNow, at(30*24*time.Hour+time.Second), nil)) != 0 {
		t.Error("30 günü geçen tahtadan çıkmalı")
	}
	// Kategorisi done olan bilinmeyen durum adı da tamamlanmış sayılır.
	odd := []domain.WorkItem{{Key: "D-2", Source: domain.WorkItemSourceManual, Status: "Bitti", StatusCategory: "done", StatusChangedAt: boardNow.Add(-time.Hour)}}
	if got := Board(boardNow, odd, nil); len(got) != 1 || !got[0].Completed {
		t.Errorf("kategori done: %+v", got)
	}
}

func keysOf(board []BoardEntry) []string {
	out := make([]string, len(board))
	for i, e := range board {
		out[i] = e.Item.Key
	}
	return out
}

func TestBoardMembershipIsRecordItemsAndActiveLinks(t *testing.T) {
	items := []domain.WorkItem{
		{Key: "MAN-1", Title: "Elle", Source: domain.WorkItemSourceManual, Status: "Testing"},
		{Key: "MAN-HID", Title: "Gizli elle", Source: domain.WorkItemSourceManual, Hidden: true},
		{Key: "OBS-1", Title: "Gözlenen", Source: domain.WorkItemSourceObserved, Status: "Development"},
		{Key: "OBS-ACTIVE", Title: "Gözlenen ve bağlı", Source: domain.WorkItemSourceObserved, Status: "Development"},
		// Eski veritabanlarında kalan "note" kaynaklı satır panoya girmez (notlar artık üyelik vermez).
		{Key: "OLD-NOTE", Title: "Eski not", Source: "note", Status: "Development"},
	}
	active := map[string]bool{"OBS-ACTIVE": true}
	var keys []string
	for _, e := range Board(boardNow, items, active) {
		keys = append(keys, e.Item.Key)
	}
	if got := strings.Join(keys, ","); got != "MAN-1,OBS-ACTIVE" {
		t.Errorf("üyeler: %s", got)
	}
	// Kayıt maddesi kendi kartıdır; gözlenen çocuk üstün altına girer.
	children := []BoardEntry{
		{Item: domain.WorkItem{Key: "P-1", Source: domain.WorkItemSourceManual}},
		{Item: domain.WorkItem{Key: "C-1", ParentKey: "P-1", Source: domain.WorkItemSourceManual}},
		{Item: domain.WorkItem{Key: "C-2", ParentKey: "P-1", Source: domain.WorkItemSourceObserved}},
	}
	top, kids, _ := RollUp(children)
	if len(top) != 2 || len(kids["P-1"]) != 1 || kids["P-1"][0] != "C-2" {
		t.Errorf("top=%v kids=%v", top, kids)
	}
}
