package runtime

import (
	"context"
	"net/url"
	"os/exec"
	"runtime"
	"sync"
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

// Notice kullanıcıya gösterilecek bildirimdir. URL tıklanınca panelde açılacak yoldur (ör. /lounge?reply=34).
type Notice struct {
	Title string `json:"title"`
	Text  string `json:"text"`
	URL   string `json:"url"`
}

// Bildirimi gösterebilen yerler, öncelik sırasıyla: Mac uygulaması, izin verilmiş panel sekmesi. İkisi de yoksa osascript kullanılır.
const (
	NotifierApp = "app"
	NotifierWeb = "web"
)

// noticeMax gösterene giden metnin sınırıdır; osascriptNoticeMax tıklanınca açılamayan sistem bildirimininkidir.
const (
	noticeMax          = 1000
	osascriptNoticeMax = 160
)

// notifiers bağlı olan bildirim göstericileridir.
type notifiers struct {
	mu   sync.Mutex
	subs map[chan Notice]string
}

// SubscribeNotices kind türünde bir gösterici bağlar. Bildirim Slack taslağı taşıyabilir: çağıran, isteğin panelden geldiğini denetlemiş olmalıdır.
func (m *Manager) SubscribeNotices(kind string) (<-chan Notice, func()) {
	ch := make(chan Notice, 16)
	m.notifiers.mu.Lock()
	defer m.notifiers.mu.Unlock()
	if m.notifiers.subs == nil {
		m.notifiers.subs = map[chan Notice]string{}
	}
	m.notifiers.subs[ch] = kind
	return ch, func() {
		m.notifiers.mu.Lock()
		defer m.notifiers.mu.Unlock()
		delete(m.notifiers.subs, ch)
	}
}

// offer bildirimi en öncelikli türdeki bütün göstericilere verir; alan yoksa false döner. Aynı bildirimi iki tür birden göstermez.
func (n *notifiers) offer(notice Notice) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, kind := range []string{NotifierApp, NotifierWeb} {
		taken := false
		for ch, have := range n.subs {
			if have != kind {
				continue
			}
			select {
			case ch <- notice:
				taken = true
			default: // tıkalı gösterici: sıradaki denensin
			}
		}
		if taken {
			return true
		}
	}
	return false
}

func cutNotice(text string, limit int) string {
	if runes := []rune(text); len(runes) > limit {
		return string(runes[:limit-1]) + "…"
	}
	return text
}

// notifyUser ayar açıksa bildirimi gösterir; beklemez, hata önemsizdir.
func (m *Manager) notifyUser(title, text, path string) {
	if !m.store.MacNotifications(context.Background()) {
		return
	}
	notice := Notice{Title: title, Text: cutNotice(text, noticeMax), URL: path}
	if m.notifiers.offer(notice) {
		return
	}
	if m.cfg.Notify != nil {
		m.cfg.Notify(notice)
		return
	}
	if runtime.GOOS != "darwin" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(m.ctx, 10*time.Second)
		defer cancel()
		_ = exec.CommandContext(ctx, "/usr/bin/osascript", "-e", notifyScript, "--", title, cutNotice(text, osascriptNoticeMax)).Run()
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
		m.notifyUser(member.Nickname+" onayını bekliyor", firstOf(member.WorkItem, member.Repo, "Sohbetini aç"), "/agents/"+url.PathEscape(member.SessionID))
	}
}
