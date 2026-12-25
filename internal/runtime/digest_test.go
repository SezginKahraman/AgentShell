package runtime

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/events"
	"github.com/agentshell/agentshell/internal/store"
)

func TestDigestSaysWhatIsDoneAndWhatWaitsOnce(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(filepath.Join(t.TempDir(), "d.db"))
	if err != nil {
		t.Fatal(err)
	}
	var notices []Notice
	m := NewManager(s, events.New(), Config{DataDir: t.TempDir(), PollInterval: time.Hour, Notify: func(n Notice) { notices = append(notices, n) }})
	t.Cleanup(func() { m.Close(); s.Close() })
	if err = s.SetMacNotifications(ctx, true); err != nil {
		t.Fatal(err)
	}
	evening := time.Date(2026, 12, 25, 18, 5, 0, 0, time.Local)
	add := func(key, parent, source string) {
		if addErr := s.UpsertWorkItem(ctx, &domain.WorkItem{Key: key, Title: "İş " + key, ParentKey: parent, Source: source}); addErr != nil {
			t.Fatal(addErr)
		}
	}
	move := func(key, to string, hour int) {
		if moveErr := s.InsertWorkItemTransition(ctx, &domain.WorkItemTransition{Key: key, At: time.Date(2026, 12, 25, hour, 0, 0, 0, time.Local), ToStatus: to}); moveErr != nil {
			t.Fatal(moveErr)
		}
	}
	add("HOT-1", "", domain.WorkItemSourceManual)
	add("HOT-2", "HOT-1", domain.WorkItemSourceObserved)
	add("HOT-3", "", domain.WorkItemSourceManual)
	add("DEV-9", "", domain.WorkItemSourceObserved)
	move("HOT-2", "Done", 10)
	move("HOT-3", "Done", 11)
	move("HOT-3", "In Development", 12) // geri açıldı
	move("DEV-9", "Done", 13)           // başka ekibin işi
	live := "2026-12-25"
	if _, _, err = s.ApplyWorkItemRecord(ctx, "HOT-1", domain.WorkItemRecordPatch{LiveAt: &live}, domain.UpdateSourceUser, "", evening); err != nil {
		t.Fatal(err)
	}
	day, err := m.WorkDay(ctx, evening, evening, nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, item := range day.Done {
		got = append(got, item.Key+" "+item.What)
	}
	if strings.Join(got, "|") != "HOT-2 Jira Done|HOT-1 Canlıya çıktı" {
		t.Fatalf("bitenler = %v", got)
	}
	if err = s.AddReminder(ctx, &domain.Reminder{Text: "sor", At: evening.Add(-time.Hour), Status: domain.ReminderDue}); err != nil {
		t.Fatal(err)
	}
	m.sendDigest(ctx, evening.Add(-time.Hour))
	m.sendDigest(ctx, evening)
	m.sendDigest(ctx, evening.Add(time.Hour))
	if len(notices) != 1 || notices[0].Title != "Günün sonu" || notices[0].Text != "Bugün biten 2: HOT-2, HOT-1. Seni bekleyen 1 konu var." {
		t.Fatalf("özet = %+v", notices)
	}
	if digestSlot(time.Date(2026, 12, 26, 9, 30, 0, 0, time.Local)) != "" || digestSlot(time.Date(2026, 12, 28, 9, 30, 0, 0, time.Local)) != "morning" {
		t.Fatal("özet hafta sonu çıkmaz, hafta içi sabah çıkar")
	}
}
