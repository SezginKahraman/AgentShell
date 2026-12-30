package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/agents"
	"github.com/agentshell/agentshell/internal/domain"
)

const (
	firstText  = "Selam, yeni kart bilgilerini test ortamına girdik, denemeye hazır. Sorun olursa buradan yazabilirsin."
	secondText = "Selam, yeni kart bilgilerini test ortamına girdik, denemeye hazır. Bir sorun olursa bana yazabilirsin."
	otherText  = "Rezervasyon raporundaki eksik kolonları ekledik, yarın sabah yeni dosyayı göreceksin."
)

func slackHook(session, call, channel, thread, text string) agents.HookInput {
	h := hook(session, "PreToolUse")
	h.ToolName, h.ToolUseID = "mcp__claude_ai_Slack__slack_send_message", call
	h.ToolInput, _ = json.Marshal(map[string]string{"channel_id": channel, "thread_ts": thread, "message": text})
	return h
}

// deliver mesajın gittiğini bildirir; dm mesajın düştüğü kanaldır.
func deliver(m *Manager, h agents.HookInput, dm string) {
	h.HookEventName = "PostToolUse"
	h.ToolResponse, _ = json.Marshal([]map[string]string{{"type": "text", "text": `{"message_link":"https://x.slack.com/archives/` + dm + `/p17"}`}})
	m.NoteSlackSend(h)
}

func TestSecondSimilarSlackMessageStopsAndAsksTheUser(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	ctx := context.Background()
	first := slackHook("s1", "c1", "U1", "", firstText)
	if reason := m.GuardSlackSend(first); reason != "" {
		t.Fatalf("ilk mesaj durdu: %s", reason)
	}
	deliver(m, first, "D1")
	if reason := m.GuardSlackSend(slackHook("s2", "c2", "D1", "", otherText)); reason != "" {
		t.Fatalf("ilgisiz mesaj durdu: %s", reason)
	}
	if reason := m.GuardSlackSend(slackHook("s2", "c3", "U2", "", secondText)); reason != "" {
		t.Fatalf("başka kişiye giden mesaj durdu: %s", reason)
	}
	// Kişiye (U1) giden mesajla o kişinin DM kanalı (D1) aynı konuşmadır.
	again := slackHook("s2", "c4", "D1", "", secondText)
	if reason := m.GuardSlackSend(again); !strings.Contains(reason, "soru kartı açıldı") {
		t.Fatalf("kopya geçti: %q", reason)
	}
	questions, err := s.OpenQuestions(ctx)
	if err != nil || len(questions) != 1 || questions[0].SessionID != "s2" {
		t.Fatalf("%+v %v", questions, err)
	}
	id := questions[0].ID
	if blocks, _ := m.SendBlocks(ctx); blocks[id].Earlier != firstText || blocks[id].Now != secondText {
		t.Fatalf("%+v", blocks)
	}
	// Cevap gelmeden yeniden denemek ne geçer ne ikinci soru açar.
	again.ToolUseID = "c5"
	if reason := m.GuardSlackSend(again); !strings.Contains(reason, "kartta cevap bekleniyor") {
		t.Fatalf("%q", reason)
	}
	if _, err = m.AnswerQuestion(ctx, id, sendAnyway); err != nil {
		t.Fatal(err)
	}
	if reason := m.GuardSlackSend(again); reason != "" {
		t.Fatalf("izin verilen mesaj durdu: %s", reason)
	}
	deliver(m, again, "D1")
	// İzin bir gönderim içindir.
	again.ToolUseID = "c6"
	if reason := m.GuardSlackSend(again); !strings.Contains(reason, "soru kartı açıldı") {
		t.Fatalf("izin ikinci kez kullanıldı: %q", reason)
	}
}

func TestOnlyTheSendAnywayButtonLetsACopyThrough(t *testing.T) {
	for answer, want := range map[string]string{sendNo: "Gönderme", "yok, bekle": "yok, bekle"} {
		m, s, _ := agentTestManager(t, Config{})
		ctx := context.Background()
		first := slackHook("s1", "c1", "D1", "", firstText)
		m.GuardSlackSend(first)
		deliver(m, first, "D1")
		m.GuardSlackSend(slackHook("s2", "c2", "D1", "", firstText))
		questions, _ := s.OpenQuestions(ctx)
		if len(questions) != 1 {
			t.Fatalf("%+v", questions)
		}
		if _, err := m.AnswerQuestion(ctx, questions[0].ID, answer); err != nil {
			t.Fatal(err)
		}
		if reason := m.GuardSlackSend(slackHook("s2", "c3", "D1", "", firstText)); !strings.Contains(reason, "Gönderilmedi") || !strings.Contains(reason, want) {
			t.Fatalf("%q cevabı mesajı geçirdi: %q", answer, reason)
		}
	}
}

func TestTwoAgentsSendingAtTheSameTime(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	first := slackHook("s1", "c1", "D1", "", firstText)
	if m.GuardSlackSend(first) != "" {
		t.Fatal("ilk mesaj durdu")
	}
	// Kullanıcı ilk ajanın iznini reddedip düzelttirirse aynı ajan yeniden deneyebilir, başka ajan deneyemez.
	if reason := m.GuardSlackSend(slackHook("s1", "c2", "D1", "", secondText)); reason != "" {
		t.Fatalf("düzeltilen mesaj durdu: %s", reason)
	}
	if reason := m.GuardSlackSend(slackHook("s2", "c3", "D1", "", firstText)); !strings.Contains(reason, "şu anda") {
		t.Fatalf("gitmek üzere olan mesajın kopyası: %q", reason)
	}
	if questions, _ := s.OpenQuestions(context.Background()); len(questions) != 0 {
		t.Fatalf("daha gitmemiş mesaj için soru açıldı: %+v", questions)
	}
	// Kullanıcı izin vermediyse araç için olay gelmez; tur bitince kayıt silinir.
	m.NoteSlackSend(hook("s1", "Stop"))
	if reason := m.GuardSlackSend(slackHook("s2", "c5", "D1", "", firstText)); reason != "" {
		t.Fatalf("izin verilmeyen mesaj gitmiş sayıldı: %s", reason)
	}
	m.NoteSlackSend(hook("s2", "Stop"))
	m.GuardSlackSend(first)
	// Gidemeyen mesaj sayılmaz.
	for _, call := range []string{"c1"} {
		failed := slackHook("s1", call, "D1", "", firstText)
		failed.HookEventName = "PostToolUseFailure"
		m.NoteSlackSend(failed)
	}
	if reason := m.GuardSlackSend(slackHook("s2", "c4", "D1", "", firstText)); reason != "" {
		t.Fatalf("gidemeyen mesaj yeniden denenemedi: %s", reason)
	}
}

func TestShortSlackTextRepeatsOnlyInTheSameThreadWithinAnHour(t *testing.T) {
	now := time.Now()
	send := domain.SlackSend{At: now.Add(-10 * time.Minute), ThreadTS: "1.0", Text: "Tamamdır abi"}
	if !send.Repeats("1.0", "tamamdır abi!", now) || send.Repeats("2.0", "tamamdır abi", now) || send.Repeats("1.0", "tamamdır abi", now.Add(time.Hour)) || send.Repeats("1.0", "tamam abi", now) {
		t.Fatal("kısa metin kuralı")
	}
}

func TestMessageWithAnOpenCardGoesOnlyThroughTheCard(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	ctx := context.Background()
	card, err := m.AddReply(ctx, domain.LoungeReply{ChannelID: "D1", MessageTS: "1.1", Message: "hazır mı?", Draft: firstText, SessionID: "s1"})
	if err != nil {
		t.Fatal(err)
	}
	if reason := m.GuardSlackSend(slackHook("s1", "c1", "D1", "", secondText)); !strings.Contains(reason, "cevap kartı") {
		t.Fatalf("kartı olan mesaj karttan geçmeden gitti: %q", reason)
	}
	// Başka bir ajan aynı konuşmaya yazdı: kart bunu gösterir, görülmeden onaylanamaz.
	other := slackHook("s2", "c2", "D1", "", otherText)
	if reason := m.GuardSlackSend(other); reason != "" {
		t.Fatal(reason)
	}
	deliver(m, other, "D1")
	cards, err := m.Replies(ctx)
	if err != nil || len(cards) != 1 || len(cards[0].Recent) != 1 || cards[0].Recent[0].Text != otherText || cards[0].Recent[0].By == "" {
		t.Fatalf("%+v %v", cards, err)
	}
	if _, err = m.DecideReply(ctx, card.ID, "approve", firstText, "", 0, card.UpdatedAt); !IsReplyConflict(err) {
		t.Fatalf("görülmeyen mesaja rağmen onaylandı: %v", err)
	}
	if _, err = m.DecideReply(ctx, card.ID, "approve", firstText, "", cards[0].Recent[0].ID, card.UpdatedAt); err != nil {
		t.Fatal(err)
	}
	if result, waitErr := m.WaitLounge(ctx, "", true); waitErr != nil || len(result.Replies) != 1 {
		t.Fatalf("%+v %v", result, waitErr)
	}
	send := slackHook("slack", "c3", "D1", "", firstText)
	if reason := m.GuardSlackSend(send); reason != "" {
		t.Fatalf("onaylı kart gönderilemedi: %s", reason)
	}
	deliver(m, send, "D1")
	if _, err = m.FinishReply(ctx, card.ID, ""); err != nil {
		t.Fatal(err)
	}
	// Giden mesaj için sonradan kart açılamaz.
	if _, err = m.AddReply(ctx, domain.LoungeReply{ChannelID: "D1", MessageTS: "1.2", Message: "hazır mı?", Draft: secondText}); !errors.Is(err, ErrLoungeInvalid) {
		t.Fatalf("giden mesaja kart açıldı: %v", err)
	}
	if questions, _ := s.OpenQuestions(ctx); len(questions) != 0 {
		t.Fatalf("kart yolu soru açtı: %+v", questions)
	}
}

func TestOldSlackTextIsForgottenButTheDirectChannelStays(t *testing.T) {
	m, s, _ := agentTestManager(t, Config{})
	ctx := context.Background()
	first := slackHook("s1", "c1", "U1", "", firstText)
	m.GuardSlackSend(first)
	deliver(m, first, "D1")
	if err := s.PruneSlackSends(ctx, time.Now().Add(96*time.Hour)); err != nil {
		t.Fatal(err)
	}
	sends, _ := s.SlackSends(ctx, time.Time{})
	direct, _ := s.SlackDirectChannels(ctx)
	if len(sends) != 0 || direct["U1"] != "D1" {
		t.Fatalf("%+v %+v", sends, direct)
	}
}

// İzin beklerken önce ayrılan ama sonra giden mesaj, kullanıcının gördüğü gönderimden yeni sayılır.
func TestAMessageThatWaitedForPermissionIsUnseenWhenItGoes(t *testing.T) {
	m, _, _ := agentTestManager(t, Config{})
	ctx := context.Background()
	card, err := m.AddReply(ctx, domain.LoungeReply{ChannelID: "D1", MessageTS: "1.1", Message: "hazır mı?", Draft: firstText})
	if err != nil {
		t.Fatal(err)
	}
	waiting, quick := slackHook("s1", "c1", "D1", "", otherText), slackHook("s2", "c2", "D1", "", "Toplantı saatini öğleden sonraya aldık.")
	for _, send := range []agents.HookInput{waiting, quick} {
		if reason := m.GuardSlackSend(send); reason != "" {
			t.Fatal(reason)
		}
	}
	deliver(m, quick, "D1")
	cards, err := m.Replies(ctx)
	if err != nil || len(cards) != 1 || len(cards[0].Recent) != 1 {
		t.Fatalf("%+v %v", cards, err)
	}
	seen := cards[0].Recent[0].ID
	deliver(m, waiting, "D1")
	if _, err = m.DecideReply(ctx, card.ID, "approve", firstText, "", seen, card.UpdatedAt); !IsReplyConflict(err) {
		t.Fatalf("sonradan giden mesaj görülmeden onaylandı: %v", err)
	}
}
