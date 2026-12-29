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

func TestUserAsksPutPeopleBeforeListsAndSayWhatIsUrgent(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(filepath.Join(t.TempDir(), "w.db"))
	if err != nil {
		t.Fatal(err)
	}
	m := NewManager(s, events.New(), Config{DataDir: t.TempDir(), PollInterval: time.Hour})
	t.Cleanup(func() { m.Close(); s.Close() })
	if err = m.SaveReviews(ctx, []domain.Review{{URL: "https://git.example.com/1", Ref: "hotel!1", Title: "İş", SHA: "a"}}); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"HOT-1", "HOT-2"} {
		due := time.Now().Add(time.Hour)
		f := domain.FollowUp{Key: key, Question: "Bitti mi?", DueAt: &due, NextAt: due, Status: domain.FollowUpNeedsUser, Source: domain.UpdateSourceUser, CreatedAt: time.Now(), UpdatedAt: time.Now()}
		if err = s.AddFollowUp(ctx, &f); err != nil {
			t.Fatal(err)
		}
	}
	reminder := domain.Reminder{Text: "Ürün ekibine dön", At: time.Now().Add(-time.Hour), Status: domain.ReminderDue}
	if err = s.AddReminder(ctx, &reminder); err != nil {
		t.Fatal(err)
	}
	for i, priority := range []string{domain.PriorityLow, "", domain.PriorityHigh} {
		if _, err = m.AddReply(ctx, domain.LoungeReply{ChannelID: "C1", MessageTS: string(rune('1' + i)), Person: "Kişi" + priority, Message: "Soru", Draft: "Cevap " + priority, Priority: priority}); err != nil {
			t.Fatal(err)
		}
	}
	asks, err := m.UserAsks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, ask := range asks {
		line := ask.Kind + ":" + ask.Who
		if ask.Urgent {
			line += "!"
		}
		got = append(got, line)
	}
	if strings.Join(got, "|") != "reply:Kişihigh!|reply:Kişi|reply:Kişilow|reminder:Kendi hatırlatman|follow_ups:Takip saati|reviews:Review" {
		t.Fatalf("sıra = %v", got)
	}
	if turns, turnErr := m.userTurns(ctx); turnErr != nil || turns != 7 {
		t.Fatalf("bekleyen sayısı = %d %v", turns, turnErr)
	}
}
