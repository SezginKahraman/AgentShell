// Package agents ajan istemcilerinden (Claude Code) gelen hook olaylarını çözer ve
// oturum durumuna, depo/anahtar bilgisine çevirir.
package agents

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/agentshell/agentshell/internal/domain"
)

// HookInput Claude Code hook'unun stdin'e verdiği JSON'dur. Bilinmeyen alanlar yok sayılır.
// agent_id ve agent_type yalnızca alt ajanın içinden gelen olaylarda dolu olur;
// tool_input ve tool_response araca özgü olduğundan ham JSON olarak tutulur.
type HookInput struct {
	SessionID        string          `json:"session_id"`
	TranscriptPath   string          `json:"transcript_path"`
	Cwd              string          `json:"cwd"`
	HookEventName    string          `json:"hook_event_name"`
	PromptID         string          `json:"prompt_id"`
	AgentID          string          `json:"agent_id"`
	AgentType        string          `json:"agent_type"`
	ToolName         string          `json:"tool_name"`
	ToolInput        json.RawMessage `json:"tool_input"`
	ToolResponse     json.RawMessage `json:"tool_response"`
	ToolUseID        string          `json:"tool_use_id"`
	DurationMS       int64           `json:"duration_ms"`
	MCPServer        string          `json:"mcp_server"`
	Error            string          `json:"error"`
	Source           string          `json:"source"`
	Model            string          `json:"model"`
	SessionTitle     string          `json:"session_title"`
	NotificationType string          `json:"notification_type"`
	Reason           string          `json:"reason"`
	Message          string          `json:"message"`
}

// Validate oturumu ve olayı tanımlayan zorunlu alanları denetler.
func (h HookInput) Validate() error {
	if h.SessionID == "" {
		return errors.New("session_id is required")
	}
	if h.HookEventName == "" {
		return errors.New("hook_event_name is required")
	}
	return nil
}

// NextState olaydan sonraki oturum durumunu döner. Tanımsız olaylar mevcut durumu korur.
func NextState(current string, h HookInput) string {
	switch h.HookEventName {
	case "UserPromptSubmit", "PreToolUse", "PostToolUse", "PostToolUseFailure", "SubagentStart", "SubagentStop":
		return domain.AgentWorking
	case "Notification":
		if h.NotificationType == "permission_prompt" || strings.HasPrefix(h.NotificationType, "elicitation") {
			return domain.AgentNeedsApproval
		}
		if h.NotificationType == "idle_prompt" {
			return domain.AgentYourTurn
		}
	case "Stop", "SessionStart":
		return domain.AgentYourTurn
	case "SessionEnd":
		return domain.AgentEnded
	}
	return current
}
