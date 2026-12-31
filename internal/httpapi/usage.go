package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
	runtimepkg "github.com/agentshell/agentshell/internal/runtime"
)

const searchQueryMax = 200

// usageAPI /api/usage yoludur: GET yalnız panel içindir (?days=1|7|30), POST `agentshell ask`in bildirimidir.
func (s *Server) usageAPI(w http.ResponseWriter, r *http.Request, rest []string) {
	switch {
	case len(rest) != 0:
		writeError(w, http.StatusNotFound, "not found")
	case r.Method == http.MethodGet:
		if !s.dashboardOnly(w, r) {
			return
		}
		days := 7
		if raw := r.URL.Query().Get("days"); raw != "" {
			days, _ = strconv.Atoi(raw)
		}
		if days != 1 && days != 7 && days != 30 {
			writeError(w, http.StatusBadRequest, "days 1, 7 ya da 30 olmalı")
			return
		}
		usage, err := s.manager.Usage(r.Context(), days, time.Now())
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, usage)
	case r.Method == http.MethodPost:
		var report domain.UsageReport
		if !decode(w, r, &report) {
			return
		}
		if err := s.manager.ReportUsage(r.Context(), report); errors.Is(err, runtimepkg.ErrUsageReport) {
			writeError(w, http.StatusBadRequest, err.Error())
		} else if err != nil {
			fail(w, err)
		} else {
			w.WriteHeader(http.StatusNoContent)
		}
	default:
		method(w)
	}
}

// searchAPI /api/search?q= yalnız panel içindir: sohbetlerde özel yazışma ve sır olabilir.
func (s *Server) searchAPI(w http.ResponseWriter, r *http.Request, rest []string) {
	switch {
	case len(rest) != 0:
		writeError(w, http.StatusNotFound, "not found")
	case r.Method != http.MethodGet:
		method(w)
	case s.dashboardOnly(w, r):
		text := r.URL.Query().Get("q")
		if len([]rune(text)) > searchQueryMax {
			writeError(w, http.StatusBadRequest, "arama en çok 200 karakter olabilir")
			return
		}
		result, err := s.manager.Search(r.Context(), text)
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, result)
	}
}
