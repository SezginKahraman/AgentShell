package runtime

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/store"
)

func TestReminderRingsOnceAndWaitsForTheUser(t *testing.T) {
	var sent []Notice
	m, s, _ := agentTestManager(t, Config{Notify: func(n Notice) { sent = append(sent, n) }})
	ctx, now := context.Background(), time.Now()
	if err := s.SetMacNotifications(ctx, true); err != nil {
		t.Fatal(err)
	}
	at := now.Add(time.Hour)
	r, err := m.AddReminder(ctx, "  HOT-5 için\nürün ekibine dön ", at)
	if err != nil || r.Text != "HOT-5 için ürün ekibine dön" || r.WorkItem != "HOT-5" {
		t.Fatalf("%+v %v", r, err)
	}
	status := func() string {
		list, listErr := s.Reminders(ctx)
		if listErr != nil || len(list) != 1 {
			t.Fatalf("%+v %v", list, listErr)
		}
		return list[0].Status
	}
	m.ringReminders(ctx, now)
	if len(sent) != 0 || status() != domain.ReminderWaiting {
		t.Fatal("zamanından önce çaldı")
	}
	m.ringReminders(ctx, at.Add(time.Second))
	m.ringReminders(ctx, at.Add(time.Minute))
	if len(sent) != 1 || sent[0].Text != r.Text || sent[0].URL != ReminderURL || status() != domain.ReminderDue {
		t.Fatalf("bildirim = %+v, durum %s", sent, status())
	}
	day, err := m.WorkDay(ctx, at, now, func(domain.AgentSession) bool { return false })
	if err != nil || len(day.Alarms) != 1 || day.Alarms[0].ReminderID != r.ID || day.Alarms[0].Name != "Sen" || day.Alarms[0].Next != nil {
		t.Fatalf("takvim = %+v %v", day.Alarms, err)
	}
	// Ertelenen yeniden çalar.
	if err = m.SnoozeReminder(ctx, r.ID, at.Add(time.Hour)); err != nil || status() != domain.ReminderWaiting {
		t.Fatal(err)
	}
	m.ringReminders(ctx, at.Add(2*time.Hour))
	if len(sent) != 2 {
		t.Fatalf("ertelenen çalmadı: %+v", sent)
	}
	if err = m.CloseReminder(ctx, r.ID); err != nil {
		t.Fatal(err)
	}
	if day, _ = m.WorkDay(ctx, at, now, func(domain.AgentSession) bool { return false }); len(day.Alarms) != 0 {
		t.Fatalf("kapatılan takvimde kaldı: %+v", day.Alarms)
	}
	if err = m.CloseReminder(ctx, r.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("kapalı hatırlatma yeniden kapandı: %v", err)
	}
	for _, bad := range []struct {
		text string
		at   time.Time
	}{{"", at}, {"x", now.Add(-time.Hour)}, {"x", now.AddDate(2, 0, 0)}} {
		if _, err = m.AddReminder(ctx, bad.text, bad.at); !errors.Is(err, domain.ErrReminder) {
			t.Errorf("%+v kabul edildi: %v", bad, err)
		}
	}
}
