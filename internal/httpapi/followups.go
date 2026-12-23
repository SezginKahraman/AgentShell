package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/store"
)

// followUpsAPI /api/follow-ups yollarıdır: GET (liste, ?key=), POST (yeni takip), PUT /settings (yalnız panel), POST /{id}/cancel (herkes),
// POST /{id}/run ve /{id}/done (yalnız panel: kullanım harcatan ve "gördüm" diyen işlemler kullanıcınındır).
func (s *Server) followUpsAPI(w http.ResponseWriter, r *http.Request, rest []string) {
	ctx := r.Context()
	switch {
	case len(rest) == 0 && r.Method == http.MethodGet:
		list, err := s.manager.FollowUps(ctx, domain.NormalizeWorkItemKey(r.URL.Query().Get("key")))
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"follow_ups": list, "paused": s.store.FollowUpsPaused(ctx)})
	case len(rest) == 0 && r.Method == http.MethodPost:
		var input struct {
			Key       string `json:"key"`
			Question  string `json:"question"`
			Condition string `json:"condition"`
			DueAt     string `json:"due_at"`
			SessionID string `json:"session_id"`
			Dir       string `json:"dir"`
		}
		if !decode(w, r, &input) {
			return
		}
		f := domain.FollowUp{Key: input.Key, Question: input.Question, Condition: input.Condition, Source: domain.UpdateSourceAgent, SessionID: input.SessionID, Dir: input.Dir}
		if s.dashboardRequest(r) {
			f.Source, f.SessionID, f.Dir = domain.UpdateSourceUser, "", ""
		}
		if input.DueAt != "" {
			at, err := parseDue(input.DueAt)
			if err != nil {
				writeError(w, http.StatusBadRequest, "tarih 2026-12-23 09:30 ya da RFC3339 biçiminde olmalı")
				return
			}
			f.DueAt = &at
		}
		f, err := s.manager.AddFollowUp(ctx, f)
		respondFollowUp(w, http.StatusCreated, f, err)
	case len(rest) == 1 && rest[0] == "settings" && r.Method == http.MethodPut:
		if !s.dashboardOnly(w, r) {
			return
		}
		var input struct {
			Paused bool `json:"paused"`
		}
		if !decode(w, r, &input) {
			return
		}
		if err := s.store.SetFollowUpsPaused(ctx, input.Paused); err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, input)
	case len(rest) == 2 && r.Method == http.MethodPost && (rest[1] == "run" || rest[1] == "done" || rest[1] == "cancel"):
		if rest[1] != "cancel" && !s.dashboardOnly(w, r) {
			return
		}
		id, err := strconv.ParseInt(rest[0], 10, 64)
		if err != nil {
			writeError(w, http.StatusNotFound, "not found")
			return
		}
		f, err := s.manager.ActFollowUp(ctx, id, rest[1])
		respondFollowUp(w, http.StatusOK, f, err)
	case len(rest) <= 2:
		method(w)
	default:
		writeError(w, http.StatusNotFound, "not found")
	}
}

// parseDue saat dilimsiz tarihi bu makinenin yerel saati sayar.
func parseDue(raw string) (time.Time, error) {
	if at, err := time.Parse(time.RFC3339, raw); err == nil {
		return at, nil
	}
	for _, layout := range []string{"2006-01-02 15:04", "2006-01-02T15:04"} {
		if at, err := time.ParseInLocation(layout, raw, time.Local); err == nil {
			return at, nil
		}
	}
	return time.Time{}, errors.New("tarih okunamadı")
}

func respondFollowUp(w http.ResponseWriter, status int, f domain.FollowUp, err error) {
	switch {
	case errors.Is(err, domain.ErrFollowUp):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, store.ErrFollowUpExists):
		writeError(w, http.StatusConflict, err.Error())
	case err != nil:
		fail(w, err)
	default:
		writeJSON(w, status, f)
	}
}
