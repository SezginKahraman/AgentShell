package mcpserver

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/rand"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Geçit (M2.2): kurulu MCP bağlayıcılarının araçları her ajana köprünün tek MCP bağlantısı üzerinden ulaşır. Bağlayıcıları daemon çalıştırır; bu dosya köprü tarafıdır.
//
//   - on_demand (varsayılan): en az bir bağlayıcı kuruluyken iki genel araç vardır: connector_search ve connector_call.
//   - direct: hazır bir direct bağlayıcının izinli araçları köprünün kendi araç listesine <takma ad>__<araç> adıyla eklenir; çağrı aynı /api/connectors/call yolundan geçer.
//   - Doğrudan araç bütçesi köprü başına 100'dür; sığmayan bağlayıcılar (kurulum sırasıyla) yalnız connector_search ve connector_call ile sunulur.
//
// Liste daemon'un `connectors_changed` olayıyla tazelenir (SSE); akış koparsa 1-30 sn geri çekilmeyle yeniden bağlanır ve bağlanınca bir kez eşitlenir.

const (
	// directToolBudget köprü başına doğrudan kayıtlı araç üst sınırıdır.
	directToolBudget = 100
	// searchResultLimit connector_search sonucundaki araç üst sınırıdır.
	searchResultLimit = 20
	// connectorCallTimeout bağlayıcı çağrısı için köprünün daemon'u bekleme süresidir: 120 sn yazma onayı + 60 sn çağrı + pay.
	connectorCallTimeout = 190 * time.Second
	genericSearchTool    = "connector_search"
	genericCallTool      = "connector_call"
	// directDescriptionLimit doğrudan araç açıklamasının bayt sınırıdır (bağlayıcı metni ajanın araç listesine girer); arama sonuçlarında daemon'un 4 KiB'ı korunur.
	directDescriptionLimit = 1 << 10
	// directByteBudget doğrudan araçların toplam bayt bütçesidir (açıklamalar + şemalar), 100 araç sınırına EK olarak.
	directByteBudget = 256 << 10
	// searchResponseLimit connector_search yanıtının toplam bayt sınırıdır; aşılınca sonraki sonuçlar şemasız gelir.
	searchResponseLimit = 256 << 10
	// versionPollInterval köprünün bağlayıcı sürümünü yoklama aralığıdır (±5 sn sapma ile): kaçan olayı yakalayan güvenlik ağı.
	versionPollInterval = 30 * time.Second
	pollJitter          = 5 * time.Second
	// syncToolPage köprü eşitlemesinin tek istekte çektiği araç sayısı (daemon sayfa sınırıyla aynı).
	syncToolPage = 200
)

type gateway struct {
	server *mcp.Server
	client *daemonClient

	syncMu sync.Mutex // eşitlemeleri serileştirir (ağ G/Ç boyunca tutulur); connector_search bunu BEKLEMEZ
	mu     sync.Mutex // yalnız aşağıdaki durumu kısa süre korur (ağ G/Ç yok)

	genericOn bool
	direct    map[string]string // kayıtlı doğrudan araç adı -> imza (açıklama + şema özeti)
	overflow  map[string]bool   // bütçeye sığmadığı için yalnız search/call ile sunulan takma adlar
	skipped   map[string]string // doğrudan listelenmeyen araç adı -> neden (çakışma, nesne olmayan şema, kayıt hatası)
	version   uint64            // son eşitlenen daemon bağlayıcı sürümü
	builtins  map[string]bool   // köprünün yerleşik araç adları (çakışma denetimi)
	// discover yerleşik araç adlarını keşfeder; başarısızsa doğrudan araç eklenmez (kapalı hata: yalnız on_demand) ve her eşitlemede yeniden denenir.
	discover   func() (map[string]bool, error)
	builtinsOK bool
	pollEvery  time.Duration
	// register doğrudan aracı sunucuya ekler (testler panik eden bir kayıt taklit etmek için değiştirir).
	register func(*mcp.Tool, mcp.ToolHandler)

	kick               chan struct{}
	retryMin, retryMax time.Duration
	resyncRetry        time.Duration
	budget             int
	startOnce          sync.Once
}

func newGateway(server *mcp.Server, client *daemonClient) *gateway {
	return &gateway{
		server: server, client: client, direct: map[string]string{}, overflow: map[string]bool{}, skipped: map[string]string{}, builtins: map[string]bool{}, pollEvery: versionPollInterval, register: server.AddTool,
		kick: make(chan struct{}, 1), retryMin: time.Second, retryMax: 30 * time.Second, resyncRetry: 2 * time.Second, budget: directToolBudget,
	}
}

// start geçidi başlatır: ilk eşitleme (sunmadan önce; hata görmezden gelinir), olay akışı ve sürüm yoklaması. ctx bitince durur.
func (g *gateway) start(ctx context.Context) {
	g.startOnce.Do(func() {
		syncCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		_ = g.sync(syncCtx)
		cancel()
		go g.worker(ctx)
		go g.watch(ctx)
		go g.poll(ctx)
	})
}

func (g *gateway) requestSync() {
	select {
	case g.kick <- struct{}{}:
	default:
	}
}

// worker eşitleme isteklerini birleştirerek çalıştırır; başarısız eşitleme kısa gecikmeyle yeniden denenir.
func (g *gateway) worker(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-g.kick:
		}
		syncCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		err := g.sync(syncCtx)
		cancel()
		if err != nil && ctx.Err() == nil {
			time.AfterFunc(g.resyncRetry, g.requestSync)
		}
	}
}

// jittered süreyi %75-%125 arasında rastgele saptırır (çok sayıda köprü aynı anda saldırmasın).
func jittered(d time.Duration) time.Duration {
	return time.Duration(float64(d) * (0.75 + rand.Float64()*0.5))
}

// watch daemon olay akışına (yalnız connectors_changed, olay düşürmeyen süzgeçli abonelik) abone olur; koparsa jitter'lı geri çekilmeyle yeniden bağlanır ve her bağlanışta eşitler.
func (g *gateway) watch(ctx context.Context) {
	backoff := g.retryMin
	for ctx.Err() == nil {
		_ = g.client.streamEvents(ctx, "connectors_changed", func() {
			backoff = g.retryMin
			g.requestSync()
		}, func(name string) {
			if name == "connectors_changed" {
				g.requestSync()
			}
		})
		select {
		case <-ctx.Done():
			return
		case <-time.After(jittered(backoff)):
		}
		if backoff *= 2; backoff > g.retryMax {
			backoff = g.retryMax
		}
	}
}

// poll güvenlik ağıdır: her ~30 sn'de (±5 sn) daemon'un bağlayıcı sürümüne bakar; son eşitlenenden farklıysa (olay kaçmış) tam eşitleme ister. Değişmeyen sürümde ucuzdur.
func (g *gateway) poll(ctx context.Context) {
	for {
		interval := g.pollEvery
		if interval >= 2*pollJitter {
			interval += time.Duration(rand.Int63n(int64(2*pollJitter))) - pollJitter
		} else {
			interval = jittered(interval)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
		pollCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		raw, err := g.client.do(pollCtx, http.MethodGet, "/api/connectors", nil, nil)
		cancel()
		if err != nil {
			continue
		}
		g.mu.Lock()
		stale := versionOf(raw) != g.version
		g.mu.Unlock()
		if stale {
			g.requestSync()
		}
	}
}

func versionOf(raw map[string]any) uint64 {
	if n, ok := raw["version"].(json.Number); ok {
		if v, err := strconv.ParseUint(n.String(), 10, 64); err == nil {
			return v
		}
	}
	return 0
}

type connectorInfo struct {
	Alias     string
	Package   string
	Status    string
	Reason    string
	Exposure  string
	ToolCount int
	CreatedAt time.Time
}

func connectorInfos(raw map[string]any) []connectorInfo {
	items, _ := raw["connectors"].([]any)
	out := make([]connectorInfo, 0, len(items))
	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		info := connectorInfo{Alias: str(m["alias"]), Package: str(m["package"]), Status: str(m["status"]), Reason: str(m["reason"]), Exposure: str(m["exposure"])}
		if created, err := time.Parse(time.RFC3339Nano, str(m["created_at"])); err == nil {
			info.CreatedAt = created
		}
		if n, ok := m["tool_count"].(json.Number); ok {
			if v, err := n.Int64(); err == nil {
				info.ToolCount = int(v)
			}
		}
		out = append(out, info)
	}
	return out
}

func str(value any) string {
	text, _ := value.(string)
	return text
}

// writeNote yazan doğrudan araçların açıklamasına eklenen uyarıdır (açıklama sınırından SONRA eklenir).
func writeNote(writes bool) string {
	if !writes {
		return ""
	}
	return " (Yazan araç: kullanıcının panelden onayı gerekebilir; çağrı kullanıcıyı bekler.)"
}

type directTool struct {
	exposed, alias, description string
	schema                      any
	writes                      bool
}

func (t directTool) signature() string {
	encoded, _ := json.Marshal(t.schema)
	sum := sha256.Sum256(append([]byte(t.alias+"|"+strconv.FormatBool(t.writes)+"|"+t.description+"|"), encoded...))
	return hex.EncodeToString(sum[:8])
}

// size doğrudan aracın bayt bütçesindeki payıdır: açıklama + şema.
func (t directTool) size() int {
	encoded, _ := json.Marshal(t.schema)
	return len(t.description) + len(encoded)
}

// fetchDirectTools daemon'dan bağlayıcı listesini ve doğrudan araçları AĞ G/Ç'si boyunca hiçbir kilit tutmadan çeker: tek sayfalı istek (exposure=direct), sayfalama offset ile.
func (g *gateway) fetchDirectTools(ctx context.Context) (raw map[string]any, tools []map[string]any, err error) {
	raw, err = g.client.do(ctx, http.MethodGet, "/api/connectors", nil, nil)
	if err != nil {
		return nil, nil, err
	}
	for offset := 0; ; offset += syncToolPage {
		page, pageErr := g.client.do(ctx, http.MethodGet, "/api/connectors/tools", url.Values{"exposure": {"direct"}, "offset": {strconv.Itoa(offset)}}, nil)
		if pageErr != nil {
			return nil, nil, pageErr
		}
		items, _ := page["tools"].([]any)
		for _, item := range items {
			if m, ok := item.(map[string]any); ok {
				tools = append(tools, m)
			}
		}
		if truncated, _ := page["truncated"].(bool); !truncated || len(items) == 0 {
			return raw, tools, nil
		}
	}
}

// sync daemon'daki bağlayıcı listesini köprünün araç listesiyle eşler: genel araçlar (en az bir bağlayıcı varken), bütçe içindeki doğrudan araçlar. Önce ağdan okunur (kilitsiz), sonra fark
// kısa bir kilit altında uygulanır; connector_search eşitlemeyi hiç beklemez. SDK her değişiklikte tools/list_changed bildirimini istemciye yollar.
func (g *gateway) sync(ctx context.Context) error {
	g.syncMu.Lock()
	defer g.syncMu.Unlock()
	raw, fetched, err := g.fetchDirectTools(ctx)
	if err != nil {
		return err
	}
	if !g.builtinsOK && g.discover != nil {
		names, discoverErr := g.discover()
		if discoverErr != nil {
			// Çakışma denetimi yapılamıyorsa bağlayıcı aracı yerleşik bir aracı gölgeleyebilir: kapalı hata, doğrudan araç yok (genel araçlar ve on_demand sürer).
			log.Printf("agentshell mcp: yerleşik araç keşfi başarısız, doğrudan bağlayıcı araçları eklenmiyor: %v", discoverErr)
		} else {
			g.builtins, g.builtinsOK = names, true
		}
	}
	infos := connectorInfos(raw)
	version := versionOf(raw)

	candidates := make([]connectorInfo, 0, len(infos))
	for _, info := range infos {
		if info.Exposure == "direct" && info.Status == "ready" {
			candidates = append(candidates, info)
		}
	}
	// Kurulum sırası ayrıştırılmış zamanla (dizge sıralaması ondalık saniyede yanılır).
	sort.SliceStable(candidates, func(i, j int) bool {
		if !candidates[i].CreatedAt.Equal(candidates[j].CreatedAt) {
			return candidates[i].CreatedAt.Before(candidates[j].CreatedAt)
		}
		return candidates[i].Alias < candidates[j].Alias
	})
	byAlias := map[string][]directTool{}
	skipped := map[string]string{}
	for _, m := range fetched {
		name, alias := str(m["name"]), str(m["alias"])
		if name == "" || alias == "" {
			continue
		}
		schema, isObject := m["input_schema"].(map[string]any)
		if !isObject || schema["type"] != "object" {
			skipped[name] = "giriş şeması nesne (type: object) değil; doğrudan listelenmedi (connector_call ile çağrılabilir)"
			continue
		}
		writes, _ := m["writes"].(bool)
		byAlias[alias] = append(byAlias[alias], directTool{
			exposed: name, alias: alias, schema: schema, writes: writes,
			description: "[" + alias + " bağlayıcısı, dış kaynak] " + truncateDescription(str(m["description"]), directDescriptionLimit) + writeNote(writes),
		})
	}
	wanted := map[string]directTool{}
	overflow := map[string]bool{}
	usedTools, usedBytes, exhausted := 0, 0, false
	if !g.builtinsOK && g.discover != nil {
		candidates = nil // keşif başarısız: hiçbir doğrudan araç
	}
	for _, info := range candidates {
		tools := byAlias[info.Alias]
		bytes := 0
		for _, tool := range tools {
			bytes += tool.size()
		}
		// İki bütçe de (100 araç, 256 KiB) sığmazsa bağlayıcı (ve sonrakiler) on_demand'a düşer.
		if exhausted || usedTools+len(tools) > g.budget || usedBytes+bytes > directByteBudget {
			exhausted = true
			overflow[info.Alias] = true
			continue
		}
		for _, tool := range tools {
			if g.builtins[tool.exposed] {
				skipped[tool.exposed] = "ad yerleşik bir köprü aracıyla çakışıyor; doğrudan listelenmedi (connector_call ile çağrılabilir)"
				log.Printf("agentshell mcp: bağlayıcı aracı %q yerleşik bir araçla çakışıyor, atlandı", tool.exposed)
				continue
			}
			wanted[tool.exposed] = tool
		}
		usedTools += len(tools)
		usedBytes += bytes
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.version = version
	g.setGeneric(len(infos) > 0)
	g.overflow = overflow
	var remove []string
	for name := range g.direct {
		if _, ok := wanted[name]; !ok {
			remove = append(remove, name)
			delete(g.direct, name)
		}
	}
	if len(remove) > 0 {
		g.server.RemoveTools(remove...)
	}
	names := make([]string, 0, len(wanted))
	for name := range wanted {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		tool := wanted[name]
		signature := tool.signature()
		if g.direct[name] == signature {
			continue
		}
		if addErr := g.addDirect(tool); addErr != nil {
			// Kayıt başarısız (ör. SDK geçersiz şemada panik eder): kaydedilmiş sayılmaz, sonraki eşitlemede yeniden denenir.
			log.Printf("agentshell mcp: doğrudan araç %q eklenemedi: %v", name, addErr)
			skipped[name] = "doğrudan listeye eklenemedi (" + addErr.Error() + "); connector_call ile çağrılabilir"
			delete(g.direct, name)
			continue
		}
		g.direct[name] = signature
	}
	g.skipped = skipped
	return nil
}

// truncateDescription açıklamayı bayt sınırında (karakter ortasında kesmeden) "…" ile kısaltır.
func truncateDescription(text string, max int) string {
	if len(text) <= max {
		return text
	}
	return strings.ToValidUTF8(text[:max], "") + "…"
}

// addDirect bir doğrudan aracı kaydeder. Şema nesne olmalıdır (sync nesne olmayanı atlar). Ad yerleşik bir araçla çakışıyorsa kaydedilmez. İpuçları: dış dünyaya açıktır, yıkıcılık
// aracın writes bayrağını izler. Kayıt panik ederse hata döner (çağıran kaydetmez).
func (g *gateway) addDirect(tool directTool) (err error) {
	exposed := tool.exposed
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	destructive, open := tool.writes, true
	g.register(&mcp.Tool{
		Name: exposed, Description: tool.description, InputSchema: tool.schema,
		Annotations: &mcp.ToolAnnotations{Title: exposed, DestructiveHint: &destructive, OpenWorldHint: &open},
	}, func(ctx context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		ctx = withToolClientSource(ctx, request)
		var args map[string]any
		if raw := request.Params.Arguments; len(raw) > 0 {
			if decodeErr := json.Unmarshal(raw, &args); decodeErr != nil {
				return errorResult("argümanlar bir JSON nesnesi olmalı: " + decodeErr.Error()), nil
			}
		}
		return g.callConnector(ctx, exposed, args), nil
	})
	return nil
}

// setGeneric connector_search ve connector_call araçlarını bağlayıcı varken kaydeder, hiç yokken kaldırır.
func (g *gateway) setGeneric(want bool) {
	if want == g.genericOn {
		return
	}
	g.genericOn = want
	if !want {
		g.server.RemoveTools(genericSearchTool, genericCallTool)
		return
	}
	registerConnectorTools(g.server, g)
}

type ConnectorSearchInput struct {
	Query string `json:"query,omitempty" jsonschema:"Aranacak sözcükler (araç adı ve açıklamasında, hepsi geçmeli); boşsa ve alias da yoksa bağlayıcılar listelenir"`
	Alias string `json:"alias,omitempty" jsonschema:"Yalnız bu bağlayıcının araçları (takma ad); boş sorguyla birlikte o bağlayıcının araçlarını listeler"`
}

type ConnectorCallInput struct {
	Tool      string         `json:"tool" jsonschema:"connector_search'ün döndürdüğü TAM araç adı (<takma ad>__<araç>)"`
	Arguments map[string]any `json:"arguments,omitempty" jsonschema:"Aracın giriş şemasına uyan argümanlar. Gizli değer (parola, token) verme: bağlayıcılar kimlik bilgilerini kendileri taşır"`
}

func (in ConnectorCallInput) validate() error { return required("tool", in.Tool) }

const connectorNote = "Kurulu bağlayıcıların (ör. Jira) araçları AgentShell üzerinden ulaşılır; kimlik bilgileri bağlayıcıdadır, kullanıcıdan sohbette token ya da parola isteme."

func registerConnectorTools(server *mcp.Server, g *gateway) {
	addTool(server, genericSearchTool, "Search connector tools", toolIntent+"Kurulu MCP bağlayıcılarının araçlarını ara (on_demand ve doğrudan listelenen bağlayıcılar). Her sonuçta tam araç adı, bağlayıcı takma adı, açıklama, GİRİŞ ŞEMASI, writes bayrağı ve bağlayıcının durumu bulunur; en çok 20 sonuç döner (truncated bayrağı daha fazlası olduğunu söyler, sorguyu daralt). Boş sorgu ve alias yoksa bağlayıcılar listelenir; alias verip sorgu boş bırakırsan o bağlayıcının araçları gelir. writes: true bir araç kullanıcının panelden onayını isteyebilir: çağrı kullanıcıyı bekler (en çok 120 sn) ve reddedilebilir. Sonra connector_call ile çağır; doğrudan listelenen araçlar (direct: true) kendi adlarıyla da çağrılabilir. "+connectorNote,
		readOnly("Search connector tools"), nil,
		func(ctx context.Context, input ConnectorSearchInput) (map[string]any, error) {
			return g.search(ctx, input)
		})

	// connector_call sonucu bağlayıcının sonucudur (content, isError, structuredContent olduğu gibi); bu yüzden mcp.AddTool ile doğrudan CallToolResult döner.
	mcp.AddTool(server, &mcp.Tool{
		Name:        genericCallTool,
		Description: toolIntent + "Bir bağlayıcı aracını çağır. tool: connector_search'ün döndürdüğü TAM ad (<takma ad>__<araç>); arguments: aracın giriş şemasına uyan nesne. Bağlayıcının sonucu olduğu gibi döner (content, isError, structuredContent); araç hata verirse isError: true gelir. Yazan araçlar (connector_search'te writes: true) kullanıcının panelden onayını isteyebilir: çağrı kullanıcıyı bekler (en çok 120 sn); kullanıcı reddederse ya da süre dolarsa isError sonucu ve Türkçe neden döner. Bağlayıcı hazır değilse ya da araç bulunamazsa da isError sonucu ve Türkçe neden döner. Argümanlara ASLA gizli değer (parola, token) koyma: bağlayıcılar kimlik bilgilerini kendileri taşır. " + connectorNote,
		// Bağlayıcılar Jira gibi dış sistemlere yazabilir: yıkıcı ve dış dünyaya açık sayılır (istemci onay arayüzü ipuçlarına bakabilir).
		Annotations: &mcp.ToolAnnotations{Title: "Call connector tool", DestructiveHint: &trueHint, OpenWorldHint: &trueHint},
	}, func(ctx context.Context, request *mcp.CallToolRequest, input ConnectorCallInput) (*mcp.CallToolResult, any, error) {
		if err := input.validate(); err != nil {
			return nil, nil, fmt.Errorf("connector_call argümanları geçersiz: %w", err)
		}
		ctx = withToolClientSource(ctx, request)
		return g.callConnector(ctx, input.Tool, input.Arguments), nil, nil
	})
}

// callConnector /api/connectors/call'a gider ve sonucu araç sonucu olarak döner. Daemon hataları (404, 409, 504, 502) ve daemon'a ulaşamama isError sonucudur (Türkçe ileti), protokol hatası değil.
func (g *gateway) callConnector(ctx context.Context, tool string, args map[string]any) *mcp.CallToolResult {
	raw, err := g.client.doTimeout(ctx, connectorCallTimeout, http.MethodPost, "/api/connectors/call", nil, map[string]any{"tool": tool, "arguments": args})
	if err != nil {
		return errorResult(daemonMessage(err))
	}
	encoded, marshalErr := json.Marshal(raw)
	if marshalErr != nil {
		return errorResult("bağlayıcı sonucu okunamadı")
	}
	var result mcp.CallToolResult
	if unmarshalErr := json.Unmarshal(encoded, &result); unmarshalErr != nil {
		return errorResult("bağlayıcı sonucu çözülemedi: " + unmarshalErr.Error())
	}
	if result.Content == nil {
		result.Content = []mcp.Content{}
	}
	return &result
}

func errorResult(message string) *mcp.CallToolResult {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: message}}}
}

// daemonMessage daemon hatasından kullanıcıya/ajana gösterilecek ileti çıkarır: {"error": "..."} gövdesinin metni, yoksa hatanın kendisi.
func daemonMessage(err error) string {
	var httpErr *HTTPError
	if errors.As(err, &httpErr) {
		var body struct {
			Error string `json:"error"`
		}
		if json.Unmarshal([]byte(httpErr.Body), &body) == nil && body.Error != "" {
			return body.Error
		}
		if httpErr.Body != "" {
			return httpErr.Body
		}
	}
	return err.Error()
}

// search connector_search'ün işidir.
func (g *gateway) search(ctx context.Context, input ConnectorSearchInput) (map[string]any, error) {
	query := strings.TrimSpace(input.Query)
	alias := strings.TrimSpace(input.Alias)
	if query == "" && alias == "" {
		raw, err := g.client.do(ctx, http.MethodGet, "/api/connectors", nil, nil)
		if err != nil {
			return nil, err
		}
		g.mu.Lock()
		overflow := copySet(g.overflow)
		g.mu.Unlock()
		list := []any{}
		for _, info := range connectorInfos(raw) {
			entry := map[string]any{"alias": info.Alias, "package": info.Package, "status": info.Status, "tool_count": info.ToolCount, "exposure": info.Exposure}
			if info.Reason != "" {
				entry["reason"] = info.Reason
			}
			if overflow[info.Alias] {
				entry["note"] = overflowNote
			}
			list = append(list, entry)
		}
		return map[string]any{"connectors": list, "next": "Bir bağlayıcının araçlarını görmek için alias ver; araç aramak için query yaz."}, nil
	}
	params := url.Values{}
	setQuery(params, "query", query)
	setQuery(params, "alias", alias)
	raw, err := g.client.do(ctx, http.MethodGet, "/api/connectors/tools", params, nil)
	if err != nil {
		return nil, err
	}
	g.mu.Lock()
	overflow, direct, skipped := copySet(g.overflow), copyKeys(g.direct), copyStrings(g.skipped)
	g.mu.Unlock()
	items, _ := raw["tools"].([]any)
	truncated, _ := raw["truncated"].(bool)
	if len(items) > searchResultLimit {
		items, truncated = items[:searchResultLimit], true
	}
	tools := make([]any, 0, len(items))
	total, schemasTruncated := 0, false
	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		entry := map[string]any{
			"name": m["name"], "alias": m["alias"], "tool": m["tool"], "description": m["description"],
			"writes": m["writes"], "status": m["status"], "direct": direct[str(m["name"])],
		}
		// Yanıtın toplam boyutu sınırlıdır: eşik aşılınca sonraki sonuçlar şemasız gelir.
		schemaSize := 0
		if encoded, marshalErr := json.Marshal(m["input_schema"]); marshalErr == nil {
			schemaSize = len(encoded)
		}
		entrySize := schemaSize + len(str(m["description"])) + 200
		if total+entrySize > searchResponseLimit && len(tools) > 0 {
			schemasTruncated = true
			entry["schema_omitted"] = true
		} else {
			entry["input_schema"] = m["input_schema"]
			total += entrySize
		}
		if overflow[str(m["alias"])] {
			entry["note"] = overflowNote
		} else if reason := skipped[str(m["name"])]; reason != "" {
			entry["note"] = reason
		}
		tools = append(tools, entry)
	}
	out := map[string]any{"tools": tools, "truncated": truncated}
	var hints []string
	if truncated {
		hints = append(hints, "Sonuç kesildi (en çok 20 araç): query ya da alias vererek daralt.")
	}
	if schemasTruncated {
		out["schemas_truncated"] = true
		hints = append(hints, "Yanıt boyutu sınırı (256 KiB) aşıldığı için bazı sonuçlarda şema yok (schema_omitted): tam şema için alias ve araç adına özgü bir query ile yeniden ara.")
	}
	if len(hints) > 0 {
		out["next"] = strings.Join(hints, " ")
	}
	return out, nil
}

const overflowNote = "Doğrudan araç bütçesi (100) aşıldığı için bu bağlayıcının araçları araç listesinde yok; yalnız connector_call ile çağrılır."

func copySet(in map[string]bool) map[string]bool {
	out := make(map[string]bool, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func copyStrings(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func copyKeys(in map[string]string) map[string]bool {
	out := make(map[string]bool, len(in))
	for k := range in {
		out[k] = true
	}
	return out
}
