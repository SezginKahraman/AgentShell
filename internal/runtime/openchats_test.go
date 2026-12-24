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
