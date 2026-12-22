package agents

import (
	"encoding/json"
	"regexp"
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
		return loungeCLIPost(h), "", loungeCLIPost(h) > 0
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

var (
	loungeCLICommand = regexp.MustCompile(`agentshell["']?\s+lounge\s+post\b`)
	loungeCLIOutput  = regexp.MustCompile(`"message_id"\s*:\s*(\d+)`)
)

// loungeCLIPost sohbetin Bash ile çalıştırdığı `agentshell lounge post` komutunun yazdığı mesajın kimliğidir; öyle bir çağrı değilse 0.
func loungeCLIPost(h HookInput) int64 {
	if h.HookEventName != "PostToolUse" || h.ToolName != "Bash" {
		return 0
	}
	c := newToolCall(h)
	if !loungeCLICommand.MatchString(c.command) || !c.commandOK() {
		return 0
	}
	m := loungeCLIOutput.FindStringSubmatch(c.output)
	if m == nil {
		return 0
	}
	id, _ := strconv.ParseInt(m[1], 10, 64)
	return id
}
