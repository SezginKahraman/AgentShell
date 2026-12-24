package domain

import "time"

// OpenChat bu makinede açık olan bir Claude Code sohbetidir. StartedAt sürecin başladığı andır: pencere yenilenince değişir.
type OpenChat struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Cwd       string    `json:"cwd"`
	Busy      bool      `json:"busy"`
	StartedAt time.Time `json:"started_at"`
}
