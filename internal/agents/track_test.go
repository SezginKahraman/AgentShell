package agents

import "testing"

func TestTrackCommand(t *testing.T) {
	cases := []struct {
		prompt string
		action string
		ok     bool
	}{
		{"/agentshell:track", "track", true},
		{"/agentshell:untrack", "untrack", true},
		{"/agentshell:track ", "track", true},
		{"  /agentshell:track", "track", true},
		{"\n/agentshell:untrack\n", "untrack", true},
		{"/agentshell:track bu sohbeti izle", "track", true},
		{"/agentshell:untrack neden olmasın", "untrack", true},
		{"/agentshell:tracker", "", false},
		{"/agentshell:trackfoo bar", "", false},
		{"/agentshell:untracked", "", false},
		{"please /agentshell:track", "", false},
		{"/AgentShell:track", "", false},
		{"/agentshell:", "", false},
		{"/track", "", false},
		{"", "", false},
		{"merhaba dünya", "", false},
	}
	for _, c := range cases {
		action, ok := TrackCommand(c.prompt)
		if action != c.action || ok != c.ok {
			t.Errorf("TrackCommand(%q) = %q, %v; want %q, %v", c.prompt, action, ok, c.action, c.ok)
		}
	}
}

func TestHookFixturesDecodeLikeTheRealPayloads(t *testing.T) {
	prompt := loadFixture(t, "user_prompt_submit_track.json")
	if prompt.HookEventName != "UserPromptSubmit" || prompt.Prompt != "/agentshell:track" || prompt.PromptID == "" || prompt.SessionID == "" {
		t.Fatalf("%+v", prompt)
	}
	if action, ok := TrackCommand(prompt.Prompt); !ok || action != "track" {
		t.Fatalf("gerçek yük izleme komutu olarak tanınmalı: %q %v", action, ok)
	}
	for _, name := range []string{"session_start_startup.json", "session_start_resume.json"} {
		h := loadFixture(t, name)
		if h.HookEventName != "SessionStart" || h.Model != "" || h.Prompt != "" || h.Validate() != nil {
			t.Errorf("%s: %+v", name, h)
		}
	}
	if resume := loadFixture(t, "session_start_resume.json"); resume.Source != "resume" || resume.SessionTitle != "AgentShell" {
		t.Errorf("resume: %+v", resume)
	}
}
