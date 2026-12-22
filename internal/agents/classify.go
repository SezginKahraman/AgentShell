package agents

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/agentshell/agentshell/internal/domain"
)

// Classification bir araç çağrısının zaman çizelgesindeki karşılığıdır.
// Ham tool_input ve tool_response saklanmaz; yalnız özet ve refs kalır.
type Classification struct {
	Kind    string
	Summary string
	Refs    map[string]any
	OK      bool
}

// toolCall hook olayının kuralların okuyacağı çözülmüş hâlidir.
type toolCall struct {
	h        HookInput
	name     string         // tam araç adı
	suffix   string         // son "__" sonrası kısım (MCP dışında tam ad)
	server   string         // MCP sunucu kısmı, MCP değilse boş
	input    map[string]any // tool_input nesnesi
	command  string         // Bash ya da AgentShell run komutu
	output   string         // yanıtın düz metni (Bash stdout+stderr, MCP metin blokları, hata)
	response map[string]any // yanıttan çıkan JSON nesnesi, yoksa nil
	failed   bool           // PostToolUseFailure
	exitCode *int           // yanıtta bildirilen çıkış kodu
	selfAddr string         // AgentShell'in kendi dinleme adresi (host:port), boş olabilir
}

type classifyRule struct {
	match func(c *toolCall) bool
	build func(c *toolCall) Classification
}

// Classify çağrıyı ilk eşleşen kurala göre sınıflandırır; hiçbiri uymazsa activity döner.
// OK; PostToolUseFailure, sıfırdan farklı çıkış kodu ve başarısız Jenkins sonucunda false olur.
// Özetler RedactSummary'den geçer; çağıran kütüphane secret'larını ayrıca maskeleyebilir.
func Classify(h HookInput) Classification { return ClassifyFor(h, "") }

// ClassifyFor Classify gibidir; selfAddr AgentShell'in kendi dinleme adresidir (host:port). Tarayıcı çağrıları yalnız bu adrese
// gidiyorsa (kendi paneli ve API'si) activity sayılır; yerel başka uygulamalara (ör. localhost:6006) yapılan çağrılar
// gerçek tarayıcı testi olarak kalır. selfAddr boşsa hiçbir adres muaf tutulmaz.
func ClassifyFor(h HookInput, selfAddr string) Classification {
	c := newToolCall(h)
	c.selfAddr = selfAddr
	result := activityClassification(c)
	for _, rule := range classifyRules {
		if rule.match(c) {
			result = rule.build(c)
			break
		}
	}
	result.OK = result.OK && !c.failed
	result.Summary = RedactSummary(result.Summary, nil)
	if msg, ok := result.Refs["message"].(string); ok {
		result.Refs["message"] = RedactSummary(msg, nil)
	}
	return result
}

var classifyRules = []classifyRule{
	{isEnvUp, buildEnvUp},
	{isTestRun, buildTestRun},
	{isBrowserTest, buildBrowserTest},
	{func(c *toolCall) bool { return gitCommitPattern.MatchString(c.command) }, buildCommit},
	{func(c *toolCall) bool { return gitPushPattern.MatchString(c.command) }, buildPush},
	{func(c *toolCall) bool { return tagName(c.command) != "" }, buildTag},
	{isMR, buildMR},
	{isPipeline, buildPipeline},
	{isDeploy, buildDeploy},
	{func(c *toolCall) bool { return strings.Contains(c.name, "transition_issue") }, buildJiraTransition},
	{isItemUpdate, buildItemUpdate},
}

func newToolCall(h HookInput) *toolCall {
	c := &toolCall{h: h, name: h.ToolName, suffix: h.ToolName, failed: h.HookEventName == "PostToolUseFailure"}
	if strings.HasPrefix(h.ToolName, "mcp__") {
		if i := strings.LastIndex(h.ToolName, "__"); i > len("mcp__")-1 {
			c.suffix, c.server = h.ToolName[i+2:], h.ToolName[len("mcp__"):i]
		}
	}
	if len(h.ToolInput) > 0 {
		_ = json.Unmarshal(h.ToolInput, &c.input)
	}
	if h.ToolName == "Bash" || (c.isAgentShell() && c.suffix == "run") {
		c.command = str(c.input, "command")
	}
	c.output, c.response = decodeResponse(h.ToolResponse)
	if c.failed && h.Error != "" {
		c.output = h.Error
	}
	c.exitCode = exitCodeOf(c.response)
	return c
}

func (c *toolCall) isAgentShell() bool { return strings.Contains(c.server, "agentshell") }

// commandOK komutun çıkış kodu sıfır ya da bilinmiyorsa true döner.
func (c *toolCall) commandOK() bool { return c.exitCode == nil || *c.exitCode == 0 }

func str(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s, ok := m[k].(string); ok && s != "" {
			return s
		}
	}
	return ""
}

// decodeResponse yanıtı düz metne ve (varsa) JSON nesnesine çevirir. Bash yanıtı stdout/stderr alanlı
// bir nesnedir; MCP yanıtı ise metin bloklarından oluşur ve metin çoğu zaman JSON'dur.
func decodeResponse(raw json.RawMessage) (string, map[string]any) {
	if len(raw) == 0 {
		return "", nil
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return string(raw), nil
	}
	switch t := v.(type) {
	case string:
		return t, nil
	case map[string]any:
		if blocks, ok := t["content"].([]any); ok {
			return decodeBlocks(blocks)
		}
		var parts []string
		for _, k := range []string{"stdout", "stderr"} {
			if s, ok := t[k].(string); ok && s != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, "\n"), t
	case []any:
		return decodeBlocks(t)
	}
	return string(raw), nil
}

// decodeBlocks MCP metin bloklarını birleştirir; JSON nesnesi olan ilk blok yanıt nesnesi sayılır.
func decodeBlocks(blocks []any) (string, map[string]any) {
	var texts []string
	var obj map[string]any
	for _, b := range blocks {
		m, ok := b.(map[string]any)
		if !ok {
			continue
		}
		text, _ := m["text"].(string)
		if text == "" {
			continue
		}
		texts = append(texts, text)
		var parsed map[string]any
		if obj == nil && json.Unmarshal([]byte(text), &parsed) == nil {
			obj = parsed
		}
	}
	return strings.Join(texts, "\n"), obj
}

var exitInterpretation = regexp.MustCompile(`(?i)exit code (\d+)`)

func exitCodeOf(resp map[string]any) *int {
	for _, k := range []string{"exit_code", "exitCode", "returnCode"} {
		if n, ok := resp[k].(float64); ok {
			v := int(n)
			return &v
		}
	}
	if s, ok := resp["returnCodeInterpretation"].(string); ok {
		if m := exitInterpretation.FindStringSubmatch(s); m != nil {
			v, _ := strconv.Atoi(m[1])
			return &v
		}
	}
	return nil
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// ---- activity ----

var envAssignmentPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

// Activity özeti araç adını ve (yalnız güvenli ise) tek bir argümanı taşır; bkz. firstArgument.
func activityClassification(c *toolCall) Classification {
	summary := c.suffix
	if arg := firstArgument(c); arg != "" {
		summary += " · " + arg
	}
	return Classification{Kind: "activity", Summary: summary, OK: true}
}

// pathArgumentTools dosya yolu gösteren yerleşik araçlardır: özetlerine yalnız yol girer.
var pathArgumentTools = map[string]bool{"Read": true, "Edit": true, "Write": true, "Glob": true, "Grep": true}

// firstArgument activity özetine girecek tek güvenli argümanı döner. Girdi serbest metin ve sır taşıyabilir
// (komut satırı, arama sorgusu, yorum gövdesi), bu yüzden yalnız şunlar yazılır: dosya aracında yol;
// Bash ve AgentShell run'da komutun ilk sözcüğü, ikincisi de yalnız bayrak, atama ya da adres değilse;
// diğer bütün araçlarda hiçbir şey.
func firstArgument(c *toolCall) string {
	if c.server == "" && pathArgumentTools[c.name] {
		return firstLine(str(c.input, "file_path", "path"))
	}
	if c.command != "" {
		return commandHead(c.command)
	}
	return ""
}

// commandHead komut satırının başındaki ortam atamalarını atar ve ilk sözcüğü, uygunsa ikincisini döner.
// İkinci sözcük "-" ile başlıyorsa ya da "=" veya ":" içeriyorsa (bayrak, atama, kullanıcı:parola, adres) yazılmaz.
func commandHead(command string) string {
	var words []string
	for _, w := range strings.Fields(firstLine(command)) {
		if len(words) == 0 && envAssignmentPattern.MatchString(w) {
			continue
		}
		words = append(words, w)
		if len(words) == 2 {
			break
		}
	}
	if len(words) == 2 && (strings.HasPrefix(words[1], "-") || strings.ContainsAny(words[1], "=:")) {
		words = words[:1]
	}
	return strings.Join(words, " ")
}

// ---- env_up ----

func isEnvUp(c *toolCall) bool {
	if !c.isAgentShell() {
		return false
	}
	switch c.suffix {
	case "start_stack", "start_command", "restart_stack":
		return true
	}
	return false
}

func buildEnvUp(c *toolCall) Classification {
	name := firstNonEmpty(str(c.response, "name", "stack_name"), nestedName(c.response, "stack"), str(c.input, "id"))
	summary := "Lokal ortamı kaldırdı"
	if c.suffix == "restart_stack" {
		summary = "Lokal ortamı yeniden başlattı"
	}
	refs := map[string]any{}
	if ids := collectRunIDs(c.response); len(ids) > 0 {
		refs["run_ids"] = ids
	}
	if name != "" {
		key := "command"
		if strings.Contains(c.suffix, "stack") {
			key = "stack"
		}
		refs[key] = name
		summary += ": " + name
	}
	return Classification{Kind: "env_up", Summary: summary, Refs: refs, OK: true}
}

func nestedName(m map[string]any, key string) string {
	if nested, ok := m[key].(map[string]any); ok {
		return str(nested, "name")
	}
	return ""
}

// collectRunIDs yanıtta run'a benzeyen nesnelerin (id ile birlikte status ya da root_pid olan) ve
// run_id alanlarının değerlerini bulunma sırasıyla toplar.
func collectRunIDs(v any) []string {
	var ids []string
	seen := map[string]bool{}
	add := func(id string) {
		if id != "" && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	var walk func(v any)
	walk = func(v any) {
		switch t := v.(type) {
		case map[string]any:
			_, hasStatus := t["status"]
			_, hasPID := t["root_pid"]
			if id, ok := t["id"].(string); ok && (hasStatus || hasPID) {
				add(id)
			}
			if id, ok := t["run_id"].(string); ok {
				add(id)
			}
			keys := make([]string, 0, len(t))
			for k := range t {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				walk(t[k])
			}
		case []any:
			for _, item := range t {
				walk(item)
			}
		}
	}
	walk(v)
	return ids
}

// ---- test_run ----

type testRunner struct {
	name    string
	label   string
	pattern *regexp.Regexp
}

func newRunner(needle, name, label string) testRunner {
	return newRunnerExpr(strings.ReplaceAll(regexp.QuoteMeta(needle), ` `, `\s+`), name, label)
}

// newRunnerExpr newRunner'ın hazır bir düzenli ifade parçasıyla çalışan hâlidir.
func newRunnerExpr(needleExpr, name, label string) testRunner {
	// Eşleşme yalnız komut bölümünün başında aranır: baştaki ortam atamaları, sudo/time/env/exec/npx ve yol öneki atlanır.
	// Böylece "printf \"... go test ...\"", "ls go test" ya da "cargo test" test çalıştırması sayılmaz.
	expr := `^(?:[A-Za-z_][A-Za-z0-9_]*=\S*\s+)*(?:(?:sudo|time|env|exec|npx|bunx)\s+)*(?:\S*/)?` + needleExpr + `\b`
	return testRunner{name: name, label: label, pattern: regexp.MustCompile(expr)}
}

// commandSegments komutu &&, ||, ;, | ve satır sonlarında böler. Tırnak içindeki ayırıcılar bölmez; "#" ile başlayan yorumdan
// yalnız satır sonuna kadarı, heredoc'ta ("<<") yalnız gövdesi atlanır; sonrası okunmaya devam eder.
func commandSegments(command string) []string {
	var segments []string
	var cur strings.Builder
	flush := func() {
		if text := strings.TrimSpace(cur.String()); text != "" {
			segments = append(segments, text)
		}
		cur.Reset()
	}
	runes := []rune(command)
	inSingle, inDouble := false, false
	for i := 0; i < len(runes); i++ {
		c := runes[i]
		switch {
		case inSingle:
			cur.WriteRune(c)
			inSingle = c != '\''
		case inDouble:
			cur.WriteRune(c)
			if c == '\\' && i+1 < len(runes) {
				i++
				cur.WriteRune(runes[i])
			} else if c == '"' {
				inDouble = false
			}
		case c == '\'':
			inSingle = true
			cur.WriteRune(c)
		case c == '"':
			inDouble = true
			cur.WriteRune(c)
		case c == '\\' && i+1 < len(runes):
			cur.WriteRune(c)
			i++
			cur.WriteRune(runes[i])
		case c == '#' && (cur.Len() == 0 || strings.HasSuffix(cur.String(), " ") || strings.HasSuffix(cur.String(), "\t")):
			for i+1 < len(runes) && runes[i+1] != '\n' {
				i++
			}
		case c == '<' && i+2 < len(runes) && runes[i+1] == '<' && runes[i+2] == '<':
			cur.WriteString("<<<") // here-string: gövdesi yoktur
			i += 2
		case c == '<' && i+1 < len(runes) && runes[i+1] == '<':
			i = skipHeredoc(runes, i)
		case (c == '&' || c == '|') && i+1 < len(runes) && runes[i+1] == c:
			flush()
			i++
		case c == ';' || c == '|' || c == '\n' || c == '&':
			flush()
		default:
			cur.WriteRune(c)
		}
	}
	flush()
	return segments
}

var heredocStart = regexp.MustCompile(`^<<-?[ \t]*(?:'([^'\n]+)'|"([^"\n]+)"|\\?([A-Za-z_][A-Za-z0-9_.-]*))`)

// skipHeredoc start'taki "<<" yönlendirmesinin gövdesini siler ve döngünün kalacağı son dizini döner. Yönlendirmeyle aynı satırdaki kalan metin
// ("&& git push" gibi) komuttur: gövde runes içinde boşluğa çevrilir, satırın kendisi okunmaya devam eder. Kapanmayan gövde metnin sonuna kadar sürer.
func skipHeredoc(runes []rune, start int) int {
	m := heredocStart.FindStringSubmatch(string(runes[start:]))
	if m == nil {
		return start + 1
	}
	word := firstNonEmpty(m[1], m[2], m[3])
	end := start + len([]rune(m[0])) - 1
	line := end
	for line < len(runes) && runes[line] != '\n' {
		line++
	}
	for at := line + 1; at < len(runes); {
		stop := at
		for stop < len(runes) && runes[stop] != '\n' {
			stop++
		}
		closing := strings.TrimLeft(string(runes[at:stop]), "\t") == word
		for k := at; k < stop; k++ {
			runes[k] = ' '
		}
		if closing {
			break
		}
		at = stop + 1
	}
	return end
}

var testRunners = []testRunner{
	newRunner("go test", "go test", "Unit testler"),
	newRunner("npm test", "npm test", "Unit testler"),
	newRunner("npx vitest", "vitest", "Unit testler"),
	newRunner("vitest", "vitest", "Unit testler"),
	newRunner("playwright test", "playwright test", "E2E testler"),
	newRunner("phpunit", "phpunit", "Unit testler"),
	newRunner("pytest", "pytest", "Unit testler"),
	newRunnerExpr(`python3?\s+-m\s+pytest`, "pytest", "Unit testler"),
}

func runnerFor(command string) (testRunner, bool) {
	for _, segment := range commandSegments(command) {
		for _, r := range testRunners {
			if r.pattern.MatchString(segment) {
				return r, true
			}
		}
	}
	return testRunner{}, false
}

func isTestRun(c *toolCall) bool {
	if c.isAgentShell() && (c.suffix == "run_check" || c.suffix == "run_checks") {
		return true
	}
	_, ok := runnerFor(c.command)
	return ok
}

var (
	goOKPattern      = regexp.MustCompile(`(?m)^ok[ \t]+\S+`)
	goFailPattern    = regexp.MustCompile(`(?m)^FAIL[ \t]+\S+`)
	vitestPattern    = regexp.MustCompile(`Tests\s+(?:(\d+) failed\s*\|\s*)?(\d+) passed`)
	phpunitOKPattern = regexp.MustCompile(`OK \((\d+) tests?`)
	phpunitPattern   = regexp.MustCompile(`Tests: (\d+), Assertions: \d+, Failures: (\d+)`)
	passedPattern    = regexp.MustCompile(`(\d+) passed`)
	failedPattern    = regexp.MustCompile(`(\d+) failed`)
)

// testCounts çıktıdan geçen ve kalan sayısını çıkarır; emin değilse known false döner.
func testCounts(runner, out string) (passed, failed int, known bool) {
	atoi := func(s string) int { n, _ := strconv.Atoi(s); return n }
	if runner == "go test" {
		passed, failed = len(goOKPattern.FindAllString(out, -1)), len(goFailPattern.FindAllString(out, -1))
		return passed, failed, passed+failed > 0
	}
	if m := vitestPattern.FindStringSubmatch(out); m != nil {
		return atoi(m[2]), atoi(m[1]), true
	}
	if m := phpunitPattern.FindStringSubmatch(out); m != nil {
		return atoi(m[1]) - atoi(m[2]), atoi(m[2]), true
	}
	if m := phpunitOKPattern.FindStringSubmatch(out); m != nil {
		return atoi(m[1]), 0, true
	}
	p, f := passedPattern.FindStringSubmatch(out), failedPattern.FindStringSubmatch(out)
	if p != nil {
		passed = atoi(p[1])
	}
	if f != nil {
		failed = atoi(f[1])
	}
	return passed, failed, p != nil || f != nil
}

func buildTestRun(c *toolCall) Classification {
	label, runnerName := "Kontroller", "check"
	if r, ok := runnerFor(c.command); ok {
		label, runnerName = r.label, r.name
	}
	refs := map[string]any{"runner": runnerName}
	ok := c.commandOK()
	detail := runnerName
	if runnerName != "check" {
		if passed, failed, known := testCounts(runnerName, c.output); known {
			refs["passed"], refs["failed"] = passed, failed
			ok = ok && failed == 0
			unit := "test"
			if runnerName == "go test" {
				unit = "paket"
			}
			detail += fmt.Sprintf(" %d %s", passed+failed, unit)
		}
	}
	mark := "✓"
	if !ok || c.failed {
		mark = "✗"
	}
	return Classification{Kind: "test_run", Summary: fmt.Sprintf("%s %s · %s", label, mark, detail), Refs: refs, OK: ok}
}

// ---- browser_test ----

var screenshotPathPattern = regexp.MustCompile(`\S+\.(?:png|jpe?g)\b`)

// localHosts AgentShell'in kendi adresini gösterebilen yerel ad ve adreslerdir.
var localHosts = map[string]bool{"127.0.0.1": true, "localhost": true, "::1": true}

// isSelfBrowserTarget çağrının url girdisi AgentShell'in kendi adresini gösteriyorsa true döner: host yerel bir ad ve
// port AgentShell'in portu olmalıdır. Bu çağrılar (kendi paneline bakmak) test değil faaliyettir.
func isSelfBrowserTarget(c *toolCall) bool {
	_, selfPort, err := net.SplitHostPort(c.selfAddr)
	raw := str(c.input, "url")
	if err != nil || raw == "" {
		return false
	}
	u, parseErr := url.Parse(raw)
	if parseErr != nil || !localHosts[strings.ToLower(u.Hostname())] {
		return false
	}
	port := u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
	}
	return port == selfPort
}

func isBrowserTest(c *toolCall) bool {
	if isSelfBrowserTarget(c) {
		return false
	}
	return strings.HasPrefix(c.name, "mcp__plugin_playwright_") || strings.HasPrefix(c.name, "mcp__claude-in-chrome__") ||
		(strings.HasPrefix(c.name, "mcp__") && strings.Contains(c.name, "chrome-devtools"))
}

func buildBrowserTest(c *toolCall) Classification {
	refs := map[string]any{}
	if strings.Contains(c.suffix, "screenshot") {
		path := str(c.input, "filePath", "filename", "path", "file_path")
		if path == "" {
			path = screenshotPathPattern.FindString(c.output)
		}
		if path != "" {
			refs["screenshot"] = path
		}
	}
	return Classification{Kind: "browser_test", Summary: "Tarayıcıda test: " + c.suffix, Refs: refs, OK: true}
}

// ---- git: commit, push, tag ----

var (
	gitCommitPattern = regexp.MustCompile(`\bgit\s+(?:-C\s+\S+\s+)?commit\b`)
	gitPushPattern   = regexp.MustCompile(`\bgit\s+(?:-C\s+\S+\s+)?push\b`)
	// Yalnız bir komut bölümünün başında aranır: metnin, tırnağın ya da heredoc'un içindeki "git tag" etiket değildir.
	gitTagPattern    = regexp.MustCompile(`(?s)^(?:(?:then|do|else|\{|\()\s*)*(?:[A-Za-z_][A-Za-z0-9_]*=\S*\s+)*git\s+(?:(?:-C|-c)\s+\S+\s+)*tag\b(.*)`)
	heredocPattern   = regexp.MustCompile(`<<-?\s*['"]?\w+['"]?\n([^\n]*)`)
	messagePattern   = regexp.MustCompile(`(?s)(?:-m|--message)[ =]\s*("(?:[^"\\]|\\.)*"|'[^']*'|\S+)`)
	commitOutPattern = regexp.MustCompile(`(?m)^\[(\S+) (?:\(root-commit\) )?[0-9a-f]+\] (.*)$`)
	pushedRefPattern = regexp.MustCompile(`->\s+(\S+)`)
)

func commitMessage(c *toolCall) string {
	if m := heredocPattern.FindStringSubmatch(c.command); m != nil {
		return firstLine(m[1])
	}
	if m := messagePattern.FindStringSubmatch(c.command); m != nil {
		msg := m[1]
		if len(msg) >= 2 && (msg[0] == '"' || msg[0] == '\'') {
			msg = msg[1 : len(msg)-1]
		}
		return firstLine(msg)
	}
	if m := commitOutPattern.FindStringSubmatch(c.output); m != nil {
		return strings.TrimSpace(strings.TrimRight(m[2], "\r"))
	}
	return ""
}

func buildCommit(c *toolCall) Classification {
	msg := commitMessage(c)
	refs := map[string]any{"message": msg}
	if keys := DefaultKeyPattern.FindAllString(msg, -1); len(keys) > 0 {
		refs["keys"] = keys
	}
	return Classification{Kind: "commit", Summary: "Commit: " + msg, Refs: refs, OK: c.commandOK()}
}

// gitArgs git alt komutundan sonraki sözcüklerden bayrakları atar; argüman alan bayrakların değerini de atar.
// Komut zincirini ayıran işaretten (&&, ;, |) sonrası okunmaz.
func gitArgs(words []string, withValue ...string) []string {
	var out []string
	for i := 0; i < len(words); i++ {
		w := words[i]
		switch {
		case w == "&&" || w == ";" || w == "|" || w == "||":
			return out
		case strings.HasPrefix(w, "-"):
			for _, flag := range withValue {
				if w == flag {
					i++
				}
			}
		default:
			out = append(out, w)
		}
	}
	return out
}

func pushedBranch(c *toolCall) string {
	loc := gitPushPattern.FindStringIndex(c.command)
	args := gitArgs(strings.Fields(c.command[loc[1]:]), "--repo", "-o", "--push-option")
	if len(args) >= 2 {
		branch := args[1]
		if i := strings.LastIndexByte(branch, ':'); i >= 0 {
			branch = branch[i+1:]
		}
		return strings.TrimPrefix(branch, "refs/heads/")
	}
	if m := pushedRefPattern.FindStringSubmatch(c.output); m != nil {
		return m[1]
	}
	return ""
}

func buildPush(c *toolCall) Classification {
	branch := pushedBranch(c)
	summary := "Push"
	refs := map[string]any{}
	if branch != "" {
		summary += ": " + branch
		refs["branch"] = branch
	}
	return Classification{Kind: "push", Summary: summary, Refs: refs, OK: c.commandOK()}
}

// tagReadFlag etiket oluşturmayan `git tag` seçenekleridir (listeleme, süzme, silme, doğrulama).
var tagReadFlag = regexp.MustCompile(`^(?:-l|-d|-v|-n\d*|--(?:list|delete|verify|format|sort|contains|no-contains|merged|no-merged|points-at|column|ignore-case)(?:=.*)?)$`)

// tagName `git tag` ile oluşturulan etiketin adını döner; listeleme, silme ve doğrulama boş döner.
func tagName(command string) string {
	for _, segment := range commandSegments(command) {
		if m := gitTagPattern.FindStringSubmatch(segment); m != nil {
			if name := createdTag(m[1]); name != "" {
				return name
			}
		}
	}
	return ""
}

// quotedText tırnak içindeki metindir: tag mesajındaki "-n" gibi sözcükler seçenek sayılmaz.
var quotedText = regexp.MustCompile(`"(?:[^"\\]|\\.)*"|'[^']*'`)

func createdTag(rest string) string {
	for _, w := range strings.Fields(quotedText.ReplaceAllString(rest, "x")) {
		if tagReadFlag.MatchString(w) {
			return ""
		}
	}
	args := gitArgs(strings.Fields(rest), "-m", "-F", "-u", "--message", "--file", "--local-user", "--cleanup")
	if len(args) == 0 {
		return ""
	}
	return strings.Trim(args[0], `"')`)
}

func buildTag(c *toolCall) Classification {
	tag := tagName(c.command)
	summary := "Tag " + tag
	if strings.HasSuffix(tag, "-stage") {
		summary = "Stage tag " + tag
	}
	return Classification{Kind: "tag", Summary: summary, Refs: map[string]any{"tag": tag}, OK: c.commandOK()}
}

// ---- mr ----

var (
	mrURLPattern     = regexp.MustCompile(`https?://[^/\s"]+/(?:[^\s"]*/)?([^/\s"-][^/\s"]*)/(?:-/)?(?:merge_requests|pull)/(\d+)`)
	gitHostMRCreate  = regexp.MustCompile(`\b(?:glab\s+mr\s+create|gh\s+pr\s+create)\b`)
	mrReadPrefixes   = []string{"get_", "list_", "read_", "search_", "view_"}
	mrMergeIndicator = regexp.MustCompile(`merge_merge_request|^accept`)
)

// isMR MR/PR oluşturan ya da değiştiren araçları yakalar; okuma araçları (get_, list_ ...) activity kalır.
func isMR(c *toolCall) bool {
	if gitHostMRCreate.MatchString(c.command) {
		return true
	}
	if !strings.Contains(c.name, "merge_request") && !strings.Contains(c.name, "create_pull_request") {
		return false
	}
	for _, p := range mrReadPrefixes {
		if strings.HasPrefix(c.suffix, p) {
			return false
		}
	}
	return true
}

func buildMR(c *toolCall) Classification {
	refs := map[string]any{}
	url := firstNonEmpty(str(c.response, "web_url", "html_url", "url"), mrURLPattern.FindString(c.output))
	repo := ""
	if url != "" {
		refs["url"] = url
		if m := mrURLPattern.FindStringSubmatch(url); m != nil {
			repo = m[1]
			if n, err := strconv.Atoi(m[2]); err == nil {
				refs["iid"] = n
			}
		}
	}
	for _, key := range []string{"iid", "number"} {
		if n, ok := c.response[key].(float64); ok {
			refs["iid"] = int(n)
			break
		}
	}
	if repo == "" {
		repo = str(c.input, "project_id", "project", "repo")
	}
	verb := "MR açtı"
	switch {
	case mrMergeIndicator.MatchString(c.suffix):
		verb = "MR birleştirdi"
	case c.command == "" && !strings.Contains(c.suffix, "create"):
		verb = "MR güncelledi"
	}
	summary := verb
	iid, hasIID := refs["iid"].(int)
	switch {
	case repo != "" && hasIID:
		summary += fmt.Sprintf(": %s !%d", repo, iid)
	case hasIID:
		summary += fmt.Sprintf(": !%d", iid)
	case repo != "":
		summary += ": " + repo
	}
	return Classification{Kind: "mr", Summary: summary, Refs: refs, OK: c.commandOK()}
}

// ---- pipeline ----

var terminalPipelineStatuses = map[string]bool{"failed": true, "success": true, "passed": true, "canceled": true, "cancelled": true}

// isPipeline yalnız sonuçlanmış (geçti, düştü, iptal) pipeline okumalarını yakalar; süren pipeline activity kalır.
func isPipeline(c *toolCall) bool {
	return strings.Contains(strings.ToLower(c.name), "pipeline") && terminalPipelineStatuses[strings.ToLower(str(c.response, "status"))]
}

func buildPipeline(c *toolCall) Classification {
	status := strings.ToLower(str(c.response, "status"))
	refs := map[string]any{"status": status}
	failedJob := str(c.response, "failed_job")
	if jobs, ok := c.response["jobs"].([]any); ok && failedJob == "" {
		for _, j := range jobs {
			if m, ok := j.(map[string]any); ok && strings.ToLower(str(m, "status")) == "failed" {
				failedJob = str(m, "name")
				break
			}
		}
	}
	if failedJob != "" {
		refs["failed_job"] = failedJob
	}
	switch status {
	case "success", "passed":
		return Classification{Kind: "pipeline", Summary: "Pipeline geçti", Refs: refs, OK: true}
	case "failed":
		summary := "Pipeline düştü"
		if failedJob != "" {
			summary += ": " + failedJob
		}
		return Classification{Kind: "pipeline", Summary: summary, Refs: refs, OK: false}
	}
	return Classification{Kind: "pipeline", Summary: "Pipeline iptal edildi", Refs: refs, OK: false}
}

// ---- deploy ----

func isDeploy(c *toolCall) bool {
	if !strings.Contains(c.server, "jenkins") {
		return false
	}
	switch c.suffix {
	case "triggerBuild":
		return true
	case "getBuild":
		return str(c.response, "result") != ""
	}
	return false
}

var deployVersionPattern = regexp.MustCompile(`v\d+\.\d+\.\d+(?:[-.][A-Za-z0-9]+)*`)

// deployEnvVersion deploy çağrısından ortamı (stage ya da prod) ve sürümü çıkarır; bilemediğini boş bırakır, uydurmaz. Ortam: iş adı "prod" ya da "stage"
// içeriyorsa o; değilse sürüm etiketinin son eki (-stage, -prod). Sürüm: Jenkins parametrelerindeki ("tag", "version" ve benzeri) ya da çıktıdaki ilk v1.2.3[-ek] kalıbı.
func deployEnvVersion(c *toolCall, job string) (env, version string) {
	var texts []string
	if params, ok := c.input["parameters"].(map[string]any); ok {
		for _, key := range []string{"tag", "version", "image_tag", "TAG", "VERSION"} {
			if v, ok := params[key].(string); ok {
				texts = append(texts, v)
			}
		}
		for _, v := range params {
			if text, ok := v.(string); ok {
				texts = append(texts, text)
			}
		}
	}
	texts = append(texts, c.output)
	for _, text := range texts {
		if match := deployVersionPattern.FindString(text); match != "" {
			version = match
			break
		}
	}
	lower := strings.ToLower(job)
	switch {
	case strings.Contains(lower, "prod"):
		env = "prod"
	case strings.Contains(lower, "stage"):
		env = "stage"
	case strings.Contains(version, "-prod"):
		env = "prod"
	case strings.Contains(version, "-stage"):
		env = "stage"
	}
	return env, version
}

func buildDeploy(c *toolCall) Classification {
	job := str(c.input, "jobFullName")
	stage := strings.Contains(job, "stage")
	refs := map[string]any{"job": job}
	if env, version := deployEnvVersion(c, job); env != "" || version != "" {
		if env != "" {
			refs["env"] = env
		}
		if version != "" {
			refs["version"] = version
		}
	}
	build := ""
	if n, ok := c.response["number"].(float64); ok {
		refs["build"] = int(n)
		build = fmt.Sprintf(" #%d", int(n))
	}
	if c.suffix == "triggerBuild" {
		verb := "Deploy başlattı"
		if stage {
			verb = "Stage'e deploy başlattı"
		}
		return Classification{Kind: "deploy", Summary: verb + ": " + job, Refs: refs, OK: true}
	}
	result := str(c.response, "result")
	refs["result"] = result
	if started, ok := c.response["timestamp"].(float64); ok {
		refs["build_started_ms"] = int64(started)
	}
	ok := result == "SUCCESS"
	verb, mark := "Deploy etti", "✓"
	switch {
	case !ok && stage:
		verb, mark = "Stage deploy düştü", "✗"
	case !ok:
		verb, mark = "Deploy düştü", "✗"
	case stage:
		verb = "Stage'e deploy etti"
	}
	return Classification{Kind: "deploy", Summary: fmt.Sprintf("%s: %s%s %s", verb, job, build, mark), Refs: refs, OK: ok}
}

// ---- jira_transition ----

// responseFailed aracın yanıtı bir hata olduğunu söyler: "error" anahtarlı nesne, isError işaretli sarmalayıcı ya da "error" ile
// başlayan düz metin. Gövdesi bilinmeyen araçlarda (jira_transition_issue'nun gerçek gövdesi yakalanmadı) hata olmayan her yanıt başarılıdır.
func responseFailed(c *toolCall) bool {
	if failed, _ := c.response["isError"].(bool); failed {
		return true
	}
	// {"content": [...], "isError": true} sarmalayıcısında blokların metni JSON olmayabilir: işaret ham yanıtın üst düzeyinden okunur.
	var top map[string]any
	if json.Unmarshal(c.h.ToolResponse, &top) == nil {
		if failed, _ := top["isError"].(bool); failed {
			return true
		}
	}
	if _, has := c.response["error"]; has {
		return true
	}
	text := strings.TrimSpace(c.output)
	if strings.HasPrefix(text, "{") {
		var obj map[string]any
		if json.Unmarshal([]byte(text), &obj) == nil {
			_, has := obj["error"]
			return has
		}
	}
	return strings.HasPrefix(strings.ToLower(text), "error")
}

// buildJiraTransition geçiş özetini kurar. Hedef durumu araç girdisi taşımaz (yalnız issue_key ve transition_id); girdide ya da yanıtta
// varsa "Jira: KEY → hedef", yoksa "Jira geçişi yapıldı". Çalışma zamanı, aynı konuşmanın hatırladığı geçiş eşlemesinden hedefi ve
// maddenin önceki durumunu bulursa özeti "Jira: önceki → hedef" olarak değiştirir. Yorum metni asla saklanmaz.
func buildJiraTransition(c *toolCall) Classification {
	key := firstNonEmpty(str(c.input, "issue_key", "issueKey", "key", "issueIdOrKey"), str(c.response, "key"))
	to := firstNonEmpty(str(c.input, "to", "status", "transition_name"), str(c.response, "to", "status"))
	refs := map[string]any{"key": key}
	if id := str(c.input, "transition_id"); id != "" {
		refs["transition_id"] = id
	}
	summary := "Jira geçişi yapıldı"
	if to != "" {
		refs["to"] = to
		summary = "Jira: " + key + " → " + to
	}
	return Classification{Kind: "jira_transition", Summary: summary, Refs: refs, OK: !responseFailed(c)}
}

// ---- update_work_item ----

// itemUpdateObject update_work_item yanıtını bir nesne olarak okur: doğrudan nesne, içerik blokları ya da JSON metni (string) kabul edilir.
func itemUpdateObject(c *toolCall) map[string]any {
	if c.response != nil {
		return c.response
	}
	text := strings.TrimSpace(c.output)
	if !strings.HasPrefix(text, "{") {
		return nil
	}
	// İlk JSON değeri okunur: yanıtın ardından "Uyarı: ..." gibi bir metin satırı gelebilir (update_work_item uyarısı; istemci blokları tek metne birleştirebilir).
	var obj map[string]any
	if json.NewDecoder(strings.NewReader(text)).Decode(&obj) != nil {
		return nil
	}
	return obj
}

// itemUpdateID yanıttaki update_id'yi döner; yoksa ya da sıfırsa (değişiklik olmadı) 0.
func itemUpdateID(c *toolCall) int64 {
	switch v := itemUpdateObject(c)["update_id"].(type) {
	case float64:
		return int64(v)
	case string:
		id, _ := strconv.ParseInt(v, 10, 64)
		return id
	}
	return 0
}

// ItemUpdateCall AgentShell'in başarılı bir update_work_item çağrısını tanır (PostToolUse, hata olmayan yanıt): çağrının anahtarını ve yanıttaki update_id'yi
// (değişiklik olmadıysa 0) döner. Çalışma zamanı bununla konuşmayı maddeye bağlar; update_id 0 olsa da bağ kurulur.
func ItemUpdateCall(h HookInput) (key string, updateID int64, ok bool) {
	c := newToolCall(h)
	if h.HookEventName != "PostToolUse" || !c.isAgentShell() || c.suffix != "update_work_item" || c.failed || responseFailed(c) {
		return "", 0, false
	}
	return strings.TrimSpace(str(c.input, "key")), itemUpdateID(c), true
}

// agentUpdateIDPattern agent-update yanıtındaki update_id değerini yakalar.
var agentUpdateIDPattern = regexp.MustCompile(`"update_id"\s*:\s*(\d+)`)

// BashAgentUpdateIDs bir konuşmanın Bash ile (curl, betik) AgentShell'in agent-update ucuna yazdığı güncelleme satırlarının kimlikleridir. MCP aracı yerine
// doğrudan HTTP çağrısı yapan konuşmanın güncellemeleri de konuşmasına bağlansın diye çıktıdaki update_id değerleri okunur; çıktı agent-update yanıtının
// biçiminde değilse (update_id ile birlikte "record" yok) boş döner. Başarısız komut sayılmaz.
func BashAgentUpdateIDs(h HookInput) []int64 {
	c := newToolCall(h)
	if h.HookEventName != "PostToolUse" || c.name != "Bash" || c.failed || !c.commandOK() || !strings.Contains(c.output, `"record"`) {
		return nil
	}
	var ids []int64
	for _, match := range agentUpdateIDPattern.FindAllStringSubmatch(c.output, -1) {
		if id, err := strconv.ParseInt(match[1], 10, 64); err == nil && id > 0 {
			ids = append(ids, id)
		}
	}
	return ids
}

// ItemUpdateTransitionID update_work_item yanıtındaki jira_transition_id'dir (çağrı gözlenen bir Jira geçişi yazdıysa); yoksa 0.
func ItemUpdateTransitionID(h HookInput) int64 {
	switch v := itemUpdateObject(newToolCall(h))["jira_transition_id"].(type) {
	case float64:
		return int64(v)
	case string:
		id, _ := strconv.ParseInt(v, 10, 64)
		return id
	}
	return 0
}

// isItemUpdate AgentShell'in update_work_item çağrısının bir güncelleme satırı yazdığı (update_id > 0) durumdur; değişiklik olmayan çağrı activity kalır.
func isItemUpdate(c *toolCall) bool {
	return c.isAgentShell() && c.suffix == "update_work_item" && !c.failed && !responseFailed(c) && itemUpdateID(c) > 0
}

// buildItemUpdate milestone'u kurar: özet güncellemenin kendi özeti ("Durum, Sıradaki güncellendi"), refs maddenin anahtarı ve update_id.
func buildItemUpdate(c *toolCall) Classification {
	obj := itemUpdateObject(c)
	key := firstNonEmpty(str(c.input, "key"), str(obj, "key"))
	summary := firstNonEmpty(str(obj, "summary"), "Madde kaydı güncellendi")
	return Classification{Kind: domain.EventKindItemUpdate, Summary: key + ": " + summary, Refs: map[string]any{"key": key, "update_id": itemUpdateID(c)}, OK: true}
}

// gitWritePattern depoyu değiştiren git alt komutlarını bir komut bölümünün başında arar (ortam atamaları ve -C/-c seçenekleri atlanır).
var gitWritePattern = regexp.MustCompile(`^(?:[A-Za-z_][A-Za-z0-9_]*=\S*\s+)*git\s+(?:(?:-C|-c)\s+\S+\s+)*(?:commit|push|checkout|switch|merge|rebase|cherry-pick|tag|worktree\s+add)\b`)

// IsGitWriteCommand komut satırı bir depoda yazan bir git komutu çalıştırıyorsa (commit, push, checkout, switch, merge, rebase,
// cherry-pick, tag, worktree add) true döner. Eşleşme yalnız komut bölümlerinin başında aranır; tırnak içindeki ya da
// yorumdaki metin ("echo \"git commit\"") yazma sayılmaz.
func IsGitWriteCommand(command string) bool {
	for _, segment := range commandSegments(command) {
		if gitWritePattern.MatchString(segment) {
			return true
		}
	}
	return false
}
