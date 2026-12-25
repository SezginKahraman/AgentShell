package runtime

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/workitems"
)

// Özet hafta içi sabah ve akşam birer kez bildirilir. Mac o saatte kapalıysa pencere bitene kadar açılınca bildirilir. Panelin kartı aynı saatlerde görünür
// (web/src/digest.tsx).
const (
	digestTick   = time.Minute
	morningStart = 9 * time.Hour
	morningEnd   = 12 * time.Hour
	eveningStart = 18 * time.Hour
	eveningEnd   = 22 * time.Hour
	// replyUncollectedAfter onaylanan kartın Slack ajanınca alınmadığı sayılan süredir (web/src/loungeReplies.tsx UNCOLLECTED_MS).
	replyUncollectedAfter = 2 * time.Minute
)

// DoneItem o gün biten bir maddedir: Jira'da kapanan ya da canlıya çıkan.
type DoneItem struct {
	Key   string    `json:"key"`
	Title string    `json:"title,omitempty"`
	At    time.Time `json:"at"`
	What  string    `json:"what"`
}

// doneItems [from, to) aralığında biten maddelerdir. Yalnız kaydı tutulan maddeler ve onların alt maddeleri girer: kapandığı görülen başka ekip işi sayılmaz.
func (m *Manager) doneItems(ctx context.Context, from, to time.Time) ([]DoneItem, error) {
	items, err := m.store.DoneCandidates(ctx)
	if err != nil {
		return nil, err
	}
	moves, err := m.store.DayTransitions(ctx, from, to)
	if err != nil {
		return nil, err
	}
	byKey := make(map[string]domain.WorkItem, len(items))
	for _, item := range items {
		byKey[item.Key] = item
	}
	ours := func(item domain.WorkItem) bool {
		return !item.Hidden && (workitems.IsRecordItem(item) || workitems.IsRecordItem(byKey[item.ParentKey]))
	}
	phases, done := m.store.WorkItemPhaseMap(ctx), map[string]DoneItem{}
	for _, move := range moves {
		item, known := byKey[move.Key]
		if known && ours(item) && phases.PhaseOf(move.ToStatus, "") == workitems.PhaseLive {
			done[move.Key] = DoneItem{Key: move.Key, Title: item.Title, At: move.At, What: "Jira " + move.ToStatus}
		} else {
			delete(done, move.Key) // sonradan geri açılmış
		}
	}
	for _, item := range items {
		live, ok := workitems.ParseExplicitDate(item.LiveAtExplicit, time.Local)
		if _, listed := done[item.Key]; ok && !listed && ours(item) && !live.Before(from) && live.Before(to) {
			done[item.Key] = DoneItem{Key: item.Key, Title: item.Title, At: live, What: "Canlıya çıktı"}
		}
	}
	out := make([]DoneItem, 0, len(done))
	for _, item := range done {
		out = append(out, item)
	}
	slices.SortFunc(out, func(a, b DoneItem) int {
		if c := a.At.Compare(b.At); c != 0 {
			return c
		}
		return strings.Compare(a.Key, b.Key)
	})
	return out, nil
}

// userTurns kullanıcının sırasını bekleyen şeylerin sayısıdır (web/src/waiting.ts asksOf ile aynı liste).
func (m *Manager) userTurns(ctx context.Context) (int, error) {
	members, err := m.LoungeMembers(ctx)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, member := range members {
		if member.State == domain.AgentNeedsApproval {
			count++
		}
	}
	questions, err := m.store.OpenQuestions(ctx)
	if err != nil {
		return 0, err
	}
	now := time.Now()
	replies, err := m.store.Replies(ctx, now)
	if err != nil {
		return 0, err
	}
	followUps, err := m.FollowUps(ctx, "")
	if err != nil {
		return 0, err
	}
	reminders, err := m.store.Reminders(ctx)
	if err != nil {
		return 0, err
	}
	count += len(questions)
	for _, reply := range replies {
		if replyNeedsUser(reply, now) {
			count++
		}
	}
	for _, f := range followUps {
		if f.Status == domain.FollowUpNeedsUser {
			count++
		}
	}
	for _, r := range reminders {
		if r.Status == domain.ReminderDue {
			count++
		}
	}
	return count, nil
}

// replyNeedsUser kartta sıranın kullanıcıda olduğunu söyler: onay bekliyor, gönderilemedi ya da onaylandığı hâlde yolda takıldı.
func replyNeedsUser(r domain.LoungeReply, now time.Time) bool {
	age := now.Sub(r.UpdatedAt)
	switch r.Status {
	case domain.ReplyReady, domain.ReplyFailed:
		return true
	case domain.ReplySending:
		return age > ReplyStuckAfter
	case domain.ReplyApproved:
		return age > replyUncollectedAfter
	}
	return false
}

// digestSlot now anında gösterilecek özettir: morning, evening ya da boş.
func digestSlot(now time.Time) string {
	if day := now.Weekday(); day == time.Saturday || day == time.Sunday {
		return ""
	}
	clock := time.Duration(now.Hour())*time.Hour + time.Duration(now.Minute())*time.Minute
	switch {
	case clock >= morningStart && clock < morningEnd:
		return "morning"
	case clock >= eveningStart && clock < eveningEnd:
		return "evening"
	}
	return ""
}

func (m *Manager) watchDigest() {
	ticker := time.NewTicker(digestTick)
	defer ticker.Stop()
	for {
		select {
		case <-m.ctx.Done():
			return
		case <-ticker.C:
			m.sendDigest(m.ctx, time.Now())
		}
	}
}

// sendDigest zamanı gelen özeti bir kez bildirir; söyleyecek bir şey yoksa sessiz kalır.
func (m *Manager) sendDigest(ctx context.Context, now time.Time) {
	slot := digestSlot(now)
	name := now.Format(time.DateOnly) + " " + slot
	if slot == "" || m.store.DigestSent(ctx) == name {
		return
	}
	title, text, err := m.digest(ctx, slot, now)
	if err != nil || m.store.SetDigestSent(ctx, name) != nil || text == "" {
		return
	}
	m.notifyUser(title, text, "/lounge")
}

func (m *Manager) digest(ctx context.Context, slot string, now time.Time) (title, text string, err error) {
	turns, err := m.userTurns(ctx)
	if err != nil {
		return "", "", err
	}
	day, err := m.WorkDay(ctx, now, now, nil)
	if err != nil {
		return "", "", err
	}
	var parts []string
	if slot == "evening" && len(day.Done) > 0 {
		keys := make([]string, len(day.Done))
		for i, item := range day.Done {
			keys[i] = item.Key
		}
		parts = append(parts, fmt.Sprintf("Bugün biten %d: %s.", len(keys), strings.Join(keys, ", ")))
	}
	if turns > 0 {
		parts = append(parts, fmt.Sprintf("Seni bekleyen %d konu var.", turns))
	}
	if slot == "morning" {
		if rings := ringsLeft(day.Alarms, now); rings > 0 {
			parts = append(parts, fmt.Sprintf("Bugün %d hatırlatma çalacak.", rings))
		}
		return "Günün başı", strings.Join(parts, " "), nil
	}
	return "Günün sonu", strings.Join(parts, " "), nil
}

// ringsLeft bugün daha çalacak hatırlatmaların sayısıdır; sık çalan nöbetler ve çalmayacaklar sayılmaz.
func ringsLeft(alarms []DayAlarm, now time.Time) int {
	count := 0
	for _, alarm := range alarms {
		if alarm.Open && slices.ContainsFunc(alarm.Times, func(at time.Time) bool { return at.After(now) }) {
			count++
		}
	}
	return count
}
