package httpapi

import (
	"net/http"

	"github.com/agentshell/agentshell/internal/domain"
)

// reviewsAPI kullanıcının onayını bekleyen MR'lardır. PUT /api/reviews {reviews} listenin tamamını yazar (hot-review takibi), POST /api/reviews/seen {url, sha}
// "Baktım" der (yalnız panel ve Mac uygulaması). Liste Meydan görüntüsüyle gelir.
func (s *Server) reviewsAPI(w http.ResponseWriter, r *http.Request, rest []string) {
	switch {
	case len(rest) == 0 && r.Method == http.MethodPut:
		var input struct {
			Reviews *[]domain.Review `json:"reviews"`
		}
		if !decode(w, r, &input) {
			return
		}
		if input.Reviews == nil {
			writeError(w, http.StatusBadRequest, "reviews gerekli; bekleyen yoksa boş liste ver")
			return
		}
		if err := s.manager.SaveReviews(r.Context(), *input.Reviews); err != nil {
			fail(w, err)
			return
		}
	case len(rest) == 1 && rest[0] == "seen" && r.Method == http.MethodPost:
		if !s.dashboardOnly(w, r) {
			return
		}
		var input struct {
			URL string `json:"url"`
			SHA string `json:"sha"`
		}
		if !decode(w, r, &input) {
			return
		}
		if err := s.manager.SeeReview(r.Context(), input.URL, input.SHA); err != nil {
			fail(w, err)
			return
		}
	case len(rest) == 0 || (len(rest) == 1 && rest[0] == "seen"):
		method(w)
		return
	default:
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
