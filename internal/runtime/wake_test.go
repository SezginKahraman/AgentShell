package runtime

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

type fakeBell struct {
	mu      sync.Mutex
	live    map[string]string
	err     error
	rung    []string
	resumed []string
	onRing  func(sessionID string)
}

func (b *fakeBell) set(id, state string) { b.mu.Lock(); b.live[id] = state; b.mu.Unlock() }
func (b *fakeBell) Live(context.Context) (map[string]string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := map[string]string{}
	for id, state := range b.live {
		out[id] = state
	}
	return out, nil
}
func (b *fakeBell) Ring(_ context.Context, id, _ string) error {
	b.mu.Lock()
	b.rung = append(b.rung, id)
	b.mu.Unlock()
	if b.onRing != nil && b.err == nil {
		b.onRing(id)
	}
	return b.err
}
func (b *fakeBell) Resume(_ context.Context, id, _ string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.resumed = append(b.resumed, id)
	return nil
}
func (b *fakeBell) count() (rung, resumed int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.rung), len(b.resumed)
}

func TestMentionWakesOnlyTheIdleAgent(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	ctx, hourAgo := context.Background(), time.Now().Add(-time.Hour)
	for id, title := range map[string]string{"s-idle": "Boşta", "s-busy": "Çalışan", "s-closed": "Kapalı", "s-web": "Panel", "s-broken": "Bozuk"} {
		loungeSession(t, s, id, title, hourAgo)
		m.agent.markTracked(id)
	}
	if err := s.SetAgentWebRun(ctx, "s-web", true); err != nil {
		t.Fatal(err)
	}
	bell := &fakeBell{live: map[string]string{"s-idle": "idle", "s-busy": "busy", "s-broken": "idle"}}
	m.SetBell(bell)
	m.waker.delay, m.waker.poll, m.waker.settle = 10*time.Millisecond, 50*time.Millisecond, 100*time.Millisecond
	bell.onRing = func(id string) {
		if id != "s-broken" {
			m.LoungeInbox(hook(id, "UserPromptSubmit")) // uyanan sohbetin kancası mesajı alır
		}
	}
	post := func(kind, text string) int64 {
		t.Helper()
		id, err := m.PostLounge(ctx, domain.LoungeMessage{Kind: kind, Text: text})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	state := func(id int64) domain.LoungeMessage {
		page, err := m.LoungePage(ctx, 0, 50)
		if err != nil {
			t.Fatal(err)
		}
		for _, msg := range page {
			if msg.ID == id {
				return msg
			}
		}
		t.Fatalf("mesaj %d yok", id)
		return domain.LoungeMessage{}
	}

	// Adsız kullanıcı mesajı ve adıyla seslenen ajan kimseyi uyandırmaz.
	post(domain.LoungeKindUser, "herkese selam")
	post(domain.LoungeKindAgent, "@Boşta bakar mısın")
	time.Sleep(80 * time.Millisecond)
	if rung, _ := bell.count(); rung != 0 {
		t.Fatalf("uyandırmamalıydı: %v", bell.rung)
	}

	id := post(domain.LoungeKindUser, "@Boşta ne durumda")
	eventually(t, "boştaki uyandı", func() bool { return len(state(id).SeenBy) == 1 })
	if msg := state(id); len(msg.Wake) != 0 {
		t.Fatalf("mesajı alan için uyandırma durumu kalmamalı: %v", msg.Wake)
	}

	id = post(domain.LoungeKindUser, "@Kapalı orada mısın")
	eventually(t, "kapalı yazıldı", func() bool { return state(id).Wake["Kapalı"] == domain.WakeClosed })

	id = post(domain.LoungeKindUser, "@Bozuk orada mısın")
	eventually(t, "ulaşmadı yazıldı", func() bool { return state(id).Wake["Bozuk"] == domain.WakeFailed })

	post(domain.LoungeKindUser, "@Panel devam et")
	eventually(t, "panel sohbeti sürdürüldü", func() bool { _, resumed := bell.count(); return resumed == 1 })

	// Çalışan rahatsız edilmez; boşa düşer ve mesajı hâlâ almamışsa uyandırılır.
	id = post(domain.LoungeKindUser, "@Çalışan bitince bak")
	time.Sleep(120 * time.Millisecond)
	if len(state(id).Wake) != 0 {
		t.Fatalf("çalışan ajan için zil çaldı: %v", state(id).Wake)
	}
	bell.set("s-busy", "idle")
	eventually(t, "boşa düşünce uyandı", func() bool { return len(state(id).SeenBy) == 1 })
}

func TestOneBellForManyMessages(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	loungeSession(t, s, "s1", "Boşta", time.Now().Add(-time.Hour))
	m.agent.markTracked("s1")
	bell := &fakeBell{live: map[string]string{"s1": "idle"}}
	m.SetBell(bell)
	m.waker.delay, m.waker.poll, m.waker.settle = 10*time.Millisecond, 100*time.Millisecond, time.Second
	bell.onRing = func(string) { time.Sleep(60 * time.Millisecond); m.LoungeInbox(hook("s1", "UserPromptSubmit")) }
	for range 3 {
		if _, err := m.PostLounge(context.Background(), domain.LoungeMessage{Kind: domain.LoungeKindUser, Text: "@Boşta bak"}); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(400 * time.Millisecond)
	if rung, _ := bell.count(); rung != 1 {
		t.Fatalf("üç mesaja %d zil çaldı", rung)
	}
}

func TestRestartResumesUnfinishedWakes(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	ctx := context.Background()
	for id, title := range map[string]string{"s1": "Yarım", "s2": "Ulaşmayan", "s3": "Alan"} {
		loungeSession(t, s, id, title, time.Now().Add(-time.Hour))
		m.agent.markTracked(id)
	}
	ids := map[string]int64{} // zil yokken yazılan mesajlar: AgentShell kapanmadan önceki durum
	for session, name := range map[string]string{"s1": "Yarım", "s2": "Ulaşmayan", "s3": "Alan"} {
		id, err := m.PostLounge(ctx, domain.LoungeMessage{Kind: domain.LoungeKindUser, Text: "@" + name + " bak"})
		if err != nil {
			t.Fatal(err)
		}
		ids[session] = id
	}
	_ = s.SetLoungeWake(ctx, ids["s1"], "s1", domain.WakeRinging)
	_ = s.SetLoungeWake(ctx, ids["s2"], "s2", domain.WakeFailed)
	_, _ = s.MarkLoungeSeen(ctx, ids["s3"], "s3")
	bell := &fakeBell{live: map[string]string{"s1": "idle", "s2": "idle", "s3": "idle"}}
	m.SetBell(bell)
	m.waker.delay, m.waker.poll, m.waker.settle = time.Millisecond, 20*time.Millisecond, 40*time.Millisecond
	m.ResumeWakes()
	time.Sleep(200 * time.Millisecond)
	bell.mu.Lock()
	defer bell.mu.Unlock()
	if len(bell.rung) != 1 || bell.rung[0] != "s1" {
		t.Fatalf("zil = %v", bell.rung)
	}
}

func TestAllReachesEveryActiveAgent(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	ctx := context.Background()
	if _, err := m.PostLounge(ctx, domain.LoungeMessage{Kind: domain.LoungeKindUser, Text: "@all kimse var mı"}); err == nil {
		t.Fatal("etkin ajan yokken kabul edildi")
	}
	bell := &fakeBell{live: map[string]string{"s1": "idle", "s2": "idle", "s3": "busy"}}
	for id := range bell.live {
		loungeSession(t, s, id, "Sohbet "+id, time.Now().Add(-time.Hour))
		m.agent.markTracked(id)
	}
	m.SetBell(bell)
	m.waker.delay, m.waker.poll, m.waker.settle = 10*time.Millisecond, 50*time.Millisecond, time.Second
	bell.onRing = func(id string) { m.LoungeInbox(hook(id, "UserPromptSubmit")) }
	id, err := m.PostLounge(ctx, domain.LoungeMessage{Kind: domain.LoungeKindUser, Text: "selam @ALL, durum ne?"})
	if err != nil {
		t.Fatal(err)
	}
	seen := func() int { all, _ := s.LoungeSeen(ctx, id, id); return len(all[id]) }
	eventually(t, "boştakiler uyandı", func() bool { return seen() == 2 })
	// Çalışan ajan uyandırılmaz, turunun sonunda alır.
	if note := m.LoungeInbox(hook("s3", "Stop")); !strings.Contains(note, "bütün ajanlara") || seen() != 3 {
		t.Fatalf("not = %q, gören = %d", note, seen())
	}
	if rung, _ := bell.count(); rung != 2 {
		t.Fatalf("zil = %v", bell.rung)
	}
	for text, want := range map[string]bool{"@all": true, "tamam (@herkes)": true, "@allah": false, "a@all.com": false, "@all_x": false, "all": false} {
		if domain.MentionsAll(text) != want {
			t.Errorf("MentionsAll(%q) = %v", text, !want)
		}
	}
}
