package runtime

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

const (
	runPruneEvery = time.Hour
	runPruneBatch = 200
)

// StartRunRetention eski çalıştırma kayıtlarını açılışta ve saatte bir siler.
func (m *Manager) StartRunRetention() {
	go func() {
		ticker := time.NewTicker(runPruneEvery)
		defer ticker.Stop()
		for {
			m.PruneRuns(context.Background(), time.Now())
			select {
			case <-m.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

// PruneRuns saklama süresi dolan çalıştırmaların günlük klasörünü ve satırını siler, silinen sayısını döner. Klasörü silinemeyen kayıt kalır, sonra yeniden denenir.
func (m *Manager) PruneRuns(ctx context.Context, now time.Time) int {
	days := m.store.RunRetentionDays(ctx)
	if days == 0 {
		return 0
	}
	deleted := 0
	for {
		ids, err := m.store.ExpiredRuns(ctx, now.AddDate(0, 0, -days), runPruneBatch)
		if err != nil {
			return deleted
		}
		before := deleted
		for _, id := range ids {
			select {
			case <-m.Done():
				return deleted
			default:
			}
			if id == "" || id != filepath.Base(id) || id == ".." || id == "." || os.RemoveAll(filepath.Join(m.cfg.DataDir, "runs", id)) != nil {
				continue
			}
			if m.store.DeleteFinishedRun(ctx, id) == nil {
				deleted++
			}
		}
		if len(ids) < runPruneBatch || deleted == before {
			return deleted
		}
	}
}

// RunStorage çalıştırma kayıtlarının diskte kapladığı yerdir.
func (m *Manager) RunStorage() (count int, bytes int64) {
	root := filepath.Join(m.cfg.DataDir, "runs")
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() {
			if filepath.Dir(path) == root {
				count++
			}
			return nil
		}
		if info, infoErr := entry.Info(); infoErr == nil {
			bytes += info.Size()
		}
		return nil
	})
	return count, bytes
}
