package chat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

const checkTimeout = 12 * time.Minute

// Checker takip kontrolünü yapan, yalnız okuyabilen tek seferlik claude çağrısını çalıştırır.
type Checker struct {
	CLI func(ctx context.Context) (path, source string, err error)
	// Self AgentShell ikilisidir: her araç çağrısından önce `followup guard` alt komutu sorulur (ReadOnlyTool).
	Self string
	Env  []string
}

// CheckSpec bir kontroldür. Started süreç başlayınca pid ile çağrılır.
type CheckSpec struct {
	SessionID, Cwd, Title, Prompt, Schema string
	Started                               func(pid int)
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
	guard := map[string]any{"hooks": map[string]any{"PreToolUse": []any{map[string]any{"matcher": "*", "hooks": []any{map[string]any{"type": "command", "command": shellQuote(c.Self) + " followup guard"}}}}}}
	settings, _ := json.Marshal(guard)
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "-p", "--session-id="+spec.SessionID, "--name="+spec.Title, "--model=sonnet", "--effort=high", "--permission-mode=dontAsk",
		"--settings="+string(settings), "--json-schema="+spec.Schema, "--output-format=json")
	cmd.Dir, cmd.Env, cmd.Stdin = spec.Cwd, append(cleanEnv(os.Environ()), c.Env...), strings.NewReader(spec.Prompt)
	groupKill(cmd)
	var stdout bytes.Buffer
	errTail := &tail{}
	cmd.Stdout, cmd.Stderr = &stdout, errTail
	if err = cmd.Start(); err != nil {
		return nil, fmt.Errorf("claude başlatılamadı: %w", err)
	}
	if spec.Started != nil {
		spec.Started(cmd.Process.Pid)
	}
	waitErr := cmd.Wait()
	if ctx.Err() == context.DeadlineExceeded {
		return nil, errors.New("kontrol 12 dakikada bitmedi")
	}
	var reply struct {
		IsError bool            `json:"is_error"`
		Result  string          `json:"result"`
		Output  json.RawMessage `json:"structured_output"`
	}
	if json.Unmarshal(stdout.Bytes(), &reply) != nil {
		return nil, fmt.Errorf("claude yanıt vermedi: %v %s", waitErr, errTail.String())
	}
	if reply.IsError || len(reply.Output) == 0 || string(reply.Output) == "null" {
		return nil, errors.New("kontrol sonuç vermedi: " + firstLineTitle(reply.Result))
	}
	return reply.Output, nil
}

func shellQuote(text string) string { return "'" + strings.ReplaceAll(text, "'", `'\''`) + "'" }
