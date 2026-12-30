package platform

import (
	"context"
	"os"
	"runtime"
	"syscall"
	"testing"
)

func TestListenersReportsAScanThatWasCutShort(t *testing.T) {
	if runtime.GOOS == "linux" {
		t.Skip("linux /proc'tan okur, taraması yarıda kesilmez")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if list, err := Listeners(ctx, map[int]bool{os.Getpid(): true}); err == nil {
		t.Fatalf("yarım tarama boş liste gibi döndü: %v", list)
	}
}

func TestProcessGroupsReadsAllGroupsAtOnce(t *testing.T) {
	own := os.Getpid()
	all, err := Processes(context.Background(), processGroup(t))
	if err != nil {
		t.Fatal(err)
	}
	groups, err := ProcessGroups(context.Background(), map[int]bool{processGroup(t): true, 1: true})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, p := range groups[processGroup(t)] {
		found = found || p.PID == own
	}
	if !found || len(all) == 0 || len(groups[1]) == 0 || len(groups) != 2 {
		t.Fatalf("gruplar = %d, kendi süreci bulundu mu %v", len(groups), found)
	}
}

func processGroup(t *testing.T) int {
	t.Helper()
	pgid, err := syscall.Getpgid(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	return pgid
}
