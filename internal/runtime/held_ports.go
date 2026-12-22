package runtime

// Sabit (held) portlar ana servisindir. Worktree çalışması onları yalnız başlarken denetler; derlemesi sürerken ana servis
// portu bırakırsa worktree alır ve ana servis bir daha hazır olamaz. Buradaki denetimler iki yönü de kapatır: ana başlatma
// hazır olmayan worktree varken reddedilir, portu yine de alan worktree durdurulur.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"

	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/store"
)

// ErrMainBlocked henüz hazır olmayan bir worktree çalışması yüzünden ana başlatmanın reddidir; HTTP katmanı 409 döner.
var ErrMainBlocked = errors.New("ana servis başlatılamadı")

// launcherPorts launcher'ın kullandığı portlardır: beklenen portlar ve bloğundaki sabit portlar (ör. gateway'in metrik
// portu beklenen port değildir).
func launcherPorts(c domain.CommandDefinition) map[int]bool {
	ports := map[int]bool{}
	for _, port := range c.ExpectedPorts {
		ports[port.Port] = true
	}
	if c.Worktree != nil {
		for _, port := range c.Worktree.HeldPorts {
			ports[port] = true
		}
	}
	return ports
}

// guardHeldPorts hazır olmayan bir worktree çalışmasının alabileceği bir portu kullanan ana launcher'ı reddeder. Porta
// bakılır, launcher kimliğine değil: aynı portları kullanan ikinci launcher da reddedilir. commandMu altında ve hiçbir şey
// durdurulmadan önce çağrılır; StartWorktree aynı kilidi tuttuğu için araya giremez.
func (m *Manager) guardHeldPorts(ctx context.Context, c domain.CommandDefinition) error {
	uses := launcherPorts(c)
	if len(uses) == 0 {
		return nil
	}
	runs, err := m.store.ActiveWorktreeRuns(ctx, "")
	if err != nil {
		return err
	}
	for _, run := range runs {
		if movedPortsListening(run) {
			continue
		}
		owner, err := m.store.Command(ctx, run.CommandDefinitionID)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		if owner.Worktree == nil {
			continue
		}
		for _, port := range owner.Worktree.HeldPorts {
			if uses[port] {
				return fmt.Errorf("%w: %q worktree çalışması henüz hazır değil ve %d portunu alabilir; hazır olmasını bekleyin ya da onu durdurun", ErrMainBlocked, run.Label, port)
			}
		}
	}
	return nil
}

// movedPortsListening worktree çalışmasının hazır olduğunu söyler: taşınan portlarının hepsi dinleniyor.
func movedPortsListening(run domain.Run) bool {
	return !slices.ContainsFunc(run.ExpectedPorts, func(port domain.ExpectedPort) bool { return !portOpen(port.Port) })
}

// claimRestartPorts yığın yeniden başlatmasını hiçbir şey durdurmadan önce denetler ve başlayacak üyelerin portlarını
// ayırır: durdurma ile başlatma ayrı kilitlerde koştuğu için araya giren worktree başlatması bu ayrımı görür. Dönen işlev
// ayrımı bırakır.
func (m *Manager) claimRestartPorts(ctx context.Context, stack domain.Stack, startPrerequisites bool) (func(), error) {
	m.commandMu.Lock()
	defer m.commandMu.Unlock()
	members := slices.Clone(stack.Members)
	if startPrerequisites {
		needed, err := m.unreadyPrerequisites(ctx, stack)
		if err != nil {
			return nil, err
		}
		for _, prerequisite := range needed {
			other, err := m.store.Stack(ctx, prerequisite.ID)
			if err != nil {
				return nil, err
			}
			members = append(members, other.Members...)
		}
	}
	var claimed []int
	for i, member := range members {
		c, err := m.store.Command(ctx, member.CommandID)
		if err != nil {
			return nil, err
		}
		// Durdurulmayan keep üyesi ve zaten çalışan ön koşul üyesi yeniden başlamaz.
		if _, keeps := m.dockerKeptByStack(ctx, member.CommandID); keeps {
			continue
		}
		if i >= len(stack.Members) {
			active, activeErr := m.store.ActiveRunsForCommand(ctx, c.ID)
			if activeErr != nil {
				return nil, activeErr
			}
			if len(active) > 0 {
				continue
			}
		}
		if err = m.guardHeldPorts(ctx, c); err != nil {
			return nil, err
		}
		for port := range launcherPorts(c) {
			claimed = append(claimed, port)
		}
	}
	for _, port := range claimed {
		m.restartingPorts[port]++
	}
	return func() {
		m.commandMu.Lock()
		defer m.commandMu.Unlock()
		for _, port := range claimed {
			m.restartingPorts[port]--
		}
	}, nil
}

// holdSpawn kapanış başlamadıysa closingMu'yu tutarak döner; dönen işlev bırakır. Süreç doğuran Start boyunca tutulur:
// Close bayrağı koymak için bu kilidi bekler, böylece doğan Run kapanışın listesine girer.
func (m *Manager) holdSpawn() (func(), error) {
	m.closingMu.Lock()
	if m.closing || m.ctx.Err() != nil {
		m.closingMu.Unlock()
		return nil, fmt.Errorf("%w: AgentShell kapanıyor", ErrWorktree)
	}
	return m.closingMu.Unlock, nil
}

// requireWorktreeStartAllowed commandMu altında, hiçbir şeye dokunulmadan önce koşar: kapanış başladıysa ya da yeniden
// başlatılmakta olan ana servis sabit portu kullanıyorsa reddeder. Kapanış Start'tan hemen önce holdSpawn ile yeniden
// denetlenir.
func (m *Manager) requireWorktreeStartAllowed(heldPorts []int) error {
	release, err := m.holdSpawn()
	if err != nil {
		return err
	}
	release()
	for _, port := range heldPorts {
		if m.restartingPorts[port] > 0 {
			return fmt.Errorf("%w: %d portunu kullanan ana servis yeniden başlatılıyor; bitince tekrar deneyin", ErrWorktree, port)
		}
	}
	return nil
}

// stopIfHoldingPort kendi süreç ağacı launcher'ının sabit portlarından birini dinleyen worktree çalışmasını durdurur:
// port ana servisindir ve worktree onu tuttukça ana servis açılamaz. Sebep Run kaydına ve günlüğe yazılır.
func (m *Manager) stopIfHoldingPort(r *domain.Run, listeners []domain.Listener) bool {
	// Gözlemin süresi ps ve lsof ile tükenmiş olabilir: sabit port denetimi ona bağlı kalmaz.
	c, err := m.store.Command(context.Background(), r.CommandDefinitionID)
	if err != nil || c.Worktree == nil {
		return false
	}
	i := slices.IndexFunc(listeners, func(l domain.Listener) bool { return slices.Contains(c.Worktree.HeldPorts, l.Port) })
	if i < 0 {
		return false
	}
	if r.Status == domain.RunStopping {
		return true
	}
	reason := fmt.Sprintf("worktree süreci sabit %d portunu aldı; bu port ana servisindir ve ana servis açılabilsin diye çalışma durduruldu. Ana servisi başlatıp hazır olunca bu worktree'yi yeniden başlatın", listeners[i].Port)
	for _, path := range []string{r.CombinedPath, r.StderrPath} {
		if file, openErr := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o600); openErr == nil {
			_, _ = fmt.Fprintf(file, "[AgentShell] %s\n", reason)
			_ = file.Close()
		}
	}
	_, _ = m.stop(context.Background(), r.ID, reason)
	return true
}

// StartLinked API'den gelen ham Run'ı başlatır. Bir launcher'a bağlıysa (command_definition_id) o launcher'ın ana
// başlatması gibi sabit port denetiminden geçer.
func (m *Manager) StartLinked(ctx context.Context, spec domain.StartSpec) (*domain.Run, error) {
	if spec.CommandDefinitionID == "" {
		return m.Start(ctx, spec)
	}
	m.commandMu.Lock()
	defer m.commandMu.Unlock()
	c, err := m.store.Command(ctx, spec.CommandDefinitionID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	if err == nil {
		if err = m.guardHeldPorts(ctx, c); err != nil {
			return nil, err
		}
	}
	return m.Start(ctx, spec)
}
