package workitems

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/store"
)

func writeNote(t *testing.T, dir, name, content string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func notesFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	// Gerçek not düzeni: YAML başlığı, ardından "# KEY · başlık" satırı.
	writeNote(t, dir, "HOT-38017 Yatak Tipi ve Adedi.md", "---\ntags: [takip, epic, wegsuite, canli]\n---\n# HOT-38017 · Otelde yatak tipi ve adedi seçimi (Wegsuite)\n\nSonraki içerik okunmaz.\n")
	writeNote(t, dir, "DEV-21545 Test Ortami Ortak Indeks.md", "# DEV-21545 - Test ortamı ortak indeks\n")
	writeNote(t, dir, "PAY-38981 Odeme Notu.md", "baslik yok, yalnız düz metin\n")
	writeNote(t, dir, "PoC Simplify Developer Reviewer Arasi.md", "# PoC\n")
	writeNote(t, dir, "Stage Php84 Tagleri 2026-11-18.md", "# Tagler\n")
	writeNote(t, dir, "arsiv/HOT-1 Eski.md", "# HOT-1 · Eski\n")
	writeNote(t, dir, "_attachments/HOT-2 Ek.md", "# HOT-2 · Ek\n")
	writeNote(t, dir, "HOT-3 resim.png", "ikili")
	return dir
}

func TestScanNotesTakesKeyAndHeading(t *testing.T) {
	dir := notesFixture(t)
	notes, err := ScanNotes(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 3 {
		t.Fatalf("yalnız anahtarlı .md dosyaları öğe olmalı: %+v", notes)
	}
	bed := notes["HOT-38017"]
	if bed.Key != "HOT-38017" || bed.Title != "Otelde yatak tipi ve adedi seçimi (Wegsuite)" || bed.Name != "HOT-38017 Yatak Tipi ve Adedi" {
		t.Fatalf("HOT-38017 = %+v", bed)
	}
	// Başka projenin anahtarı da alınır; "-" ayırıcısı da atılır.
	if dev := notes["DEV-21545"]; dev.Title != "Test ortamı ortak indeks" {
		t.Fatalf("DEV-21545 = %+v", dev)
	}
	// Başlık satırı yoksa dosya adındaki sözcükler başlık olur.
	if pay := notes["PAY-38981"]; pay.Title != "Odeme Notu" {
		t.Fatalf("PAY-38981 = %+v", pay)
	}
	for _, ignored := range []string{"HOT-1", "HOT-2", "HOT-3"} {
		if _, has := notes[ignored]; has {
			t.Errorf("%s yok sayılmalıydı (alt klasör ya da .md değil)", ignored)
		}
	}
}

func TestScanNotesReadsAtMostFourKiB(t *testing.T) {
	dir := t.TempDir()
	// YAML başlığı 4 KiB'ı aşarsa başlık satırı okunmaz: dosya adındaki sözcüklere dönülür.
	writeNote(t, dir, "HOT-7 Uzun Baslik.md", "---\nnot: "+strings.Repeat("x", 5000)+"\n---\n# HOT-7 · Görünmemeli\n")
	writeNote(t, dir, "HOT-8 Normal.md", "# HOT-8 · Görünmeli\n"+strings.Repeat("y", 1<<20))
	notes, err := ScanNotes(dir)
	if err != nil {
		t.Fatal(err)
	}
	if notes["HOT-7"].Title != "Uzun Baslik" || notes["HOT-8"].Title != "Görünmeli" {
		t.Fatalf("notes = %+v", notes)
	}
}

func TestScanNotesMissingFolderIsNotAnError(t *testing.T) {
	notes, err := ScanNotes(filepath.Join(t.TempDir(), "yok"))
	if err != nil || len(notes) != 0 {
		t.Fatalf("notes=%v err=%v", notes, err)
	}
}

func TestScanNotesPicksTheFirstNameWhenAKeyRepeats(t *testing.T) {
	dir := t.TempDir()
	writeNote(t, dir, "HOT-5 B ikinci.md", "# ikinci\n")
	writeNote(t, dir, "HOT-5 A birinci.md", "# birinci\n")
	notes, _ := ScanNotes(dir)
	if len(notes) != 1 || notes["HOT-5"].Name != "HOT-5 A birinci" {
		t.Fatalf("notes = %+v", notes)
	}
}

func openStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "w.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestScanNotesRenameAndArchive(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	dir := notesFixture(t)
	scanner := &Scanner{Store: s, Dir: func(context.Context) string { return dir }}
	if err := scanner.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	item, err := s.WorkItem(ctx, "HOT-38017")
	if err != nil || !item.InNotes || item.Title != "Otelde yatak tipi ve adedi seçimi (Wegsuite)" || item.TitleSource != "note" || item.Source != "note" || item.NoteName != "HOT-38017 Yatak Tipi ve Adedi" {
		t.Fatalf("item = %+v err=%v", item, err)
	}
	// Bir konuşma bu maddeye bağlıdır: arşive taşınınca bağ ve satır kalır.
	if _, err = s.OpenWorkItemLink(ctx, "s1", "HOT-38017", "branch", time.Now()); err != nil {
		t.Fatal(err)
	}

	// Not yeniden adlandırılır: anahtar aynı, ad ve (başlık satırı aynı olduğundan) başlık korunur.
	if err = os.Rename(filepath.Join(dir, "HOT-38017 Yatak Tipi ve Adedi.md"), filepath.Join(dir, "HOT-38017 Yatak Tipi (yeni ad).md")); err != nil {
		t.Fatal(err)
	}
	bumpDir(t, dir, 1)
	if err = scanner.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if item, _ = s.WorkItem(ctx, "HOT-38017"); !item.InNotes || item.NoteName != "HOT-38017 Yatak Tipi (yeni ad)" {
		t.Fatalf("yeniden adlandırma izlenmeli: %+v", item)
	}

	// Not arşive taşınır: madde tahtadan çıkar (in_notes kapanır) ama satır, bağlar ve geçmiş anahtarla ulaşılır kalır.
	if err = os.Rename(filepath.Join(dir, "HOT-38017 Yatak Tipi (yeni ad).md"), filepath.Join(dir, "arsiv", "HOT-38017 Yatak Tipi (yeni ad).md")); err != nil {
		t.Fatal(err)
	}
	bumpDir(t, dir, 2)
	if err = scanner.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	item, err = s.WorkItem(ctx, "HOT-38017")
	if err != nil || item.InNotes || item.NoteName != "" || item.Title == "" {
		t.Fatalf("arşivlenen madde satırı kalmalı, in_notes kapanmalı: %+v err=%v", item, err)
	}
	if links, _ := s.WorkItemLinks(ctx, "HOT-38017"); len(links) != 1 {
		t.Fatalf("bağlar kalmalı: %+v", links)
	}
	if other, _ := s.WorkItem(ctx, "DEV-21545"); !other.InNotes {
		t.Fatalf("diğer notlar etkilenmemeli: %+v", other)
	}
}

// bumpDir klasörün değişim zamanını belirgin biçimde ilerletir (dosya sistemi çözünürlüğüne bağlı kalmamak için).
func bumpDir(t *testing.T, dir string, step int) {
	t.Helper()
	at := time.Now().Add(time.Duration(step) * time.Hour)
	if err := os.Chtimes(dir, at, at); err != nil {
		t.Fatal(err)
	}
}

func TestScannerRescansOnlyWhenTheFolderChanges(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	dir := t.TempDir()
	writeNote(t, dir, "HOT-1 Bir.md", "# HOT-1 · Bir\n")
	scans := 0
	scanner := &Scanner{Store: s, Dir: func(context.Context) string { return dir }, scan: func(d string) (map[string]NoteItem, error) { scans++; return ScanNotes(d) }}
	for i := 0; i < 3; i++ {
		if err := scanner.Tick(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if scans != 1 {
		t.Fatalf("değişmeyen klasör yeniden taranmamalı: %d tarama", scans)
	}
	writeNote(t, dir, "HOT-2 Iki.md", "# HOT-2 · Iki\n")
	bumpDir(t, dir, 1)
	if err := scanner.Tick(ctx); err != nil || scans != 2 {
		t.Fatalf("scans=%d err=%v", scans, err)
	}
	if item, err := s.WorkItem(ctx, "HOT-2"); err != nil || !item.InNotes {
		t.Fatalf("yeni not izlenmeli: %+v %v", item, err)
	}
	// Bir notun başlık satırı değişince (klasör değişim zamanı aynı kalsa da) dosyanın değişimi yakalanır.
	writeNote(t, dir, "HOT-1 Bir.md", "# HOT-1 · Bir (düzeltildi)\n")
	later := time.Now().Add(3 * time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "HOT-1 Bir.md"), later, later); err != nil {
		t.Fatal(err)
	}
	if err := scanner.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if item, _ := s.WorkItem(ctx, "HOT-1"); item.Title != "Bir (düzeltildi)" {
		t.Fatalf("not içeriği değişimi izlenmeli: %+v", item)
	}
}

func TestScannerMissingFolderClearsNotesWithoutError(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	dir := t.TempDir()
	writeNote(t, dir, "HOT-1 Bir.md", "# HOT-1 · Bir\n")
	scanner := &Scanner{Store: s, Dir: func(context.Context) string { return dir }}
	if err := scanner.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := scanner.Tick(ctx); err != nil {
		t.Fatalf("klasör yok: hata olmamalı: %v", err)
	}
	if item, err := s.WorkItem(ctx, "HOT-1"); err != nil || item.InNotes {
		t.Fatalf("klasör kaybolunca not üyeliği kapanmalı: %+v %v", item, err)
	}
	// Hiç var olmayan klasör için de sorun yok.
	missing := &Scanner{Store: s, Dir: func(context.Context) string { return filepath.Join(t.TempDir(), "yok") }}
	if err := missing.Tick(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestScannerTitlePrecedenceIsManualThenNoteThenObserved(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	dir := t.TempDir()
	writeNote(t, dir, "HOT-1 Bir.md", "# HOT-1 · Nottaki başlık\n")
	writeNote(t, dir, "HOT-2 Iki.md", "# HOT-2 · Nottaki başlık\n")
	writeNote(t, dir, "HOT-3 Uc.md", "# HOT-3 · Nottaki başlık\n")
	for _, it := range []domain.WorkItem{
		{Key: "HOT-1", Title: "Elle yazılan", TitleSource: "manual", Source: "manual"},
		{Key: "HOT-2", Title: "Jira özeti", TitleSource: "observed", Source: "observed"},
		{Key: "HOT-3", Source: "observed"}, // başlığı henüz boş
	} {
		it := it
		if err := s.UpsertWorkItem(ctx, &it); err != nil {
			t.Fatal(err)
		}
	}
	scanner := &Scanner{Store: s, Dir: func(context.Context) string { return dir }}
	if err := scanner.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{"HOT-1": "Elle yazılan", "HOT-2": "Nottaki başlık", "HOT-3": "Nottaki başlık"} {
		if item, _ := s.WorkItem(ctx, key); item.Title != want || !item.InNotes {
			t.Errorf("%s: %+v, başlık %q bekleniyordu", key, item, want)
		}
	}
	if item, _ := s.WorkItem(ctx, "HOT-2"); item.TitleSource != "note" {
		t.Errorf("gözlenen başlığın yerine geçen not başlığının kaynağı note olmalı: %q", item.TitleSource)
	}
	if item, _ := s.WorkItem(ctx, "HOT-1"); item.TitleSource != "manual" {
		t.Errorf("elle yazılan başlığın kaynağı değişmemeli: %q", item.TitleSource)
	}
	// Not tarandıktan sonra gözlenen başlık gelirse (Görev 18'in kuralı) not başlığı kalır; bu sıra burada tarayıcı tarafından sınanır:
	// yeniden taramada nottaki başlık düzeltilirse not kaynaklı başlık güncellenir, elle yazılan yine korunur.
	writeNote(t, dir, "HOT-2 Iki.md", "# HOT-2 · Düzeltilmiş not başlığı\n")
	writeNote(t, dir, "HOT-1 Bir.md", "# HOT-1 · Düzeltilmiş not başlığı\n")
	later := time.Now().Add(2 * time.Hour)
	for _, name := range []string{"HOT-1 Bir.md", "HOT-2 Iki.md"} {
		if err := os.Chtimes(filepath.Join(dir, name), later, later); err != nil {
			t.Fatal(err)
		}
	}
	if err := scanner.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if item, _ := s.WorkItem(ctx, "HOT-2"); item.Title != "Düzeltilmiş not başlığı" {
		t.Errorf("not kaynaklı başlık güncellenmeli: %+v", item)
	}
	if item, _ := s.WorkItem(ctx, "HOT-1"); item.Title != "Elle yazılan" {
		t.Errorf("elle yazılan başlık iki taramada da korunmalı: %+v", item)
	}
}

func TestScannerRunStopsWithTheContext(t *testing.T) {
	s := openStore(t)
	scanner := &Scanner{Store: s, Dir: func(context.Context) string { return t.TempDir() }, Poll: 5 * time.Millisecond}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { scanner.Run(ctx); close(done) }()
	time.Sleep(30 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run bağlam iptalinde durmadı")
	}
}

func TestScannerStopsOnceTheImportIsDone(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	dir := notesFixture(t)
	scans := 0
	scanner := &Scanner{Store: s, Dir: func(context.Context) string { return dir }, scan: func(d string) (map[string]NoteItem, error) { scans++; return ScanNotes(d) }}
	if err := scanner.Tick(ctx); err != nil || scans != 1 {
		t.Fatalf("ilk yoklama: scans=%d err=%v", scans, err)
	}
	if err := s.SetWorkNotesImportDone(ctx, true); err != nil {
		t.Fatal(err)
	}
	bumpDir(t, dir, 5)
	if err := scanner.Tick(ctx); err != nil || scans != 1 {
		t.Fatalf("içe aktarma bitince taranmamalı: scans=%d err=%v", scans, err)
	}
	if err := s.SetWorkNotesImportDone(ctx, false); err != nil {
		t.Fatal(err)
	}
	if err := scanner.Tick(ctx); err != nil || scans != 2 {
		t.Fatalf("bayrak kalkınca tarama sürer: scans=%d err=%v", scans, err)
	}
}
