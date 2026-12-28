// Package agents ajan istemcilerinden (Claude Code) gelen hook olaylarını çözer ve
// oturum durumuna, depo/anahtar bilgisine çevirir.
package agents

import (
	"encoding/json"
	"errors"
	"math"
	"strconv"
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
	PermissionMode   string          `json:"permission_mode"`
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
	// Prompt yalnız iki izleme komutuyla karşılaştırılmak için çözülür; çalışma zamanı bunu hemen siler,
	// kuyruğa, veritabanına, SSE'ye ya da günlüğe hiçbir zaman girmez.
	Prompt string `json:"prompt"`
}

// lenientString yalnız JSON string değerini kabul eder; başka bir tür gelirse boş kalır, çözme hata vermez.
type lenientString string

func (l *lenientString) UnmarshalJSON(data []byte) error {
	var s string
	if json.Unmarshal(data, &s) != nil {
		s = ""
	}
	*l = lenientString(s)
	return nil
}

// lenientInt tamsayı, ondalık sayı ya da sayı içeren string kabul eder ve ondalığı keser;
// başka bir tür ya da geçersiz değer 0 olur, çözme hata vermez.
type lenientInt int64

func (l *lenientInt) UnmarshalJSON(data []byte) error {
	*l = 0
	text := strings.TrimSpace(string(data))
	if strings.HasPrefix(text, `"`) {
		var s string
		if json.Unmarshal(data, &s) != nil {
			return nil
		}
		text = strings.TrimSpace(s)
	}
	f, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsNaN(f) || f <= math.MinInt64 || f >= math.MaxInt64 {
		return nil
	}
	*l = lenientInt(int64(f))
	return nil
}

// hookWire HookInput'un çözme sırasındaki hoşgörülü biçimidir: isteğe bağlı alanlarda beklenmeyen bir tür
// olayı kaybettirmez, yalnız o alan boş kalır.
type hookWire struct {
	SessionID        lenientString   `json:"session_id"`
	TranscriptPath   lenientString   `json:"transcript_path"`
	Cwd              lenientString   `json:"cwd"`
	PermissionMode   lenientString   `json:"permission_mode"`
	HookEventName    lenientString   `json:"hook_event_name"`
	PromptID         lenientString   `json:"prompt_id"`
	AgentID          lenientString   `json:"agent_id"`
	AgentType        lenientString   `json:"agent_type"`
	ToolName         lenientString   `json:"tool_name"`
	ToolInput        json.RawMessage `json:"tool_input"`
	ToolResponse     json.RawMessage `json:"tool_response"`
	ToolUseID        lenientString   `json:"tool_use_id"`
	DurationMS       lenientInt      `json:"duration_ms"`
	MCPServer        lenientString   `json:"mcp_server"`
	Error            lenientString   `json:"error"`
	Source           lenientString   `json:"source"`
	Model            lenientString   `json:"model"`
	SessionTitle     lenientString   `json:"session_title"`
	NotificationType lenientString   `json:"notification_type"`
	Reason           lenientString   `json:"reason"`
	Message          lenientString   `json:"message"`
	Prompt           lenientString   `json:"prompt"`
}

// UnmarshalJSON olayı hoşgörülü çözer: gövde bir JSON nesnesi olmalıdır, ama alanların türü gevşektir.
// Yalnız session_id ve hook_event_name zorunludur (bkz. Validate).
func (h *HookInput) UnmarshalJSON(data []byte) error {
	var w hookWire
	if err := json.Unmarshal(data, &w); err != nil {
		return err
	}
	*h = HookInput{
		SessionID: string(w.SessionID), TranscriptPath: string(w.TranscriptPath), Cwd: string(w.Cwd), PermissionMode: string(w.PermissionMode), HookEventName: string(w.HookEventName),
		PromptID: string(w.PromptID), AgentID: string(w.AgentID), AgentType: string(w.AgentType), ToolName: string(w.ToolName),
		ToolInput: w.ToolInput, ToolResponse: w.ToolResponse, ToolUseID: string(w.ToolUseID), DurationMS: int64(w.DurationMS),
		MCPServer: string(w.MCPServer), Error: string(w.Error), Source: string(w.Source), Model: string(w.Model),
		SessionTitle: string(w.SessionTitle), NotificationType: string(w.NotificationType), Reason: string(w.Reason), Message: string(w.Message), Prompt: string(w.Prompt),
	}
	return nil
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

// NextState olaydan sonraki oturum durumunu döner. Tanımsız olaylar mevcut durumu korur. SubagentStop da korur: Claude Code tur bittikten
// sonra kendi arka plan yardımcısını kapatırken de yollar, çalışıyor sayılırsa boştaki sohbet çalışıyor görünür.
func NextState(current string, h HookInput) string {
	switch h.HookEventName {
	case "UserPromptSubmit", "PreToolUse", "PostToolUse", "PostToolUseFailure", "SubagentStart":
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
