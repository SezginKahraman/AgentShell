package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

const gatePollInterval = 50 * time.Millisecond

// FailedGate yığının başlamasını durduran bir ön kontroldür. Description kullanıcıya ne yapacağını söyler.
type FailedGate struct {
	CheckID     string `json:"check_id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	StackName   string `json:"stack_name"`
	Reason      string `json:"reason"`
	RunID       string `json:"run_id,omitempty"`
}

// ErrStackGate before_start kontrolü geçmediği için hiçbir üyenin başlatılmadığını bildirir.
type ErrStackGate struct{ Failed []FailedGate }

func (e *ErrStackGate) Error() string {
	names := make([]string, len(e.Failed))
	for i, gate := range e.Failed {
		names[i] = gate.Name + " (" + gate.Reason + ")"
	}
	return "başlamadan önceki kontrol geçmedi: " + strings.Join(names, "; ")
}

type skipStackChecksKey struct{}

// WithSkippedStackChecks kullanıcının "yine de başlat" kararını taşır: before_start kontrolleri koşmaz.
func WithSkippedStackChecks(ctx context.Context) context.Context {
	return context.WithValue(ctx, skipStackChecksKey{}, true)
}

// runStackGates yığının before_start kontrollerini koşar ve bitmelerini bekler; geçmeyen varsa ErrStackGate döner.
func (m *Manager) runStackGates(ctx context.Context, stack domain.Stack) error {
	if skip, _ := ctx.Value(skipStackChecksKey{}).(bool); skip {
		return nil
	}
	ownerType := "stack"
	checks, err := m.store.Checks(ctx, &ownerType, &stack.ID)
	if err != nil {
		return err
	}
	var failed []FailedGate
	for _, check := range checks {
		if check.Trigger != domain.CheckBeforeStart {
			continue
		}
		run, reason := m.runGate(ctx, check)
		if reason == "" {
			continue
		}
		gate := FailedGate{CheckID: check.ID, Name: check.Name, Description: check.Description, StackName: stack.Name, Reason: reason}
		if run != nil {
			gate.RunID = run.ID
		}
		failed = append(failed, gate)
	}
	if len(failed) > 0 {
		return &ErrStackGate{Failed: failed}
	}
	return nil
}

// runGate tek bir kontrolü koşar; geçtiyse sebep boştur.
func (m *Manager) runGate(ctx context.Context, check domain.CheckDefinition) (*domain.Run, string) {
	run, err := m.RunCheck(ctx, check, nil)
	if err != nil && !(errors.Is(err, ErrAlreadyRunning) && run != nil) {
		return run, err.Error()
	}
	timeout := time.Duration(check.TimeoutMS) * time.Millisecond
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout+5*time.Second) // kontrolün kendi süresi dolunca Run zaten kapanır
	defer cancel()
	ticker := time.NewTicker(gatePollInterval)
	defer ticker.Stop()
	for {
		current, loadErr := m.store.Run(ctx, run.ID)
		if loadErr == nil && !current.Active() {
			if current.Status == domain.RunCompleted && (current.ExitCode == nil || *current.ExitCode == 0) {
				return current, ""
			}
			if current.StopReason != "" && check.Kind == "http" {
				return current, current.StopReason
			}
			if current.ExitCode != nil {
				return current, fmt.Sprintf("çıkış kodu %d", *current.ExitCode)
			}
			return current, "kontrol tamamlanamadı"
		}
		select {
		case <-ctx.Done():
			return run, "kontrol süresinde bitmedi"
		case <-ticker.C:
		}
	}
}
