package httpapi

import (
	"net/http"
	"strconv"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

// remindersAPI kullanıcının kendi hatırlatmalarıdır, yalnız panel kullanır: POST /api/reminders (kur), POST /{id}/done (kapat), POST /{id}/snooze (ertele).
// Liste Meydan görüntüsüyle gelir.
func (s *Server) remindersAPI(w http.ResponseWriter, r *http.Request, rest []string) {
	if r.Method != http.MethodPost {
		method(w)
		return
	}
	if !s.dashboardOnly(w, r) {
		return
	}
	var input struct {
		Text string    `json:"text"`
		At   time.Time `json:"at"`
	}
	var id int64
	var err error
	if len(rest) == 2 {
		if id, err = strconv.ParseInt(rest[0], 10, 64); err != nil {
			writeError(w, http.StatusNotFound, "not found")
			return
		}
	}
	switch {
	case len(rest) == 0:
		if !decode(w, r, &input) {
			return
		}
		var made domain.Reminder
		if made, err = s.manager.AddReminder(r.Context(), input.Text, input.At); err == nil {
			writeJSON(w, http.StatusCreated, made)
			return
		}
	case len(rest) == 2 && rest[1] == "done":
		err = s.manager.CloseReminder(r.Context(), id)
	case len(rest) == 2 && rest[1] == "snooze":
		if !decode(w, r, &input) {
			return
		}
		err = s.manager.SnoozeReminder(r.Context(), id, input.At)
	default:
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
