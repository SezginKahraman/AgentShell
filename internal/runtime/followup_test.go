package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/chat"
	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/store"
)

type fakeChecker struct {
	specs []chat.CheckSpec
	reply func(spec chat.CheckSpec) (string, error)
}

func (c *fakeChecker) Check(_ context.Context, spec chat.CheckSpec) (json.RawMessage, error) {
	c.specs = append(c.specs, spec)
	text, err := c.reply(spec)
	return json.RawMessage(text), err
}

func followUpManager(t *testing.T, reply string) (*Manager, *store.Store, *fakeChecker) {
	t.Helper()
	m, s, _ := agentTestManager(t, Config{})
	checker := &fakeChecker{reply: func(chat.CheckSpec) (string, error) { return reply, nil }}
	m.checker, m.followUpKick = checker, make(chan struct{}, 1) // döngü başlatılmaz: testler runFollowUps'ı kendisi çağırır
	_ = s.SetFollowUpSummaryDay(context.Background(), time.Now().Format("2006-01-02"))
	return m, s, checker
}

func addFollowUp(t *testing.T, m *Manager, f domain.FollowUp) domain.FollowUp {
	t.Helper()
	if f.Key == "" {
		f.Key = "HOT-1"
	}
	f, err := m.AddFollowUp(context.Background(), f)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func in(d time.Duration) *time.Time { at := time.Now().Add(d); return &at }

func TestFollowUpWaitsForItsTimeThenWritesTheResult(t *testing.T) {
	m, s, checker := followUpManager(t, `{"outcome":"ok","summary":"Gönderim yok.","evidence":"log 00:00-00:30, 0 kayıt","next_step":"Jira geçişi"}`)
	ctx := context.Background()
	before := "23 Aralık kontrolü"
	f := addFollowUp(t, m, domain.FollowUp{Question: "Logda gönderim var mı", DueAt: in(time.Hour), Source: "agent"})
	if _, _, err := s.ApplyWorkItemRecord(ctx, "HOT-1", domain.WorkItemRecordPatch{NextStep: &before}, "user", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	m.runFollowUps(ctx, time.Now())
	if len(checker.specs) != 0 {
		t.Fatal("zamanı gelmeden bakıldı")
	}
	m.runFollowUps(ctx, time.Now().Add(2*time.Hour))
	if len(checker.specs) != 1 || !strings.Contains(checker.specs[0].Prompt, "Logda gönderim var mı") || !strings.Contains(checker.specs[0].Prompt, before) {
		t.Fatalf("specs = %+v", checker.specs)
	}
	f, _ = s.FollowUp(ctx, f.ID)
	if f.Status != domain.FollowUpDone || f.Result != "Gönderim yok." || f.CheckedAt == nil || f.RunSession != checker.specs[0].SessionID {
		t.Fatalf("takip = %+v", f)
	}
	if item, _ := s.WorkItem(ctx, "HOT-1"); item.NextStep != "Jira geçişi" {
		t.Fatalf("sıradaki = %q", item.NextStep)
	}
	page, _ := m.LoungePage(ctx, 0, 10)
	last := page[len(page)-1]
	if !strings.Contains(last.Text, "Gönderim yok.") || last.Nickname != domain.LoungeSystemName || !last.Verified || last.WorkItem != "HOT-1" {
		t.Fatalf("meydan = %+v", last)
	}
	m.runFollowUps(ctx, time.Now().Add(48*time.Hour))
	if len(checker.specs) != 1 {
		t.Fatal("kapanan takibe yeniden bakıldı")
	}
}

func TestFollowUpDoesNotOverwriteARecordChangedMeanwhile(t *testing.T) {
	m, s, checker := followUpManager(t, "")
	ctx, edited := context.Background(), "kullanıcı yazdı"
	addFollowUp(t, m, domain.FollowUp{Question: "bak", DueAt: in(0), Source: "user"})
	checker.reply = func(chat.CheckSpec) (string, error) {
		_, _, err := s.ApplyWorkItemRecord(ctx, "HOT-1", domain.WorkItemRecordPatch{NextStep: &edited}, "user", "", time.Now())
		return `{"outcome":"needs_user","summary":"Karar gerekiyor","next_step":"ajan yazdı"}`, err
	}
	m.runFollowUps(ctx, time.Now().Add(time.Minute))
	if item, _ := s.WorkItem(ctx, "HOT-1"); item.NextStep != edited {
		t.Fatalf("sıradaki ezildi: %q", item.NextStep)
	}
}

func TestFollowUpRetriesAndThenAsksTheUser(t *testing.T) {
	m, s, checker := followUpManager(t, "")
	ctx, now := context.Background(), time.Now()
	f := addFollowUp(t, m, domain.FollowUp{Question: "bak", DueAt: in(0), Source: "user"})
	state := func() domain.FollowUp { f, _ := s.FollowUp(ctx, f.ID); return f }
	checker.reply = func(chat.CheckSpec) (string, error) { return "", errors.New("bağlantı yok") }
	m.runFollowUps(ctx, now.Add(time.Minute))
	if got := state(); got.Status != domain.FollowUpWaiting || got.NextAt.Before(now.Add(20*time.Minute)) {
		t.Fatalf("ilk hatada yarım saat sonra denenmeli: %+v", got)
	}
	m.runFollowUps(ctx, now.Add(time.Hour))
	if got := state(); got.Status != domain.FollowUpNeedsUser || !strings.Contains(got.Result, "bağlantı yok") {
		t.Fatalf("ikinci hatada kullanıcıya sorulmalı: %+v", got)
	}
	// "Şimdi bak" yeniden dener; henüz belli değilse önerilen zamana bırakır ve Meydan'a yazmaz.
	next := time.Now().Add(3 * time.Hour).Format(time.RFC3339)
	checker.reply = func(chat.CheckSpec) (string, error) {
		return `{"outcome":"not_yet","summary":"Koşu sürüyor","next_check_at":"` + next + `"}`, nil
	}
	if _, err := m.ActFollowUp(ctx, f.ID, "run"); err != nil {
		t.Fatal(err)
	}
	page, _ := m.LoungePage(ctx, 0, 10)
	m.runFollowUps(ctx, time.Now().Add(time.Second))
	if got := state(); got.Status != domain.FollowUpWaiting || got.Attempts != 1 || got.NextAt.Local().Format(time.RFC3339) != next {
		t.Fatalf("takip = %+v", got)
	}
	if after, _ := m.LoungePage(ctx, 0, 10); len(after) != len(page) {
		t.Fatal("belirsiz sonuç Meydan'a yazılmamalı")
	}
	if _, err := m.ActFollowUp(ctx, f.ID, "done"); !errors.Is(err, domain.ErrFollowUp) {
		t.Fatalf("bekleyen takip 'gördüm' ile kapanmamalı: %v", err)
	}
	if got, err := m.ActFollowUp(ctx, f.ID, "cancel"); err != nil || got.Status != domain.FollowUpCancelled {
		t.Fatalf("iptal: %+v %v", got, err)
	}
}

func TestConditionsShareOneCheckAndOnlyTheMetOneIsExamined(t *testing.T) {
	m, s, checker := followUpManager(t, "")
	ctx := context.Background()
	a := addFollowUp(t, m, domain.FollowUp{Question: "görseller yenilendi mi", Condition: "DOES-1 bitince", Source: "agent"})
	b := addFollowUp(t, m, domain.FollowUp{Key: "HOT-2", Question: "panel bağlandı mı", Condition: "DOES-2 bitince", Source: "agent"})
	checker.reply = func(spec chat.CheckSpec) (string, error) {
		if strings.Contains(spec.Prompt, "DOES-2 bitince") {
			// Listede olmayan id yok sayılır.
			return `{"items":[{"id":1,"met":true,"summary":"DOES-1 Done"},{"id":2,"met":false,"summary":"DOES-2 Backlog"},{"id":99,"met":true,"summary":"x"}]}`, nil
		}
		return `{"outcome":"ok","summary":"Görseller yenilenmiş"}`, nil
	}
	m.runFollowUps(ctx, a.NextAt.Add(time.Second))
	if len(checker.specs) != 1 {
		t.Fatalf("iki koşula %d çağrı", len(checker.specs))
	}
	if got, _ := s.FollowUp(ctx, b.ID); got.Met || got.Result != "DOES-2 Backlog" || !got.NextAt.After(time.Now()) {
		t.Fatalf("gerçekleşmeyen = %+v", got)
	}
	select {
	case <-m.followUpKick:
	default:
		t.Fatal("gerçekleşen koşul hemen incelenmeli")
	}
	m.runFollowUps(ctx, time.Now().Add(time.Second))
	if got, _ := s.FollowUp(ctx, a.ID); len(checker.specs) != 2 || got.Status != domain.FollowUpDone || got.Result != "Görseller yenilenmiş" {
		t.Fatalf("gerçekleşen = %+v, %d çağrı", got, len(checker.specs))
	}
}

func TestFollowUpGuards(t *testing.T) {
	m, s, checker := followUpManager(t, `{"outcome":"ok","summary":"x"}`)
	ctx := context.Background()
	for name, f := range map[string]domain.FollowUp{
		"anahtarsız": {Question: "x", DueAt: in(time.Hour)}, "sorusuz": {Key: "HOT-1", DueAt: in(time.Hour)}, "zamansız": {Key: "HOT-1", Question: "x"},
		"geçmiş": {Key: "HOT-1", Question: "x", DueAt: in(-time.Hour)}, "çok uzak": {Key: "HOT-1", Question: "x", DueAt: in(365 * 24 * time.Hour)},
	} {
		if _, err := m.AddFollowUp(ctx, f); !errors.Is(err, domain.ErrFollowUp) {
			t.Errorf("%s: %v", name, err)
		}
	}
	addFollowUp(t, m, domain.FollowUp{Question: "x", DueAt: in(0)})
	if _, err := m.AddFollowUp(ctx, domain.FollowUp{Key: "hot-1", Question: "x", DueAt: in(time.Hour)}); !errors.Is(err, store.ErrFollowUpExists) {
		t.Fatalf("aynı soru: %v", err)
	}
	_ = s.SetFollowUpsPaused(ctx, true)
	m.runFollowUps(ctx, time.Now().Add(time.Minute))
	if len(checker.specs) != 0 {
		t.Fatal("duraklatılmışken çalıştı")
	}
	// Kullanıcının "Şimdi bak" demesi duraklatmayı aşar, bir kez.
	list, _ := m.FollowUps(ctx, "HOT-1")
	if _, err := m.ActFollowUp(ctx, list[0].ID, "run"); err != nil {
		t.Fatal(err)
	}
	m.runFollowUps(ctx, time.Now().Add(time.Second))
	if got, _ := s.FollowUp(ctx, list[0].ID); len(checker.specs) != 1 || got.Status != domain.FollowUpDone || got.Forced {
		t.Fatalf("şimdi bak çalışmadı: %+v", got)
	}
}

func TestDaySummarySaysOnlyWhatMatters(t *testing.T) {
	now := time.Date(2026, 12, 23, 9, 5, 0, 0, time.Local)
	at := func(day, hour int) time.Time { return time.Date(2026, 12, day, hour, 0, 0, 0, time.Local) }
	night, old := at(23, 1), at(22, 11)
	text := daySummary([]domain.FollowUp{
		{Key: "HOT-1", Status: domain.FollowUpNeedsUser}, {Key: "HOT-2", Status: domain.FollowUpWaiting, NextAt: at(23, 14)}, {Key: "HOT-3", Status: domain.FollowUpWaiting, NextAt: at(24, 9)},
		{Key: "HOT-4", Status: domain.FollowUpWaiting, Condition: "x", NextAt: at(23, 13)}, {Key: "HOT-5", Status: domain.FollowUpDone, CheckedAt: &night}, {Key: "HOT-6", Status: domain.FollowUpDone, CheckedAt: &old},
	}, now)
	if text != "Günaydın. Senden beklenen: HOT-1. Bugün bakacaklarım: HOT-2 (14:00). Dün akşamdan beri bakılıp kapananlar: HOT-5." {
		t.Fatal(text)
	}
	if daySummary([]domain.FollowUp{{Key: "HOT-4", Status: domain.FollowUpWaiting, Condition: "x", NextAt: now}}, now) != "" {
		t.Fatal("söylenecek bir şey yokken yazdı")
	}
	if got := domain.NextConditionCheck(at(23, 18)); !got.Equal(time.Date(2026, 12, 24, 9, 30, 0, 0, time.Local)) {
		t.Fatal(got)
	}
}

func TestLongNextStepIsKeptWholeAndTheOldOneIsSaved(t *testing.T) {
	m, s, checker := followUpManager(t, "")
	ctx, old, fresh := context.Background(), strings.Repeat("eski madde. ", 170)+"SON", strings.Repeat("yeni madde. ", 170)+"SON"
	f := addFollowUp(t, m, domain.FollowUp{Question: "bak", DueAt: in(0), Source: "user"})
	if _, _, err := s.ApplyWorkItemRecord(ctx, "HOT-1", domain.WorkItemRecordPatch{NextStep: &old}, "user", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	checker.reply = func(chat.CheckSpec) (string, error) {
		raw, err := json.Marshal(map[string]string{"outcome": "ok", "summary": "x", "next_step": fresh})
		return string(raw), err
	}
	m.runFollowUps(ctx, time.Now().Add(time.Second))
	item, _ := s.WorkItem(ctx, "HOT-1")
	if got, _ := s.FollowUp(ctx, f.ID); item.NextStep != fresh || got.Replaced != old {
		t.Fatalf("sıradaki %d karakter, saklanan %d", len(item.NextStep), len(got.Replaced))
	}
}

func TestShutdownDuringACheckIsNotAFailure(t *testing.T) {
	m, s, checker := followUpManager(t, "")
	for _, f := range []domain.FollowUp{{Question: "bak", DueAt: in(0)}, {Question: "koşullu", Condition: "x", DueAt: in(0)}} {
		f = addFollowUp(t, m, f)
		ctx, stop := context.WithCancel(context.Background())
		checker.reply = func(chat.CheckSpec) (string, error) { stop(); return "", errors.New("signal: terminated") }
		m.runFollowUps(ctx, time.Now().Add(time.Second))
		if err := s.ReviveFollowUps(context.Background()); err != nil {
			t.Fatal(err)
		}
		if got, _ := s.FollowUp(context.Background(), f.ID); got.Status != domain.FollowUpWaiting || got.Fails != 0 || got.Result != "" {
			t.Fatalf("kapanış başarısızlık sayıldı: %+v", got)
		}
		_, _ = m.ActFollowUp(context.Background(), f.ID, "cancel")
	}
}

func TestActionDuringAConditionPollIsRefusedNotLost(t *testing.T) {
	m, _, checker := followUpManager(t, "")
	ctx := context.Background()
	f := addFollowUp(t, m, domain.FollowUp{Question: "bak", Condition: "x", DueAt: in(0)})
	checker.reply = func(chat.CheckSpec) (string, error) {
		if _, err := m.ActFollowUp(ctx, f.ID, "run"); !errors.Is(err, domain.ErrFollowUp) {
			t.Errorf("yoklama sürerken kabul edildi: %v", err)
		}
		return `{"items":[]}`, nil
	}
	m.runFollowUps(ctx, time.Now().Add(time.Second))
	if got, err := m.ActFollowUp(ctx, f.ID, "run"); err != nil || !got.Met {
		t.Fatalf("yoklama bitince: %+v %v", got, err)
	}
}

func TestRunNowDuringATimedCheckReachesTheConditionItem(t *testing.T) {
	m, s, checker := followUpManager(t, "")
	ctx := context.Background()
	addFollowUp(t, m, domain.FollowUp{Question: "zamanlı", DueAt: in(0)})
	f := addFollowUp(t, m, domain.FollowUp{Question: "koşullu", Condition: "x", DueAt: in(0)})
	checker.reply = func(spec chat.CheckSpec) (string, error) {
		if strings.Contains(spec.Prompt, "zamanlı") {
			if _, err := m.ActFollowUp(ctx, f.ID, "run"); err != nil {
				t.Error(err)
			}
		}
		return `{"outcome":"ok","summary":"bakıldı"}`, nil
	}
	m.runFollowUps(ctx, time.Now().Add(time.Second))
	m.runFollowUps(ctx, time.Now().Add(time.Second))
	if got, _ := s.FollowUp(ctx, f.ID); got.Status != domain.FollowUpDone || got.Result != "bakıldı" {
		t.Fatalf("şimdi bak kayboldu: %+v", got)
	}
}
