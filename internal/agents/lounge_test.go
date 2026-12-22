package agents

import (
	"encoding/json"
	"testing"
)

func TestTagNameIgnoresListing(t *testing.T) {
	for command, want := range map[string]string{
		`git tag --sort=-creatordate --format '%(refname:short)' | head -3`:   "",
		`git tag --format '%(refname:short)' --sort -v:refname`:               "",
		`git tag --points-at HEAD`:                                            "",
		`git tag -n5 v1.2.3`:                                                  "",
		`git tag -a v1.2.3-stage -m "HOT-1"`:                                  "v1.2.3-stage",
		"cat > a.go <<'E'\n// `git tag -a v9.9.9` örneği\nE":                  "",
		`git tag -a v1.2.6 -m "fix -n handling"`:                              "v1.2.6",
		`echo "git tag v9.9.9"`:                                               "",
		`git tag --contains cce45c63c8`:                                       "",
		`cd /x && git -C /y tag -a v1.2.5 -m "a b" && git push origin v1.2.5`: "v1.2.5",
		`git tag v1.2.4`:                                                      "v1.2.4",
	} {
		if got := tagName(command); got != want {
			t.Errorf("%s: %q, beklenen %q", command, got, want)
		}
	}
}

func TestLoungePostFromTheCommandLine(t *testing.T) {
	call := func(command, output string) int64 {
		input, _ := json.Marshal(map[string]string{"command": command})
		response, _ := json.Marshal(map[string]string{"stdout": output})
		id, _, _ := LoungePost(HookInput{SessionID: "s", HookEventName: "PostToolUse", ToolName: "Bash", ToolInput: input, ToolResponse: response})
		return id
	}
	if got := call(`/x/bin/agentshell lounge post -reply-to 4 "tamam"`, "{\n  \"message_id\": 12\n}"); got != 12 {
		t.Fatalf("id = %d", got)
	}
	if got := call(`cat kayit.json`, `{"message_id": 12}`); got != 0 {
		t.Fatalf("başka komut mesajı sahiplenmemeli: %d", got)
	}
}
