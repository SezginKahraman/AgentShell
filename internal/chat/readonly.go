package chat

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// ReadOnlyTool bir araç çağrısının yalnız okuyup okumadığını söyler. Takip saatinin ajanı kullanıcı başında yokken çalışır ve dışarıdan gelen metin okur;
// bu yüzden kural kapalı listedir: tanınmayan araç, seçenek ve sözcük reddedilir. Kullanıcının kendi yasakları ayrıca geçerlidir.
func ReadOnlyTool(name string, input json.RawMessage) bool {
	switch name {
	case "ToolSearch", "Skill", "TodoWrite", "StructuredOutput":
		return true
	case "Read", "Glob":
		var call struct {
			File    string `json:"file_path"`
			Path    string `json:"path"`
			Pattern string `json:"pattern"`
		}
		return json.Unmarshal(input, &call) == nil && safePath(call.File) && safePath(call.Path) && safePath(call.Pattern)
	case "Bash":
		var call struct {
			Command    string `json:"command"`
			Background bool   `json:"run_in_background"`
			Unsandbox  bool   `json:"dangerouslyDisableSandbox"`
		}
		return json.Unmarshal(input, &call) == nil && !call.Background && !call.Unsandbox && readOnlyCommand(call.Command)
	}
	if readTools[name] {
		return true
	}
	rest, isMCP := strings.CutPrefix(name, "mcp__")
	at := strings.LastIndex(rest, "__")
	if !isMCP || at < 0 {
		return false
	}
	return readOnlyServer(rest[:at]) && readOnlyName(rest[:at], rest[at+2:]) && !sensitiveKind.Match(input) && !directMessage.Match(input)
}

// readOnlyServer kullanıcının kişisel hesaplarını ve tarayıcısını kapatır; hesap bağlayıcılarından (claude_ai_*) yalnız Slack açıktır.
func readOnlyServer(server string) bool {
	if strings.HasPrefix(server, "claude_ai_") {
		return server == "claude_ai_Slack"
	}
	return !privateServer.MatchString(server)
}

// readOnlyName aracın adına bakar: ya okuma fiili taşır ve yazma sözcüğü taşımaz ya da bütün sözcükleri bilinen adlardır (pods_log, hotel_index_state).
func readOnlyName(server, tool string) bool {
	verb, nouns := false, true
	known := wordSet(strings.Join(toolWords(server), " "))
	for _, word := range toolWords(tool) {
		if writeWords[word] {
			return false
		}
		verb = verb || readVerbs[word]
		nouns = nouns && (readNouns[word] || known[word])
	}
	return verb || (nouns && tool != "")
}

// PrivateSlack kullanıcının kendi Slack yazışmalarını (DM ve özel kanal araması) okuyan araçlardır. Yalnız kullanıcının açıkça izin verdiği nöbetçide açılır.
func PrivateSlack(name string) bool {
	switch name {
	case "mcp__claude_ai_Slack__slack_read_channel", "mcp__claude_ai_Slack__slack_read_thread", "mcp__claude_ai_Slack__slack_search_public_and_private":
		return true
	}
	return false
}

// attachedFile kullanıcının Meydan'da ya da kartta eklediği dosyanın okunmasıdır; yalnız özel yazışmayı da okuyabilen nöbetçide açıktır.
func attachedFile(name string, input json.RawMessage) bool {
	var call struct {
		File string `json:"file_path"`
	}
	home, err := os.UserHomeDir()
	if name != "Read" || err != nil || json.Unmarshal(input, &call) != nil {
		return false
	}
	files, err := filepath.EvalSymlinks(filepath.Join(home, ".agentshell", "files"))
	if err != nil {
		return false
	}
	real, err := filepath.EvalSymlinks(call.File)
	return err == nil && strings.HasPrefix(real, files+string(filepath.Separator))
}

// readTools adı kurala uymayan ama yalnız okuyan ölçüm sorgularıdır.
var readTools = map[string]bool{"mcp__grafana__query_prometheus": true, "mcp__newrelic__execute_nrql_query": true}

var (
	privateServer = regexp.MustCompile(`(?i)gmail|mail|calendar|drive|browser|chrome|playwright|devtools|postman|artifact|docs|meetings`)
	sensitiveKind = regexp.MustCompile(`(?i)"kind"\s*:\s*"(secret|configmap)s?"`)
	// directMessage Slack'te bire bir yazışmanın kimliğidir (D... kanalı ya da U.../W... kişisi): başkasının özel mesajı okunmaz.
	directMessage = regexp.MustCompile(`"channel(_id)?"\s*:\s*"[DUW][A-Z0-9]{6,}"`)
	camelEdge     = regexp.MustCompile(`([a-z0-9])([A-Z])`)
	readVerbs     = wordSet("get list search read find describe trace")
	readNouns     = wordSet("pods nodes log logs top detail history state status mappings notes sellability activation index hotel provider winner accounting system info health cluster stats summary")
	writeWords    = wordSet(`create update delete remove send add set write edit append exec execute run trigger replay rebuild cancel close transition upload publish post start stop
apply draft schedule move trash reply label unlabel enable disable scale import export save install uninstall restart reset clear purge change assign link unlink rank forward copy share approve reject
submit insert ingest manage simulate raw proxy patch put call invoke open certify uncertify private profile users members toggle switch book allocate checkout`)
)

func wordSet(text string) map[string]bool {
	out := map[string]bool{}
	for _, word := range strings.Fields(text) {
		out[word] = true
	}
	return out
}

func toolWords(name string) []string {
	return strings.FieldsFunc(strings.ToLower(camelEdge.ReplaceAllString(name, "${1}_$2")), func(r rune) bool { return r == '_' || r == '-' })
}

var (
	// shellMeta yönlendirme, zincir, değişken, alt kabuk ve dosya adı kalıbıdır; tırnaksız geçerse komut reddedilir.
	shellMeta   = regexp.MustCompile("[;&|<>$`\\\\(){}\\[\\]!*?~^#=]")
	secretPath  = regexp.MustCompile(`(?i)\.env|\.pem|\.key|\.p12|secret|\.ssh|\.aws|\.kube|\.docker|gcloud|npmrc|netrc|credential|id_rsa|id_ed25519|keychain|token|passw|\.claude\.json|\.claude/(sessions|settings)|\.history|_history`)
	shellQuotes = regexp.MustCompile(`'[^']*'|"[^"]*"|\S+`)
	plainOption = regexp.MustCompile(`^-[0-9a-zA-Z]+$`)
	gitOption   = regexp.MustCompile(`^(-[0-9]+|-p|-s|-sb|-e|-[EFIchilnrw]+|-[ABC][0-9]*|--oneline|--stat|--numstat|--shortstat|--name-only|--name-status|--no-patch|--all|--tags|--heads|--decorate|--merges|--no-merges|--first-parent|--graph|--reverse|--short|--porcelain|--abbrev-ref|--is-ancestor|--always|--(format|pretty|since|until|after|before|grep|author|date)=.*)$`)
	gitReads    = []string{"log", "show", "status", "rev-parse", "merge-base", "describe", "shortlog", "grep"}
	gitLabRead  = "gl-api.sh"
	// gitLabPath okunabilen GitLab bilgileridir; CI değişkenleri, anahtarlar ve kancalar burada yoktur.
	gitLabPath = regexp.MustCompile(`^/(user|projects/[^/?]+/(repository/)?(merge_requests|pipelines|jobs|commits|tags|branches|releases|compare|deployments)([/?].*)?)$`)
)

// safePath sır taşıyan yolları reddeder; sembolik link gösterdiği yerle birlikte denetlenir.
func safePath(path string) bool {
	if hiddenPath(path) {
		return false
	}
	if real, err := filepath.EvalSymlinks(path); path != "" && err == nil {
		return !hiddenPath(real)
	}
	return true
}

// openDots nokta ile başlayıp okunabilen adlardır; .claude içinde yalnız bilgi klasörleri (sohbet kayıtları ve ayarlar değil).
var (
	openDots   = wordSet(". .. .worktrees .github .gitlab-ci.yml .claude")
	claudeDocs = wordSet("skills lessons features integrations handoffs initialization-setup worktrees agents aidlc-prompts CLAUDE.md review-checklist.md")
)

func hiddenPath(path string) bool {
	if secretPath.MatchString(path) {
		return true
	}
	parts := strings.Split(filepath.Clean(path), "/") // açık klasörden .. ile çıkılmasın
	for i, part := range parts {
		if strings.HasPrefix(part, ".") && !openDots[part] {
			return true
		}
		if part == ".claude" && (i+1 >= len(parts) || !claudeDocs[parts[i+1]]) {
			return true
		}
	}
	return false
}

// splitCommand komutu kabuğun göreceği sözcüklere ayırır. Kabuğun yorumlayacağı bir işaret, bölünmüş tırnak ya da ikinci satır varsa ok false döner.
func splitCommand(command string) (args []string, ok bool) {
	if strings.ContainsAny(command, "\n\r\x00") {
		return nil, false
	}
	end := -1
	for _, span := range shellQuotes.FindAllStringIndex(command, -1) {
		if span[0] == end { // bitişik parçalar tek sözcüktür ('--out'put): ayrı okunup denetimi atlamasın
			return nil, false
		}
		end = span[1]
		word := command[span[0]:span[1]]
		if quote := word[0]; len(word) > 1 && (quote == '\'' || quote == '"') && word[len(word)-1] == quote {
			word = word[1 : len(word)-1]
			if quote == '"' && strings.ContainsAny(word, "$`\\!") {
				return nil, false
			}
		} else {
			// --seçenek=değer biçimindeki eşittir zararsızdır; başta duran AD=değer ise ortam değişkeni atar.
			plain := word
			if strings.HasPrefix(word, "--") {
				plain = strings.Replace(word, "=", "", 1)
			}
			if shellMeta.MatchString(plain) || strings.ContainsAny(word, `'"`) {
				return nil, false
			}
		}
		args = append(args, word)
	}
	return args, len(args) > 0
}

// readOnlyCommand tek ve düz bir okuma komutunu tanır: birkaç metin aracı, git'in okuyan alt komutları ve GitLab okuma yardımcısının tek değişkenli hâli.
func readOnlyCommand(command string) bool {
	command = strings.TrimSpace(command)
	home := strings.HasPrefix(command, "~/") || strings.HasPrefix(command, "bash ~/")
	if home {
		command = strings.Replace(command, "~/", "/", 1)
	}
	args, ok := splitCommand(command)
	if !ok {
		return false
	}
	if args[0] == "bash" && len(args) > 1 && filepath.Base(args[1]) == gitLabRead {
		args = args[1:]
	}
	if filepath.Base(args[0]) == gitLabRead {
		root := ""
		if !home {
			root, _ = os.UserHomeDir()
		}
		// Yalnız kullanıcının kendi yardımcısı: aynı adla başka klasöre konmuş bir betik çalışmasın. İkinci bağımsız değişken istek türüdür (POST ...).
		return args[0] == root+"/projects/.claude/skills/git-access/scripts/"+gitLabRead && len(args) == 2 && gitLabPath.MatchString(args[1]) && !strings.Contains(strings.ToLower(args[1]), "variable")
	}
	if home {
		return false
	}
	for _, arg := range args[1:] {
		if !safePath(arg) {
			return false
		}
	}
	switch args[0] {
	case "date":
		return len(args) == 1 || (len(args) == 2 && strings.HasPrefix(args[1], "+"))
	case "ls", "cat", "head", "tail", "wc", "pwd": // grep yok: klasör verilince .env gibi dosyalara da girer; kod araması için git grep var
		return shortOptions(args[1:], "fF")
	case "git":
		return readOnlyGit(args[1:])
	}
	return false
}

// shortOptions yalnız tek tireli kısa seçenekleri kabul eder ve denied harflerini reddeder.
func shortOptions(args []string, denied string) bool {
	return !slices.ContainsFunc(args, func(arg string) bool {
		return strings.HasPrefix(arg, "-") && (!plainOption.MatchString(arg) || strings.ContainsAny(arg, denied))
	})
}

func readOnlyGit(args []string) bool {
	if len(args) > 2 && args[0] == "-C" {
		args = args[2:]
	}
	if len(args) == 0 {
		return false
	}
	command, args := args[0], args[1:]
	for _, arg := range args {
		if strings.HasPrefix(arg, "-") && arg != "--" && !gitOption.MatchString(arg) {
			return false
		}
	}
	if command == "ls-remote" {
		// Uzak depo yalnız origin olabilir: başka bir adres ya da klasör git'e komut çalıştırtabilir.
		args = slices.DeleteFunc(slices.Clone(args), func(arg string) bool { return arg == "--tags" || arg == "--heads" })
		return len(args) > 0 && args[0] == "origin" && !slices.ContainsFunc(args, func(arg string) bool { return strings.HasPrefix(arg, "-") })
	}
	return slices.Contains(gitReads, command)
}

// GuardReply bir PreToolUse kancasının yanıtıdır: okuyan çağrıya izin verir, gerisini reddeder. Anlaşılmayan girdi de reddedilir. private özel Slack
// yazışmasını ve kullanıcının eklediği dosyaları da açar.
func GuardReply(hookInput []byte, private bool) []byte {
	var call struct {
		Tool  string          `json:"tool_name"`
		Input json.RawMessage `json:"tool_input"`
	}
	decision, reason := "deny", "Bu kendiliğinden çalışan bir kontroldür: yalnız okuyabilirsin. Bu çağrıyı başka yoldan deneme; eksik kalan bilgiyi sonucunda söyle."
	if json.Unmarshal(hookInput, &call) == nil && (ReadOnlyTool(call.Tool, call.Input) || private && (PrivateSlack(call.Tool) || attachedFile(call.Tool, call.Input))) {
		decision, reason = "allow", "kendiliğinden kontrol: okuma"
	}
	out, _ := json.Marshal(map[string]any{"hookSpecificOutput": map[string]string{"hookEventName": "PreToolUse", "permissionDecision": decision, "permissionDecisionReason": reason}})
	return out
}
