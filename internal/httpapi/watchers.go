package httpapi

import (
	"net/http"

	"github.com/agentshell/agentshell/internal/domain"
)

// watchersAPI PUT /api/watchers ile bir nöbetçinin son durumunu alır. Liste Meydan görüntüsüyle yalnız panele gider: notlarda Slack yazışması olabilir.
func (s *Server) watchersAPI(w http.ResponseWriter, r *http.Request, rest []string) {
	if len(rest) > 0 {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if r.Method != http.MethodPut {
		method(w)
		return
	}
	var input domain.Watcher
	if !decode(w, r, &input) {
		return
	}
	if err := s.manager.SaveWatcher(input); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
