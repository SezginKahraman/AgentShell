package domain

import (
	"strings"
	"testing"
)

func TestPageDiagrams(t *testing.T) {
	for name, c := range map[string]struct {
		content string
		count   int
		preview string
	}{
		"şema yok":          {"# Başlık\n```go\nmermaid\n```", 0, ""},
		"ilk şema önizleme": {"a\n```mermaid\nflowchart LR\r\n  A --> B\n```\nb\n  ``` Mermaid\npie\n  ```", 2, "flowchart LR\n  A --> B"},
		"kod içindeki söz":  {"```\n```\n```mermaid\nA\n```", 1, "A"},
		"kapanmamış çit":    {"```mermaid\nA", 1, ""},
		"çok uzun şema":     {"```mermaid\n" + strings.Repeat("a", pagePreviewMax+1) + "\n```", 1, ""},
	} {
		if count, preview := PageDiagrams(c.content); count != c.count || preview != c.preview {
			t.Errorf("%s: %d %q", name, count, preview)
		}
	}
}

func TestLoungePageInputClean(t *testing.T) {
	good := LoungePageInput{Title: "  İki\n satır ", Content: " x "}
	if err := good.Clean(); err != nil || good.Title != "İki satır" || good.Content != "x" {
		t.Fatalf("%+v %v", good, err)
	}
	if err := (&LoungePageInput{ID: 1, Version: 2, Content: "x"}).Clean(); err != nil {
		t.Fatalf("güncellemede başlık zorunlu değil: %v", err)
	}
	for _, bad := range []LoungePageInput{
		{Content: "x"}, {Title: "a"}, {Title: strings.Repeat("ş", 81), Content: "x"}, {Title: "a", Content: strings.Repeat("ş", 30_001)},
		{ID: 1, Content: "x"}, {Version: 1, Title: "a", Content: "x"}, {ID: -1, Version: 1, Content: "x"},
	} {
		if bad.Clean() == nil {
			t.Errorf("kabul edilmemeliydi: id %d sürüm %d başlık %d", bad.ID, bad.Version, len(bad.Title))
		}
	}
}
