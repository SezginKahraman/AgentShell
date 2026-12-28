package pdf

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPrintWritesAPDF(t *testing.T) {
	if _, err := findBrowser(); err != nil {
		t.Skip(err)
	}
	out := filepath.Join(t.TempDir(), "rapor.pdf")
	if err := Print(context.Background(), []byte("<!doctype html><meta charset=utf-8><h1>Rapor</h1>"), out); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(out); err != nil || !bytes.HasPrefix(raw, []byte("%PDF-")) {
		t.Fatalf("PDF değil: %v, %d bayt", err, len(raw))
	}
}

func TestPrintNeedsABrowser(t *testing.T) {
	before := browsers
	browsers = []string{"/yok/tarayici"}
	defer func() { browsers = before }()
	if err := Print(context.Background(), nil, filepath.Join(t.TempDir(), "a.pdf")); !errors.Is(err, ErrNoBrowser) {
		t.Fatal(err)
	}
}
