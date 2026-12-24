package chat

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/agentshell/agentshell/internal/agents"
	"github.com/agentshell/agentshell/internal/domain"
)

// OpenChats bu makinede şu an açık olan Claude Code sohbetleridir (VS Code, terminal, masaüstü). Claude'un her süreç için yazdığı oturum kaydından okunur;
// kayıt okunamazsa sohbet atlanır. Betiklerin açtığı oturumlar (sdk) sohbet sayılmaz.
func OpenChats(home string) []domain.OpenChat {
	files, _ := filepath.Glob(filepath.Join(home, ".claude", "sessions", "*.json"))
	var out []domain.OpenChat
	for _, path := range files {
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var file struct {
			PID        int    `json:"pid"`
			SessionID  string `json:"sessionId"`
			Name       string `json:"name"`
			Cwd        string `json:"cwd"`
			Kind       string `json:"kind"`
			Entrypoint string `json:"entrypoint"`
			Status     string `json:"status"`
			StartedAt  int64  `json:"startedAt"`
		}
		if json.Unmarshal(raw, &file) != nil || file.SessionID == "" || file.PID <= 0 || file.Kind != "interactive" || strings.HasPrefix(file.Entrypoint, "sdk") {
			continue
		}
		if syscall.Kill(file.PID, 0) != nil {
			continue // süreç kapanmış, kaydı kalmış
		}
		out = append(out, domain.OpenChat{ID: file.SessionID, Transcript: transcriptOf(home, file.SessionID), Name: strings.TrimSpace(file.Name), Cwd: file.Cwd, Busy: file.Status == "busy", StartedAt: time.UnixMilli(file.StartedAt).UTC()})
	}
	return out
}

func transcriptOf(home, id string) string {
	found, _ := filepath.Glob(filepath.Join(home, ".claude", "projects", "*", filepath.Base(id)+".jsonl"))
	if len(found) == 0 {
		return ""
	}
	return found[0]
}

const cwdHeadBytes = 64 << 10

var cwdPattern = regexp.MustCompile(`"cwd":("(?:[^"\\]|\\.)*")`)

// PastChats bu makinede kaydı olan bütün sohbetlerdir, açık olanlar dahil hepsi kapalı işaretli döner. Betiklerin açtığı oturumlar ve içinde konuşma olmayan
// kayıtlar atlanır.
func PastChats(home string) []domain.OpenChat {
	files, _ := filepath.Glob(filepath.Join(home, ".claude", "projects", "*", "*.jsonl"))
	var out []domain.OpenChat
	for _, path := range files {
		info, err := os.Stat(path)
		entrypoint := agents.ReadEntrypoint(path)
		if err != nil || entrypoint == "" || strings.HasPrefix(entrypoint, "sdk") {
			continue
		}
		title, _, _ := agents.ReadTranscriptFacts(path)
		out = append(out, domain.OpenChat{ID: strings.TrimSuffix(filepath.Base(path), ".jsonl"), Name: title, Cwd: headCwd(path), Closed: true, LastAt: info.ModTime().UTC(), Transcript: path})
	}
	return out
}

// headCwd sohbetin başladığı klasördür.
func headCwd(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	head := make([]byte, cwdHeadBytes)
	n, _ := io.ReadFull(f, head)
	cwd := ""
	if m := cwdPattern.FindSubmatch(head[:n]); m != nil {
		_ = json.Unmarshal(m[1], &cwd)
	}
	return cwd
}
