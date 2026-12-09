package httpapi

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/agentshell/agentshell/internal/agents"
)

const (
	messagesDefault = 50
	messagesMax     = 200
)

// isWebRunSession panelden başlatılmış (AgentShell'in çalıştırdığı) sohbetleri okunabilir yapan dikiş yeridir; panelden sohbet başlatma gelene kadar
// hiçbir oturum böyle değildir.
func (s *Server) isWebRunSession(string) bool { return false }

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
	if !session.Tracked && !s.isWebRunSession(id) {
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
