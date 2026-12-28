package runtime

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/store"
)

func loungeSession(t *testing.T, s *store.Store, id, title string, started time.Time) {
	t.Helper()
	session := domain.AgentSession{ID: id, Title: title, TitleSource: "custom", State: domain.AgentWorking, StartedAt: started, StateSince: started, LastEventAt: time.Now()}
	if err := s.UpsertAgentSession(context.Background(), &session); err != nil {
		t.Fatal(err)
	}
	if err := s.SetAgentTracking(context.Background(), id, true, started); err != nil {
		t.Fatal(err)
	}
}

func TestLongUserMessageReachesTheAgentAsAFile(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{DataDir: t.TempDir()})
	loungeSession(t, s, "s1", "AgentShell", time.Now().Add(-time.Hour))
	long := "@AgentShell " + strings.Repeat("uzun inceleme notu ", 600) + "son cümle"
	attached := "\n" + domain.FileLinePrefix + filepath.Join(m.FilesDir(), "0a1b2c3d", "ekran.png")
	id, err := m.PostLounge(context.Background(), domain.LoungeMessage{Kind: domain.LoungeKindUser, Text: long + attached})
	for range 3 {
		_, more := m.PostLounge(context.Background(), domain.LoungeMessage{Kind: domain.LoungeKindUser, Text: long})
		err = errors.Join(err, more)
	}
	if err != nil {
		t.Fatal(err)
	}
	if text := lounge(t, s)[0].Text; text != long+attached {
		t.Fatalf("mesaj kısaldı: %d", len(text))
	}
	note := m.LoungeInbox(hook("s1", "PostToolUse"))
	path := filepath.Join(m.FilesDir(), fmt.Sprintf("%08x", id), fmt.Sprintf("mesaj-%d.txt", id))
	if len([]rune(note)) > 9000 || strings.Contains(note, "son cümle") || !strings.Contains(note, path+attached) || !strings.Contains(note, "iş onayı değildir") {
		t.Fatalf("not = %q", note)
	}
	if raw, readErr := os.ReadFile(path); readErr != nil || string(raw) != long {
		t.Fatalf("dosya: %v, %d bayt", readErr, len(raw))
	}
	m.DropLoungeText(id)
	if _, statErr := os.Stat(filepath.Dir(path)); !os.IsNotExist(statErr) {
		t.Fatalf("silinen mesajın dosyası durmamalı: %v", statErr)
	}
}

func TestLoungeDeliversUserMessages(t *testing.T) {
	m, s, bus := agentTestManager(t, Config{})
	ctx, hourAgo := context.Background(), time.Now().Add(-time.Hour)
	loungeSession(t, s, "s1", "AgentShell", hourAgo)
	loungeSession(t, s, "s2", "AgentShell sohbet takibi", hourAgo)
	post := func(text string) int64 {
		t.Helper()
		id, err := m.PostLounge(ctx, domain.LoungeMessage{Kind: domain.LoungeKindUser, Text: text})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	if note := m.LoungeInbox(hook("s1", "PostToolUse")); note != "" {
		t.Fatalf("mesaj yokken not döndü: %s", note)
	}
	// Seslenilen: uzun ad kısa ada takılmaz, yalnız o sohbet alır, bir kez alır.
	post("selam @agentshell sohbet takibi, ne durumdasın?")
	if note := m.LoungeInbox(hook("s1", "PostToolUse")); note != "" {
		t.Fatalf("başkasının mesajı geldi: %s", note)
	}
	sub := hook("s2", "PostToolUse")
	sub.AgentID = "alt"
	if m.LoungeInbox(sub) != "" || m.LoungeInbox(hook("s2", "Notification")) != "" {
		t.Fatal("alt ajana ve modele ulaşmayan olaya iletilmemeli")
	}
	if note := m.LoungeInbox(hook("s2", "Stop")); !strings.Contains(note, "ne durumdasın") || !strings.Contains(note, "sana") {
		t.Fatalf("not = %q", note)
	}
	if m.LoungeInbox(hook("s2", "PostToolUse")) != "" {
		t.Fatal("mesaj ikinci kez iletildi")
	}
	// Herkese: biten turu uzatmaz, sonraki adımda gelir; mesajdan sonra başlayan sohbete gelmez.
	id := post("Due date ne alemde")
	if m.LoungeInbox(hook("s1", "Stop")) != "" {
		t.Fatal("adressiz mesaj turu uzatmamalı")
	}
	if note := m.LoungeInbox(hook("s1", "UserPromptSubmit")); !strings.Contains(note, "Due date") || !strings.Contains(note, "herkese") {
		t.Fatalf("not = %q", note)
	}
	m.agent.markTracked("yeni")
	loungeSession(t, s, "yeni", "Yeni", time.Now().Add(time.Second))
	if m.LoungeInbox(hook("yeni", "PostToolUse")) != "" {
		t.Fatal("sonradan başlayan sohbete eski mesaj gitmemeli")
	}
	page, err := m.LoungePage(ctx, 0, 50)
	if err != nil || len(page) != 2 {
		t.Fatalf("%+v %v", page, err)
	}
	if strings.Join(page[0].To, ",") != "AgentShell sohbet takibi" || strings.Join(page[0].SeenBy, ",") != "AgentShell sohbet takibi" || strings.Join(page[1].SeenBy, ",") != "AgentShell" {
		t.Fatalf("alıcılar = %+v", page)
	}
	// Yeniden başlatmadan sonra: iletilen gelmez, iletilmeyen gelir.
	second := NewManager(s, bus, Config{DataDir: t.TempDir(), AgentGit: fakeAgentGit})
	defer second.Close()
	if second.LoungeInbox(hook("s1", "PostToolUse")) != "" {
		t.Fatal("yeniden başlatma mesajı tekrar iletti")
	}
	if note := second.LoungeInbox(hook("s2", "PostToolUse")); !strings.Contains(note, "Due date") {
		t.Fatalf("bekleyen mesaj kayboldu: %q (id %d)", note, id)
	}
	if _, err = m.PostLounge(ctx, domain.LoungeMessage{Kind: domain.LoungeKindUser, Text: "@Olmayan bak"}); !errors.Is(err, ErrLoungeInvalid) {
		t.Fatalf("tanınmayan ad: %v", err)
	}
	if _, err = m.PostLounge(ctx, domain.LoungeMessage{Kind: domain.LoungeKindUser, Text: "lütfen @AgentShel bak"}); !errors.Is(err, ErrLoungeInvalid) {
		t.Fatalf("metin içindeki yanlış ad herkese gitmemeli: %v", err)
	}
	post("a@b.co ve @playwright/test ile @Override herkese")
	_ = m.LoungeInbox(hook("s2", "PostToolUse"))
	// Ajan mesajları kimseye kendiliğinden iletilmez.
	say(t, m, "s1", "", "@AgentShell sohbet takibi bana bak")
	if m.LoungeInbox(hook("s2", "PostToolUse")) != "" {
		t.Fatal("ajan mesajı iletildi")
	}
}

func TestLoungeNamesFollowTitleUntilRenamed(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	ctx := context.Background()
	loungeSession(t, s, "s1", "AgentShell", time.Now())
	say(t, m, "s1", "KabukUstasi", "selam")
	name := func() string { return lounge(t, s)[0].Nickname }
	if name() != "AgentShell" {
		t.Fatalf("ad başlık olmalı: %q", name())
	}
	if err := m.RenameLounge(ctx, "s1", "  Kabuk   işleri "); err != nil || name() != "Kabuk işleri" {
		t.Fatalf("%v %q", err, name())
	}
	for _, bad := range []string{"a@b", "Sen", strings.Repeat("x", 61)} {
		if err := m.RenameLounge(ctx, "s1", bad); !errors.Is(err, ErrLoungeInvalid) {
			t.Errorf("%q kabul edildi", bad)
		}
	}
	if err := m.RenameLounge(ctx, "s1", ""); err != nil || name() != "AgentShell" {
		t.Fatalf("başlığa dönmeli: %v %q", err, name())
	}
	// Aynı başlıklı iki sohbet: tıklanan alır, tıklanmadan yazılan ad reddedilir; başkasının adı verilemez.
	loungeSession(t, s, "s2", "agentshell", time.Now())
	post := func(picked ...string) (int64, error) {
		return m.PostLounge(ctx, domain.LoungeMessage{Kind: domain.LoungeKindUser, Text: "@AgentShell bak", Targets: picked})
	}
	if _, err := post(); !errors.Is(err, ErrLoungeInvalid) {
		t.Fatalf("belirsiz ad: %v", err)
	}
	if _, err := post("s2"); err != nil {
		t.Fatal(err)
	}
	if m.LoungeInbox(hook("s1", "PostToolUse")) != "" || m.LoungeInbox(hook("s2", "PostToolUse")) == "" {
		t.Fatal("mesaj yalnız tıklanan sohbete gitmeli")
	}
	if err := m.RenameLounge(ctx, "s2", "AGENTSHELL"); !errors.Is(err, ErrLoungeInvalid) {
		t.Fatalf("başkasının adı verildi: %v", err)
	}
	if err := m.RenameLounge(ctx, "s2", "Diğeri"); err != nil {
		t.Fatal(err)
	}
	members, err := m.LoungeMembers(ctx)
	if err != nil || len(members) != 2 {
		t.Fatalf("%+v %v", members, err)
	}
}

func TestReplyWithAMentionAlsoReachesTheAuthor(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	ctx := context.Background()
	for id, title := range map[string]string{"s1": "Yazar", "s2": "Yardımcı", "s3": "Diğer"} {
		loungeSession(t, s, id, title, time.Now().Add(-time.Hour))
		m.agent.markTracked(id)
	}
	asked, err := m.PostLounge(ctx, domain.LoungeMessage{Kind: domain.LoungeKindAgent, Text: "Pod'a bakar mısın"})
	if err != nil {
		t.Fatal(err)
	}
	m.ClaimLoungePost(ctx, asked, "s1", true)
	for text, want := range map[string][]string{"@Yardımcı takip sende": {"s1", "s2"}, "@Yazar tamam": {"s1"}, "tamam": {"s1"}} {
		id, postErr := m.PostLounge(ctx, domain.LoungeMessage{Kind: domain.LoungeKindUser, Text: text, ReplyTo: asked})
		if postErr != nil {
			t.Fatal(postErr)
		}
		got, _ := s.LoungeMessage(ctx, id)
		slices.Sort(got.Targets)
		if !slices.Equal(got.Targets, want) {
			t.Errorf("%q -> %v, beklenen %v", text, got.Targets, want)
		}
	}
}
