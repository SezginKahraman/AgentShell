package httpapi

import (
	"errors"
	"net/http"

	"github.com/agentshell/agentshell/internal/marketplace"
)

// WithMarketplace pazar yeri kaynaklarını /api/marketplace/packages uçlarına bağlar; verilmezse bu uçlar 503 döner (şema ucu her zaman çalışır).
func WithMarketplace(registry *marketplace.Registry) Option {
	return func(server *Server) { server.market = registry }
}

// marketplaceAPI /api/marketplace altındaki uçlardır. Okuma uçları (şema, paket arama ve ayrıntı) ajanlara da açıktır; paketi değiştiren uçlar yalnız panelden çağrılır.
func (s *Server) marketplaceAPI(w http.ResponseWriter, r *http.Request, rest []string) {
	switch {
	case len(rest) == 1 && rest[0] == "schema":
		s.marketplaceSchema(w, r)
	case len(rest) == 1 && rest[0] == "packages":
		s.marketplaceSearch(w, r)
	case len(rest) == 4 && rest[0] == "packages":
		s.marketplaceDescribe(w, r, rest[1], rest[2]+"/"+rest[3])
	default:
		writeError(w, http.StatusNotFound, "not found")
	}
}

// marketplaceSchema GET /api/marketplace/schema: paket bildiriminin (agentshell-package.yaml) gömülü JSON Schema'sı. Yazarlar ve yapay zekâları bunu doğrulama ve
// tamamlama için kullanır; doğrulayıcı aynı şemayı uygular.
func (s *Server) marketplaceSchema(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		method(w)
		return
	}
	w.Header().Set("Content-Type", "application/schema+json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(marketplace.SchemaJSON())
}

// marketplaceSearch GET /api/marketplace/packages?q=&type=&source=: kaynakları birleştirip arar (doğrulanmış kaynaklar önce). type app, mcp ya da catalog; source builtin ya da local.
func (s *Server) marketplaceSearch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		method(w)
		return
	}
	if s.market == nil {
		writeError(w, http.StatusServiceUnavailable, "pazar yeri yapılandırılmadı")
		return
	}
	query := r.URL.Query()
	switch query.Get("type") {
	case "", marketplace.CapApp, marketplace.CapMCP, marketplace.CapCatalog:
	default:
		writeError(w, http.StatusBadRequest, "type app, mcp ya da catalog olmalı")
		return
	}
	switch source := query.Get("source"); {
	case source == "", source == marketplace.SourceBuiltin, source == marketplace.SourceLocal, marketplace.IsTeamSource(source):
	default:
		writeError(w, http.StatusBadRequest, "source builtin, local ya da team:tr_<id> olmalı")
		return
	}
	results, err := s.market.Search(r.Context(), query.Get("q"), marketplace.Filters{Type: query.Get("type"), Source: query.Get("source")})
	if err != nil {
		fail(w, err)
		return
	}
	if results == nil {
		results = []marketplace.Result{}
	}
	// Yerleşik tarifler hazırlanamadıysa (ör. önbellek klasörü yazılamıyor) arama yerel kaynaklarla sürer; neden uyarı olarak görünür.
	warnings := []string{}
	if builtinErr := s.market.BuiltinError(); builtinErr != nil {
		warnings = append(warnings, "Yerleşik paketler yüklenemedi: "+builtinErr.Error())
	}
	// Çekilemeyen ekip kayıt defterleri (son iyi önbellekle aramaya devam edilir) arama uyarısıdır.
	warnings = append(warnings, s.market.TeamWarnings(r.Context())...)
	writeJSON(w, http.StatusOK, map[string]any{"packages": results, "warnings": warnings})
}

// marketplaceDescribe GET /api/marketplace/packages/{source}/{yayıncı}/{ad}?version=: paketin bildirimi, içerik özeti, kaynağı, güven rozeti ve doğrulama sorunları.
func (s *Server) marketplaceDescribe(w http.ResponseWriter, r *http.Request, source, name string) {
	if r.Method != http.MethodGet {
		method(w)
		return
	}
	if s.market == nil {
		writeError(w, http.StatusServiceUnavailable, "pazar yeri yapılandırılmadı")
		return
	}
	detail, err := s.market.Describe(r.Context(), name, source, r.URL.Query().Get("version"))
	var notFound marketplace.ErrNotFound
	switch {
	case errors.As(err, &notFound):
		writeError(w, http.StatusNotFound, err.Error())
	case err != nil:
		fail(w, err)
	default:
		writeJSON(w, http.StatusOK, detail)
	}
}
