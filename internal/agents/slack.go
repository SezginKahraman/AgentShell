package agents

import (
	"encoding/json"
	"regexp"
	"strings"
)

// SlackSendMatcher Slack'e mesaj yazan araçların kanca süzgecidir (Claude Code hooks.json matcher'ı).
const SlackSendMatcher = "mcp__.*slack_(send|schedule)_message"

var slackSendTool = regexp.MustCompile("^" + SlackSendMatcher + "$")

// SlackSendCall Slack'e mesaj yazan bir araç çağrısının girdisidir; öyle bir çağrı değilse ok false.
func SlackSendCall(h HookInput) (target, thread, text string, ok bool) {
	if !slackSendTool.MatchString(h.ToolName) {
		return "", "", "", false
	}
	var input struct {
		Channel string `json:"channel_id"`
		Thread  string `json:"thread_ts"`
		Message string `json:"message"`
		Text    string `json:"text"`
	}
	if json.Unmarshal(h.ToolInput, &input) != nil {
		return "", "", "", false
	}
	if input.Message == "" {
		input.Message = input.Text
	}
	text = strings.TrimSpace(input.Message)
	return input.Channel, input.Thread, text, input.Channel != "" && text != ""
}

var slackArchive = regexp.MustCompile(`/archives/([A-Z0-9]+)/p`)

// SlackSentChannel mesajın düştüğü kanaldır; yanıtta yoksa boş.
func SlackSentChannel(h HookInput) string {
	c := newToolCall(h)
	if m := slackArchive.FindStringSubmatch(c.output); m != nil {
		return m[1]
	}
	return ""
}
