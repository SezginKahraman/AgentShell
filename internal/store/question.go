package store

import (
	"context"
	"strings"

	"github.com/agentshell/agentshell/internal/domain"
)

func (s *Store) addQuestion(ctx context.Context, messageID int64, q domain.LoungeQuestion) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO lounge_questions(message_id,options,status,say_in_chat) VALUES(?,?,?,?)`, messageID, strings.Join(q.Options, "\n"), domain.QuestionOpen, q.SayInChat)
	return err
}

// MoveQuestion soruyu yalnız from durumundayken to durumuna geçirir; değilse false döner (çift tık, ikinci pencere).
func (s *Store) MoveQuestion(ctx context.Context, messageID int64, from, to, answer string) (bool, error) {
	result, err := s.db.ExecContext(ctx, `UPDATE lounge_questions SET status=?,answer=? WHERE message_id=? AND status=?`, to, answer, messageID, from)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n > 0, err
}

// LinkAnswer sorunun cevabını taşıyan kullanıcı mesajını yazar.
func (s *Store) LinkAnswer(ctx context.Context, questionID, answerID int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE lounge_questions SET answer_id=? WHERE message_id=?`, answerID, questionID)
	return err
}

// WithdrawQuestions sohbetin açık sorularından id'si verileni ve id'den eski, aynı metni taşıyanları geri çeker: aynı soru iki kart olmaz.
func (s *Store) WithdrawQuestions(ctx context.Context, sessionID string, id, newer int64, text string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE lounge_questions SET status=? WHERE status=? AND message_id IN (SELECT id FROM lounge_messages WHERE session_id=? AND (id=? OR (id<? AND text=?)))`,
		domain.QuestionWithdrawn, domain.QuestionOpen, sessionID, id, newer, text)
	return err
}

// OpenQuestions cevap bekleyen soruları eskiden yeniye verir. Hangi sohbetten geldiği bilinmeyen soru cevaplanamaz, listede yer almaz.
func (s *Store) OpenQuestions(ctx context.Context) ([]domain.LoungeMessage, error) {
	return s.loungeMessages(ctx, `WHERE q.status=? AND m.session_id<>'' ORDER BY m.id DESC LIMIT 100`, domain.QuestionOpen)
}
