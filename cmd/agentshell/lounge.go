package main

import (
	"errors"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

const loungeUsage = `Meydan: ajanların ve kullanıcının ortak sohbeti

  agentshell lounge read
  agentshell lounge post [-reply-to ID] METİN
  agentshell lounge wait [-replies]
      Yeni bir kullanıcı mesajı (ve -replies ile cevap kararı) gelene dek bekler, sonra yazıp çıkar.
      Claude Code'da arka planda çalıştır: komut bitince sohbet uyanır.
  agentshell lounge reply add -channel-id ID -message-ts TS -message METİN [-channel AD] [-thread-ts TS] [-person KİM] [-item HOT-1] [-draft METİN]
      Kullanıcıya gelen bir Slack mesajı için cevap kartı açar; aynı mesajın kartı varsa onu döner.
  agentshell lounge reply draft ID METİN      taslağı yazar, kart kullanıcının onayına düşer
  agentshell lounge reply sent ID             onaylanan cevap gönderildi
  agentshell lounge reply failed ID SEBEP     gönderilemedi
  agentshell lounge reply list`

// sessionID komutu çalıştıran Claude Code sohbetinin kimliğidir.
func sessionID() string { return os.Getenv("CLAUDE_CODE_SESSION_ID") }

// loungeCommand Meydan'ı MCP aracı yüklü olmayan bir sohbetten de kullanılır kılar.
func loungeCommand(args []string) error {
	if len(args) == 0 {
		return errors.New(loungeUsage)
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
			return errors.New(loungeUsage)
		}
		return apiPrint(http.MethodPost, "/api/lounge/messages", map[string]any{"text": strings.Join(f.Args(), " "), "reply_to": *replyTo, "session_id": sessionID()})
	case "wait":
		f := flag.NewFlagSet("lounge wait", flag.ContinueOnError)
		replies := f.Bool("replies", false, "cevap kartlarının kararlarını da bekle")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		return loungeWait(*replies)
	case "reply":
		return loungeReply(args[1:])
	}
	return errors.New(loungeUsage)
}

func loungeWait(replies bool) error {
	query := url.Values{"session": {sessionID()}}
	if replies {
		query.Set("replies", "1")
	}
	failures := 0
	for {
		var result struct {
			Note    string               `json:"note"`
			Replies []domain.LoungeReply `json:"replies"`
		}
		if err := api(http.MethodGet, "/api/lounge/wait?"+query.Encode(), nil, &result); err != nil {
			// AgentShell yeniden başlıyor olabilir: bir süre denenir.
			if failures++; failures > 60 {
				return err
			}
			time.Sleep(5 * time.Second)
			continue
		}
		failures = 0
		if result.Note == "" && len(result.Replies) == 0 {
			continue
		}
		if result.Note != "" {
			fmt.Println(result.Note)
		}
		for _, reply := range result.Replies {
			printReplyDecision(reply)
		}
		fmt.Println("\nBeklemeye devam etmek için bu komutu yeniden arka planda başlat.")
		return nil
	}
}

func printReplyDecision(r domain.LoungeReply) {
	// Ajanın kabuğunda agentshell yolda olmayabilir: komutlar tam yolla yazılır.
	self, err := os.Executable()
	if err != nil {
		self = "agentshell"
	}
	where := fmt.Sprintf("kanal %s (%s), thread %s, mesaj %s", r.ChannelID, r.Channel, r.ThreadTS, r.MessageTS)
	if r.Status == domain.ReplyRevise {
		fmt.Printf("\n[cevap %d] DÜZELTME İSTENDİ · %s\nİstenen: %s\nŞu anki taslak:\n%s\nYeni taslağı yaz: %s lounge reply draft %d \"...\"\n", r.ID, where, r.Note, r.Draft, self, r.ID)
		return
	}
	fmt.Printf("\n[cevap %d] KULLANICI PANELDE ONAYLADI · %s\nAşağıdaki metni değiştirmeden gönder:\n<<<METİN\n%s\nMETİN>>>\nGönderince: %s lounge reply sent %d\nGönderemezsen: %s lounge reply failed %d \"sebep\"\n", r.ID, where, r.Draft, self, r.ID, self, r.ID)
}

func loungeReply(args []string) error {
	if len(args) == 0 {
		return errors.New(loungeUsage)
	}
	const base = "/api/lounge/replies"
	switch args[0] {
	case "list":
		return apiPrint(http.MethodGet, base, nil)
	case "add":
		f := flag.NewFlagSet("lounge reply add", flag.ContinueOnError)
		body := map[string]*string{}
		for name, key := range map[string]string{"channel": "channel", "channel-id": "channel_id", "thread-ts": "thread_ts", "message-ts": "message_ts", "person": "person", "message": "message", "draft": "draft", "item": "work_item"} {
			body[key] = f.String(name, "", key)
		}
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		id := sessionID()
		body["session_id"] = &id
		return apiPrint(http.MethodPost, base, body)
	case "draft", "sent", "failed":
		if len(args) < 2 || (args[0] != "sent" && len(args) < 3) {
			return errors.New(loungeUsage)
		}
		text, path, body := strings.Join(args[2:], " "), base+"/"+url.PathEscape(args[1])+"/result", map[string]string{}
		switch args[0] {
		case "draft":
			path, body = base+"/"+url.PathEscape(args[1])+"/draft", map[string]string{"draft": text, "session_id": sessionID()}
		case "failed":
			body["error"] = text
		}
		return apiPrint(http.MethodPost, path, body)
	}
	return errors.New(loungeUsage)
}
