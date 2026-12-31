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
	var input struct {
		domain.Watcher
		// Steps nöbetçinin kendi adımları ve varsayılan modelleridir; kullanıcı bunları Akışlar sayfasında değiştirir.
		Steps []domain.FlowStep `json:"steps"`
		// Private adımların özel yazışma okuduğudur: ajan bu adımların görevini kendi başına değiştiremez.
		Private bool `json:"private"`
		// When ve Result Akışlar sayfasında şeridin iki ucunda yazar: ne zaman bakar, sonuç nereye gider.
		When   string `json:"when"`
		Result string `json:"result"`
	}
	if !decode(w, r, &input) {
		return
	}
	if err := s.manager.SaveWatcher(input.Watcher); err != nil {
		fail(w, err)
		return
	}
	if len(input.Steps) > 0 { // satır yazıldıktan sonra: adım kaydı düşse de nöbetçi panelde görünür
		if err := s.manager.RegisterFlow(r.Context(), domain.Flow{Name: input.Name, Title: input.Title, When: input.When, Result: input.Result, Private: input.Private, Steps: input.Steps}); err != nil {
			fail(w, err)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}
