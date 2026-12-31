package runtime

import (
	"context"
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

func usageReport(flow, step, account string, cost float64) domain.UsageReport {
	return domain.UsageReport{Flow: flow, Step: step, Account: account, Models: map[string]domain.ModelUsage{"claude-haiku-5-5": {Output: 1, Cost: cost}}}
}

func TestLimitsNotifyOncePerWindowAndThreshold(t *testing.T) {
	var notices []Notice
	m, s := testManager(t, time.Second)
	m.cfg.Notify = func(n Notice) { notices = append(notices, n) }
	ctx := context.Background()
	if err := s.SetMacNotifications(ctx, true); err != nil {
		t.Fatal(err)
	}
	account, reset := t.TempDir(), time.Now().Add(time.Hour).Truncate(time.Second)
	read := func(used float64, resetsAt time.Time) {
		t.Helper()
		report := usageReport("akis", "", account, 0.001)
		report.Limits = &domain.Limits{FiveHour: &domain.LimitWindow{Used: used, ResetsAt: resetsAt}, SevenDay: &domain.LimitWindow{Used: 0.1, ResetsAt: reset.Add(24 * time.Hour)}}
		if err := m.ReportUsage(ctx, report); err != nil {
			t.Fatal(err)
		}
	}
	read(0.5, reset)
	read(0.81, reset)
	read(0.90, reset)
	read(0.96, reset)
	read(0.99, reset)
	if len(notices) != 2 {
		t.Fatalf("bildirimler = %+v", notices)
	}
	read(0.85, reset.Add(5*time.Hour))
	if len(notices) != 3 {
		t.Fatalf("yeni pencere bildirilmedi: %+v", notices)
	}
	usage, err := m.Usage(ctx, 7, time.Now())
	if err != nil || len(usage.Limits) != 1 || usage.Limits[0].FiveHour.Used != 0.85 || usage.Limits[0].SevenDay.Used != 0.1 || usage.Limits[0].At.IsZero() {
		t.Fatalf("limitler = %+v %v", usage.Limits, err)
	}
}

func TestOnlyUsedAndStaleAccountsAreProbed(t *testing.T) {
	m, _ := testManager(t, time.Second)
	ctx := context.Background()
	own, other := t.TempDir(), t.TempDir()
	var probed []string
	m.usage.account = own
	m.usage.probe = func(_ context.Context, account string) (*domain.Limits, error) {
		probed = append(probed, account)
		return &domain.Limits{FiveHour: &domain.LimitWindow{Used: 0.2, ResetsAt: time.Now().Add(time.Hour)}}, nil
	}
	m.probeLimits(ctx, time.Now())
	if len(probed) != 0 {
		t.Fatalf("kullanılmayan hesap yoklandı: %v", probed)
	}
	report := usageReport("akis", "", other, 0.001)
	report.Limits = &domain.Limits{FiveHour: &domain.LimitWindow{Used: 0.1, ResetsAt: time.Now().Add(time.Hour)}}
	if err := m.ReportUsage(ctx, report); err != nil {
		t.Fatal(err)
	}
	// Sohbet kullanımı: hiç okunmamış kendi hesabı yoklanır; okumasından beri kullanılmayan diğeri yoklanmaz.
	m.usage.chatUsedAt(time.Now().Add(-time.Hour))
	m.probeLimits(ctx, time.Now().Add(31*time.Minute))
	if len(probed) != 1 || probed[0] != own {
		t.Fatalf("yoklanan = %v", probed)
	}
	m.usage.chatUsedAt(time.Now().Add(time.Second))
	m.probeLimits(ctx, time.Now().Add(40*time.Minute))
	// Kendi hesabı az önce denendi.
	if len(probed) != 2 || probed[1] != other {
		t.Fatalf("yoklanan = %v", probed)
	}
}

func TestUsageSharesStepsAndTheOtherRow(t *testing.T) {
	m, _ := testManager(t, time.Second)
	ctx := context.Background()
	if err := m.RegisterFlow(ctx, domain.Flow{Name: "slack", Title: "Slack nöbeti", When: "x", Steps: []domain.FlowStep{{ID: "draft", Title: "Yazar", Model: "opus", Effort: "high"}}}); err != nil {
		t.Fatal(err)
	}
	if err := m.ReportUsage(ctx, usageReport("slack", "draft", "", 6)); err != nil {
		t.Fatal(err)
	}
	for i := range 52 {
		if err := m.ReportUsage(ctx, usageReport(fmt.Sprintf("akis-%02d", i), "", "", 0.5)); err != nil {
			t.Fatal(err)
		}
	}
	for days, rows := range map[int]int{1: time.Now().Hour() + 1, 7: 7, 30: 30} {
		usage, err := m.Usage(ctx, days, time.Now())
		if err != nil || len(usage.Days) != rows {
			t.Fatalf("%d gün = %d satır %v", days, len(usage.Days), err)
		}
		if len(usage.Sources) != usageSourcesMax+1 || usage.Sources[usageSourcesMax].Source != domain.UsageOther || usage.Sources[usageSourcesMax].Calls != 3 {
			t.Fatalf("kaynaklar = %d %+v", len(usage.Sources), usage.Sources[len(usage.Sources)-1])
		}
		top := usage.Sources[0]
		if top.Title != "Slack nöbeti" || math.Abs(top.Share-6.0/32) > 1e-9 || len(top.Steps) != 1 || top.Steps[0].Title != "Yazar" || top.Steps[0].Model != "claude-haiku-5-5" || top.Models["claude-haiku-5-5"] != 1 {
			t.Fatalf("ilk = %+v", top)
		}
		if len(usage.Models) != 1 || usage.Models[0].Name != "Haiku 5.5" || usage.Models[0].Share != 1 {
			t.Fatalf("modeller = %+v", usage.Models)
		}
	}
	if err := m.ReportUsage(ctx, domain.UsageReport{}); err == nil {
		t.Fatal("adsız bildirim kabul edildi")
	}
}

func TestSearchCoversWorkItemsLoungeAndPages(t *testing.T) {
	m, s := testManager(t, time.Second)
	ctx := context.Background()
	note := "İade akışı bekliyor"
	if err := s.EnsureWorkItem(ctx, "HOT-1", domain.WorkItemSourceObserved); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.ApplyWorkItemRecord(ctx, "HOT-1", domain.WorkItemRecordPatch{StatusNote: &note}, domain.UpdateSourceAgent, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	message := domain.LoungeMessage{At: time.Now(), Kind: domain.LoungeKindAgent, Nickname: "ajan", Text: "iade testi geçti"}
	if err := s.AddLoungeMessage(ctx, &message); err != nil {
		t.Fatal(err)
	}
	if err := s.SetLoungeDone(ctx, message.ID, time.Now(), "kullanıcı"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.SaveLoungePage(ctx, domain.LoungePageInput{Title: "İade şeması", Content: "uzun içerik"}, "", "ajan", time.Now()); err != nil {
		t.Fatal(err)
	}
	result, err := m.Search(ctx, "iade")
	if err != nil || len(result.Groups) != 4 {
		t.Fatalf("%+v %v", result, err)
	}
	items, lounge, pages := result.Groups[0], result.Groups[1], result.Groups[2]
	if items.Kind != "work_item" || items.Total != 1 || items.Hits[0].ID != "HOT-1" || items.Hits[0].Text != note {
		t.Fatalf("madde = %+v", items)
	}
	if lounge.Total != 1 || lounge.Hits[0].MessageID != message.ID {
		t.Fatalf("meydan = %+v", lounge)
	}
	if pages.Total != 1 || pages.Hits[0].Title != "İade şeması" {
		t.Fatalf("sayfa = %+v", pages)
	}
}
