package httpapi

import (
	"errors"
	"net/http"

	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/marketplace"
)

// Ekip kayıt defterleri (git) uçları: HEPSİ yalnız panel içindir (ajanlar için 403): kayıt defteri ekleme, kaldırma, yenileme ve kendiliğinden onay ayarı kullanıcının kararıdır.
// Hiçbir ajan aracı bunları çağırmaz.

// registryView bir kayıt defterinin panel görünümüdür.
type registryView struct {
	domain.TeamRegistry
	// Source arama ve kurulumda kullanılan kaynak kimliğidir ("team:<kayıt defteri kimliği>"; ad değişse de sabit); ilk başarılı çekmeye dek boştur.
	Source string `json:"source"`
}

func viewOfRegistry(reg domain.TeamRegistry) registryView {
	view := registryView{TeamRegistry: reg}
	if reg.Name != "" {
		view.Source = marketplace.TeamSourceID(reg.ID)
	}
	return view
}

type registryBody struct {
	URL         string `json:"url"`
	Ref         string `json:"ref"`
	Auth        string `json:"auth"`
	AutoApprove *bool  `json:"auto_approve"`
}

// marketplaceRegistriesAPI /api/marketplace/registries[/...]: yol bunlardan biri değilse false döner.
func (s *Server) marketplaceRegistriesAPI(w http.ResponseWriter, r *http.Request, rest []string) bool {
	if len(rest) == 0 || rest[0] != "registries" {
		return false
	}
	if !s.dashboardOnly(w, r) {
		return true
	}
	// Doğrulanmamış dış kaynaklar (dockerhub, mcpregistry) için kendiliğinden onay ayarı yoktur: ekip kayıt defterleri yapılandırılmış olsun olmasın 400.
	if len(rest) == 3 && rest[2] == "settings" && r.Method == http.MethodPut && marketplace.IsExternalSource(rest[1]) {
		writeError(w, http.StatusBadRequest, marketplace.ErrUnverifiedAutoApprove.Error())
		return true
	}
	if s.market == nil || s.market.Teams() == nil {
		writeError(w, http.StatusServiceUnavailable, "ekip kayıt defterleri yapılandırılmadı")
		return true
	}
	teams := s.market.Teams()
	switch {
	case len(rest) == 1 && r.Method == http.MethodGet:
		list, err := teams.List(r.Context())
		if err != nil {
			fail(w, err)
			return true
		}
		views := make([]registryView, 0, len(list))
		for _, reg := range list {
			views = append(views, viewOfRegistry(reg))
		}
		writeJSON(w, http.StatusOK, map[string]any{"registries": views})
	case len(rest) == 1 && r.Method == http.MethodPost:
		var body registryBody
		if !decode(w, r, &body) {
			return true
		}
		reg, err := teams.Add(r.Context(), marketplace.AddInput{URL: body.URL, Ref: body.Ref, Auth: body.Auth})
		if err != nil {
			s.registryError(w, err)
			return true
		}
		s.bus.Publish(marketplaceEvent("registry.added", map[string]string{"id": reg.ID, "status": reg.Status}))
		writeJSON(w, http.StatusCreated, viewOfRegistry(reg))
	case len(rest) == 2 && rest[1] == "preview" && r.Method == http.MethodPost:
		var body registryBody
		if !decode(w, r, &body) {
			return true
		}
		command, err := teams.Preview(body.URL, body.Ref, body.Auth)
		if err != nil {
			s.registryError(w, err)
			return true
		}
		writeJSON(w, http.StatusOK, map[string]any{"command": command})
	case len(rest) == 2 && r.Method == http.MethodDelete:
		if err := teams.Remove(r.Context(), rest[1]); err != nil {
			s.registryError(w, err)
			return true
		}
		s.bus.Publish(marketplaceEvent("registry.removed", map[string]string{"id": rest[1]}))
		writeJSON(w, http.StatusOK, map[string]any{"removed": rest[1]})
	case len(rest) == 3 && rest[2] == "refresh" && r.Method == http.MethodPost:
		reg, err := teams.Refresh(r.Context(), rest[1])
		if err != nil {
			s.registryError(w, err)
			return true
		}
		s.bus.Publish(marketplaceEvent("registry.refreshed", map[string]string{"id": reg.ID, "status": reg.Status}))
		writeJSON(w, http.StatusOK, viewOfRegistry(reg))
	case len(rest) == 3 && rest[2] == "settings" && r.Method == http.MethodPut:
		var body registryBody
		if !decode(w, r, &body) {
			return true
		}
		if body.AutoApprove == nil {
			writeError(w, http.StatusBadRequest, "auto_approve gerekli")
			return true
		}
		reg, err := teams.SetAutoApprove(r.Context(), rest[1], *body.AutoApprove)
		if err != nil {
			s.registryError(w, err)
			return true
		}
		writeJSON(w, http.StatusOK, viewOfRegistry(reg))
	default:
		writeError(w, http.StatusNotFound, "not found")
	}
	return true
}

// registryError kayıt defteri hatalarını durum koduna çevirir.
func (s *Server) registryError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, marketplace.ErrBadGitURL), errors.Is(err, marketplace.ErrBadGitRef), errors.Is(err, marketplace.ErrBadParameter):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, marketplace.ErrUnknownRegistry):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, marketplace.ErrGitUnusable):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, marketplace.ErrRegistryExists), errors.Is(err, marketplace.ErrRegistryBusy), errors.Is(err, marketplace.ErrTooManyRegistries):
		writeError(w, http.StatusConflict, err.Error())
	default:
		fail(w, err)
	}
}
