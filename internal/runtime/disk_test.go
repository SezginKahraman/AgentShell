package runtime

import (
	"context"
	"errors"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/events"
	"github.com/agentshell/agentshell/internal/platform"
	"github.com/agentshell/agentshell/internal/store"
)

const gib = 1 << 30

// quietManager poll döngüsünü fiilen kapatır (1 saatlik aralık); testler observe/checkDisk'i kendisi çağırır.
// Boş alan okuması free değişkeninden gelir, gerçek disk kullanılmaz.
func quietManager(t *testing.T, free *atomic.Uint64, persistEvery time.Duration) (*Manager, *store.Store, *events.Bus) {
	t.Helper()
	dir := t.TempDir()
	s, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	bus := events.New()
	m := NewManager(s, bus, Config{
		DataDir:      dir,
		StopGrace:    time.Second,
		PollInterval: time.Hour,
		persistEvery: persistEvery,
		freeSpace: func(string) (uint64, uint64, error) {
			return free.Load(), 100 * gib, nil
		},
	})
	t.Cleanup(func() { m.Close(); s.Close() })
	return m, s, bus
}

func TestDiskLevelsFollowThresholds(t *testing.T) {
	var free atomic.Uint64
	free.Store(20 * gib)
	m, _, _ := quietManager(t, &free, 0)
	cases := []struct {
		free  uint64
		level DiskLevel
	}{
		{20 * gib, DiskOK},
		{10 * gib, DiskOK},
		{10*gib - 1, DiskLow},
		{3 * gib, DiskLow},
		{3*gib - 1, DiskCritical},
		{0, DiskCritical},
	}
	for _, c := range cases {
		free.Store(c.free)
		if got := m.checkDisk(); got.Level != c.level || got.FreeBytes != c.free || got.TotalBytes != 100*gib {
			t.Fatalf("free=%d: got %+v, want level %s", c.free, got, c.level)
		}
	}
}

func TestDiskLevelChangePublishesCatalogEventOnce(t *testing.T) {
	var free atomic.Uint64
	free.Store(20 * gib)
	m, _, bus := quietManager(t, &free, 0)
	updates, cancel := bus.Subscribe()
	defer cancel()

	m.checkDisk()
	m.checkDisk()
	select {
	case e := <-updates:
		t.Fatalf("unchanged level published %+v", e)
	default:
	}

	free.Store(5 * gib)
	m.checkDisk()
	m.checkDisk()
	select {
	case e := <-updates:
		if e.Type != "catalog" {
			t.Fatalf("event type %q", e.Type)
		}
	case <-time.After(time.Second):
		t.Fatal("level change did not publish a catalog event")
	}
	select {
	case e := <-updates:
		t.Fatalf("repeated reading published again: %+v", e)
	default:
	}
}

func TestStartIsRefusedWhileDiskIsCritical(t *testing.T) {
	var free atomic.Uint64
	free.Store(1 * gib)
	m, s, _ := quietManager(t, &free, 0)

	_, err := m.Start(context.Background(), domain.StartSpec{Command: "true", Cwd: t.TempDir(), Kind: "task"})
	if !errors.Is(err, ErrDiskCritical) {
		t.Fatalf("err=%v, want ErrDiskCritical", err)
	}
	want := "disk is almost full (1.1 GB free); free space before starting new runs"
	if err.Error() != want {
		t.Fatalf("message %q, want %q", err.Error(), want)
	}
	if runs, _ := s.Runs(context.Background(), 10); len(runs) != 0 {
		t.Fatalf("a refused start created %d runs", len(runs))
	}

	// Yer açılınca bir sonraki poll'u beklemeden başlatılabilir; low seviyesi engellemez.
	free.Store(5 * gib)
	run, err := m.Start(context.Background(), domain.StartSpec{Command: "true", Cwd: t.TempDir(), Kind: "task"})
	if err != nil {
		t.Fatalf("low disk must not block start: %v", err)
	}
	waitInactive(t, s, run.ID)
}

func TestStopStillWorksWhileDiskIsCritical(t *testing.T) {
	var free atomic.Uint64
	free.Store(20 * gib)
	m, s, _ := quietManager(t, &free, 0)
	run, err := m.Start(context.Background(), domain.StartSpec{Command: "sleep 30", Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	free.Store(gib)
	m.checkDisk()
	if _, err := m.Stop(context.Background(), run.ID); err != nil {
		t.Fatalf("stop was blocked: %v", err)
	}
	waitInactive(t, s, run.ID)
}

// startObserved Run'ı başlatır ve ProcessGroupID ve çocuk process'ler görünür olana dek bekler.
func startObserved(t *testing.T, m *Manager, s *store.Store, command string, minProcs int) *domain.Run {
	t.Helper()
	run, err := m.Start(context.Background(), domain.StartSpec{Command: command, Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "process group to be visible", func() bool {
		current, err := s.Run(context.Background(), run.ID)
		if err != nil || current.ProcessGroupID <= 0 {
			return false
		}
		procs, _ := platform.Processes(context.Background(), current.ProcessGroupID)
		return len(procs) >= minProcs
	})
	return run
}

func TestUnchangedObservationIsPersistedOnce(t *testing.T) {
	var free atomic.Uint64
	free.Store(20 * gib)
	m, s, _ := quietManager(t, &free, 0)
	startObserved(t, m, s, "sleep 30 & sleep 30 & wait", 3)

	m.observe()
	m.observe()
	m.observe()
	if got := m.observationWrites.Load(); got != 1 {
		t.Fatalf("unchanged process set wrote %d times, want 1", got)
	}
}

func TestObservationIsPersistedAgainWhenProcessSetChanges(t *testing.T) {
	var free atomic.Uint64
	free.Store(20 * gib)
	m, s, _ := quietManager(t, &free, 0)
	run := startObserved(t, m, s, "sleep 30 & sleep 30 & wait", 3)

	m.observe()
	current, _ := s.Run(context.Background(), run.ID)
	procs, _ := platform.Processes(context.Background(), current.ProcessGroupID)
	var victim int
	for _, p := range procs {
		if p.PID != current.RootPID {
			victim = p.PID
			break
		}
	}
	if victim == 0 {
		t.Fatal("no child process to kill")
	}
	if err := syscall.Kill(victim, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "child to disappear", func() bool {
		after, _ := platform.Processes(context.Background(), current.ProcessGroupID)
		return len(after) < len(procs)
	})
	m.observe()
	if got := m.observationWrites.Load(); got != 2 {
		t.Fatalf("changed process set wrote %d times, want 2", got)
	}
}

func TestObservationIsRefreshedAfterPersistInterval(t *testing.T) {
	var free atomic.Uint64
	free.Store(20 * gib)
	m, s, _ := quietManager(t, &free, 40*time.Millisecond)
	startObserved(t, m, s, "sleep 30", 1)

	m.observe()
	time.Sleep(80 * time.Millisecond)
	m.observe()
	if got := m.observationWrites.Load(); got != 2 {
		t.Fatalf("CPU/memory refresh wrote %d times, want 2", got)
	}
}

func TestUnchangedObservationIsNotPublished(t *testing.T) {
	var free atomic.Uint64
	free.Store(20 * gib)
	m, s, bus := quietManager(t, &free, time.Hour)
	run, err := m.Start(context.Background(), domain.StartSpec{Command: "sleep 30", Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond) // kabuk süreçleri yerleşsin
	m.observe()
	updates, cancel := bus.SubscribeTypes("run")
	defer cancel()
	m.observe()
	m.observe()
	select {
	case e := <-updates:
		t.Fatalf("değişmeyen gözlem yayımlandı: %+v", e)
	case <-time.After(200 * time.Millisecond):
	}
	m.observedMu.Lock()
	last := m.observed[run.ID]
	last.pids = "başka"
	m.observed[run.ID] = last
	m.observedMu.Unlock()
	m.observe()
	select {
	case <-updates:
	case <-time.After(5 * time.Second):
		t.Fatal("değişen gözlem yayımlanmalı")
	}
	if _, err := m.Stop(context.Background(), run.ID); err != nil {
		t.Fatal(err)
	}
	waitInactive(t, s, run.ID)
}
