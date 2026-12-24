package domain

import "time"

// OpenChat bu makinedeki bir Claude Code sohbetidir. Açıksa StartedAt sürecin başladığı andır (pencere yenilenince değişir), kapalıysa Closed doludur.
type OpenChat struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	PID       int       `json:"-"`
	Cwd       string    `json:"cwd"`
	Busy      bool      `json:"busy"`
	StartedAt time.Time `json:"started_at"`
	Closed    bool      `json:"closed,omitempty"`
	// LastAt kapalı sohbetin son yazıldığı andır; Transcript konuşma dosyasıdır.
	LastAt     time.Time `json:"last_at,omitzero"`
	Transcript string    `json:"-"`
}
