package runtime

import (
	"context"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/agents"
)

// AutoTrack yeni sohbetlerin kendiliğinden takibe alındığını söyler.
func (m *Manager) AutoTrack() bool { return m.agent.autoTrack.Load() }

// SetAutoTrack otomatik takibi açar ya da kapatır. Takipteki ve takipten çıkarılmış sohbetler değişmez.
func (m *Manager) SetAutoTrack(ctx context.Context, on bool) error {
	if err := m.store.SetAgentAutoTrack(ctx, on); err != nil {
		return err
	}
	m.agent.autoTrack.Store(on)
	return nil
}

// AutoTrackAgent ayar açıkken, hakkında karar verilmemiş bir sohbeti takibe alır. Takipten çıkarılmış sohbete dokunmaz. Tek seferlik SDK çağrıları
// (claude -p, betikler) takibe girmez. Nereden açıldığı henüz bilinmiyorsa karar sonraki olaya kalır.
func (m *Manager) AutoTrackAgent(sessionID, hookEvent, transcriptPath string) {
	a := m.agent
	if !a.autoTrack.Load() || hookEvent == "SessionEnd" || a.isTracked(sessionID) || a.isOptedOut(sessionID) {
		return
	}
	entrypoint := agents.ReadEntrypoint(transcriptPath)
	if entrypoint == "" {
		return
	}
	a.trackedMu.Lock()
	defer a.trackedMu.Unlock()
	if a.optedOut[sessionID] {
		return // okuma sürerken takipten çıkarıldı
	}
	if strings.HasPrefix(entrypoint, "sdk") {
		a.optedOut[sessionID] = true // yalnız bellekte: her olayda dosya yeniden okunmasın
		return
	}
	a.tracked[sessionID] = true
	// Eski bir kaydı varsa bayrağı burada yazılır; kaydı yoksa satırı işçi takipli oluşturur.
	_ = m.store.SetAgentTracking(context.Background(), sessionID, true, time.Now())
}

func (a *agentIngest) isOptedOut(id string) bool {
	a.trackedMu.RLock()
	defer a.trackedMu.RUnlock()
	return a.optedOut[id]
}
