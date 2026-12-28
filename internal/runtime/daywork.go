package runtime

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/agents"
	"github.com/agentshell/agentshell/internal/domain"
)

const (
	dayAskMax   = 160
	daySaidMax  = 320
	dayFactsMax = 5
	// turnLounge Meydan'a yazan kullanıcının uyandırdığı turdur (wakeText).
	turnLounge = "lounge"
)

// DayWork takvimdeki bir çalışma parçasının içidir: konuşulanlar (Turns) ve yapılanlar (Facts, "3 commit" gibi).
type DayWork struct {
	Turns []DayTurn `json:"turns"`
	Facts []string  `json:"facts"`
}

// DayTurn bir istek ve ajanın ona son yazdığıdır. From: user, lounge, agent (Name yazan sohbet), alarm; boşsa ajan arka plandaki işinin sonucuyla sürmüştür.
type DayTurn struct {
	At   time.Time `json:"at"`
	From string    `json:"from,omitempty"`
	Name string    `json:"name,omitempty"`
	Ask  string    `json:"ask,omitempty"`
	Said string    `json:"said,omitempty"`
}

// DayWork sohbetin from ile to arasındaki işini anlatır. Konuşma dosyası silinmişse yalnız yapılanlar döner; metinler hiçbir yere yazılmaz.
func (m *Manager) DayWork(ctx context.Context, session domain.AgentSession, from, to time.Time) (DayWork, error) {
	out := DayWork{Turns: []DayTurn{}}
	events, err := m.store.WorkEvents(ctx, session.ID, from, to)
	if err != nil {
		return out, err
	}
	out.Facts = workFacts(events)
	turns, err := agents.ReadTurns(session.TranscriptPath, from, to)
	if err != nil && !errors.Is(err, agents.ErrTranscriptUnavailable) {
		return out, err
	}
	secrets := m.librarySecrets(ctx)
	for _, turn := range turns {
		entry := DayTurn{At: turn.At, From: turn.From, Name: turn.Name, Ask: agents.RedactText(turn.Ask, secrets), Said: agents.PlainExcerpt(agents.RedactText(turn.Said, secrets), daySaidMax)}
		switch {
		case strings.HasPrefix(turn.Ask, wakeText):
			entry.From, entry.Name, entry.Ask = turnLounge, "", ""
		case turn.From == agents.TurnAlarm:
			entry.Ask = alarmTitle(entry.Ask)
		default:
			entry.Ask = agents.PlainExcerpt(entry.Ask, dayAskMax)
		}
		out.Turns = append(out.Turns, entry)
	}
	return out, nil
}

// workFacts sık yapılanları sayar, ötekileri adıyla yazar. Bir maddenin art arda Jira geçişlerinden yalnız vardığı yer kalır.
func workFacts(events []domain.AgentEvent) []string {
	commits, tests, failed, named, moved := 0, 0, 0, []string{}, map[string]string{}
	for _, e := range events {
		text := e.Summary
		switch e.Kind {
		case domain.EventKindCommit:
			commits++
			continue
		case domain.EventKindTestRun:
			tests++
			if !e.OK {
				failed++
			}
			continue
		case domain.EventKindJiraTransition:
			key, _ := e.Refs["key"].(string)
			to, _ := e.Refs["to"].(string)
			if key == "" || to == "" {
				continue
			}
			text = key + " Jira: " + to
			named = slices.DeleteFunc(named, func(line string) bool { return line == moved[key] })
			moved[key] = text
		}
		if text != "" && !slices.Contains(named, text) {
			named = append(named, text)
		}
	}
	out := []string{}
	if commits > 0 {
		out = append(out, fmt.Sprintf("%d commit", commits))
	}
	if tests > 0 {
		line := fmt.Sprintf("%d test koşusu", tests)
		if failed > 0 {
			line += fmt.Sprintf(" (%d başarısız)", failed)
		}
		out = append(out, line)
	}
	if extra := len(named) - dayFactsMax; extra > 0 {
		named = append(named[extra:], fmt.Sprintf("%d iş daha", extra))
	}
	return append(out, named...)
}
