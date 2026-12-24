package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/agentshell/agentshell/internal/agents"
	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/store"
)

const (
	// questionFirstNudge ve questionNudgeEvery cevapsız sorunun kullanıcıya yeniden bildirilme aralıklarıdır; yalnız mesai saatinde.
	questionFirstNudge = 20 * time.Minute
	questionNudgeEvery = time.Hour
	workdayStart       = 9
	workdayEnd         = 19
)

// AnswerQuestion kullanıcının soru kartındaki cevabını yazar ve yalnız soran sohbete iletir; sohbet boştaysa uyandırılır. Yalnız panel çağırır.
func (m *Manager) AnswerQuestion(ctx context.Context, id int64, text string) (int64, error) {
	text = strings.TrimSpace(text)
	if n := utf8.RuneCountInString(text); n == 0 || n > domain.LoungeMaxText {
		return 0, errors.Join(ErrLoungeInvalid, errors.New("cevap 1-500 karakter olmalı"))
	}
	asked, err := m.store.LoungeMessage(ctx, id)
	if err != nil {
		return 0, err
	}
	if asked.Question == nil {
		return 0, store.ErrNotFound
	}
	if asked.SessionID == "" || !m.agent.isTracked(asked.SessionID) {
		return 0, errors.Join(ErrLoungeInvalid, errors.New("soran sohbet takipte değil, cevabı o sohbete yaz"))
	}
	text = agents.RedactText(text, m.librarySecrets(ctx))
	moved, err := m.store.MoveQuestion(ctx, id, domain.QuestionOpen, domain.QuestionAnswered, text)
	if err != nil {
		return 0, err
	}
	if !moved {
		return 0, fmt.Errorf("%w: bu soru artık açık değil", store.ErrConflict)
	}
	answer := domain.LoungeMessage{At: time.Now(), Kind: domain.LoungeKindUser, Text: text, WorkItem: asked.WorkItem, ReplyTo: id, Targets: []string{asked.SessionID}}
	if err = m.store.AddLoungeMessage(ctx, &answer); err == nil {
		err = m.store.LinkAnswer(ctx, id, answer.ID)
	}
	if err != nil {
		_, _ = m.store.MoveQuestion(ctx, id, domain.QuestionAnswered, domain.QuestionOpen, "")
		return 0, err
	}
	m.noteUserMessage(answer.ID)
	m.wakeTargets(answer)
	m.publishLounge(answer.ID)
	return answer.ID, nil
}

// NoteSaidInChat kullanıcı kartın istediği cümleyi sohbete gönderince kartı ilk düğmeyle cevaplanmış sayar. Sohbet cümleyi zaten aldığı için cevap iletilmez.
func (m *Manager) NoteSaidInChat(h agents.HookInput) {
	if h.HookEventName != "UserPromptSubmit" || h.Prompt == "" || strings.Contains(h.Prompt, "<cross-session-message") { // başka sohbetten gelen metin kullanıcının değildir
		return
	}
	ctx := context.Background()
	open, err := m.store.OpenQuestions(ctx)
	if err != nil {
		return
	}
	for _, asked := range open {
		if asked.SessionID != h.SessionID || !asked.Question.SaidInChat(h.Prompt) {
			continue
		}
		if moved, moveErr := m.store.MoveQuestion(ctx, asked.ID, domain.QuestionOpen, domain.QuestionAnswered, asked.Question.Options[0]); moveErr == nil && moved {
			m.publishLounge(asked.ID)
		}
	}
}

// settleQuestion sohbetine bağlanan ajan mesajının sorularla ilgisini işler: soran ajanın kendi sorusuna yazdığı yanıt soruyu kapatır, yeni soru
// aynı metinli eskisinin yerine geçer ve kullanıcıya bildirilir.
func (m *Manager) settleQuestion(ctx context.Context, id int64) {
	msg, err := m.store.LoungeMessage(ctx, id)
	if err != nil {
		return
	}
	sameText := ""
	if msg.Question != nil {
		sameText = msg.Text
	}
	if msg.ReplyTo > 0 || msg.Question != nil {
		_ = m.store.WithdrawQuestions(ctx, msg.SessionID, msg.ReplyTo, id, sameText)
	}
	if msg.Question != nil {
		m.notifyUser(msg.Nickname+" soruyor", msg.Text, fmt.Sprintf("/lounge?message=%d", id))
	}
}

// nudgeQuestions cevapsız soruları kullanıcıya tek bildirimde hatırlatır.
func (m *Manager) nudgeQuestions(ctx context.Context, now time.Time) {
	open, err := m.store.OpenQuestions(ctx)
	if err != nil {
		return
	}
	if len(open) == 0 {
		m.nudgedAt = time.Time{}
		return
	}
	if day := now.Weekday(); day == time.Saturday || day == time.Sunday || now.Hour() < workdayStart || now.Hour() >= workdayEnd {
		return
	}
	if m.nudgedAt.IsZero() && now.Sub(open[0].At) < questionFirstNudge || !m.nudgedAt.IsZero() && now.Sub(m.nudgedAt) < questionNudgeEvery {
		return
	}
	m.nudgedAt = now
	m.notifyUser(fmt.Sprintf("%d soru cevabını bekliyor", len(open)), open[0].Nickname+": "+open[0].Text, fmt.Sprintf("/lounge?message=%d", open[0].ID))
}
