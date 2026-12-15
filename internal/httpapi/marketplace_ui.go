package httpapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/agentshell/agentshell/internal/marketplace"
	"github.com/agentshell/agentshell/internal/store"
)

// Pazar yeri paneli için küçük okuma uçları: kaynaklar (yerel kök yollarıyla: yalnız panel), paketin kurulum özeti (servisler, imajlar, portlar, gereksinim durumu) ve bir örneğin
// oluşturduğu nesneler. Hiçbiri bir şey değiştirmez.

type objectView struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

// marketplaceUIAPI paneli ilgilendiren okuma uçlarını işler; yol bunlardan biri değilse false döner (çağıran diğer pazar yeri uçlarına geçer).
func (s *Server) marketplaceUIAPI(w http.ResponseWriter, r *http.Request, rest []string) bool {
	if source, name, suffix, ok := parsePackagePath(rest); ok && suffix != "" {
		if suffix == "sheet" {
			s.marketplaceSheet(w, r, source, name)
		} else {
			s.marketplaceIcon(w, r, source, name)
		}
		return true
	}
	switch {
	case len(rest) == 1 && rest[0] == "sources":
		s.marketplaceSources(w, r)
	case len(rest) == 2 && rest[0] == "sources" && rest[1] == "local":
		s.marketplaceLocalSources(w, r)
	case len(rest) == 2 && rest[0] == "sources":
		s.marketplaceSourceToggle(w, r, rest[1])
	case len(rest) == 3 && rest[0] == "instances" && rest[2] == "objects":
		s.marketplaceObjects(w, r, rest[1])
	default:
		return false
	}
	return true
}

// marketplaceSources GET /api/marketplace/sources (yalnız panel): kaynaklar, paket sayıları, yerel kök yolları ve uyarılar.
func (s *Server) marketplaceSources(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		method(w)
		return
	}
	if !s.dashboardOnly(w, r) {
		return
	}
	if s.market == nil {
		writeError(w, http.StatusServiceUnavailable, "pazar yeri yapılandırılmadı")
		return
	}
	count := func(source string) int {
		results, err := s.market.Search(r.Context(), "", marketplace.Filters{Source: source})
		if err != nil {
			return 0
		}
		return len(results)
	}
	warnings := []string{}
	if err := s.market.BuiltinError(); err != nil {
		warnings = append(warnings, "Yerleşik paketler yüklenemedi: "+err.Error())
	}
	roots := s.market.Roots(r.Context())
	if roots == nil {
		roots = []string{}
	}
	sources := []map[string]any{
		{"id": marketplace.SourceBuiltin, "label": "Yerleşik", "verified": true, "description": "AgentShell ile birlikte gelen tarifler.", "package_count": count(marketplace.SourceBuiltin), "roots": []string{}},
		{"id": marketplace.SourceLocal, "label": "Yerel", "verified": true, "description": "Bu makinedeki klasörlerden okunan paketler.", "package_count": count(marketplace.SourceLocal), "roots": roots, "added_roots": s.addedLocalRoots(r.Context())},
	}
	registries := []registryView{}
	if teams := s.market.Teams(); teams != nil {
		list, _ := teams.List(r.Context())
		for _, reg := range list {
			view := viewOfRegistry(reg)
			registries = append(registries, view)
			if reg.Name == "" {
				continue // henüz hiç çekilmedi: arama kaynağı değil, yalnız yönetim satırı
			}
			sources = append(sources, map[string]any{
				"id": view.Source, "label": "Ekip: " + reg.Name, "verified": true, "description": "Ekip kayıt defteri (git): " + reg.URL, "package_count": count(view.Source), "roots": []string{},
			})
		}
		warnings = append(warnings, teams.Warnings(r.Context(), true)...)
	}
	writeJSON(w, http.StatusOK, map[string]any{"sources": sources, "registries": registries, "warnings": warnings, "external": s.market.ExternalStates(r.Context())})
}

// marketplaceSourceToggle PUT /api/marketplace/sources/{dockerhub|mcpregistry} (yalnız panel): doğrulanmamış dış kaynağı açar ya da kapatır; gövde {enabled}. Kendiliğinden onay ayarı BU KAYNAKLAR
// İÇİN YOKTUR: gövdede auto_approve gelirse 400 döner (kurulum her zaman kullanıcıdan onay bekler).
func (s *Server) marketplaceSourceToggle(w http.ResponseWriter, r *http.Request, source string) {
	if r.Method != http.MethodPut {
		method(w)
		return
	}
	if !s.dashboardOnly(w, r) {
		return
	}
	if s.market == nil {
		writeError(w, http.StatusServiceUnavailable, "pazar yeri yapılandırılmadı")
		return
	}
	if !marketplace.IsExternalSource(source) {
		writeError(w, http.StatusNotFound, "yalnız dockerhub ve mcpregistry açılıp kapatılır")
		return
	}
	var body struct {
		Enabled     *bool `json:"enabled"`
		AutoApprove *bool `json:"auto_approve"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.AutoApprove != nil {
		writeError(w, http.StatusBadRequest, marketplace.ErrUnverifiedAutoApprove.Error())
		return
	}
	if body.Enabled == nil {
		writeError(w, http.StatusBadRequest, "enabled gerekli")
		return
	}
	if err := s.market.SetExternalEnabled(r.Context(), source, *body.Enabled); err != nil {
		fail(w, err)
		return
	}
	s.bus.Publish(marketplaceEvent("source.toggled", map[string]any{"id": source, "enabled": *body.Enabled}))
	writeJSON(w, http.StatusOK, map[string]any{"external": s.market.ExternalStates(r.Context())})
}

// marketplaceSheet GET /api/marketplace/packages/{kaynak}/{ad...}/sheet?version=&param=AD=değer: kurulum sayfası özeti (ajanlara da açık, yalnız okur). POST aynı yolu gövdeyle çağırır ({version, params}) ve yalnız
// panele açıktır: kurulum formunun değerleri (ör. Docker Hub ENV satırları) adres satırına/sorgu dizgisine HİÇ konmaz, günlüklere ve izlere gitmez. Gizli görünen ENV anahtarlarının değerleri özete girmez.
func (s *Server) marketplaceSheet(w http.ResponseWriter, r *http.Request, source, name string) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		method(w)
		return
	}
	if s.installs == nil {
		writeError(w, http.StatusServiceUnavailable, "pazar yeri kurulumu yapılandırılmadı")
		return
	}
	params := map[string]string{}
	version := r.URL.Query().Get("version")
	if r.Method == http.MethodPost {
		if !s.dashboardOnly(w, r) {
			return
		}
		var body struct {
			Version string            `json:"version"`
			Params  map[string]string `json:"params"`
		}
		if !decode(w, r, &body) {
			return
		}
		if len(body.Params) > maxSheetParams {
			writeError(w, http.StatusBadRequest, "en çok 50 param verilebilir")
			return
		}
		for key, value := range body.Params {
			if len(value) > maxSheetParamValue || len(key) > 128 {
				writeError(w, http.StatusBadRequest, "param değeri en çok 4 KiB olabilir")
				return
			}
		}
		version, params = body.Version, body.Params
		if params == nil {
			params = map[string]string{}
		}
	} else {
		// param=AD=değer: gizli olmayan parametre değerleri (komut/adres onayda neye çözüleceğini göstermek için).
		pairs := r.URL.Query()["param"]
		if len(pairs) > maxSheetParams {
			writeError(w, http.StatusBadRequest, "en çok 50 param verilebilir")
			return
		}
		for _, pair := range pairs {
			if len(pair) > maxSheetParamValue+128 {
				writeError(w, http.StatusBadRequest, "param değeri en çok 4 KiB olabilir")
				return
			}
			if key, value, ok := strings.Cut(pair, "="); ok {
				if len(value) > maxSheetParamValue || len(key) > 128 {
					writeError(w, http.StatusBadRequest, "param değeri en çok 4 KiB olabilir")
					return
				}
				params[key] = value
			}
		}
	}
	sheet, err := s.installs.SheetWith(r.Context(), source, name, version, params)
	if err != nil {
		s.marketplaceError(w, err)
		return
	}
	// Doğrulanmamış kaynağın bağlayıcı argümanları ve adres yolu üçüncü taraf metnidir: ajan görünümünde yalnız çalışma zamanı ve doğrulanmış kimlik/ana makine kalır.
	if !s.dashboardRequest(r) {
		sheet = sheet.AgentView()
	}
	writeJSON(w, http.StatusOK, sheet)
}

// marketplaceObjects GET /api/marketplace/instances/{id}/objects: örneğin oluşturduğu launcher, yığın, koleksiyon ve komutlar (adlarıyla).
func (s *Server) marketplaceObjects(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodGet {
		method(w)
		return
	}
	if s.installs == nil {
		writeError(w, http.StatusServiceUnavailable, "pazar yeri kurulumu yapılandırılmadı")
		return
	}
	objects, err := s.installs.Objects(r.Context(), id)
	if err != nil {
		s.marketplaceError(w, err)
		return
	}
	out := make([]objectView, 0, len(objects))
	for _, object := range objects {
		view := objectView{Kind: object.Kind, ID: object.ObjectID}
		switch object.Kind {
		case marketplace.ObjectLauncher, marketplace.ObjectCommand:
			if command, cmdErr := s.store.Command(r.Context(), object.ObjectID); cmdErr == nil {
				view.Name = command.Name
			}
		case marketplace.ObjectStack:
			if stack, stackErr := s.store.Stack(r.Context(), object.ObjectID); stackErr == nil {
				view.Name = stack.Name
			}
		case marketplace.ObjectCollection:
			if collection, colErr := s.store.Collection(r.Context(), object.ObjectID); colErr == nil {
				view.Name = collection.Name
			}
		}
		out = append(out, view)
	}
	writeJSON(w, http.StatusOK, map[string]any{"objects": out})
}

// Sheet ucunun param sınırları (uç ajanlara açıktır ve değerleri yanıta yansıtır).
const (
	maxSheetParams     = 50
	maxSheetParamValue = 4 << 10
)

// maxIconBytes paketin .svg simgesi için üst sınırdır.
const maxIconBytes = 256 << 10

// marketplaceIcon GET /api/marketplace/packages/{kaynak}/{yayıncı}/{ad}/icon?version=: paketin pakete göre göreli .svg simgesini verir. Panel onu yalnız <img> ile gösterir; yanıt komut
// dosyası çalıştıramaz (CSP, sandbox, nosniff), böylece pakete ait SVG sayfaya girmez. Sabit simge adları (database, cache...) panelin kendi simgeleridir; bu uç yalnız .svg yolu içindir.
func (s *Server) marketplaceIcon(w http.ResponseWriter, r *http.Request, source, name string) {
	if r.Method != http.MethodGet {
		method(w)
		return
	}
	if s.market == nil {
		writeError(w, http.StatusServiceUnavailable, "pazar yeri yapılandırılmadı")
		return
	}
	detail, err := s.market.Describe(r.Context(), name, source, r.URL.Query().Get("version"))
	if err != nil {
		s.marketplaceError(w, err)
		return
	}
	if detail.Manifest == nil || !strings.HasSuffix(strings.ToLower(detail.Icon), ".svg") {
		writeError(w, http.StatusNotFound, "paketin .svg simgesi yok")
		return
	}
	full, err := marketplace.ResolveInside(detail.Dir, detail.Icon)
	if err != nil {
		writeError(w, http.StatusNotFound, "simge okunamadı")
		return
	}
	file, err := os.Open(full)
	if err != nil {
		writeError(w, http.StatusNotFound, "simge okunamadı")
		return
	}
	defer file.Close()
	// Açılmış dosyadan en çok sınır+1 bayt okunur: dosya Stat ile okuma arasında büyüse de sınır aşılmaz.
	data, err := io.ReadAll(io.LimitReader(file, maxIconBytes+1))
	if err != nil || len(data) > maxIconBytes {
		writeError(w, http.StatusNotFound, "simge okunamadı")
		return
	}
	// Simge paketin özetine bağlıdır: özet değişmedikçe aynı kalır, kısa süre önbelleğe alınabilir.
	if detail.Digest != "" {
		etag := strconv.Quote(detail.Digest)
		w.Header().Set("ETag", etag)
		if r.Header.Get("If-None-Match") == etag {
			w.Header().Set("Cache-Control", "private, max-age=300")
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=300")
	_, _ = w.Write(data)
}

// addedLocalRoots kullanıcının Kaynaklar'dan eklediği yerel klasörlerdir (varsayılan ~/.agentshell/packages kaldırılamaz, burada yoktur).
func (s *Server) addedLocalRoots(ctx context.Context) []string {
	dirs := s.store.MarketplaceLocalDirs(ctx)
	if dirs == nil {
		return []string{}
	}
	return dirs
}

type localSourceBody struct {
	Path string `json:"path"`
}

// marketplaceLocalSources /api/marketplace/sources/local (yalnız panel): kullanıcının eklediği yerel paket klasörleri. GET listeler, POST {path} ekler, DELETE {path} kaldırır. Bu klasörler arama kaynağı OLUR ve
// yazım araçlarının (package_init, validate, test, pack) okuyup yazabileceği yolları tanımlar: bu yüzden ajanlar bu ucu hiçbir zaman çağıramaz (403) ve hiçbir ajan aracı yoktur.
func (s *Server) marketplaceLocalSources(w http.ResponseWriter, r *http.Request) {
	if !s.dashboardOnly(w, r) {
		return
	}
	if s.market == nil {
		writeError(w, http.StatusServiceUnavailable, "pazar yeri yapılandırılmadı")
		return
	}
	ctx := r.Context()
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{"roots": s.market.Roots(ctx), "added_roots": s.addedLocalRoots(ctx)})
	case http.MethodPost, http.MethodDelete:
		var body localSourceBody
		if !decode(w, r, &body) {
			return
		}
		dirs := s.addedLocalRoots(ctx)
		if r.Method == http.MethodPost {
			path, err := checkLocalSourcePath(body.Path, s.market.DataDir())
			if err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			for _, root := range s.market.Roots(ctx) {
				if canonicalPath(root) == canonicalPath(path) {
					writeError(w, http.StatusConflict, "Bu klasör zaten bir yerel kaynak")
					return
				}
			}
			dirs = append(dirs, path)
		} else {
			clean := filepath.Clean(strings.TrimSpace(body.Path))
			kept := make([]string, 0, len(dirs))
			found := false
			for _, dir := range dirs {
				if dir == clean {
					found = true
					continue
				}
				kept = append(kept, dir)
			}
			if !found {
				writeError(w, http.StatusNotFound, "Bu klasör eklenen yerel kaynaklar arasında yok")
				return
			}
			dirs = kept
		}
		if err := s.store.SetMarketplaceLocalDirs(ctx, dirs); err != nil {
			if errors.Is(err, store.ErrMarketplaceLocalDirs) {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			fail(w, err)
			return
		}
		s.bus.Publish(marketplaceEvent("source.local_changed", map[string]string{"id": marketplace.SourceLocal}))
		writeJSON(w, http.StatusOK, map[string]any{"roots": s.market.Roots(ctx), "added_roots": s.addedLocalRoots(ctx)})
	default:
		method(w)
	}
}

// checkLocalSourcePath eklenecek yerel kaynak klasörünü doğrular: mutlak, var olan bir klasör; kök dizin ("/") ve ev klasörünün kendisi (yazım araçları o kökün DOĞRUDAN altındaki her klasörü okur ve yazar)
// reddedilir. Temizlenmiş yolu (sembolik bağ çözülmeden, kullanıcının yazdığı biçimde) döner.
func checkLocalSourcePath(raw, dataDir string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || !filepath.IsAbs(raw) {
		return "", errors.New("Klasör yolu mutlak olmalı (örn. /Users/ad/paketler)")
	}
	path := filepath.Clean(raw)
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return "", errors.New("Klasör bulunamadı: yol var olan bir klasör olmalı")
	}
	real := canonicalPath(path)
	if real == string(filepath.Separator) || path == string(filepath.Separator) {
		return "", errors.New("Kök dizin ('/') yerel kaynak olamaz")
	}
	if home, homeErr := os.UserHomeDir(); homeErr == nil && home != "" && (canonicalPath(home) == real || filepath.Clean(home) == path) {
		return "", errors.New("Ev klasörünün kendisi yerel kaynak olamaz; paketlerin durduğu bir alt klasör ekle")
	}
	// Veri klasörü (örnek .env dosyaları ve veritabanı orada): onu ya da içindeki bir klasörü kapsayan kök de, onun içinde kalan kök de reddedilir.
	if dataDir != "" {
		data := canonicalPath(dataDir)
		if real == data || strings.HasPrefix(data, real+string(filepath.Separator)) || strings.HasPrefix(real, data+string(filepath.Separator)) {
			return "", errors.New("AgentShell veri klasörünü kapsayan ya da onun içinde kalan bir klasör yerel kaynak olamaz (örnek gizli dosyaları orada durur)")
		}
	}
	return path, nil
}
