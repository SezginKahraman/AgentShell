package workitems

import (
	"context"
	"errors"
	"hash/fnv"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/store"
)

const defaultScanPoll = time.Minute

// Scanner not klasörünü yoklar ve maddeleri store'a işler. Klasörün değişim zamanı, içindeki .md dosyalarının adları, boyutları ve
// değişim zamanları değişince yeniden tarar (yalnız klasör mtime'ı bir notun içindeki başlık düzeltmesini yakalamazdı).
// Klasör yoksa not maddesi yoktur ve hata verilmez. Tek goroutine'den çağrılmalıdır.
type Scanner struct {
	Store *store.Store
	// Dir not klasörünü döner (work_notes_dir ayarı her yoklamada yeniden okunur).
	Dir  func(ctx context.Context) string
	Poll time.Duration

	scan    func(dir string) (map[string]NoteItem, error) // testler için
	started bool
	lastDir string
	lastSig string
}

// Run bağlam iptal edilene kadar her Poll'da (varsayılan 60 sn) Tick çağırır; ilk yoklama hemen yapılır.
func (s *Scanner) Run(ctx context.Context) {
	poll := s.Poll
	if poll <= 0 {
		poll = defaultScanPoll
	}
	_ = s.Tick(ctx)
	ticker := time.NewTicker(poll)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_ = s.Tick(ctx)
		}
	}
}

// folderSignature klasörün ve içindeki .md dosyalarının değişimini tek bir özetle ifade eder; klasör yoksa "missing".
func folderSignature(dir string) (string, error) {
	info, err := os.Stat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return "missing", nil
	}
	if err != nil {
		return "", err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(info.ModTime().UTC().Format(time.RFC3339Nano)))
	for _, entry := range entries { // ReadDir ada göre sıralıdır
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		fi, infoErr := entry.Info()
		if infoErr != nil {
			continue
		}
		_, _ = h.Write([]byte(entry.Name() + "|" + fi.ModTime().UTC().Format(time.RFC3339Nano) + "|" + strconv.FormatInt(fi.Size(), 10) + "\n"))
	}
	return strconv.FormatUint(h.Sum64(), 16), nil
}

// Tick tek bir yoklamadır (içe aktarma tamamlandıysa hiçbir şey yapmaz): değişim yoksa hiçbir şey yapmaz, varsa klasörü tarayıp maddeleri uygular.
func (s *Scanner) Tick(ctx context.Context) error {
	// Notlardan içe aktarma tamamlandıysa AgentShell notlara bakmaz: tahtayı kendi kaydı belirler.
	if s.Store.WorkNotesImportDone(ctx) {
		return nil
	}
	dir := s.Dir(ctx)
	sig, err := folderSignature(dir)
	if err != nil {
		return err
	}
	if s.started && dir == s.lastDir && sig == s.lastSig {
		return nil
	}
	scan := s.scan
	if scan == nil {
		scan = ScanNotes
	}
	notes, err := scan(dir)
	if err != nil {
		return err
	}
	if err = s.apply(ctx, notes); err != nil {
		return err
	}
	s.started, s.lastDir, s.lastSig = true, dir, sig
	return nil
}

// apply not maddelerini yazar: yeni anahtar için satır oluşturur. Başlık önceliği elle > not > gözlenen'dir: nottaki başlık
// boş, not kaynaklı ya da gözlenen (Jira) bir başlığın yerine geçer, elle yazılan başlığa dokunulmaz. Ardından not üyeliği
// uygulanır (listede olmayanın in_notes'u kapanır).
func (s *Scanner) apply(ctx context.Context, notes map[string]NoteItem) error {
	names := make(map[string]string, len(notes))
	for key, note := range notes {
		names[key] = note.Name
		item, err := s.Store.WorkItem(ctx, key)
		switch {
		case errors.Is(err, store.ErrNotFound):
			fresh := domain.WorkItem{Key: key, Title: note.Title, TitleSource: domain.WorkItemTitleNote, Source: domain.WorkItemSourceNote}
			if err = s.Store.UpsertWorkItem(ctx, &fresh); err != nil {
				return err
			}
		case err != nil:
			return err
		case note.Title != "" && item.TitleSource != domain.WorkItemTitleManual &&
			(item.Title != note.Title || item.TitleSource != domain.WorkItemTitleNote):
			item.Title, item.TitleSource = note.Title, domain.WorkItemTitleNote
			item.UpdatedAt = time.Time{}
			if err = s.Store.UpsertWorkItem(ctx, &item); err != nil {
				return err
			}
		}
	}
	return s.Store.SetWorkItemNotes(ctx, names)
}
