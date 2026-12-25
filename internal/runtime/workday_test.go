package runtime

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/store"
)

func TestWorkBlocksFollowTheMainItem(t *testing.T) {
	start := time.Date(2026, 12, 25, 9, 0, 0, 0, time.Local)
	mark := func(session, key string, minutes int) store.WorkMark {
		return store.WorkMark{SessionID: session, Key: key, At: start.Add(time.Duration(minutes) * time.Minute)}
	}
	marks := []store.WorkMark{
		mark("s1", "HOT-1", 0), mark("s1", "HOT-1", 5), mark("s1", "HOT-2", 8), mark("s1", "", 9), mark("s1", "HOT-1", 12),
		mark("s1", "HOT-1", 60),                                                   // uzun ara: yeni parça
		mark("s1", "HOT-2", 65), mark("s1", "HOT-2", 75), mark("s1", "HOT-2", 85), // HOT-1 bir daha geçmiyor: iş değişti
		mark("s2", "", 0),
	}
	got := ""
	for _, id := range []string{"s1", "s2"} {
		for _, block := range workBlocks(marks)[id] {
			got += fmt.Sprintf("%s %s-%s %s%v\n", id, block.From.Format("15:04"), block.To.Format("15:04"), block.Key, block.Others)
		}
	}
	want := "s1 09:00-09:12 HOT-1[HOT-2]\ns1 10:00-10:00 HOT-1[]\ns1 10:05-10:25 HOT-2[]\ns2 09:00-09:00 []\n"
	if got != want {
		t.Fatalf("parçalar:\n%s\nbeklenen:\n%s", got, want)
	}
}

func TestAlarmTitleIsTheFirstPhrase(t *testing.T) {
	for text, want := range map[string]string{
		"HOT-1 saatlik takip (kullanıcı istedi: \"bak\"). Salt okuma ile şunlara bak": "HOT-1 saatlik takip",
		"v17.0.5 canlı takibi (salt okuma; HOT-1). Build'e bak":                       "v17.0.5 canlı takibi",
		"HOT-1 yedek hatırlatma: 11:05 kontrolüne bak":                                "HOT-1 yedek hatırlatma",
		"Tek satır, noktasız": "Tek satır, noktasız",
	} {
		if got := alarmTitle(text); got != want {
			t.Errorf("alarmTitle(%q) = %q, beklenen %q", text, got, want)
		}
	}
}

func TestWorkDayShowsWorkAndAlarms(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	ctx, now := context.Background(), time.Date(2026, 12, 25, 10, 30, 0, 0, time.Local)
	dir := t.TempDir()
	alarm := func(id, cron string, recurring bool, fire time.Time) string {
		at := now.Add(-2 * time.Hour).UTC().Format(time.RFC3339Nano)
		return fmt.Sprintf(`{"timestamp":%q,"message":{"content":[{"type":"tool_use","id":"u%s","name":"CronCreate","input":{"cron":%q,"prompt":"HOT-7 %s: bak"}}]}}`+"\n"+
			`{"timestamp":%q,"message":{"content":[{"type":"tool_result","tool_use_id":"u%s","content":"ok"}]},"toolUseResult":{"id":%q,"recurring":%t,"nextFireAt":%d}}`+"\n", at, id, cron, id, at, id, id, recurring, fire.UnixMilli())
	}
	add := func(id, state, transcript string) {
		path := filepath.Join(dir, id+".jsonl")
		if err := os.WriteFile(path, []byte(transcript), 0o600); err != nil {
			t.Fatal(err)
		}
		session := domain.AgentSession{ID: id, Client: "claude", Title: "Sohbet " + id, State: state, StartedAt: now, StateSince: now, LastEventAt: now, TranscriptPath: path, WorkItem: "HOT-7", Tracked: true}
		if err := s.UpsertAgentSession(ctx, &session); err != nil {
			t.Fatal(err)
		}
		if err := s.SetAgentTracking(ctx, id, true, now); err != nil {
			t.Fatal(err)
		}
	}
	once := alarm("aaaaaaaa", "0 9 28 12 *", false, time.Date(2026, 12, 28, 9, 0, 0, 0, time.Local))
	add("open", domain.AgentWorking, alarm("bbbbbbbb", "7 9-18 * * 1-5", true, now)+alarm("cccccccc", "*/5 * * * *", true, now)+once)
	add("closed", domain.AgentEnded, once+alarm("dddddddd", "0 15 25 12 *", false, now.Add(270*time.Minute)))
	if err := s.InsertAgentEvents(ctx, []domain.AgentEvent{{ID: "e1", SessionID: "open", At: now.Add(-20 * time.Minute), Kind: domain.EventKindActivity, WorkItem: "HOT-7"}, {ID: "e2", SessionID: "open", At: now, Kind: domain.EventKindActivity, WorkItem: "HOT-7"}}); err != nil {
		t.Fatal(err)
	}
	m.SetChatSources(ChatSources{Open: func() []domain.OpenChat { return []domain.OpenChat{{ID: "open"}} }})
	day, err := m.WorkDay(ctx, now, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(day.Lanes) != 2 || !day.Lanes[0].Open || day.Lanes[0].Name != "Sohbet open" || len(day.Lanes[0].Blocks) == 0 || day.Lanes[1].Open {
		t.Fatalf("şeritler = %+v", day.Lanes)
	}
	byID := map[string]DayAlarm{}
	for _, entry := range day.Alarms {
		byID[entry.ID] = entry
	}
	if a := byID["bbbbbbbb"]; len(a.Times) != 10 || a.Next.Format("15:04") != "11:07" || a.Key != "HOT-7" || a.Title != "HOT-7 bbbbbbbb" {
		t.Errorf("saatlik = %+v", a)
	}
	if a := byID["cccccccc"]; a.EveryMinutes != 5 || len(a.Times) != 0 {
		t.Errorf("sık çalan = %+v", a)
	}
	if a := byID["aaaaaaaa"]; len(day.Alarms) != 4 || a.SessionID != "open" || len(a.Times) != 0 || a.Next == nil {
		t.Errorf("iki dosyada da duran hatırlatma bir kez, açık sohbette görünmeli: %+v", a)
	}
	if a := byID["dddddddd"]; a.Open || len(a.Times) != 1 {
		t.Errorf("kapalı sohbetinki = %+v", a)
	}
	if len(day.Week) != 7 || day.Week[0].Date != "2026-12-21" || day.Week[4].Alarms != 2 || day.Week[5].Alarms != 0 {
		t.Errorf("hafta = %+v", day.Week)
	}
	f := addFollowUp(t, m, domain.FollowUp{Question: "log temiz mi", DueAt: in(time.Hour), Source: "agent"})
	if err = s.SetFollowUpsPaused(ctx, true); err != nil {
		t.Fatal(err)
	}
	paused, _ := m.WorkDay(ctx, now, now, nil)
	if i := slices.IndexFunc(paused.Alarms, func(a DayAlarm) bool { return a.FollowUpID == f.ID }); i < 0 || paused.Alarms[i].Open {
		t.Errorf("duraklatılmış takip çalacak görünüyor: %+v", paused.Alarms)
	}
	if none, _ := m.WorkDay(ctx, now, now, func(domain.AgentSession) bool { return false }); len(none.Lanes) != 0 || len(none.Alarms) != 1 {
		t.Errorf("süzgeç dışı = %+v", none)
	}
}
