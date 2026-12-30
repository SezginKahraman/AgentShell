package runtime

import (
	"context"
	"fmt"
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

// Düğmesinden önce okunması gereken soruda seçenekler ayrıntıyla gider: eski Mac uygulaması onu okutmadan cevaplatmasın.
func TestUserAsksCarryWhatMustBeReadBeforeAnswering(t *testing.T) {
	m, s, _ := questionManager(t)
	ctx := context.Background()
	askQuestion(t, m, "s1", "Base branch master mı?", "Evet", "Hayır")
	said, err := m.PostLounge(ctx, domain.LoungeMessage{Kind: domain.LoungeKindAgent, Text: "Push edeyim mi?", Question: &domain.LoungeQuestion{Options: []string{"Evet", "Bekle"}, SayInChat: "stage dalına push et"}})
	if err != nil {
		t.Fatal(err)
	}
	m.bindLounge(ctx, said, "s1", "", true)
	stopped := askQuestion(t, m, "s1", "Yine de gönderilsin mi?", "Gönderme", "Gönder")
	if err = s.SaveSlackSend(ctx, &domain.SlackSend{At: time.Now(), Key: "k", Channel: "C1", Text: "selam", SessionID: "s1", Status: domain.SendBlocked, QuestionID: stopped}); err != nil {
		t.Fatal(err)
	}
	asks, err := m.UserAsks(ctx)
	if err != nil || len(asks) != 3 {
		t.Fatalf("asks = %+v, err = %v", asks, err)
	}
	if asks[0].Detail != nil || len(asks[0].Options) != 2 {
		t.Fatalf("düz soru = %+v", asks[0])
	}
	if d := asks[1].Detail; asks[1].Ref != fmt.Sprint(said) || len(asks[1].Options) != 0 || d == nil || d.Say != "stage dalına push et" || d.SendBlock != nil || strings.Join(d.Options, "|") != "Evet|Bekle" {
		t.Fatalf("sohbete yazılacak soru = %+v", asks[1])
	}
	if d := asks[2].Detail; len(asks[2].Options) != 0 || d == nil || d.SendBlock == nil || d.Now != "selam" || len(d.Options) != 2 {
		t.Fatalf("durdurulan mesaj = %+v", asks[2])
	}
}
