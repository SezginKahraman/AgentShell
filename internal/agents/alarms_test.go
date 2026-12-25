package agents

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var alarmDay = time.Date(2026, 12, 25, 0, 0, 0, 0, time.Local)

func alarmLines(at time.Time, id, tool string, input, result any, text string) string {
	use, _ := json.Marshal(map[string]any{"timestamp": at.UTC().Format(time.RFC3339Nano), "type": "assistant", "message": map[string]any{"content": []any{map[string]any{"type": "tool_use", "id": id, "name": tool, "input": input}}}})
	done, _ := json.Marshal(map[string]any{"timestamp": at.UTC().Format(time.RFC3339Nano), "type": "user", "message": map[string]any{"content": []any{map[string]any{"type": "tool_result", "tool_use_id": id, "content": text}}}, "toolUseResult": result})
	return string(use) + "\n" + string(done) + "\n"
}

func onceAlarm(set time.Time, id string, fire time.Time) string {
	return alarmLines(set, "use-"+id, "CronCreate", map[string]any{"cron": fmt.Sprintf("%d %d %d %d *", fire.Minute(), fire.Hour(), fire.Day(), int(fire.Month())), "prompt": "HOT-1 kontrol", "recurring": false},
		map[string]any{"id": id, "recurring": false, "nextFireAt": float64(fire.UnixMilli()) + 0.25}, "Scheduled one-shot task "+id)
}

func TestAlarmReaderFollowsTheTranscript(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	write := func(text string) {
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.WriteString(text)
		f.Close()
	}
	times := func(alarm Alarm) (out []string) {
		for _, at := range alarm.Between(alarmDay, alarmDay.AddDate(0, 0, 1)) {
			out = append(out, at.Format("15:04"))
		}
		return out
	}
	reader, nine := NewAlarmReader(), alarmDay.Add(9*time.Hour)
	hourly := alarmLines(nine, "use-h", "CronCreate", map[string]any{"cron": "7 9-18 * * 1-5", "prompt": "HOT-2 saatlik takip"}, map[string]any{"id": "aaaaaaaa", "recurring": true, "maxAgeMs": 30 * 24 * 3600 * 1000}, "ok")
	once := onceAlarm(nine, "bbbbbbbb", alarmDay.Add(11*time.Hour))
	write(`{"type":"user","message":{"content":"\"CronCreate\" sözü geçen düz mesaj"}}` + "\n" + hourly + once[:len(once)-20])
	alarms := reader.Read(path)
	if len(alarms) != 1 || !alarms[0].Recurring || strings.Join(times(alarms[0]), " ") != "09:07 10:07 11:07 12:07 13:07 14:07 15:07 16:07 17:07 18:07" {
		t.Fatalf("saatlik = %+v", alarms)
	}
	write(once[len(once)-20:]) // yarım kalan satır tamamlanır
	alarms = reader.Read(path)
	if len(alarms) != 2 || strings.Join(times(alarms[1]), " ") != "11:00" || alarms[1].Prompt != "HOT-1 kontrol" {
		t.Fatalf("tek seferlik = %+v", alarms)
	}
	// Silinen hatırlatma o andan sonra çalmaz; önceki çalışları durur.
	write(alarmLines(alarmDay.Add(10*time.Hour+30*time.Minute), "use-d", "CronDelete", map[string]any{"id": "aaaaaaaa"}, nil, "Cancelled"))
	if got := strings.Join(times(reader.Read(path)[0]), " "); got != "09:07 10:07" {
		t.Fatalf("silinen = %s", got)
	}
	// Listede olmayan kayıt düşmüştür.
	write(alarmLines(alarmDay.Add(10*time.Hour+40*time.Minute), "use-l", "CronList", map[string]any{}, nil, "No scheduled jobs."))
	if got := times(reader.Read(path)[1]); got != nil {
		t.Fatalf("düşen = %v", got)
	}
}

func TestAlarmReaderKeepsListedAndFiredAlarms(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	nine := alarmDay.Add(9 * time.Hour)
	text := onceAlarm(nine, "aaaaaaaa", nine.Add(10*time.Minute)) + onceAlarm(nine, "bbbbbbbb", nine.Add(2*time.Hour)) + onceAlarm(nine, "cccccccc", nine.Add(3*time.Hour)) +
		alarmLines(nine.Add(time.Hour), "use-l", "CronList", map[string]any{}, nil, "bbbbbbbb — 0 11 25 12 * (one-shot) [session-only]: HOT-1 kontrol")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	var kept []string
	for _, alarm := range NewAlarmReader().Read(path) {
		if len(alarm.Between(alarmDay, alarmDay.AddDate(0, 0, 1))) > 0 {
			kept = append(kept, alarm.ID)
		}
	}
	if strings.Join(kept, " ") != "aaaaaaaa bbbbbbbb" {
		t.Fatalf("kalan = %v", kept)
	}
	if NewAlarmReader().Read("/etc/hosts") != nil {
		t.Error(".jsonl olmayan dosya okundu")
	}
}
