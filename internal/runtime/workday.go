package runtime

import (
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/agents"
	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/store"
)

const (
	// workPause bundan uzun sessizlik çalışma parçasını böler.
	workPause = 20 * time.Minute
	// watchGap bundan sık çalan hatırlatma tek tek değil "3 dk'da bir" diye gösterilir.
	watchGap = 30 * time.Minute
	// alarmLife Claude Code'un tekrarlayan hatırlatmayı en çok yaşattığı süredir; daha eski sohbetlerde çalacak bir şey kalmaz.
	alarmLife     = 30 * 24 * time.Hour
	daySessionMax = 500
	alarmTitleMax = 90
)

// WorkDay takvimin bir günüdür: hangi ajan ne zaman hangi maddede çalıştı ve hangi hatırlatma ne zaman çalıyor.
type WorkDay struct {
	Date   string     `json:"date"`
	Lanes  []DayLane  `json:"lanes"`
	Alarms []DayAlarm `json:"alarms"`
	// Done o gün biten maddelerdir.
	Done []DoneItem `json:"done"`
	// Week günün haftasıdır, pazartesiden başlar.
	Week []DayCount `json:"week"`
}

type DayLane struct {
	SessionID string     `json:"session_id"`
	Name      string     `json:"name"`
	WorkItem  string     `json:"work_item,omitempty"`
	State     string     `json:"state"`
	Open      bool       `json:"open"`
	Blocks    []DayBlock `json:"blocks"`
}

// DayBlock aralıksız çalışılan bir parçadır; Key en çok çalışılan madde, Others aradaki diğer maddelerdir.
type DayBlock struct {
	Key    string    `json:"key,omitempty"`
	Others []string  `json:"others,omitempty"`
	From   time.Time `json:"from"`
	To     time.Time `json:"to"`
}

// DayAlarm bir ajanın kendine kurduğu hatırlatma ya da maddeye kurulan takip saatidir.
type DayAlarm struct {
	ID        string `json:"id"`
	SessionID string `json:"session_id,omitempty"`
	// Name hatırlatmayı kuran sohbetin adıdır. Open false ise hatırlatma çalmaz: sohbeti kapalıdır ya da takip saatleri duraklatılmıştır.
	Name  string `json:"name,omitempty"`
	Open  bool   `json:"open"`
	Key   string `json:"key,omitempty"`
	Title string `json:"title"`
	Text  string `json:"text"`
	// Times istenen gündeki çalma zamanlarıdır; EveryMinutes doluysa çok sık çaldığı için boştur.
	Times        []time.Time `json:"times"`
	EveryMinutes int         `json:"every_minutes,omitempty"`
	Recurring    bool        `json:"recurring,omitempty"`
	Next         *time.Time  `json:"next,omitempty"`
	// FollowUpID doluysa kayıt bir maddenin takip saatidir.
	FollowUpID int64 `json:"follow_up_id,omitempty"`
	// ReminderID doluysa kayıt kullanıcının kendi hatırlatmasıdır.
	ReminderID int64 `json:"reminder_id,omitempty"`
}

type DayCount struct {
	Date   string `json:"date"`
	Alarms int    `json:"alarms"`
}

// WorkDay day'in takvimini kurar. include verilirse yalnız onun kabul ettiği sohbetler girer.
func (m *Manager) WorkDay(ctx context.Context, day, now time.Time, include func(domain.AgentSession) bool) (WorkDay, error) {
	from := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.Local)
	to, week := from.AddDate(0, 0, 1), from.AddDate(0, 0, -weekdayIndex(from))
	out := WorkDay{Date: from.Format(time.DateOnly), Lanes: []DayLane{}, Alarms: []DayAlarm{}}
	sessions, err := m.store.AgentSessions(ctx, store.AgentSessionFilter{IncludeEnded: true, Limit: daySessionMax})
	if err != nil {
		return out, err
	}
	if out.Done, err = m.doneItems(ctx, from, to); err != nil {
		return out, err
	}
	followUps, err := m.FollowUps(ctx, "")
	if err != nil {
		return out, err
	}
	marks, err := m.store.WorkMarks(ctx, from, to)
	if err != nil {
		return out, err
	}
	checks := map[string]bool{} // takip saatinin kendi kısa sohbetleri: takvimde hatırlatma olarak görünür
	for _, f := range followUps {
		checks[f.RunSession] = f.RunSession != ""
	}
	blocks, isOpen, secrets := workBlocks(marks), m.openSessions(), m.librarySecrets(ctx)
	open := make(map[string]bool, len(sessions))
	for _, session := range sessions {
		open[session.ID] = isOpen(session)
	}
	// Açık sohbetler önce: devam ettirilen sohbet eski dosyanın kopyasını taşır, aynı hatırlatma iki kez sayılmasın.
	slices.SortStableFunc(sessions, func(a, b domain.AgentSession) int {
		if open[a.ID] == open[b.ID] {
			return 0
		}
		if open[a.ID] {
			return -1
		}
		return 1
	})
	counts, seen, shown := [7]int{}, map[string]bool{}, map[string]bool{}
	count := func(times []time.Time) {
		rings := [7]int{}
		for _, at := range times {
			rings[weekdayIndex(at)] = 1
		}
		for i, rang := range rings {
			counts[i] += rang
		}
	}
	for _, session := range sessions {
		if checks[session.ID] {
			continue
		}
		var alarms []agents.Alarm
		if session.LastEventAt.After(week.Add(-alarmLife)) {
			alarms = m.alarms.Read(session.TranscriptPath)
		}
		// Süzgeç veritabanına bakar: gösterilecek bir şeyi olmayan sohbet için sorulmaz.
		if len(alarms) == 0 && len(blocks[session.ID]) == 0 || include != nil && !include(session) {
			continue
		}
		ringing := false
		for _, alarm := range alarms {
			if seen[alarm.ID] {
				continue
			}
			seen[alarm.ID] = true
			times, next := alarm.Between(from, to), alarm.Upcoming(now)
			sample := next
			if len(sample) < 2 {
				sample = times
			}
			entry := DayAlarm{ID: alarm.ID, SessionID: session.ID, Open: open[session.ID], Recurring: alarm.Recurring, Times: times}
			if len(sample) > 1 && sample[1].Sub(sample[0]) < watchGap {
				entry.EveryMinutes, entry.Times = int(sample[1].Sub(sample[0]).Minutes()), nil
			} else {
				count(alarm.Between(week, week.AddDate(0, 0, 7)))
			}
			if len(times) == 0 && len(next) == 0 {
				continue
			}
			if len(next) > 0 {
				entry.Next = &next[0]
			}
			ringing = ringing || len(times) > 0
			entry.Text = agents.RedactText(strings.TrimSpace(alarm.Prompt), secrets)
			entry.Key, entry.Title = domain.WorkItemKeyIn(entry.Text), alarmTitle(entry.Text)
			out.Alarms, shown[session.ID] = append(out.Alarms, entry), true
		}
		if len(blocks[session.ID]) > 0 || ringing {
			out.Lanes = append(out.Lanes, DayLane{SessionID: session.ID, WorkItem: session.WorkItem, State: domain.EffectiveAgentState(session, now), Open: open[session.ID], Blocks: append([]DayBlock{}, blocks[session.ID]...)})
			shown[session.ID] = true
		}
	}
	paused := m.store.FollowUpsPaused(ctx)
	for _, f := range followUps {
		at, waiting := f.NextAt, f.Status == domain.FollowUpWaiting || f.Status == domain.FollowUpRunning
		if !waiting {
			if f.CheckedAt == nil || f.Status == domain.FollowUpCancelled {
				continue
			}
			at = *f.CheckedAt
		}
		once := agents.Alarm{FireAt: at}
		count(once.Between(week, week.AddDate(0, 0, 7)))
		entry := DayAlarm{ID: fmt.Sprintf("takip-%d", f.ID), SessionID: f.SessionID, Open: !paused, Key: f.Key, FollowUpID: f.ID, Title: alarmTitle(f.Question), Text: f.Question, Times: once.Between(from, to)}
		if f.Condition != "" {
			entry.Text = "Koşul: " + f.Condition + "\n" + f.Question
		}
		if waiting {
			entry.Next = &at
		}
		if len(entry.Times) > 0 || entry.Next != nil {
			out.Alarms, shown[f.SessionID] = append(out.Alarms, entry), f.SessionID != ""
		}
	}
	reminders, err := m.store.Reminders(ctx)
	if err != nil {
		return out, err
	}
	for _, r := range reminders {
		once := agents.Alarm{FireAt: r.At}
		count(once.Between(week, week.AddDate(0, 0, 7)))
		entry := DayAlarm{ID: fmt.Sprintf("benim-%d", r.ID), Name: "Sen", Open: true, Key: r.WorkItem, ReminderID: r.ID, Title: r.Text, Text: r.Text, Times: once.Between(from, to)}
		if r.Status == domain.ReminderWaiting {
			entry.Next = &r.At
		}
		if len(entry.Times) > 0 || entry.Next != nil {
			out.Alarms = append(out.Alarms, entry)
		}
	}
	delete(shown, "")
	names, err := m.store.LoungeNames(ctx, slices.Collect(maps.Keys(shown)))
	if err != nil {
		return out, err
	}
	for i := range out.Lanes {
		out.Lanes[i].Name = names[out.Lanes[i].SessionID]
	}
	for i := range out.Alarms {
		if id := out.Alarms[i].SessionID; id != "" {
			out.Alarms[i].Name = names[id]
		}
		if out.Alarms[i].Times == nil {
			out.Alarms[i].Times = []time.Time{}
		}
	}
	slices.SortStableFunc(out.Alarms, func(a, b DayAlarm) int { return alarmOrder(a).Compare(alarmOrder(b)) })
	for i, alarms := range counts {
		out.Week = append(out.Week, DayCount{Date: week.AddDate(0, 0, i).Format(time.DateOnly), Alarms: alarms})
	}
	return out, nil
}

// weekdayIndex pazartesiyi 0 sayar.
func weekdayIndex(at time.Time) int { return (int(at.Weekday()) + 6) % 7 }

func alarmOrder(alarm DayAlarm) time.Time {
	if alarm.Next != nil {
		return *alarm.Next
	}
	if len(alarm.Times) > 0 {
		return alarm.Times[0]
	}
	return time.Time{}
}

// openSessions sohbetin şu an çalıştığını söyleyen işlevi döner: kapalı sohbetin hatırlatması çalmaz.
func (m *Manager) openSessions() func(domain.AgentSession) bool {
	sources := m.chatSources.Load()
	if sources == nil {
		return func(session domain.AgentSession) bool { return session.State != domain.AgentEnded }
	}
	open := m.listOpenChats()
	return func(session domain.AgentSession) bool {
		return slices.ContainsFunc(open, func(c domain.OpenChat) bool { return c.ID == session.ID }) || sources.Running != nil && sources.Running(session.ID)
	}
}

// workBlocks sohbet ve zaman sırasındaki olayları çalışma parçalarına böler. Parça, maddesinden uzun süre söz edilmeyince ya da ajan susunca biter.
func workBlocks(marks []store.WorkMark) map[string][]DayBlock {
	out := map[string][]DayBlock{}
	for start := 0; start < len(marks); {
		// Parça, aralarında workPause'dan uzun boşluk olmayan olaylardır.
		end := start + 1
		for end < len(marks) && marks[end].SessionID == marks[start].SessionID && marks[end].At.Sub(marks[end-1].At) < workPause {
			end++
		}
		id := marks[start].SessionID
		out[id] = append(out[id], splitBlock(marks[start:end])...)
		start = end
	}
	return out
}

// splitBlock kesintisiz çalışmayı ana maddesine göre böler: ana madde workPause boyunca geçmezse yeni parça başlar.
func splitBlock(marks []store.WorkMark) []DayBlock {
	var out []DayBlock
	for len(marks) > 0 {
		main, last, cut := "", marks[0].At, len(marks)
		for i, mark := range marks {
			if main == "" {
				main = mark.Key
			}
			if mark.Key == main {
				last = mark.At
			} else if mark.Key != "" && mark.At.Sub(last) >= workPause {
				cut = i
				for cut > 0 && marks[cut-1].Key != main {
					cut--
				}
				break
			}
		}
		out = append(out, blockOf(marks[:cut]))
		marks = marks[cut:]
	}
	return out
}

func blockOf(marks []store.WorkMark) DayBlock {
	counts, keys := map[string]int{}, []string{}
	for _, mark := range marks {
		if mark.Key != "" && counts[mark.Key] == 0 {
			keys = append(keys, mark.Key)
		}
		counts[mark.Key]++
	}
	slices.SortStableFunc(keys, func(a, b string) int { return counts[b] - counts[a] })
	block := DayBlock{From: marks[0].At, To: marks[len(marks)-1].At}
	if len(keys) > 0 {
		block.Key, block.Others = keys[0], keys[1:]
	}
	return block
}

var (
	alarmAside = regexp.MustCompile(`\s*\([^()]*\)`)
	alarmStop  = regexp.MustCompile(`[.:;?!](\s|$)`)
)

// alarmTitle ajana yazılmış uzun talimatın takvimde gösterilen kısa adıdır: ilk cümlesi, parantezleri atılmış hâliyle.
func alarmTitle(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	line = alarmAside.ReplaceAllString(line, "")
	if stop := alarmStop.FindStringIndex(line); stop != nil {
		line = line[:stop[0]+1]
	}
	return cutRunes(strings.TrimRight(line, ".:; "), alarmTitleMax)
}
