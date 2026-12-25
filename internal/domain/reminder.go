package domain

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// Kullanıcının kendi hatırlatmasının durumları: waiting (zamanı gelmedi), due (çaldı, kullanıcı henüz kapatmadı), done (kapandı).
const (
	ReminderWaiting = "waiting"
	ReminderDue     = "due"
	ReminderDone    = "done"
)

const (
	ReminderMaxText  = 300
	reminderMaxAhead = 366 * 24 * time.Hour
)

// ErrReminder hatırlatma isteğinin geçersiz olduğunu söyler.
var ErrReminder = errors.New("geçersiz hatırlatma")

// Reminder kullanıcının kendine kurduğu hatırlatmadır: zamanı gelince bildirim çıkar ve kapatana kadar bekleyenlerde durur.
type Reminder struct {
	ID       int64     `json:"id"`
	Text     string    `json:"text"`
	At       time.Time `json:"at"`
	WorkItem string    `json:"work_item,omitempty"`
	Status   string    `json:"status"`
}

// CheckReminderTime hatırlatmanın zamanını denetler: geçmişte ya da çok ileride olamaz.
func CheckReminderTime(at, now time.Time) error {
	switch {
	case at.Before(now.Add(-time.Minute)):
		return fmt.Errorf("%w: saat geçmişte", ErrReminder)
	case at.After(now.Add(reminderMaxAhead)):
		return fmt.Errorf("%w: tarih en çok bir yıl sonra olabilir", ErrReminder)
	}
	return nil
}

// NormalizeReminder metni ve zamanı denetler; metinde geçen ilk madde anahtarı hatırlatmanın maddesidir.
func NormalizeReminder(text string, at, now time.Time) (Reminder, error) {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" || utf8.RuneCountInString(text) > ReminderMaxText {
		return Reminder{}, fmt.Errorf("%w: ne hatırlatılacağı 1-300 karakter olmalı", ErrReminder)
	}
	if err := CheckReminderTime(at, now); err != nil {
		return Reminder{}, err
	}
	return Reminder{Text: text, At: at, WorkItem: WorkItemKeyIn(text), Status: ReminderWaiting}, nil
}
