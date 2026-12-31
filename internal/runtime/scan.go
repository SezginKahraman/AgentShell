package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/agents"
	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/store"
)

const (
	scanEvery = time.Minute
	// scanRecent'ten eski bir dosya ilk görüldüğünde yalnız aramaya girer.
	scanRecent = 30 * 24 * time.Hour
	usageKeep  = 90 * 24 * time.Hour
	// Bir işlem bu kadar satır ya da bayttan sonra kapanır: deponun tek bağlantısı uzun tutulmaz.
	scanBatchDocs  = 200
	scanBatchBytes = 8 << 20
)

// StartTranscriptScan konuşma dosyalarını arka planda tarar: açılışta bir kez, sonra dakikada bir. configDir sunucunun claude ayar klasörüdür.
// probe boşsa limit yoklaması yapılmaz.
func (m *Manager) StartTranscriptScan(configDir string, probe UsageProbe) {
	m.usage.account, m.usage.probe = configDir, probe
	m.usage.scanning.Store(true)
	ctx, cancel := context.WithCancel(m.ctx)
	done := make(chan struct{})
	m.usage.stop = func() { cancel(); <-done }
	go func() {
		defer close(done)
		ticker := time.NewTicker(scanEvery)
		defer ticker.Stop()
		var pruned time.Time
		for {
			m.scanTranscripts(ctx, filepath.Join(configDir, "projects"))
			if ctx.Err() != nil {
				return
			}
			m.usage.scanning.Store(false)
			if now := time.Now(); now.Sub(pruned) >= time.Hour {
				pruned = now
				_ = m.store.PruneUsage(ctx, now.Add(-usageKeep))
			}
			m.probeLimits(ctx, time.Now())
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

type transcriptFile struct {
	path, session, step string
	helper              bool
	size                int64
	modified            time.Time
}

// listTranscripts <proje>/<oturum>.jsonl sohbetlerini ve <proje>/<oturum>/subagents altındaki yardımcı ajan dosyalarını döner.
func listTranscripts(root string) []transcriptFile {
	var out []transcriptFile
	add := func(path string, entry fs.DirEntry, session, step string) {
		if info, err := entry.Info(); err == nil && info.Mode().IsRegular() && strings.HasSuffix(path, ".jsonl") {
			out = append(out, transcriptFile{path: path, session: session, step: step, helper: step != "", size: info.Size(), modified: info.ModTime()})
		}
	}
	projects, _ := os.ReadDir(root)
	for _, project := range projects {
		dir := filepath.Join(root, project.Name())
		entries, _ := os.ReadDir(dir)
		for _, entry := range entries {
			if !entry.IsDir() {
				add(filepath.Join(dir, entry.Name()), entry, strings.TrimSuffix(entry.Name(), ".jsonl"), "")
				continue
			}
			helpers := filepath.Join(dir, entry.Name(), "subagents")
			_ = filepath.WalkDir(helpers, func(path string, d fs.DirEntry, err error) error {
				if err == nil && !d.IsDir() {
					step, _ := filepath.Rel(helpers, path)
					add(path, d, entry.Name(), strings.TrimSuffix(step, ".jsonl"))
				}
				return nil
			})
		}
	}
	return out
}

func (m *Manager) scanTranscripts(ctx context.Context, root string) {
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return
	}
	known, err := m.store.TranscriptFiles(ctx)
	if err != nil {
		return
	}
	files := listTranscripts(root)
	// En son yazılan önce: yeni kullanım ilk taramada hemen görünsün.
	slices.SortFunc(files, func(a, b transcriptFile) int { return b.modified.Compare(a.modified) })
	for _, file := range files {
		if ctx.Err() != nil {
			return
		}
		state, seen := known[file.path]
		delete(known, file.path)
		if seen && state.Size == file.size {
			continue
		}
		if !seen {
			state = store.TranscriptFile{Path: file.path, Session: file.session}
		}
		// Okunamayan dosya sonraki turda yeniden denenir.
		_ = m.scanFile(ctx, file, state, seen)
	}
	for path := range known {
		if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
			_ = m.store.DropTranscript(ctx, path)
		}
	}
}

// scanLast son sayılan API yanıtıdır: aynı yanıt birkaç satıra, bazen iki taramaya yayılır ve yalnız en büyük sayılarıyla bir kez sayılır.
type scanLast struct {
	ID      string             `json:"id"`
	Model   string             `json:"model"`
	Hour    int64              `json:"hour"`
	Tokens  domain.TokenCounts `json:"tokens"`
	Counted bool               `json:"counted"`
}

func (m *Manager) scanFile(ctx context.Context, file transcriptFile, state store.TranscriptFile, seen bool) error {
	if file.size < state.Offset {
		if err := m.store.ResetTranscript(ctx, state, file.step); err != nil {
			return err
		}
		state.Offset, state.Last = 0, ""
	}
	f, err := os.Open(file.path)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err = f.Seek(state.Offset, io.SeekStart); err != nil {
		return err
	}
	now := time.Now()
	countFile := seen || now.Sub(file.modified) < scanRecent
	reportedUntil, reported := m.store.ReportedUntil(ctx, file.session)
	var last scanLast
	_ = json.Unmarshal([]byte(state.Last), &last)
	rows := map[[2]any]*store.UsageRow{}
	var docs []store.ChatDoc
	add := func(hour int64, model string, t domain.TokenCounts, cost float64, calls int) {
		key := [2]any{hour, model}
		row := rows[key]
		if row == nil {
			row = &store.UsageRow{Hour: hour, Source: domain.UsageChat, SourceID: file.session, Step: file.step, Model: model}
			rows[key] = row
		}
		row.Calls += calls
		row.Input, row.CacheWrite, row.CacheRead, row.Output, row.Cost = row.Input+t.Input, row.CacheWrite+t.Write5m+t.Write1h, row.CacheRead+t.CacheRead, row.Output+t.Output, row.Cost+cost
	}
	pos, committed := state.Offset, state.Offset
	commit := func(size int64) error {
		raw, _ := json.Marshal(last)
		state.Offset, state.Size, state.Last = pos, size, string(raw)
		list := make([]store.UsageRow, 0, len(rows))
		for _, row := range rows {
			list = append(list, *row)
		}
		if err := m.store.ApplyScan(ctx, state, list, docs); err != nil {
			return err
		}
		clear(rows)
		docs, committed = docs[:0], pos
		return nil
	}
	reader := agents.NewLineReader(f)
	for ctx.Err() == nil {
		raw, size, ok := reader.Next()
		if !ok {
			break
		}
		offset := pos
		pos += size
		line, ok := agents.ParseScanLine(raw, file.helper)
		if ok && line.Text != "" {
			docs = append(docs, store.ChatDoc{Offset: offset, At: line.At.Unix(), Text: domain.Fold(line.Text)})
		}
		if ok && line.Model != "" {
			count := countFile && now.Sub(line.At) < usageKeep && !(reported && (reportedUntil == 0 || line.At.Unix() < reportedUntil))
			if line.MessageID != "" && line.MessageID == last.ID {
				merged := maxTokens(last.Tokens, line.Tokens)
				if last.Counted {
					add(last.Hour, last.Model, subTokens(merged, last.Tokens), domain.ModelCost(last.Model, merged)-domain.ModelCost(last.Model, last.Tokens), 0)
				}
				last.Tokens = merged
			} else {
				last = scanLast{ID: line.MessageID, Model: line.Model, Hour: line.At.Unix() - line.At.Unix()%3600, Tokens: line.Tokens, Counted: count}
				if count {
					add(last.Hour, last.Model, last.Tokens, domain.ModelCost(last.Model, last.Tokens), 1)
				}
			}
			if count {
				m.usage.chatUsedAt(line.At)
			}
		}
		if len(docs) >= scanBatchDocs || pos-committed >= scanBatchBytes {
			// Ara işlemde boyut konum kadardır: yarıda kalan dosya sonraki turda sürdürülür.
			if err := commit(pos); err != nil {
				return err
			}
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return commit(max(file.size, pos))
}

func maxTokens(a, b domain.TokenCounts) domain.TokenCounts {
	return domain.TokenCounts{Input: max(a.Input, b.Input), Write5m: max(a.Write5m, b.Write5m), Write1h: max(a.Write1h, b.Write1h), CacheRead: max(a.CacheRead, b.CacheRead), Output: max(a.Output, b.Output)}
}

func subTokens(a, b domain.TokenCounts) domain.TokenCounts {
	return domain.TokenCounts{Input: a.Input - b.Input, Write5m: a.Write5m - b.Write5m, Write1h: a.Write1h - b.Write1h, CacheRead: a.CacheRead - b.CacheRead, Output: a.Output - b.Output}
}
