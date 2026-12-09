package workitems

import (
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

func boolPtr(v bool) *bool { return &v }

func TestWaitingReasonPrecedenceAndQuiet(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	old := now.Add(-3 * 24 * time.Hour)
	cases := []struct {
		name   string
		in     WaitInput
		reason string
		quiet  bool
	}{
		{"nothing", WaitInput{Conversations: []ConversationFact{{State: domain.AgentWorking, LastEventAt: now}}}, "", false},
		{"approval", WaitInput{Conversations: []ConversationFact{{State: domain.AgentNeedsApproval, LastEventAt: now}}}, "Onay bekleyen chat", false},
		{"deploy failed", WaitInput{LastDeployOK: boolPtr(false), LastTestOK: boolPtr(false)}, "Son deploy düştü", false},
		{"test failed", WaitInput{LastDeployOK: boolPtr(true), LastTestOK: boolPtr(false)}, "Son test düştü", false},
		{"passing results", WaitInput{LastDeployOK: boolPtr(true), LastTestOK: boolPtr(true)}, "", false},
		{"blocked with reason", WaitInput{Blocked: true, BlockedReason: "SQL Request bekliyor"}, "SQL Request bekliyor", false},
		{"blocked without reason", WaitInput{Blocked: true}, "Bloklu", false},
		{"quiet two days", WaitInput{Conversations: []ConversationFact{{State: domain.AgentDormant, LastEventAt: old}, {State: domain.AgentEnded, LastEventAt: old.Add(time.Hour)}}}, "2 gündür sessiz", true},
		{"one fresh conversation is not quiet", WaitInput{Conversations: []ConversationFact{{State: domain.AgentDormant, LastEventAt: old}, {State: domain.AgentWorking, LastEventAt: now}}}, "", false},
		{"no conversations is not quiet", WaitInput{}, "", false},
		{"completed item never waits", WaitInput{Completed: true, Blocked: true, BlockedReason: "x", Conversations: []ConversationFact{{State: domain.AgentNeedsApproval, LastEventAt: old}}}, "", false},
		{"approval wins over blocked", WaitInput{Blocked: true, BlockedReason: "x", Conversations: []ConversationFact{{State: domain.AgentNeedsApproval, LastEventAt: now}}}, "Onay bekleyen chat", false},
	}
	for _, c := range cases {
		c.in.Now = now
		got := WaitingFor(c.in)
		if got.Reason != c.reason || (got.QuietSince.IsZero() == c.quiet) {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
	got := WaitingFor(WaitInput{Now: now, Conversations: []ConversationFact{{State: domain.AgentDormant, LastEventAt: old}, {State: domain.AgentDormant, LastEventAt: old.Add(2 * time.Hour)}}})
	if !got.QuietSince.Equal(old.Add(2 * time.Hour)) {
		t.Errorf("quiet_since en son olaydır: %v", got.QuietSince)
	}
}

func TestGroupOf(t *testing.T) {
	cases := []struct {
		entry BoardEntry
		group string
	}{
		{BoardEntry{Phase: PhaseDevelopment}, "development"},
		{BoardEntry{Phase: PhaseReview}, "development"},
		{BoardEntry{Phase: PhaseTesting}, "testing"},
		{BoardEntry{Phase: PhaseUAT}, "uat"},
		{BoardEntry{Phase: PhaseTodo}, "todo"},
		{BoardEntry{Phase: PhaseUnknown}, "unknown"},
		{BoardEntry{Phase: PhaseUnknown, Blocked: true}, "blocked"},
		{BoardEntry{Phase: PhaseTesting, Blocked: true}, "blocked"},
		{BoardEntry{Phase: PhaseLive, Completed: true}, "done"},
		{BoardEntry{Phase: PhaseLive, Completed: true, Blocked: true}, "done"},
	}
	for _, c := range cases {
		if got := GroupOf(c.entry); got != c.group {
			t.Errorf("%+v -> %s, want %s", c.entry, got, c.group)
		}
	}
	wantOrder := []string{"blocked", "development", "testing", "uat", "unknown", "todo", "done"}
	if len(Groups) != len(wantOrder) {
		t.Fatalf("groups: %+v", Groups)
	}
	for i, id := range wantOrder {
		if Groups[i].ID != id {
			t.Errorf("group %d = %s, want %s", i, Groups[i].ID, id)
		}
	}
	if Groups[1].Label != "Geliştirme · Code Review" || Groups[4].Label != "Durum bilinmiyor" || Groups[6].Label != "Tamamlananlar" {
		t.Errorf("labels: %+v", Groups)
	}
}

func entryFor(key, parent string, record bool) BoardEntry {
	item := domain.WorkItem{Key: key, ParentKey: parent}
	if record {
		item.Source = domain.WorkItemSourceManual
	}
	return BoardEntry{Item: item}
}

func TestRollUp(t *testing.T) {
	entries := []BoardEntry{
		entryFor("HOT-1", "", true),
		entryFor("HOT-2", "HOT-1", false),  // üst tahtada: altına girer
		entryFor("HOT-3", "HOT-2", false),  // zincir: HOT-1'in altına girer
		entryFor("HOT-4", "HOT-1", true),   // kayıt maddesi: kendi kartı
		entryFor("HOT-5", "HOT-99", false), // üst tahtada değil: kendi kartı
		entryFor("HOT-6", "HOT-6", false),  // kendi üstü: döngü yok
		entryFor("HOT-7", "HOT-8", false),  // iki öğelik döngü
		entryFor("HOT-8", "HOT-7", false),
	}
	top, children, target := RollUp(entries)
	var keys []string
	for _, e := range top {
		keys = append(keys, e.Item.Key)
	}
	want := map[string]bool{"HOT-1": true, "HOT-4": true, "HOT-5": true, "HOT-6": true, "HOT-7": true, "HOT-8": true}
	if len(keys) != len(want) {
		t.Fatalf("top = %v", keys)
	}
	for _, k := range keys {
		if !want[k] {
			t.Errorf("beklenmeyen kart %s", k)
		}
	}
	if got := children["HOT-1"]; len(got) != 2 || got[0] != "HOT-2" || got[1] != "HOT-3" {
		t.Errorf("children = %v", children)
	}
	if target["HOT-3"] != "HOT-1" || target["HOT-2"] != "HOT-1" || target["HOT-4"] != "HOT-4" || target["HOT-6"] != "HOT-6" {
		t.Errorf("target = %v", target)
	}
}

func TestPhaseDurations(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	at := func(h int) time.Time { return now.Add(-time.Duration(h) * time.Hour) }
	transitions := []domain.WorkItemTransition{
		{At: at(10), FromStatus: "Open", ToStatus: "In Development"},
		{At: at(6), FromStatus: "In Development", ToStatus: "Code Review"},
		{At: at(4), FromStatus: "Code Review", ToStatus: "In Development"},
		{At: at(1), FromStatus: "In Development", ToStatus: "Testing"},
	}
	got := PhaseDurations("Testing", "in_progress", transitions, now)
	by := map[Phase]PhaseSpan{}
	for _, span := range got {
		by[span.Phase] = span
	}
	if by[PhaseDevelopment].Seconds != int64((4+3)*3600) || by[PhaseReview].Seconds != 2*3600 || by[PhaseTesting].Seconds != 3600 || !by[PhaseTesting].Current {
		t.Fatalf("durations = %+v", got)
	}
	if by[PhaseDevelopment].Current || len(got) != 3 {
		t.Fatalf("durations = %+v", got)
	}
	// Hedefi tanınmayan geçiş yeni faz başlatmaz; önceki faz sürer.
	unrecognized := PhaseDurations("", "", []domain.WorkItemTransition{{At: at(5), ToStatus: "In Development"}, {At: at(2), ToStatus: "Garip"}}, now)
	if len(unrecognized) != 1 || unrecognized[0].Phase != PhaseDevelopment || unrecognized[0].Seconds != 5*3600 {
		t.Errorf("unrecognized = %+v", unrecognized)
	}
	// Faz sırası sabittir (faz çubuğu soldan sağa okur).
	if got[0].Phase != PhaseDevelopment || got[1].Phase != PhaseReview || got[2].Phase != PhaseTesting {
		t.Errorf("sıra: %+v", got)
	}
	if empty := PhaseDurations("Testing", "", nil, now); len(empty) != 0 {
		t.Errorf("geçiş yoksa süre yok: %+v", empty)
	}
	// Bilinmeyen hedef (boş) geçiş yeni bir faz başlatmaz; önceki faz sürer.
	unknown := PhaseDurations("In Development", "in_progress", []domain.WorkItemTransition{
		{At: at(5), ToStatus: "In Development"}, {At: at(2), ToStatus: ""},
	}, now)
	if len(unknown) != 1 || unknown[0].Phase != PhaseDevelopment || unknown[0].Seconds != 5*3600 || !unknown[0].Current {
		t.Errorf("unknown = %+v", unknown)
	}
}
