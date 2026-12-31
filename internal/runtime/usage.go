package runtime

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/agentshell/agentshell/internal/agents"
	"github.com/agentshell/agentshell/internal/chat"
	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/store"
)

const (
	// usageProbeAfter'dan eski okuması olan ve arada kullanılan hesap yoklanır.
	usageProbeAfter = 30 * time.Minute
	usageSourcesMax = 50
	usageNameMax    = 100
)

// ErrUsageReport bildirim eksik ya da bozuktur.
var ErrUsageReport = errors.New("kullanım bildirimi geçersiz: flow zorunlu, adlar en çok 100 karakter")

// UsageProbe hesabın (claude ayar klasörü) limitlerini küçük bir çağrıyla öğrenir.
type UsageProbe func(ctx context.Context, account string) (*domain.Limits, error)

type usageState struct {
	mu sync.Mutex // limit kaydını oku, değiştir, yaz; usedAt ve triedAt
	// usedAt hesabın bildirdiği son kullanım, chatAt hesabı bilinmeyen sohbetlerinkidir.
	usedAt, triedAt map[string]time.Time
	chatAt          atomic.Int64
	scanning        atomic.Bool
	account         string
	probe           UsageProbe
	stop            func()
}

func (u *usageState) chatUsedAt(at time.Time) {
	if unix := at.Unix(); unix > u.chatAt.Load() {
		u.chatAt.Store(unix) // tek yazan tarayıcıdır
	}
}

// Scanning ilk tarama sürüyor mu.
func (m *Manager) Scanning() bool { return m.usage.scanning.Load() }

// ReportUsage `agentshell ask`in bildirdiği kullanımdır.
func (m *Manager) ReportUsage(ctx context.Context, report domain.UsageReport) error {
	if report.Flow = strings.TrimSpace(report.Flow); report.Flow == "" || len([]rune(report.Flow)) > usageNameMax || len([]rune(report.Step)) > usageNameMax {
		return ErrUsageReport
	}
	return m.recordUsage(ctx, domain.UsageFlow, report.Flow, report.Step, report)
}

func (m *Manager) recordUsage(ctx context.Context, source, id, step string, report domain.UsageReport) error {
	now := time.Now()
	account := report.Account
	if info, err := os.Stat(account); !filepath.IsAbs(account) || err != nil || !info.IsDir() {
		account = ""
	} else {
		account = filepath.Clean(account)
	}
	var rows []store.UsageRow
	main := 0
	for model, u := range report.Models {
		if u.Cost < 0 || len(model) > usageNameMax {
			return ErrUsageReport
		}
		rows = append(rows, store.UsageRow{Hour: now.Unix() - now.Unix()%3600, Source: source, SourceID: id, Step: step, Model: domain.CanonicalModel(model), Account: account,
			Input: u.Input, CacheWrite: u.CacheWrite, CacheRead: u.CacheRead, Output: u.Output, Cost: u.Cost})
		if u.Cost > rows[main].Cost {
			main = len(rows) - 1
		}
	}
	if len(rows) > 0 {
		rows[main].Calls = 1 // çağrı en çok harcayan modele sayılır
		if err := m.store.AddUsage(ctx, rows); err != nil {
			return err
		}
	}
	if account == "" {
		return nil
	}
	m.usage.mu.Lock()
	if m.usage.usedAt == nil {
		m.usage.usedAt = map[string]time.Time{}
	}
	m.usage.usedAt[account] = now
	m.usage.mu.Unlock()
	if report.Limits == nil {
		return nil
	}
	return m.saveLimits(ctx, account, *report.Limits, now)
}

type toldLimit struct {
	ResetsAt time.Time `json:"resets_at"`
	Level    int       `json:"level"`
}

// limitData usage_limits.data sütunudur.
type limitData struct {
	Name string `json:"name"`
	domain.Limits
	Told map[string]toldLimit `json:"told,omitempty"`
}

// saveLimits okumayı yazar ve %80 ya da %95'i yeni geçen pencereyi bir kez bildirir.
func (m *Manager) saveLimits(ctx context.Context, account string, limits domain.Limits, now time.Time) error {
	m.usage.mu.Lock()
	defer m.usage.mu.Unlock()
	record, err := m.store.UsageLimit(ctx, account)
	if err != nil {
		return err
	}
	var data limitData
	_ = json.Unmarshal([]byte(record.Data), &data)
	data.Name = chat.AccountName(account)
	data.FiveHour, data.SevenDay = cmp.Or(limits.FiveHour, data.FiveHour), cmp.Or(limits.SevenDay, data.SevenDay)
	if data.Told == nil {
		data.Told = map[string]toldLimit{}
	}
	var notices [][2]string
	for _, w := range []struct {
		key, name string
		window    *domain.LimitWindow
	}{{"five_hour", "5 saatlik", limits.FiveHour}, {"seven_day", "haftalık", limits.SevenDay}} {
		if w.window == nil {
			continue
		}
		level := 0
		if w.window.Used >= 0.95 {
			level = 95
		} else if w.window.Used >= 0.80 {
			level = 80
		}
		if told := data.Told[w.key]; level == 0 || (told.ResetsAt.Equal(w.window.ResetsAt) && told.Level >= level) {
			continue
		}
		data.Told[w.key] = toldLimit{ResetsAt: w.window.ResetsAt, Level: level}
		notices = append(notices, [2]string{fmt.Sprintf("Claude limiti: %%%d geçildi", level),
			fmt.Sprintf("%s hesabında %s limit %%%.0f dolu, %s'de sıfırlanır.", data.Name, w.name, w.window.Used*100, w.window.ResetsAt.Local().Format("02.01 15:04"))})
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	if err = m.store.SaveUsageLimit(ctx, store.UsageLimit{Account: account, Data: string(raw), At: now}); err != nil {
		return err
	}
	for _, n := range notices {
		m.notifyUser(n[0], n[1], "/usage")
	}
	return nil
}

// probeLimits son okumasından beri kullanılan ve yarım saattir okunmayan hesapları yoklar. Sunucunun kendi hesabı hiç okunmamışsa da yoklanır.
func (m *Manager) probeLimits(ctx context.Context, now time.Time) {
	if m.usage.probe == nil {
		return
	}
	records, err := m.store.UsageLimits(ctx)
	if err != nil {
		return
	}
	read := map[string]time.Time{m.usage.account: {}}
	for _, record := range records {
		read[record.Account] = record.At
	}
	for account, at := range read {
		m.usage.mu.Lock()
		used := m.usage.usedAt[account]
		if chatAt := time.Unix(m.usage.chatAt.Load(), 0); m.usage.chatAt.Load() > 0 && chatAt.After(used) {
			used = chatAt
		}
		due := used.After(at) && now.Sub(at) >= usageProbeAfter && now.Sub(m.usage.triedAt[account]) >= usageProbeAfter
		// Silinmiş hesap klasörü yoklanmaz: claude onu yeniden oluştururdu.
		if info, statErr := os.Stat(account); due && statErr == nil && info.IsDir() {
			if m.usage.triedAt == nil {
				m.usage.triedAt = map[string]time.Time{}
			}
			m.usage.triedAt[account] = now
		} else {
			due = false
		}
		m.usage.mu.Unlock()
		if !due {
			continue
		}
		if limits, err := m.usage.probe(ctx, account); err == nil && limits != nil {
			_ = m.saveLimits(ctx, account, *limits, time.Now())
		}
	}
}

type usageSum struct {
	cost   float64
	calls  int
	models map[string]float64
}

func (s *usageSum) add(model string, cost float64, calls int) {
	if s.models == nil {
		s.models = map[string]float64{}
	}
	s.cost, s.calls = s.cost+cost, s.calls+calls
	s.models[model] += cost
}

// shares modellerin bu satırın içindeki oranlarıdır.
func (s *usageSum) shares() map[string]float64 {
	out := map[string]float64{}
	for model, cost := range s.models {
		out[model] = part(cost, s.cost)
	}
	return out
}

func (s *usageSum) mainModel() string {
	best := ""
	for model, cost := range s.models {
		if best == "" || cost > s.models[best] || (cost == s.models[best] && model < best) {
			best = model
		}
	}
	return best
}

func part(cost, total float64) float64 {
	if total <= 0 {
		return 0
	}
	return cost / total
}

type sourceSum struct {
	source, id string
	usageSum
	steps map[string]*usageSum
}

// Usage son days günün (bugün dahil) kullanımıdır; days 1 ise bugünün saatleri.
func (m *Manager) Usage(ctx context.Context, days int, now time.Time) (domain.Usage, error) {
	now = now.Local()
	since := time.Date(now.Year(), now.Month(), now.Day()-days+1, 0, 0, 0, 0, now.Location())
	out := domain.Usage{Since: since, Limits: []domain.AccountLimits{}, Models: []domain.UsageModel{}, Days: []domain.UsageDay{}, Sources: []domain.UsageSource{}, Scanning: m.Scanning()}
	records, err := m.store.UsageLimits(ctx)
	if err != nil {
		return out, err
	}
	for _, record := range records {
		var data limitData
		if json.Unmarshal([]byte(record.Data), &data) == nil {
			out.Limits = append(out.Limits, domain.AccountLimits{Account: data.Name, At: record.At, Limits: data.Limits})
		}
	}
	rows, err := m.store.UsageSince(ctx, since)
	if err != nil {
		return out, err
	}
	layout := "2006-01-02"
	var labels []string
	if days == 1 {
		layout = "2006-01-02T15"
		for at := since; !at.After(now); at = at.Add(time.Hour) {
			labels = append(labels, at.Format(layout))
		}
	} else {
		for i := range days {
			labels = append(labels, since.AddDate(0, 0, i).Format(layout))
		}
	}
	var total usageSum
	perDay := map[string]*usageSum{}
	for _, label := range labels {
		perDay[label] = &usageSum{}
	}
	bySource := map[[2]string]*sourceSum{}
	for _, r := range rows {
		total.add(r.Model, r.Cost, r.Calls)
		if day := perDay[time.Unix(r.Hour, 0).In(now.Location()).Format(layout)]; day != nil {
			day.add(r.Model, r.Cost, r.Calls)
		}
		key := [2]string{r.Source, r.SourceID}
		source := bySource[key]
		if source == nil {
			source = &sourceSum{source: r.Source, id: r.SourceID, steps: map[string]*usageSum{}}
			bySource[key] = source
		}
		source.add(r.Model, r.Cost, r.Calls)
		// Sohbette step yardımcı ajan dosyasıdır, adım değildir.
		if r.Source != domain.UsageChat && r.Step != "" {
			if source.steps[r.Step] == nil {
				source.steps[r.Step] = &usageSum{}
			}
			source.steps[r.Step].add(r.Model, r.Cost, r.Calls)
		}
	}
	for _, label := range labels {
		out.Days = append(out.Days, domain.UsageDay{Day: label, Cost: perDay[label].cost, Models: perDay[label].shares()})
	}
	for model, cost := range total.models {
		out.Models = append(out.Models, domain.UsageModel{ID: model, Name: domain.ModelName(model), Share: part(cost, total.cost)})
	}
	slices.SortFunc(out.Models, func(a, b domain.UsageModel) int {
		return cmp.Or(cmp.Compare(b.Share, a.Share), cmp.Compare(a.ID, b.ID))
	})
	sources := make([]*sourceSum, 0, len(bySource))
	for _, source := range bySource {
		sources = append(sources, source)
	}
	slices.SortFunc(sources, func(a, b *sourceSum) int {
		return cmp.Or(cmp.Compare(b.cost, a.cost), cmp.Compare(a.source, b.source), cmp.Compare(a.id, b.id))
	})
	var rest usageSum
	if len(sources) > usageSourcesMax {
		for _, source := range sources[usageSourcesMax:] {
			for model, cost := range source.models {
				rest.add(model, cost, 0)
			}
			rest.calls += source.calls
		}
		sources = sources[:usageSourcesMax]
	}
	flows, err := m.Flows(ctx)
	if err != nil {
		return out, err
	}
	for _, source := range sources {
		out.Sources = append(out.Sources, m.usageSource(ctx, source, total.cost, flows))
	}
	if rest.models != nil {
		out.Sources = append(out.Sources, domain.UsageSource{Source: domain.UsageOther, Title: "Diğer", Share: part(rest.cost, total.cost), Calls: rest.calls, Models: rest.shares(), Steps: []domain.UsageStep{}})
	}
	return out, nil
}

func (m *Manager) usageSource(ctx context.Context, sum *sourceSum, total float64, flows []domain.Flow) domain.UsageSource {
	out := domain.UsageSource{Source: sum.source, ID: sum.id, Title: sum.id, Share: part(sum.cost, total), Calls: sum.calls, Models: sum.shares(), Steps: []domain.UsageStep{}}
	flowName := sum.id
	switch sum.source {
	case domain.UsageChat:
		out.Title = m.chatTitle(ctx, sum.id)
	case domain.UsageCheck:
		flowName = followUpFlow
		if sum.id == "" {
			out.Title = "Takip koşulları"
		} else if item, err := m.store.WorkItem(ctx, sum.id); err == nil && item.Title != "" {
			out.Title = sum.id + " " + item.Title
		}
	}
	var flow domain.Flow
	if i := slices.IndexFunc(flows, func(f domain.Flow) bool { return f.Name == flowName }); i >= 0 && sum.source != domain.UsageChat {
		flow = flows[i]
		if sum.source == domain.UsageFlow {
			out.Title = flow.Title
		}
	}
	for id, step := range sum.steps {
		title := id
		if i := slices.IndexFunc(flow.Steps, func(s domain.FlowStep) bool { return s.ID == id }); i >= 0 {
			title = flow.Steps[i].Title
		}
		out.Steps = append(out.Steps, domain.UsageStep{ID: id, Title: title, Model: step.mainModel(), Share: part(step.cost, total), Calls: step.calls})
	}
	slices.SortFunc(out.Steps, func(a, b domain.UsageStep) int { return cmp.Or(cmp.Compare(b.Share, a.Share), cmp.Compare(a.ID, b.ID)) })
	return out
}

// chatTitle sohbetin panelde görünen adıdır.
func (m *Manager) chatTitle(ctx context.Context, sessionID string) string {
	title, path := m.store.ChatTitle(ctx, sessionID)
	if title == "" && path != "" {
		title, _, _ = agents.ReadTranscriptFacts(path)
	}
	if title == "" {
		title = "Sohbet " + sessionID[:min(8, len(sessionID))]
	}
	return title
}
