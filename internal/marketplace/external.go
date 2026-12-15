package marketplace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"gopkg.in/yaml.v3"
)

// Doğrulanmamış dış kaynaklar (M3.3): Docker Hub (ham imaj) ve MCP Registry (topluluk MCP sunucuları). İkisi de KAPALI başlar: kullanıcı Kaynaklar'da açmadıkça makineden hiçbir istek çıkmaz
// (arama metni makineden yalnız kaynak açıkken ve yalnız sorgu doluyken çıkar). Giden isteklerde yalnız sorgu metni ve paket koordinatları (ad, etiket) gider; User-Agent genel "AgentShell"dir.
// Bu kaynaklardan gelen paket HİÇBİR ZAMAN kendiliğinden onaylanmaz (kayıt defteri kendiliğinden onayı yalnız ekip kayıt defterleri içindir).

// Kaynak kimlikleri.
const (
	SourceDockerHub   = "dockerhub"
	SourceMCPRegistry = "mcpregistry"
)

var (
	dockerhubSource   = sourceInfo{SourceDockerHub, "Ham imaj (doğrulanmamış)", false, 3}
	mcpregistrySource = sourceInfo{SourceMCPRegistry, "Topluluk (doğrulanmamış)", false, 2}
)

// Sabit metinler (ajanlar yalnız bunları görür; ayrıntı yok).
const (
	// UnverifiedWarning doğrulanmamış bir paketin kurulum sayfasında gösterilen belirgin uyarıdır.
	UnverifiedWarning = "Doğrulanmamış kaynak: bu paketi AgentShell ya da ekibin denetlemedi. Ne çalışacağını aşağıda kontrol et."
	// LatestTagWarning yalnız latest etiketi olan imajlar için uyarıdır.
	LatestTagWarning        = "latest etiketi sabit değil"
	reasonUnsupportedServer = "Desteklenmeyen sunucu türü"
	reasonUnsupportedArgs   = "Desteklenmeyen argüman biçimi"
	dockerHubFetchError     = "Docker Hub'a ulaşılamadı; ham imaj sonuçları eksik olabilir"
	mcpRegistryFetchError   = "MCP Registry'ye ulaşılamadı; topluluk sonuçları eksik olabilir"
)

// maxExternalResults her kaynaktan dönen en çok sonuç sayısıdır.
const maxExternalResults = 10

// Hatalar.
var (
	// ErrSourceDisabled doğrulanmamış kaynağın Kaynaklar'da kapalı olduğunu söyler.
	ErrSourceDisabled = errors.New("bu kaynak kapalı: Kaynaklar sayfasından aç")
	// ErrUnsupportedRemote bir uzak MCP adresinin genel olmadığını (iç, yerel ya da özel adrese çözüldüğünü) söyler.
	ErrUnsupportedRemote = errors.New("Desteklenmeyen uzak adres")
	// ErrRemoteUnresolved uzak ana makinenin çözülememesidir (geçici): kurulum isteği bekler, güncelleme uygulanmaz; kullanıcı biraz sonra yeniden dener.
	ErrRemoteUnresolved = errors.New("uzak adres çözülemedi: biraz sonra yeniden dene")
	// ErrUnverifiedAutoApprove doğrulanmamış kaynaklarda kendiliğinden onay ayarının olmadığını söyler.
	ErrUnverifiedAutoApprove = errors.New("doğrulanmamış kaynaklarda kendiliğinden onay yoktur: kurulum her zaman kullanıcıdan onay bekler")
)

// SourceDisabledReason kaynağı kapalıyken onaylanamayan (ama düşmeyen) bekleyen isteğin görünür nedenidir.
const SourceDisabledReason = "Kaynak kapalı; Kaynaklar'dan açın"

// IsExternalSource kaynak kimliğinin doğrulanmamış bir dış kaynağa (dockerhub, mcpregistry) ait olup olmadığını söyler.
func IsExternalSource(source string) bool {
	return source == SourceDockerHub || source == SourceMCPRegistry
}

// ExternalSources dış kaynakların kimlikleridir (sıra: arama sonuçlarındaki sıra).
func ExternalSources() []string { return []string{SourceMCPRegistry, SourceDockerHub} }

// externalSourceOfName bir paket adından dış kaynağı çıkarır (dockerhub/..., mcpregistry/...).
func externalSourceOfName(name string) string {
	switch {
	case strings.HasPrefix(name, SourceDockerHub+"/"):
		return SourceDockerHub
	case strings.HasPrefix(name, SourceMCPRegistry+"/"):
		return SourceMCPRegistry
	}
	return ""
}

func externalSourceInfo(id string) sourceInfo {
	if id == SourceMCPRegistry {
		return mcpregistrySource
	}
	return dockerhubSource
}

// ExternalSettings dış kaynakların açık/kapalı ayarının kalıcı deposudur (store.Store uygular). Hiç yazılmamışsa her kaynak kapalıdır.
type ExternalSettings interface {
	ExternalSources(ctx context.Context) map[string]bool
	SetExternalSource(ctx context.Context, source string, enabled bool) error
}

// ExternalConfig dış kaynakların ayarlarıdır. Taban adresler yalnız testler içindir (kullanıcı ayarı değil).
type ExternalConfig struct {
	Settings       ExternalSettings
	DockerHubURL   string
	MCPRegistryURL string
	Client         *http.Client
	// Timeout kaynak başına istek süresidir (varsayılan 3 sn); CacheTTL arama ve etiket önbelleği süresidir (varsayılan 10 dk).
	Timeout  time.Duration
	CacheTTL time.Duration
	Now      func() time.Time
}

// ExternalState bir dış kaynağın panelde gösterilen durumudur.
type ExternalState struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Enabled     bool   `json:"enabled"`
	Description string `json:"description"`
	// ToggleLabel Kaynaklar'daki anahtarın metnidir.
	ToggleLabel string `json:"toggle_label"`
}

// UnverifiedError doğrulanmamış bir kaynağın aramada başarısız olduğunu söyler (arama yine de sürer). Message sabit Türkçe metindir.
type UnverifiedError struct {
	Source  string `json:"source"`
	Message string `json:"message"`
}

// SearchOutcome aramanın sonucudur: önce doğrulanmış kaynaklar, sonra mcpregistry, sonra dockerhub; başarısız doğrulanmamış kaynaklar UnverifiedErrors'ta.
type SearchOutcome struct {
	Results          []Result          `json:"packages"`
	UnverifiedErrors []UnverifiedError `json:"unverified_errors"`
}

type cachedResults struct {
	at      time.Time
	results []Result
}

type cachedText struct {
	at   time.Time
	text string
}

type flight struct {
	done    chan struct{}
	results []Result
	err     error
	// aborted öncüsünün işini bitiremediğini söyler (bağlamı iptal oldu ya da panik etti): bekleyenler öncünün hatasını almaz, yeniden dener (biri yeni öncü olur).
	aborted bool
}

// Önbellek ve sıklık sınırları: her önbellek en çok 200 girdi tutar (süresi dolanlar ve en eskiler atılır); kaynak başına dakikada en çok 30 giden istek atılır, aşılırsa önbellekteki sonuç ya da sabit hata metni döner.
const (
	maxCacheEntries    = 200
	requestsPerMinute  = 30
	rateWindow         = time.Minute
	staleCacheLifetime = 2 // girdiler TTL'nin bu katı kadar tutulur (sıklık sınırı aşılınca bayat sonuç verilebilsin)
)

// errRateLimited kaynak başına dakikalık istek sınırının aşıldığını söyler (kaynağa istek atılmaz).
var errRateLimited = errors.New("istek sınırı aşıldı")

type cachedTags struct {
	at   time.Time
	tags []hubTag
}

// externals dış kaynakların durumudur: istemci, önbellekler ve oluşturulan paket klasörleri.
type externals struct {
	cfg      ExternalConfig
	cacheDir string

	mu       sync.Mutex
	searches map[string]cachedResults
	tags     map[string]cachedTags
	// descriptions Docker Hub kısa açıklamalarıdır (arama sonucundan; ayrıntı isteğinde ek istek atılmaz).
	descriptions map[string]cachedText
	// flights aynı kaynak ve sorgu için sürmekte olan aramalardır (tekil uçuş: eşzamanlı aynı arama tek istek atar).
	flights map[string]*flight
	// limits kaynak başına son bir dakikadaki giden istek zamanlarıdır (dakikada 30 istek sınırı).
	limits map[string][]time.Time
	// servers MCP Registry sunucuları (arama ya da ayrıntı yanıtından), ad -> önbellek.
	servers map[string]cachedServer
	// failed ayrıntı/etiket isteklerinin son başarısızlık zamanlarıdır: kaynak erişilemezken güncelleme denetimi her okumada 3 sn beklemesin (arama başarısızlıkları önbelleğe alınmaz).
	failed map[string]time.Time
}

// failureBackoff başarısız bir ayrıntı isteğinin yeniden denenmeden önce beklenen süresidir.
const failureBackoff = time.Minute

// recentlyFailed anahtarın son bir dakikada başarısız olup olmadığını söyler.
func (e *externals) recentlyFailed(key string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	at, ok := e.failed[key]
	return ok && e.cfg.Now().Sub(at) < failureBackoff
}

func (e *externals) markFailed(key string, failed bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if failed {
		e.failed[key] = e.cfg.Now()
	} else {
		delete(e.failed, key)
	}
}

type cachedServer struct {
	at     time.Time
	server jsonObj
}

func newExternals(cfg ExternalConfig, cacheDir string) *externals {
	if cfg.DockerHubURL == "" {
		cfg.DockerHubURL = "https://hub.docker.com"
	}
	if cfg.MCPRegistryURL == "" {
		cfg.MCPRegistryURL = "https://registry.modelcontextprotocol.io"
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 3 * time.Second
	}
	if cfg.CacheTTL <= 0 {
		cfg.CacheTTL = 10 * time.Minute
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Client == nil {
		cfg.Client = &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 || req.URL.Host != via[0].URL.Host {
				return http.ErrUseLastResponse
			}
			return nil
		}}
	}
	return &externals{cfg: cfg, cacheDir: filepath.Join(cacheDir, "external"), searches: map[string]cachedResults{}, tags: map[string]cachedTags{}, descriptions: map[string]cachedText{}, servers: map[string]cachedServer{}, failed: map[string]time.Time{}, flights: map[string]*flight{}, limits: map[string][]time.Time{}}
}

// enabled kaynağın açık olup olmadığını söyler (ayar yazılmamışsa kapalı).
func (e *externals) enabled(ctx context.Context, source string) bool {
	if e == nil || e.cfg.Settings == nil {
		return false
	}
	return e.cfg.Settings.ExternalSources(ctx)[source]
}

func (e *externals) fresh(at time.Time) bool { return e.cfg.Now().Sub(at) < e.cfg.CacheTTL }

// getJSON bir dış servise tek bir GET isteği atar: genel User-Agent, kaynak başına zaman aşımı, yanıt gövdesi en çok 4 MiB. Hata metni sabittir (yanıt gövdesi hataya karışmaz).
func (e *externals) getJSON(ctx context.Context, source, base, path string, query url.Values, into any) error {
	if !e.allow(source) {
		return errRateLimited
	}
	ctx, cancel := context.WithTimeout(ctx, e.cfg.Timeout)
	defer cancel()
	target := strings.TrimRight(base, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "AgentShell")
	req.Header.Set("Accept", "application/json")
	resp, err := e.cfg.Client.Do(req)
	if err != nil {
		return errors.New("istek başarısız")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return errors.New("yanıt okunamadı")
	}
	if err = json.Unmarshal(data, into); err != nil {
		return errors.New("yanıt çözülemedi")
	}
	return nil
}

// allow kaynak için bir giden isteğe izin verilip verilmediğini söyler ve izin verildiyse sayar (kayan pencere: dakikada 30).
func (e *externals) allow(source string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := e.cfg.Now()
	recent := e.limits[source][:0]
	for _, at := range e.limits[source] {
		if now.Sub(at) < rateWindow {
			recent = append(recent, at)
		}
	}
	if len(recent) >= requestsPerMinute {
		e.limits[source] = recent
		return false
	}
	e.limits[source] = append(recent, now)
	return true
}

// trimTimed bir önbellek haritasını sınırlar: cutoff'tan eski girdiler atılır, en çok maxCacheEntries girdi kalır (en eski atılır).
func trimTimed[V any](m map[string]V, at func(V) time.Time, cutoff time.Time) {
	for key, value := range m {
		if at(value).Before(cutoff) {
			delete(m, key)
		}
	}
	for len(m) > maxCacheEntries {
		oldestKey, oldestAt := "", time.Time{}
		for key, value := range m {
			if oldestKey == "" || at(value).Before(oldestAt) {
				oldestKey, oldestAt = key, at(value)
			}
		}
		delete(m, oldestKey)
	}
}

// trimLocked önbellekleri sınırlar: TTL'nin iki katından eski girdiler atılır, her harita en çok 200 girdi tutar. e.mu tutulurken çağrılır.
func (e *externals) trimLocked() {
	cutoff := e.cfg.Now().Add(-staleCacheLifetime * e.cfg.CacheTTL)
	trimTimed(e.searches, func(v cachedResults) time.Time { return v.at }, cutoff)
	trimTimed(e.tags, func(v cachedTags) time.Time { return v.at }, cutoff)
	trimTimed(e.servers, func(v cachedServer) time.Time { return v.at }, cutoff)
	trimTimed(e.descriptions, func(v cachedText) time.Time { return v.at }, cutoff)
	trimTimed(e.failed, func(v time.Time) time.Time { return v }, e.cfg.Now().Add(-failureBackoff))
}

// plainText güvenilmeyen bir metni düz metne indirger: denetim karakterleri atılır, boşluklar tek boşluk olur, en çok max karakter (rune) kalır.
func plainText(text string, max int) string {
	var b strings.Builder
	space := false
	for _, r := range text {
		switch {
		case unicode.IsSpace(r):
			space = true
		case unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '\u2028' || r == '\u2029':
		default:
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			space = false
			b.WriteRune(r)
		}
	}
	out := b.String()
	if runes := []rune(out); len(runes) > max {
		out = strings.TrimSpace(string(runes[:max-1])) + "…"
	}
	return out
}

// search bir dış kaynakta sorguyu arar (önbellekli, tekil uçuşlu). Çağıran kaynağın açık ve sorgunun dolu olduğunu zaten denetlemiştir. Sıklık sınırı aşılmışsa önbellekteki (bayat olsa da) sonuç, o da yoksa
// sabit hata metni döner; kaynağa istek atılmaz. Öncü iptal olursa ya da panik ederse bekleyenler hata almaz: yeniden dener, biri yeni öncü olur.
func (e *externals) search(ctx context.Context, source, query string) ([]Result, error) {
	key := source + "|" + query
	for {
		e.mu.Lock()
		cached, ok := e.searches[key]
		if ok && e.fresh(cached.at) {
			e.mu.Unlock()
			return append([]Result(nil), cached.results...), nil
		}
		if pending, running := e.flights[key]; running {
			e.mu.Unlock()
			select {
			case <-pending.done:
				if pending.aborted {
					continue
				}
				return append([]Result(nil), pending.results...), pending.err
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		current := &flight{done: make(chan struct{})}
		e.flights[key] = current
		e.mu.Unlock()
		return e.lead(ctx, source, query, key, current, cached, ok)
	}
}

// lead tekil uçuşun öncüsüdür: aramayı yapar; sonuç ne olursa olsun (panik dahil) uçuşu defer ile kapatır, böylece hiçbir anahtar sonsuza dek asılı kalmaz.
func (e *externals) lead(ctx context.Context, source, query, key string, current *flight, cached cachedResults, hasCached bool) ([]Result, error) {
	completed, stale := false, false
	var results []Result
	var err error
	defer func() {
		e.mu.Lock()
		// Öncünün kendi bağlamı iptal olduysa sonuç ona özgüdür (bekleyenlere verilmez); önbelleğe de yazılmaz.
		current.aborted = !completed || ctx.Err() != nil
		if completed && err == nil && !stale && !current.aborted {
			e.searches[key] = cachedResults{at: e.cfg.Now(), results: results}
		}
		e.trimLocked()
		current.results, current.err = results, err
		delete(e.flights, key)
		e.mu.Unlock()
		close(current.done)
	}()
	switch source {
	case SourceDockerHub:
		results, err = e.dockerSearch(ctx, query)
	case SourceMCPRegistry:
		results, err = e.mcpSearch(ctx, query)
	}
	if errors.Is(err, errRateLimited) && hasCached {
		// Bayat ama önbellekte: istek sınırı aşıldığında bu verilir (önbelleğin zamanı tazelenmez).
		results, err, stale = cached.results, nil, true
	}
	completed = true
	if err != nil {
		return nil, err
	}
	return append([]Result(nil), results...), nil
}

// materialise bir paketin dosyalarını önbellek klasörüne yazar (içerik özetinden türeyen ad: aynı içerik aynı klasör) ve klasör yolunu döner. Yazma önce geçici klasöre yapılır, sonra yeniden adlandırılır.
func (e *externals) materialise(source string, files map[string][]byte) (string, error) {
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	hash := sha256.New()
	for _, name := range names {
		fmt.Fprintf(hash, "%s\x00%d\x00", name, len(files[name]))
		hash.Write(files[name])
	}
	root := filepath.Join(e.cacheDir, source)
	dir := filepath.Join(root, hex.EncodeToString(hash.Sum(nil))[:24])
	if info, err := os.Stat(dir); err == nil && info.IsDir() {
		now := e.cfg.Now()
		_ = os.Chtimes(dir, now, now)
		return dir, nil
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", fmt.Errorf("önbellek klasörü oluşturulamadı: %v", causeOf(err))
	}
	e.prune(root)
	tmp, err := os.MkdirTemp(root, ".yeni-")
	if err != nil {
		return "", fmt.Errorf("önbellek klasörü oluşturulamadı: %v", causeOf(err))
	}
	for _, name := range names {
		if err = os.WriteFile(filepath.Join(tmp, name), files[name], 0o600); err != nil {
			_ = os.RemoveAll(tmp)
			return "", fmt.Errorf("paket yazılamadı: %v", causeOf(err))
		}
	}
	if err = os.Rename(tmp, dir); err != nil {
		_ = os.RemoveAll(tmp)
		if info, statErr := os.Stat(dir); statErr == nil && info.IsDir() {
			return dir, nil // eşzamanlı aynı içerik
		}
		return "", fmt.Errorf("paket yazılamadı: %v", causeOf(err))
	}
	return dir, nil
}

// prune bir saatten eski oluşturulmuş paket klasörlerini siler (kurulu örnekler kendi kopyalarını taşır; bekleyen istek onayda yeniden üretilir).
func (e *externals) prune(root string) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	cutoff := e.cfg.Now().Add(-time.Hour)
	for _, entry := range entries {
		if info, infoErr := entry.Info(); infoErr == nil && info.ModTime().Before(cutoff) {
			_ = os.RemoveAll(filepath.Join(root, entry.Name()))
		}
	}
}

// yamlOf bir bildirimi YAML olarak yazar (alanlar alfabetik; içerik deterministiktir).
func yamlOf(pkg *Package) ([]byte, error) {
	encoded, err := json.Marshal(pkg)
	if err != nil {
		return nil, err
	}
	var generic map[string]any
	if err = json.Unmarshal(encoded, &generic); err != nil {
		return nil, err
	}
	return yaml.Marshal(generic)
}

// finishDetail oluşturulan paket klasörünü okur (doğrulama dahil) ve doğrulanmamış kaynak bilgisiyle ayrıntıya çevirir.
func (e *externals) finishDetail(source, name, dir string) Detail {
	detail := resolve(entry{source: externalSourceInfo(source), dir: dir, name: name})
	detail.Warnings = append(detail.Warnings, UnverifiedWarning)
	return detail
}

// ----- Registry entegrasyonu -----

// ExternalStates dış kaynakların panel durumlarıdır (Kaynaklar sayfası).
func (r *Registry) ExternalStates(ctx context.Context) []ExternalState {
	out := []ExternalState{
		{ID: SourceDockerHub, Label: dockerhubSource.Label, ToggleLabel: "Docker Hub'da ara", Description: "Küratörlü tarif yoksa Docker Hub'daki ham imajları arar ve bir uygulama paketine çevirir. Arama metni Docker Hub'a gönderilir."},
		{ID: SourceMCPRegistry, Label: mcpregistrySource.Label, ToggleLabel: "MCP Registry'de ara", Description: "Herkese açık MCP Registry'deki topluluk MCP sunucularını arar. Arama metni MCP Registry'ye gönderilir."},
	}
	for i := range out {
		out[i].Enabled = r.externals.enabled(ctx, out[i].ID)
	}
	return out
}

// SetExternalEnabled bir dış kaynağı açar ya da kapatır. Kendiliğinden onay diye bir ayar yoktur.
func (r *Registry) SetExternalEnabled(ctx context.Context, source string, enabled bool) error {
	if !IsExternalSource(source) {
		return ErrNotFound{Name: source}
	}
	if r.cfg.External.Settings == nil {
		return errors.New("dış kaynak ayarları yapılandırılmadı")
	}
	return r.cfg.External.Settings.SetExternalSource(ctx, source, enabled)
}

// SearchAll Search gibidir ama doğrulanmamış dış kaynakları da (açıksa ve sorgu doluysa) sonuna ekler: önce doğrulanmış sonuçlar, sonra mcpregistry, sonra dockerhub; her kaynaktan en çok 10.
// Başarısız ya da zaman aşımına uğrayan kaynak aramayı bozmaz; sabit Türkçe iletiyle UnverifiedErrors'a yazılır.
func (r *Registry) SearchAll(ctx context.Context, query string, filters Filters) (SearchOutcome, error) {
	outcome := SearchOutcome{UnverifiedErrors: []UnverifiedError{}}
	if filters.Source == "" || !IsExternalSource(filters.Source) {
		verified, err := r.Search(ctx, query, filters)
		if err != nil {
			return outcome, err
		}
		outcome.Results = verified
	}
	text := strings.TrimSpace(query)
	if text == "" || (filters.Source != "" && !IsExternalSource(filters.Source)) {
		return outcome, nil
	}
	if runes := []rune(text); len(runes) > 200 {
		text = string(runes[:200])
	}
	type sourceOutcome struct {
		results []Result
		err     error
		ran     bool
	}
	sources := ExternalSources()
	outcomes := make([]sourceOutcome, len(sources))
	var wg sync.WaitGroup
	for i, source := range sources {
		if (filters.Source != "" && filters.Source != source) || !r.externals.enabled(ctx, source) {
			continue
		}
		if filters.Type != "" && ((source == SourceDockerHub && filters.Type != CapApp) || (source == SourceMCPRegistry && filters.Type != CapMCP)) {
			continue
		}
		wg.Add(1)
		go func(i int, source string) {
			defer wg.Done()
			results, err := r.externals.search(ctx, source, text)
			outcomes[i] = sourceOutcome{results: results, err: err, ran: true}
		}(i, source)
	}
	wg.Wait()
	for i, source := range sources {
		if !outcomes[i].ran {
			continue
		}
		if outcomes[i].err != nil {
			message := dockerHubFetchError
			if source == SourceMCPRegistry {
				message = mcpRegistryFetchError
			}
			outcome.UnverifiedErrors = append(outcome.UnverifiedErrors, UnverifiedError{Source: source, Message: message})
			continue
		}
		outcome.Results = append(outcome.Results, outcomes[i].results...)
	}
	return outcome, nil
}

// externalDescribe dış kaynak paketinin ayrıntısını verir (kaynak kapalıysa ErrSourceDisabled; hiçbir istek atılmaz).
func (r *Registry) externalDescribe(ctx context.Context, name, source, version string, params map[string]string) (Detail, error) {
	if !r.externals.enabled(ctx, source) {
		return Detail{}, ErrSourceDisabled
	}
	if externalSourceOfName(name) != source {
		return Detail{}, ErrNotFound{Name: name, Source: source, Version: version}
	}
	switch source {
	case SourceDockerHub:
		return r.externals.dockerDescribe(ctx, name, version, params)
	}
	return r.externals.mcpDescribe(ctx, name, version)
}

// updateCandidate kurulu bir dış kaynak örneği için güncelleme adayını (önbellekten ya da yeni istekle; kaynak kapalıysa hiç istek atmadan) verir. Docker Hub'da aynı etiket ve örneğin parametreleri
// (yeni özet "aynı sürüm, içerik değişmiş" olur), MCP Registry'de en yeni sürüm sorulur. Bulunamazsa ok false döner.
func (r *Registry) updateCandidate(ctx context.Context, instanceSource, name, version string, params map[string]string) (Detail, bool) {
	if !IsExternalSource(instanceSource) || !r.externals.enabled(ctx, instanceSource) {
		return Detail{}, false
	}
	var detail Detail
	var err error
	switch instanceSource {
	case SourceDockerHub:
		detail, err = r.externals.dockerDescribe(ctx, name, version, params)
	default:
		detail, err = r.externals.mcpDescribe(ctx, name, "")
	}
	if err != nil || detail.Manifest == nil {
		return Detail{}, false
	}
	return detail, true
}
