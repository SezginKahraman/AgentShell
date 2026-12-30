package chat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

// ErrSessionClosed sohbetin bu makinede açık bir süreci olmadığını söyler: uyandırılamaz.
var ErrSessionClosed = errors.New("sohbet kapalı")

const (
	bellListTimeout = 20 * time.Second
	bellRingTimeout = 60 * time.Second
	// courierModel zili çalan küçük çağrının modelidir: tek işi bir aracı bir kez çağırmaktır.
	courierModel = "haiku"
)

// Bell açık Claude Code sohbetlerini listeler ve boştakini uyandırır. Sohbetler arası mesajın desteklenen tek yolu Claude'un kendi SendMessage aracıdır;
// bu yüzden zili kısa ömürlü bir claude çağrısı çalar. Bu çağrı yalnız o aracı kullanabilir ve kullanıcının yazdığı metni görmez.
type Bell struct {
	CLI  func(ctx context.Context) (path, source string, err error)
	Home string
	// Dir çağrının çalıştığı klasördür; içinde CLAUDE.md olmayan bir yer seçilir.
	Dir string
	Env []string
}

type liveSession struct {
	PID       int    `json:"pid"`
	SessionID string `json:"sessionId"`
	Status    string `json:"status"`
}

// Live açık sohbetlerin durumudur (oturum kimliği -> idle, busy ...). Listede olmayan sohbet kapalıdır.
func (b *Bell) Live(ctx context.Context) (map[string]string, error) {
	sessions, err := b.sessions(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, session := range sessions {
		if session.PID > 0 {
			out[session.SessionID] = session.Status
		}
	}
	return out, nil
}

func (b *Bell) sessions(ctx context.Context) ([]liveSession, error) {
	ctx, cancel := context.WithTimeout(ctx, bellListTimeout)
	defer cancel()
	out, err := b.run(ctx, "agents", "--json")
	if err != nil {
		return nil, err
	}
	var sessions []liveSession
	if err = json.Unmarshal(out, &sessions); err != nil {
		return nil, fmt.Errorf("açık sohbetler okunamadı: %w", err)
	}
	return sessions, nil
}

// Ring sohbete text'i gönderir; sohbet boştaysa bununla uyanır. Metin sabit bir bildirim olmalıdır: karşı taraf onu başka bir oturumdan gelmiş sayar.
func (b *Bell) Ring(ctx context.Context, sessionID, text string) error {
	sessions, err := b.sessions(ctx)
	if err != nil {
		return err
	}
	address := ""
	for _, session := range sessions {
		if session.SessionID == sessionID && session.PID > 0 {
			if address, err = b.address(session); err != nil {
				return err
			}
		}
	}
	if address == "" {
		return ErrSessionClosed
	}
	order, _ := json.Marshal(map[string]string{"to": address, "message": text})
	ctx, cancel := context.WithTimeout(ctx, bellRingTimeout)
	defer cancel()
	out, err := b.run(ctx, "-p", "Load the SendMessage tool if it is deferred, then call it exactly once with this input: "+string(order)+" Do nothing else.",
		"--model", courierModel, "--allowedTools", "SendMessage,ToolSearch", "--strict-mcp-config", "--mcp-config", `{"mcpServers":{}}`,
		"--no-session-persistence", "--output-format", "json", "--verbose")
	if err != nil {
		return err
	}
	return delivered(out)
}

// address sohbetin mesaj adresidir. Ad yerine adres kullanılır: iki sohbet aynı adı taşıyabilir.
func (b *Bell) address(session liveSession) (string, error) {
	raw, err := os.ReadFile(filepath.Join(b.Home, ".claude", "sessions", fmt.Sprintf("%d.json", session.PID)))
	if err != nil {
		return "", errors.New("sohbetin adresi okunamadı")
	}
	var file struct {
		SessionID string `json:"sessionId"`
		Socket    string `json:"messagingSocketPath"`
	}
	if json.Unmarshal(raw, &file) != nil || file.SessionID != session.SessionID || !filepath.IsAbs(file.Socket) {
		return "", errors.New("sohbet mesaj kabul etmiyor")
	}
	return "uds:" + file.Socket, nil
}

// delivered çağrının araç sonucuna bakar: modelin "gönderdim" demesi yetmez.
func delivered(out []byte) error {
	var lines []struct {
		Message json.RawMessage `json:"message"`
	}
	if err := json.Unmarshal(out, &lines); err != nil {
		return fmt.Errorf("uyandırma yanıtı okunamadı: %w", err)
	}
	last := ""
	for _, line := range lines {
		for _, block := range blocksOf(line.Message) {
			if block.Type != "tool_result" {
				continue
			}
			text := strings.ReplaceAll(string(block.Content), `\"`, `"`)
			if strings.Contains(text, `"success":true`) {
				return nil
			}
			last = text
		}
	}
	if len(last) > 200 {
		last = last[:200]
	}
	return errors.New("mesaj sohbete ulaşmadı: " + last)
}

func (b *Bell) run(ctx context.Context, args ...string) ([]byte, error) {
	path, _, err := b.CLI(ctx)
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir, cmd.Env = b.Dir, append(cleanEnv(os.Environ()), b.Env...)
	groupKill(cmd)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err = cmd.Run(); err != nil {
		note := strings.TrimSpace(stderr.String())
		if len(note) > 200 {
			note = note[len(note)-200:]
		}
		return nil, fmt.Errorf("claude çalışmadı: %w %s", err, note)
	}
	return stdout.Bytes(), nil
}

// groupKill süre dolunca yalnız claude'u değil açtığı MCP sunucularını da durdurur.
func groupKill(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 5 * time.Second
}

// sessionEnv Claude Code'un kendi sohbetinden başlattığı süreçlere geçirdiği değişkenlerin önekleridir.
var sessionEnv = []string{"CLAUDECODE=", "CLAUDE_PID=", "CLAUDE_EFFORT=", "CLAUDE_AGENT_SDK_VERSION=", "CLAUDE_CODE_SESSION", "CLAUDE_CODE_ENTRYPOINT=", "CLAUDE_CODE_SSE_PORT=",
	"CLAUDE_CODE_MESSAGING_", "CLAUDE_CODE_CHILD_", "CLAUDE_CODE_STARTER_", "CLAUDE_CODE_HOST_", "CLAUDE_CODE_EXECPATH="}

// ForgetSession aynı izleri çalışan süreçten siler: sunucunun başlattığı servisler onu başlatan sohbetin adıyla yazmasın.
func ForgetSession() {
	for _, entry := range os.Environ() {
		if isSessionEnv(entry) {
			name, _, _ := strings.Cut(entry, "=")
			_ = os.Unsetenv(name)
		}
	}
}

// cleanEnv AgentShell'i başlatan sohbetin izlerini siler: AgentShell bir Claude sohbetinden başlatıldıysa yeni süreç kendini o sohbetin parçası saymasın.
func cleanEnv(env []string) []string { return slices.DeleteFunc(slices.Clone(env), isSessionEnv) }

func isSessionEnv(entry string) bool {
	return slices.ContainsFunc(sessionEnv, func(prefix string) bool { return strings.HasPrefix(entry, prefix) })
}
