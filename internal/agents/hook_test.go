package agents

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func loadFixture(t *testing.T, name string) HookInput {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	var h HookInput
	if err = json.Unmarshal(raw, &h); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return h
}

func TestHookInputDecodesFixtures(t *testing.T) {
	cases := []struct {
		file  string
		event string
		check func(t *testing.T, h HookInput)
	}{
		{"session_start.json", "SessionStart", func(t *testing.T, h HookInput) {
			if h.Source != "startup" || h.Model == "" {
				t.Errorf("source=%q model=%q", h.Source, h.Model)
			}
		}},
		{"user_prompt_submit.json", "UserPromptSubmit", func(t *testing.T, h HookInput) {
			if h.SessionTitle == "" || h.PromptID == "" {
				t.Errorf("title=%q prompt=%q", h.SessionTitle, h.PromptID)
			}
		}},
		{"post_tool_use_bash.json", "PostToolUse", func(t *testing.T, h HookInput) {
			if h.ToolName != "Bash" || h.DurationMS != 4210 || len(h.ToolInput) == 0 || len(h.ToolResponse) == 0 {
				t.Errorf("%+v", h)
			}
		}},
		{"post_tool_use_mcp.json", "PostToolUse", func(t *testing.T, h HookInput) {
			// tool_response MCP araçlarında dizi olabilir: ham JSON olarak korunmalı.
			if h.MCPServer != "jenkins" || h.ToolName != "mcp__jenkins__triggerBuild" || len(h.ToolResponse) == 0 || h.ToolResponse[0] != '[' {
				t.Errorf("%+v", h)
			}
		}},
		{"post_tool_use_subagent.json", "PostToolUse", func(t *testing.T, h HookInput) {
			if h.AgentID == "" || h.AgentType != "Explore" {
				t.Errorf("agent=%q type=%q", h.AgentID, h.AgentType)
			}
		}},
		{"notification_permission.json", "Notification", func(t *testing.T, h HookInput) {
			if h.NotificationType != "permission_prompt" || h.Message == "" {
				t.Errorf("%+v", h)
			}
		}},
		{"stop.json", "Stop", nil},
		{"session_end.json", "SessionEnd", func(t *testing.T, h HookInput) {
			if h.Reason == "" {
				t.Error("reason boş")
			}
		}},
	}
	for _, c := range cases {
		h := loadFixture(t, c.file)
		if h.HookEventName != c.event || h.SessionID == "" || h.TranscriptPath == "" || h.Cwd == "" {
			t.Errorf("%s: ortak alanlar eksik: %+v", c.file, h)
		}
		if err := h.Validate(); err != nil {
			t.Errorf("%s: %v", c.file, err)
		}
		if c.check != nil {
			c.check(t, h)
		}
	}
}

func TestHookInputIgnoresUnknownFields(t *testing.T) {
	var h HookInput
	if err := json.Unmarshal([]byte(`{"session_id":"s","hook_event_name":"Stop","brand_new_field":{"a":1}}`), &h); err != nil {
		t.Fatal(err)
	}
	if h.SessionID != "s" {
		t.Fatalf("%+v", h)
	}
}

func TestHookInputValidate(t *testing.T) {
	if err := (HookInput{HookEventName: "Stop"}).Validate(); err == nil {
		t.Error("session_id yokken hata beklenirdi")
	}
	if err := (HookInput{SessionID: "s"}).Validate(); err == nil {
		t.Error("hook_event_name yokken hata beklenirdi")
	}
	if err := (HookInput{SessionID: "s", HookEventName: "Stop"}).Validate(); err != nil {
		t.Error(err)
	}
}

func TestNextState(t *testing.T) {
	cases := []struct {
		name    string
		current string
		in      HookInput
		want    string
	}{
		{"prompt", "your_turn", HookInput{HookEventName: "UserPromptSubmit"}, "working"},
		{"pre tool", "your_turn", HookInput{HookEventName: "PreToolUse"}, "working"},
		{"post tool", "needs_approval", HookInput{HookEventName: "PostToolUse"}, "working"},
		{"tool failure", "your_turn", HookInput{HookEventName: "PostToolUseFailure"}, "working"},
		{"subagent start", "your_turn", HookInput{HookEventName: "SubagentStart"}, "working"},
		{"subagent stop", "your_turn", HookInput{HookEventName: "SubagentStop"}, "working"},
		{"permission prompt", "working", HookInput{HookEventName: "Notification", NotificationType: "permission_prompt"}, "needs_approval"},
		{"elicitation", "working", HookInput{HookEventName: "Notification", NotificationType: "elicitation_dialog"}, "needs_approval"},
		{"idle prompt", "working", HookInput{HookEventName: "Notification", NotificationType: "idle_prompt"}, "your_turn"},
		{"other notification keeps state", "working", HookInput{HookEventName: "Notification", NotificationType: "auth_success"}, "working"},
		{"stop", "working", HookInput{HookEventName: "Stop"}, "your_turn"},
		{"session end", "working", HookInput{HookEventName: "SessionEnd"}, "ended"},
		{"session start", "", HookInput{HookEventName: "SessionStart"}, "your_turn"},
		{"unknown keeps state", "working", HookInput{HookEventName: "PreCompact"}, "working"},
	}
	for _, c := range cases {
		if got := NextState(c.current, c.in); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
