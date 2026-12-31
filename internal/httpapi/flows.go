package httpapi

import (
	"errors"
	"net/http"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
	runtimepkg "github.com/agentshell/agentshell/internal/runtime"
)

// flowsAPI /api/flows yollarıdır: GET (liste ya da tek akış), PUT /{name} (kurar ya da verilen alanları değiştirir), DELETE /{name}, POST /{name}/try,
// POST /{name}/proposal (yalnız panel: ajanın önerdiği görevi uygular ya da atar) ve çalıştırıcının çağırdığı PUT /{name}/trial (deneme sonucu) ile POST /{name}/chat (canlı akışın sonucu için sohbet açar). Çalıştırıcı listeyi ?runner=1 ile sorar.
func (s *Server) flowsAPI(w http.ResponseWriter, r *http.Request, rest []string) {
	ctx, byUser := r.Context(), s.dashboardRequest(r)
	respondFlow := func(status int, f domain.Flow, err error) {
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, status, flowFor(f, byUser))
	}
	switch {
	case len(rest) == 0 && r.Method == http.MethodGet:
		if r.URL.Query().Get("runner") != "" {
			s.manager.FlowRunnerSeen()
		}
		list, err := s.manager.Flows(ctx)
		if err != nil {
			fail(w, err)
			return
		}
		for i := range list {
			list[i] = flowFor(list[i], byUser)
		}
		writeJSON(w, http.StatusOK, map[string]any{"flows": list, "models": domain.FlowModels, "efforts": domain.FlowEfforts, "runner": s.manager.FlowRunnerAlive()})
	case len(rest) == 1 && r.Method == http.MethodGet:
		f, err := s.manager.Flow(ctx, rest[0])
		respondFlow(http.StatusOK, f, err)
	case len(rest) == 1 && r.Method == http.MethodPut:
		var patch domain.FlowPatch
		if !decode(w, r, &patch) {
			return
		}
		f, err := s.manager.SaveFlow(ctx, rest[0], patch, byUser)
		respondFlow(http.StatusOK, f, err)
	case len(rest) == 1 && r.Method == http.MethodDelete:
		if err := s.manager.DeleteFlow(ctx, rest[0], byUser); err != nil {
			fail(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	case len(rest) == 2 && rest[1] == "try" && r.Method == http.MethodPost:
		f, err := s.manager.TryFlow(ctx, rest[0])
		respondFlow(http.StatusAccepted, f, err)
	case len(rest) == 2 && rest[1] == "proposal" && r.Method == http.MethodPost:
		if !s.dashboardOnly(w, r) {
			return
		}
		var input struct {
			Accept bool      `json:"accept"`
			Seen   time.Time `json:"seen"`
		}
		if !decode(w, r, &input) {
			return
		}
		f, err := s.manager.DecideFlowProposal(ctx, rest[0], input.Accept, input.Seen)
		respondFlow(http.StatusOK, f, err)
	case len(rest) == 2 && rest[1] == "trial" && r.Method == http.MethodPut:
		var trial domain.FlowTrial
		if !decode(w, r, &trial) {
			return
		}
		if err := s.manager.FinishFlowTrial(ctx, rest[0], trial); err != nil {
			fail(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	case len(rest) == 2 && rest[1] == "chat" && r.Method == http.MethodPost:
		var found runtimepkg.FlowFinding
		if !decode(w, r, &found) {
			return
		}
		id, err := s.manager.OpenFlowChat(ctx, rest[0], found)
		if errors.Is(err, runtimepkg.ErrFlowBusy) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, map[string]string{"id": id})
	case len(rest) <= 2:
		method(w)
	default:
		writeError(w, http.StatusNotFound, "not found")
	}
}

// flowFor özel yazışma okuyan akışın deneme sonucunu yalnız panele gösterir: içinde kullanıcının mesajları olabilir.
func flowFor(f domain.Flow, byUser bool) domain.Flow {
	if f.Private && !byUser && f.Trial != nil {
		f.Trial = &domain.FlowTrial{RequestedAt: f.Trial.RequestedAt, At: f.Trial.At, Error: "Bu akış özel yazışma okuyor: sonucu yalnız kullanıcı panelde görür."}
	}
	return f
}
