package httpapi

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/agentshell/agentshell/internal/agents"
)

const (
	messagesDefault = 50
	messagesMax     = 200
)

// transcriptRoots konuşma dosyalarının okunabileceği kökleridir: $CLAUDE_CONFIG_DIR/projects (tanımlıysa), değilse ~/.claude/projects. Köklerin kendisi de
// sembolik bağlardan arındırılır.
func transcriptRoots() []string {
	base := os.Getenv("CLAUDE_CONFIG_DIR")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil
		}
		base = filepath.Join(home, ".claude")
	}
	root, err := filepath.EvalSymlinks(filepath.Join(base, "projects"))
	if err != nil {
		return nil
	}
	return []string{root}
}

// transcriptAllowed konuşma dosyası yolunun (sembolik bağlar çözüldükten sonra) izinli kökün altında olup olmadığını söyler. Yol hook gövdesinden gelir:
// kökün dışına işaret eden bir yol ya da bağ okunmaz.
func transcriptAllowed(path string) bool {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	for _, root := range transcriptRoots() {
		if rel, relErr := filepath.Rel(root, resolved); relErr == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// agentMessages GET /api/agents/{id}/messages?before=&limit=: konuşmanın konuşma dosyasından (hook'tan kaydedilen yol) bir sayfa mesaj okur, en yeni sayfa önce.
// Yalnız panele açıktır (403), yalnız takipteki ya da panelden çalıştırılan konuşmalar okunabilir (aksi 404), dosya yoksa 409 döner.
func (s *Server) agentMessages(w http.ResponseWriter, r *http.Request, id string) {
	if !s.dashboardOnly(w, r) {
		return
	}
	session, err := s.store.AgentSession(r.Context(), id)
	if err != nil {
		fail(w, err)
		return
	}
	if !session.Tracked && !session.WebRun {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = messagesDefault
	}
	if limit > messagesMax {
		limit = messagesMax
	}
	if session.TranscriptPath != "" && !transcriptAllowed(session.TranscriptPath) {
		writeError(w, http.StatusConflict, "Sohbet kaydı okunamadı")
		return
	}
	page, err := agents.ReadTranscriptPage(session.TranscriptPath, r.URL.Query().Get("before"), limit)
	switch {
	case errors.Is(err, agents.ErrTranscriptCursor):
		writeError(w, http.StatusBadRequest, "geçersiz imleç")
		return
	case errors.Is(err, agents.ErrTranscriptUnavailable):
		writeError(w, http.StatusConflict, "Konuşma dosyası bulunamadı")
		return
	case err != nil:
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

// lastMessageRunes Agents sayfasındaki konuşma balonunun özet uzunluğudur.
const lastMessageRunes = 220

// agentLastMessage GET /api/agents/{id}/last-message: konuşmanın son asistan metninin düz metin özeti (en çok ~220 karakter, Markdown işaretsiz). Konuşma dosyası bu istekte
// okunur ve metin hiçbir yere yazılmaz, günlüğe düşmez. Mesaj ya da dosya yoksa text boştur (200). Yetki kuralları /messages ile aynıdır: yalnız panel, yalnız takipli
// ya da panelden çalıştırılan konuşma.
func (s *Server) agentLastMessage(w http.ResponseWriter, r *http.Request, id string) {
	if !s.dashboardOnly(w, r) {
		return
	}
	session, err := s.store.AgentSession(r.Context(), id)
	if err != nil {
		fail(w, err)
		return
	}
	if !session.Tracked && !session.WebRun {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	text := ""
	if session.TranscriptPath != "" && transcriptAllowed(session.TranscriptPath) {
		if page, readErr := agents.ReadTranscriptPage(session.TranscriptPath, "", 40); readErr == nil {
			for i := len(page.Messages) - 1; i >= 0; i-- {
				message := page.Messages[i]
				if message.Role != "assistant" || message.Sidechain {
					continue
				}
				if excerpt := agents.PlainExcerpt(message.Text, lastMessageRunes); excerpt != "" {
					text = excerpt
					break
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"text": text})
}
