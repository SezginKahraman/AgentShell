package httpapi

import (
	"net/http"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

// workDayAPI GET /api/work-day?date=2026-12-25&project_id= takvimin bir gününü döner; tarih verilmezse bugündür.
func (s *Server) workDayAPI(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		method(w)
		return
	}
	ctx, now, query := r.Context(), time.Now(), r.URL.Query()
	day := now
	if raw := query.Get("date"); raw != "" {
		var err error
		if day, err = time.ParseInLocation(time.DateOnly, raw, time.Local); err != nil {
			writeError(w, http.StatusBadRequest, "tarih 2026-12-25 biçiminde olmalı")
			return
		}
	}
	var include func(domain.AgentSession) bool
	if query.Has("project_id") {
		root, err := s.projectRoot(ctx, query.Get("project_id"))
		if err != nil {
			fail(w, err)
			return
		}
		include = func(session domain.AgentSession) bool {
			full, loadErr := s.store.AgentSession(ctx, session.ID)
			return loadErr == nil && agentInProject(full, root)
		}
	}
	out, err := s.manager.WorkDay(ctx, day, now, include)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}
