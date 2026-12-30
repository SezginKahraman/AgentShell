package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/agents"
	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/store"
)

const (
	// slackRepeatWindow içinde aynı konuşmaya giden benzer mesaj kopya sayılır.
	slackRepeatWindow = 24 * time.Hour
	// slackPendingAge gönderilmek üzere olan ama sonucu gelmeyen çağrının dikkate alındığı süredir.
	slackPendingAge = 5 * time.Minute
	sendNo          = "Gönderme"
	sendAnyway      = "Yine de gönder"
)

// slackTalks konuşmaları karşılaştırır: kişiye yazılan mesajla o kişinin DM kanalına yazılan aynı konuşmadır.
type slackTalks struct{ direct map[string]string }

func (t slackTalks) channel(id string) string {
	if direct := t.direct[id]; direct != "" {
		return direct
	}
	return id
}

func (t slackTalks) of(send domain.SlackSend) string {
	if send.Channel != "" {
		return send.Channel
	}
	return t.channel(send.Target)
}

func (m *Manager) slackHistory(ctx context.Context, now time.Time) ([]domain.SlackSend, slackTalks, error) {
	direct, err := m.store.SlackDirectChannels(ctx)
	if err != nil {
		return nil, slackTalks{}, err
	}
	sends, err := m.store.SlackSends(ctx, now.Add(-slackRepeatWindow))
	return sends, slackTalks{direct}, err
}

func slackKey(h agents.HookInput, text string) string {
	if h.ToolUseID != "" {
		return h.SessionID + ":" + h.ToolUseID
	}
	return h.SessionID + ":" + text
}

// GuardSlackSend Slack'e gitmek üzere olan mesajı denetler; dönen metin boş değilse gönderim durur ve metin ajana sebep olarak gider.
// Mesajın açık bir cevap kartı varsa karttan onaylanmalıdır; aynı konuşmaya son bir günde benzeri gittiyse kullanıcıya soru kartı açılır.
func (m *Manager) GuardSlackSend(h agents.HookInput) string {
	target, thread, text, ok := agents.SlackSendCall(h)
	if !ok {
		return ""
	}
	m.slackMu.Lock() // iki ajan aynı anda gönderirse ikincisi birincinin kaydını görsün
	defer m.slackMu.Unlock()
	ctx, now := context.Background(), time.Now()
	sends, talks, err := m.slackHistory(ctx, now)
	if err != nil {
		return "" // denetlenemeyen gönderim durdurulmaz: Slack'in kendi izin yolu yerinde
	}
	cards, err := m.store.Replies(ctx, now)
	if err != nil {
		return ""
	}
	text = agents.RedactText(text, m.librarySecrets(ctx))
	channel, key := talks.channel(target), slackKey(h, text)
	mine := domain.SlackSend{Key: key, At: now, Target: target, ThreadTS: thread, Text: text, SessionID: h.SessionID, Status: domain.SendPending}
	allow := func() string { _ = m.store.SaveSlackSend(ctx, &mine); return "" }

	approved := false
	for _, card := range cards {
		if talks.channel(card.ChannelID) != channel || !domain.SimilarText(card.Draft, text) {
			continue
		}
		if card.Status == domain.ReplySending {
			if card.Forced {
				return allow()
			}
			approved = true
		}
	}
	for _, card := range cards {
		if approved || talks.channel(card.ChannelID) != channel || !domain.SimilarText(card.Draft, text) {
			continue
		}
		switch card.Status {
		case domain.ReplyReady, domain.ReplyRevise, domain.ReplyApproved, domain.ReplyFailed:
			return fmt.Sprintf("Gönderilmedi: bu mesajın Meydan'da açık bir cevap kartı var (kart %d) ve mesaj yalnız karttan onaylanınca, Slack'i izleyen sohbetten gider. "+
				"Kendin gönderme; kullanıcıya kartı onaylamasını söyle. Metin değiştiyse karta yaz: agentshell lounge reply draft %d \"yeni metin\"", card.ID, card.ID)
		}
	}

	var earlier *domain.SlackSend
	for i := range sends {
		send := &sends[i]
		if send.Key == key || talks.of(*send) != channel {
			continue
		}
		if send.Status == domain.SendBlocked && send.SessionID == h.SessionID && domain.SimilarText(send.Text, text) {
			question, readErr := m.store.LoungeMessage(ctx, send.QuestionID)
			switch {
			case readErr != nil || question.Question == nil || question.Question.Status == domain.QuestionWithdrawn:
				_ = m.store.DeleteSlackSend(ctx, send.Key)
			case question.Question.Status == domain.QuestionOpen:
				return fmt.Sprintf("Gönderilmedi: benzer bir mesaj gittiği için kullanıcıya soruldu (soru %d), kartta cevap bekleniyor. Buraya yazması yetmez, Meydan'daki kartta cevaplamasını söyle. Yeniden deneme; cevap bu sohbete gelecek.", question.ID)
			case question.Question.Answer == sendAnyway:
				_ = m.store.DeleteSlackSend(ctx, send.Key) // izin bir gönderim içindir
				return allow()
			case question.Question.Answer == sendNo:
				return "Gönderilmedi: kullanıcı bu mesaj için \"Gönderme\" dedi. Başka bir yoldan da gönderme."
			default: // düğme yerine yazılan cevap izin sayılmaz; yeniden denenirse yeniden sorulur
				_ = m.store.DeleteSlackSend(ctx, send.Key)
				return fmt.Sprintf("Gönderilmedi: kullanıcı soruya şöyle cevap verdi: %q. Ona göre davran; aynı metni yeniden denersen kullanıcıya yeniden sorulur.", question.Question.Answer)
			}
			continue
		}
		// Kendi bekleyen çağrısı sayılmaz: kullanıcı iznini reddedip metni düzelttirmiş olabilir.
		going := send.Status == domain.SendPending && send.SessionID != h.SessionID && now.Sub(send.At) < slackPendingAge
		if (send.Status == domain.SendSent || going) && send.Repeats(thread, text, now) {
			earlier = send
		}
	}
	if earlier == nil {
		return allow()
	}
	if earlier.Status == domain.SendPending { // daha gitmedi: kullanıcının iznini bekliyor olabilir, sorulacak bir kopya yok
		return fmt.Sprintf("Gönderilmedi: %s şu anda aynı konuşmaya çok benzer bir mesaj gönderiyor ya da bunun için kullanıcının iznini bekliyor. Sen gönderme; kullanıcıya bunu söyle.", earlier.By)
	}
	question := domain.LoungeMessage{At: now, Kind: domain.LoungeKindAgent, SessionID: h.SessionID,
		Text:     fmt.Sprintf("Slack mesajını durdurdum: %s aynı konuşmaya çok benzer bir mesaj gönderdi (%s). Yine de gönderilsin mi?", earlier.By, earlier.At.Local().Format("15:04")),
		Question: &domain.LoungeQuestion{Options: []string{sendNo, sendAnyway}, Status: domain.QuestionOpen}}
	if session, loadErr := m.store.AgentSession(ctx, h.SessionID); loadErr == nil {
		question.WorkItem = session.WorkItem
	}
	if _, err = m.store.LoungeNickname(ctx, h.SessionID, ""); err == nil {
		err = m.store.AddLoungeMessage(ctx, &question)
	}
	if err != nil {
		return "Gönderilmedi: aynı konuşmaya az önce çok benzer bir mesaj gitti. Kullanıcıya sor; onay gelmeden gönderme."
	}
	mine.Status, mine.QuestionID = domain.SendBlocked, question.ID
	_ = m.store.SaveSlackSend(ctx, &mine)
	m.settleQuestion(ctx, question.ID)
	m.publishLounge(question.ID)
	return fmt.Sprintf("Gönderilmedi: %s aynı konuşmaya çok benzer bir mesaj gönderdi (%s). Kullanıcıya soru kartı açıldı (soru %d); cevabı bu sohbete gelecek. "+
		"Kullanıcıya Meydan'daki kartta cevaplamasını söyle, buraya yazması yetmez. Karttan \"%s\" derse aynı metni bir kez daha gönder, o zaman geçer. Cevap gelmeden yeniden deneme, başka bir yoldan da gönderme.", earlier.By, earlier.At.Local().Format("15:04"), question.ID, sendAnyway)
}

// NoteSlackSend Slack'e giden mesajı kaydeder (gitmediyse ayrılan kaydı siler): kartlar ve sonraki gönderimler buna bakar.
func (m *Manager) NoteSlackSend(h agents.HookInput) {
	switch h.HookEventName {
	case "UserPromptSubmit", "Stop", "SessionEnd":
		// Tur bittiyse sonucu gelmeyen çağrı gitmemiştir: kullanıcı izin vermeyince Claude Code araç için olay göndermez.
		_ = m.store.DropPendingSlackSends(context.Background(), h.SessionID)
		return
	}
	target, thread, text, ok := agents.SlackSendCall(h)
	if !ok || (h.HookEventName != "PostToolUse" && h.HookEventName != "PostToolUseFailure") {
		return
	}
	m.slackMu.Lock()
	defer m.slackMu.Unlock()
	ctx := context.Background()
	text = agents.RedactText(text, m.librarySecrets(ctx))
	if h.HookEventName == "PostToolUseFailure" {
		_ = m.store.DeleteSlackSend(ctx, slackKey(h, text))
	} else {
		send := domain.SlackSend{Key: slackKey(h, text), At: time.Now(), Target: target, Channel: agents.SlackSentChannel(h), ThreadTS: thread, Text: text, SessionID: h.SessionID, Status: domain.SendSent}
		_, _ = m.store.LoungeNickname(ctx, h.SessionID, "") // kartta "X yazdı" diye görünür, adı olmalı
		// Gönderim yeni kimlik alır: izin beklerken ayrılan satırınki, kullanıcının kartta gördüğü sonraki gönderimden küçük kalır ve görülmüş sayılırdı (unseenSends).
		_ = m.store.DeleteSlackSend(ctx, send.Key)
		_ = m.store.SaveSlackSend(ctx, &send)
		_ = m.store.PruneSlackSends(ctx, send.At)
	}
	m.publishLounge(0)
}

// sentMeanwhile kart açıldıktan sonra aynı konuşmaya giden ve son bir günde giden benzer mesajlardır; kart sahibine kopya gitmesin diye gösterilir.
// Kanalda yalnız aynı thread aynı konuşmadır: kanala başka konular da yazılır.
func sentMeanwhile(card domain.LoungeReply, now time.Time, sends []domain.SlackSend, talks slackTalks) []domain.SlackSend {
	var out []domain.SlackSend
	for _, send := range sends {
		if send.Status != domain.SendSent || talks.of(send) != talks.channel(card.ChannelID) {
			continue
		}
		sameTalk := domain.IsDirectSlack(card.ChannelID) || (card.ThreadTS != "" && send.ThreadTS == card.ThreadTS)
		if (sameTalk && send.At.After(card.CreatedAt)) || send.Repeats(card.ThreadTS, card.Draft, now) {
			out = append(out, send)
		}
	}
	return out
}

func waitsForSending(status string) bool {
	return status == domain.ReplyDrafting || status == domain.ReplyReady || status == domain.ReplyRevise || status == domain.ReplyFailed
}

// alreadySent taslağın aynısı o konuşmaya zaten gittiyse hata döner: kullanıcı sohbette onaylayıp gönderttiği mesaj için bir de kart görmesin.
func (m *Manager) alreadySent(ctx context.Context, channelID, thread, draft string) error {
	now := time.Now()
	sends, talks, err := m.slackHistory(ctx, now)
	if err != nil {
		return err
	}
	for _, send := range sends {
		if send.Status == domain.SendSent && talks.of(send) == talks.channel(channelID) && send.Repeats(thread, draft, now) {
			return errors.Join(ErrLoungeInvalid, fmt.Errorf("bu mesajın çok benzeri aynı konuşmaya gitti (%s, %s); yeniden onaya sunma. Yeni bir şey söylenecekse yalnız yeni kısmı yaz", send.By, send.At.Local().Format("15:04")))
		}
	}
	return nil
}

// unseenSends kullanıcının kartta görmediği (kimliği known'dan büyük) gönderimler varsa hata döner; force kullanıcının gördüğü gönderimlere rağmen onayladığını söyler.
func (m *Manager) unseenSends(ctx context.Context, card domain.LoungeReply, known int64) (force bool, err error) {
	now := time.Now()
	sends, talks, err := m.slackHistory(ctx, now)
	if err != nil {
		return false, err
	}
	for _, send := range sentMeanwhile(card, now, sends, talks) {
		if send.ID > known {
			return false, fmt.Errorf("%w: %s bu konuşmaya yazdı (%s); karttaki mesajına bak, yine de göndereceksen yeniden onayla", store.ErrConflict, send.By, send.At.Local().Format("15:04"))
		}
		force = true
	}
	return force, nil
}

// SendBlock durdurulan gönderimin panelde gösterilen iki metnidir.
type SendBlock struct {
	Earlier string `json:"earlier"`
	Now     string `json:"now"`
}

// SendBlocks açık soruların durdurduğu gönderimlerdir (soru -> metinler). Yalnız panele gider.
func (m *Manager) SendBlocks(ctx context.Context) (map[int64]SendBlock, error) {
	sends, talks, err := m.slackHistory(ctx, time.Now())
	if err != nil {
		return nil, err
	}
	out := map[int64]SendBlock{}
	for _, blocked := range sends {
		if blocked.Status != domain.SendBlocked {
			continue
		}
		block := SendBlock{Now: blocked.Text}
		for _, send := range sends {
			if send.Status == domain.SendSent && !send.At.After(blocked.At) && talks.of(send) == talks.of(blocked) && domain.SimilarText(send.Text, blocked.Text) {
				block.Earlier = strings.TrimSpace(send.Text)
			}
		}
		out[blocked.QuestionID] = block
	}
	return out, nil
}
