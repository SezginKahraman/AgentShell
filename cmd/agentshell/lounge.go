package main

import (
	"errors"
	"flag"
	"net/http"
	"strings"
)

// loungeCommand Meydan'ı MCP aracı yüklü olmayan bir sohbetten kullanmak içindir: yazar ya da son mesajları okur.
func loungeCommand(args []string) error {
	usage := errors.New(`usage: agentshell lounge post [-reply-to ID] TEXT | agentshell lounge read`)
	if len(args) == 0 {
		return usage
	}
	switch args[0] {
	case "read":
		return apiPrint(http.MethodGet, "/api/lounge", nil)
	case "post":
		f := flag.NewFlagSet("lounge post", flag.ContinueOnError)
		replyTo := f.Int64("reply-to", 0, "yanıtlanan mesajın id değeri")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if f.NArg() == 0 {
			return usage
		}
		return apiPrint(http.MethodPost, "/api/lounge/messages", map[string]any{"text": strings.Join(f.Args(), " "), "reply_to": *replyTo})
	}
	return usage
}
