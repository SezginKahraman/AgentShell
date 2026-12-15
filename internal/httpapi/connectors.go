package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/connectors"
	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/events"
	"github.com/agentshell/agentshell/internal/marketplace"
	runtimepkg "github.com/agentshell/agentshell/internal/runtime"
	"github.com/agentshell/agentshell/internal/store"
)

// MCP bağlayıcıları (M2.1): daemon bağlayıcıların tek sahibidir. Bu dosya stdio sürecini görünür bir Run olarak başlatan bağlantıyı, bağlayıcı kayıtlarının Platform uçlarını ve
// /api/connectors uçlarını taşır. Köprü (agentshell mcp) burada hiçbir şey çalıştırmaz.

// liveLauncher connectors.Launcher'ın gerçek uygulamasıdır: süreç kind "connector" bir Run'dır (Active Runs'ta süreç ağacıyla görünür). stdin/stdout JSON-RPC kanalıdır ve
// günlüğe yazılmaz; stderr her Run gibi gizli değerler maskelenerek günlüğe gider. Ortam: temiz ortam + PATH + bildirimdeki değerler; gizli ortam Run kaydına yazılmaz (TransientEnv).
type liveLauncher struct{ s *Server }

// shellQuoteJoin argv'yi kabuk-tırnaklı tek bir gösterim dizgesine çevirir: boşluk, $, ;, | gibi karakterler taşıyan her öğe tek tırnaklanır, böylece dizge yanlışlıkla bile bir kabuğa verilse argümanlar
// yorumlanmaz. Dizge YALNIZ gösterimdir; çalıştırma her zaman Argv ile doğrudan exec'tir.
func shellQuoteJoin(argv []string) string {
	parts := make([]string, len(argv))
	for i, arg := range argv {
		parts[i] = shellQuote(arg)
	}
	return strings.Join(parts, " ")
}

func shellQuote(arg string) string {
	if arg != "" && strings.Trim(arg, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_@%+=:,./-") == "" {
		return arg
	}
	return "'" + strings.ReplaceAll(arg, "'", `'\''`) + "'"
}

func (l liveLauncher) StartStdio(ctx context.Context, spec connectors.StdioSpec) (*connectors.StdioProc, error) {
	pipes := &domain.StdioPipes{}
	argv := append([]string{spec.Command}, spec.Args...)
	run, err := l.s.manager.Start(ctx, domain.StartSpec{
		Command: shellQuoteJoin(argv), Argv: argv, Cwd: spec.Dir, Label: spec.Label, Kind: "connector", Source: "marketplace",
		Env: spec.Env, TransientEnv: spec.SecretEnv, CleanEnv: true, Pipes: pipes, Test: spec.Test,
	})
	if err != nil {
		return nil, err
	}
	runID := run.ID
	manager := l.s.manager
	return &connectors.StdioProc{
		RunID: runID, Stdin: pipes.Stdin, Stdout: pipes.Stdout,
		Stop: func(stopCtx context.Context) {
			_, _ = manager.Stop(stopCtx, runID)
			// Ebeveyn boru uçları açıkça kapatılır (SDK oturumu kapatmadıysa dosya tanıtıcısı sızmasın).
			_ = pipes.Stdin.Close()
			_ = pipes.Stdout.Close()
			for {
				current, getErr := manager.Store().Run(context.Background(), runID)
				if getErr != nil || !current.Active() {
					return
				}
				select {
				case <-stopCtx.Done():
					return
				case <-time.After(20 * time.Millisecond):
				}
			}
		},
	}, nil
}

func (p livePlatform) CreateConnector(ctx context.Context, rec domain.Connector, shortID string) (string, error) {
	rec.ID = runtimepkg.NewID("cn")
	created, err := p.s.connectors.Create(ctx, rec, shortID)
	if err != nil {
		return "", err
	}
	return created.ID, nil
}

func (p livePlatform) UpdateConnector(ctx context.Context, id string, rec domain.Connector) error {
	return p.s.connectors.Update(ctx, id, rec)
}

func (p livePlatform) ConnectConnector(ctx context.Context, id string) marketplace.ConnectResult {
	outcome := p.s.connectors.Connect(ctx, id)
	return marketplace.ConnectResult{Status: outcome.Status, Reason: outcome.Reason}
}

func (p livePlatform) ConnectorState(_ context.Context, id string) (string, string) {
	state, reason, _ := p.s.connectors.State(id)
	return state, reason
}

func (p livePlatform) ConnectorCapability(ctx context.Context, id string) (string, error) {
	rec, err := p.s.store.Connector(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return rec.CapabilityID, nil
}

func (p livePlatform) DeleteConnector(ctx context.Context, id string) error {
	if p.s.connectors == nil {
		// Bağlayıcı yöneticisi henüz kurulmadı (açılış süpürmesi): yalnız kayıt silinir.
		err := p.s.store.DeleteConnector(ctx, id)
		if errors.Is(err, store.ErrNotFound) {
			return nil
		}
		return err
	}
	return p.s.connectors.Delete(ctx, id)
}

// attachConnectors bağlayıcı yöneticisini kurar, kapanışa ve açılışa bağlar. Açılışta hazır ve hazır-değil örneklerin bağlayıcıları arka planda yeniden bağlanır.
func attachConnectors(server *Server, service *marketplace.Service) {
	server.connectors = connectors.NewManager(connectors.Config{
		// Bağlayıcı durumu, araç önbelleği ya da gösterimi değişince köprüler (ve panel) listelerini tazelesin: SSE'de connectors_changed.
		OnChange: func() { server.bus.Publish(events.Event{Type: "connectors_changed", Data: map[string]any{}}) },
		Repo:     server.store, Values: service.ConnectorValues, Launcher: liveLauncher{s: server}, Scrub: service.Scrub, OnStatus: server.connectorStatus, Verify: func(ctx context.Context, instanceID string) error {
			// Yalnız özet UYUŞMAZLIĞI kalıcıdır; okuma hatası geçicidir ve yeniden denenir.
			err := service.VerifyInstance(ctx, instanceID)
			if errors.Is(err, marketplace.ErrInstanceChanged) {
				return connectors.Permanent(err)
			}
			return err
		},
		InstanceState: func(ctx context.Context, instanceID string) (string, string, bool) {
			instance, err := server.store.PackageInstance(ctx, instanceID)
			if err != nil || instance.Test {
				return "", "", false // deneme kurulumları açılışta yeniden bağlanmaz (süpürme kaldırır)
			}
			return instance.Status, instance.StatusReason, true
		},
	})
	// Yazma onayı (kanca, çağrıdan önce bekler), çağrı kaydı ve olayı (gözlemci, çağrıdan sonra): bağlayıcı yöneticisinin tek çağrı yoluna bağlanır.
	server.approvals = connectors.NewApprovals(0, func(a connectors.Approval) {
		server.bus.Publish(events.Event{Type: "connector_approval", Data: map[string]any{"id": a.ID, "alias": a.Alias, "tool": a.Tool, "status": a.Status}})
	})
	server.connectors.SetHook(server.connectorHook)
	server.connectors.SetObserver(server.connectorObserver)
	// Kapanışta bekleyen onaylar unavailable çözülür (çağrılar isError döner), sonra bağlayıcılar durur.
	server.manager.OnClose(server.approvals.Shutdown)
	server.manager.OnClose(server.connectors.Close)
	_ = server.connectors.Resume(context.Background())
}

// connectorStatus bağlayıcı kendiliğinden bir durum belirlediğinde (açılış denetimi, art arda çökme, yeniden etkinleştirme) örneğin durumunu yazar. Kurulum işi sürerken (installing)
// işin kendi sonucu yazılır, buradan ezilmez.
func (s *Server) connectorStatus(instanceID, status, reason string) {
	// Yalnız durum ve neden, yalnız örnek varsa ve kurulum işi sürmüyorsa yazılır (tüm satırı oku-yaz yapmak eşzamanlı güncellemeyi ezerdi).
	_, _ = s.store.UpdatePackageInstanceStatus(context.Background(), instanceID, status, s.installs.Scrub(reason))
}

type connectorView struct {
	connectors.Info
	Package    string `json:"package"`
	InstanceNo string `json:"instance_short_id,omitempty"`
	// WriteApproval yazan araçların onay isteyip istemediğidir; HasWrites bildirimde writes olup olmadığıdır.
	WriteApproval bool `json:"write_approval"`
	HasWrites     bool `json:"has_writes"`
}

// connectorsAPI /api/connectors: listeleme, araç arama ve çağrı ajanlara da açıktır (ajanın gördüğü tek yüzeydir); etkinleştirme yalnız panelden.
func (s *Server) connectorsAPI(w http.ResponseWriter, r *http.Request, rest []string) {
	if s.connectors == nil {
		writeError(w, http.StatusServiceUnavailable, "bağlayıcılar yapılandırılmadı")
		return
	}
	switch {
	case len(rest) == 0 && r.Method == http.MethodGet:
		infos := s.connectors.List()
		// Deneme kurulumlarının (package_test) bağlayıcıları listede görünmez.
		_, testInstances := s.testInstanceObjects(r.Context())
		visibleInfos := infos[:0:0]
		for _, info := range infos {
			if !testInstances[info.InstanceID] {
				visibleInfos = append(visibleInfos, info)
			}
		}
		infos = visibleInfos
		views := make([]connectorView, len(infos))
		unverified := s.unverifiedConnectors(r)
		for i, info := range infos {
			views[i] = connectorView{Info: info}
			// Doğrulanmamış kaynağın bağlayıcı nedeni (sunucunun kendi hata metni) ajanlara yalnız sabit metin olarak gider; ayrıntı panelde kalır.
			if unverified[info.Alias] && info.Reason != "" {
				views[i].Info.Reason = marketplace.UntrustedConnectorReason
			}
			if instance, err := s.store.PackageInstance(r.Context(), info.InstanceID); err == nil {
				views[i].Package, views[i].InstanceNo = instance.Name, instance.ShortID
			}
			if rec, ok := s.connectorRecord(r.Context(), info.Alias); ok {
				views[i].HasWrites = len(rec.Writes) > 0
			}
			views[i].WriteApproval = s.writeApprovalEnabled(r.Context(), info.Alias)
		}
		writeJSON(w, http.StatusOK, map[string]any{"connectors": views, "version": s.connectors.Version()})
	case len(rest) == 1 && rest[0] == "tools" && r.Method == http.MethodGet:
		query := r.URL.Query()
		unverified := s.unverifiedConnectors(r)
		tools := s.connectors.ToolsMatching(query.Get("query"), query.Get("alias"), query.Get("exposure"), func(alias string) bool { return unverified[alias] })
		if tools == nil {
			tools = []connectors.ToolInfo{}
		}
		if _, testInstances := s.testInstanceObjects(r.Context()); len(testInstances) > 0 {
			testAliases := map[string]bool{}
			for _, info := range s.connectors.List() {
				if testInstances[info.InstanceID] {
					testAliases[info.Alias] = true
				}
			}
			visibleTools := tools[:0:0]
			for _, tool := range tools {
				if !testAliases[tool.Alias] {
					visibleTools = append(visibleTools, tool)
				}
			}
			tools = visibleTools
		}
		// Doğrulanmamış bağlayıcıların araçları üçüncü taraf metnidir: ajanlara yalnız tanımlayıcı biçimli araç adı ve YALNIZ tür yapısı gider (açıklama, default, enum, const, pattern, title... yok); adı uymayan
		// araç ya da adı uymayan zorunlu özellik taşıyan araç gizlenir. Panel tam metni görür.
		if len(unverified) > 0 {
			visible := tools[:0:0]
			for _, tool := range tools {
				if !unverified[tool.Alias] {
					visible = append(visible, tool)
					continue
				}
				schema, ok := marketplace.AgentToolSchema(tool.InputSchema)
				if !ok || !marketplace.ValidToolIdent(tool.Tool) {
					continue
				}
				tool.Description, tool.InputSchema = marketplace.UntrustedToolDescription, schema
				visible = append(visible, tool)
			}
			tools = visible
		}
		// Liste (sorgulu ya da sorgusuz) en çok maxConnectorTools araç döner (şemalarıyla yanıt büyümesin); kesildiyse truncated true. offset sonraki sayfayı verir (köprü eşitlemesi sayfalar).
		if offset, err := strconv.Atoi(query.Get("offset")); err == nil && offset > 0 {
			if offset > len(tools) {
				offset = len(tools)
			}
			tools = tools[offset:]
		}
		truncated := false
		if len(tools) > maxConnectorTools {
			tools, truncated = tools[:maxConnectorTools], true
		}
		writeJSON(w, http.StatusOK, map[string]any{"tools": tools, "truncated": truncated})
	case len(rest) == 1 && rest[0] == "call" && r.Method == http.MethodPost:
		s.connectorCall(w, r)
	case len(rest) == 2 && rest[1] == "calls" && r.Method == http.MethodGet:
		s.connectorCallsAPI(w, r, rest[0])
	case len(rest) == 2 && rest[1] == "settings" && r.Method == http.MethodPut:
		s.connectorSettingsAPI(w, r, rest[0])
	case len(rest) == 2 && rest[1] == "enable" && r.Method == http.MethodPost:
		if !s.dashboardOnly(w, r) {
			return
		}
		switch err := s.connectors.Enable(rest[0]); {
		case err == nil:
			writeJSON(w, http.StatusAccepted, map[string]string{"status": "enabling"})
		case errors.Is(err, connectors.ErrUnknownConnector):
			writeError(w, http.StatusNotFound, "bağlayıcı bulunamadı")
		case errors.Is(err, connectors.ErrNotDisabled):
			writeError(w, http.StatusConflict, err.Error())
		default:
			fail(w, err)
		}
	default:
		writeError(w, http.StatusNotFound, "not found")
	}
}

// unverifiedConnectors ajan (panel dışı) isteklerinde, kaynağı doğrulanmamış (Docker Hub, MCP Registry) örneklere ait bağlayıcı takma adlarını verir; panel isteğinde boştur (panel her şeyi görür).
func (s *Server) unverifiedConnectors(r *http.Request) map[string]bool {
	out := map[string]bool{}
	if s.dashboardRequest(r) {
		return out
	}
	records, err := s.store.Connectors(r.Context())
	if err != nil {
		return out
	}
	sources := map[string]string{}
	if instances, instErr := s.store.PackageInstances(r.Context()); instErr == nil {
		for _, instance := range instances {
			sources[instance.ID] = instance.Source
		}
	}
	for _, rec := range records {
		if marketplace.IsExternalSource(sources[rec.InstanceID]) {
			out[rec.Alias] = true
		}
	}
	return out
}

// maxConnectorTools GET /api/connectors/tools yanıtındaki araç üst sınırıdır.
const maxConnectorTools = 200

type connectorCallBody struct {
	Tool      string         `json:"tool"`
	Arguments map[string]any `json:"arguments"`
}

// connectorCall POST /api/connectors/call: gösterilen adı çözer, aracı 60 sn zaman aşımıyla çağırır ve MCP sonucunu olduğu gibi döner. Bilinmeyen araç 404, hazır olmayan bağlayıcı 409,
// zaman aşımı 504 (Türkçe ileti), taşıma hatası 502.
func (s *Server) connectorCall(w http.ResponseWriter, r *http.Request) {
	var body connectorCallBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil || strings.TrimSpace(body.Tool) == "" {
		writeError(w, http.StatusBadRequest, "tool ve arguments gövdesi gerekli")
		return
	}
	// Çağıran sunucu tarafında türetilir (M1.3 ile aynı): panel korumasından geçen "panel", MCP istemcisi başlığı "ajan:<istemci>", başlıksız "ajan".
	ctx := connectors.WithBridge(connectors.WithCaller(r.Context(), s.requestedBy(r)), bridgeIDOf(r))
	result, err := s.connectors.Call(ctx, body.Tool, body.Arguments)
	var notReady *connectors.NotReadyError
	var timeout *connectors.TimeoutError
	var callErr *connectors.CallError
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, result)
	case isApprovalOutcome(err):
		// Ret, onay zaman aşımı ve kapanış, çağıranın okuyacağı Türkçe iletiyle isError SONUCUdur (HTTP hatası değil).
		payload, _ := connectorErrorResult(err)
		writeJSON(w, http.StatusOK, payload)
	case errors.Is(err, connectors.ErrUnknownTool):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.As(err, &notReady):
		// Doğrulanmamış kaynağın hazır olmama nedeni sunucunun kendi metnidir: ajana yalnız durum etiketi ve sabit metin gider.
		if s.unverifiedConnectors(r)[notReady.Alias] {
			writeError(w, http.StatusConflict, fmt.Sprintf("bağlayıcı %q şu an hazır değil; %s", notReady.Alias, marketplace.UntrustedConnectorReason))
			return
		}
		writeError(w, http.StatusConflict, err.Error())
	case errors.As(err, &timeout):
		writeError(w, http.StatusGatewayTimeout, err.Error())
	case errors.As(err, &callErr):
		if s.unverifiedConnectors(r)[callErr.Alias] {
			writeError(w, http.StatusBadGateway, fmt.Sprintf("bağlayıcı %q çağrısı başarısız; %s", callErr.Alias, marketplace.UntrustedConnectorReason))
			return
		}
		writeError(w, http.StatusBadGateway, err.Error())
	default:
		fail(w, err)
	}
}

func isApprovalOutcome(err error) bool {
	_, ok := connectorErrorResult(err)
	return ok
}

// testInstanceObjects deneme kurulumlarının (test bayraklı örnekler) nesne ve örnek kimliklerini döner; okunamazsa boş (listeler süzülmeden döner, hata saklanmaz).
func (s *Server) testInstanceObjects(ctx context.Context) (objects, instances map[string]bool) {
	objects, instances, err := s.store.TestInstanceObjects(ctx)
	if err != nil {
		return map[string]bool{}, map[string]bool{}
	}
	return objects, instances
}
