package runtime

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/agents"
	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/store"
)

const loungeTool = "mcp__agentshell__post_to_lounge"

// say aracın yaptığını taklit eder: mesajı yazar, sonra aynı çağrının PostToolUse olayını gönderir.
func say(t *testing.T, m *Manager, session, nickname, text string) int64 {
	t.Helper()
	id, err := m.PostLounge(context.Background(), domain.LoungeMessage{Kind: domain.LoungeKindAgent, Nickname: nickname, Text: text})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = m.IngestAgentEvent("claude", toolHook(session, loungeTool, map[string]any{"text": text, "nickname": nickname}, map[string]any{"message_id": id})); err != nil {
		t.Fatal(err)
	}
	return id
}

func lounge(t *testing.T, s *store.Store) []domain.LoungeMessage {
	t.Helper()
	list, err := s.LoungeMessages(context.Background(), 0, 200)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func TestLoungeBindsMessagesToConversations(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	say(t, m, "s1", "RedisKaptan", "indekse bakıyorum")
	// "untracked" takipte değil: mesajın sahibi yine bilinir ama oturum satırı oluşmaz.
	say(t, m, "untracked", "rediskaptan", "ben de geldim")
	list := lounge(t, s)
	if len(list) != 2 || list[0].Nickname != "RedisKaptan" || list[0].SessionID != "s1" || !list[0].Verified {
		t.Fatalf("mesajlar = %+v", list)
	}
	if other := list[1]; other.SessionID != "untracked" || !other.Verified || domain.FoldNickname(other.Nickname) == "rediskaptan" {
		t.Fatalf("başkasının adı alınmamalı: %+v", other)
	}
	if _, err := s.AgentSession(context.Background(), "untracked"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("takipsiz oturum saklanmamalı: %v", err)
	}
	// Ad değişince eski mesajlar da yeni adla görünür; ad vermeyen mesaj adı korur.
	say(t, m, "s1", "IndeksKaptan", "bitti")
	say(t, m, "s1", "", "bir şey daha")
	list = lounge(t, s)
	if list[0].Nickname != "IndeksKaptan" || list[3].Nickname != "IndeksKaptan" {
		t.Fatalf("ad = %q, %q", list[0].Nickname, list[3].Nickname)
	}
}

func TestLoungeBindIsFirstWinsAndIgnoresOtherTools(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	id := say(t, m, "s1", "Birinci", "benim mesajım")
	for _, h := range []agents.HookInput{
		toolHook("s2", loungeTool, map[string]any{"nickname": "Calan"}, map[string]any{"message_id": id}),
		toolHook("s2", "mcp__baska__post_to_lounge", map[string]any{}, map[string]any{"message_id": id}),
	} {
		_, _ = m.IngestAgentEvent("claude", h)
	}
	if got := lounge(t, s)[0]; got.SessionID != "s1" || got.Nickname != "Birinci" {
		t.Fatalf("mesaj el değiştirdi: %+v", got)
	}
}

func TestLoungeLimitsAndRedaction(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	ctx := context.Background()
	post := func(kind, nick, text string) (int64, error) {
		return m.PostLounge(ctx, domain.LoungeMessage{Kind: kind, Nickname: nick, Text: text})
	}
	for _, bad := range []struct{ nick, text string }{{"", "  "}, {"", strings.Repeat("ş", 501)}, {"a b", "x"}} {
		if _, err := post(domain.LoungeKindAgent, bad.nick, bad.text); !errors.Is(err, ErrLoungeInvalid) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
	first, _ := post(domain.LoungeKindAgent, "Tekrar", "aynı")
	if again, err := post(domain.LoungeKindAgent, "Tekrar", "aynı"); err != nil || again != first {
		t.Fatalf("yinelenen mesaj yeni satır açtı: %d %d %v", first, again, err)
	}
	long := strings.Repeat("ş", 480)
	if _, err := post(domain.LoungeKindAgent, "Tekrar", "API_TOKEN=cokgizli1 "+long); err != nil {
		t.Fatal(err)
	}
	if text := lounge(t, s)[1].Text; strings.Contains(text, "cokgizli1") || !strings.HasSuffix(text, long) {
		t.Fatalf("maskeleme: %q", text)
	}
	var err error
	for i := 0; i < loungePostsPerMinute && err == nil; i++ {
		_, err = post(domain.LoungeKindAgent, "Tekrar", strings.Repeat("x", i+1))
	}
	if !errors.Is(err, ErrLoungeBusy) {
		t.Fatalf("hız sınırı: %v", err)
	}
	if _, err = post(domain.LoungeKindUser, "", "kullanıcı yazabilir"); err != nil {
		t.Fatalf("kullanıcı sınıra takılmamalı: %v", err)
	}
}

func TestLoungeAnnouncesImportantStepsAndListsMembers(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	ctx := context.Background()
	_, _ = m.IngestAgentEvent("claude", toolHook("s1", "Bash", map[string]any{"command": "go vet ./..."}, map[string]any{"stdout": ""}))
	_, _ = m.IngestAgentEvent("claude", toolHook("s1", "mcp__weg-jira__jira_transition_issue", map[string]any{"issue_key": "HOT-7", "transition_id": "11", "to": "UAT"}, map[string]any{"success": true}))
	eventually(t, "geçiş satırı", func() bool { return len(lounge(t, s)) > 0 })
	list := lounge(t, s)
	if len(list) != 1 || list[0].Kind != domain.LoungeKindEvent || list[0].EventKind != "jira_transition" || list[0].Nickname == "" {
		t.Fatalf("olay satırları = %+v", list)
	}
	old := domain.AgentSession{ID: "eski", State: domain.AgentWorking, StartedAt: time.Now().Add(-72 * time.Hour), LastEventAt: time.Now().Add(-48 * time.Hour)}
	if err := s.UpsertAgentSession(ctx, &old); err != nil {
		t.Fatal(err)
	}
	_ = s.SetAgentTracking(ctx, "eski", true, time.Now())
	members, err := m.LoungeMembers(ctx)
	if err != nil || len(members) != 1 || members[0].SessionID != "s1" || members[0].Nickname != list[0].Nickname {
		t.Fatalf("üyeler = %+v %v", members, err)
	}
}
