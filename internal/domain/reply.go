package domain

import (
	"errors"
	"time"
	"unicode/utf8"
)

// Cevap kartının durumları: taslak bekliyor, onay bekliyor, düzeltme istendi, onaylandı (gönderilecek), gönderiliyor, gönderildi, gönderilemedi (teknik hata, yeniden denenebilir), kullanıcı reddetti, ajan vazgeçti (metin
// geçersiz kaldı; yeniden gönderilemez, ajan yeni taslak yazarsa yeniden onaya düşer).
const (
	ReplyDrafting  = "drafting"
	ReplyReady     = "ready"
	ReplyRevise    = "revise"
	ReplyApproved  = "approved"
	ReplySending   = "sending"
	ReplySent      = "sent"
	ReplyFailed    = "failed"
	ReplyRejected  = "rejected"
	ReplyWithdrawn = "withdrawn"
)

// Cevabın önceliği listeyi sıralar. Ajan yazar, kullanıcı panelden değiştirebilir; kullanıcının yazdığını ajan ezemez.
const (
	PriorityHigh   = "high"
	PriorityMedium = "medium"
	PriorityLow    = "low"
)

func ValidPriority(p string) bool {
	return p == PriorityHigh || p == PriorityMedium || p == PriorityLow
}

const replyTextMax = 4000

// LoungeReply dışarıdan (Slack) kullanıcıya gelen bir mesaj ve ona verilecek cevabın taslağıdır. Cevap yalnız kullanıcı panelde onaylayınca gönderilir.
type LoungeReply struct {
	ID        int64     `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	Status    string    `json:"status"`
	Source    string    `json:"source"`
	Channel   string    `json:"channel,omitempty"`
	ChannelID string    `json:"channel_id"`
	ThreadTS  string    `json:"thread_ts,omitempty"`
	MessageTS string    `json:"message_ts"`
	Person    string    `json:"person,omitempty"`
	Message   string    `json:"message"`
	Draft     string    `json:"draft,omitempty"`
	// Note kullanıcının düzeltme isteği ya da gönderim hatasıdır.
	Note      string `json:"note,omitempty"`
	WorkItem  string `json:"work_item,omitempty"`
	SessionID string `json:"session_id,omitempty"`
	// Priority boşsa henüz kimse belirlememiştir; orta gibi sıralanır.
	Priority string `json:"priority,omitempty"`
	// Recent kart beklerken aynı konuşmaya giden ya da bu taslağa çok benzeyen mesajlardır; Forced kullanıcının bunları görerek onayladığını söyler.
	Recent []SlackSend `json:"recent,omitempty"`
	Forced bool        `json:"-"`
}

// Validate yeni bir kartın zorunlu alanlarını ve uzunluklarını denetler.
func (r LoungeReply) Validate() error {
	if r.ChannelID == "" || r.MessageTS == "" {
		return errors.New("channel_id ve message_ts gerekli")
	}
	if r.Message == "" {
		return errors.New("message gerekli")
	}
	if r.Priority != "" && !ValidPriority(r.Priority) {
		return errors.New("priority high, medium ya da low olmalı")
	}
	for _, text := range []string{r.Message, r.Draft, r.Note} {
		if utf8.RuneCountInString(text) > replyTextMax {
			return errors.New("metin en çok 4000 karakter olabilir")
		}
	}
	for _, text := range []string{r.Channel, r.ChannelID, r.ThreadTS, r.MessageTS, r.Person} {
		if utf8.RuneCountInString(text) > 200 {
			return errors.New("kanal ve kişi alanları en çok 200 karakter olabilir")
		}
	}
	return nil
}
