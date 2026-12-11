package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// fakeConnectorDaemon bağlayıcı uçlarını ve olay akışını taklit eden sahte daemon'dur.
type fakeConnectorDaemon struct {
	mu         sync.Mutex
	connectors []map[string]any
	tools      map[string][]map[string]any
	calls      []map[string]any
	callStatus int
	callBody   string
	subs       map[chan string]struct{}
	drop       chan struct{}
	version    uint64
	bridgeIDs  map[string]bool
	// toolsDelay exposure=direct (eşitleme) isteklerini geciktirir.
	toolsDelay time.Duration
	server     *httptest.Server
}

func newFakeConnectorDaemon(t *testing.T) *fakeConnectorDaemon {
	t.Helper()
	d := &fakeConnectorDaemon{tools: map[string][]map[string]any{}, subs: map[chan string]struct{}{}, drop: make(chan struct{})}
	d.server = httptest.NewServer(http.HandlerFunc(d.handle))
	t.Cleanup(d.server.Close)
	return d
}

func (d *fakeConnectorDaemon) handle(w http.ResponseWriter, r *http.Request) {
	d.mu.Lock()
	if d.bridgeIDs == nil {
		d.bridgeIDs = map[string]bool{}
	}
	d.bridgeIDs[r.Header.Get("X-AgentShell-Bridge")] = true
	d.mu.Unlock()
	switch {
	case r.URL.Path == "/api/events":
		fl := w.(http.Flusher)
		w.Header().Set("Content-Type", "text/event-stream")
		events := make(chan string, 16)
		d.mu.Lock()
		d.subs[events] = struct{}{}
		drop := d.drop
		d.mu.Unlock()
		defer func() {
			d.mu.Lock()
			delete(d.subs, events)
			d.mu.Unlock()
		}()
		fmt.Fprint(w, ": connected\n\n")
		fl.Flush()
		for {
			select {
			case <-r.Context().Done():
				return
			case <-drop:
				return
			case name := <-events:
				fmt.Fprintf(w, "event: %s\ndata: {}\n\n", name)
				fl.Flush()
			}
		}
	case r.URL.Path == "/api/connectors" && r.Method == http.MethodGet:
		d.mu.Lock()
		defer d.mu.Unlock()
		writeTestJSON(w, http.StatusOK, map[string]any{"connectors": d.connectors, "version": d.version})
	case r.URL.Path == "/api/connectors/tools":
		d.mu.Lock()
		delay := d.toolsDelay
		d.mu.Unlock()
		if delay > 0 && r.URL.Query().Get("exposure") == "direct" {
			time.Sleep(delay)
		}
		d.mu.Lock()
		defer d.mu.Unlock()
		alias, query, exposure := r.URL.Query().Get("alias"), strings.ToLower(r.URL.Query().Get("query")), r.URL.Query().Get("exposure")
		var out []map[string]any
		for _, c := range d.connectors {
			a := c["alias"].(string)
			if (alias != "" && alias != a) || (exposure != "" && exposure != c["exposure"]) {
				continue
			}
			for _, tool := range d.tools[a] {
				if query == "" || strings.Contains(strings.ToLower(fmt.Sprint(tool["name"], tool["description"])), query) {
					out = append(out, tool)
				}
			}
		}
		if offset, err := strconv.Atoi(r.URL.Query().Get("offset")); err == nil && offset > 0 {
			if offset > len(out) {
				offset = len(out)
			}
			out = out[offset:]
		}
		truncated := false
		if len(out) > 200 {
			out, truncated = out[:200], true
		}
		writeTestJSON(w, http.StatusOK, map[string]any{"tools": out, "truncated": truncated})
	case r.URL.Path == "/api/connectors/call" && r.Method == http.MethodPost:
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		d.mu.Lock()
		d.calls = append(d.calls, body)
		status, raw := d.callStatus, d.callBody
		d.mu.Unlock()
		if status == 0 {
			status = http.StatusOK
			raw = `{"content":[{"type":"text","text":"sonuç"}],"structuredContent":{"n":3},"isError":false}`
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(raw))
	default:
		http.NotFound(w, r)
	}
}

func writeTestJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func (d *fakeConnectorDaemon) publish(name string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for ch := range d.subs {
		ch <- name
	}
}

// dropStreams açık olay akışlarını keser (köprü yeniden bağlanmalı).
func (d *fakeConnectorDaemon) dropStreams() {
	d.mu.Lock()
	close(d.drop)
	d.drop = make(chan struct{})
	d.mu.Unlock()
}

func (d *fakeConnectorDaemon) set(connectors []map[string]any, tools map[string][]map[string]any) {
	d.mu.Lock()
	d.connectors, d.tools = connectors, tools
	d.version++
	d.mu.Unlock()
}

func (d *fakeConnectorDaemon) lastCall() map[string]any {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.calls) == 0 {
		return nil
	}
	return d.calls[len(d.calls)-1]
}

func conn(alias, exposure, status string, created int, toolCount int) map[string]any {
	return map[string]any{"alias": alias, "package": "acme/" + alias, "status": status, "exposure": exposure, "tool_count": toolCount, "created_at": fmt.Sprintf("2026-12-11T10:00:%02dZ", created)}
}

func tool(alias, name, description string, writes bool) map[string]any {
	return map[string]any{
		"name": alias + "__" + name, "alias": alias, "tool": name, "description": description, "writes": writes, "status": "ready",
		"input_schema": map[string]any{"type": "object", "properties": map[string]any{"key": map[string]any{"type": "string"}}, "required": []any{"key"}},
	}
}

func manyTools(alias string, n int) []map[string]any {
	out := make([]map[string]any, n)
	for i := range out {
		out[i] = tool(alias, fmt.Sprintf("t%03d", i), "toplu araç", false)
	}
	return out
}

// gatewaySession köprüyü sahte daemon'a bağlayıp bir MCP istemci oturumu açar; istemcinin aldığı tools/list_changed bildirimleri sayılır.
func gatewaySession(t *testing.T, d *fakeConnectorDaemon, mutate ...func(*gateway)) (*mcp.ClientSession, *atomic.Int32) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	normalized, err := normalizeConfig(Config{BaseURL: d.server.URL})
	if err != nil {
		t.Fatal(err)
	}
	client := newDaemonClient(normalized)
	server, gw := newServerWithGateway(normalized, client, nil)
	gw.retryMin, gw.retryMax, gw.resyncRetry = 50*time.Millisecond, 200*time.Millisecond, 50*time.Millisecond
	for _, fn := range mutate {
		fn(gw)
	}
	gw.start(ctx)
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	go func() { _ = server.Run(ctx, serverTransport) }()
	var changed atomic.Int32
	session, err := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "1"}, &mcp.ClientOptions{
		ToolListChangedHandler: func(context.Context, *mcp.ToolListChangedRequest) { changed.Add(1) },
	}).Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session, &changed
}

func toolNames(t *testing.T, session *mcp.ClientSession) map[string]*mcp.Tool {
	t.Helper()
	list, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]*mcp.Tool{}
	for _, item := range list.Tools {
		out[item.Name] = item
	}
	return out
}

func connectorToolNames(tools map[string]*mcp.Tool) []string {
	var names []string
	for name := range tools {
		if strings.HasPrefix(name, "connector_") || strings.Contains(name, "__") {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("5 sn içinde gerçekleşmedi: %s", what)
}

func callGateTool(t *testing.T, session *mcp.ClientSession, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return result
}

func TestOnDemandRegistersExactlyTwoGenericToolsAndNoneWithoutConnectors(t *testing.T) {
	d := newFakeConnectorDaemon(t)
	session, _ := gatewaySession(t, d)
	if names := connectorToolNames(toolNames(t, session)); len(names) != 0 {
		t.Fatalf("bağlayıcı yokken genel araç olmamalı: %v", names)
	}
	d.set([]map[string]any{conn("jira", "on_demand", "ready", 1, 2), conn("pg", "on_demand", "failed", 2, 0)}, map[string][]map[string]any{"jira": {tool("jira", "get_issue", "issue getirir", false)}})
	d.publish("connectors_changed")
	waitUntil(t, "iki genel araç", func() bool { return len(connectorToolNames(toolNames(t, session))) == 2 })
	if names := connectorToolNames(toolNames(t, session)); strings.Join(names, ",") != "connector_call,connector_search" {
		t.Errorf("%v", names)
	}
	// Doğrudan araç yok (on_demand), hazır olmayan bağlayıcı da genel araçları var tutar.
	d.set([]map[string]any{conn("pg", "on_demand", "failed", 2, 0)}, nil)
	d.publish("connectors_changed")
	time.Sleep(300 * time.Millisecond)
	if names := connectorToolNames(toolNames(t, session)); len(names) != 2 {
		t.Errorf("hazır olmayan bağlayıcı da genel araçları var tutmalı: %v", names)
	}
	// Son bağlayıcı kalkınca genel araçlar da kalkar.
	d.set(nil, nil)
	d.publish("connectors_changed")
	waitUntil(t, "genel araçlar kalkmalı", func() bool { return len(connectorToolNames(toolNames(t, session))) == 0 })
}

func TestSearchCapsAtTwentyAndListsConnectors(t *testing.T) {
	d := newFakeConnectorDaemon(t)
	d.set([]map[string]any{conn("bulk", "on_demand", "ready", 1, 30), conn("jira", "direct", "ready", 2, 1)}, map[string][]map[string]any{
		"bulk": manyTools("bulk", 30), "jira": {tool("jira", "get_issue", "issue getirir", true)},
	})
	session, _ := gatewaySession(t, d)
	result := callGateTool(t, session, "connector_search", map[string]any{"query": "toplu"})
	var out struct {
		Tools     []map[string]any `json:"tools"`
		Truncated bool             `json:"truncated"`
	}
	raw, _ := json.Marshal(result.StructuredContent)
	_ = json.Unmarshal(raw, &out)
	if len(out.Tools) != 20 || !out.Truncated {
		t.Fatalf("20 sonuç ve truncated beklenirdi: %d %v", len(out.Tools), out.Truncated)
	}
	if out.Tools[0]["input_schema"] == nil || out.Tools[0]["status"] != "ready" || out.Tools[0]["alias"] != "bulk" {
		t.Errorf("her sonuçta şema, durum ve takma ad olmalı: %v", out.Tools[0])
	}
	// Alias + boş sorgu o bağlayıcının araçlarını listeler; writes ve direct bayrakları gelir.
	result = callGateTool(t, session, "connector_search", map[string]any{"alias": "jira"})
	raw, _ = json.Marshal(result.StructuredContent)
	out.Tools = nil
	_ = json.Unmarshal(raw, &out)
	if len(out.Tools) != 1 || out.Tools[0]["writes"] != true || out.Tools[0]["direct"] != true || out.Truncated {
		t.Errorf("%v", out.Tools)
	}
	// Alias ve sorgu yoksa bağlayıcılar listelenir.
	result = callGateTool(t, session, "connector_search", map[string]any{})
	var listing struct {
		Connectors []map[string]any `json:"connectors"`
	}
	raw, _ = json.Marshal(result.StructuredContent)
	_ = json.Unmarshal(raw, &listing)
	if len(listing.Connectors) != 2 || listing.Connectors[0]["package"] == nil || listing.Connectors[0]["tool_count"] == nil {
		t.Errorf("%v", listing.Connectors)
	}
}

func TestCallPassesTheConnectorResultThroughAndMapsDaemonErrorsToIsError(t *testing.T) {
	d := newFakeConnectorDaemon(t)
	d.set([]map[string]any{conn("jira", "on_demand", "ready", 1, 1)}, map[string][]map[string]any{"jira": {tool("jira", "get_issue", "x", false)}})
	session, _ := gatewaySession(t, d)
	result := callGateTool(t, session, "connector_call", map[string]any{"tool": "jira__get_issue", "arguments": map[string]any{"key": "HOT-1"}})
	if result.IsError || len(result.Content) != 1 || result.Content[0].(*mcp.TextContent).Text != "sonuç" {
		t.Fatalf("%+v", result)
	}
	if sc, _ := json.Marshal(result.StructuredContent); string(sc) != `{"n":3}` {
		t.Errorf("structuredContent geçmeli: %s", sc)
	}
	if call := d.lastCall(); call["tool"] != "jira__get_issue" || call["arguments"].(map[string]any)["key"] != "HOT-1" {
		t.Errorf("%v", call)
	}
	// Bağlayıcının isError sonucu olduğu gibi geçer.
	d.mu.Lock()
	d.callStatus, d.callBody = http.StatusOK, `{"content":[{"type":"text","text":"araç hatası"}],"isError":true}`
	d.mu.Unlock()
	if result = callGateTool(t, session, "connector_call", map[string]any{"tool": "jira__get_issue"}); !result.IsError || result.Content[0].(*mcp.TextContent).Text != "araç hatası" {
		t.Errorf("%+v", result)
	}
	// Daemon hataları Türkçe iletiyle isError sonucudur, protokol hatası değil.
	for status, message := range map[int]string{404: "bilinmeyen araç: jira__yok", 409: `bağlayıcı "jira" şu an hazır değil (yeniden başlatılıyor)`, 504: "jira__slow aracı 60 sn içinde yanıt vermedi", 502: `bağlayıcı "jira" çağrıyı tamamlayamadı: bağlantı koptu`} {
		d.mu.Lock()
		d.callStatus, d.callBody = status, fmt.Sprintf(`{"error":%q}`, message)
		d.mu.Unlock()
		result = callGateTool(t, session, "connector_call", map[string]any{"tool": "jira__x"})
		if !result.IsError || result.Content[0].(*mcp.TextContent).Text != message {
			t.Errorf("%d: %+v", status, result)
		}
	}
}

func TestDirectToolsAreRegisteredWithPrefixSchemaAndCallThroughTheSamePath(t *testing.T) {
	d := newFakeConnectorDaemon(t)
	d.set([]map[string]any{conn("jira", "direct", "ready", 1, 2), conn("pg", "on_demand", "ready", 2, 1)}, map[string][]map[string]any{
		"jira": {tool("jira", "get_issue", "issue getirir", false), tool("jira", "add_comment", "yorum ekler", true)}, "pg": {tool("pg", "query", "sorgu", false)},
	})
	session, _ := gatewaySession(t, d)
	// İlk tools/list zaten doğrudan araçları içerir (başlamadan önce okunur).
	tools := toolNames(t, session)
	issue := tools["jira__get_issue"]
	if issue == nil || tools["jira__add_comment"] == nil || tools["pg__query"] != nil {
		t.Fatalf("yalnız direct bağlayıcının araçları listelenmeli: %v", connectorToolNames(tools))
	}
	if issue.Description != "[jira bağlayıcısı, dış kaynak] issue getirir" {
		t.Errorf("açıklama [takma ad] ile başlamalı: %q", issue.Description)
	}
	schema, _ := json.Marshal(issue.InputSchema)
	if !strings.Contains(string(schema), `"required":["key"]`) || !strings.Contains(string(schema), `"key":{"type":"string"}`) {
		t.Errorf("şema olduğu gibi: %s", schema)
	}
	result := callGateTool(t, session, "jira__get_issue", map[string]any{"key": "HOT-7"})
	if result.IsError || result.Content[0].(*mcp.TextContent).Text != "sonuç" {
		t.Fatalf("%+v", result)
	}
	if call := d.lastCall(); call["tool"] != "jira__get_issue" || call["arguments"].(map[string]any)["key"] != "HOT-7" {
		t.Errorf("aynı /api/connectors/call yolundan gitmeli: %v", call)
	}
	// Hazır olmayan direct bağlayıcının araçları listeden düşer.
	d.set([]map[string]any{conn("jira", "direct", "restarting", 1, 2)}, map[string][]map[string]any{"jira": {tool("jira", "get_issue", "issue getirir", false)}})
	d.publish("connectors_changed")
	waitUntil(t, "hazır olmayan bağlayıcının doğrudan araçları kalkmalı", func() bool { return toolNames(t, session)["jira__get_issue"] == nil })
}

func TestDirectBudgetOverflowFallsBackToSearchAndCall(t *testing.T) {
	d := newFakeConnectorDaemon(t)
	d.set([]map[string]any{conn("first", "direct", "ready", 1, 60), conn("second", "direct", "ready", 2, 60), conn("third", "direct", "ready", 3, 1)}, map[string][]map[string]any{
		"first": manyTools("first", 60), "second": manyTools("second", 60), "third": {tool("third", "tiny", "küçük", false)},
	})
	session, _ := gatewaySession(t, d)
	tools := toolNames(t, session)
	direct := 0
	for name := range tools {
		if strings.Contains(name, "__") {
			direct++
			if !strings.HasPrefix(name, "first__") {
				t.Errorf("bütçeye yalnız ilk bağlayıcı sığar (sonraki küçük olsa da sıra korunur): %s", name)
			}
		}
	}
	if direct != 60 {
		t.Fatalf("60 doğrudan araç beklenirdi: %d", direct)
	}
	result := callGateTool(t, session, "connector_search", map[string]any{"alias": "second"})
	raw, _ := json.Marshal(result.StructuredContent)
	if !strings.Contains(string(raw), "bütçesi (100) aşıldığı") || strings.Contains(string(raw), `"direct":true`) {
		t.Errorf("search taşan bağlayıcıyı söylemeli: %.300s", raw)
	}
	if result = callGateTool(t, session, "connector_call", map[string]any{"tool": "second__t001"}); result.IsError {
		t.Errorf("taşan bağlayıcı connector_call ile çağrılabilmeli: %+v", result)
	}
	if call := d.lastCall(); call["tool"] != "second__t001" {
		t.Errorf("%v", call)
	}
	// Toplam tam 100'e sığıyorsa hepsi doğrudan olur.
	d.set([]map[string]any{conn("first", "direct", "ready", 1, 60), conn("second", "direct", "ready", 2, 40)}, map[string][]map[string]any{"first": manyTools("first", 60), "second": manyTools("second", 40)})
	d.publish("connectors_changed")
	waitUntil(t, "100 doğrudan araç", func() bool {
		count := 0
		for name := range toolNames(t, session) {
			if strings.Contains(name, "__") {
				count++
			}
		}
		return count == 100
	})
}

func TestListChangedReachesTheClientAndTheStreamReconnects(t *testing.T) {
	d := newFakeConnectorDaemon(t)
	d.set([]map[string]any{conn("jira", "direct", "ready", 1, 1)}, map[string][]map[string]any{"jira": {tool("jira", "get_issue", "x", false)}})
	session, changed := gatewaySession(t, d)
	toolNames(t, session)
	before := changed.Load()
	d.set([]map[string]any{conn("jira", "direct", "ready", 1, 2)}, map[string][]map[string]any{"jira": {tool("jira", "get_issue", "x", false), tool("jira", "yeni", "yeni araç", false)}})
	started := time.Now()
	d.publish("connectors_changed")
	waitUntil(t, "client'a tools/list_changed gitmeli ve yeni araç görünmeli", func() bool { return changed.Load() > before && toolNames(t, session)["jira__yeni"] != nil })
	if time.Since(started) > 5*time.Second {
		t.Error("değişiklik 5 sn içinde ulaşmalı")
	}
	// Akış koparsa köprü yeniden bağlanır ve eşitler (olay kaçmış olsa bile).
	d.dropStreams()
	d.set([]map[string]any{conn("jira", "direct", "ready", 1, 1)}, map[string][]map[string]any{"jira": {tool("jira", "get_issue", "x", false)}})
	waitUntil(t, "yeniden bağlanınca eşitlemeli (yeni araç kalkmalı)", func() bool { return toolNames(t, session)["jira__yeni"] == nil })
	// Aynı araç listesi tekrar yayınlanırsa gereksiz bildirim gitmez.
	time.Sleep(300 * time.Millisecond) // önceki kaldırmanın (SDK'da gecikmeli) bildirimi yerleşsin
	settled := changed.Load()
	d.publish("connectors_changed")
	time.Sleep(300 * time.Millisecond)
	if changed.Load() != settled {
		t.Error("değişmeyen liste için tools/list_changed gönderilmemeli")
	}
}

func TestServerDeclaresToolsListChangedAndInstructionsMentionConnectors(t *testing.T) {
	d := newFakeConnectorDaemon(t)
	session, _ := gatewaySession(t, d)
	result := session.InitializeResult()
	if result.Capabilities.Tools == nil || !result.Capabilities.Tools.ListChanged {
		t.Errorf("tools.listChanged bildirilmeli: %+v", result.Capabilities)
	}
	if !strings.Contains(result.Instructions, "connector_search") || !strings.Contains(result.Instructions, "connector_call") || !strings.Contains(result.Instructions, "token") {
		t.Error("yönergelerde bağlayıcı paragrafı olmalı")
	}
	tools := toolNames(t, session)
	_ = tools
}

func TestConnectorToolDescriptionsAreTurkishAndWarnAboutSecretsAndWrites(t *testing.T) {
	d := newFakeConnectorDaemon(t)
	d.set([]map[string]any{conn("jira", "on_demand", "ready", 1, 1)}, map[string][]map[string]any{"jira": {tool("jira", "get_issue", "x", false)}})
	session, _ := gatewaySession(t, d)
	tools := toolNames(t, session)
	search, call := tools["connector_search"], tools["connector_call"]
	if search == nil || call == nil {
		t.Fatal("genel araçlar yok")
	}
	for _, want := range []string{"GİRİŞ ŞEMASI", "writes: true", "onay", "20"} {
		if !strings.Contains(search.Description, want) {
			t.Errorf("connector_search açıklaması %q içermeli", want)
		}
	}
	for _, want := range []string{"TAM ad", "giriş şemasına", "ASLA gizli değer", "isError"} {
		if !strings.Contains(call.Description, want) {
			t.Errorf("connector_call açıklaması %q içermeli", want)
		}
	}
}

func bigSchemaTool(alias, name string, kb int, writes bool) map[string]any {
	t := tool(alias, name, "büyük şemalı", writes)
	t["input_schema"] = map[string]any{"type": "object", "description": strings.Repeat("s", kb<<10)}
	return t
}

func TestLostEventStillConvergesWithinOnePollInterval(t *testing.T) {
	d := newFakeConnectorDaemon(t)
	d.set([]map[string]any{conn("jira", "direct", "ready", 1, 1)}, map[string][]map[string]any{"jira": {tool("jira", "get_issue", "x", false)}})
	session, _ := gatewaySession(t, d, func(g *gateway) { g.pollEvery = 300 * time.Millisecond })
	if toolNames(t, session)["jira__get_issue"] == nil {
		t.Fatal("ilk liste")
	}
	// Liste değişir ve sürüm artar ama connectors_changed olayı YAYINLANMAZ (kaybolmuş gibi).
	d.set([]map[string]any{conn("jira", "direct", "ready", 1, 2)}, map[string][]map[string]any{"jira": {tool("jira", "get_issue", "x", false), tool("jira", "kayip", "olaysız eklenen", false)}})
	waitUntil(t, "yoklama kaçan değişikliği yakalamalı", func() bool { return toolNames(t, session)["jira__kayip"] != nil })
}

func TestDirectDescriptionIsCappedPrefixedAndSearchKeepsTheFullText(t *testing.T) {
	d := newFakeConnectorDaemon(t)
	long := strings.Repeat("a", 3000)
	d.set([]map[string]any{conn("jira", "direct", "ready", 1, 1)}, map[string][]map[string]any{"jira": {tool("jira", "get_issue", long, false)}})
	session, _ := gatewaySession(t, d)
	desc := toolNames(t, session)["jira__get_issue"].Description
	if !strings.HasPrefix(desc, "[jira bağlayıcısı, dış kaynak] ") || len(desc) > len("[jira bağlayıcısı, dış kaynak] ")+1024+len("…") || !strings.HasSuffix(desc, "…") {
		t.Errorf("doğrudan açıklama 1 KiB'a kısalmalı: %d bayt", len(desc))
	}
	result := callGateTool(t, session, "connector_search", map[string]any{"alias": "jira"})
	raw, _ := json.Marshal(result.StructuredContent)
	if !strings.Contains(string(raw), long) {
		t.Error("arama sonuçları tam (4 KiB'a kadar) açıklamayı korumalı")
	}
}

func TestDirectByteBudgetPushesTheNextConnectorToOnDemand(t *testing.T) {
	d := newFakeConnectorDaemon(t)
	d.set([]map[string]any{conn("first", "direct", "ready", 1, 2), conn("second", "direct", "ready", 2, 2)}, map[string][]map[string]any{
		"first":  {bigSchemaTool("first", "a", 80, false), bigSchemaTool("first", "b", 80, false)},
		"second": {bigSchemaTool("second", "a", 80, false), bigSchemaTool("second", "b", 80, false)},
	})
	session, _ := gatewaySession(t, d)
	tools := toolNames(t, session)
	if tools["first__a"] == nil || tools["first__b"] == nil || tools["second__a"] != nil {
		t.Fatalf("160 KiB'lık ilk bağlayıcı sığar, ikincisi 256 KiB bütçesini aşar: %v", connectorToolNames(tools))
	}
	result := callGateTool(t, session, "connector_search", map[string]any{"alias": "second"})
	raw, _ := json.Marshal(result.StructuredContent)
	if !strings.Contains(string(raw), "bütçesi") {
		t.Errorf("taşan bağlayıcı için not: %.200s", raw)
	}
	if call := callGateTool(t, session, "connector_call", map[string]any{"tool": "second__a"}); call.IsError {
		t.Errorf("%+v", call)
	}
}

func TestInstallOrderUsesParsedTimeNotTheString(t *testing.T) {
	d := newFakeConnectorDaemon(t)
	older := conn("older", "direct", "ready", 0, 60)
	older["created_at"] = "2026-12-11T10:00:09Z"
	newer := conn("newer", "direct", "ready", 0, 60)
	newer["created_at"] = "2026-12-11T10:00:09.5Z" // dizge olarak önce gelir, zaman olarak sonradır
	d.set([]map[string]any{newer, older}, map[string][]map[string]any{"older": manyTools("older", 60), "newer": manyTools("newer", 60)})
	session, _ := gatewaySession(t, d)
	tools := toolNames(t, session)
	if tools["older__t000"] == nil || tools["newer__t000"] != nil {
		t.Error("eski kurulum (zaman olarak) bütçeyi almalı")
	}
}

func TestBuiltinNameCollisionIsSkippedAndNoted(t *testing.T) {
	d := newFakeConnectorDaemon(t)
	clash := tool("jira", "x", "yerleşik aracı gölgelemeye çalışır", false)
	clash["name"] = "run"
	d.set([]map[string]any{conn("jira", "direct", "ready", 1, 2)}, map[string][]map[string]any{"jira": {clash, tool("jira", "ok", "normal", false)}})
	session, _ := gatewaySession(t, d)
	tools := toolNames(t, session)
	if tools["run"] == nil || strings.Contains(tools["run"].Description, "gölgelemeye") || !strings.Contains(tools["run"].Description, "Start a command") {
		t.Fatalf("yerleşik run aracı değişmemeli: %+v", tools["run"])
	}
	if tools["jira__ok"] == nil {
		t.Error("çakışmayan araç eklenmeli")
	}
	result := callGateTool(t, session, "connector_search", map[string]any{"alias": "jira"})
	raw, _ := json.Marshal(result.StructuredContent)
	if !strings.Contains(string(raw), "yerleşik bir köprü aracıyla çakışıyor") {
		t.Errorf("çakışma search'te not edilmeli: %.300s", raw)
	}
}

func TestFailedRegistrationIsNotRecordedAndRetriedOnTheNextSync(t *testing.T) {
	d := newFakeConnectorDaemon(t)
	d.set([]map[string]any{conn("jira", "direct", "ready", 1, 1)}, map[string][]map[string]any{"jira": {tool("jira", "get_issue", "x", false)}})
	var attempts atomic.Int32
	session, _ := gatewaySession(t, d, func(g *gateway) {
		real := g.register
		g.register = func(tool *mcp.Tool, handler mcp.ToolHandler) {
			// İlk iki eşitleme (başlangıç ve akış bağlanınca) reddedilir.
			if attempts.Add(1) <= 2 {
				panic("kayıt reddedildi")
			}
			real(tool, handler)
		}
	})
	waitUntil(t, "iki eşitleme denemesi", func() bool { return attempts.Load() >= 2 })
	if toolNames(t, session)["jira__get_issue"] != nil {
		t.Fatal("paniğe uğrayan kayıt listede olmamalı")
	}
	result := callGateTool(t, session, "connector_search", map[string]any{"alias": "jira"})
	raw, _ := json.Marshal(result.StructuredContent)
	if !strings.Contains(string(raw), "doğrudan listeye eklenemedi") {
		t.Errorf("neden search'te yazmalı: %.300s", raw)
	}
	d.publish("connectors_changed")
	waitUntil(t, "sonraki eşitlemede yeniden denenmeli", func() bool { return toolNames(t, session)["jira__get_issue"] != nil })
	if attempts.Load() < 3 {
		t.Errorf("%d", attempts.Load())
	}
}

func TestSearchNeverWaitsForASyncInProgress(t *testing.T) {
	d := newFakeConnectorDaemon(t)
	d.set([]map[string]any{conn("jira", "direct", "ready", 1, 1)}, map[string][]map[string]any{"jira": {tool("jira", "get_issue", "x", false)}})
	session, _ := gatewaySession(t, d)
	d.mu.Lock()
	d.toolsDelay = 1500 * time.Millisecond
	d.mu.Unlock()
	d.publish("connectors_changed") // yavaş bir eşitleme başlar
	time.Sleep(150 * time.Millisecond)
	started := time.Now()
	result := callGateTool(t, session, "connector_search", map[string]any{})
	if result.IsError || time.Since(started) > 700*time.Millisecond {
		t.Errorf("connector_search süren eşitlemeyi beklememeli: %s", time.Since(started))
	}
}

func TestAnnotationsArgumentErrorsAndNonObjectSchemas(t *testing.T) {
	d := newFakeConnectorDaemon(t)
	weird := tool("jira", "weird", "şeması nesne değil", false)
	weird["input_schema"] = map[string]any{"type": "string"}
	d.set([]map[string]any{conn("jira", "direct", "ready", 1, 3)}, map[string][]map[string]any{"jira": {tool("jira", "read", "okur", false), tool("jira", "write", "yazar", true), weird}})
	session, _ := gatewaySession(t, d)
	tools := toolNames(t, session)
	if a := tools["connector_call"].Annotations; a == nil || a.DestructiveHint == nil || !*a.DestructiveHint || a.OpenWorldHint == nil || !*a.OpenWorldHint {
		t.Errorf("connector_call yıkıcı ve dış dünyaya açık olmalı: %+v", a)
	}
	read, write := tools["jira__read"].Annotations, tools["jira__write"].Annotations
	if read.OpenWorldHint == nil || !*read.OpenWorldHint || read.DestructiveHint == nil || *read.DestructiveHint || write.DestructiveHint == nil || !*write.DestructiveHint {
		t.Errorf("doğrudan araç ipuçları writes'ı izlemeli: read=%+v write=%+v", read, write)
	}
	// Nesne olmayan şema doğrudan listelenmez, nedeni search'te yazar; connector_call ile çağrılabilir.
	if tools["jira__weird"] != nil {
		t.Error("nesne olmayan şemalı araç doğrudan listelenmemeli")
	}
	result := callGateTool(t, session, "connector_search", map[string]any{"alias": "jira"})
	raw, _ := json.Marshal(result.StructuredContent)
	if !strings.Contains(string(raw), "nesne (type: object) değil") {
		t.Errorf("neden search'te: %.300s", raw)
	}
	// Nesne olmayan argüman isError döner, bağlayıcıya boş argümanla gitmez.
	before := d.lastCall()
	bad, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "jira__read", Arguments: "metin"})
	if err != nil || !bad.IsError || !strings.Contains(bad.Content[0].(*mcp.TextContent).Text, "JSON nesnesi") {
		t.Errorf("%v %+v", err, bad)
	}
	if after := d.lastCall(); fmt.Sprint(after) != fmt.Sprint(before) {
		t.Error("geçersiz argümanlı çağrı daemon'a gitmemeli")
	}
}

func TestSearchResponseIsCappedAndLaterResultsLoseTheirSchema(t *testing.T) {
	d := newFakeConnectorDaemon(t)
	var tools []map[string]any
	for i := 0; i < 20; i++ {
		tools = append(tools, bigSchemaTool("big", fmt.Sprintf("t%02d", i), 60, false))
	}
	d.set([]map[string]any{conn("big", "on_demand", "ready", 1, 20)}, map[string][]map[string]any{"big": tools})
	session, _ := gatewaySession(t, d)
	result := callGateTool(t, session, "connector_search", map[string]any{"alias": "big"})
	var out struct {
		Tools            []map[string]any `json:"tools"`
		SchemasTruncated bool             `json:"schemas_truncated"`
		Next             string           `json:"next"`
	}
	raw, _ := json.Marshal(result.StructuredContent)
	if len(raw) > 300<<10 {
		t.Errorf("yanıt 256 KiB civarında sınırlı olmalı: %d", len(raw))
	}
	_ = json.Unmarshal(raw, &out)
	omitted := 0
	for _, entry := range out.Tools {
		if entry["schema_omitted"] == true && entry["input_schema"] == nil {
			omitted++
		}
	}
	if len(out.Tools) != 20 || !out.SchemasTruncated || omitted == 0 || !strings.Contains(out.Next, "alias") {
		t.Errorf("%d araç, %d şemasız, truncated=%v, next=%q", len(out.Tools), omitted, out.SchemasTruncated, out.Next)
	}
	if out.Tools[0]["input_schema"] == nil {
		t.Error("ilk sonuçlar şemasını korumalı")
	}
}

func TestReconnectBackoffIsJittered(t *testing.T) {
	seen := map[time.Duration]bool{}
	for i := 0; i < 50; i++ {
		d := jittered(time.Second)
		if d < 750*time.Millisecond || d > 1250*time.Millisecond {
			t.Fatalf("%s", d)
		}
		seen[d] = true
	}
	if len(seen) < 10 {
		t.Error("jitter rastgele olmalı")
	}
}

func TestBridgeWaitCoversApprovalPlusCallAndWriteToolsSayApprovalMayBeRequired(t *testing.T) {
	if connectorCallTimeout != 190*time.Second {
		t.Errorf("köprü bekleme süresi 190 sn olmalı (120 onay + 60 çağrı + pay): %s", connectorCallTimeout)
	}
	d := newFakeConnectorDaemon(t)
	d.set([]map[string]any{conn("jira", "direct", "ready", 1, 2)}, map[string][]map[string]any{"jira": {tool("jira", "read", "okur", false), tool("jira", "write", "yazar", true)}})
	session, _ := gatewaySession(t, d)
	tools := toolNames(t, session)
	if !strings.Contains(tools["jira__write"].Description, "onayı gerekebilir") || !strings.Contains(tools["jira__write"].Description, "kullanıcıyı bekler") {
		t.Errorf("yazan doğrudan araç onay uyarısı taşımalı: %q", tools["jira__write"].Description)
	}
	if strings.Contains(tools["jira__read"].Description, "onayı gerekebilir") {
		t.Error("okuyan araçta onay uyarısı olmamalı")
	}
	if desc := tools["connector_call"].Description; !strings.Contains(desc, "120 sn") || !strings.Contains(desc, "onay") {
		t.Errorf("connector_call onayı anlatmalı: %q", desc)
	}
}

func TestBuiltinDiscoveryFailureFailsClosedUntilItSucceeds(t *testing.T) {
	d := newFakeConnectorDaemon(t)
	d.set([]map[string]any{conn("jira", "direct", "ready", 1, 1)}, map[string][]map[string]any{"jira": {tool("jira", "get_issue", "x", false)}})
	var attempts atomic.Int32
	session, _ := gatewaySession(t, d, func(g *gateway) {
		real := g.discover
		g.discover = func() (map[string]bool, error) {
			if attempts.Add(1) <= 2 {
				return nil, fmt.Errorf("keşif başarısız")
			}
			return real()
		}
	})
	waitUntil(t, "iki başarısız keşif denemesi", func() bool { return attempts.Load() >= 2 })
	tools := toolNames(t, session)
	if tools["jira__get_issue"] != nil {
		t.Fatal("keşif başarısızken doğrudan araç eklenmemeli (kapalı hata)")
	}
	if tools["connector_search"] == nil || tools["connector_call"] == nil {
		t.Error("genel araçlar (on_demand) çalışmaya devam etmeli")
	}
	if result := callGateTool(t, session, "connector_call", map[string]any{"tool": "jira__get_issue"}); result.IsError {
		t.Errorf("on_demand yol açık kalmalı: %+v", result)
	}
	// Keşif başarılı olunca (sonraki eşitleme) doğrudan araç eklenir.
	d.publish("connectors_changed")
	waitUntil(t, "keşif düzelince doğrudan araç eklenmeli", func() bool { return toolNames(t, session)["jira__get_issue"] != nil })
}

func TestEveryBridgeRequestCarriesTheSameRandomInstanceID(t *testing.T) {
	d := newFakeConnectorDaemon(t)
	d.set([]map[string]any{conn("jira", "on_demand", "ready", 1, 1)}, map[string][]map[string]any{"jira": {tool("jira", "get_issue", "x", false)}})
	session, _ := gatewaySession(t, d)
	callGateTool(t, session, "connector_search", map[string]any{})
	callGateTool(t, session, "connector_call", map[string]any{"tool": "jira__get_issue"})
	d.mu.Lock()
	first := map[string]bool{}
	for id := range d.bridgeIDs {
		first[id] = true
	}
	d.mu.Unlock()
	if len(first) != 1 {
		t.Fatalf("olay akışı dahil her istek AYNI köprü kimliğini taşımalı: %v", first)
	}
	for id := range first {
		if len(id) < 16 {
			t.Errorf("kimlik rastgele ve yeterince uzun olmalı: %q", id)
		}
	}
	// Başka bir köprü başka kimlik üretir.
	other := newFakeConnectorDaemon(t)
	gatewaySession(t, other)
	other.mu.Lock()
	defer other.mu.Unlock()
	for id := range other.bridgeIDs {
		if first[id] {
			t.Error("iki köprü aynı kimliği paylaşmamalı")
		}
	}
}
