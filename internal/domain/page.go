package domain

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	LoungePageMaxTitle   = 80
	LoungePageMaxContent = 30_000
	// LoungePageKeep bir sayfanın saklanan en çok sürüm sayısıdır.
	LoungePageKeep = 20
	// pagePreviewMax kartta küçük resmi çizilecek şemanın en uzun kaynağıdır; daha uzunu küçük resimde okunmaz.
	pagePreviewMax = 4000
)

// LoungePageInput bir Meydan mesajına eklenen sayfadır: ID boşsa yeni sayfa açılır, doluysa o sayfanın Version sürümü üzerine yazılır.
type LoungePageInput struct {
	ID      int64  `json:"id,omitempty" jsonschema:"Güncellenecek sayfanın id değeri; yeni sayfada verme"`
	Version int    `json:"version,omitempty" jsonschema:"Güncellemede zorunlu: sayfanın son okuduğun sürümü"`
	Title   string `json:"title,omitempty" jsonschema:"Başlık, en çok 80 karakter; güncellemede verilmezse aynı kalır"`
	Content string `json:"content" jsonschema:"Sayfanın tamamı: Markdown, en çok 30000 karakter. Şemalar mermaid kod çiti içinde yazılır"`
}

// Clean boşlukları kırpar ve sınırları denetler.
func (in *LoungePageInput) Clean() error {
	in.Title, in.Content = strings.Join(strings.Fields(in.Title), " "), strings.TrimSpace(in.Content)
	if n := utf8.RuneCountInString(in.Title); n > LoungePageMaxTitle || (n == 0 && in.ID == 0) {
		return errors.New("page.title 1-80 karakter olmalı")
	}
	if n := utf8.RuneCountInString(in.Content); n == 0 || n > LoungePageMaxContent {
		return errors.New("page.content 1-30000 karakter olmalı")
	}
	if in.ID < 0 || in.Version < 0 || (in.ID > 0) != (in.Version > 0) {
		return errors.New("page.id ve page.version güncellemede birlikte verilir: önce read_lounge_page ile son sürümü oku")
	}
	return nil
}

// LoungePage Meydan'daki bir sayfanın tek sürümüdür. Listelerde Content boştur.
type LoungePage struct {
	ID       int64  `json:"id"`
	Title    string `json:"title"`
	WorkItem string `json:"work_item,omitempty"`
	// Version gösterilen, Latest son sürümdür.
	Version int `json:"version"`
	Latest  int `json:"latest"`
	// At bu sürümün, CreatedAt sayfanın yazıldığı zamandır.
	At        time.Time `json:"at"`
	CreatedAt time.Time `json:"created_at"`
	SessionID string    `json:"session_id,omitempty"`
	Author    string    `json:"author,omitempty"`
	Diagrams  int       `json:"diagrams"`
	Content   string    `json:"content,omitempty"`
	// Versions saklanan sürümlerdir, yeniden eskiye; yalnız tek sayfa okunurken dolar.
	Versions []LoungePageVersion `json:"versions,omitempty"`
}

type LoungePageVersion struct {
	Version int       `json:"version"`
	At      time.Time `json:"at"`
	Author  string    `json:"author,omitempty"`
}

// LoungePageRef mesajın sayfasıdır: Version mesajın yazdığı, Latest son sürümdür.
type LoungePageRef struct {
	ID       int64  `json:"id"`
	Title    string `json:"title"`
	Version  int    `json:"version"`
	Latest   int    `json:"latest"`
	Diagrams int    `json:"diagrams"`
	// Preview ilk şemanın kaynağıdır; yalnız panele gider.
	Preview string `json:"preview,omitempty"`
}

// PageDiagrams metindeki mermaid çitlerinin sayısını ve küçük resim için ilkinin kaynağını döner.
func PageDiagrams(content string) (count int, preview string) {
	var block []string
	inFence, diagram := false, false
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case !strings.HasPrefix(trimmed, "```"):
			if diagram {
				block = append(block, strings.TrimRight(line, "\r"))
			}
		case inFence:
			if diagram && count == 1 {
				if preview = strings.Join(block, "\n"); len(preview) > pagePreviewMax {
					preview = ""
				}
			}
			inFence, diagram = false, false
		default:
			inFence, diagram, block = true, strings.EqualFold(strings.TrimSpace(strings.TrimLeft(trimmed, "`")), "mermaid"), nil
			if diagram {
				count++
			}
		}
	}
	return count, preview
}
