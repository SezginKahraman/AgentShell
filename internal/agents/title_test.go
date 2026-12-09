package agents

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func writeTranscript(t *testing.T, lines ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "session.jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

const filler = `{"type":"assistant","message":{"role":"assistant","content":"merhaba"}}`

func TestReadTitlePrefersCustom(t *testing.T) {
	path := writeTranscript(t,
		`{"type":"ai-title","aiTitle":"Yapay zeka başlığı","sessionId":"s"}`,
		filler,
		`{"type":"custom-title","customTitle":"Elle verilen ad","sessionId":"s"}`,
		`{"type":"ai-title","aiTitle":"Sonraki yapay zeka başlığı","sessionId":"s"}`,
	)
	if title, source := titleOnly(path); title != "Elle verilen ad" || source != "custom" {
		t.Fatalf("title=%q source=%q", title, source)
	}
}

func TestReadTitleLastAITitleWins(t *testing.T) {
	path := writeTranscript(t,
		`{"type":"ai-title","aiTitle":"İlk","sessionId":"s"}`,
		filler,
		`{"type":"ai-title","aiTitle":"Son","sessionId":"s"}`,
		`{bozuk json "ai-title"`,
		filler,
	)
	if title, source := titleOnly(path); title != "Son" || source != "ai" {
		t.Fatalf("title=%q source=%q", title, source)
	}
}

func TestReadTitleNoTitleOrMissingFile(t *testing.T) {
	if title, source := titleOnly(filepath.Join(t.TempDir(), "yok.jsonl")); title != "" || source != "" {
		t.Fatalf("eksik dosya: %q %q", title, source)
	}
	if title, source := titleOnly(writeTranscript(t, filler, "not json")); title != "" || source != "" {
		t.Fatalf("başlıksız dosya: %q %q", title, source)
	}
	if title, source := titleOnly(""); title != "" || source != "" {
		t.Fatalf("boş yol: %q %q", title, source)
	}
}

// countingReader okunan bayt sayısını tutar.
type countingReader struct {
	*bytes.Reader
	read int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.Reader.Read(p)
	c.read += int64(n)
	return n, err
}

func TestReadTitleLargeFile(t *testing.T) {
	var buf bytes.Buffer
	for buf.Len() < 10<<20 {
		buf.WriteString(filler + "\n")
	}
	buf.WriteString(`{"type":"ai-title","aiTitle":"Sondaki başlık","sessionId":"s"}` + "\n")
	reader := &countingReader{Reader: bytes.NewReader(buf.Bytes())}
	title, source := titleFrom(reader, int64(buf.Len()))
	if title != "Sondaki başlık" || source != "ai" {
		t.Fatalf("title=%q source=%q", title, source)
	}
	if reader.read > titleTailBytes {
		t.Fatalf("%d bayt okundu, sınır %d", reader.read, titleTailBytes)
	}
}

func TestReadTitleIgnoresTitleOutsideTail(t *testing.T) {
	// Başlık son 256 KiB'ın dışında kaldıysa bulunmaz; pencerenin başındaki yarım satır da sorun çıkarmaz.
	var buf bytes.Buffer
	buf.WriteString(`{"type":"ai-title","aiTitle":"Çok eski","sessionId":"s"}` + "\n")
	for buf.Len() < titleTailBytes+1000 {
		buf.WriteString(filler + "\n")
	}
	if title, source := titleFrom(bytes.NewReader(buf.Bytes()), int64(buf.Len())); title != "" || source != "" {
		t.Fatalf("title=%q source=%q", title, source)
	}
}

func TestReadTitleSkipsNonRegularFiles(t *testing.T) {
	dir := t.TempDir()
	if title, source := titleOnly(dir); title != "" || source != "" {
		t.Fatalf("dizin: %q %q", title, source)
	}
	fifo := filepath.Join(dir, "pipe.jsonl")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skip("mkfifo yok")
	}
	done := make(chan struct{})
	go func() { titleOnly(fifo); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("FIFO okuması takıldı")
	}
}

// titleOnly ve titleFrom eski başlık-yalnız çağrıların biçimini koruyan test yardımcılarıdır.
func titleOnly(path string) (string, string) {
	title, source, _ := ReadTranscriptFacts(path)
	return title, source
}

func titleFrom(r io.ReadSeeker, size int64) (string, string) {
	title, source, _ := readFactsFrom(r, size)
	return title, source
}

func TestReadTranscriptFactsModel(t *testing.T) {
	assistant := func(model string) string {
		return `{"type":"assistant","message":{"id":"m","role":"assistant","model":"` + model + `","content":[{"type":"text","text":"merhaba"}]}}`
	}
	path := writeTranscript(t,
		assistant("claude-opus-4-5"),
		`{"type":"user","message":{"role":"user","content":"selam"}}`,
		`{"type":"ai-title","aiTitle":"Başlık","sessionId":"s"}`,
		assistant("claude-sonnet-5-5"),
		`{"type":"assistant","message":{"role":"assistant","content":"modelsiz satır"}}`,
		`{"type":"user","message":{"role":"user","content":"\"model\":\"claude-yanlis\" assistant"}}`,
	)
	title, source, model := ReadTranscriptFacts(path)
	if title != "Başlık" || source != "ai" || model != "claude-sonnet-5-5" {
		t.Fatalf("title=%q source=%q model=%q", title, source, model)
	}
	// Başlık yok, model var: yalnız model döner.
	if title, source, model = ReadTranscriptFacts(writeTranscript(t, assistant("claude-haiku-4-5"))); title != "" || source != "" || model != "claude-haiku-4-5" {
		t.Fatalf("yalnız model: %q %q %q", title, source, model)
	}
	// Model son 256 KiB'ın dışında kaldıysa okunmaz; düz olmayan dosya boş döner.
	var buf bytes.Buffer
	buf.WriteString(assistant("claude-eski") + "\n")
	for buf.Len() < titleTailBytes+1000 {
		buf.WriteString(filler + "\n")
	}
	if _, _, model = readFactsFrom(bytes.NewReader(buf.Bytes()), int64(buf.Len())); model != "" {
		t.Fatalf("kuyruk dışındaki model okundu: %q", model)
	}
	if title, source, model = ReadTranscriptFacts(t.TempDir()); title != "" || source != "" || model != "" {
		t.Fatalf("dizin: %q %q %q", title, source, model)
	}
}
