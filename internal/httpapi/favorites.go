package httpapi

import (
	"net/http"

	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/events"
)

// favoritesAPI kullanıcının yıldızladığı kayıtlardır: GET listeyi verir, PUT {kind, id, title, on} yıldızlar ya da yıldızı kaldırır. Yalnız panel kullanır.
func (s *Server) favoritesAPI(w http.ResponseWriter, r *http.Request, rest []string) {
	if len(rest) > 0 {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodPut {
		method(w)
		return
	}
	if !s.dashboardOnly(w, r) {
		return
	}
	if r.Method == http.MethodPut {
		var input struct {
			domain.Favorite
			On bool `json:"on"`
		}
		if !decode(w, r, &input) {
			return
		}
		fav, err := domain.NormalizeFavorite(input.Favorite)
		if err == nil {
			err = s.store.SetFavorite(r.Context(), fav, input.On)
		}
		if err != nil {
			fail(w, err)
			return
		}
		s.bus.Publish(events.Event{Type: "favorites"})
	}
	writeJSON(w, http.StatusOK, s.store.Favorites(r.Context()))
}
