package domain

import (
	"testing"
	"time"
)

func TestEffectiveAgentState(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name  string
		state string
		age   time.Duration
		want  string
	}{
		{"çalışıyor, taze", AgentWorking, 10 * time.Minute, AgentWorking},
		{"çalışıyor, 31 dakika sessiz", AgentWorking, 31 * time.Minute, AgentStale},
		{"sıra sende, 25 saat sessiz", AgentYourTurn, 25 * time.Hour, AgentDormant},
		{"bitmiş, 30 gün", AgentEnded, 30 * 24 * time.Hour, AgentEnded},
		{"onay bekliyor, 31 dakika", AgentNeedsApproval, 31 * time.Minute, AgentNeedsApproval},
	}
	for _, c := range cases {
		s := AgentSession{State: c.state, LastEventAt: now.Add(-c.age)}
		if got := EffectiveAgentState(s, now); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
