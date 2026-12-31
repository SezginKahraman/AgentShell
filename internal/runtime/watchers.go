package runtime

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

const (
	watchersMax = 20
	// watcherGone bu kadar süredir yazmayan nöbetçi kaldırılmış sayılır ve listeden düşer. Daha kısa kesinti panelde "durmuş olabilir" diye görünür.
	watcherGone = 48 * time.Hour
)

type watchers struct {
	mu   sync.Mutex
	list map[string]domain.Watcher
}

// SaveWatcher bir nöbetçinin son durumunu yazar.
func (m *Manager) SaveWatcher(w domain.Watcher) error {
	w, err := domain.NormalizeWatcher(w)
	if err != nil {
		return err
	}
	w.CheckedAt = time.Now()
	m.watchers.mu.Lock()
	if _, known := m.watchers.list[w.Name]; !known && len(m.watchers.list) >= watchersMax {
		m.watchers.mu.Unlock()
		return fmt.Errorf("%w: en çok %d nöbetçi", domain.ErrWatcher, watchersMax)
	}
	if m.watchers.list == nil {
		m.watchers.list = map[string]domain.Watcher{}
	}
	m.watchers.list[w.Name] = w
	m.watchers.mu.Unlock()
	m.publishLounge(0)
	return nil
}

// watcherLate yazılması beklenen zamanın bu kadar aşılması nöbetçinin durduğunu düşündürür (web/src/watchers.tsx LATE_MS).
const watcherLate = 5 * time.Minute

// activeWatcher sohbet kimliği verilen nöbetçi çalışıyorsa onu döner.
func (m *Manager) activeWatcher(sessionID string) (domain.Watcher, bool) {
	name, _ := domain.WatcherOf(sessionID)
	m.watchers.mu.Lock()
	defer m.watchers.mu.Unlock()
	w, known := m.watchers.list[name]
	return w, known && time.Since(w.CheckedAt) <= time.Duration(w.EverySeconds)*time.Second+watcherLate
}

// dropWatcher kapatılan ya da silinen akışın satırını kaldırır.
func (m *Manager) dropWatcher(name string) {
	m.watchers.mu.Lock()
	delete(m.watchers.list, name)
	m.watchers.mu.Unlock()
	m.publishLounge(0)
}

// Watchers nöbetçilerdir, ada göre sıralı.
func (m *Manager) Watchers() []domain.Watcher {
	m.watchers.mu.Lock()
	defer m.watchers.mu.Unlock()
	out := []domain.Watcher{}
	for name, w := range m.watchers.list {
		if time.Since(w.CheckedAt) > watcherGone {
			delete(m.watchers.list, name)
			continue
		}
		out = append(out, w)
	}
	slices.SortFunc(out, func(a, b domain.Watcher) int { return strings.Compare(a.Title, b.Title) })
	return out
}
