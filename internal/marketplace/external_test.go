package marketplace

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

// Dış kaynak testleri (M3.3): gerçek ağ YOK. Docker Hub ve MCP Registry httptest sahtesidir; yük örnekleri gerçek yanıt biçimlerinden elle yazılmıştır, kişisel ad içermez.

const (
	digestRedis  = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
	digestRedis2 = "sha256:2222222222222222222222222222222222222222222222222222222222222222"
	digestLatest = "sha256:3333333333333333333333333333333333333333333333333333333333333333"
)

// fakeSettings bellek içi dış kaynak ayarıdır.
type fakeSettings struct {
	mu sync.Mutex
	on map[string]bool
}

func newFakeSettings(sources ...string) *fakeSettings {
	s := &fakeSettings{on: map[string]bool{}}
	for _, source := range sources {
		s.on[source] = true
	}
	return s
}

func (f *fakeSettings) ExternalSources(context.Context) map[string]bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]bool{}
	for k, v := range f.on {
		out[k] = v
	}
	return out
}

func (f *fakeSettings) SetExternalSource(_ context.Context, source string, enabled bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.on[source] = enabled
	return nil
}

// fakeHub Docker Hub sahtesidir: istek sayar; yanıtlar alanlardan gelir.
type fakeHub struct {
	server   *httptest.Server
	requests atomic.Int64
	mu       sync.Mutex
	search   string
	tags     map[string]string // "ns/repo" -> JSON
	status   int
	delay    time.Duration
	paths    []string
	agents   []string
}

func newFakeHub(t *testing.T) *fakeHub {
	hub := &fakeHub{tags: map[string]string{}}
	hub.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hub.requests.Add(1)
		hub.mu.Lock()
		status, delay, search := hub.status, hub.delay, hub.search
		hub.paths = append(hub.paths, r.URL.RequestURI())
		hub.agents = append(hub.agents, r.Header.Get("User-Agent"))
		hub.mu.Unlock()
		if delay > 0 {
			time.Sleep(delay)
		}
		if status != 0 {
			http.Error(w, "gizli sunucu ayrıntısı", status)
			return
		}
		switch {
		case strings.HasPrefix(r.URL.Path, "/v2/search/repositories/"):
			_, _ = w.Write([]byte(search))
		case strings.HasSuffix(r.URL.Path, "/tags"):
			key := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/v2/repositories/"), "/tags")
			hub.mu.Lock()
			body, ok := hub.tags[key]
			hub.mu.Unlock()
			if !ok {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write([]byte(body))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(hub.server.Close)
	return hub
}

func (h *fakeHub) setStatus(status int)      { h.mu.Lock(); h.status = status; h.mu.Unlock() }
func (h *fakeHub) setDelay(d time.Duration)  { h.mu.Lock(); h.delay = d; h.mu.Unlock() }
func (h *fakeHub) setTags(repo, body string) { h.mu.Lock(); h.tags[repo] = body; h.mu.Unlock() }
func (h *fakeHub) setSearch(body string)     { h.mu.Lock(); h.search = body; h.mu.Unlock() }
func (h *fakeHub) count() int                { return int(h.requests.Load()) }
func (h *fakeHub) lastPaths() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.paths...)
}
func (h *fakeHub) userAgents() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.agents...)
}

// hubSearchJSON üretilen bir Docker Hub arama yanıtıdır.
func hubSearchJSON(repos ...string) string {
	var items []string
	for i, repo := range repos {
		official := !strings.Contains(repo, "/")
		items = append(items, fmt.Sprintf(`{"repo_name":%q,"short_description":%q,"star_count":%d,"pull_count":%d,"repo_owner":"","is_automated":false,"is_official":%v}`,
			repo, "Bellek içi veri deposu <b>kalın</b> [bağlantı](https://kotu.example) "+repo, 100+i, 1000000*(i+1), official))
	}
	return fmt.Sprintf(`{"count":%d,"next":null,"previous":null,"results":[%s]}`, len(repos), strings.Join(items, ","))
}

func hubTagsJSON(pairs ...string) string {
	var items []string
	for i := 0; i+1 < len(pairs); i += 2 {
		items = append(items, fmt.Sprintf(`{"name":%q,"digest":%q,"last_updated":"2026-11-%02dT10:00:00Z","images":[{"architecture":"amd64","os":"linux","digest":"sha256:aaaa"}]}`, pairs[i], pairs[i+1], 28-i/2))
	}
	return fmt.Sprintf(`{"count":%d,"next":null,"previous":null,"results":[%s]}`, len(items), strings.Join(items, ","))
}

// fakeRegistry MCP Registry sahtesidir.
type fakeRegistry struct {
	server   *httptest.Server
	requests atomic.Int64
	mu       sync.Mutex
	body     string
	status   int
	delay    time.Duration
	queries  []string
}

func newFakeRegistry(t *testing.T) *fakeRegistry {
	reg := &fakeRegistry{}
	reg.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reg.requests.Add(1)
		reg.mu.Lock()
		body, status, delay := reg.body, reg.status, reg.delay
		reg.queries = append(reg.queries, r.URL.RawQuery)
		reg.mu.Unlock()
		if delay > 0 {
			time.Sleep(delay)
		}
		if status != 0 {
			http.Error(w, "gizli sunucu ayrıntısı", status)
			return
		}
		if r.URL.Path != "/v0/servers" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(reg.server.Close)
	return reg
}

func (r *fakeRegistry) setBody(body string)      { r.mu.Lock(); r.body = body; r.mu.Unlock() }
func (r *fakeRegistry) setStatus(status int)     { r.mu.Lock(); r.status = status; r.mu.Unlock() }
func (r *fakeRegistry) setDelay(d time.Duration) { r.mu.Lock(); r.delay = d; r.mu.Unlock() }
func (r *fakeRegistry) count() int               { return int(r.requests.Load()) }

// registryList sunucu nesnelerinden {"servers":[{"server":...}]} yanıtı üretir (güncel kayıt defteri biçimi).
func registryList(servers ...string) string {
	var items []string
	for _, server := range servers {
		items = append(items, fmt.Sprintf(`{"server":%s,"_meta":{"io.modelcontextprotocol.registry/official":{"status":"active"}}}`, server))
	}
	return fmt.Sprintf(`{"servers":[%s],"metadata":{"count":%d}}`, strings.Join(items, ","), len(items))
}

const (
	serverNPM = `{"$schema":"https://static.modelcontextprotocol.io/schemas/2025-10-17/server.schema.json","name":"io.example.tools/notes-server","description":"Not alma sunucusu","version":"1.4.2",
"packages":[{"registryType":"npm","identifier":"@example/notes-mcp","version":"1.4.2","transport":{"type":"stdio"},
"packageArguments":[{"type":"named","name":"--mode","value":"safe"},{"type":"positional","value":"{folder}","variables":{"folder":{"description":"Notların klasörü","default":"notes"}}}],
"environmentVariables":[{"name":"NOTES_API_TOKEN","description":"Erişim anahtarı","isRequired":true,"isSecret":true},{"name":"NOTES_REGION","description":"Bölge","default":"eu"}]}]}`
	serverPyPI = `{"name":"io.example.tools/pdf-server","description":"PDF okuyucu","version":"0.3.0","packages":[{"registryType":"pypi","identifier":"pdf-mcp","version":"0.3.0","transport":{"type":"stdio"}}]}`
	serverOCI  = `{"name":"io.example.tools/db-server","description":"Veritabanı","version":"2.0.1","packages":[{"registryType":"oci","identifier":"ghcr.io/example/db-mcp","version":"2.0.1","transport":{"type":"stdio"},
"environmentVariables":[{"name":"DB_PASSWORD","isRequired":true,"isSecret":true},{"name":"DB_NAME","default":"app"}]}]}`
	serverRemote = `{"name":"io.example.cloud/search-server","description":"Uzak arama","version":"3.1.0","remotes":[{"type":"streamable-http","url":"https://mcp.example.test/v1/mcp",
"headers":[{"name":"X-API-Key","description":"Anahtar","isRequired":true,"isSecret":true},{"name":"X-Tenant","value":"genel"}]}]}`
	serverSSE     = `{"name":"io.example.cloud/legacy-server","description":"Eski","version":"1.0.0","remotes":[{"type":"sse","url":"https://mcp.example.test/sse"}]}`
	serverUnknown = `{"name":"io.example.tools/nuget-server","description":"NuGet","version":"1.0.0","packages":[{"registryType":"nuget","identifier":"Example.Mcp","version":"1.0.0","transport":{"type":"stdio"}}]}`
	serverBadArg  = `{"name":"io.example.tools/args-server","description":"Argüman","version":"1.0.0","packages":[{"registryType":"npm","identifier":"args-mcp","version":"1.0.0","transport":{"type":"stdio"},
"packageArguments":[{"type":"positional","valueHint":"dosya_yolu","isRequired":true}]}]}`
)

// extHarness dış kaynakları açık/kapalı yapılabilen bir kayıt ve kurulum hizmeti kurar.
type extHarness struct {
	*harness
	hub      *fakeHub
	mcp      *fakeRegistry
	settings *fakeSettings
	now      *atomic.Int64
}

func newExtHarness(t *testing.T, enabled ...string) *extHarness {
	t.Helper()
	h := newHarness(t)
	eh := &extHarness{harness: h, hub: newFakeHub(t), mcp: newFakeRegistry(t), settings: newFakeSettings(enabled...), now: &atomic.Int64{}}
	eh.now.Store(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC).UnixNano())
	eh.hub.setSearch(hubSearchJSON())
	eh.mcp.setBody(registryList())
	reg := NewRegistry(Config{CacheDir: filepath.Join(t.TempDir(), "cache"), LocalDir: h.local, External: ExternalConfig{
		Settings: eh.settings, DockerHubURL: eh.hub.server.URL, MCPRegistryURL: eh.mcp.server.URL, Timeout: 500 * time.Millisecond,
		Now: func() time.Time { return time.Unix(0, eh.now.Load()).UTC() },
	}})
	h.svc.Shutdown()
	h.registry = reg
	h.svc = NewService(ServiceConfig{Repo: h.repo, Platform: h.platform, Registry: reg, InstancesDir: h.instances, Probe: h.probe, PollInterval: 5 * time.Millisecond, Version: "1.0.0", LookPath: func(name string) (string, error) { return "/usr/bin/" + name, nil },
		LookupHost: func(context.Context, string) ([]string, error) { return []string{"93.184.216.34"}, nil }})
	t.Cleanup(h.svc.Shutdown)
	return eh
}

func (eh *extHarness) advance(d time.Duration) { eh.now.Add(int64(d)) }

func (eh *extHarness) searchAll(query string) SearchOutcome {
	eh.t.Helper()
	out, err := eh.registry.SearchAll(eh.ctx, query, Filters{})
	if err != nil {
		eh.t.Fatal(err)
	}
	return out
}

func resultNames(results []Result) []string {
	out := make([]string, len(results))
	for i, r := range results {
		out[i] = r.Name
	}
	return out
}

// localPackage doğrulanmış (yerel) bir paket yazar.
func (eh *extHarness) localPackage(name string) {
	eh.addPackage(strings.ReplaceAll(name, "/", "-"), map[string]string{"agentshell-package.yaml": strings.Replace(strings.Replace(validManifest, "acme/postgres", name, 1), "title: Postgres", "title: Redis arama "+name, 1), "compose.yaml": validCompose})
}

// ----- anahtarlar -----

func TestExternalSourcesAreOffByDefaultAndMakeNoRequestAtAll(t *testing.T) {
	eh := newExtHarness(t) // hiçbiri açık değil
	eh.hub.setSearch(hubSearchJSON("memstore"))
	eh.mcp.setBody(registryList(serverNPM))
	eh.localPackage("acme/memstore")
	out := eh.searchAll("memstore")
	if len(out.UnverifiedErrors) != 0 {
		t.Fatalf("%+v", out)
	}
	for _, r := range out.Results {
		if !r.Verified {
			t.Errorf("kapalı kaynaktan sonuç gelmemeli: %+v", r)
		}
	}
	// Ayrıntı, durum ve güncelleme yolları da istek atmaz.
	if _, err := eh.registry.Describe(eh.ctx, "dockerhub/library/redis", "", ""); err != ErrSourceDisabled {
		t.Errorf("%v", err)
	}
	if _, err := eh.registry.Describe(eh.ctx, "mcpregistry/io.example.tools/notes-server", SourceMCPRegistry, ""); err != ErrSourceDisabled {
		t.Errorf("%v", err)
	}
	if _, err := eh.registry.SearchAll(eh.ctx, "memstore", Filters{Source: SourceDockerHub}); err != nil {
		t.Fatal(err)
	}
	instances := []domain.PackageInstance{{ID: "pk_x", Name: "dockerhub/library/redis", Source: SourceDockerHub, Version: "7.4.1", Digest: "sha256:old"}, {ID: "pk_y", Name: "mcpregistry/io.example.tools/notes-server", Source: SourceMCPRegistry, Version: "1.0.0"}}
	statuses := eh.svc.UpdateStatuses(eh.ctx, instances)
	for id, status := range statuses {
		if status.Available != nil || status.SourceGone {
			t.Errorf("%s: kapalı kaynakta güncelleme bilgisi uydurulmamalı: %+v", id, status)
		}
	}
	if eh.hub.count() != 0 || eh.mcp.count() != 0 {
		t.Fatalf("kapalı kaynak istek attı: hub=%d registry=%d", eh.hub.count(), eh.mcp.count())
	}
	states := eh.registry.ExternalStates(eh.ctx)
	if len(states) != 2 || states[0].Enabled || states[1].Enabled {
		t.Errorf("%+v", states)
	}
}

func TestAnEnabledSourceOnlyRunsForANonEmptyQuery(t *testing.T) {
	eh := newExtHarness(t, SourceDockerHub, SourceMCPRegistry)
	eh.searchAll("")
	eh.searchAll("   ")
	if eh.hub.count() != 0 || eh.mcp.count() != 0 {
		t.Fatalf("boş sorguda istek çıkmamalı: hub=%d registry=%d", eh.hub.count(), eh.mcp.count())
	}
	eh.hub.setSearch(hubSearchJSON("memstore"))
	eh.searchAll("memstore")
	if eh.hub.count() != 1 || eh.mcp.count() != 1 {
		t.Fatalf("hub=%d registry=%d", eh.hub.count(), eh.mcp.count())
	}
	// Giden istekte yalnız sorgu metni gider; User-Agent genel.
	paths := eh.hub.lastPaths()
	if len(paths) != 1 || !strings.HasPrefix(paths[0], "/v2/search/repositories/?") || !strings.Contains(paths[0], "query=memstore") || !strings.Contains(paths[0], "page_size=10") {
		t.Errorf("%v", paths)
	}
	if agents := eh.hub.userAgents(); len(agents) != 1 || agents[0] != "AgentShell" {
		t.Errorf("%v", agents)
	}
	if q := eh.mcp.queries; len(q) != 1 || q[0] != "limit=10&search=memstore" {
		t.Errorf("%v", q)
	}
}

func TestResultsAreMergedVerifiedFirstThenMCPRegistryThenDockerHubWithATenResultCap(t *testing.T) {
	eh := newExtHarness(t, SourceDockerHub, SourceMCPRegistry)
	eh.localPackage("acme/memstore")
	var repos []string
	for i := 0; i < 14; i++ {
		repos = append(repos, fmt.Sprintf("team%d/memstore", i))
	}
	eh.hub.setSearch(hubSearchJSON(repos...))
	var servers []string
	for i := 0; i < 12; i++ {
		servers = append(servers, fmt.Sprintf(`{"name":"io.example.t%d/memstore-server","description":"Redis","version":"1.0.%d","packages":[{"registryType":"pypi","identifier":"memstore-mcp-%d","version":"1.0.%d","transport":{"type":"stdio"}}]}`, i, i, i, i))
	}
	eh.mcp.setBody(registryList(servers...))
	out := eh.searchAll("memstore")
	var sources []string
	counts := map[string]int{}
	for _, r := range out.Results {
		if len(sources) == 0 || sources[len(sources)-1] != r.Source {
			sources = append(sources, r.Source)
		}
		counts[r.Source]++
	}
	if strings.Join(sources, ",") != "local,mcpregistry,dockerhub" {
		t.Fatalf("sıra: %v", sources)
	}
	if counts[SourceMCPRegistry] != 10 || counts[SourceDockerHub] != 10 || counts[SourceLocal] != 1 {
		t.Fatalf("her kaynaktan en çok 10: %v", counts)
	}
	for _, r := range out.Results {
		if r.Source == SourceDockerHub && (r.Verified || r.SourceLabel != "Ham imaj (doğrulanmamış)") {
			t.Errorf("%+v", r)
		}
		if r.Source == SourceMCPRegistry && (r.Verified || r.SourceLabel != "Topluluk (doğrulanmamış)") {
			t.Errorf("%+v", r)
		}
	}
	// Tür süzgeci: dockerhub yalnız app, mcpregistry yalnız mcp.
	app, _ := eh.registry.SearchAll(eh.ctx, "memstore", Filters{Type: CapApp})
	for _, r := range app.Results {
		if r.Source == SourceMCPRegistry {
			t.Errorf("app süzgecinde mcp kaynağı olmamalı: %+v", r)
		}
	}
}

func TestAFailingOrSlowSourceNeverBreaksTheSearchAndOnlyAFixedTextIsReported(t *testing.T) {
	eh := newExtHarness(t, SourceDockerHub, SourceMCPRegistry)
	eh.localPackage("acme/memstore")
	eh.hub.setSearch(hubSearchJSON("memstore"))
	eh.hub.setStatus(500)
	eh.mcp.setBody(registryList(serverPyPI))
	out := eh.searchAll("memstore")
	if len(out.UnverifiedErrors) != 1 || out.UnverifiedErrors[0].Source != SourceDockerHub || out.UnverifiedErrors[0].Message != "Docker Hub'a ulaşılamadı; ham imaj sonuçları eksik olabilir" {
		t.Fatalf("%+v", out.UnverifiedErrors)
	}
	if encoded, _ := json.Marshal(out); strings.Contains(string(encoded), "gizli sunucu ayrıntısı") {
		t.Errorf("sunucu ayrıntısı sızmamalı: %s", encoded)
	}
	if len(out.Results) < 2 {
		t.Fatalf("doğrulanmış ve diğer kaynak sonuçları kalmalı: %v", resultNames(out.Results))
	}
	// Zaman aşımı: aynı sabit metin; hata önbelleğe alınmaz (sonraki aramada yeniden denenir).
	eh.hub.setStatus(0)
	eh.hub.setDelay(900 * time.Millisecond)
	eh.mcp.setStatus(503)
	slow := eh.searchAll("memstore2")
	if len(slow.UnverifiedErrors) != 2 || slow.UnverifiedErrors[0].Source != SourceMCPRegistry || slow.UnverifiedErrors[0].Message != "MCP Registry'ye ulaşılamadı; topluluk sonuçları eksik olabilir" || slow.UnverifiedErrors[1].Source != SourceDockerHub {
		t.Fatalf("%+v", slow.UnverifiedErrors)
	}
	eh.hub.setDelay(0)
	eh.mcp.setStatus(0)
	ok := eh.searchAll("memstore2")
	if len(ok.UnverifiedErrors) != 0 {
		t.Fatalf("hata önbelleğe alınmamalı: %+v", ok.UnverifiedErrors)
	}
}

func TestSearchResultsAreCachedByQueryTextForTenMinutes(t *testing.T) {
	eh := newExtHarness(t, SourceDockerHub, SourceMCPRegistry)
	eh.hub.setSearch(hubSearchJSON("memstore"))
	eh.mcp.setBody(registryList(serverPyPI))
	eh.searchAll("memstore")
	eh.searchAll("memstore")
	if eh.hub.count() != 1 || eh.mcp.count() != 1 {
		t.Fatalf("aynı sorgu önbellekten gelmeli: hub=%d registry=%d", eh.hub.count(), eh.mcp.count())
	}
	eh.searchAll("kvstore")
	if eh.hub.count() != 2 || eh.mcp.count() != 2 {
		t.Fatalf("farklı sorgu yeni istek atmalı: hub=%d registry=%d", eh.hub.count(), eh.mcp.count())
	}
	eh.advance(9 * time.Minute)
	eh.searchAll("memstore")
	if eh.hub.count() != 2 {
		t.Fatalf("10 dk dolmadan önbellek geçerli: %d", eh.hub.count())
	}
	eh.advance(2 * time.Minute)
	eh.searchAll("memstore")
	if eh.hub.count() != 3 || eh.mcp.count() != 3 {
		t.Fatalf("10 dk sonra yeniden istek: hub=%d registry=%d", eh.hub.count(), eh.mcp.count())
	}
}

func TestADockerHubDescriptionIsPlainTextTruncatedTo300(t *testing.T) {
	eh := newExtHarness(t, SourceDockerHub)
	long := strings.Repeat("açıklama ", 100)
	encoded, _ := json.Marshal("<script>alert(1)</script>\x00\x07" + long)
	eh.hub.setSearch(`{"count":1,"results":[{"repo_name":"memstore","short_description":` + string(encoded) + `,"is_official":true}]}`)
	out := eh.searchAll("memstore")
	if len(out.Results) != 1 {
		t.Fatalf("%v", resultNames(out.Results))
	}
	description := out.Results[0].Description
	if r := []rune(description); len(r) > 300 || strings.ContainsAny(description, "\x00\x07\n") || !strings.HasSuffix(description, "…") {
		t.Errorf("%d %q", len([]rune(description)), description)
	}
	// Düz metin: işaretleme olduğu gibi (çıkış arayüzde metin düğümüyle yapılır), denetim karakteri yok.
	if !strings.HasPrefix(description, "<script>alert(1)</script>") {
		t.Errorf("%q", description)
	}
}

func TestSearchPublishesTheOfficialNamespaceAsLibraryAndSkipsInvalidNames(t *testing.T) {
	eh := newExtHarness(t, SourceDockerHub)
	eh.hub.setSearch(hubSearchJSON("memstore", "bitnami/memstore", "GEÇERSİZ/Ad", "a/b/c"))
	out := eh.searchAll("memstore")
	if got := strings.Join(resultNames(out.Results), ","); got != "dockerhub/library/memstore,dockerhub/bitnami/memstore" {
		t.Fatalf("%s", got)
	}
	for _, r := range out.Results {
		if r.Digest != "" || !r.Installable || !r.Valid || len(r.Types) != 1 || r.Types[0] != CapApp {
			t.Errorf("%+v", r)
		}
	}
}

// ----- Docker Hub eşleme -----

func (eh *extHarness) dockerDescribe(name, version string, params map[string]string) (Detail, error) {
	return eh.registry.DescribeWith(eh.ctx, name, SourceDockerHub, version, params)
}

func composeOf(t *testing.T, detail Detail) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(detail.Dir, "compose.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestDockerHubPackageIsPinnedByDigestAndPicksTheNewestNonLatestTag(t *testing.T) {
	eh := newExtHarness(t, SourceDockerHub)
	eh.hub.setTags("library/redis", hubTagsJSON("latest", digestLatest, "7.4.1-alpine", digestRedis, "7.4.0-alpine", digestRedis2))
	detail, err := eh.dockerDescribe("dockerhub/library/redis", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Version != "7.4.1-alpine" || detail.Name != "dockerhub/library/redis" || detail.Source != SourceDockerHub || detail.Verified || !detail.Valid || !detail.Installable {
		t.Fatalf("%+v", detail.Result)
	}
	if compose := composeOf(t, detail); !strings.Contains(compose, "image: library/redis@"+digestRedis) {
		t.Errorf("imaj özete sabitlenmeli: %s", compose)
	}
	if strings.Join(detail.Versions, ",") != "latest,7.4.1-alpine,7.4.0-alpine" {
		t.Errorf("etiket listesi: %v", detail.Versions)
	}
	if len(detail.Warnings) != 1 || detail.Warnings[0] != UnverifiedWarning {
		t.Errorf("yalnız doğrulanmamış uyarısı beklenirdi: %v", detail.Warnings)
	}
	if detail.BaseDigest == "" || detail.Digest == "" || detail.BaseDigest == detail.Digest {
		t.Errorf("özetler: %q %q", detail.BaseDigest, detail.Digest)
	}
	// Kullanıcının seçtiği etiket.
	chosen, err := eh.dockerDescribe("dockerhub/library/redis", "7.4.0-alpine", nil)
	if err != nil || chosen.Version != "7.4.0-alpine" || !strings.Contains(composeOf(t, chosen), "@"+digestRedis2) {
		t.Fatalf("%+v %v", chosen.Result, err)
	}
	if _, err = eh.dockerDescribe("dockerhub/library/redis", "yok-etiket", nil); err == nil {
		t.Error("listede olmayan etiket reddedilmeli")
	}
	// Etiket isteği: page_size=25.
	if paths := eh.hub.lastPaths(); len(paths) == 0 || paths[0] != "/v2/repositories/library/redis/tags?page_size=25" {
		t.Errorf("%v", paths)
	}
}

func TestDockerHubLatestOnlyImageUsesLatestWithAWarning(t *testing.T) {
	eh := newExtHarness(t, SourceDockerHub)
	eh.hub.setTags("acme/tool", hubTagsJSON("latest", digestLatest))
	detail, err := eh.dockerDescribe("dockerhub/acme/tool", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Version != "latest" || !containsString(detail.Warnings, "latest etiketi sabit değil") || !containsString(detail.Warnings, UnverifiedWarning) {
		t.Fatalf("%+v %v", detail.Result, detail.Warnings)
	}
	if !strings.Contains(composeOf(t, detail), "image: acme/tool@"+digestLatest) {
		t.Error("latest de özete sabitlenir")
	}
}

func TestDockerHubPortsAreValidatedAndOnlyLoopbackIsOffered(t *testing.T) {
	eh := newExtHarness(t, SourceDockerHub)
	eh.hub.setTags("library/redis", hubTagsJSON("7.4.1", digestRedis))
	describe := func(ports string) (Detail, error) {
		return eh.dockerDescribe("dockerhub/library/redis", "", map[string]string{"PORTS": ports})
	}
	detail, err := describe("8080:80\n127.0.0.1:5353:53/udp, 9000:9000")
	if err != nil {
		t.Fatal(err)
	}
	compose := composeOf(t, detail)
	for _, want := range []string{`127.0.0.1:8080:80`, `127.0.0.1:5353:53/udp`, `127.0.0.1:9000:9000`} {
		if !strings.Contains(compose, want) {
			t.Errorf("%s yok: %s", want, compose)
		}
	}
	if strings.Contains(compose, "0.0.0.0") {
		t.Errorf("tüm arayüzlere bağlama olmamalı: %s", compose)
	}
	for name, ports := range map[string]string{
		"tüm arayüzler":    "0.0.0.0:8080:80",
		"başka adres":      "192.168.1.5:8080:80",
		"yalnız konteyner": "80",
		"sıfır port":       "0:80",
		"büyük port":       "8080:70000",
		"harf":             "abc:80",
		"protokol":         "8080:80/sctp",
		"yinelenen":        "8080:80\n8080:81",
		"ipv6":             "[::]:8080:80",
		"çok parça":        "1:2:3:4",
	} {
		if _, err = describe(ports); err == nil || !strings.Contains(err.Error(), "PORTS") {
			t.Errorf("%s reddedilmeli: %v", name, err)
		}
	}
	// Hata ErrBadParameter sarar (kurulum onayı isteği düşürmez, form düzeltilir).
	if _, err = describe("0.0.0.0:1:1"); !errorsIsBadParameter(err) {
		t.Errorf("%v", err)
	}
}

func errorsIsBadParameter(err error) bool {
	return err != nil && strings.Contains(err.Error(), ErrBadParameter.Error())
}

func TestDockerHubEnvKeysAndValuesAreValidatedAndDollarSignsAreEscaped(t *testing.T) {
	eh := newExtHarness(t, SourceDockerHub)
	eh.hub.setTags("library/redis", hubTagsJSON("7.4.1", digestRedis))
	detail, err := eh.dockerDescribe("dockerhub/library/redis", "", map[string]string{"ENV": "# yorum\nLOG_LEVEL=debug\n\nFORMAT=${USER}:abc=1\nUNDERSCORE_9=ok"})
	if err != nil {
		t.Fatal(err)
	}
	compose := composeOf(t, detail)
	if !strings.Contains(compose, "LOG_LEVEL: debug") || !strings.Contains(compose, "$${USER}:abc=1") || !strings.Contains(compose, "UNDERSCORE_9: ok") {
		t.Errorf("%s", compose)
	}
	for name, env := range map[string]string{
		"küçük harf":     "log_level=debug",
		"rakamla başlar": "1ABC=x",
		"tire":           "A-B=1",
		"değersiz":       "ANAHTAR",
		"yinelenen":      "A=1\nA=2",
		"boş anahtar":    "=x",
	} {
		if _, err = eh.dockerDescribe("dockerhub/library/redis", "", map[string]string{"ENV": env}); err == nil || !strings.Contains(err.Error(), "ENV") {
			t.Errorf("%s reddedilmeli: %v", name, err)
		}
	}
}

func TestDockerHubVolumeIsOneNamedVolumeAndHostBindsAreImpossible(t *testing.T) {
	eh := newExtHarness(t, SourceDockerHub)
	eh.hub.setTags("library/redis", hubTagsJSON("7.4.1", digestRedis))
	detail, err := eh.dockerDescribe("dockerhub/library/redis", "", map[string]string{"VOLUME_PATH": "/var/lib/data/"})
	if err != nil {
		t.Fatal(err)
	}
	compose := composeOf(t, detail)
	if !strings.Contains(compose, "- data:/var/lib/data") || !strings.Contains(compose, "data: {}") {
		t.Errorf("%s", compose)
	}
	if problems := Validate(detail.Dir); len(problems) != 0 {
		t.Errorf("üretilen paket doğrulayıcıdan geçmeli: %v", problems)
	}
	for name, path := range map[string]string{
		"ana makine yolu": "/etc:/data",
		"ev klasörü":      "~/veri",
		"göreli":          "veri",
		"nokta nokta":     "/data/../etc",
		"kök":             "/",
		"boşluk":          "/da ta",
		"mod":             "/data:ro",
		"çift bölü":       "/data//x",
	} {
		if _, err = eh.dockerDescribe("dockerhub/library/redis", "", map[string]string{"VOLUME_PATH": path}); err == nil || !strings.Contains(err.Error(), "VOLUME_PATH") {
			t.Errorf("%s reddedilmeli: %v", name, err)
		}
	}
	// Hiçbir parametre ana makine bağlaması, ayrıcalık ya da ağ kipi üretemez.
	full, err := eh.dockerDescribe("dockerhub/library/redis", "", map[string]string{"PORTS": "1:1", "ENV": "A=1", "VOLUME_PATH": "/d"})
	if err != nil {
		t.Fatal(err)
	}
	compose = composeOf(t, full)
	for _, banned := range []string{"privileged", "cap_add", "network_mode", "devices", "/etc", "..", "bind"} {
		if strings.Contains(compose, banned) {
			t.Errorf("%q olmamalı: %s", banned, compose)
		}
	}
	if full.Manifest == nil || full.Manifest.Permissions.Filesystem != nil || full.Manifest.Permissions.Exec != nil || len(full.Manifest.Permissions.Network) == 0 || !full.Manifest.Requires.Docker {
		t.Errorf("yalnız network izni beklenirdi: %+v", full.Manifest)
	}
}

func TestDockerHubParametersAreMultilineStringsAndTheSheetShowsTheUnverifiedWarning(t *testing.T) {
	eh := newExtHarness(t, SourceDockerHub)
	eh.hub.setTags("library/redis", hubTagsJSON("7.4.1", digestRedis, "latest", digestLatest))
	detail, err := eh.dockerDescribe("dockerhub/library/redis", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]Parameter{}
	for _, p := range detail.Manifest.Parameters {
		byName[p.Name] = p
	}
	if !byName["PORTS"].Multiline || !byName["ENV"].Multiline || byName["VOLUME_PATH"].Multiline || byName["PORTS"].Type != ParamString {
		t.Errorf("%+v", byName)
	}
	for _, p := range detail.Manifest.Parameters {
		if p.Type == ParamSecret {
			t.Errorf("tüm parametreler gizli olmayan olmalı: %+v", p)
		}
	}
	sheet, err := eh.svc.SheetWith(eh.ctx, SourceDockerHub, "dockerhub/library/redis", "", map[string]string{"PORTS": "8080:80", "ENV": "ADMIN_PASSWORD=sirdeger\nLOG=1"})
	if err != nil {
		t.Fatal(err)
	}
	if !sheet.Unverified || !containsString(sheet.Warnings, UnverifiedWarning) || sheet.Version != "7.4.1" || strings.Join(sheet.Versions, ",") != "7.4.1,latest" {
		t.Fatalf("%+v", sheet)
	}
	if len(sheet.Services) != 1 || sheet.Services[0].Image != "library/redis@"+digestRedis || len(sheet.Services[0].Ports) != 1 {
		t.Errorf("%+v", sheet.Services)
	}
	// ENV'de gizli görünen anahtar uyarılır (alan gizli değil).
	found := false
	for _, warning := range sheet.Warnings {
		if strings.Contains(warning, "ADMIN_PASSWORD") && strings.Contains(warning, "gizli saklanır") {
			found = true
		}
	}
	if !found {
		t.Errorf("gizli görünen ENV anahtarı uyarılmalı: %v", sheet.Warnings)
	}
	if encoded, _ := json.Marshal(sheet); strings.Contains(string(encoded), "sirdeger") {
		t.Errorf("gizli görünen anahtarın değeri özete girmemeli: %s", encoded)
	}
	// Geçersiz değerler özeti düşürmez: varsayılanlarla gösterilir, sorun uyarıdır.
	bad, err := eh.svc.SheetWith(eh.ctx, SourceDockerHub, "dockerhub/library/redis", "", map[string]string{"PORTS": "0.0.0.0:1:1"})
	if err != nil || len(bad.Services) != 1 || !strings.Contains(strings.Join(bad.Warnings, "|"), "127.0.0.1") {
		t.Fatalf("%+v %v", bad, err)
	}
}

// Kaynak erişilemezken güncelleme denetimi her okumada yeniden istek atmaz (bir dakika sonra yeniden denenir).
func TestAnUnreachableSourceIsNotHammeredByUpdateChecksAndRecoversAfterAMinute(t *testing.T) {
	eh := newExtHarness(t, SourceDockerHub)
	eh.hub.setTags("library/redis", hubTagsJSON("7.4.1", digestRedis))
	install, err := eh.svc.RequestInstall(eh.ctx, InstallRequest{Name: "dockerhub/library/redis"})
	if err != nil {
		t.Fatal(err)
	}
	approved, err := eh.svc.Approve(eh.ctx, install.ID, ApproveInput{})
	if err != nil {
		t.Fatal(err)
	}
	instance := eh.waitDone(approved.ID)
	eh.advance(11 * time.Minute)
	eh.hub.setStatus(500)
	before := eh.hub.count()
	for i := 0; i < 5; i++ {
		if status := eh.svc.UpdateStatuses(eh.ctx, []domain.PackageInstance{instance})[instance.ID]; status.Available != nil || status.SourceGone {
			t.Fatalf("%+v", status)
		}
	}
	if got := eh.hub.count() - before; got != 1 {
		t.Fatalf("başarısız kaynak beş okumada tek istek atmalı: %d", got)
	}
	eh.hub.setStatus(0)
	eh.hub.setTags("library/redis", hubTagsJSON("7.4.1", digestRedis2))
	eh.advance(2 * time.Minute)
	if status := eh.svc.UpdateStatuses(eh.ctx, []domain.PackageInstance{instance})[instance.ID]; status.Available == nil || !status.Available.SameVersion {
		t.Fatalf("bir dakika sonra yeniden denenip güncelleme görülmeli: %+v", status)
	}
}
