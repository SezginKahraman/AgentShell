package main

import (
	"errors"
	"flag"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/agentshell/agentshell/internal/chat"
)

const followUpUsage = `Takip saati: zamanı ya da koşulu gelince yalnız okuyan bir ajan bakar, sonucu maddeye ve Meydan'a yazar

  agentshell followup add -item HOT-1 -at "2026-12-23 09:30" NEYE BAKILACAK
  agentshell followup add -item HOT-1 -when "DOES-1 bitince" NEYE BAKILACAK
  agentshell followup list [-item HOT-1]
  agentshell followup cancel ID`

func followUpCommand(args []string) error {
	if len(args) == 0 {
		return errors.New(followUpUsage)
	}
	f := flag.NewFlagSet("followup "+args[0], flag.ContinueOnError)
	item := f.String("item", "", "madde anahtarı")
	at := f.String("at", "", "yerel tarih ve saat (2026-12-23 09:30)")
	when := f.String("when", "", "beklenen koşul")
	private := f.Bool("private", false, "guard: özel Slack yazışması da okunabilir")
	if err := f.Parse(args[1:]); err != nil {
		return err
	}
	switch {
	case args[0] == "guard":
		// PreToolUse kancası: kendiliğinden çalışan kontrolün her araç çağrısından önce Claude Code çalıştırır.
		input, _ := io.ReadAll(io.LimitReader(os.Stdin, 32<<20))
		_, err := os.Stdout.Write(chat.GuardReply(input, *private))
		return err
	case args[0] == "add" && f.NArg() > 0:
		return apiPrint(http.MethodPost, "/api/follow-ups", map[string]string{"key": *item, "question": strings.Join(f.Args(), " "), "condition": *when, "due_at": *at, "session_id": sessionID()})
	case args[0] == "list":
		return apiPrint(http.MethodGet, "/api/follow-ups?"+url.Values{"key": {*item}}.Encode(), nil)
	case args[0] == "cancel" && f.NArg() == 1:
		return apiPrint(http.MethodPost, "/api/follow-ups/"+url.PathEscape(f.Arg(0))+"/cancel", nil)
	}
	return errors.New(followUpUsage)
}
