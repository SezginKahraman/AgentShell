package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/agentshell/agentshell/internal/chat"
	"github.com/agentshell/agentshell/internal/domain"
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
	flow := f.String("flow", "", "kullanımın yazılacağı akış (boşsa -title)")
	step := f.String("step", "", "akışın adımı")
	if err := f.Parse(args); err != nil {
		return err
	}
	if *schema == "" || f.NArg() > 0 {
		return errors.New("kullanım: agentshell ask -schema DOSYA [-model haiku] [-effort low] [-cwd KLASÖR] [-timeout 5m] [-private] [-light] [-flow AD -step KİMLİK] < istem")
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
	var used *chat.RunUsage
	out, err := checker.Check(ctx, chat.CheckSpec{SessionID: chat.NewSessionID(), Cwd: *cwd, Title: *title, Prompt: string(prompt), Schema: string(shape),
		Model: *model, Effort: *effort, Timeout: *timeout, Private: *private, Light: *light, Ephemeral: true,
		Report: func(u chat.RunUsage) { used = &u }})
	if err == nil {
		fmt.Println(string(out))
	}
	// Sonuç vermeyen çağrı da harcar. Bildirilemezse ask yine başarılıdır.
	if used != nil && (len(used.Models) > 0 || used.Limits != nil) {
		_ = api(http.MethodPost, "/api/usage", domain.UsageReport{Flow: cmp.Or(*flow, *title), Step: *step, Account: chat.ConfigDir(), Models: used.Models, Limits: used.Limits}, nil)
	}
	return err
}
