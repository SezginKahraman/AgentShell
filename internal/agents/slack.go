package agents

import (
	"encoding/json"
	"regexp"
	"strings"
)

// slackSendTool Slack'e mesaj yazan araçlardır.
var slackSendTool = regexp.MustCompile("^mcp__.*slack_(send|schedule)_message$")

// SendsSlack aracın Slack'e mesaj yazıp yazmadığını söyler.
func SendsSlack(tool string) bool { return slackSendTool.MatchString(tool) }

// SlackSendCall Slack'e mesaj yazan bir araç çağrısının girdisidir; öyle bir çağrı değilse ok false.
func SlackSendCall(h HookInput) (target, thread, text string, ok bool) {
	if !SendsSlack(h.ToolName) {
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
