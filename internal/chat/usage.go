package chat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

const probeTimeout = time.Minute

// RunUsage bir claude çağrısının harcadığı ve hesabın o andaki limitleridir.
type RunUsage struct {
	Models map[string]domain.ModelUsage
	Limits *domain.Limits
}

type streamReply struct {
	Type       string                  `json:"type"`
	IsError    bool                    `json:"is_error"`
	Result     string                  `json:"result"`
	Output     json.RawMessage         `json:"structured_output"`
	ModelUsage map[string]streamTokens `json:"modelUsage"`
}

type streamTokens struct {
	Input        int64   `json:"inputTokens"`
	Output       int64   `json:"outputTokens"`
	CacheRead    int64   `json:"cacheReadInputTokens"`
	CacheWrite   int64   `json:"cacheCreationInputTokens"`
	CacheWrite5m int64   `json:"cacheCreationEphemeral5mInputTokens"`
	CacheWrite1h int64   `json:"cacheCreationEphemeral1hInputTokens"`
	Cost         float64 `json:"costUSD"`
}

// streamReader stream-json çıktısından yalnız result ve rate_limit_event satırlarını tutar; araç sonuçları bellekte birikmez.
type streamReader struct {
	line   []byte
	reply  *streamReply
	limits *domain.Limits
}

func (s *streamReader) Write(p []byte) (int, error) {
	n := len(p)
	for {
		i := bytes.IndexByte(p, '\n')
		if i < 0 {
			s.line = append(s.line, p...)
			return n, nil
		}
		s.line = append(s.line, p[:i]...)
		s.flush()
		p = p[i+1:]
	}
}

func (s *streamReader) flush() {
	line := s.line
	s.line = s.line[:0]
	switch {
	case bytes.Contains(line, []byte(`"rate_limit_event"`)):
		type window struct {
			Used     float64 `json:"utilization"`
			ResetsAt int64   `json:"resetsAt"`
		}
		var event struct {
			Type string `json:"type"`
			Info struct {
				Windows struct {
					FiveHour *window `json:"five_hour"`
					SevenDay *window `json:"seven_day"`
				} `json:"unifiedWindows"`
			} `json:"rate_limit_info"`
		}
		if json.Unmarshal(line, &event) != nil || event.Type != "rate_limit_event" {
			return
		}
		limit := func(w *window) *domain.LimitWindow {
			if w == nil {
				return nil
			}
			return &domain.LimitWindow{Used: w.Used, ResetsAt: time.Unix(w.ResetsAt, 0).UTC()}
		}
		if found := (domain.Limits{FiveHour: limit(event.Info.Windows.FiveHour), SevenDay: limit(event.Info.Windows.SevenDay)}); found != (domain.Limits{}) {
			s.limits = &found
		}
	case bytes.Contains(line, []byte(`"type":"result"`)):
		var reply streamReply
		if json.Unmarshal(line, &reply) == nil && reply.Type == "result" {
			s.reply = &reply
		}
	}
}

func (s *streamReader) usage() RunUsage {
	out := RunUsage{Limits: s.limits, Models: map[string]domain.ModelUsage{}}
	if s.reply == nil {
		return out
	}
	for name, t := range s.reply.ModelUsage {
		model := domain.CanonicalModel(name)
		u := out.Models[model]
		cost := t.Cost
		if cost == 0 {
			cost = domain.ModelCost(model, domain.TokenCounts{Input: t.Input, Write5m: max(t.CacheWrite5m, t.CacheWrite-t.CacheWrite1h), Write1h: t.CacheWrite1h, CacheRead: t.CacheRead, Output: t.Output})
		}
		u.Input, u.CacheWrite, u.CacheRead, u.Output, u.Cost = u.Input+t.Input, u.CacheWrite+t.CacheWrite, u.CacheRead+t.CacheRead, u.Output+t.Output, u.Cost+cost
		out.Models[model] = u
	}
	return out
}

// ConfigDir claude'un bu süreçte kullanacağı ayar klasörüdür; hesabı bu belirler.
func ConfigDir() string {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return filepath.Clean(dir)
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude")
}

func defaultConfigDir(dir string) bool {
	home, err := os.UserHomeDir()
	return err == nil && dir == filepath.Join(home, ".claude")
}

// AccountName hesabın ekranda görünen adıdır: oturum e-postasının @ öncesi. Dosyadan başka alan okunmaz.
func AccountName(dir string) string {
	path := filepath.Join(dir, ".claude.json")
	if defaultConfigDir(dir) {
		path = dir + ".json"
	}
	var config struct {
		Account struct {
			Email string `json:"emailAddress"`
		} `json:"oauthAccount"`
	}
	raw, err := os.ReadFile(path)
	if err == nil && json.Unmarshal(raw, &config) == nil {
		if name, _, found := strings.Cut(config.Account.Email, "@"); found && name != "" {
			return name
		}
	}
	return strings.TrimPrefix(filepath.Base(dir), ".")
}

// Probe hesabın limitlerini öğrenmek için araçsız, küçük bir Haiku çağrısı yapar; konuşması saklanmaz.
func Probe(ctx context.Context, path, account, cwd string) (*domain.Limits, error) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "-p", "--model=haiku", "--tools", "", "--strict-mcp-config", "--no-session-persistence", "--setting-sources=project",
		"--output-format=stream-json", "--verbose")
	env := slices.DeleteFunc(cleanEnv(os.Environ()), func(e string) bool { return strings.HasPrefix(e, "CLAUDE_CONFIG_DIR=") })
	// Varsayılan klasörde değişken verilmez: verilirse claude giriş bilgisini başka yerde arar.
	if !defaultConfigDir(account) {
		env = append(env, "CLAUDE_CONFIG_DIR="+account)
	}
	cmd.Dir, cmd.Env, cmd.Stdin = cwd, env, strings.NewReader("ok")
	groupKill(cmd)
	stream := &streamReader{}
	cmd.Stdout = stream
	err := cmd.Run()
	stream.flush()
	// Limit dolduğunda çağrı hata verir ama limit satırı yine gelir.
	if stream.limits != nil {
		return stream.limits, nil
	}
	if err == nil {
		err = errors.New("limit bilgisi gelmedi")
	}
	return nil, err
}
