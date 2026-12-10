package agents

import (
	"encoding/json"
	"strings"
	"testing"
)

func call(t *testing.T, tool string, input, response any) HookInput {
	t.Helper()
	h := HookInput{SessionID: "s", HookEventName: "PostToolUse", ToolName: tool, Cwd: "/p"}
	var err error
	if input != nil {
		if h.ToolInput, err = json.Marshal(input); err != nil {
			t.Fatal(err)
		}
	}
	if response != nil {
		if h.ToolResponse, err = json.Marshal(response); err != nil {
			t.Fatal(err)
		}
	}
	return h
}

// mcpText MCP araç yanıtının biçimini üretir: metin bloklarından oluşan dizi.
func mcpText(payload any) []map[string]string {
	raw, _ := json.Marshal(payload)
	return []map[string]string{{"type": "text", "text": string(raw)}}
}

func bash(t *testing.T, command string, stdout string) HookInput {
	return call(t, "Bash", map[string]any{"command": command}, map[string]any{"stdout": stdout, "stderr": "", "interrupted": false})
}

func TestClassifyRules(t *testing.T) {
	goOut := "ok  \texample/a\t0.2s\nok  \texample/b\t0.3s\n?   \texample/c\t[no test files]\n"
	cases := []struct {
		name    string
		in      HookInput
		kind    string
		summary string
		refKey  string
		refVal  any
	}{
		{"env_up stack", call(t, "mcp__agentshell__start_stack", map[string]any{"id": "stk1"},
			mcpText(map[string]any{"name": "Booking / Funnel", "runs": []map[string]any{{"id": "run-1", "status": "running"}, {"id": "run-2", "status": "running"}}})),
			"env_up", "Lokal ortamı kaldırdı: Booking / Funnel", "stack", "Booking / Funnel"},
		{"env_up plugin form command", call(t, "mcp__plugin_x_agentshell__start_command", map[string]any{"id": "cmd1"}, mcpText(map[string]any{"id": "run-9", "status": "running"})),
			"env_up", "Lokal ortamı kaldırdı", "command", "cmd1"},
		{"test_run go", bash(t, "cd /repo && go test ./...", goOut), "test_run", "Unit testler", "runner", "go test"},
		{"test_run agentshell run", call(t, "mcp__agentshell__run", map[string]any{"command": "npx vitest run", "cwd": "/repo"},
			mcpText(map[string]any{"id": "r", "status": "completed", "exit_code": 0})), "test_run", "Unit testler", "runner", "vitest"},
		{"test_run playwright", bash(t, "npx playwright test", "  3 passed (4s)"), "test_run", "E2E testler", "runner", "playwright test"},
		{"test_run check", call(t, "mcp__agentshell__run_check", map[string]any{"id": "c1"}, mcpText(map[string]any{"status": "completed"})), "test_run", "Kontrol", "runner", "check"},
		{"browser_test", call(t, "mcp__plugin_playwright_playwright__browser_take_screenshot", map[string]any{"filename": "/tmp/shot.png"}, nil),
			"browser_test", "Tarayıcıda test: browser_take_screenshot", "screenshot", "/tmp/shot.png"},
		{"browser_test chrome", call(t, "mcp__claude-in-chrome__navigate", map[string]any{"url": "https://x"}, nil), "browser_test", "Tarayıcıda test", "", nil},
		{"commit", bash(t, `git commit -m "HOT-38017 yatak tipi

ek satır"`, "[feature/x abc123] HOT-38017 yatak tipi"), "commit", "Commit: HOT-38017 yatak tipi", "message", "HOT-38017 yatak tipi"},
		{"commit heredoc", bash(t, "git commit -F - <<'EOF'\nHOT-5 baslik\n\ngovde\nEOF", ""), "commit", "Commit: HOT-5 baslik", "message", "HOT-5 baslik"},
		{"push", bash(t, "git push -u origin feature/HOT-38017", ""), "push", "Push: feature/HOT-38017", "branch", "feature/HOT-38017"},
		{"tag", bash(t, `git tag -a v16.3.42-stage -m "HOT-1 stage"`, ""), "tag", "Stage tag v16.3.42-stage", "tag", "v16.3.42-stage"},
		{"mr gitlab tool", call(t, "mcp__gitlab__create_merge_request", map[string]any{"project_id": "hotel"},
			mcpText(map[string]any{"iid": 7840, "web_url": "https://git.mulk.net/hotel-developers/hotel/-/merge_requests/7840"})), "mr", "MR açtı: hotel !7840", "iid", 7840},
		{"mr glab bash", bash(t, "glab mr create --fill", "https://git.mulk.net/g/hotel/-/merge_requests/12\n"), "mr", "MR açtı: hotel !12", "url", "https://git.mulk.net/g/hotel/-/merge_requests/12"},
		{"pipeline failed", call(t, "mcp__gitlab__get_pipeline", nil,
			mcpText(map[string]any{"status": "failed", "jobs": []map[string]any{{"name": "unit", "status": "success"}, {"name": "sonarqube", "status": "failed"}}})),
			"pipeline", "Pipeline düştü: sonarqube", "failed_job", "sonarqube"},
		{"deploy getBuild", call(t, "mcp__jenkins__getBuild", map[string]any{"jobFullName": "stage-deployer"}, mcpText(map[string]any{"number": 1288, "result": "SUCCESS"})),
			"deploy", "Stage'e deploy etti: stage-deployer #1288 ✓", "result", "SUCCESS"},
		{"deploy trigger", call(t, "mcp__jenkins__triggerBuild", map[string]any{"jobFullName": "stage-deployer"}, mcpText(map[string]any{"queueItemId": 5})),
			"deploy", "stage-deployer", "job", "stage-deployer"},
		{"jira transition", call(t, "mcp__weg-jira__jira_transition_issue", map[string]any{"issue_key": "HOT-38017", "transition_id": "71"}, nil),
			"jira_transition", "Jira geçişi yapıldı", "key", "HOT-38017"},
		{"activity read", call(t, "Read", map[string]any{"file_path": "internal/x.go"}, nil), "activity", "Read · internal/x.go", "", nil},
		{"activity bash", bash(t, "GITLAB_TOKEN=abc ls -la /tmp", ""), "activity", "Bash · ls", "", nil},
		{"activity mcp", call(t, "mcp__jenkins__getJob", map[string]any{"jobFullName": "x"}, nil), "activity", "getJob", "", nil},
	}
	for _, c := range cases {
		got := Classify(c.in)
		if got.Kind != c.kind {
			t.Errorf("%s: kind %q, want %q (summary %q)", c.name, got.Kind, c.kind, got.Summary)
			continue
		}
		if !strings.Contains(got.Summary, c.summary) {
			t.Errorf("%s: summary %q, want substring %q", c.name, got.Summary, c.summary)
		}
		if c.refKey != "" && got.Refs[c.refKey] != c.refVal {
			t.Errorf("%s: refs[%s] = %v, want %v (refs %v)", c.name, c.refKey, got.Refs[c.refKey], c.refVal, got.Refs)
		}
		if !got.OK && c.name != "pipeline failed" {
			t.Errorf("%s: OK false", c.name)
		}
	}
}

func TestClassifyRefs(t *testing.T) {
	stack := Classify(call(t, "mcp__agentshell__start_stack", map[string]any{"id": "stk1"},
		mcpText(map[string]any{"runs": []map[string]any{{"id": "run-1", "status": "running"}, {"id": "run-2", "status": "running"}}})))
	if ids, _ := stack.Refs["run_ids"].([]string); len(ids) != 2 || ids[0] != "run-1" {
		t.Errorf("run_ids = %v", stack.Refs["run_ids"])
	}
	commit := Classify(bash(t, `git commit -m "HOT-1 ve FLY-22 düzeltme"`, ""))
	if keys, _ := commit.Refs["keys"].([]string); len(keys) != 2 || keys[1] != "FLY-22" {
		t.Errorf("keys = %v", commit.Refs["keys"])
	}
	counts := Classify(bash(t, "go test ./...", "ok  \ta\t1s\nok  \tb\t1s\nFAIL\tc\t1s\n"))
	if counts.Refs["passed"] != 2 || counts.Refs["failed"] != 1 || counts.OK {
		t.Errorf("go counts: %+v", counts)
	}
	vitest := Classify(bash(t, "npx vitest run", " Tests  150 passed (150)\n"))
	if vitest.Refs["passed"] != 150 || !vitest.OK {
		t.Errorf("vitest: %+v", vitest)
	}
	noCounts := Classify(bash(t, "pytest", "no summary here"))
	if _, ok := noCounts.Refs["passed"]; ok {
		t.Errorf("belirsizken sayı yazılmamalı: %+v", noCounts.Refs)
	}
	deploy := Classify(call(t, "mcp__jenkins__getBuild", map[string]any{"jobFullName": "stage-deployer"}, mcpText(map[string]any{"number": 3, "result": "FAILURE"})))
	if deploy.OK || deploy.Kind != "deploy" || !strings.Contains(deploy.Summary, "✗") {
		t.Errorf("başarısız deploy: %+v", deploy)
	}
	building := Classify(call(t, "mcp__jenkins__getBuild", map[string]any{"jobFullName": "stage-deployer"}, mcpText(map[string]any{"number": 3, "building": true})))
	if building.Kind != "activity" {
		t.Errorf("sonucu olmayan build activity olmalı: %+v", building)
	}
	read := Classify(call(t, "mcp__gitlab__get_merge_request", map[string]any{"iid": 1}, nil))
	if read.Kind != "activity" {
		t.Errorf("MR okuma activity olmalı: %+v", read)
	}
	list := Classify(bash(t, "git tag --list 'v16*'", "v16.3.1\n"))
	if list.Kind != "activity" {
		t.Errorf("tag listeleme activity olmalı: %+v", list)
	}
	cargo := Classify(bash(t, "cargo test", ""))
	if cargo.Kind != "activity" {
		t.Errorf("cargo test go test sayılmamalı: %+v", cargo)
	}
}

func TestClassifyFailure(t *testing.T) {
	h := HookInput{SessionID: "s", HookEventName: "PostToolUseFailure", ToolName: "Bash", Error: "Exit code 1\nFAIL\texample/a\t0.1s",
		ToolInput: json.RawMessage(`{"command":"go test ./..."}`)}
	got := Classify(h)
	if got.Kind != "test_run" || got.OK {
		t.Fatalf("%+v", got)
	}
	if got.Refs["failed"] != 1 {
		t.Errorf("refs = %v", got.Refs)
	}
	exit := Classify(call(t, "Bash", map[string]any{"command": "go test ./..."}, map[string]any{"stdout": "", "exit_code": 2}))
	if exit.Kind != "test_run" || exit.OK {
		t.Errorf("sıfırdan farklı çıkış kodu başarısız olmalı: %+v", exit)
	}
	run := Classify(call(t, "mcp__agentshell__run", map[string]any{"command": "pytest"}, mcpText(map[string]any{"exit_code": 1})))
	if run.OK {
		t.Errorf("run çıkış kodu 1: %+v", run)
	}
}

func TestClassifyRedactsSummary(t *testing.T) {
	got := Classify(bash(t, `git commit -m "deploy API_TOKEN=abc123 done"`, ""))
	if got.Kind != "commit" || strings.Contains(got.Summary, "abc123") || strings.Contains(got.Refs["message"].(string), "abc123") {
		t.Errorf("%+v", got)
	}
	act := Classify(bash(t, "mysql -psecret -u root", ""))
	if strings.Contains(act.Summary, "secret") {
		t.Errorf("activity özeti sızdırdı: %s", act.Summary)
	}
	if n := len([]rune(Classify(call(t, "Read", map[string]any{"file_path": strings.Repeat("x", 600)}, nil)).Summary)); n > 300 {
		t.Errorf("özet %d karakter", n)
	}
}

func TestClassifyFailedPipelineIsNotOK(t *testing.T) {
	got := Classify(call(t, "mcp__gitlab__get_pipeline", nil, mcpText(map[string]any{"status": "failed"})))
	if got.Kind != "pipeline" || got.OK || got.Summary != "Pipeline düştü" {
		t.Fatalf("%+v", got)
	}
	running := Classify(call(t, "mcp__gitlab__get_pipeline", nil, mcpText(map[string]any{"status": "running"})))
	if running.Kind != "activity" {
		t.Fatalf("süren pipeline activity olmalı: %+v", running)
	}
}

func TestActivitySummaryNeverEchoesToolInput(t *testing.T) {
	run := func(command string) HookInput {
		return call(t, "mcp__agentshell__run", map[string]any{"command": command, "cwd": "/repo"}, mcpText(map[string]any{"id": "r1", "status": "running"}))
	}
	cases := []struct {
		name  string
		in    HookInput
		leaks []string
		want  string // Summary'nin tam değeri; boşsa yalnız sızıntı denetlenir
	}{
		{"agentshell run curl -u", run("curl -u admin:hunter2 https://x"), []string{"admin", "hunter2"}, "run · curl"},
		{"agentshell run env assignment", run("DB_PASS=abc ./migrate"), []string{"abc", "DB_PASS"}, "run · ./migrate"},
		{"agentshell run sshpass", run("sshpass -p secret ssh h"), []string{"secret"}, "run · sshpass"},
		{"bash env prefix", bash(t, "env DB_PASS=abc mysql", ""), []string{"abc", "DB_PASS"}, "Bash · env"},
		{"bash vault login", bash(t, "vault login s.AbC123xyz", ""), []string{"AbC123"}, "Bash · vault login"},
		{"bash second word url", bash(t, "curl https://user:pw@host/x", ""), []string{"user", "pw@"}, "Bash · curl"},
		{"bash git status", bash(t, "git status --short", ""), nil, "Bash · git status"},
		{"read keeps the path", call(t, "Read", map[string]any{"file_path": "/a/b.go"}, nil), nil, "Read · /a/b.go"},
		{"grep keeps the path, not the pattern", call(t, "Grep", map[string]any{"path": "/src", "pattern": "password=hunter2"}, nil), []string{"hunter2"}, "Grep · /src"},
		{"hot admin query", call(t, "mcp__hot-admin__hot_admin_find_booking", map[string]any{"query": "ayse@example.com", "name": "Ayşe Yılmaz"}, nil), []string{"ayse@example.com", "Ayşe", "Yılmaz"}, "hot_admin_find_booking"},
		{"jira comment body", call(t, "mcp__weg-jira__jira_add_comment", map[string]any{"issue_key": "HOT-1", "comment": "müşteri 5551234567 aradı"}, nil), []string{"5551234567", "müşteri"}, "jira_add_comment"},
		{"web fetch", call(t, "WebFetch", map[string]any{"url": "https://x/y?token=abc123"}, nil), []string{"abc123"}, "WebFetch"},
		{"browser type", call(t, "mcp__plugin_playwright_playwright__browser_type", map[string]any{"text": "p4ssw0rd!"}, nil), []string{"p4ssw0rd"}, ""},
	}
	for _, c := range cases {
		got := Classify(c.in)
		if c.name != "browser type" && got.Kind != "activity" {
			t.Errorf("%s: kind %q", c.name, got.Kind)
		}
		for _, leak := range c.leaks {
			if strings.Contains(got.Summary, leak) {
				t.Errorf("%s: %q summary'de: %q", c.name, leak, got.Summary)
			}
		}
		if c.want != "" && got.Summary != c.want {
			t.Errorf("%s: summary %q, want %q", c.name, got.Summary, c.want)
		}
	}
}

func TestTestRunnersMatchOnlyAtTheStartOfACommand(t *testing.T) {
	cases := []struct {
		command string
		kind    string
	}{
		{`cd x && go test ./...`, "test_run"},
		{`go test ./...`, "test_run"},
		{`cd /repo; npm test`, "test_run"},
		{`make build || go test ./internal/...`, "test_run"},
		{`cat out.txt | pytest -q`, "test_run"},
		{`GOFLAGS=-count=1 go test ./...`, "test_run"},
		{`./node_modules/.bin/vitest run`, "test_run"},
		{`npx playwright test --reporter=line`, "test_run"},
		{`python3 -m pytest tests`, "test_run"},
		{`printf "... go test ..."`, "activity"},
		{`echo "run go test now" && ls`, "activity"},
		{`echo 'a && go test ./...'`, "activity"},
		{`grep -rn "go test" docs/`, "activity"},
		{`cat notes.md # go test`, "activity"},
		{`git commit -F - <<'EOF'` + "\n" + `go test notları` + "\nEOF", "commit"},
		{`cargo test`, "activity"},
		{`ls go test`, "activity"},
	}
	for _, c := range cases {
		got := Classify(bash(t, c.command, ""))
		if got.Kind != c.kind {
			t.Errorf("%q: kind %q, want %q (%s)", c.command, got.Kind, c.kind, got.Summary)
		}
	}
	// AgentShell run aynı kuralı kullanır.
	run := call(t, "mcp__agentshell__run", map[string]any{"command": `printf "go test"`, "cwd": "/repo"}, mcpText(map[string]any{"id": "r", "status": "completed"}))
	if got := Classify(run); got.Kind != "activity" {
		t.Errorf("agentshell run printf: %q", got.Kind)
	}
}

func TestBrowserCallsToAgentShellItselfAreActivityButOtherLocalAppsAreTests(t *testing.T) {
	const self = "127.0.0.1:4242"
	nav := "mcp__plugin_playwright_playwright__browser_navigate"
	cases := []struct {
		tool string
		url  string
		kind string
	}{
		{nav, "http://127.0.0.1:4242/api/agents", "activity"},
		{nav, "http://localhost:4242/", "activity"},
		{nav, "http://LOCALHOST:4242/x", "activity"},
		{nav, "http://[::1]:4242/", "activity"},
		{"mcp__claude-in-chrome__navigate", "http://127.0.0.1:4242", "activity"},
		{"mcp__plugin_chrome-devtools-mcp_chrome-devtools__navigate_page", "http://localhost:4242/#/x", "activity"},
		// AgentShell'in kendi adresi dışındaki yerel uygulamalar (ör. otel arayüzü) gerçek tarayıcı testidir.
		{nav, "http://localhost:6006/otel", "browser_test"},
		{nav, "http://127.0.0.1:4173/", "browser_test"},
		{nav, "http://localhost/", "browser_test"},
		{nav, "https://stage.example.com/otel", "browser_test"},
		{nav, "https://localhost.example.com:4242/", "browser_test"},
		{nav, "https://notlocalhost/", "browser_test"},
	}
	for _, c := range cases {
		got := ClassifyFor(call(t, c.tool, map[string]any{"url": c.url}, nil), self)
		if got.Kind != c.kind {
			t.Errorf("%s %s: kind %q, want %q", c.tool, c.url, got.Kind, c.kind)
		}
	}
	// Kendi adresi bilinmiyorsa hiçbir yerel adres muaf tutulmaz.
	if got := Classify(call(t, nav, map[string]any{"url": "http://127.0.0.1:4242/api/agents"}, nil)); got.Kind != "browser_test" {
		t.Errorf("adres bilinmeden muafiyet: %q", got.Kind)
	}
	// URL taşımayan tarayıcı çağrıları (tıklama, anlık görüntü) tarayıcı testi olarak kalır.
	if got := ClassifyFor(call(t, "mcp__plugin_playwright_playwright__browser_click", map[string]any{"ref": "e5"}, nil), self); got.Kind != "browser_test" {
		t.Errorf("URL'siz çağrı: %q", got.Kind)
	}
}

func TestCommitSubjectFromOutput(t *testing.T) {
	// -F <dosya> ile yapılan commit'te mesaj komut satırında yoktur: konu satırı çıktıdaki "[dal sha] konu" satırından okunur.
	cases := []struct {
		command, output, want string
	}{
		{"git commit -F /tmp/msg.txt", "[feature/HOT-1-x a1b2c3d] HOT-1: fix\n 2 files changed, 3 insertions(+)\n", "HOT-1: fix"},
		{"git commit -F /tmp/msg.txt", "[main (root-commit) 0a1b2c3] ilk commit\n 1 file changed\n", "ilk commit"},
		{"git -C /repo commit -F ../msg", "On branch x\n[feature/y deadbee] Düzeltme: açıklama\n", "Düzeltme: açıklama"},
		{"git commit --amend --no-edit", "[master 123abcd] eski konu\n Date: Mon\n", "eski konu"},
		{"git commit -F /tmp/m", "nothing to commit, working tree clean\n", ""},
		{"git commit -F /tmp/m", "[bozuk satır\n", ""},
	}
	for _, c := range cases {
		got := Classify(bash(t, c.command, c.output))
		if got.Kind != "commit" {
			t.Errorf("%q: kind %q", c.command, got.Kind)
			continue
		}
		if msg, _ := got.Refs["message"].(string); msg != c.want {
			t.Errorf("%q: message %q, want %q", c.command, msg, c.want)
		}
	}
	// Anahtar, çıktıdaki konudan da yakalanır.
	got := Classify(bash(t, "git commit -F /tmp/m", "[feature/HOT-1-x a1b2c3d] HOT-1: fix\n"))
	if keys, _ := got.Refs["keys"].([]string); len(keys) != 1 || keys[0] != "HOT-1" {
		t.Errorf("keys = %v", got.Refs["keys"])
	}
}

func TestIsGitWriteCommand(t *testing.T) {
	yes := []string{
		"git commit -m x", "git push origin HEAD", "git checkout -b feature/x", "git switch main", "git merge master", "git rebase origin/master",
		"git cherry-pick abc123", "git tag -a v1 -m x", "git worktree add ../wt feature/x", "cd /repo && git commit -F msg", "git -C /repo push",
		"git add . && git commit -m x", "GIT_AUTHOR_NAME=x git commit -m y", "git -c user.name=a commit -m x", "make && git push -u origin feature/x",
	}
	no := []string{
		"git status", "git log --oneline", "git diff", "git branch", "git worktree list", "git fetch", "git pull", "git add .", "git stash",
		`echo "git commit -m x"`, `printf 'git push'`, "grep -rn 'git checkout' docs/", "ls git commit", "gitk commit", "cat notes # git push",
		"git commit_helper x", "",
	}
	for _, c := range yes {
		if !IsGitWriteCommand(c) {
			t.Errorf("%q yazma sayılmalı", c)
		}
	}
	for _, c := range no {
		if IsGitWriteCommand(c) {
			t.Errorf("%q yazma sayılmamalı", c)
		}
	}
}

func TestJiraTransitionFromTheRealFixtureAndItsFailures(t *testing.T) {
	h := loadFixture(t, "post_tool_use_jira_transition_issue.json")
	got := Classify(h)
	if got.Kind != "jira_transition" || got.Summary != "Jira geçişi yapıldı" || !got.OK || got.Refs["key"] != "HOT-40968" || got.Refs["transition_id"] != "241" {
		t.Fatalf("got = %+v", got)
	}
	if _, has := got.Refs["comment"]; has {
		t.Errorf("yorum metni saklanmamalı: %v", got.Refs)
	}
	// Hedef durum girdide varsa özet onu taşır.
	withTo := h
	withTo.ToolInput = json.RawMessage(`{"issue_key":"HOT-1","to":"Testing"}`)
	if got = Classify(withTo); got.Summary != "Jira: HOT-1 → Testing" || got.Refs["to"] != "Testing" {
		t.Errorf("to girdisi: %+v", got)
	}
	// Başarısız yanıtlar: üç biçimde hata gövdesi, sarmalayıcıda isError, düz "Error:" metni ve PostToolUseFailure.
	failures := map[string]string{
		"blocks":  `[{"type":"text","text":"{\"error\": \"transition not allowed\"}"}]`,
		"string":  `"{\"error\": \"transition not allowed\"}"`,
		"object":  `{"error": "transition not allowed"}`,
		"wrapper": `{"content":[{"type":"text","text":"boom"}],"isError":true}`,
		"text":    `[{"type":"text","text":"Error: 400 transition not allowed"}]`,
	}
	for name, resp := range failures {
		bad := h
		bad.ToolResponse = json.RawMessage(resp)
		if got = Classify(bad); got.OK || got.Kind != "jira_transition" {
			t.Errorf("%s başarısız sayılmalı: %+v", name, got)
		}
	}
	failedEvent := h
	failedEvent.HookEventName = "PostToolUseFailure"
	failedEvent.ToolResponse = nil
	failedEvent.Error = "Jira API 500"
	if got = Classify(failedEvent); got.OK {
		t.Errorf("PostToolUseFailure başarısız sayılmalı: %+v", got)
	}
	// Başarılı sayılan yanıtlar: gerçek olmayan gövde varsayımı yüzünden her hata olmayan yanıt kabul edilir.
	for name, resp := range map[string]string{"empty": ``, "ok-object": `{"ok": true}`, "plain": `"Transitioned HOT-1"`, "blocks-plain": `[{"type":"text","text":"done"}]`} {
		okEvent := h
		if resp == "" {
			okEvent.ToolResponse = nil
		} else {
			okEvent.ToolResponse = json.RawMessage(resp)
		}
		if got = Classify(okEvent); !got.OK {
			t.Errorf("%s başarılı sayılmalı: %+v", name, got)
		}
	}
}

func TestItemUpdateClassifiedInEveryResponseShape(t *testing.T) {
	body := map[string]any{"key": "HOT-38017", "update_id": 42, "summary": "Durum, Sıradaki güncellendi"}
	raw, _ := json.Marshal(body)
	shapes := map[string]any{
		"object":  body,
		"string":  string(raw),
		"blocks":  mcpText(body),
		"wrapper": map[string]any{"content": mcpText(body)},
	}
	for name, response := range shapes {
		h := call(t, "mcp__agentshell__update_work_item", map[string]any{"key": "HOT-38017", "status_note": "x"}, response)
		got := Classify(h)
		if got.Kind != "item_update" || got.Summary != "HOT-38017: Durum, Sıradaki güncellendi" || !got.OK || got.Refs["update_id"] != int64(42) || got.Refs["key"] != "HOT-38017" {
			t.Errorf("%s: %+v", name, got)
		}
	}
	// Plugin önekli AgentShell sunucu adı da kabul edilir; başka sunucu, değişiklik olmayan (update_id 0), hatalı ve başarısız çağrı activity kalır.
	if got := Classify(call(t, "mcp__plugin_agentshell_agentshell__update_work_item", map[string]any{"key": "HOT-1"}, body)); got.Kind != "item_update" {
		t.Errorf("plugin öneki: %+v", got)
	}
	for name, h := range map[string]HookInput{
		"other server":    call(t, "mcp__other__update_work_item", map[string]any{"key": "HOT-1"}, body),
		"nothing changed": call(t, "mcp__agentshell__update_work_item", map[string]any{"key": "HOT-1"}, map[string]any{"key": "HOT-1", "update_id": 0}),
		"error body":      call(t, "mcp__agentshell__update_work_item", map[string]any{"key": "HOT-1"}, map[string]any{"error": "x", "update_id": 3}),
		"plain text":      call(t, "mcp__agentshell__update_work_item", map[string]any{"key": "HOT-1"}, "tamam"),
	} {
		if got := Classify(h); got.Kind != "activity" {
			t.Errorf("%s: %+v", name, got)
		}
	}
	failed := call(t, "mcp__agentshell__update_work_item", map[string]any{"key": "HOT-1"}, body)
	failed.HookEventName = "PostToolUseFailure"
	if got := Classify(failed); got.Kind == "item_update" {
		t.Errorf("başarısız çağrı milestone olmamalı: %+v", got)
	}
}

func TestDeployEventsCarryEnvAndVersionWhenKnown(t *testing.T) {
	cases := []struct {
		name         string
		input        map[string]any
		response     any
		env, version string
	}{
		{"stage-deployer job with a tag parameter", map[string]any{"jobFullName": "stage-deployer", "parameters": map[string]any{"tag": "v16.3.42-stage - HOT-38017 stage"}}, mcpText(map[string]any{"number": 7, "result": "SUCCESS"}), "stage", "v16.3.42-stage"},
		{"php84 tag suffix", map[string]any{"jobFullName": "hot/deployer", "parameters": map[string]any{"tag": "v14.109.3-stage-php84.9"}}, mcpText(map[string]any{"number": 1, "result": "SUCCESS"}), "stage", "v14.109.3-stage-php84.9"},
		{"prod job", map[string]any{"jobFullName": "prod-deployer", "parameters": map[string]any{"tag": "v16.3.42"}}, mcpText(map[string]any{"number": 2, "result": "SUCCESS"}), "prod", "v16.3.42"},
		{"prod tag suffix on a generic job", map[string]any{"jobFullName": "hot/deployer", "parameters": map[string]any{"version": "v13.27.4-prod"}}, mcpText(map[string]any{"number": 3, "result": "SUCCESS"}), "prod", "v13.27.4-prod"},
		{"version only in the build text", map[string]any{"jobFullName": "stage-deployer"}, mcpText(map[string]any{"number": 4, "result": "SUCCESS", "description": "deployed v2.28.6-stage"}), "stage", "v2.28.6-stage"},
		{"unknown env and version are left out", map[string]any{"jobFullName": "hot/deployer"}, mcpText(map[string]any{"number": 5, "result": "SUCCESS"}), "", ""},
	}
	for _, c := range cases {
		got := Classify(call(t, "mcp__jenkins__getBuild", c.input, c.response))
		if got.Kind != "deploy" {
			t.Errorf("%s: %+v", c.name, got)
			continue
		}
		env, _ := got.Refs["env"].(string)
		version, _ := got.Refs["version"].(string)
		if env != c.env || version != c.version {
			t.Errorf("%s: env=%q version=%q, istenen %q %q (%v)", c.name, env, version, c.env, c.version, got.Refs)
		}
	}
	// Özet ve tür değişmedi.
	plain := Classify(call(t, "mcp__jenkins__getBuild", map[string]any{"jobFullName": "stage-deployer"}, mcpText(map[string]any{"number": 1288, "result": "SUCCESS"})))
	if plain.Summary != "Stage'e deploy etti: stage-deployer #1288 ✓" || plain.Refs["env"] != "stage" {
		t.Errorf("plain = %+v", plain)
	}
}
