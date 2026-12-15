package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/agentshell/agentshell/internal/pkgcli"
)

// pkgCommand `agentshell pkg <komut>`: paket yazım kiti için çalışan daemon'a ince bir istemci (ajan olarak konuşur; onay veremez). Çıkış kodunu döner.
func pkgCommand(args []string) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return pkgcli.Run(ctx, args, pkgcli.Options{BaseURL: baseURL})
}
