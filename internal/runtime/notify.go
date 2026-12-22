package runtime

import (
	"context"
	"os/exec"
	"runtime"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

const (
	approvalNotifyAfter = 2 * time.Minute
	notifyEvery         = 30 * time.Second
)

// notifyScript metinleri bağımsız değişken olarak alır: içerik AppleScript koduna karışmaz.
const notifyScript = `on run argv
display notification (item 2 of argv) with title "AgentShell" subtitle (item 1 of argv)
end run`

// notifyUser ayar açıksa macOS bildirimi gösterir; beklemez, hata önemsizdir.
func (m *Manager) notifyUser(title, text string) {
	if !m.store.MacNotifications(context.Background()) {
		return
	}
	if runes := []rune(text); len(runes) > 160 {
		text = string(runes[:159]) + "…"
	}
	if m.cfg.Notify != nil {
		m.cfg.Notify(title, text)
		return
	}
	if runtime.GOOS != "darwin" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(m.ctx, 10*time.Second)
		defer cancel()
		_ = exec.CommandContext(ctx, "/usr/bin/osascript", "-e", notifyScript, "--", title, text).Run()
	}()
}

// watchApprovals onayı iki dakikadır bekleyen sohbeti bir kez bildirir (hemen verilen onaylar için bildirim çıkmaz).
func (m *Manager) watchApprovals() {
	ticker := time.NewTicker(notifyEvery)
	defer ticker.Stop()
	told := map[string]time.Time{}
	for {
		select {
		case <-m.ctx.Done():
			return
		case <-ticker.C:
			_ = m.store.PruneReplies(m.ctx, time.Now())
			m.notifyApprovals(told, time.Now())
		}
	}
}

func (m *Manager) notifyApprovals(told map[string]time.Time, now time.Time) {
	if !m.store.MacNotifications(m.ctx) {
		return
	}
	members, err := m.LoungeMembers(m.ctx)
	if err != nil {
		return
	}
	for _, member := range members {
		if member.State != domain.AgentNeedsApproval || now.Sub(member.StateSince) < approvalNotifyAfter || told[member.SessionID].Equal(member.StateSince) {
			continue
		}
		told[member.SessionID] = member.StateSince
		m.notifyUser(member.Nickname+" onayını bekliyor", firstOf(member.WorkItem, member.Repo, "Sohbetini aç"))
	}
}
