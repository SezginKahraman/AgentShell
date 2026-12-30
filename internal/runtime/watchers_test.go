package runtime

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

func TestRevisionGoesToTheWatcherThatWroteTheDraft(t *testing.T) {
	m, _ := testManager(t, time.Second)
	ctx := context.Background()
	watcher := domain.WatcherSession("slack")
	card := func(ts, author string) domain.LoungeReply {
		t.Helper()
		r, err := m.AddReply(ctx, domain.LoungeReply{ChannelID: "C1", MessageTS: ts, Message: "soru " + ts, Draft: "cevap " + ts, SessionID: author})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	decide := func(r domain.LoungeReply, action string) {
		t.Helper()
		if _, err := m.DecideReply(ctx, r.ID, action, r.Draft, "kısalt", 0, r.UpdatedAt); err != nil {
			t.Fatal(err)
		}
	}
	take := func(session string) []int64 {
		t.Helper()
		short, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
		defer cancel()
		got, err := m.WaitLounge(short, session, true)
		if err != nil {
			t.Fatal(err)
		}
		ids := []int64{}
		for _, r := range got.Replies {
			ids = append(ids, r.ID)
		}
		return ids
	}
	if err := m.SaveWatcher(domain.Watcher{Name: "slack", Title: "Slack", EverySeconds: 180, Revises: true}); err != nil {
		t.Fatal(err)
	}
	revised, approved, chatCard := card("1.1", watcher), card("1.2", watcher), card("1.3", "")
	decide(revised, "revise")
	decide(approved, "approve")
	decide(chatCard, "revise")
	if ids := take(watcher); len(ids) != 1 || ids[0] != revised.ID { // onay nöbetçiye gitmez: Slack'e yazamaz
		t.Fatalf("nöbetçi = %v", ids)
	}
	if ids := take(""); len(ids) != 2 {
		t.Fatalf("sohbet = %v", ids)
	}
	// İstek beklemeyen nöbetçinin kartı bekleyen sohbete kalır.
	if err := m.SaveWatcher(domain.Watcher{Name: "parny", Title: "Parny", EverySeconds: 180}); err != nil {
		t.Fatal(err)
	}
	other := card("1.5", domain.WatcherSession("parny"))
	decide(other, "revise")
	if ids := take(""); len(ids) != 1 || ids[0] != other.ID {
		t.Fatalf("istek beklemeyen nöbetçi = %v", ids)
	}
	// Nöbetçi durmuşsa istek ortada kalmaz, bekleyen sohbete düşer.
	orphan := card("1.4", watcher)
	decide(orphan, "revise")
	m.watchers.mu.Lock()
	stopped := m.watchers.list["slack"]
	stopped.CheckedAt = time.Now().Add(-time.Hour)
	m.watchers.list["slack"] = stopped
	m.watchers.mu.Unlock()
	if ids := take(""); len(ids) != 1 || ids[0] != orphan.ID {
		t.Fatalf("duran nöbetçinin isteği = %v", ids)
	}
}

func TestWatcherClosesOnlyACardWithoutADecision(t *testing.T) {
	m, _ := testManager(t, time.Second)
	ctx := context.Background()
	open := func(ts string) domain.LoungeReply {
		t.Helper()
		r, err := m.AddReply(ctx, domain.LoungeReply{ChannelID: "C1", MessageTS: ts, Message: "soru " + ts, Draft: "cevap " + ts})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	waiting, approved := open("2.1"), open("2.2")
	if _, err := m.DecideReply(ctx, approved.ID, "approve", approved.Draft, "", 0, approved.UpdatedAt); err != nil {
		t.Fatal(err)
	}
	if r, err := m.WithdrawReply(ctx, waiting.ID, "kullanıcı yanıtladı", true); err != nil || r.Status != domain.ReplyWithdrawn {
		t.Fatalf("bekleyen = %s %v", r.Status, err)
	}
	if _, err := m.WithdrawReply(ctx, approved.ID, "kullanıcı yanıtladı", true); !IsReplyConflict(err) {
		t.Fatalf("onaylanan kapandı: %v", err)
	}
}

func TestWatcherPostsUnderItsOwnName(t *testing.T) {
	m, s := testManager(t, time.Second)
	ctx := context.Background()
	if err := m.SaveWatcher(domain.Watcher{Name: "parny", Title: "Parny", EverySeconds: 180}); err != nil {
		t.Fatal(err)
	}
	id, err := m.PostLounge(ctx, domain.LoungeMessage{Kind: domain.LoungeKindAgent, Text: "Alarm: gerçek sorun"})
	if err != nil {
		t.Fatal(err)
	}
	m.ClaimLoungePost(ctx, id, domain.WatcherSession("parny"), true)
	msg, err := s.LoungeMessage(ctx, id)
	if err != nil || msg.Nickname != "Parny_nöbetçisi" || !msg.Verified {
		t.Fatalf("ad = %q %v %v", msg.Nickname, msg.Verified, err)
	}
	// Uyandırılacak sohbeti yoktur: kullanıcının yanıtı ona iletilmeye çalışılmaz.
	reply, err := m.PostLounge(ctx, domain.LoungeMessage{Kind: domain.LoungeKindUser, Text: "tamam", ReplyTo: id})
	if err != nil {
		t.Fatal(err)
	}
	if msg, err = s.LoungeMessage(ctx, reply); err != nil || len(msg.Targets) != 0 {
		t.Fatalf("hedef = %v %v", msg.Targets, err)
	}
}

func TestNewsOfAWatcherWakesTheWaitingChatOnce(t *testing.T) {
	m, _ := testManager(t, time.Second)
	ctx := context.Background()
	post := func(text, kind string) {
		t.Helper()
		if _, err := m.PostLounge(ctx, domain.LoungeMessage{Kind: domain.LoungeKindAgent, Text: text, EventKind: kind, WorkItem: "HOT-1"}); err != nil {
			t.Fatal(err)
		}
	}
	wait := func(session string) string {
		t.Helper()
		short, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
		defer cancel()
		got, err := m.WaitLounge(short, session, true)
		if err != nil {
			t.Fatal(err)
		}
		return got.Note
	}
	post("sıradan mesaj", "")
	if note := wait(""); note != "" {
		t.Fatalf("sıradan mesaj uyandırdı: %s", note)
	}
	post("ucu kullanan yok", domain.EventKindNews)
	if note := wait(domain.WatcherSession("slack")); note != "" {
		t.Fatalf("haber nöbetçiye gitti: %s", note)
	}
	if note := wait(""); !strings.Contains(note, `{"news":"ucu kullanan yok","work_item":"HOT-1"}`) || strings.Contains(note, "sıradan") {
		t.Fatalf("haber = %q", note)
	}
	if note := wait(""); note != "" {
		t.Fatalf("haber ikinci kez geldi: %s", note)
	}
	// Alınan haber akışı doldurmaz, sıradan mesaj yerinde kalır.
	if feed, _ := m.LoungeFeed(ctx, 0, 10, false); len(feed) != 1 || feed[0].Text != "sıradan mesaj" {
		t.Fatalf("akış = %+v", feed)
	}
}
