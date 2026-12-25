package agents

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

const alarmChunkBytes = 4 << 20

// Alarm bir sohbetin kendine kurduğu saatli hatırlatmadır (Claude Code'un CronCreate aracı). Yalnız sohbet açıkken çalar; kaydı konuşma dosyasındadır.
type Alarm struct {
	ID        string
	Prompt    string
	Recurring bool
	CreatedAt time.Time
	// FireAt tek seferlik hatırlatmanın zamanıdır; tekrarlayanda boştur.
	FireAt time.Time
	// EndsAt silindiği ya da süresinin dolduğu andır; sıfırsa sürüyor.
	EndsAt   time.Time
	schedule domain.CronSchedule
}

// Between from (dahil) ile to (hariç) arasındaki çalma zamanlarıdır.
func (a Alarm) Between(from, to time.Time) []time.Time { return a.times(from, to, 0) }

// Upcoming now'dan sonraki en çok iki çalma zamanıdır: sıradaki ve aralığı söyleyen bir sonraki.
func (a Alarm) Upcoming(now time.Time) []time.Time { return a.times(now, now.AddDate(1, 0, 0), 2) }

func (a Alarm) times(from, to time.Time, limit int) []time.Time {
	if !a.EndsAt.IsZero() && a.EndsAt.Before(to) {
		to = a.EndsAt
	}
	if !a.Recurring {
		if a.FireAt.Before(from) || !a.FireAt.Before(to) {
			return nil
		}
		return []time.Time{a.FireAt}
	}
	if a.CreatedAt.After(from) {
		from = a.CreatedAt
	}
	return a.schedule.Between(from, to, limit)
}

// AlarmReader konuşma dosyalarındaki hatırlatmaları okur. Dosyalar yüzlerce MB olabildiği için her okumada yalnız sona eklenen kısma bakılır.
type AlarmReader struct {
	mu    sync.Mutex
	files map[string]*alarmFile
}

func NewAlarmReader() *AlarmReader { return &AlarmReader{files: map[string]*alarmFile{}} }

// Read dosyadaki bütün hatırlatmaları kuruluş sırasıyla döner; dosya açılamıyorsa bilinenler döner.
func (r *AlarmReader) Read(path string) []Alarm {
	if !strings.HasSuffix(path, ".jsonl") {
		return nil
	}
	r.mu.Lock()
	file := r.files[path]
	if file == nil {
		file = &alarmFile{calls: map[string]alarmCall{}}
		r.files[path] = file
	}
	r.mu.Unlock()
	file.mu.Lock()
	defer file.mu.Unlock()
	file.refresh(path)
	return append([]Alarm(nil), file.alarms...)
}

type alarmCall struct{ name, id, cron, prompt string }

type alarmFile struct {
	mu     sync.Mutex
	offset int64
	lastAt time.Time
	// calls sonucu henüz okunmamış araç çağrılarıdır.
	calls  map[string]alarmCall
	alarms []Alarm
}

func (f *alarmFile) refresh(path string) {
	// Yol hook gövdesinden gelir: yalnız düz dosya açılır.
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() == f.offset {
		return
	}
	if info.Size() < f.offset { // dosya yeniden yazılmış
		f.offset, f.alarms, f.calls = 0, nil, map[string]alarmCall{}
	}
	file, err := os.Open(path)
	if err != nil {
		return
	}
	defer file.Close()
	if _, err = file.Seek(f.offset, io.SeekStart); err != nil {
		return
	}
	buffer, kept := make([]byte, min(alarmChunkBytes, info.Size()-f.offset+1)), 0
	for {
		n, readErr := file.Read(buffer[kept:])
		data := buffer[:kept+n]
		end := bytes.LastIndexByte(data, '\n') + 1
		for rest := data[:end]; len(rest) > 0; {
			i := bytes.IndexByte(rest, '\n')
			f.line(rest[:i])
			rest = rest[i+1:]
		}
		f.offset += int64(end)
		kept = copy(buffer, data[end:])
		if readErr != nil {
			return // yarım kalan son satır sonraki okumaya kalır
		}
		if kept == len(buffer) {
			buffer = append(buffer, make([]byte, len(buffer))...)
		}
	}
}

var (
	cronMark = []byte(`"Cron`)
	alarmIDs = regexp.MustCompile(`(?m)^([0-9a-f]{8}) — `)
)

func (f *alarmFile) line(raw []byte) {
	if !bytes.Contains(raw, cronMark) && !f.answers(raw) {
		return
	}
	var line struct {
		Timestamp   string `json:"timestamp"`
		IsSidechain bool   `json:"isSidechain"`
		Message     struct {
			Content json.RawMessage `json:"content"`
		} `json:"message"`
		Result json.RawMessage `json:"toolUseResult"`
	}
	if json.Unmarshal(raw, &line) != nil || line.IsSidechain {
		return
	}
	if at, err := time.Parse(time.RFC3339Nano, line.Timestamp); err == nil {
		f.lastAt = at
	}
	var blocks []transcriptBlock
	if json.Unmarshal(line.Message.Content, &blocks) != nil {
		return
	}
	for _, block := range blocks {
		switch block.Type {
		case "tool_use":
			if block.Name != "CronCreate" && block.Name != "CronDelete" && block.Name != "CronList" {
				continue
			}
			var input struct{ ID, Cron, Prompt string }
			if json.Unmarshal(block.Input, &input) == nil {
				f.calls[block.ID] = alarmCall{name: block.Name, id: input.ID, cron: input.Cron, prompt: input.Prompt}
			}
		case "tool_result":
			call, ok := f.calls[block.ToolUseID]
			if !ok {
				continue
			}
			delete(f.calls, block.ToolUseID)
			if block.IsError {
				continue
			}
			switch call.name {
			case "CronCreate":
				f.create(call, line.Result)
			case "CronDelete":
				f.end(func(id string) bool { return id == call.id })
			case "CronList":
				f.reconcile(resultText(block.Content))
			}
		}
	}
}

// answers satırın bekleyen bir çağrının sonucunu taşıdığını söyler; büyük sonuç satırları boşuna çözülmez.
func (f *alarmFile) answers(raw []byte) bool {
	for id := range f.calls {
		if bytes.Contains(raw, []byte(id)) {
			return true
		}
	}
	return false
}

func (f *alarmFile) create(call alarmCall, raw json.RawMessage) {
	var made struct {
		ID         string  `json:"id"`
		Recurring  bool    `json:"recurring"`
		NextFireAt float64 `json:"nextFireAt"`
		MaxAgeMS   int64   `json:"maxAgeMs"`
	}
	schedule, ok := domain.ParseCron(call.cron)
	if !ok || json.Unmarshal(raw, &made) != nil || made.ID == "" {
		return
	}
	alarm := Alarm{ID: made.ID, Prompt: call.prompt, Recurring: made.Recurring, CreatedAt: f.lastAt, schedule: schedule}
	switch {
	case !made.Recurring && made.NextFireAt > 0:
		alarm.FireAt = time.UnixMilli(int64(made.NextFireAt))
	case !made.Recurring:
		return
	case made.MaxAgeMS > 0:
		alarm.EndsAt = f.lastAt.Add(time.Duration(made.MaxAgeMS) * time.Millisecond)
	}
	f.alarms = append(f.alarms, alarm)
}

// end süren hatırlatmalardan gone'a uyanları şimdi bitirir; çalmış olan tek seferlikler olduğu gibi kalır.
func (f *alarmFile) end(gone func(id string) bool) {
	for i, alarm := range f.alarms {
		if gone(alarm.ID) && (alarm.EndsAt.IsZero() || alarm.EndsAt.After(f.lastAt)) && (alarm.Recurring || alarm.FireAt.After(f.lastAt)) {
			f.alarms[i].EndsAt = f.lastAt
		}
	}
}

// reconcile CronList'in saydığı kayıtlarda olmayanları bitmiş sayar (ör. sohbet yeniden açılınca düşenler).
func (f *alarmFile) reconcile(list string) {
	listed := map[string]bool{}
	for _, match := range alarmIDs.FindAllStringSubmatch(list, -1) {
		listed[match[1]] = true
	}
	if len(listed) > 0 || strings.HasPrefix(list, "No scheduled jobs") {
		f.end(func(id string) bool { return !listed[id] })
	}
}
