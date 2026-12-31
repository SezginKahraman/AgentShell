package agents

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

// scanLineMax bundan uzun satır okunmadan geçilir: tek satır belleği doldurmasın.
const scanLineMax = 64 << 20

// ScanLine konuşma dosyasının kullanım ve arama taraması için okunan satırıdır. Model doluysa satır bir API yanıtının kullanımını taşır.
type ScanLine struct {
	At        time.Time
	MessageID string
	Model     string
	Tokens    domain.TokenCounts
	// Text aranacak metindir: araç girdisi ve çıktısı, düşünce, yan zincir ve sistem hatırlatması içermez.
	Text string
}

// injectedTags kullanıcının yazmadığı, araya eklenen bloklardır.
var injectedTags = []string{"system-reminder", "task-notification", "local-command-stdout", "local-command-caveat", "bash-stdout", "bash-stderr", "ide_opened_file", "ide_selection", "browser_instruction"}

var (
	assistantMark  = []byte(`"type":"assistant"`)
	userMark       = []byte(`"type":"user"`)
	toolResultMark = []byte(`"tool_use_id":`)
)

// ParseScanLine satırı okur; ilgisiz satırlar JSON çözülmeden elenir. helper yardımcı ajan dosyasıdır: yalnız kullanımı sayılır.
// Fork'un kopyaladığı satırlar (forkedFrom) tümden atlanır.
func ParseScanLine(raw []byte, helper bool) (ScanLine, bool) {
	var out ScanLine
	assistant := bytes.Contains(raw, assistantMark)
	if !assistant && (helper || !bytes.Contains(raw, userMark) || bytes.Contains(raw, toolResultMark)) {
		return out, false
	}
	var line struct {
		transcriptLineRaw
		ForkedFrom json.RawMessage `json:"forkedFrom"`
	}
	if json.Unmarshal(raw, &line) != nil || len(line.ForkedFrom) > 0 || (line.Type != "assistant" && line.Type != "user") {
		return out, false
	}
	out.At, _ = time.Parse(time.RFC3339Nano, line.Timestamp)
	var message struct {
		ID      string          `json:"id"`
		Model   string          `json:"model"`
		Content json.RawMessage `json:"content"`
		Usage   *struct {
			Input      int64 `json:"input_tokens"`
			CacheWrite int64 `json:"cache_creation_input_tokens"`
			Cache      struct {
				Write5m int64 `json:"ephemeral_5m_input_tokens"`
				Write1h int64 `json:"ephemeral_1h_input_tokens"`
			} `json:"cache_creation"`
			CacheRead int64 `json:"cache_read_input_tokens"`
			Output    int64 `json:"output_tokens"`
		} `json:"usage"`
	}
	if json.Unmarshal(line.Message, &message) != nil || message.Model == "<synthetic>" {
		return out, false
	}
	if u := message.Usage; line.Type == "assistant" && u != nil && message.Model != "" {
		out.MessageID, out.Model = message.ID, domain.CanonicalModel(message.Model)
		// Süre kırılımı olmayan yazma 5 dakikalıktır.
		out.Tokens = domain.TokenCounts{Input: u.Input, Write5m: max(u.Cache.Write5m, u.CacheWrite-u.Cache.Write1h), Write1h: u.Cache.Write1h, CacheRead: u.CacheRead, Output: u.Output}
	}
	if !helper && !line.IsSidechain && !line.IsMeta && !line.IsCompactSummary {
		out.Text = visibleText(message.Content)
	}
	return out, out.Model != "" || out.Text != ""
}

// visibleText mesajın yazıyla söylenen kısmıdır.
func visibleText(content json.RawMessage) string {
	var text string
	if json.Unmarshal(content, &text) != nil {
		var blocks []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if json.Unmarshal(content, &blocks) != nil {
			return ""
		}
		var parts []string
		for _, block := range blocks {
			if block.Type == "text" {
				parts = append(parts, block.Text)
			}
		}
		text = strings.Join(parts, "\n")
	}
	for _, tag := range injectedTags {
		text = cutTag(text, tag)
	}
	return strings.TrimSpace(text)
}

// cutTag metinden <tag ...>...</tag> bloklarını atar; kapanışı olmayan açılış olduğu gibi kalır.
func cutTag(text, tag string) string {
	open, closing := "<"+tag, "</"+tag+">"
	for from := 0; ; {
		start := strings.Index(text[from:], open)
		if start < 0 {
			return text
		}
		start += from
		end := strings.Index(text[start:], closing)
		if end < 0 {
			return text
		}
		text, from = text[:start]+text[start+end+len(closing):], start
	}
}

// LineReader dosyayı satır satır, sabit bellekle okur.
type LineReader struct {
	r   *bufio.Reader
	buf []byte
}

func NewLineReader(r io.Reader) *LineReader {
	return &LineReader{r: bufio.NewReaderSize(r, 64<<10)}
}

// Next sıradaki tam satırı ve dosyada kapladığı baytı döner; sonu gelmemiş satır tüketilmez (ok false). Çok uzun satır boş döner.
// Dönen dilim bir sonraki çağrıya kadar geçerlidir.
func (l *LineReader) Next() (line []byte, size int64, ok bool) {
	if cap(l.buf) > 4<<20 {
		l.buf = nil // dev satırın tamponu elde kalmasın
	}
	l.buf = l.buf[:0]
	for {
		part, err := l.r.ReadSlice('\n')
		size += int64(len(part))
		if size <= scanLineMax {
			l.buf = append(l.buf, part...)
		} else {
			l.buf = l.buf[:0]
		}
		switch err {
		case nil:
			return l.buf, size, true
		case bufio.ErrBufferFull:
		default:
			return nil, 0, false
		}
	}
}

// ReadLineText konuşma dosyasının verilen konumundaki satırın aranan metnidir; okunamazsa boş.
func ReadLineText(path string, offset int64) string {
	f, size, err := openTranscript(path)
	if err != nil || offset >= size {
		return ""
	}
	defer f.Close()
	raw, _, ok := NewLineReader(io.NewSectionReader(f, offset, size-offset)).Next()
	if !ok {
		return ""
	}
	line, _ := ParseScanLine(raw, false)
	return line.Text
}
