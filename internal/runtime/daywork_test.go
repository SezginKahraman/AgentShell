package runtime

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

func TestDayWorkTellsTalksAndFacts(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	ctx, start := context.Background(), time.Date(2026, 12, 25, 10, 0, 0, 0, time.Local)
	at := func(minute int) time.Time { return start.Add(time.Duration(minute) * time.Minute) }
	line := func(minute int, kind, text, rest string) string {
		return fmt.Sprintf(`{"type":%q,"timestamp":%q,"message":{"content":[{"type":"text","text":%q}]}%s}`, kind, at(minute).UTC().Format(time.RFC3339Nano), text, rest) + "\n"
	}
	path := filepath.Join(t.TempDir(), "s.jsonl")
	content := line(0, "user", "not", fmt.Sprintf(`,"isMeta":true,"origin":{"kind":"peer","name":"agentshell-1","body":%q}`, wakeText)) + line(1, "assistant", "**Tamam**, `yazdım`. API_TOKEN=abc123xyz", "") +
		line(5, "user", "HOT-1 saatlik takip (salt okuma). Onaylara bak", `,"wakeupSource":"schedule_wakeup"`) + line(6, "assistant", strings.Repeat("uzun ", 200), "")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	event := func(minute int, kind, summary string, ok bool, refs map[string]any) domain.AgentEvent {
		return domain.AgentEvent{ID: fmt.Sprintf("%s-%d", kind, minute), SessionID: "s1", At: at(minute), Kind: kind, Summary: summary, OK: ok, Refs: refs}
	}
	move := func(minute int, to string) domain.AgentEvent {
		return event(minute, domain.EventKindJiraTransition, "Jira: x → "+to, true, map[string]any{"key": "HOT-1", "to": to})
	}
	if err := s.InsertAgentEvents(ctx, []domain.AgentEvent{
		event(1, domain.EventKindCommit, "Commit: a", true, nil), event(2, domain.EventKindTestRun, "Unit testler ✗", false, nil), event(3, domain.EventKindTestRun, "Unit testler ✓", true, nil),
		event(3, domain.EventKindActivity, "Bash · ls", true, nil), move(4, "In Progress"), event(4, domain.EventKindDeploy, "Stage'e deploy başlattı: stage-deployer", true, nil), move(5, "Done"),
		event(30, domain.EventKindCommit, "Commit: sonraki parça", true, nil),
	}); err != nil {
		t.Fatal(err)
	}
	session := domain.AgentSession{ID: "s1", TranscriptPath: path}
	work, err := m.DayWork(ctx, session, at(0), at(6))
	if err != nil || len(work.Turns) != 2 {
		t.Fatalf("%v %+v", err, work)
	}
	if turn := work.Turns[0]; turn.From != "lounge" || turn.Name != "" || turn.Ask != "" || !strings.HasPrefix(turn.Said, "Tamam, yazdım.") || strings.Contains(turn.Said, "abc123xyz") {
		t.Errorf("Meydan turu = %+v", turn)
	}
	if turn := work.Turns[1]; turn.From != "alarm" || turn.Ask != "HOT-1 saatlik takip" || len([]rune(turn.Said)) > daySaidMax+1 {
		t.Errorf("hatırlatma turu = %+v", turn)
	}
	if want := []string{"1 commit", "2 test koşusu (1 başarısız)", "Stage'e deploy başlattı: stage-deployer", "HOT-1 Jira: Done"}; !slices.Equal(work.Facts, want) {
		t.Errorf("yapılanlar = %q", work.Facts)
	}
	session.TranscriptPath = ""
	if work, err = m.DayWork(ctx, session, at(0), at(6)); err != nil || len(work.Turns) != 0 || len(work.Facts) != 4 {
		t.Errorf("dosyasız = %v %+v", err, work)
	}
}
