package runtime

import (
	"context"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

const (
	reminderTick = 5 * time.Second
	// ReminderURL hatırlatma bildirimine tıklanınca açılan sayfadır: takvimde "Senden beklenen"in içinde durur.
	ReminderURL = "/work-items?view=day"
)

// AddReminder kullanıcının kendi hatırlatmasını kurar.
func (m *Manager) AddReminder(ctx context.Context, text string, at time.Time) (domain.Reminder, error) {
	r, err := domain.NormalizeReminder(text, at, time.Now())
	if err != nil {
		return r, err
	}
	if err = m.store.AddReminder(ctx, &r); err == nil {
		m.publishLounge(0)
	}
	return r, err
}

// CloseReminder hatırlatmayı kapatır: çalmışsa görülmüştür, çalmamışsa vazgeçilmiştir.
func (m *Manager) CloseReminder(ctx context.Context, id int64) error {
	return m.moveReminder(ctx, id, domain.ReminderDone, time.Time{})
}

// SnoozeReminder hatırlatmayı at zamanına yeniden kurar.
func (m *Manager) SnoozeReminder(ctx context.Context, id int64, at time.Time) error {
	if err := domain.CheckReminderTime(at, time.Now()); err != nil {
		return err
	}
	return m.moveReminder(ctx, id, domain.ReminderWaiting, at)
}

func (m *Manager) moveReminder(ctx context.Context, id int64, status string, at time.Time) error {
	err := m.store.MoveReminder(ctx, id, status, at)
	if err == nil {
		m.publishLounge(0)
	}
	return err
}

// watchReminders zamanı gelen hatırlatmaları çalar. AgentShell ya da Mac kapalıyken kaçanlar açılınca çalar.
func (m *Manager) watchReminders() {
	ticker := time.NewTicker(reminderTick)
	defer ticker.Stop()
	for {
		select {
		case <-m.ctx.Done():
			return
		case <-ticker.C:
			m.ringReminders(m.ctx, time.Now())
		}
	}
}

func (m *Manager) ringReminders(ctx context.Context, now time.Time) {
	rung, err := m.store.RingReminders(ctx, now)
	if err != nil || len(rung) == 0 {
		return
	}
	for _, r := range rung {
		m.notifyUser("Hatırlatma "+r.At.Local().Format("15:04"), r.Text, ReminderURL)
	}
	m.publishLounge(0)
}
