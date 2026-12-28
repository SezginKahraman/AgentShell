package agents

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// transcriptWindowBytes bir sayfa için dosyanın sondan en çok okunan kısmıdır; dev dosyalar yine tek pencerede okunur.
	transcriptWindowBytes = 512 << 10
	// transcriptInputLimit bir araç çağrısının ham girdisinin (ayrıntı görünümü için) en çok baytıdır.
	transcriptInputLimit = 8 << 10
	// transcriptPreviewLines ve transcriptPreviewBytes bir araç sonucunun önizlemesinin sınırlarıdır.
	transcriptPreviewLines = 20
	transcriptPreviewBytes = 4 << 10
	// imagePlaceholder görsel bloklarının yerine yazılan metindir.
	imagePlaceholder = "[görsel]"
	dividerText      = "Konuşma sıkıştırıldı"
)

// ErrTranscriptCursor imleç çözülemediğinde ya da dosya boyutunu aştığında döner.
var ErrTranscriptCursor = errors.New("invalid transcript cursor")

// ErrTranscriptUnavailable konuşma dosyası yok, düz dosya değil ya da .jsonl değilse döner.
var ErrTranscriptUnavailable = errors.New("transcript is not available")

// Mesaj rolleri: user ve assistant düz metin, tool bir araç çağrısı (ve eşleşen sonucu), divider sıkıştırma çizgisidir.
const (
	RoleUser      = "user"
	RoleAssistant = "assistant"
	RoleTool      = "tool"
	RoleDivider   = "divider"
)

// ToolCall bir assistant satırındaki tool_use bloğudur. InputSummary sınıflandırıcının maskelenmiş tek satırlık özetidir (Bash komutundaki
// gizli değerler görünmez); Input ayrıntı görünümü içindir ve 8 KiB'ı aşarsa kesilmiş metni taşıyan bir JSON dizesi olur (InputTruncated).
type ToolCall struct {
	ID             string          `json:"id"`
	Name           string          `json:"name"`
	InputSummary   string          `json:"input_summary"`
	Input          json.RawMessage `json:"input,omitempty"`
	InputTruncated bool            `json:"input_truncated,omitempty"`
}

// ToolResult bir tool_result bloğunun önizlemesidir: ilk 20 satır ve en çok 4 KiB.
type ToolResult struct {
	ToolUseID string `json:"tool_use_id"`
	Preview   string `json:"preview"`
	Truncated bool   `json:"truncated,omitempty"`
	IsError   bool   `json:"is_error,omitempty"`
}

// TranscriptMessage konuşma dosyasından okunan bir görünür mesajdır. UUID satırın uuid'sidir; bir satırdan birden çok mesaj çıkarsa
// sonrakilerin UUID'si "<uuid>#<sıra>" olur (anahtar olarak benzersizdir). Sidechain alt ajan satırlarıdır: arayüz bunları kendi araç çağrısının altında katlar.
type TranscriptMessage struct {
	UUID       string      `json:"uuid"`
	ParentUUID string      `json:"parent_uuid,omitempty"`
	At         time.Time   `json:"at"`
	Role       string      `json:"role"`
	Text       string      `json:"text,omitempty"`
	Tool       *ToolCall   `json:"tool,omitempty"`
	Result     *ToolResult `json:"result,omitempty"`
	Sidechain  bool        `json:"sidechain,omitempty"`
}

// TranscriptPage bir sayfa mesajdır: en eskiden yeniye sıralıdır. Next daha eski mesajların imlecidir (bir satır başının bayt konumu), yoksa boştur.
type TranscriptPage struct {
	Messages []TranscriptMessage `json:"messages"`
	Next     string              `json:"next_cursor"`
}

// transcriptLineRaw bir JSONL satırından okunan alanlardır; tanımadığımız her şey yok sayılır (biçim sürümler arasında değişebilir).
type transcriptLineRaw struct {
	Type             string          `json:"type"`
	Subtype          string          `json:"subtype"`
	UUID             string          `json:"uuid"`
	ParentUUID       string          `json:"parentUuid"`
	IsSidechain      bool            `json:"isSidechain"`
	IsMeta           bool            `json:"isMeta"`
	IsCompactSummary bool            `json:"isCompactSummary"`
	Timestamp        string          `json:"timestamp"`
	Message          json.RawMessage `json:"message"`
}

type transcriptBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
	IsError   bool            `json:"is_error"`
}

// ReadTranscriptPage konuşma dosyasının (~/.claude/projects/.../<id>.jsonl) bir sayfasını sondan başa doğru okur. before önceki sayfanın Next'idir
// (boşsa dosyanın sonu); en çok 512 KiB okunur, dosya ne kadar büyük olursa olsun. limit en çok kaç mesaj döneceğidir (satır sınırında kesilir).
// Araç çağrısı ve sonucu aynı sayfada kimlikle eşlenir (sonuç tek mesajda); çağrısı daha eski bir sayfada kalan sonuç tek başına gelir. Bilinmeyen
// ve bozuk satırlar, düşünce blokları ve meta satırlar atlanır. Yol hook gövdesinden gelir: yalnız düz .jsonl dosyası açılır.
func ReadTranscriptPage(path, before string, limit int) (TranscriptPage, error) {
	if limit <= 0 {
		limit = 50
	}
	f, size, err := openTranscript(path)
	if err != nil {
		return TranscriptPage{}, err
	}
	defer f.Close()
	return readTranscriptPage(f, size, before, limit)
}

// openTranscript konuşma dosyasını açar. Yol hook gövdesinden gelir: yalnız düz .jsonl dosyası açılır.
func openTranscript(path string) (*os.File, int64, error) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || !strings.HasSuffix(path, ".jsonl") {
		return nil, 0, ErrTranscriptUnavailable
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, ErrTranscriptUnavailable
	}
	if info, err = f.Stat(); err != nil || !info.Mode().IsRegular() {
		f.Close()
		return nil, 0, ErrTranscriptUnavailable
	}
	return f, info.Size(), nil
}

// readTranscriptPage ReadTranscriptPage'in okuyucu üzerindeki gövdesidir (testler okunan bayt sayısını sayabilsin diye ayrıdır).
func readTranscriptPage(r io.ReaderAt, size int64, before string, limit int) (TranscriptPage, error) {
	end := size
	if before != "" {
		parsed, err := strconv.ParseInt(before, 10, 64)
		if err != nil || parsed < 0 || parsed > size {
			return TranscriptPage{}, ErrTranscriptCursor
		}
		end = parsed
	}
	start := end - transcriptWindowBytes
	if start < 0 {
		start = 0
	}
	// Pencerenin bir önceki baytı da okunur: satır başında başlayıp başlamadığı buradan anlaşılır.
	readFrom := start
	if start > 0 {
		readFrom = start - 1
	}
	data := make([]byte, end-readFrom)
	if n, err := r.ReadAt(data, readFrom); err != nil && !(errors.Is(err, io.EOF) && int64(n) == end-readFrom) {
		return TranscriptPage{}, err
	}
	base := readFrom
	if start > 0 {
		if data[0] != '\n' {
			// Pencere bir satırın ortasında başlıyor: o yarım satır sonraki (daha eski) sayfaya kalır.
			i := bytes.IndexByte(data, '\n')
			if i < 0 {
				// Pencerede hiç satır sonu yok: tek bir dev satırın içindeyiz, bu sayfa boş döner ve imleç pencerenin başına ilerler.
				return TranscriptPage{Messages: []TranscriptMessage{}, Next: strconv.FormatInt(start, 10)}, nil
			}
			data, base = data[i+1:], base+int64(i)+1
		} else {
			data, base = data[1:], base+1
		}
	}
	// Son parça "\n" ile bitmiyorsa ve dosyanın sonu değilse yarım satırdır (imleç satır ortasına düşmüş olabilir): atılır.
	if end < size && len(data) > 0 && data[len(data)-1] != '\n' {
		if i := bytes.LastIndexByte(data, '\n'); i >= 0 {
			data = data[:i+1]
		} else {
			data = nil
		}
	}

	type parsedLine struct {
		offset   int64
		messages []TranscriptMessage
	}
	var lines []parsedLine
	offset := base
	for len(data) > 0 {
		i := bytes.IndexByte(data, '\n')
		var raw []byte
		if i < 0 {
			raw, data = data, nil
		} else {
			raw, data = data[:i], data[i+1:]
		}
		lineOffset := offset
		offset += int64(len(raw)) + 1
		if msgs := parseTranscriptLine(raw); len(msgs) > 0 {
			lines = append(lines, parsedLine{offset: lineOffset, messages: msgs})
		}
	}

	// En yeni satırlardan geriye limit kadar mesaj seçilir (en az bir satır).
	keep := len(lines)
	count := 0
	for i := len(lines) - 1; i >= 0; i-- {
		if count > 0 && count+len(lines[i].messages) > limit {
			break
		}
		count += len(lines[i].messages)
		keep = i
	}
	cut := base // bu konumdan öncesi sonraki sayfaya kalır
	if keep > 0 {
		cut = lines[keep].offset
	}
	if cut >= end {
		// Pencerede tam satır yok (dev bir satırın içindeyiz): imleç yine de geriye, pencerenin başına ilerler.
		cut = start
	}
	page := TranscriptPage{Messages: []TranscriptMessage{}}
	byTool := map[string]int{}
	for _, line := range lines[keep:] {
		for _, msg := range line.messages {
			if msg.Tool == nil && msg.Result != nil {
				if at, ok := byTool[msg.Result.ToolUseID]; ok && page.Messages[at].Result == nil {
					page.Messages[at].Result = msg.Result
					continue
				}
			}
			if msg.Tool != nil {
				byTool[msg.Tool.ID] = len(page.Messages)
			}
			page.Messages = append(page.Messages, msg)
		}
	}
	if cut > 0 {
		page.Next = strconv.FormatInt(cut, 10)
	}
	return page, nil
}

// parseTranscriptLine tek bir satırdan görünür mesajları çıkarır; tanınmayan türler, bozuk JSON ve meta satırlar boş döner.
func parseTranscriptLine(raw []byte) []TranscriptMessage {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '{' {
		return nil
	}
	var line transcriptLineRaw
	if json.Unmarshal(raw, &line) != nil {
		return nil
	}
	at, _ := time.Parse(time.RFC3339Nano, line.Timestamp)
	base := TranscriptMessage{UUID: line.UUID, ParentUUID: line.ParentUUID, At: at, Sidechain: line.IsSidechain}
	switch line.Type {
	case "system":
		if line.Subtype != "compact_boundary" {
			return nil
		}
		base.Role, base.Text = RoleDivider, dividerText
		return []TranscriptMessage{base}
	case "user", "assistant":
	default:
		return nil
	}
	if line.IsMeta || line.IsCompactSummary {
		return nil
	}
	var message struct {
		Content json.RawMessage `json:"content"`
	}
	if json.Unmarshal(line.Message, &message) != nil || len(message.Content) == 0 {
		return nil
	}
	role := RoleUser
	if line.Type == "assistant" {
		role = RoleAssistant
	}
	var out []TranscriptMessage
	add := func(msg TranscriptMessage) {
		if len(out) > 0 {
			msg.UUID = fmt.Sprintf("%s#%d", line.UUID, len(out)+1)
		}
		out = append(out, msg)
	}
	var text string
	if json.Unmarshal(message.Content, &text) == nil {
		if strings.TrimSpace(text) == "" {
			return nil
		}
		base.Role, base.Text = role, text
		return []TranscriptMessage{base}
	}
	var blocks []transcriptBlock
	if json.Unmarshal(message.Content, &blocks) != nil {
		return nil
	}
	var texts []string
	flush := func() {
		if len(texts) > 0 {
			msg := base
			msg.Role, msg.Text = role, strings.Join(texts, "\n\n")
			add(msg)
			texts = nil
		}
	}
	for _, block := range blocks {
		switch block.Type {
		case "text":
			if strings.TrimSpace(block.Text) != "" {
				texts = append(texts, block.Text)
			}
		case "image":
			texts = append(texts, imagePlaceholder)
		case "tool_use":
			flush()
			msg := base
			msg.Role = RoleTool
			msg.Tool = buildToolCall(block)
			add(msg)
		case "tool_result":
			flush()
			msg := base
			msg.Role = RoleTool
			msg.Result = buildToolResult(block)
			add(msg)
		}
		// thinking ve tanınmayan bloklar gösterilmez.
	}
	flush()
	return out
}

// NewToolCall bir tool_use'dan konuşma sayfasının gösterdiği biçimi (maskelenmiş özet, 8 KiB'a kesilmiş ham girdi) kurar; canlı sohbet olayları da aynısını kullanır.
func NewToolCall(id, name string, input json.RawMessage) *ToolCall {
	return buildToolCall(transcriptBlock{ID: id, Name: name, Input: input})
}

// NewToolResult bir tool_result içeriğinden (dize ya da blok dizisi) önizlemeyi kurar.
func NewToolResult(toolUseID string, content json.RawMessage, isError bool) *ToolResult {
	return buildToolResult(transcriptBlock{ToolUseID: toolUseID, Content: content, IsError: isError})
}

func buildToolCall(block transcriptBlock) *ToolCall {
	call := &ToolCall{ID: block.ID, Name: block.Name}
	summary := Classify(HookInput{HookEventName: "PostToolUse", ToolName: block.Name, ToolInput: block.Input}).Summary
	if summary == "" {
		summary = block.Name
	}
	call.InputSummary = summary
	input := bytes.TrimSpace(block.Input)
	switch {
	case len(input) == 0:
	case len(input) <= transcriptInputLimit:
		call.Input = json.RawMessage(input)
	default:
		cut, _ := json.Marshal(cutUTF8(string(input), transcriptInputLimit) + "…")
		call.Input, call.InputTruncated = cut, true
	}
	return call
}

func buildToolResult(block transcriptBlock) *ToolResult {
	preview, truncated := resultPreview(resultText(block.Content))
	return &ToolResult{ToolUseID: block.ToolUseID, Preview: preview, Truncated: truncated, IsError: block.IsError}
}

// resultText tool_result içeriğini düz metne çevirir: dize ya da metin/görsel blokları dizisi.
func resultText(content json.RawMessage) string {
	var text string
	if json.Unmarshal(content, &text) == nil {
		return text
	}
	var blocks []transcriptBlock
	if json.Unmarshal(content, &blocks) != nil {
		return ""
	}
	var parts []string
	for _, block := range blocks {
		switch block.Type {
		case "text":
			parts = append(parts, block.Text)
		case "image":
			parts = append(parts, imagePlaceholder)
		}
	}
	return strings.Join(parts, "\n")
}

// resultPreview metnin ilk 20 satırını ve en çok 4 KiB'ını döner; kesildiyse "…" ve true.
func resultPreview(text string) (string, bool) {
	truncated := false
	lines := strings.Split(text, "\n")
	if len(lines) > transcriptPreviewLines {
		lines, truncated = lines[:transcriptPreviewLines], true
	}
	out := strings.Join(lines, "\n")
	if len(out) > transcriptPreviewBytes {
		out, truncated = cutUTF8(out, transcriptPreviewBytes), true
	}
	if truncated {
		out += "…"
	}
	return out, truncated
}

// cutUTF8 metni en çok limit bayta, karakter ortasında kesmeden indirir.
func cutUTF8(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut]
}
