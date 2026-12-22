package agents

import (
	"encoding/json"
	"strconv"
	"strings"
)

// IsLoungePost olayın AgentShell'in post_to_lounge aracının başarılı bir çağrısı olduğunu söyler.
func IsLoungePost(hookEvent, toolName string) bool {
	return hookEvent == "PostToolUse" && strings.HasPrefix(toolName, "mcp__") && strings.Contains(toolName, "agentshell") && strings.HasSuffix(toolName, "__post_to_lounge")
}

// LoungePost bir post_to_lounge çağrısının yazdığı mesajın kimliğini ve istenen takma adı döner.
func LoungePost(h HookInput) (messageID int64, nickname string, ok bool) {
	if !IsLoungePost(h.HookEventName, h.ToolName) {
		return 0, "", false
	}
	switch v := itemUpdateObject(newToolCall(h))["message_id"].(type) {
	case float64:
		messageID = int64(v)
	case string:
		messageID, _ = strconv.ParseInt(v, 10, 64)
	}
	var input struct {
		Nickname string `json:"nickname"`
	}
	_ = json.Unmarshal(h.ToolInput, &input)
	return messageID, input.Nickname, messageID > 0
}
