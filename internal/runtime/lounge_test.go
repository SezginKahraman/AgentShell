package runtime

import (
	"context"
	"errors"
	"path/filepath"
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
	long := strings.Repeat("ş", 480)
	if _, err := post(domain.LoungeKindAgent, "Tekrar", "API_TOKEN=cokgizli1 "+long); err != nil {
		t.Fatal(err)
	}
	if text := lounge(t, s)[0].Text; strings.Contains(text, "cokgizli1") || !strings.HasSuffix(text, long) {
		t.Fatalf("maskeleme: %q", text)
	}
	file := "\n" + domain.FileLinePrefix + filepath.Join(m.FilesDir(), "0a1b2c3d", "ekran-goruntusu-2026-12-25.png")
	withFile := strings.Repeat("ş", domain.LoungeMaxText) + file
	if _, err := post(domain.LoungeKindUser, "", withFile); err != nil {
		t.Fatalf("dosya satırı yazının sınırından yer: %v", err)
	}
	if text := lounge(t, s)[1].Text; text != withFile {
		t.Fatalf("dosyanın yolu bozuldu: %q", text)
	}
	if _, err := post(domain.LoungeKindUser, "", file); err != nil {
		t.Fatalf("yalnız dosya: %v", err)
	}
	if _, err := post(domain.LoungeKindUser, "", strings.Repeat(file, domain.MaxFileLines+1)); !errors.Is(err, ErrLoungeInvalid) {
		t.Fatalf("dosya sayısı: %v", err)
	}
	if _, err := post(domain.LoungeKindAgent, "", withFile); !errors.Is(err, ErrLoungeInvalid) {
		t.Fatalf("ajan sınırı dosya satırıyla aşamaz: %v", err)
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
	jenkins := func(session, tool string, number int) {
		response := map[string]any{"queueItemId": 5}
		if tool == "getBuild" {
			started := time.Now()
			if number < 7 {
				started = started.Add(-time.Hour)
			}
			response = map[string]any{"number": number, "result": "SUCCESS", "timestamp": started.UnixMilli()}
		}
		_, _ = m.IngestAgentEvent("claude", toolHook(session, "mcp__jenkins__"+tool, map[string]any{"jobFullName": "stage-deployer", "n": time.Now().UnixNano()}, response))
	}
	jenkins("s1", "getBuild", 6) // başkasının build'ine bakmak duyurulmaz
	_, _ = m.IngestAgentEvent("claude", toolHook("s1", "mcp__gitlab__create_merge_request_note", map[string]any{"project_id": "hotel"}, map[string]any{"id": 1}))
	jenkins("s1", "triggerBuild", 0)
	jenkins("s1", "getBuild", 6) // tetiklemeden önceki build
	jenkins("s1", "getBuild", 7)
	jenkins("s1", "getBuild", 7)
	jenkins("s2", "getBuild", 7)
	eventually(t, "deploy satırları", func() bool { return len(lounge(t, s)) >= 2 })
	_, _ = m.IngestAgentEvent("claude", toolHook("s1", "mcp__weg-jira__jira_transition_issue", map[string]any{"issue_key": "HOT-7", "transition_id": "11", "to": "UAT"}, map[string]any{"success": true}))
	eventually(t, "geçiş satırı", func() bool { return len(lounge(t, s)) >= 3 })
	_, _ = m.IngestAgentEvent("claude", toolHook("s1", "mcp__weg-jira__jira_transition_issue", map[string]any{"issue_key": "HOT-8", "transition_id": "11", "to": "UAT"}, map[string]any{"success": true}))
	eventually(t, "ikinci geçiş", func() bool { return len(lounge(t, s)) >= 4 })
	list := lounge(t, s)
	if len(list) != 4 || list[2].WorkItem != "HOT-7" || list[3].WorkItem != "HOT-8" || !strings.Contains(list[0].Text, "deploy başlattı") || !strings.Contains(list[1].Text, "#7 ✓") || list[2].EventKind != "jira_transition" || list[2].Kind != domain.LoungeKindEvent || list[2].Nickname == "" {
		t.Fatalf("olay satırları = %+v", list)
	}
	old := domain.AgentSession{ID: "eski", State: domain.AgentWorking, StartedAt: time.Now().Add(-72 * time.Hour), LastEventAt: time.Now().Add(-48 * time.Hour)}
	if err := s.UpsertAgentSession(ctx, &old); err != nil {
		t.Fatal(err)
	}
	_ = s.SetAgentTracking(ctx, "eski", true, time.Now())
	members, err := m.LoungeMembers(ctx)
	if err != nil || len(members) != 2 {
		t.Fatalf("üyeler = %+v %v", members, err)
	}
}

// İki ajan aynı anda aynı kısa cevabı yazabilir: hiçbiri kaybolmaz ve el değiştirmez. Aynı sohbetin yinelemesi tek satırdır.
func TestLoungeSameTextFromTwoConversations(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	post := func() int64 {
		id, err := m.PostLounge(context.Background(), domain.LoungeMessage{Kind: domain.LoungeKindAgent, Text: "Tamam."})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	bind := func(session, agentID, nick string, id int64) {
		h := toolHook(session, loungeTool, map[string]any{"text": "Tamam.", "nickname": nick}, map[string]any{"message_id": id})
		h.AgentID = agentID
		_, _ = m.IngestAgentEvent("claude", h)
	}
	first, second := post(), post()
	bind("s2", "", "", second)
	bind("s1", "", "AnaSohbet", first)
	bind("s1", "", "", post())
	list := lounge(t, s)
	if len(list) != 2 || list[0].SessionID != "s1" || list[1].SessionID != "s2" {
		t.Fatalf("mesajlar = %+v", list)
	}
	bind("s1", "alt-1", "AltAjan", post())
	if nick := lounge(t, s)[0].Nickname; nick != "AnaSohbet" {
		t.Fatalf("alt ajan adı değiştirdi: %q", nick)
	}
}
