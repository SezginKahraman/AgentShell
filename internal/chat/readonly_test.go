package chat

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadOnlyToolAllowsReadsAndNothingElse(t *testing.T) {
	bash := func(command string) (string, string) {
		raw, _ := json.Marshal(map[string]string{"command": command})
		return "Bash", string(raw)
	}
	check := func(want bool, name, input string) {
		t.Helper()
		if got := ReadOnlyTool(name, json.RawMessage(input)); got != want {
			t.Errorf("%s %s = %v, want %v", name, input, got, want)
		}
	}
	for _, name := range []string{"ToolSearch", "StructuredOutput", "mcp__weg-jira__jira_get_issue", "mcp__weg-jira__jira_search", "mcp__enuygun-prod-kibana__opensearch_search",
		"mcp__jenkins__getBuildLog", "mcp__graylog__graylog_search", "mcp__claude_ai_Slack__slack_read_thread", "mcp__rancher-gcp__pods_log", "mcp__hot-admin__hot_admin_winner_logs",
		"mcp__hot-admin__hot_admin_hotel_sellability", "mcp__hot-admin__hot_admin_hotel_index_state", "mcp__enuygun-prod-kibana__opensearch_get_index_mapping", "mcp__weg-confluence__confluence_get_page", "mcp__rancher-gcp__pods_top", "mcp__agentshell__get_work_item", "mcp__grafana__query_prometheus", "mcp__newrelic__execute_nrql_query", "mcp__codebase-memory-mcp__trace_path"} {
		check(true, name, `{}`)
	}
	for _, name := range []string{"Write", "Edit", "NotebookEdit", "Agent", "Task", "WebFetch", "SendMessage", "CronCreate", "", "mcp__x", "mcp__weg-jira__jira_add_comment", "mcp__weg-jira__jira_transition_issue",
		"mcp__claude_ai_Slack__slack_send_message", "mcp__claude_ai_Slack__slack_schedule_message", "mcp__jenkins__triggerBuild", "mcp__jenkins__rebuildBuild", "mcp__rancher-gcp__pods_exec",
		"mcp__rancher-gcp__pods_delete", "mcp__rancher-gcp__resources_scale", "mcp__enuygun-prod-kibana__opensearch_execute_monitor", "mcp__hot-admin__hot_admin_booking_page",
		"mcp__agentshell__run", "mcp__agentshell__update_work_item", "mcp__agentshell__post_to_lounge", "mcp__agentshell__run_http_request", "mcp__claude_ai_Gmail__get_message",
		"mcp__plugin_playwright_playwright__browser_navigate", "mcp__weg-jira__garip", "mcp__claude_ai_Claude_Data__certify_query", "mcp__claude_ai_Enuygun__get_user_profile", "mcp__claude_ai_Slack__slack_search_public_and_private", "mcp__claude_ai_Slack__slack_read_user_profile", "mcp__x__toggle_state", "mcp__x__hotel_state_flip", "Grep", "mcp__codebase-memory-mcp__index_repository", "mcp__agentshell__add_follow_up"} {
		check(false, name, `{}`)
	}
	check(true, "mcp__rancher-gcp__resources_get", `{"kind":"Deployment"}`)
	check(false, "mcp__rancher-gcp__resources_get", `{"kind": "Secret","name":"x"}`)
	check(false, "mcp__rancher-gcp__resources_get", `{"kind":"ConfigMap"}`)
	check(true, "mcp__claude_ai_Slack__slack_read_channel", `{"channel_id":"C0123ABCD"}`)
	check(false, "mcp__claude_ai_Slack__slack_read_channel", `{"channel_id":"D0123ABCD"}`)
	check(false, "mcp__claude_ai_Slack__slack_read_channel", `{"channel_id": "U0123ABCD"}`)
	dir := t.TempDir()
	link := filepath.Join(dir, "ayar")
	if err := errors.Join(os.WriteFile(filepath.Join(dir, ".env"), nil, 0o600), os.Symlink(filepath.Join(dir, ".env"), link)); err != nil {
		t.Fatal(err)
	}
	check(false, "Read", `{"file_path":"`+link+`"}`)
	check(false, "Bash", `{"command":"cat `+link+`"}`)
	for path, want := range map[string]bool{"/x/main.go": true, "/x/.env": false, "/x/.env.local": false, "/h/.ssh/id_rsa": false, "/h/.netrc": false, "/h/.vault-token": false, "/h/.claude.json": false, "/h/.kube/config": false,
		"/h/.agentshell/x": false, "/h/projects/.claude/lessons/a.md": true, "/h/projects/.claude/CLAUDE.md": true, "/h/projects/.claude/settings.json": false, "/h/hotel/.gitlab-ci.yml": true, "/h/hotel/.worktrees/x/main.go": true} {
		check(want, "Read", `{"file_path":"`+path+`"}`)
	}
	check(true, "Glob", `{"pattern":"**/*.go","path":"/x"}`)
	check(false, "Glob", `{"pattern":"**/.env*"}`)
	for _, command := range []string{"git log --oneline -5", "git -C /x/hotel show v16.13.33 --stat", `git log --grep=HOT-1 -3 "origin/master"`, "git ls-remote --tags origin", "git ls-remote origin refs/tags/v1", "git grep -n 'a|b' -- internal", "git -C /x/hotel grep -rnE -A5 snooze -- src", "git grep -il -C 3 -e x", "git log --since=2026-12-01 --stat", "ls -la /x", "tail -200 /x/log", "date +%H:%M", "date",
		`bash ~/projects/.claude/skills/git-access/scripts/gl-api.sh "/projects/hot%2Fhotel/merge_requests/8132"`, "~/projects/.claude/skills/git-access/scripts/gl-api.sh /user"} {
		name, input := bash(command)
		check(true, name, input)
	}
	for _, command := range []string{"", "touch x", "rm -rf /", "git push", "git tag v1", "git branch -D x", "git log --output=/x", "git -c core.pager=x log", "git log '--out'put=/x", "git log --outp=/x", "git log --ext-d", "ls 'a'b", `git log --grep="HOT-1 fix"`, "git log; touch x", "git log\ntouch x", "ls && rm x", "cat a > b",
		"cat ~/projects/.env", "cat /x/.env.local", "head id_rsa", `cat "$(touch x)"`, "ls `touch x`", "echo $HOME", "cat $X", `grep a "b`, "curl http://x", "find / -delete", "git ls-remote ext::sh", "git ls-remote https://x origin",
		"git ls-remote --u 'touch PWNED;' . origin", "git ls-remote --up 'touch x' origin", "git ls-remote . origin", "git ls-remote origin --upload-pack=x", "git ls-remote --exec=x origin", "git grep -O x", "git grep -nO x", "git grep -Oless x", "git grep --open-files-in-pager=x y", "git log --no-index", "git status --foo",
		"cat .en[v]", "cat .en?", "cat /h/.netrc", "cat /h/.vault-token", "cat /h/.claude.json", "grep -r TOKEN /h/projects", "grep -Rn x /h", "grep --recursive x /h", "grep -f /x /y", "tail -f /x", "PATH=/x ls", "ls {a,b}",
		"git fetch", "date -s x", "date 0101", "~/projects/.claude/skills/git-access/scripts/gl-api.sh /projects/1 POST", "~/projects/.claude/skills/git-access/scripts/gl-api.sh /projects/1 -X", "/tmp/gl-api.sh /user", "bash /tmp/r/projects/.claude/skills/git-access/scripts/gl-api.sh /user", "~/projects/.claude/skills/git-access/scripts/gl-api.sh /projects/1/variables", "~/projects/.claude/skills/git-access/scripts/gl-api.sh /projects/1/pipelines/2/variables",
		"grep API_KEY /h/projects/hotel", "grep -d recurse K /h", "grep -9 K /h", "cat /h/.agentshell/agentshell.db", "ls /h/.agentshell", "head -5 /h/.agentshell/files/a1/not.txt", "cat /h/.agentshell/files/../agentshell.db", "cat /h/.claude/skills/../projects/x.jsonl", "cat /h/.config/gh/hosts.yml", "cat /h/.pgpass", "cat /h/.zshrc", "cat /h/.claude/projects/x.jsonl", "ls /h/.claude", "~/x/ls /", "c'a't x", "sh -c ls", "bash x.sh"} {
		name, input := bash(command)
		check(false, name, input)
	}
	check(false, "Bash", `{"command":"ls","run_in_background":true}`)
	check(false, "Bash", `{"command":"ls","dangerouslyDisableSandbox":true}`)
	check(false, "Bash", `bozuk`)
}

func TestGuardReplyDeniesWhatItCannotRead(t *testing.T) {
	if got := string(GuardReply([]byte(`{"tool_name":"Read","tool_input":{"file_path":"/x"}}`), false)); !strings.Contains(got, `"permissionDecision":"allow"`) {
		t.Error(got)
	}
	for _, input := range []string{``, `x`, `{}`, `{"tool_name":"Write","tool_input":{}}`} {
		if got := string(GuardReply([]byte(input), false)); !strings.Contains(got, `"permissionDecision":"deny"`) {
			t.Errorf("%q: %s", input, got)
		}
	}
}

// Özel yazışma yalnız kullanıcının izin verdiği nöbetçide okunur; o da yalnız okuyabilir.
func TestPrivateSlackOpensOnlyReading(t *testing.T) {
	for _, c := range []struct {
		call    string
		private bool
		want    string
	}{
		{`{"tool_name":"mcp__claude_ai_Slack__slack_read_channel","tool_input":{"channel_id":"D0123ABCD"}}`, false, "deny"},
		{`{"tool_name":"mcp__claude_ai_Slack__slack_read_channel","tool_input":{"channel_id":"D0123ABCD"}}`, true, "allow"},
		{`{"tool_name":"mcp__claude_ai_Slack__slack_search_public_and_private","tool_input":{}}`, true, "allow"},
		{`{"tool_name":"mcp__claude_ai_Slack__slack_send_message","tool_input":{"channel_id":"D0123ABCD"}}`, true, "deny"},
		{`{"tool_name":"mcp__claude_ai_Gmail__search_threads","tool_input":{}}`, true, "deny"},
		{`{"tool_name":"Read","tool_input":{"file_path":"/x/.env"}}`, true, "deny"},
	} {
		if got := string(GuardReply([]byte(c.call), c.private)); !strings.Contains(got, `"permissionDecision":"`+c.want+`"`) {
			t.Errorf("%s private=%v: %s", c.call, c.private, got)
		}
	}
}

func TestAttachedFilesOpenOnlyForThePrivateWatcher(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for path, text := range map[string]string{".agentshell/files/a1/not.txt": "ek", ".agentshell/agentshell.db": "db"} {
		_ = os.MkdirAll(filepath.Dir(filepath.Join(home, path)), 0o755)
		if err := os.WriteFile(filepath.Join(home, path), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(home, ".agentshell", "agentshell.db"), filepath.Join(home, ".agentshell", "files", "link")); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		path    string
		private bool
		want    string
	}{
		{"files/a1/not.txt", true, "allow"}, {"files/a1/not.txt", false, "deny"}, {"files/../agentshell.db", true, "deny"}, {"files/link", true, "deny"}, {"agentshell.db", true, "deny"},
	} {
		call := `{"tool_name":"Read","tool_input":{"file_path":"` + home + "/.agentshell/" + c.path + `"}}`
		if got := string(GuardReply([]byte(call), c.private)); !strings.Contains(got, `"permissionDecision":"`+c.want+`"`) {
			t.Errorf("%s private=%v: %s", c.path, c.private, got)
		}
	}
}
