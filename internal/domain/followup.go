package domain

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

// Takibin durumları: waiting (zamanını ya da koşulunu bekliyor), running (ajan şu an bakıyor), done (bakıldı), needs_user (sonuç kullanıcıdan bir şey
// istiyor ya da bakılamadı), cancelled (vazgeçildi).
const (
	FollowUpWaiting   = "waiting"
	FollowUpRunning   = "running"
	FollowUpDone      = "done"
	FollowUpNeedsUser = "needs_user"
	FollowUpCancelled = "cancelled"
)

const (
	FollowUpMaxQuestion  = 1000
	FollowUpMaxCondition = 300
	followUpMaxAhead     = 180 * 24 * time.Hour
	// FollowUpConditionLife gerçekleşmeyen koşulun kaç gün sonra kullanıcıya sorulacağıdır.
	FollowUpConditionLife = 30 * 24 * time.Hour
)

// ErrFollowUp takip isteğinin geçersiz olduğunu söyler.
var ErrFollowUp = errors.New("geçersiz takip")

// FollowUp bir maddeye kurulan çalar saattir: zamanı gelince (ya da koşulu gerçekleşince) yalnız okuyan bir ajan Question'a bakar.
type FollowUp struct {
	ID       int64  `json:"id"`
	Key      string `json:"key"`
	Question string `json:"question"`
	// Condition doluysa önce o beklenir ("DOES-1 bitince"); Met gerçekleştiğini söyler.
	Condition string     `json:"condition,omitempty"`
	Met       bool       `json:"met,omitempty"`
	DueAt     *time.Time `json:"due_at,omitempty"`
	// NextAt sıradaki bakışın zamanıdır.
	NextAt    time.Time  `json:"next_at"`
	Status    string     `json:"status"`
	Source    string     `json:"source"`
	SessionID string     `json:"session_id,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	CheckedAt *time.Time `json:"checked_at,omitempty"`
	// Attempts "henüz belli değil" sonucunun, Fails yapılamayan bakışın sayısıdır.
	Attempts int    `json:"attempts,omitempty"`
	Fails    int    `json:"-"`
	Result   string `json:"result,omitempty"`
	Evidence string `json:"evidence,omitempty"`
	// Replaced kontrolün yenilediği Sıradaki alanının önceki tam metnidir: yanlış yazıldıysa geri konabilsin.
	Replaced string `json:"replaced,omitempty"`
	// Forced kullanıcının "Şimdi bak" dediğini söyler: saat duraklatılmışken de çalışır.
	Forced bool `json:"-"`
	// Dir takibi kuran sohbetin klasörüdür; kontrol orada çalışır.
	Dir string `json:"-"`
	// RunSession son bakışı yapan sohbettir.
	RunSession string `json:"run_session,omitempty"`
}

// NormalizeFollowUp yeni takibi denetler ve ilk bakış zamanını koyar.
func NormalizeFollowUp(f FollowUp, now time.Time) (FollowUp, error) {
	bad := func(text string) (FollowUp, error) { return f, errors.Join(ErrFollowUp, errors.New(text)) }
	f.Key = NormalizeWorkItemKey(f.Key)
	f.Question, f.Condition = strings.TrimSpace(f.Question), strings.TrimSpace(f.Condition)
	switch {
	case !ValidWorkItemKey(f.Key):
		return bad("madde anahtarı HOT-123 biçiminde olmalı")
	case f.Question == "" || utf8.RuneCountInString(f.Question) > FollowUpMaxQuestion:
		return bad("neye bakılacağı 1-1000 karakter olmalı")
	case utf8.RuneCountInString(f.Condition) > FollowUpMaxCondition:
		return bad("koşul en çok 300 karakter olabilir")
	case f.DueAt == nil && f.Condition == "":
		return bad("bir tarih ya da koşul ver")
	case f.DueAt != nil && f.DueAt.Before(now.Add(-5*time.Minute)):
		return bad("tarih geçmişte")
	case f.DueAt != nil && f.DueAt.After(now.Add(followUpMaxAhead)):
		return bad("tarih en çok 180 gün sonra olabilir")
	}
	f.Status, f.Met, f.CreatedAt, f.UpdatedAt = FollowUpWaiting, false, now, now
	if f.DueAt != nil {
		f.NextAt = *f.DueAt
	} else {
		f.NextAt = NextConditionCheck(now)
	}
	return f, nil
}

// conditionSlots koşulların yoklandığı yerel saatlerdir (dakika olarak).
var conditionSlots = []int{9*60 + 30, 13*60 + 30, 17*60 + 30}

// NextConditionCheck now'dan sonraki ilk koşul yoklama saatidir. Bütün koşullar aynı saatlerde ve tek bir ajanla yoklanır.
func NextConditionCheck(now time.Time) time.Time {
	local := now.Local()
	for day := 0; ; day++ {
		for _, minute := range conditionSlots {
			at := time.Date(local.Year(), local.Month(), local.Day()+day, minute/60, minute%60, 0, 0, time.Local)
			if at.After(now) {
				return at
			}
		}
	}
}
