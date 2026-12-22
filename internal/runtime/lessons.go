package runtime

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/agentshell/agentshell/internal/agents"
	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/lessons"
)

const (
	lessonLogLines = 400
	lessonLogBytes = 256 << 10
	// lessonRepeat aynı dersin aynı ajana yeniden söylenmesi için geçmesi gereken süredir.
	lessonRepeat = 30 * time.Minute
)

// lessonState düşmüş çalıştırmaların eşleşmelerini ve ajanlara söylenen dersleri bellekte tutar.
type lessonState struct {
	mu   sync.Mutex
	runs map[string]runLessons
	told map[string]time.Time
}

type runLessons struct {
	key     string // ders dosyalarının yolu ve değişme zamanı: dosya değişince yeniden bakılır
	matches []lessons.Match
}

// RunLessons düşmüş bir Run'ın çıktısında bilinen hataları arar. Düşmemiş Run için boş döner.
func (m *Manager) RunLessons(run domain.Run) []lessons.Match {
	if run.Status != domain.RunFailed {
		return nil
	}
	files := lessons.Files(run.Cwd)
	if len(files) == 0 {
		return nil
	}
	var key strings.Builder
	for _, path := range files {
		if info, err := os.Stat(path); err == nil {
			fmt.Fprintf(&key, "%s@%d;", path, info.ModTime().UnixNano())
		}
	}
	state := &m.lessons
	state.mu.Lock()
	cached, ok := state.runs[run.ID]
	state.mu.Unlock()
	if ok && cached.key == key.String() {
		return cached.matches
	}
	output, err := tailFile(run.CombinedPath, lessonLogLines)
	if err != nil {
		return nil
	}
	if len(output) > lessonLogBytes {
		output = output[len(output)-lessonLogBytes:]
	}
	matches := lessons.Find(output, lessons.Load(files))
	if len(matches) == 0 && (run.EndedAt == nil || time.Since(*run.EndedAt) < 10*time.Second) {
		return nil // çıktının sonu henüz yazılıyor olabilir: boş sonuç saklanmaz
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.runs == nil || len(state.runs) > 2000 {
		state.runs = map[string]runLessons{}
	}
	state.runs[run.ID] = runLessons{key.String(), matches}
	return matches
}

// AgentLessons ajanın düşen aracının hatasını derslerle eşleştirir ve modele eklenecek notu döner; yoksa boş.
// Alt ajan da alır. Aynı ders aynı ajana yarım saatte bir kez söylenir.
func (m *Manager) AgentLessons(h agents.HookInput) string {
	if h.HookEventName != "PostToolUseFailure" || h.Error == "" || !m.agent.isTracked(h.SessionID) {
		return ""
	}
	var lines []string
	now := time.Now()
	for _, match := range lessons.Find(h.Error, lessons.Load(lessons.Files(h.Cwd))) {
		if !m.lessons.tell(h.SessionID+"/"+h.AgentID+"/"+match.Title, now) {
			continue
		}
		line := "- " + match.Title + "\n  Çözüm: " + strings.ReplaceAll(match.Fix, "\n", "\n  ")
		if match.Doc != "" {
			line += "\n  Ders: " + match.Doc
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return ""
	}
	return "AgentShell: bu hata daha önce yaşandı, kayıtlı çözümü var.\n" + strings.Join(lines, "\n") +
		"\nTeşhise baştan başlamadan önce bunu dene. Belirti uymuyorsa yok say. Çözüm onay isteyen bir şeyi değiştiriyorsa yine önce kullanıcıya sor."
}

func (s *lessonState) tell(key string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if last, ok := s.told[key]; ok && now.Sub(last) < lessonRepeat {
		return false
	}
	if s.told == nil {
		s.told = map[string]time.Time{}
	}
	for old, at := range s.told {
		if now.Sub(at) >= lessonRepeat {
			delete(s.told, old)
		}
	}
	s.told[key] = now
	return true
}
