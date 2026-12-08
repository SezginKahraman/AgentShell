package runtime

import (
	"errors"
	"fmt"
	"sync"

	"github.com/agentshell/agentshell/internal/events"
	"github.com/agentshell/agentshell/internal/platform"
)

const (
	defaultDiskLowBytes      uint64 = 10 << 30
	defaultDiskCriticalBytes uint64 = 3 << 30
)

// DiskLevel veri dizininin bulunduğu diskin doluluk seviyesidir.
type DiskLevel string

const (
	DiskOK       DiskLevel = "ok"
	DiskLow      DiskLevel = "low"
	DiskCritical DiskLevel = "critical"
)

// DiskStatus son disk okumasıdır.
type DiskStatus struct {
	FreeBytes  uint64    `json:"free_bytes"`
	TotalBytes uint64    `json:"total_bytes"`
	Level      DiskLevel `json:"level"`
}

// ErrDiskCritical disk neredeyse doluyken yeni bir şey başlatılmak istendiğinde döner.
var ErrDiskCritical = errors.New("disk is almost full")

// DiskCriticalError ErrDiskCritical ile eşleşir ve boş alanı mesajda taşır.
type DiskCriticalError struct {
	FreeBytes uint64
}

func (e *DiskCriticalError) Error() string {
	return fmt.Sprintf("disk is almost full (%.1f GB free); free space before starting new runs", float64(e.FreeBytes)/1e9)
}

func (e *DiskCriticalError) Is(target error) bool { return target == ErrDiskCritical }

type diskMonitor struct {
	mu      sync.Mutex
	status  DiskStatus
	checked bool
}

func (m *Manager) diskLevel(free uint64) DiskLevel {
	switch {
	case free < m.cfg.DiskCriticalBytes:
		return DiskCritical
	case free < m.cfg.DiskLowBytes:
		return DiskLow
	default:
		return DiskOK
	}
}

// checkDisk boş alanı okur ve son okumayı saklar. Seviye değişirse panelin yeniden yüklemesi için
// "catalog" olayı yayımlar. Okuma hatasında son değer korunur.
func (m *Manager) checkDisk() DiskStatus {
	read := m.cfg.freeSpace
	if read == nil {
		read = platform.DiskSpace
	}
	free, total, err := read(m.cfg.DataDir)
	m.disk.mu.Lock()
	if err != nil {
		status := m.disk.status
		m.disk.mu.Unlock()
		return status
	}
	next := DiskStatus{FreeBytes: free, TotalBytes: total, Level: m.diskLevel(free)}
	previous := m.disk.status
	changed := m.disk.checked && previous.Level != next.Level
	m.disk.status = next
	m.disk.checked = true
	m.disk.mu.Unlock()
	if changed && m.bus != nil {
		m.bus.Publish(events.Event{Type: "catalog", Data: map[string]any{"action": "disk.level", "entity": next}})
	}
	return next
}

// Disk son disk okumasını döner. Okuma yapılamadıysa seviye ok sayılır.
func (m *Manager) Disk() DiskStatus {
	m.disk.mu.Lock()
	defer m.disk.mu.Unlock()
	status := m.disk.status
	if status.Level == "" {
		status.Level = DiskOK
	}
	return status
}

// guardDisk disk kritikse yeni başlatmayı reddeder. Okuma her çağrıda tazelenir: statfs ucuzdur ve
// kullanıcı yer açtıktan sonra bir sonraki poll'u beklemek zorunda kalmaz.
func (m *Manager) guardDisk() error {
	if status := m.checkDisk(); status.Level == DiskCritical {
		return &DiskCriticalError{FreeBytes: status.FreeBytes}
	}
	return nil
}
