package agents

import (
	"bytes"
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
	if title, source := ReadTitle(path); title != "Elle verilen ad" || source != "custom" {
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
	if title, source := ReadTitle(path); title != "Son" || source != "ai" {
		t.Fatalf("title=%q source=%q", title, source)
	}
}

func TestReadTitleNoTitleOrMissingFile(t *testing.T) {
	if title, source := ReadTitle(filepath.Join(t.TempDir(), "yok.jsonl")); title != "" || source != "" {
		t.Fatalf("eksik dosya: %q %q", title, source)
	}
	if title, source := ReadTitle(writeTranscript(t, filler, "not json")); title != "" || source != "" {
		t.Fatalf("başlıksız dosya: %q %q", title, source)
	}
	if title, source := ReadTitle(""); title != "" || source != "" {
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
	title, source := readTitleFrom(reader, int64(buf.Len()))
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
	if title, source := readTitleFrom(bytes.NewReader(buf.Bytes()), int64(buf.Len())); title != "" || source != "" {
		t.Fatalf("title=%q source=%q", title, source)
	}
}

func TestReadTitleSkipsNonRegularFiles(t *testing.T) {
	dir := t.TempDir()
	if title, source := ReadTitle(dir); title != "" || source != "" {
		t.Fatalf("dizin: %q %q", title, source)
	}
	fifo := filepath.Join(dir, "pipe.jsonl")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skip("mkfifo yok")
	}
	done := make(chan struct{})
	go func() { ReadTitle(fifo); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("FIFO okuması takıldı")
	}
}
