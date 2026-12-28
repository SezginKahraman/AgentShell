package agents

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

const (
	// segmentLead bir komut bölümünün başında durabilen kabuk sözcükleridir.
	segmentLead = `^(?:(?:then|do|else|\{|\()\s*)*`
	heredocBody = `<<-?\s*['"]?\w+['"]?[^\n]*\n([^\n]*)`
)

// gitCall bir komut bölümünün başındaki "git <alt komut>" çağrısını arar; gruplar git'in -C/-c seçenekleri ve alt komutun argümanlarıdır. Metnin, tırnağın
// ya da heredoc'un içinde geçen git komutu çağrı değildir. "npx ... -- git commit" (kanca için gereken araçla) çağrıdır.
func gitCall(sub string) *regexp.Regexp {
	return regexp.MustCompile(`(?s)` + segmentLead + `(?:[A-Za-z_][A-Za-z0-9_]*=\S*\s+)*(?:npx\s.*?\s--\s+)?git\s+((?:(?:-C|-c)\s+(?:"[^"]*"|'[^']*'|\S+)\s+)*)(?:` + sub + `)($|[\s)].*)`)
}

var (
	gitCommitPattern = gitCall(`commit`)
	gitDirOption     = regexp.MustCompile(`-C\s+("[^"]*"|'[^']*'|\S+)`)
	// Mesajı standart girdiden okuyan commit'in heredoc'u; komuttaki başka bir heredoc (ör. bir Python betiği) mesaj değildir.
	stdinMessagePattern = regexp.MustCompile(`\bcommit\b[^\n]*(?:-F|--file)[ =]?-[^\n]*` + heredocBody)
	heredocPattern      = regexp.MustCompile(heredocBody)
	messagePattern      = regexp.MustCompile(`(?s)\s(?:-[a-z]*m|--message)=?\s*("(?:[^"\\]|\\.)*"|'[^']*'|\S+)`)
	commitOutPattern    = regexp.MustCompile(`(?m)^\[(?:\S+) (?:\(root-commit\) )?[0-9a-f]+\] (.*)$`)

	assignPattern = regexp.MustCompile(`^(?:(?:do|then|export)\s+)*([A-Za-z_][A-Za-z0-9_]*)=("[^"]*"|'[^']*'|\S*)$`)
	forPattern    = regexp.MustCompile(`^for\s+([A-Za-z_][A-Za-z0-9_]*)\s+in\s.*?(\S+)$`)
	cdPattern     = regexp.MustCompile(segmentLead + `cd\s+("[^"]*"|'[^']*'|\S+)(?:\s|$)`)
)

// gitCallArgs komutta pattern'e uyan son git çağrısının argümanlarını döner.
func gitCallArgs(command string, pattern *regexp.Regexp) (args string, ok bool) {
	if !strings.Contains(command, "git") { // her araç çağrısında çalışır: bölümlere ayırmak ucuz değil
		return "", false
	}
	for _, segment := range commandSegments(command) {
		if m := pattern.FindStringSubmatch(segment); m != nil {
			args, ok = m[2], true
		}
	}
	return args, ok
}

func isCommit(c *toolCall) bool {
	_, ok := gitCallArgs(c.command, gitCommitPattern)
	return ok
}

// commitMessage commit'in konu satırını çıktıdan, orada yoksa komutun kendi mesajından okur. İkisinde de yoksa ("commit -q -F dosya") boş döner;
// o zaman konuyu depo söyler (bkz. GitResolver.CommitSubject).
func commitMessage(c *toolCall) string {
	if all := commitOutPattern.FindAllStringSubmatch(c.output, -1); len(all) > 0 {
		return strings.TrimSpace(all[len(all)-1][1])
	}
	args, _ := gitCallArgs(c.command, gitCommitPattern)
	if m := messagePattern.FindStringSubmatch(args); m != nil {
		msg := unquote(m[1])
		if inner := heredocPattern.FindStringSubmatch(msg); inner != nil { // -m "$(cat <<'EOF' ...)"
			msg = inner[1]
		}
		return firstLine(msg)
	}
	if m := stdinMessagePattern.FindStringSubmatch(c.command); m != nil {
		return firstLine(m[1])
	}
	return ""
}

func buildCommit(c *toolCall) Classification {
	return commitClassification(commitMessage(c), c.commandOK())
}

func commitClassification(msg string, ok bool) Classification {
	summary, refs := "Commit", map[string]any{}
	if msg = RedactSummary(msg, nil); msg != "" {
		summary += ": " + msg
		refs["message"] = msg
	}
	if keys := DefaultKeyPattern.FindAllString(msg, -1); len(keys) > 0 {
		refs["keys"] = keys
	}
	return Classification{Kind: domain.EventKindCommit, Summary: summary, Refs: refs, OK: ok}
}

// WithSubject commit olayını deponun söylediği konu satırıyla yeniden kurar; konu boşsa olay değişmez.
func (c Classification) WithSubject(subject string) Classification {
	if subject == "" {
		return c
	}
	return commitClassification(subject, c.OK)
}

// CommitDir komuttaki commit'in çalıştığı dizindir; bulunamazsa boştur.
func CommitDir(command, cwd string) string { return gitCallDir(command, cwd, gitCommitPattern) }

// gitCallDir pattern'e uyan son git çağrısının çalıştığı dizindir. Ondan önceki "cd", "-C" ve düz değişken atamaları izlenir; değeri komuttan bilinmeyen
// bir değişken geçiyorsa boş döner.
func gitCallDir(command, cwd string, pattern *regexp.Regexp) string {
	vars, dir, found := map[string]string{}, cwd, ""
	resolve := func(word string) string {
		if strings.HasPrefix(word, "'") {
			return unquote(word)
		}
		text := os.Expand(unquote(word), func(name string) string {
			if value := vars[name]; value != "" {
				return value
			}
			return "$" // değeri bilinmiyor
		})
		if strings.ContainsAny(text, "$`") {
			return ""
		}
		return text
	}
	for _, segment := range commandSegments(command) {
		if m := assignPattern.FindStringSubmatch(segment); m != nil {
			vars[m[1]] = resolve(m[2])
		} else if m := forPattern.FindStringSubmatch(segment); m != nil {
			vars[m[1]] = resolve(m[2]) // döngünün son turu
		} else if m := cdPattern.FindStringSubmatch(segment); m != nil {
			dir = absDir(resolve(m[1]), dir)
		} else if m := pattern.FindStringSubmatch(segment); m != nil {
			found = dir
			for _, option := range gitDirOption.FindAllStringSubmatch(m[1], -1) {
				found = absDir(resolve(option[1]), found)
			}
		}
	}
	return found
}

// CommitSubject dir'deki deponun son commit'inin konu satırıdır; commit since'ten eskiyse (bu komut commit atmadıysa) boş döner.
func (r *GitResolver) CommitSubject(dir string, since time.Time) string {
	if dir == "" {
		return ""
	}
	out, err := r.run(dir, "log", "-1", "--format=%ct %s")
	stamp, subject, _ := strings.Cut(out, " ")
	seconds, parseErr := strconv.ParseInt(stamp, 10, 64)
	if err != nil || parseErr != nil || seconds < since.Unix() {
		return ""
	}
	return strings.TrimSpace(subject)
}
