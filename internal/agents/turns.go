package agents

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"regexp"
	"strings"
	"time"
)

// Bir turu başlatan: kullanıcının mesajı, başka bir sohbetin mesajı ya da ajanın kendi hatırlatması. Boşsa ajan arka planda bıraktığı işin sonucuyla sürmüştür.
const (
	TurnUser  = "user"
	TurnAgent = "agent"
	TurnAlarm = "alarm"
)

const (
	// turnLead isteğin, ilk işten ne kadar önce aranacağıdır; turnTail kapanış yazısının, son işten ne kadar sonra aranacağı.
	turnLead = 30 * time.Minute
	turnTail = 20 * time.Minute
	// turnDrift bundan eski satır yeniden yazılmıştır: Claude Code konuşmayı sıkıştırınca eski mesajları dosyanın sonuna bir daha ekler.
	turnDrift = time.Minute
	// seekStop aranan yer bu kadar daralınca bölme biter; seekSample her bölmede bakılan satır sayısıdır: tek bir eski satır yönü şaşırtmasın.
	seekStop   = 256 << 10
	seekSample = 8
)

// Turn bir sohbetin, bir istekten sıradaki isteğe kadarki bölümüdür: ne istendi (Ask) ve ajan en son ne yazdı (Said).
type Turn struct {
	At time.Time
	// From isteği başlatandır (TurnUser...), Name yazan sohbetin adı.
	From string
	Name string
	Ask  string
	Said string
}

// ReadTurns konuşma dosyasında from ile to arasında süren turları sırayla döner. Dosyalar yüzlerce MB olabildiği için aralığın başı ikiye bölerek bulunur.
// Metinler maskelenmemiş ve kesilmemiştir. Dosya yoksa ErrTranscriptUnavailable döner.
func ReadTurns(path string, from, to time.Time) ([]Turn, error) {
	f, size, err := openTranscript(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	start := seekTime(f, size, from.Add(-turnLead))
	reader, out, last := bufio.NewReaderSize(io.NewSectionReader(f, start, size-start), 1<<20), []Turn{}, from.Add(-turnLead)
	for {
		raw, readErr := reader.ReadBytes('\n')
		if readErr != nil && readErr != io.EOF {
			return nil, readErr
		}
		line, ok := parseTurnLine(raw)
		if ok && !line.at.Before(last.Add(-turnDrift)) {
			last = line.at
			turn, starts := line.start()
			said := ""
			if !starts && line.Type == "assistant" {
				said = strings.TrimSpace(resultText(line.Message.Content))
			}
			if starts && line.at.After(to) || line.at.After(to.Add(turnTail)) {
				break
			}
			if starts {
				out = append(out, turn)
			}
			if said != "" {
				if len(out) == 0 { // istek aranan yerden daha eski
					out = append(out, Turn{At: line.at})
				}
				out[len(out)-1].Said = said
			}
		}
		if readErr == io.EOF {
			break
		}
	}
	kept := out[:0]
	for i, turn := range out {
		over := i+1 < len(out) && !out[i+1].At.After(from)
		// Cevapsız kalan mesaj yine söylenir; cevapsız komut (/compact) ve hatırlatma söylenmez.
		asked := turn.From == TurnAgent || turn.From == TurnUser && !strings.HasPrefix(turn.Ask, "/")
		if !over && (turn.Said != "" || asked) {
			kept = append(kept, turn)
		}
	}
	return kept, nil
}

type turnOrigin struct {
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	Body     string `json:"body"`
	Handback bool   `json:"handback"`
}

type turnLine struct {
	Type             string `json:"type"`
	Timestamp        string `json:"timestamp"`
	IsSidechain      bool   `json:"isSidechain"`
	IsMeta           bool   `json:"isMeta"`
	IsCompactSummary bool   `json:"isCompactSummary"`
	// WakeupSource doluysa satır ajanın kendine kurduğu hatırlatmadır.
	WakeupSource string      `json:"wakeupSource"`
	Origin       *turnOrigin `json:"origin"`
	Message      struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
	// Attachment ajan çalışırken gelen mesajı taşır (queued_command).
	Attachment struct {
		Type   string          `json:"type"`
		Prompt json.RawMessage `json:"prompt"`
		IsMeta bool            `json:"isMeta"`
		Origin *turnOrigin     `json:"origin"`
	} `json:"attachment"`
	at time.Time
}

// parseTurnLine yalnız istek ya da ajan yazısı taşıyabilecek satırları çözer; dosyanın çoğu olan araç sonuçları okunmadan geçilir.
func parseTurnLine(raw []byte) (turnLine, bool) {
	var line turnLine
	has := func(mark string) bool { return bytes.Contains(raw, []byte(mark)) }
	switch {
	case has(`"type":"user"`) && !has(`"tool_use_id":`), has(`"type":"assistant"`) && has(`"type":"text"`), has(`"type":"queued_command"`):
	default:
		return line, false
	}
	if json.Unmarshal(raw, &line) != nil || line.IsSidechain || line.IsCompactSummary {
		return line, false
	}
	at, err := time.Parse(time.RFC3339Nano, line.Timestamp)
	line.at = at
	return line, err == nil
}

// start satır yeni bir tur başlatıyorsa onu döner. Komut çıktısı, yarıda kesme notu ve mesaja eşlik eden satırlar tur başlatmaz.
func (l turnLine) start() (Turn, bool) {
	origin, content, meta := l.Origin, l.Message.Content, l.IsMeta
	switch {
	case l.Type == "attachment" && l.Attachment.Type == "queued_command":
		origin, content, meta = l.Attachment.Origin, l.Attachment.Prompt, l.Attachment.IsMeta
	case l.Type != "user":
		return Turn{}, false
	}
	turn := Turn{At: l.at}
	if origin != nil && origin.Kind != "human" {
		if origin.Kind == "peer" && !origin.Handback {
			body, _, _ := strings.Cut(origin.Body, "<artifact-content-authored-by-others/>")
			turn.From, turn.Name, turn.Ask = TurnAgent, origin.Name, strings.TrimSpace(body)
		}
		return turn, true
	}
	text := strings.TrimSpace(resultText(content))
	switch {
	case l.WakeupSource != "":
		turn.From = TurnAlarm
	case meta, text == "", strings.HasPrefix(text, "[Request interrupted"), strings.HasPrefix(text, "<local-command"), strings.HasPrefix(text, "<command-name>"):
		return Turn{}, false
	default:
		turn.From, text = TurnUser, typedText(text)
	}
	turn.Ask = text
	return turn, true
}

var addedBlock = regexp.MustCompile(`(?s)<system-reminder>.*?</system-reminder>|<ide_[a-z_]+>.*?</ide_[a-z_]+>|<browser_instruction>.*?</browser_instruction>`)

// typedText kullanıcının yazdığıdır: uygulamanın mesaja eklediği açık dosya, seçim ve not blokları atılır, komut yazıldığı gibi kalır.
func typedText(text string) string {
	if _, command, ok := strings.Cut(text, "<command-name>"); ok {
		command, rest, _ := strings.Cut(command, "</command-name>")
		_, args, _ := strings.Cut(rest, "<command-args>")
		args, _, _ = strings.Cut(args, "</command-args>")
		return strings.TrimSpace(command + " " + args)
	}
	return strings.TrimSpace(addedBlock.ReplaceAllString(text, ""))
}

// seekTime at'ten eski olduğu bilinen bir konum döner; oradan okumaya başlayan at'ten sonraki hiçbir satırı kaçırmaz.
func seekTime(r io.ReaderAt, size int64, at time.Time) int64 {
	low, high := int64(0), size
	for high-low > seekStop {
		middle := low + (high-low)/2
		if sampleTime(r, middle, high).Before(at) {
			low = middle
		} else {
			high = middle
		}
	}
	return low
}

// sampleTime from'dan sonraki ilk birkaç satırın en yeni zamanıdır. Zamanlı satır yoksa çok ileri bir zaman döner: arama sola kayar, fazla okur ama atlamaz.
func sampleTime(r io.ReaderAt, from, to int64) time.Time {
	reader, newest, seen := bufio.NewReader(io.NewSectionReader(r, from, to-from)), time.Time{}, 0
	for first := true; seen < seekSample; first = false {
		raw, err := reader.ReadBytes('\n')
		if err != nil {
			break
		}
		var line struct{ Timestamp time.Time }
		if first || json.Unmarshal(raw, &line) != nil || line.Timestamp.IsZero() { // ilk satır ortasından başlar
			continue
		}
		seen++
		if line.Timestamp.After(newest) {
			newest = line.Timestamp
		}
	}
	if seen == 0 {
		return time.Unix(1<<40, 0)
	}
	return newest
}
