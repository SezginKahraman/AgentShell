package main

import (
	"testing"
	"time"
)

// Worktree çalışmasını yeniden başlatmak precheck'i (en çok 60 sn) bekler; istemci daha önce vazgeçmemeli.
func TestAPITimeoutCoversWorktreeRestart(t *testing.T) {
	if got := apiTimeout("/api/runs/run_1/restart"); got <= 60*time.Second {
		t.Fatalf("restart timeout = %s", got)
	}
	if got := apiTimeout("/api/runs/run_1/stop"); got != 30*time.Second {
		t.Fatalf("stop timeout = %s", got)
	}
}
