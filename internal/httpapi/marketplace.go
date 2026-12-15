package httpapi

import (
	"errors"
	"net/http"
	"strings"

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
	case rest[0] == "packages":
		if source, name, suffix, ok := parsePackagePath(rest); ok && suffix == "" {
			s.marketplaceDescribe(w, r, source, name)
			return
		}
		writeError(w, http.StatusNotFound, "not found")
	default:
		writeError(w, http.StatusNotFound, "not found")
	}
}

// parsePackagePath /packages/{kaynak}/{ad...}[/sheet|/icon] yolunu ayırır: doğrulanmış kaynaklarda paket adı iki parçalı (yayıncı/ad), doğrulanmamış dış kaynaklarda (dockerhub, mcpregistry) üç parçalıdır
// (dockerhub/<ad alanı>/<imaj>, mcpregistry/<alan adı>/<sunucu>). Parça sayısı kaynağa göre belli olduğu için "sheet" ya da "icon" adlı bir imaj yol ekiyle karışmaz.
func parsePackagePath(rest []string) (source, name, suffix string, ok bool) {
	if len(rest) < 4 || rest[0] != "packages" {
		return "", "", "", false
	}
	source = rest[1]
	parts := 2
	if marketplace.IsExternalSource(source) {
		parts = 3
	}
	switch len(rest) {
	case 2 + parts:
		return source, strings.Join(rest[2:], "/"), "", true
	case 3 + parts:
		if last := rest[len(rest)-1]; last == "sheet" || last == "icon" {
			return source, strings.Join(rest[2:len(rest)-1], "/"), last, true
		}
	}
	return "", "", "", false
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
	case source == "", source == marketplace.SourceBuiltin, source == marketplace.SourceLocal, marketplace.IsTeamSource(source), marketplace.IsExternalSource(source):
	default:
		writeError(w, http.StatusBadRequest, "source builtin, local, team:tr_<id>, dockerhub ya da mcpregistry olmalı")
		return
	}
	// Doğrulanmamış dış kaynaklar (Docker Hub, MCP Registry) yalnız açıksa ve sorgu doluysa aranır; başarısız olanlar aramayı bozmaz ve SABİT bir iletiyle unverified_errors'a yazılır.
	outcome, err := s.market.SearchAll(r.Context(), query.Get("q"), marketplace.Filters{Type: query.Get("type"), Source: query.Get("source")})
	if err != nil {
		fail(w, err)
		return
	}
	results := outcome.Results
	if results == nil {
		results = []marketplace.Result{}
	}
	// Doğrulanmamış kaynakların metinleri üçüncü tarafındır: ajanlar açıklama, başlık ve yayıncıyı hiç görmez (panel düz metin olarak görür).
	if !s.dashboardRequest(r) {
		redacted := make([]marketplace.Result, len(results))
		for i, item := range results {
			redacted[i] = item.AgentView()
		}
		results = redacted
	}
	// Yerleşik tarifler hazırlanamadıysa (ör. önbellek klasörü yazılamıyor) arama yerel kaynaklarla sürer; neden uyarı olarak görünür.
	warnings := []string{}
	if builtinErr := s.market.BuiltinError(); builtinErr != nil {
		warnings = append(warnings, "Yerleşik paketler yüklenemedi: "+builtinErr.Error())
	}
	// Çekilemeyen ekip kayıt defterleri (son iyi önbellekle aramaya devam edilir) arama uyarısıdır.
	warnings = append(warnings, s.market.TeamWarnings(r.Context())...)
	writeJSON(w, http.StatusOK, map[string]any{"packages": results, "warnings": warnings, "unverified_errors": outcome.UnverifiedErrors})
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
	case errors.Is(err, marketplace.ErrSourceDisabled):
		writeError(w, http.StatusConflict, err.Error())
	case err != nil:
		fail(w, err)
	default:
		if !s.dashboardRequest(r) {
			detail = detail.AgentView()
		}
		writeJSON(w, http.StatusOK, detail)
	}
}
