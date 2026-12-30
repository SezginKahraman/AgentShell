package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/agentshell/agentshell/internal/chat"
)

// askCommand nöbetçi betiklerinin ajanıdır: istemi stdin'den alır, yalnız okuyarak bakar ve şemaya uyan sonucu yazar. Konuşması saklanmaz.
func askCommand(args []string) error {
	f := flag.NewFlagSet("ask", flag.ContinueOnError)
	schema := f.String("schema", "", "sonucun JSON şeması (dosya)")
	model := f.String("model", "haiku", "model")
	effort := f.String("effort", "low", "düşünme düzeyi")
	cwd := f.String("cwd", "", "çalışacağı klasör; oradaki CLAUDE.md okunur")
	title := f.String("title", "Nöbetçi", "sürecin adı")
	timeout := f.Duration("timeout", 5*time.Minute, "en uzun süre")
	private := f.Bool("private", false, "kullanıcının özel Slack yazışmaları da okunabilir")
	light := f.Bool("light", false, "eklentiler ve yerel MCP sunucuları yüklenmez; yalnız claude.ai bağlayıcıları (Slack) kalır")
	if err := f.Parse(args); err != nil {
		return err
	}
	if *schema == "" || f.NArg() > 0 {
		return errors.New("kullanım: agentshell ask -schema DOSYA [-model haiku] [-effort low] [-cwd KLASÖR] [-timeout 5m] [-private] [-light] < istem")
	}
	shape, err := os.ReadFile(*schema)
	if err != nil {
		return err
	}
	prompt, err := io.ReadAll(io.LimitReader(os.Stdin, 4<<20))
	if err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	home, _ := os.UserHomeDir()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	checker := &chat.Checker{Self: self, CLI: func(context.Context) (string, string, error) { return chat.ResolveCLI("", home, nil) }}
	out, err := checker.Check(ctx, chat.CheckSpec{SessionID: chat.NewSessionID(), Cwd: *cwd, Title: *title, Prompt: string(prompt), Schema: string(shape),
		Model: *model, Effort: *effort, Timeout: *timeout, Private: *private, Light: *light, Ephemeral: true})
	if err != nil {
		return err
	}
	fmt.Println(string(out))
	return nil
}
