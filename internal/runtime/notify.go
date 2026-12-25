package runtime

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/agentshell/agentshell/internal/agents"
	"github.com/agentshell/agentshell/internal/domain"
)

const (
	approvalNotifyAfter = 2 * time.Minute
	notifyEvery         = 30 * time.Second
)

// notifyScript metinleri bağımsız değişken olarak alır: içerik AppleScript koduna karışmaz. macOS bu bildirimi Script Editor'ın sayar, tıklanınca onu açar ve
// bu değiştirilemez; başlık bu yüzden nereye bakılacağını söyler.
const notifyScript = `on run argv
display notification (item 2 of argv) with title "AgentShell · panelden aç" subtitle (item 1 of argv)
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

// HasNotifier bildirime tıklanınca paneli açabilen bir gösterici (Mac uygulaması ya da izinli sekme) bağlı mı.
func (m *Manager) HasNotifier() bool {
	m.notifiers.mu.Lock()
	defer m.notifiers.mu.Unlock()
	return len(m.notifiers.subs) > 0
}

// offer bildirimi en öncelikli türdeki bütün göstericilere verir ve o türü döner; alan yoksa boş döner. Aynı bildirimi iki tür birden göstermez.
func (n *notifiers) offer(notice Notice) string {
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
			return kind
		}
	}
	return ""
}

func cutNotice(text string, limit int) string {
	if runes := []rune(text); len(runes) > limit {
		return string(runes[:limit-1]) + "…"
	}
	return text
}

// ErrNoticesOff bildirim ayarının kapalı olduğunu söyler.
var ErrNoticesOff = errors.New("bildirimler kapalı: Meydan'da Bildirim kutusunu işaretle")

// TryNotice deneme bildirimi gönderir ve kimin gösterdiğini döner: app, web ya da system. Tıklanınca Meydan'daki son konuşma açılır; otomatik
// satırlar seçilmez, çoğu sohbette görünmez.
func (m *Manager) TryNotice(ctx context.Context) (string, error) {
	if !m.store.MacNotifications(ctx) {
		return "", errors.Join(ErrLoungeInvalid, ErrNoticesOff)
	}
	path := "/lounge"
	if last, err := m.store.LoungeMessages(ctx, 0, 100); err == nil {
		for _, msg := range last {
			if msg.Kind != domain.LoungeKindEvent {
				path = fmt.Sprintf("/lounge?message=%d", msg.ID)
			}
		}
	}
	return m.notifyUser("Deneme bildirimi", "Tıklayınca Meydan'daki son mesaj açılmalı.", path), nil
}

// NotifyMessage bir ajanın Meydan'a yazdığı mesajı kullanıcıya bildirim olarak da gösterir; tıklanınca o mesaj açılır. Kimin gösterdiğini döner.
func (m *Manager) NotifyMessage(ctx context.Context, title string, msg domain.LoungeMessage) string {
	title = agents.RedactText(title, m.librarySecrets(ctx))
	return m.notifyUser(title, strings.TrimPrefix(msg.Text, title+"\n"), fmt.Sprintf("/lounge?message=%d", msg.ID))
}

// notifyUser ayar açıksa bildirimi gösterir ve kimin gösterdiğini döner; beklemez, hata önemsizdir.
func (m *Manager) notifyUser(title, text, path string) string {
	if !m.store.MacNotifications(context.Background()) {
		return ""
	}
	notice := Notice{Title: title, Text: cutNotice(text, noticeMax), URL: path}
	if kind := m.notifiers.offer(notice); kind != "" {
		return kind
	}
	if m.cfg.Notify != nil {
		m.cfg.Notify(notice)
		return "system"
	}
	if runtime.GOOS != "darwin" {
		return ""
	}
	go func() {
		ctx, cancel := context.WithTimeout(m.ctx, 10*time.Second)
		defer cancel()
		_ = exec.CommandContext(ctx, "/usr/bin/osascript", "-e", notifyScript, "--", title, cutNotice(text, osascriptNoticeMax)).Run()
	}()
	return "system"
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
		path := "/agents/" + url.PathEscape(member.SessionID)
		if member.Approval != nil && len(member.Approval.Requests) > 0 {
			path = "/lounge" // izin orada verilir
		}
		m.notifyUser(member.Nickname+" onayını bekliyor", firstOf(member.WorkItem, member.Repo, "Sohbetini aç"), path)
	}
}
