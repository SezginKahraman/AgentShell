package runtime

import (
	"context"
	"errors"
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
	m.SetOpenChats(func() []domain.OpenChat { return chats })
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
		if err := m.AddOpenChat(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	if got := list(); len(got) != 3 || got["yeni"].Title != "Yeni sohbet" || !m.agent.isTracked("yeni") || m.agent.isOptedOut("birakilan") {
		t.Fatalf("%+v", got)
	}
	if err := m.AddOpenChat(ctx, "yok"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("açık olmayan sohbet eklendi: %v", err)
	}
}
