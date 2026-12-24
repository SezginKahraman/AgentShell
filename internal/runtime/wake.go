package runtime

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/agentshell/agentshell/internal/agents"
	"github.com/agentshell/agentshell/internal/chat"
	"github.com/agentshell/agentshell/internal/domain"
)

// Bell boştaki sohbeti uyandırır (chat.Bell). Live açık sohbetlerin durumunu verir; Resume kapalı sohbeti arka planda sürdürür.
type Bell interface {
	Live(ctx context.Context) (map[string]string, error)
	Ring(ctx context.Context, sessionID, text string) error
	Resume(ctx context.Context, sessionID, text string) error
}

const (
	bellIdle    = "idle"
	wakeMaxOpen = 2
	// wakeMaxPoll uzun süre çalışan ajanın en seyrek yoklanma aralığıdır.
	wakeMaxPoll = 2 * time.Minute
)

// wakeText uyanan sohbete giden sabit bildirimdir. Kullanıcının metni burada yoktur: mesaj, sohbetin kendi kancasıyla gelir (LoungeInbox).
const wakeText = "AgentShell bildirimi: kullanıcı Meydan'da sana yazdı. Mesajı bu turda bir not olarak görürsün; görmezsen read_lounge aracıyla ya da `agentshell lounge read` komutuyla oku ve Meydan'da cevapla. Bu bildirimin kendisini yanıtlama."

type waker struct {
	bell Bell
	// delay kancaya, poll ve settle durum denetimine bırakılan süredir (testler kısaltır).
	delay, poll, settle time.Duration
	mu                  sync.Mutex
	busy                map[string]bool
	slots               chan struct{}
}

// SetBell uyandırmayı açar; verilmezse boştaki sohbet mesajı kendi sırası gelince görür.
func (m *Manager) SetBell(bell Bell) {
	m.waker = &waker{bell: bell, delay: 3 * time.Second, poll: 15 * time.Second, settle: 90 * time.Second, busy: map[string]bool{}, slots: make(chan struct{}, wakeMaxOpen)}
}

// ResumeWakes AgentShell yeniden başlayınca yarım kalan uyandırmaları sürdürür: iletilmemiş ve sonucu belli olmayan mesajlar.
func (m *Manager) ResumeWakes() {
	ctx := m.ctx
	messages, err := m.store.LoungeUserMessages(ctx, 0, time.Now().Add(-loungeInboxAge))
	if err != nil || len(messages) == 0 {
		return
	}
	first, last := messages[0].ID, messages[len(messages)-1].ID
	seen, seenErr := m.store.LoungeSeen(ctx, first, last)
	states, stateErr := m.store.LoungeWakes(ctx, first, last)
	if seenErr != nil || stateErr != nil {
		return
	}
	for _, msg := range messages {
		for _, id := range msg.Targets {
			if state := states[msg.ID][id]; !slices.Contains(seen[msg.ID], id) && state != domain.WakeClosed && state != domain.WakeFailed {
				go m.wake(msg.ID, id)
			}
		}
	}
}

// wakeTargets kullanıcının adıyla seslendiği sohbetlerden boşta olanları uyandırır. Yalnız kullanıcı mesajı uyandırır: ajanlar birbirini uyandırabilseydi
// iki sohbet sonsuza dek birbirini çalıştırabilirdi. Adsız mesaj da uyandırmaz.
func (m *Manager) wakeTargets(msg domain.LoungeMessage) {
	if m.waker == nil || msg.Kind != domain.LoungeKindUser {
		return
	}
	for _, id := range msg.Targets {
		go m.wake(msg.ID, id)
	}
}

func (m *Manager) wake(messageID int64, sessionID string) {
	w := m.waker
	ctx, cancel := context.WithTimeout(m.ctx, loungeInboxAge) // bundan eski mesaj zaten iletilmez
	defer cancel()
	seen := func() bool {
		all, err := m.store.LoungeSeen(ctx, messageID, messageID)
		return err != nil || slices.Contains(all[messageID], sessionID)
	}
	mark := func(state string) {
		if m.store.SetLoungeWake(ctx, messageID, sessionID, state) == nil {
			m.publishLounge(messageID)
		}
	}
	if !m.sleep(ctx, w.delay) || seen() { // çalışan ajan mesajı zaten bir sonraki adımında alır
		return
	}
	for !w.take(sessionID) { // aynı sohbet için bir zil yeter: uyanınca bütün mesajlarını alır
		if !m.sleep(ctx, w.poll) || seen() {
			return
		}
	}
	defer w.drop(sessionID)
	pause := w.poll
	for {
		live, err := w.bell.Live(ctx)
		if err != nil {
			mark(domain.WakeFailed)
			return
		}
		status, open := live[sessionID]
		if !open || status == bellIdle {
			if !open {
				if session, loadErr := m.store.AgentSession(ctx, sessionID); loadErr != nil || !canResume(session) {
					mark(domain.WakeClosed)
					return
				}
			}
			mark(domain.WakeRinging)
			if !m.ring(ctx, sessionID, open) {
				mark(domain.WakeFailed)
				return
			}
			for waited := time.Duration(0); waited < w.settle; waited += w.poll / 5 {
				if !m.sleep(ctx, w.poll/5) || seen() {
					return
				}
			}
			mark(domain.WakeFailed)
			return
		}
		// Çalışıyor ya da izin bekliyor: turun sonunda mesajı kendisi alır, almazsa boşa düşünce uyandırılır.
		if !m.sleep(ctx, pause) || seen() {
			return
		}
		pause = min(pause*2, max(wakeMaxPoll, w.poll))
	}
}

// canResume kapalı sohbetin arka planda sürdürülebileceğini söyler: takipte olmalı ve konuşma dosyası durmalı.
func canResume(session domain.AgentSession) bool {
	return session.WebRun || session.Tracked && agents.ReadStartDir(session.TranscriptPath) != ""
}

func (m *Manager) ring(ctx context.Context, sessionID string, open bool) bool {
	w := m.waker
	select {
	case w.slots <- struct{}{}:
	case <-ctx.Done():
		return false
	}
	defer func() { <-w.slots }()
	var err error
	if open {
		err = w.bell.Ring(ctx, sessionID, wakeText)
	} else {
		err = w.bell.Resume(ctx, sessionID, wakeText)
	}
	if err != nil && !errors.Is(err, chat.ErrSessionClosed) {
		fmt.Println("uyarı: sohbet uyandırılamadı:", err)
	}
	return err == nil
}

func (w *waker) take(sessionID string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.busy[sessionID] {
		return false
	}
	w.busy[sessionID] = true
	return true
}

func (w *waker) drop(sessionID string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.busy, sessionID)
}

// sleep süre dolunca true, ctx biterse false döner.
func (m *Manager) sleep(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}
