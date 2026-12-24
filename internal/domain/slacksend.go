package domain

import (
	"strings"
	"time"
	"unicode/utf8"
)

// Gönderimin durumları: gitmek üzere, gitti, benzeri gittiği için durduruldu (kullanıcıya soruldu).
const (
	SendPending = "pending"
	SendSent    = "sent"
	SendBlocked = "blocked"
)

// SlackSend bir ajanın Slack'e gönderdiği (ya da göndermek istediği) mesajdır.
type SlackSend struct {
	ID int64     `json:"id"`
	At time.Time `json:"at"`
	// Key gönderimi yapan araç çağrısıdır.
	Key string `json:"-"`
	// Target çağrıda verilen kanal ya da kişidir, Channel mesajın gerçekte düştüğü kanal: kişiye (U...) yazılan mesaj DM kanalına (D...) düşer.
	Target    string `json:"-"`
	Channel   string `json:"-"`
	ThreadTS  string `json:"-"`
	Text      string `json:"text"`
	SessionID string `json:"session_id,omitempty"`
	By        string `json:"by"`
	Status    string `json:"-"`
	// QuestionID durdurulan gönderim için açılan soru kartıdır.
	QuestionID int64 `json:"-"`
}

// shortRepeatWindow kısa bir metnin ("tamamdır abi") kopya sayıldığı süredir: ertesi gün aynısını yazmak olağandır.
const shortRepeatWindow = time.Hour

// Repeats text'in bu gönderimin kopyası olup olmadığını söyler. Kısa metin yalnız aynı thread'de ve kısa süre içinde kopyadır.
func (s SlackSend) Repeats(thread, text string, now time.Time) bool {
	if !SimilarText(s.Text, text) {
		return false
	}
	return utf8.RuneCountInString(similarNormal(text)) >= similarMinRunes || (s.ThreadTS == thread && now.Sub(s.At) < shortRepeatWindow)
}

// IsDirectSlack kanalın tek kişiyle konuşma olduğunu söyler.
func IsDirectSlack(channel string) bool {
	return strings.HasPrefix(channel, "D") || strings.HasPrefix(channel, "U")
}
