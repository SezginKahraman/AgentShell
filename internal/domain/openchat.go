package domain

import (
	"encoding/json"
	"errors"
	"time"
)

// Claude Code'un çalıştığı uygulamalar. Terminaldeki sohbetin penceresi dışarıdan açılamaz.
const (
	AppVSCode   = "vscode"
	AppDesktop  = "desktop"
	AppTerminal = "terminal"
)

// ErrClaudeApp claude_app ayarı bilinmeyen bir uygulamaysa döner.
var ErrClaudeApp = errors.New("claude_app must be empty, vscode or desktop")

// ValidateClaudeApp boş (kendiliğinden), vscode ya da desktop değerini kabul eder.
func ValidateClaudeApp(app string) error {
	if app != "" && app != AppVSCode && app != AppDesktop {
		return ErrClaudeApp
	}
	return nil
}

// ChatAsk AgentShell'in çalıştırdığı bir sohbetin kullanıcıdan beklediği araç iznidir.
type ChatAsk struct {
	ID, Tool string
	Input    json.RawMessage
	// Helper isteyenin sohbetin alt ajanı olduğunu söyler.
	Helper bool
	At     time.Time
}

// OpenChat bu makinedeki bir Claude Code sohbetidir. Açıksa StartedAt sürecin başladığı andır (pencere yenilenince değişir), kapalıysa Closed doludur.
type OpenChat struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	PID       int       `json:"-"`
	Cwd       string    `json:"cwd"`
	Busy      bool      `json:"busy"`
	StartedAt time.Time `json:"started_at"`
	Closed    bool      `json:"closed,omitempty"`
	// App sohbetin açık olduğu, kapalıysa açılacağı uygulamadır (AppVSCode, AppDesktop, AppTerminal).
	App string `json:"app,omitempty"`
	// LastAt kapalı sohbetin son yazıldığı andır; Transcript konuşma dosyasıdır.
	LastAt     time.Time `json:"last_at,omitzero"`
	Transcript string    `json:"-"`
}
