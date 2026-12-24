package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/store"
)

func TestLoungePageIsWrittenBoundAndUpdated(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	ctx := context.Background()
	post := func(session, text, item string, page domain.LoungePageInput) (domain.LoungeMessage, error) {
		got, err := m.PostLoungePage(ctx, domain.LoungeMessage{Kind: domain.LoungeKindAgent, Nickname: "Kirpi_1", Text: text, WorkItem: item}, &page)
		if err == nil && session != "" {
			_, _ = m.IngestAgentEvent("claude", toolHook(session, loungeTool, map[string]any{}, map[string]any{"message_id": got.ID, "page_id": got.Page.ID, "page_version": got.Page.Version}))
		}
		return got, err
	}
	first, err := post("", "akışı çıkardım", "hot-1", domain.LoungePageInput{Title: "Akış", Content: "API_TOKEN=cokgizli1\n```mermaid\nflowchart LR\n  A --> B\n```"})
	if err != nil {
		t.Fatal(err)
	}
	page, err := s.LoungePage(ctx, first.Page.ID, 0)
	if err != nil || page.Author != "Kirpi_1" || page.WorkItem != "HOT-1" || page.Diagrams != 1 || strings.Contains(page.Content, "cokgizli1") || !strings.Contains(page.Content, "\n  A --> B\n") {
		t.Fatalf("sayfa = %+v %v", page, err)
	}
	// Aynı metinle gelen yeni sürüm yineleme sayılmaz ve yazarına bağlanır.
	for v := 1; v <= 2; v++ {
		if _, err = post("s1", "güncelledim", "", domain.LoungePageInput{ID: page.ID, Version: v, Content: fmt.Sprintf("sürüm %d", v+1)}); err != nil {
			t.Fatal(err)
		}
	}
	page, err = s.LoungePage(ctx, page.ID, 0)
	if err != nil || page.Version != 3 || page.Title != "Akış" || page.Content != "sürüm 3" || page.SessionID != "s1" || page.Diagrams != 0 || len(page.Versions) != 3 {
		t.Fatalf("güncel sayfa = %+v %v", page, err)
	}
	messages := lounge(t, s)
	if len(messages) != 3 || messages[0].Page.Version != 1 || messages[0].Page.Latest != 3 || messages[2].Page.Version != 3 {
		t.Fatalf("mesajlar = %+v", messages)
	}
	if old, oldErr := s.LoungePage(ctx, page.ID, 1); oldErr != nil || old.Diagrams != 1 || old.Latest != 3 {
		t.Fatalf("eski sürüm = %+v %v", old, oldErr)
	}
	// Eski sürümün üzerine yazılamaz; olmayan sayfa bulunamadı der. İkisi de mesaj bırakmaz.
	if _, err = post("", "ezme", "", domain.LoungePageInput{ID: page.ID, Version: 1, Content: "x"}); !errors.Is(err, store.ErrPageChanged) {
		t.Fatalf("çakışma = %v", err)
	}
	if _, err = post("", "yok", "", domain.LoungePageInput{ID: 99, Version: 1, Content: "x"}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("olmayan sayfa = %v", err)
	}
	if len(lounge(t, s)) != 3 {
		t.Fatal("reddedilen sayfa mesaj bıraktı")
	}
	for v := 3; v < 25; v++ {
		if _, _, err = s.SaveLoungePage(ctx, domain.LoungePageInput{ID: page.ID, Version: v, Content: "x"}, "", "", messages[2].At); err != nil {
			t.Fatal(err)
		}
	}
	if page, _ = s.LoungePage(ctx, page.ID, 0); len(page.Versions) != domain.LoungePageKeep || page.Versions[0].Version != 25 {
		t.Fatalf("saklanan sürümler = %d", len(page.Versions))
	}
	if err = s.DeleteLoungePage(ctx, page.ID); err != nil {
		t.Fatal(err)
	}
	if got := lounge(t, s); len(got) != 3 || got[0].Page != nil {
		t.Fatalf("silinen sayfanın mesajı kalmalı, kartı gitmeli: %+v", got)
	}
}

func TestLoungePageTakesTheWorkItemOfItsConversation(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	ctx := context.Background()
	now := time.Now()
	if err := s.UpsertAgentSession(ctx, &domain.AgentSession{ID: "s1", Client: "claude", State: domain.AgentWorking, StartedAt: now, LastEventAt: now, StateSince: now, WorkItem: "HOT-7"}); err != nil {
		t.Fatal(err)
	}
	got, err := m.PostLoungePage(ctx, domain.LoungeMessage{Kind: domain.LoungeKindAgent, Text: "bak"}, &domain.LoungePageInput{Title: "T", Content: "x"})
	if err != nil {
		t.Fatal(err)
	}
	m.bindLounge(ctx, got.ID, "s1", "", true)
	if pages, listErr := s.LoungePages(ctx, "HOT-7"); listErr != nil || len(pages) != 1 || pages[0].Content != "" || pages[0].SessionID != "s1" {
		t.Fatalf("maddenin sayfaları = %+v %v", pages, listErr)
	}
}
