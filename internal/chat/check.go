package chat

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const checkTimeout = 12 * time.Minute

// Checker yalnız okuyabilen tek seferlik claude çağrısını çalıştırır: takip kontrolleri ve nöbetçiler (agentshell ask).
type Checker struct {
	CLI func(ctx context.Context) (path, source string, err error)
	// Self AgentShell ikilisidir: her araç çağrısından önce `followup guard` alt komutu sorulur (ReadOnlyTool).
	Self string
	Env  []string
}

// CheckSpec bir kontroldür. Started süreç başlayınca pid ile çağrılır.
type CheckSpec struct {
	SessionID, Cwd, Title, Prompt, Schema string
	// Model ve Effort boşsa sonnet ve high'dır; Timeout sıfırsa 12 dakikadır.
	Model, Effort string
	Timeout       time.Duration
	// Private kullanıcının özel Slack yazışmalarını da okutur (PrivateSlack).
	Private bool
	// Ephemeral çağrının konuşmasını diske yazmaz: birkaç dakikada bir çalışan nöbetçi sohbet listesini doldurmasın.
	Ephemeral bool
	// Light kullanıcı ayarlarını, eklentileri ve yerel MCP sunucularını yüklemez; claude.ai bağlayıcıları (Slack) kalır. Kısa bakışın gideri üçte bire iner.
	Light   bool
	Started func(pid int)
	// Report çağrı bitince, sonuç vermese de, harcananı bildirir.
	Report func(RunUsage)
}

// gitSafety okunan depodaki dosyaların git'e komut çalıştırtmasını kapatır: incelenen MR, içine git ayarı konmuş bir klasör ekleyebilir.
var gitSafety = []string{"GIT_CONFIG_COUNT=3", "GIT_CONFIG_KEY_0=safe.bareRepository", "GIT_CONFIG_VALUE_0=explicit", "GIT_CONFIG_KEY_1=core.fsmonitor", "GIT_CONFIG_VALUE_1=false",
	"GIT_CONFIG_KEY_2=log.showSignature", "GIT_CONFIG_VALUE_2=false"}

// localServers kullanıcının kendi kurduğu MCP sunucularının adlarıdır (~/.claude.json).
func localServers() []map[string]string {
	home, _ := os.UserHomeDir()
	raw, _ := os.ReadFile(filepath.Join(home, ".claude.json"))
	var config struct {
		Servers map[string]json.RawMessage `json:"mcpServers"`
	}
	_ = json.Unmarshal(raw, &config)
	names := []map[string]string{}
	for name := range config.Servers {
		names = append(names, map[string]string{"serverName": name})
	}
	return names
}

// NewSessionID yeni bir sohbet kimliği üretir.
func NewSessionID() string { return newUUID() }

// Check kontrolü yapar ve şemaya uyan sonucu döner. İzin kipi dontAsk'tır: kapı kancası bir nedenle çalışmazsa da izin verilmemiş her çağrı reddedilir.
func (c *Checker) Check(ctx context.Context, spec CheckSpec) (json.RawMessage, error) {
	path, _, err := c.CLI(ctx)
	if err != nil {
		return nil, err
	}
	if !validSessionID(spec.SessionID) {
		return nil, fmt.Errorf("%w: oturum kimliği UUID olmalı", ErrInvalid)
	}
	model, effort, timeout := cmp.Or(spec.Model, "sonnet"), cmp.Or(spec.Effort, "high"), cmp.Or(spec.Timeout, checkTimeout)
	if !modelPattern.MatchString(model) || !modelPattern.MatchString(effort) {
		return nil, fmt.Errorf("%w: model ya da effort", ErrInvalid)
	}
	gate := shellQuote(c.Self) + " followup guard"
	if spec.Private {
		gate += " -private"
	}
	guard := map[string]any{"hooks": map[string]any{"PreToolUse": []any{map[string]any{"matcher": "*", "hooks": []any{map[string]any{"type": "command", "command": gate}}}}}}
	if spec.Light {
		guard["deniedMcpServers"] = localServers()
	}
	settings, _ := json.Marshal(guard)
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	args := []string{"-p", "--session-id=" + spec.SessionID, "--name=" + spec.Title, "--model=" + model, "--effort=" + effort, "--permission-mode=dontAsk",
		"--settings=" + string(settings), "--json-schema=" + spec.Schema, "--output-format=stream-json", "--verbose"}
	if spec.Ephemeral {
		args = append(args, "--no-session-persistence")
	}
	if spec.Light {
		args = append(args, "--setting-sources=project")
	}
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir, cmd.Env, cmd.Stdin = spec.Cwd, slices.Concat(cleanEnv(os.Environ()), gitSafety, c.Env), strings.NewReader(spec.Prompt)
	groupKill(cmd)
	stdout := &streamReader{}
	errTail := &tail{}
	cmd.Stdout, cmd.Stderr = stdout, errTail
	if err = cmd.Start(); err != nil {
		return nil, fmt.Errorf("claude başlatılamadı: %w", err)
	}
	if spec.Started != nil {
		spec.Started(cmd.Process.Pid)
	}
	waitErr := cmd.Wait()
	stdout.flush()
	if spec.Report != nil {
		spec.Report(stdout.usage())
	}
	if ctx.Err() == context.DeadlineExceeded {
		return nil, fmt.Errorf("kontrol %d dakikada bitmedi", int(timeout.Minutes()))
	}
	reply := stdout.reply
	if reply == nil {
		return nil, fmt.Errorf("claude yanıt vermedi: %v %s", waitErr, errTail.String())
	}
	if reply.IsError || len(reply.Output) == 0 || string(reply.Output) == "null" {
		return nil, errors.New("kontrol sonuç vermedi: " + firstLineTitle(reply.Result))
	}
	return reply.Output, nil
}

func shellQuote(text string) string { return "'" + strings.ReplaceAll(text, "'", `'\''`) + "'" }
