package runtime

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/store"
)

func TestReloadedChatsComeBackAndOthersAreAddedWithOneClick(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	ctx, now := context.Background(), time.Now().UTC()
	<-m.AgentReady()
	ended := now.Add(-time.Minute)
	row := func(id string, tracked bool) {
		t.Helper()
		v := domain.AgentSession{ID: id, Title: id, StartedAt: now.Add(-time.Hour), LastEventAt: ended, State: domain.AgentEnded, StateSince: ended, EndedAt: &ended, WorkItem: "HOT-1"}
		if err := s.UpsertAgentSession(ctx, &v); err != nil {
			t.Fatal(err)
		}
		if err := m.SetAgentTracked(ctx, id, tracked); err != nil {
			t.Fatal(err)
		}
	}
	row("yenilenen", true)
	row("kapanan", true)
	row("birakilan", false)
	chats := []domain.OpenChat{
		{ID: "yenilenen", Name: "Yenilenen", StartedAt: now},
		{ID: "kapanan", Name: "Kapanan", StartedAt: ended.Add(-time.Hour)}, // süreç daha kapanıyor: bitişten önce başlamış
		{ID: "birakilan", Name: "Bırakılan", StartedAt: now},
		{ID: "yeni", Name: "Yeni sohbet", Cwd: "/p", StartedAt: now},
	}
	past := []domain.OpenChat{{ID: "eski", Name: "Eski", Cwd: "/e", Closed: true, LastAt: now.Add(-72 * time.Hour)}, {ID: "yeni", Closed: true}}
	m.SetChatSources(ChatSources{Open: func() []domain.OpenChat { return chats }, Past: func() []domain.OpenChat { return past }})
	m.reviveOpenChats()
	list := func() map[string]LoungeMember {
		t.Helper()
		members, err := m.LoungeMembers(ctx)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]LoungeMember{}
		for _, member := range members {
			out[member.SessionID] = member
		}
		return out
	}
	if got := list(); len(got) != 1 || got["yenilenen"].State != domain.AgentYourTurn || got["yenilenen"].WorkItem != "HOT-1" {
		t.Fatalf("%+v", got)
	}
	members, _ := m.LoungeMembers(ctx)
	if missing := m.MissingChats(members); len(missing) != 3 {
		t.Fatalf("%+v", missing)
	}
	for _, id := range []string{"birakilan", "yeni"} {
		if opened, err := m.AddChat(ctx, id); err != nil || !opened {
			t.Fatal(err)
		}
	}
	if got := list(); len(got) != 3 || got["yeni"].Title != "Yeni sohbet" || !m.agent.isTracked("yeni") || m.agent.isOptedOut("birakilan") {
		t.Fatalf("%+v", got)
	}
	if _, err := m.AddChat(ctx, "yok"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bulunmayan sohbet eklendi: %v", err)
	}
	// Kapalı sohbet açılınca, uzun süredir sessiz olsa da, listeye gelir.
	if choices, err := m.ChatChoices(ctx); err != nil || len(choices) != 2 || choices[0].ID != "kapanan" || choices[1].ID != "eski" {
		t.Fatalf("%+v %v", choices, err)
	}
	if opened, err := m.AddChat(ctx, "eski"); err != nil || opened {
		t.Fatalf("%v %v", opened, err)
	}
	m.reviveOpenChats()
	if _, ok := list()["eski"]; ok {
		t.Fatal("kapalı sohbet açık göründü")
	}
	chats = append(chats, domain.OpenChat{ID: "eski", Name: "Eski", StartedAt: time.Now().UTC().Add(time.Second)})
	m.reviveOpenChats()
	if got := list()["eski"]; got.Title != "Eski" || got.State != domain.AgentYourTurn {
		t.Fatalf("%+v", list())
	}
}

func TestClosedChatWakesByNameButNotWithAll(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	ctx, now := context.Background(), time.Now().UTC()
	<-m.AgentReady()
	transcript := filepath.Join(t.TempDir(), "x.jsonl")
	if err := os.WriteFile(transcript, []byte(`{"cwd":"/baslangic"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	add := func(id, title, state, file string) {
		t.Helper()
		v := domain.AgentSession{ID: id, Title: title, Cwd: "/sonraki", StartedAt: now, LastEventAt: now, State: state, StateSince: now, TranscriptPath: file}
		if err := s.UpsertAgentSession(ctx, &v); err != nil {
			t.Fatal(err)
		}
		if err := m.SetAgentTracked(ctx, id, true); err != nil {
			t.Fatal(err)
		}
	}
	add("acik", "VCC", domain.AgentYourTurn, transcript)
	add("eski-vcc", "VCC", domain.AgentEnded, transcript)
	add("kapali", "Nexo", domain.AgentEnded, transcript)
	add("dosyasiz", "Silinmiş", domain.AgentEnded, "/yok.jsonl")
	add("pencerede", "Pencere", domain.AgentEnded, transcript)
	released := []string{}
	m.SetChatSources(ChatSources{Open: func() []domain.OpenChat { return []domain.OpenChat{{ID: "pencerede"}} }, Release: func(id string) bool { released = append(released, id); return true }})
	closed, err := m.ClosedChats(ctx)
	if err != nil || len(closed) != 2 {
		t.Fatalf("%+v %v", closed, err)
	}
	bell := &fakeBell{live: map[string]string{"acik": "busy"}}
	m.SetBell(bell)
	m.waker.delay, m.waker.poll, m.waker.settle = time.Millisecond, 20*time.Millisecond, 20*time.Millisecond
	targets := func(text string, picked ...string) []string {
		t.Helper()
		got, targetErr := m.loungeTargets(ctx, text, picked)
		if targetErr != nil {
			t.Fatal(targetErr)
		}
		return got
	}
	if got := targets("@all ne durumdayız"); !slices.Equal(got, []string{"acik"}) {
		t.Fatalf("@all kapalı sohbeti başlattı: %v", got)
	}
	if got := targets("@VCC token geldi mi"); !slices.Equal(got, []string{"acik"}) {
		t.Fatalf("açık VCC varken: %v", got)
	}
	if got := targets("@VCC token geldi mi", "eski-vcc"); !slices.Equal(got, []string{"eski-vcc"}) {
		t.Fatalf("tıklanan kapalı VCC: %v", got)
	}
	if _, err = m.PostLounge(ctx, domain.LoungeMessage{Kind: domain.LoungeKindUser, Text: "@nexo durum ne"}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for _, resumed := bell.count(); resumed == 0 && time.Now().Before(deadline); _, resumed = bell.count() {
		time.Sleep(5 * time.Millisecond)
	}
	if rung, resumed := bell.count(); rung != 0 || resumed != 1 {
		t.Fatalf("zil %d, sürdürme %d", rung, resumed)
	}
	if cwd, _, _, _ := m.ChatSession(ctx, "kapali"); cwd != "/baslangic" {
		t.Fatalf("sohbet %s klasöründen sürdürülüyor", cwd)
	}
	// Arka planda sürdürülen sohbet VS Code'da açılınca süreci bırakılır.
	if err = s.SetAgentWebRun(ctx, "pencerede", true); err != nil {
		t.Fatal(err)
	}
	m.reviveOpenChats()
	if session, _ := s.AgentSession(ctx, "pencerede"); session.WebRun || !slices.Equal(released, []string{"pencerede"}) {
		t.Fatalf("%v %v", session.WebRun, released)
	}
}

func TestChatAppFollowsTheWindowAndTheSettingOnlyMovesClosedChats(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	ctx := context.Background()
	desktop := transcriptFrom(t, "claude-desktop")
	m.SetChatSources(ChatSources{Open: func() []domain.OpenChat { return []domain.OpenChat{{ID: "acik", App: domain.AppVSCode}} }, Running: func(id string) bool { return id == "arka" }, DefaultApp: func() string { return domain.AppVSCode }})
	check := func(id, transcript string, live bool, want string) {
		t.Helper()
		session := domain.AgentSession{ID: id, TranscriptPath: transcript, State: domain.AgentEnded, LastEventAt: time.Now()}
		if live {
			session.State = domain.AgentYourTurn
		}
		if got := m.ChatApps(ctx)(session); got != want {
			t.Errorf("%s: %q, beklenen %q", id, got, want)
		}
	}
	check("acik", desktop, true, domain.AppVSCode) // pencere, dosyadaki eski kayıttan önce gelir
	check("arka", desktop, true, "")
	check("kapali", desktop, false, domain.AppDesktop)
	check("terminalde", transcriptFrom(t, "cli"), false, domain.AppVSCode)
	if err := s.SetClaudeApp(ctx, "cursor"); !errors.Is(err, domain.ErrClaudeApp) {
		t.Fatalf("%v", err)
	}
	if err := s.SetClaudeApp(ctx, domain.AppDesktop); err != nil {
		t.Fatal(err)
	}
	check("acik", desktop, true, domain.AppVSCode)
	check("kapali", transcriptFrom(t, "claude-vscode"), false, domain.AppDesktop)
}

func TestWorkingMemberTellsWhatItRunsWithoutSecrets(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	ctx, now := context.Background(), time.Now().UTC()
	<-m.AgentReady()
	transcript := filepath.Join(t.TempDir(), "x.jsonl")
	if err := os.WriteFile(transcript, []byte(`{"message":{"content":[{"type":"tool_use","id":"a","name":"Bash","input":{"command":"deploy password=cokgizli123"}}]}}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for id, state := range map[string]string{"calisan": domain.AgentWorking, "bekleyen": domain.AgentYourTurn} {
		v := domain.AgentSession{ID: id, Title: id, StartedAt: now, LastEventAt: now, State: state, StateSince: now, TranscriptPath: transcript}
		if err := s.UpsertAgentSession(ctx, &v); err != nil {
			t.Fatal(err)
		}
		if err := m.SetAgentTracked(ctx, id, true); err != nil {
			t.Fatal(err)
		}
	}
	members, err := m.LoungeMembers(ctx)
	if err != nil || len(members) != 2 {
		t.Fatalf("%+v %v", members, err)
	}
	for _, member := range members {
		if member.SessionID == "bekleyen" {
			if member.Activity != nil {
				t.Errorf("çalışmayan sohbet: %+v", member.Activity)
			}
		} else if member.Activity == nil || member.Activity.Tool != "Bash" || strings.Contains(member.Activity.Detail, "cokgizli") || !strings.Contains(member.Activity.Detail, "deploy") {
			t.Errorf("çalışan sohbet: %+v", member.Activity)
		}
	}
}
