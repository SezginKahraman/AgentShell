package runtime

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

func TestDoneTalksLeaveTheFeedUntilSomeoneWrites(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	ctx := context.Background()
	post := func(msg domain.LoungeMessage) int64 {
		t.Helper()
		id, err := m.PostLounge(ctx, msg)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	feed := func(done bool) string {
		t.Helper()
		list, err := m.LoungeFeed(ctx, 0, 50, done)
		if err != nil {
			t.Fatal(err)
		}
		texts := []string{}
		for _, msg := range list {
			texts = append(texts, msg.Text)
		}
		return fmt.Sprint(texts)
	}
	mark := func(undo, byUser bool, ids ...int64) LoungeDoneResult {
		t.Helper()
		result, err := m.MarkLoungeDone(ctx, ids, undo, "s1", byUser)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	say(t, m, "s1", "Kaptan", "başka iş")
	root := post(domain.LoungeMessage{Kind: domain.LoungeKindAgent, Text: "MR incelendi"})
	reply := post(domain.LoungeMessage{Kind: domain.LoungeKindAgent, Text: "aldım", ReplyTo: root})
	nested := post(domain.LoungeMessage{Kind: domain.LoungeKindAgent, Text: "bitti", ReplyTo: reply})

	// Cevaptan başlansa da konuşmanın tamamı ayrılır.
	if result := mark(false, false, nested, 999); len(result.Done) != 1 || len(result.Skipped) != 1 || result.Skipped[0].ID != 999 {
		t.Fatalf("sonuç = %+v", result)
	}
	if feed(false) != "[başka iş]" || feed(true) != "[MR incelendi aldım bitti]" {
		t.Fatalf("akış %s, bakılanlar %s", feed(false), feed(true))
	}
	if n, err := s.LoungeDoneCount(ctx); err != nil || n != 1 {
		t.Fatalf("konuşma sayısı = %d %v", n, err)
	}
	if done, _ := m.LoungeFeed(ctx, 0, 1, true); done[0].DoneBy != "Kaptan" || done[0].DoneAt == nil {
		t.Fatalf("ayıran = %+v", done[0])
	}
	// Yeni cevap konuşmayı geri getirir.
	post(domain.LoungeMessage{Kind: domain.LoungeKindAgent, Text: "yeni bulgu", ReplyTo: root})
	if feed(false) != "[başka iş MR incelendi aldım bitti yeni bulgu]" || feed(true) != "[]" {
		t.Fatalf("cevaptan sonra akış %s, bakılanlar %s", feed(false), feed(true))
	}
	mark(false, true, root)
	if mark(true, false, reply); feed(true) != "[]" {
		t.Fatalf("geri alınca bakılanlar %s", feed(true))
	}
}

func TestAnAgentCannotPutAwayWhatTheUserWaitsFor(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	ctx := context.Background()
	post := func(msg domain.LoungeMessage) int64 {
		t.Helper()
		id, err := m.PostLounge(ctx, msg)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	mark := func(id int64, byUser bool) string {
		t.Helper()
		result, err := m.MarkLoungeDone(ctx, []int64{id}, false, "", byUser)
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Skipped) > 0 {
			return result.Skipped[0].Reason
		}
		return ""
	}
	question := post(domain.LoungeMessage{Kind: domain.LoungeKindAgent, Text: "çıkayım mı", Question: &domain.LoungeQuestion{Options: []string{"Evet"}}})
	if mark(question, false) == "" || mark(question, true) == "" {
		t.Fatal("cevap bekleyen soru ayrılmamalı")
	}
	asked := post(domain.LoungeMessage{Kind: domain.LoungeKindUser, Text: "ne durumda"})
	if _, err := s.AddUserSeen(ctx, domain.UserSeen{UpTo: asked}); err != nil {
		t.Fatal(err)
	}
	if mark(asked, false) == "" {
		t.Fatal("cevapsız kullanıcı mesajı ayrılmamalı")
	}
	answer := post(domain.LoungeMessage{Kind: domain.LoungeKindAgent, Text: "bitti", ReplyTo: asked})
	if mark(asked, false) == "" {
		t.Fatal("görülmemiş cevap ayrılmamalı")
	}
	if _, err := s.AddUserSeen(ctx, domain.UserSeen{UpTo: answer}); err != nil {
		t.Fatal(err)
	}
	if reason := mark(asked, false); reason != "" {
		t.Fatalf("görülen cevap ayrılabilmeli: %s", reason)
	}
	// Ajanın kendi satırının altına yazdığı sonuç da görülmeden ayrılmaz.
	result := post(domain.LoungeMessage{Kind: domain.LoungeKindAgent, Text: "sonuç: iki hata", ReplyTo: answer})
	if mark(asked, false) == "" {
		t.Fatal("görülmemiş sonuç ayrılmamalı")
	}
	if _, err := s.AddUserSeen(ctx, domain.UserSeen{UpTo: result}); err != nil {
		t.Fatal(err)
	}
	// Kullanıcı kendi cevapsız mesajını kaldırabilir.
	if reason := mark(post(domain.LoungeMessage{Kind: domain.LoungeKindUser, Text: "boş ver"}), true); reason != "" {
		t.Fatalf("kullanıcı ayırabilmeli: %s", reason)
	}
}

func TestReviewPostsLeaveTheFeedWhenTheReviewIsOver(t *testing.T) {
	m, _, _ := agentTestManager(t, Config{})
	ctx := context.Background()
	if err := m.SaveWatcher(domain.Watcher{Name: "review", Title: "MR", EverySeconds: 60, LookedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	post := func(text string) int64 {
		t.Helper()
		id, err := m.PostLounge(ctx, domain.LoungeMessage{Kind: domain.LoungeKindAgent, Text: text})
		if err != nil {
			t.Fatal(err)
		}
		m.ClaimLoungePost(ctx, id, domain.WatcherSession("review"), false)
		return id
	}
	save := func(refs ...string) string {
		t.Helper()
		list := []domain.Review{}
		for _, ref := range refs {
			list = append(list, domain.Review{URL: "https://git.example.com/" + ref, Ref: ref, Title: "iş", SHA: "a"})
		}
		if err := m.SaveReviews(ctx, list); err != nil {
			t.Fatal(err)
		}
		feed, _ := m.LoungeFeed(ctx, 0, 50, false)
		texts := []string{}
		for _, msg := range feed {
			title, _, _ := strings.Cut(msg.Text, "\n")
			texts = append(texts, title)
		}
		return strings.Join(texts, ", ")
	}
	post("MR incelendi: hotel !1\nilk")
	post("MR incelendi: hotel !1\nyeni commit")
	post("MR incelendi: hotel !2\nuygun")
	post("MR onayı tamamlandı\nhotel!3")
	if got := save("hotel!1", "hotel!2"); got != "MR incelendi: hotel !1, MR incelendi: hotel !2, MR onayı tamamlandı" {
		t.Fatalf("yeniden incelenen = %s", got)
	}
	if err := m.SeeReview(ctx, "https://git.example.com/hotel!2", "a"); err != nil {
		t.Fatal(err)
	}
	if got := save("hotel!1", "hotel!2"); got != "MR incelendi: hotel !1, MR onayı tamamlandı" {
		t.Fatalf("bakılan = %s", got)
	}
	if got := save("hotel!2"); got != "MR onayı tamamlandı" {
		t.Fatalf("birleşen = %s", got)
	}
	// Aramada büyük/küçük ve Türkçe harf farkı yoktur, konuşma bütün mesajlarıyla gelir.
	found, err := m.SearchLoungeDone(ctx, "YENI commit")
	if err != nil || len(found) != 1 || !strings.HasPrefix(found[0].Text, "MR incelendi: hotel !1\nyeni") {
		t.Fatalf("arama = %+v %v", found, err)
	}
	// Kullanıcının akışa geri aldığı ve altına yazılmış mesaj yerinde kalır.
	if _, err = m.MarkLoungeDone(ctx, []int64{found[0].ID}, true, "", true); err != nil {
		t.Fatal(err)
	}
	asked := post("MR incelendi: hotel !9\nbulgu var")
	if _, err = m.PostLounge(ctx, domain.LoungeMessage{Kind: domain.LoungeKindUser, Text: "neden", ReplyTo: asked}); err != nil {
		t.Fatal(err)
	}
	if got := save("hotel!2"); got != "MR incelendi: hotel !1, MR onayı tamamlandı, MR incelendi: hotel !9, neden" {
		t.Fatalf("geri alınan ve sorulan = %s", got)
	}
}
