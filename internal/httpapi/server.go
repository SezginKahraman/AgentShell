package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/chat"
	"github.com/agentshell/agentshell/internal/claudeplugin"
	"github.com/agentshell/agentshell/internal/connectors"
	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/events"
	"github.com/agentshell/agentshell/internal/lifecycle"
	"github.com/agentshell/agentshell/internal/marketplace"
	runtimepkg "github.com/agentshell/agentshell/internal/runtime"
	"github.com/agentshell/agentshell/internal/store"
)

type Server struct {
	manager *runtimepkg.Manager
	store   *store.Store
	bus     *events.Bus
	web     fs.FS
	runtime *lifecycle.Controller
	// listenAddr kurulacak hook adresini türetmek için dinlenen adrestir (host:port).
	listenAddr string
	// claudeSettingsPath hook kurulumunun yazdığı Claude Code ayar dosyasıdır (~/.claude/settings.json).
	claudeSettingsPath string
	// plugin ve repair Claude Code eklentisinin kurulum ve onarım örnekleridir; main ve uçlar aynı örnekleri kullanır.
	plugin *claudeplugin.Service
	repair *claudeplugin.Repair
	// chats web'den başlatılan Claude sohbetlerinin çalıştırıcısıdır (nil ise /api/chats 503 döner).
	chats *chat.Runner
	// market pazar yeri kaynaklarıdır (nil ise /api/marketplace/packages 503 döner).
	market *marketplace.Registry
	// installs pazar yeri kurulum hizmetidir (nil ise /api/marketplace/installs ve /instances 503 döner).
	installs *marketplace.Service
	// connectors MCP bağlayıcılarının yöneticisidir (kurulum hizmetiyle birlikte kurulur; nil ise /api/connectors 503 döner).
	connectors *connectors.Manager
	// approvals bağlayıcı yazma onaylarıdır (bellekte; kapanışta bekleyenler unavailable çözülür).
	approvals *connectors.Approvals
	// folders klasör açma komutunun çalıştırıcısıdır (boşsa gerçek komut kullanılır).
	folders folderExec
}

type Option func(*Server)

func WithRuntime(runtime *lifecycle.Controller) Option {
	return func(server *Server) { server.runtime = runtime }
}

// WithListenAddr Runtime'ın dinlediği adresi (host:port) bildirir; hook kurulumu bu adresi kullanır.
func WithListenAddr(addr string) Option {
	return func(server *Server) { server.listenAddr = addr }
}

// WithClaudeSettingsPath hook kurulumunun okuyup yazacağı Claude Code ayar dosyasını belirler.
func WithClaudeSettingsPath(path string) Option {
	return func(server *Server) { server.claudeSettingsPath = path }
}

// WithClaudePlugin eklenti kurulum servisini ve onarım döngüsünü uçlara bağlar (onarım nil olabilir).
func WithClaudePlugin(plugin *claudeplugin.Service, repair *claudeplugin.Repair) Option {
	return func(server *Server) { server.plugin, server.repair = plugin, repair }
}

func New(m *runtimepkg.Manager, web fs.FS, options ...Option) http.Handler {
	server := &Server{manager: m, store: m.Store(), bus: m.Bus(), web: web}
	for _, option := range options {
		option(server)
	}
	return server.handler()
}

func (s *Server) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		if !allowedOrigin(r) {
			writeError(w, http.StatusForbidden, "origin is not allowed")
			return
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			if source := r.Header.Get("X-AgentShell-MCP-Client"); source != "" {
				r = r.WithContext(runtimepkg.WithRunSource(r.Context(), source))
			}
			s.api(w, r)
			return
		}
		s.static(w, r)
	})
}
func allowedOrigin(r *http.Request) bool {
	o := r.Header.Get("Origin")
	return o == "" || strings.HasPrefix(o, "http://127.0.0.1:") || strings.HasPrefix(o, "http://localhost:")
}

func (s *Server) api(w http.ResponseWriter, r *http.Request) {
	parts := split(r.URL.Path)
	if len(parts) < 2 {
		writeError(w, 404, "not found")
		return
	}
	switch parts[1] {
	case "health":
		if r.Method == http.MethodGet {
			e := s.store.Ping(r.Context())
			if e != nil {
				writeError(w, 500, e.Error())
			} else {
				result := map[string]any{"status": "ok"}
				if s.runtime != nil {
					runtime := s.runtimeSnapshot(r.Context())
					result["runtime_status"] = runtime.Status
					result["instance_id"] = runtime.InstanceID
				}
				writeJSON(w, 200, result)
			}
			return
		}
	case "runtime":
		s.runtimeAPI(w, r, parts[2:])
		return
	case "summary":
		s.summary(w, r)
		return
	case "runs":
		s.runs(w, r, parts[2:])
		return
	case "ports":
		s.ports(w, r)
		return
	case "history":
		s.history(w, r)
		return
	case "projects":
		s.projects(w, r, parts[2:])
		return
	case "collections":
		s.collections(w, r, parts[2:])
		return
	case "commands":
		s.commands(w, r, parts[2:])
		return
	case "stacks":
		s.stacks(w, r, parts[2:])
		return
	case "checks":
		s.checks(w, r, parts[2:])
		return
	case "catalog":
		s.catalogAPI(w, r, parts[2:])
		return
	case "environments":
		if len(parts) == 3 && parts[2] == "import" {
			s.importEnvironment(w, r)
			return
		}
		if len(parts) == 3 && parts[2] == "postman" {
			s.exportPostmanEnvironment(w, r)
			return
		}
		if len(parts) != 2 {
			writeError(w, 404, "not found")
			return
		}
		s.environmentsAPI(w, r)
		return
	case "docker":
		s.dockerAPI(w, r, parts[2:])
		return
	case "storage":
		if r.Method != http.MethodGet || len(parts) != 2 {
			writeError(w, 404, "not found")
			return
		}
		count, bytes := s.manager.RunStorage()
		writeJSON(w, http.StatusOK, map[string]int64{"runs": int64(count), "run_bytes": bytes})
		return
	case "settings":
		if len(parts) != 2 {
			writeError(w, 404, "not found")
			return
		}
		s.settingsAPI(w, r)
		return
	case "agent-events":
		s.agentEventsAPI(w, r, parts[2:])
		return
	case "agents":
		s.agentsAPI(w, r, parts[2:])
		return
	case "follow-ups":
		s.followUpsAPI(w, r, parts[2:])
		return
	case "reminders":
		s.remindersAPI(w, r, parts[2:])
		return
	case "reviews":
		s.reviewsAPI(w, r, parts[2:])
		return
	case "favorites":
		s.favoritesAPI(w, r, parts[2:])
		return
	case "watchers":
		s.watchersAPI(w, r, parts[2:])
		return
	case "flows":
		s.flowsAPI(w, r, parts[2:])
		return
	case "permissions":
		s.permissionsAPI(w, r, parts[2:])
		return
	case "files":
		s.filesAPI(w, r, parts[2:])
		return
	case "lounge":
		s.loungeAPI(w, r, parts[2:])
		return
	case "chats":
		s.chatsAPI(w, r, parts[2:])
		return
	case "connectors":
		s.connectorsAPI(w, r, parts[2:])
		return
	case "connector-approvals":
		if s.approvals == nil {
			writeError(w, http.StatusServiceUnavailable, "bağlayıcılar yapılandırılmadı")
			return
		}
		s.connectorApprovalsAPI(w, r, parts[2:])
		return
	case "marketplace":
		if rest := parts[2:]; len(rest) > 0 && rest[0] == "authoring" {
			s.marketplaceAuthoringAPI(w, r, rest[1:])
			return
		}
		if s.marketplaceRegistriesAPI(w, r, parts[2:]) {
			return
		}
		if s.marketplaceUIAPI(w, r, parts[2:]) {
			return
		}
		if rest := parts[2:]; len(rest) > 0 && (rest[0] == "installs" || rest[0] == "instances") {
			s.marketplaceInstallAPI(w, r, rest)
			return
		}
		s.marketplaceAPI(w, r, parts[2:])
		return
	case "work-items":
		s.workItemsAPI(w, r, parts[2:])
		return
	case "work-day":
		s.workDayAPI(w, r)
		return
	case "work-sprints":
		s.workSprintsAPI(w, r)
		return
	case "integrations":
		s.integrationsAPI(w, r, parts[2:])
		return
	case "http-collections":
		s.httpCollectionsAPI(w, r, parts[2:])
		return
	case "http-folders":
		s.httpFoldersAPI(w, r, parts[2:])
		return
	case "http-requests":
		s.httpRequestsAPI(w, r, parts[2:])
		return
	case "usage":
		s.usageAPI(w, r, parts[2:])
		return
	case "search":
		s.searchAPI(w, r, parts[2:])
		return
	case "events":
		s.sse(w, r)
		return
	default:
		writeError(w, 404, "not found")
	}
}

func (s *Server) runtimeAPI(w http.ResponseWriter, r *http.Request, parts []string) {
	if s.runtime == nil {
		writeError(w, http.StatusNotFound, "runtime lifecycle is unavailable")
		return
	}
	if len(parts) == 0 {
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, http.StatusOK, runtimeInfo{Snapshot: s.runtimeSnapshot(r.Context()), Disk: s.manager.Disk()})
		case http.MethodPost:
			writeError(w, http.StatusNotFound, "not found")
		default:
			method(w)
		}
		return
	}
	if parts[0] == "shutdown" {
		if r.Method != http.MethodPost {
			method(w)
			return
		}
		var input struct {
			Confirm bool `json:"confirm"`
		}
		if !decode(w, r, &input) {
			return
		}
		if !input.Confirm {
			writeError(w, http.StatusBadRequest, "confirm must be true")
			return
		}
		requested := s.runtime.RequestShutdown("requested through local API")
		status := "shutting_down"
		if !requested {
			status = "already_shutting_down"
		}
		writeJSON(w, http.StatusAccepted, map[string]string{"status": status})
		return
	}
	if parts[0] != "clients" {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	s.runtimeClients(w, r, parts[1:])
}

func (s *Server) runtimeClients(w http.ResponseWriter, r *http.Request, parts []string) {
	if len(parts) == 0 {
		if r.Method != http.MethodPost {
			method(w)
			return
		}
		if !s.runtime.AcceptingCommands() {
			writeError(w, http.StatusServiceUnavailable, "AgentShell Runtime is stopping")
			return
		}
		var input struct {
			Name string `json:"name"`
			PID  int    `json:"pid"`
		}
		if !decode(w, r, &input) {
			return
		}
		client := s.runtime.RegisterMCP(input.Name, input.PID)
		writeJSON(w, http.StatusCreated, map[string]any{"client": client, "heartbeat_interval_ms": 3000})
		return
	}
	id := parts[0]
	if len(parts) == 2 && parts[1] == "heartbeat" {
		if r.Method != http.MethodPost {
			method(w)
			return
		}
		if err := s.runtime.HeartbeatMCP(id); err != nil {
			name := r.Header.Get(mcpClientHeader)
			if name == "" || !strings.HasPrefix(id, "mcp") || !s.runtime.AcceptingCommands() {
				writeError(w, http.StatusNotFound, err.Error())
				return
			}
			s.runtime.ResumeMCP(id, name)
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		return
	}
	if len(parts) == 1 && r.Method == http.MethodDelete {
		s.runtime.UnregisterMCP(id)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeError(w, http.StatusNotFound, "not found")
}

// runtimeInfo /api/runtime yanıtıdır: yaşam döngüsü anlık görüntüsüne veri dizininin disk durumu eklenir.
type runtimeInfo struct {
	lifecycle.Snapshot
	Disk runtimepkg.DiskStatus `json:"disk"`
}

func (s *Server) runtimeSnapshot(ctx context.Context) lifecycle.Snapshot {
	runs, _ := s.store.Runs(ctx, 1000)
	managed := 0
	for i := range runs {
		if runs[i].Active() {
			managed++
		}
	}
	return s.runtime.Snapshot(managed)
}

func (s *Server) summary(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		method(w)
		return
	}
	runs, e := s.store.Runs(r.Context(), 1000)
	if e != nil {
		fail(w, e)
		return
	}
	cmds, e := s.store.Commands(r.Context())
	if e != nil {
		fail(w, e)
		return
	}
	running, failed := 0, 0
	portSet := map[int]bool{}
	cut := time.Now().Add(-24 * time.Hour)
	for _, v := range runs {
		if v.Active() {
			running++
		}
		if v.Status == domain.RunFailed && v.CreatedAt.After(cut) {
			failed++
		}
	}
	for _, p := range currentListeners(runs, cmds) {
		portSet[p.Port] = true
	}
	writeJSON(w, 200, map[string]int{"running": running, "ports": len(portSet), "failed": failed, "commands": len(cmds)})
}

func (s *Server) runs(w http.ResponseWriter, r *http.Request, parts []string) {
	ctx := r.Context()
	if len(parts) == 0 {
		switch r.Method {
		case http.MethodGet:
			limit := 200
			if raw := r.URL.Query().Get("limit"); raw != "" {
				parsed, parseErr := strconv.Atoi(raw)
				if parseErr != nil || parsed < 1 || parsed > 500 {
					writeError(w, http.StatusBadRequest, "limit must be between 1 and 500")
					return
				}
				limit = parsed
			}
			// Deneme kurulumlarının (package_test) Run'ları Run satırındaki test işaretiyle (örnek silinse de) varsayılan olarak listede görünmez; include_test=true ile görünür.
			v, e := s.store.RunsFiltered(ctx, limit, r.URL.Query().Get("include_test") == "true")
			if e == nil {
				status := strings.TrimSpace(r.URL.Query().Get("status"))
				source := strings.TrimSpace(r.URL.Query().Get("source"))
				filtered := make([]domain.Run, 0, len(v))
				for i := range v {
					if status != "" && !strings.EqualFold(string(v[i].Status), status) {
						continue
					}
					if source != "" && !strings.EqualFold(v[i].Source, source) {
						continue
					}
					filtered = append(filtered, v[i])
				}
				v = filtered
				if scope := s.unverifiedOutputScope(ctx, r); scope != nil {
					for i := range v {
						scope.markRun(&v[i])
					}
				}
			}
			respond(w, v, e)
		case http.MethodPost:
			if !s.accepting(w) {
				return
			}
			var spec domain.StartSpec
			if !decode(w, r, &spec) {
				return
			}
			if source := runtimepkg.RunSource(ctx, ""); source != "" {
				spec.Source = source
			}
			if spec.ProjectID != "" {
				if _, e := s.store.Project(ctx, spec.ProjectID); e != nil {
					writeError(w, http.StatusBadRequest, "project_id: "+e.Error())
					return
				}
			}
			// package_env: örneklerin bağlantı çıktıları (gizliler dahil) yalnız sürecin geçici ortamına yazılır; Run kaydına ve yanıta girmez.
			normalizedEnv, envIDErr := domain.NormalizePackageEnvIDs(spec.PackageEnv)
			if envIDErr != nil {
				writeError(w, http.StatusBadRequest, envIDErr.Error())
				return
			}
			spec.PackageEnv = normalizedEnv
			if len(spec.PackageEnv) > 0 {
				packageEnv, envErr := s.manager.ResolvePackageEnv(ctx, spec.PackageEnv)
				if envErr != nil {
					s.marketplaceError(w, envErr)
					return
				}
				spec.PackageEnv = nil
				merged := make(map[string]string, len(packageEnv)+len(spec.TransientEnv))
				for k, val := range packageEnv {
					merged[k] = val
				}
				spec.TransientEnv = merged
			}
			v, e := s.manager.StartLinked(ctx, spec)
			if e == nil && v != nil && spec.WaitFor != "" && spec.WaitFor != "spawn" {
				wait := durationMS(spec.WaitTimeoutMS)
				v, e = s.manager.Wait(ctx, v.ID, spec.WaitFor, wait)
			}
			respondAction(w, v, e)
		default:
			method(w)
		}
		return
	}
	id := parts[0]
	if len(parts) == 1 {
		if r.Method != http.MethodGet {
			method(w)
			return
		}
		v, e := s.store.Run(ctx, id)
		if e == nil {
			s.unverifiedOutputScope(ctx, r).markRun(v)
		}
		respond(w, v, e)
		return
	}
	if r.Method != http.MethodPost && parts[1] != "logs" {
		method(w)
		return
	}
	switch parts[1] {
	case "stop":
		v, e := s.manager.Stop(ctx, id)
		respondAction(w, v, e)
	case "restart":
		if !s.accepting(w) {
			return
		}
		v, e := s.manager.Restart(ctx, id)
		respondAction(w, v, e)
	case "logs":
		if r.Method != http.MethodGet {
			method(w)
			return
		}
		tail, _ := strconv.Atoi(r.URL.Query().Get("tail"))
		stream := r.URL.Query().Get("stream")
		if stream == "" {
			stream = "combined"
		}
		content, e := s.manager.Log(ctx, id, stream, tail)
		result := map[string]any{"run_id": id, "stream": stream}
		if run, runErr := s.store.Run(ctx, id); e == nil && runErr == nil {
			if s.unverifiedOutputScope(ctx, r).coversRun(*run) {
				content = untrustedOutputNote + "\n" + content // ders eklenmez: eşleşen satır uyarısız ham çıktı taşırdı
			} else if known := s.manager.RunLessons(*run); len(known) > 0 {
				result["lessons"] = known
			}
		}
		result["content"] = content
		respond(w, result, e)
	case "promote":
		s.promoteRun(w, r, id)
	default:
		writeError(w, 404, "not found")
	}
}

func (s *Server) accepting(w http.ResponseWriter) bool {
	if s.runtime != nil && !s.runtime.AcceptingCommands() {
		writeError(w, http.StatusServiceUnavailable, "AgentShell Runtime is stopping; new commands are rejected")
		return false
	}
	return true
}

func (s *Server) ports(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		method(w)
		return
	}
	runs, e := s.store.Runs(r.Context(), 500)
	if e != nil {
		fail(w, e)
		return
	}
	commands, e := s.store.Commands(r.Context())
	if e != nil {
		fail(w, e)
		return
	}
	out := currentListeners(runs, commands)
	sort.Slice(out, func(i, j int) bool { return out[i].Port < out[j].Port })
	writeJSON(w, 200, out)
}

func currentListeners(runs []domain.Run, commands []domain.CommandDefinition) []domain.Listener {
	out := []domain.Listener{}
	seen := map[int]bool{}
	byCommand := map[string][]domain.Run{}
	for _, run := range runs {
		if run.Active() {
			for _, listener := range run.Listeners {
				listener.Status = "listening"
				listener.Attribution = "managed"
				listener.Confidence = "exact"
				out = append(out, listener)
				seen[listener.Port] = true
			}
		}
		if run.CommandDefinitionID != "" {
			byCommand[run.CommandDefinitionID] = append(byCommand[run.CommandDefinitionID], run)
		}
	}
	for _, command := range commands {
		if command.LifecycleMode != "external" {
			continue
		}
		view := makeCommandView(command, byCommand[command.ID])
		if !view.CanStop || view.LastRun == nil {
			continue
		}
		for _, verification := range view.PortVerifications {
			if verification.Status != "verified" || verification.Current == "closed" || seen[verification.Port] {
				continue
			}
			protocol := verification.Service
			if protocol == "" {
				protocol = verification.Protocol
			}
			transport := "tcp"
			if strings.EqualFold(verification.Protocol, "udp") {
				transport = "udp"
			}
			out = append(out, domain.Listener{Port: verification.Port, Address: "127.0.0.1", Transport: transport, Name: verification.Name, Protocol: protocol, RunID: view.LastRun.ID, RunLabel: command.Name, Status: "external_verified", Attribution: "external", Confidence: verification.Confidence})
			seen[verification.Port] = true
		}
	}
	return out
}
func (s *Server) history(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		method(w)
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	runs, e := s.store.RunsFiltered(r.Context(), limit, false)
	if e != nil {
		respond(w, nil, e)
		return
	}
	type historyRun struct {
		domain.Run
		OutputPreview string `json:"output_preview,omitempty"`
		KnownError    string `json:"known_error,omitempty"`
	}
	views := make([]historyRun, 0, len(runs))
	for i := range runs {
		preview, logErr := s.manager.Log(r.Context(), runs[i].ID, "combined", 2)
		if logErr != nil {
			preview = ""
		}
		view := historyRun{Run: runs[i], OutputPreview: preview}
		if known := s.manager.RunLessons(runs[i]); len(known) > 0 {
			view.KnownError = known[0].Title
		}
		views = append(views, view)
	}
	writeJSON(w, http.StatusOK, views)
}

func (s *Server) projects(w http.ResponseWriter, r *http.Request, parts []string) {
	ctx := r.Context()
	if len(parts) == 0 {
		switch r.Method {
		case http.MethodGet:
			v, e := s.store.Projects(ctx)
			respond(w, v, e)
		case http.MethodPost:
			var v domain.Project
			if !decode(w, r, &v) {
				return
			}
			now := time.Now().UTC()
			v.ID = runtimepkg.NewID("project")
			v.CreatedAt = now
			v.UpdatedAt = now
			e := validateProject(&v)
			if e == nil {
				e = s.store.SaveProject(ctx, &v)
			}
			if e == nil {
				s.catalog("project.saved", v)
			}
			respondAction(w, v, e)
		default:
			method(w)
		}
		return
	}
	id := parts[0]
	switch r.Method {
	case http.MethodGet:
		v, e := s.store.Project(ctx, id)
		respond(w, v, e)
	case http.MethodPut:
		var v domain.Project
		if !decode(w, r, &v) {
			return
		}
		old, e := s.store.Project(ctx, id)
		if e != nil {
			respond(w, nil, e)
			return
		}
		v.ID = id
		v.CreatedAt = old.CreatedAt
		v.UpdatedAt = time.Now().UTC()
		e = validateProject(&v)
		if e == nil {
			e = s.guardProjectKindChange(ctx, old, v)
		}
		if e != nil {
			writeError(w, http.StatusBadRequest, e.Error())
			return
		}
		e = s.store.SaveProject(ctx, &v)
		if e == nil {
			s.catalog("project.saved", v)
		}
		respond(w, v, e)
	case http.MethodDelete:
		e := s.store.DeleteProject(ctx, id)
		if e == nil {
			s.catalog("project.deleted", map[string]string{"id": id})
		}
		respond(w, map[string]bool{"deleted": e == nil}, e)
	default:
		method(w)
	}
}

func (s *Server) collections(w http.ResponseWriter, r *http.Request, parts []string) {
	ctx := r.Context()
	if len(parts) == 0 {
		switch r.Method {
		case http.MethodGet:
			var filter *string
			if raw, ok := r.URL.Query()["project_id"]; ok {
				v := ""
				if len(raw) > 0 {
					v = raw[0]
				}
				filter = &v
			}
			items, e := s.store.Collections(ctx, filter)
			respond(w, items, e)
		case http.MethodPost:
			var v domain.Collection
			if !decode(w, r, &v) {
				return
			}
			now := time.Now().UTC()
			v.ID = runtimepkg.NewID("collection")
			v.CreatedAt = now
			v.UpdatedAt = now
			e := s.validateCollection(ctx, &v)
			if e != nil {
				writeError(w, http.StatusBadRequest, e.Error())
				return
			}
			e = s.store.SaveCollection(ctx, &v)
			if e == nil {
				s.catalog("collection.saved", v)
			}
			respondAction(w, v, e)
		default:
			method(w)
		}
		return
	}
	id := parts[0]
	if len(parts) > 1 {
		writeError(w, 404, "not found")
		return
	}
	switch r.Method {
	case http.MethodGet:
		v, e := s.store.Collection(ctx, id)
		respond(w, v, e)
	case http.MethodPut:
		var input domain.Collection
		if !decode(w, r, &input) {
			return
		}
		v, e := s.store.Collection(ctx, id)
		if e != nil {
			respond(w, nil, e)
			return
		}
		v.ProjectID = input.ProjectID
		v.Name = input.Name
		v.ParentID = input.ParentID
		v.SortOrder = input.SortOrder
		v.UpdatedAt = time.Now().UTC()
		e = s.validateCollection(ctx, &v)
		if e != nil {
			writeError(w, http.StatusBadRequest, e.Error())
			return
		}
		e = s.store.SaveCollection(ctx, &v)
		if e == nil {
			s.catalog("collection.saved", v)
		}
		respond(w, v, e)
	case http.MethodDelete:
		e := s.store.DeleteCollection(ctx, id)
		if e == nil {
			s.catalog("collection.deleted", map[string]string{"id": id})
		}
		respond(w, map[string]bool{"deleted": e == nil}, e)
	default:
		method(w)
	}
}

func (s *Server) validateCollection(ctx context.Context, v *domain.Collection) error {
	v.Name = strings.TrimSpace(v.Name)
	if v.Name == "" {
		return errors.New("name is required")
	}
	if len(v.Name) > 200 {
		return errors.New("name is too long")
	}
	if v.SortOrder < 0 {
		return errors.New("sort_order cannot be negative")
	}
	if v.ID != "" && v.ParentID == v.ID {
		return errors.New("collection cannot be its own parent")
	}
	if v.ProjectID != "" {
		if e := s.requireProductOwner(ctx, v.ProjectID, "catalog collections"); e != nil {
			return e
		}
	}
	if v.ParentID != "" {
		parent, e := s.store.Collection(ctx, v.ParentID)
		if e != nil {
			return fmt.Errorf("parent_id: %w", e)
		}
		if parent.ProjectID != v.ProjectID {
			return errors.New("parent collection must belong to the same project")
		}
		for parent.ParentID != "" {
			if parent.ParentID == v.ID {
				return errors.New("collection parent cycle")
			}
			parent, e = s.store.Collection(ctx, parent.ParentID)
			if e != nil {
				return fmt.Errorf("parent hierarchy: %w", e)
			}
		}
	}
	return nil
}

type promoteInput struct {
	Name          *string                `json:"name,omitempty"`
	ProjectID     *string                `json:"project_id,omitempty"`
	CollectionID  *string                `json:"collection_id,omitempty"`
	Kind          *string                `json:"kind,omitempty"`
	Tags          *[]string              `json:"tags,omitempty"`
	Favorite      *bool                  `json:"favorite,omitempty"`
	ExpectedPorts *[]domain.ExpectedPort `json:"expected_ports,omitempty"`
}

func (s *Server) promoteRun(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		method(w)
		return
	}
	var input promoteInput
	if !decodeOptional(w, r, &input) {
		return
	}
	ctx := r.Context()
	run, e := s.store.Run(ctx, id)
	if e != nil {
		respond(w, nil, e)
		return
	}
	if run.Shell == dockerRunShell {
		writeError(w, http.StatusBadRequest, "docker Runs already belong to a launcher")
		return
	}
	// Worktree çalışması kaydedilirse launcher'ın cwd'si ve portları o worktree'nin kopyası olurdu.
	if run.Worktree != nil {
		writeError(w, http.StatusConflict, "worktree çalışması launcher olarak kaydedilemez; worktree'den başlatma ayarı zaten kayıtlı launcher'dadır")
		return
	}
	// Bağlayıcı süreçleri kayıtlı komuta çevrilemez (Command yalnız gösterim dizgesidir); yalnız bağlayıcı yöneticisince yönetilir.
	if run.Kind == "connector" {
		writeError(w, http.StatusConflict, runtimepkg.ErrConnectorRun.Error())
		return
	}
	c := domain.CommandDefinition{Name: run.Label, Command: run.Command, Cwd: canonicalPath(run.Cwd), Shell: run.Shell, Kind: run.Kind, ConcurrencyPolicy: "forbid", ExpectedPorts: append([]domain.ExpectedPort(nil), run.ExpectedPorts...), ProjectID: run.ProjectID, CreatedFromRunID: run.ID, DiscoverySource: "run", Env: map[string]string{}}
	if c.Name == "" {
		c.Name = run.Command
	}
	if c.Kind == "" {
		c.Kind = "service"
	}
	if input.Name != nil {
		c.Name = *input.Name
	}
	if input.ProjectID != nil {
		c.ProjectID = *input.ProjectID
	}
	if input.CollectionID != nil {
		c.CollectionID = *input.CollectionID
	}
	if input.Kind != nil {
		c.Kind = *input.Kind
	}
	if input.Tags != nil {
		c.Tags = *input.Tags
	}
	if input.Favorite != nil {
		c.Favorite = *input.Favorite
	}
	if input.ExpectedPorts != nil {
		c.ExpectedPorts = append([]domain.ExpectedPort(nil), (*input.ExpectedPorts)...)
	}
	defaultsCommand(&c)
	if e = validateCommand(&c); e == nil {
		e = s.validateCommandRelations(ctx, &c)
	}
	if e != nil {
		writeError(w, 400, e.Error())
		return
	}
	c.Fingerprint = domain.CommandFingerprint(c)
	existing, e := s.store.FindEquivalentCommand(ctx, c)
	if e == nil {
		run.CommandDefinitionID = existing.ID
		run.ProjectID = existing.ProjectID
		if saveErr := s.store.SaveRun(ctx, run); saveErr != nil {
			fail(w, saveErr)
			return
		}
		writeJSON(w, 200, map[string]any{"action": "reused", "command": existing})
		return
	}
	if !errors.Is(e, store.ErrNotFound) {
		fail(w, e)
		return
	}
	now := time.Now().UTC()
	c.ID = runtimepkg.NewID("command")
	c.CreatedAt = now
	c.UpdatedAt = now
	if e = s.store.SaveCommand(ctx, &c); e != nil {
		fail(w, e)
		return
	}
	run.CommandDefinitionID = c.ID
	run.ProjectID = c.ProjectID
	if e = s.store.SaveRun(ctx, run); e != nil {
		fail(w, e)
		return
	}
	s.catalog("command.saved", c)
	writeJSON(w, http.StatusCreated, map[string]any{"action": "created", "command": c})
}
func canonicalPath(v string) string {
	p, e := filepath.Abs(v)
	if e != nil {
		return filepath.Clean(v)
	}
	if real, e := filepath.EvalSymlinks(p); e == nil {
		return real
	}
	return filepath.Clean(p)
}

func (s *Server) commands(w http.ResponseWriter, r *http.Request, parts []string) {
	ctx := r.Context()
	if len(parts) == 0 {
		switch r.Method {
		case http.MethodGet:
			v, e := s.commandViewsFiltered(ctx, queryFilter(r, "project_id"), queryFilter(r, "collection_id"), queryFilter(r, "workspace_id"))
			if e == nil {
				v = filterCommandViews(v, r.URL.Query().Get("kind"), r.URL.Query()["tag"])
				if scope := s.unverifiedOutputScope(ctx, r); scope != nil {
					for i := range v {
						scope.markCommand(&v[i])
					}
				}
			}
			respond(w, v, e)
		case http.MethodPost:
			var v domain.CommandDefinition
			if !decode(w, r, &v) {
				return
			}
			defaultsCommand(&v)
			v.Cwd = canonicalPath(v.Cwd)
			v.Fingerprint = ""
			now := time.Now().UTC()
			v.ID = runtimepkg.NewID("command")
			v.CreatedAt = now
			v.UpdatedAt = now
			if prepErr := s.prepareDockerCommand(ctx, &v); prepErr != nil {
				writeCommandError(w, prepErr)
				return
			}
			e := validateCommand(&v)
			if e == nil {
				e = s.validateCommandRelations(ctx, &v)
			}
			if e != nil {
				writeError(w, http.StatusBadRequest, e.Error())
				return
			}
			if e == nil {
				if existing, findErr := s.store.FindEquivalentCommand(ctx, v); findErr == nil {
					if v.Worktree != nil && !sameWorktreeSpec(v.Worktree, existing.Worktree) {
						writeError(w, http.StatusConflict, fmt.Sprintf("aynı launcher zaten kayıtlı (%s) ve worktree ayarı farklı; ayarı update_command ile değiştirin", existing.ID))
						return
					}
					writeJSON(w, http.StatusOK, existing)
					return
				} else if !errors.Is(findErr, store.ErrNotFound) {
					e = findErr
				}
			}
			if e == nil {
				e = s.store.SaveCommand(ctx, &v)
			}
			if e == nil {
				s.catalog("command.saved", v)
			}
			respondAction(w, v, e)
		default:
			method(w)
		}
		return
	}
	id := parts[0]
	if len(parts) > 1 {
		if parts[1] == "runs" && r.Method == http.MethodGet {
			v, e := s.store.RunsForCommand(ctx, id, 100)
			respond(w, v, e)
			return
		}
		if parts[1] == "worktrees" && r.Method == http.MethodGet {
			v, e := s.commandWorktrees(ctx, id)
			respond(w, v, e)
			return
		}
		if parts[1] == "source" && r.Method == http.MethodGet {
			command, e := s.store.Command(ctx, id)
			if e != nil {
				respond(w, nil, e)
				return
			}
			v, e := readCommandSource(command)
			respond(w, v, e)
			return
		}
		if r.Method != http.MethodPost {
			method(w)
			return
		}
		switch parts[1] {
		case "start":
			if !s.accepting(w) {
				return
			}
			var opts actionOptions
			if !decodeOptional(w, r, &opts) {
				return
			}
			var v *domain.Run
			var e error
			if opts.Worktree != nil || opts.Upstreams != nil {
				if problem := worktreeStartProblem(opts); problem != "" {
					writeError(w, http.StatusBadRequest, problem)
					return
				}
				v, e = s.manager.StartWorktree(ctx, id, runtimepkg.WorktreeStart{Path: *opts.Worktree, Upstreams: opts.Upstreams, Parameters: opts.Parameters})
			} else {
				v, e = s.manager.StartCommandWithParameters(ctx, id, "", opts.Parameters)
			}
			if e == nil && v != nil {
				if opts.RunTimeoutMS != nil {
					s.manager.ScheduleTimeout(v.ID, durationMS(opts.RunTimeoutMS))
				}
				if opts.WaitFor != "" && opts.WaitFor != "spawn" {
					v, e = s.manager.Wait(ctx, v.ID, opts.WaitFor, durationMS(opts.WaitTimeoutMS))
				}
			}
			respondAction(w, v, e)
		case "stop":
			if namesWorktree(w, r) {
				writeError(w, http.StatusBadRequest, "worktree çalışmaları Run kimliğiyle durdurulur (POST /api/runs/{id}/stop); bu eylem yalnız ana çalışmayı durdurur")
				return
			}
			v, e := s.manager.StopCommand(ctx, id)
			respondAction(w, v, e)
		case "recreate":
			s.recreateCommand(w, r, id)
		case "convert-docker":
			s.convertDocker(w, r, id)
		case "restart":
			if !s.accepting(w) {
				return
			}
			var opts actionOptions
			if !decodeOptional(w, r, &opts) {
				return
			}
			if opts.Worktree != nil || opts.Upstreams != nil {
				writeError(w, http.StatusBadRequest, "worktree çalışmaları Run kimliğiyle yeniden başlatılır; bu eylem yalnız ana çalışmayı yeniden başlatır")
				return
			}
			v, e := s.manager.RestartCommandWithParameters(ctx, id, opts.Parameters)
			if e == nil && v != nil && opts.WaitFor != "" && opts.WaitFor != "spawn" {
				v, e = s.manager.Wait(ctx, v.ID, opts.WaitFor, durationMS(opts.WaitTimeoutMS))
			}
			respondAction(w, v, e)
		default:
			writeError(w, 404, "not found")
		}
		return
	}
	switch r.Method {
	case http.MethodGet:
		v, e := s.commandView(ctx, id)
		if e == nil {
			s.unverifiedOutputScope(ctx, r).markCommand(&v)
		}
		respond(w, v, e)
	case http.MethodPut:
		var patch commandPatch
		if !decode(w, r, &patch) {
			return
		}
		v, e := s.store.Command(ctx, id)
		if e != nil {
			respond(w, nil, e)
			return
		}
		patch.apply(&v)
		v.Cwd = canonicalPath(v.Cwd)
		v.Fingerprint = ""
		v.UpdatedAt = time.Now().UTC()
		defaultsCommand(&v)
		if prepErr := s.prepareDockerCommand(ctx, &v); prepErr != nil {
			writeCommandError(w, prepErr)
			return
		}
		e = validateCommand(&v)
		if e == nil {
			e = s.validateCommandRelations(ctx, &v)
		}
		if e != nil {
			writeError(w, http.StatusBadRequest, e.Error())
			return
		}
		if e == nil {
			v.Fingerprint = domain.CommandFingerprint(v)
			if existing, findErr := s.store.FindEquivalentCommand(ctx, v); findErr == nil && existing.ID != v.ID {
				e = fmt.Errorf("%w: equivalent command already exists as %s", store.ErrConflict, existing.ID)
			} else if findErr != nil && !errors.Is(findErr, store.ErrNotFound) {
				e = findErr
			}
		}
		if e == nil {
			e = s.store.SaveCommand(ctx, &v)
		}
		if e == nil {
			s.catalog("command.saved", v)
		}
		respond(w, v, e)
	case http.MethodDelete:
		view, viewErr := s.commandView(ctx, id)
		if viewErr != nil {
			respond(w, nil, viewErr)
			return
		}
		if view.CanStop {
			fail(w, fmt.Errorf("%w: stop the launcher before deleting it", store.ErrConflict))
			return
		}
		// Görünüm worktree çalışmalarını saymaz; silme onları ayrıca denetler.
		worktreeRuns, runsErr := s.store.ActiveWorktreeRuns(ctx, id)
		if runsErr != nil {
			respond(w, nil, runsErr)
			return
		}
		if len(worktreeRuns) > 0 {
			fail(w, fmt.Errorf("%w: silmeden önce launcher'ın worktree çalışmalarını durdurun", store.ErrConflict))
			return
		}
		e := s.store.DeleteCommand(ctx, id)
		if e == nil {
			s.catalog("command.deleted", map[string]string{"id": id})
		}
		respond(w, map[string]bool{"deleted": e == nil}, e)
	default:
		method(w)
	}
}

func filterCommandViews(items []commandView, kind string, tags []string) []commandView {
	if kind == "" && len(tags) == 0 {
		return items
	}
	out := make([]commandView, 0, len(items))
	for _, item := range items {
		if kind != "" && item.Kind != kind {
			continue
		}
		present := map[string]bool{}
		for _, tag := range item.Tags {
			present[tag] = true
		}
		match := true
		for _, tag := range tags {
			if !present[tag] {
				match = false
				break
			}
		}
		if match {
			out = append(out, item)
		}
	}
	return out
}

func (s *Server) stacks(w http.ResponseWriter, r *http.Request, parts []string) {
	ctx := r.Context()
	if len(parts) == 0 {
		switch r.Method {
		case http.MethodGet:
			v, e := s.stackViewsFiltered(ctx, queryFilter(r, "project_id"), queryFilter(r, "collection_id"), queryFilter(r, "workspace_id"))
			respond(w, v, e)
		case http.MethodPost:
			var input stackInput
			if !decode(w, r, &input) {
				return
			}
			v := input.stack()
			defaultsStack(&v)
			now := time.Now().UTC()
			v.ID = runtimepkg.NewID("stack")
			v.CreatedAt = now
			v.UpdatedAt = now
			e := validateStack(ctx, s.store, &v)
			if e != nil {
				writeError(w, http.StatusBadRequest, e.Error())
				return
			}
			if e = s.validateStackRelations(ctx, &v); e != nil {
				writeError(w, http.StatusBadRequest, e.Error())
				return
			}
			v.ResolvedEnvironment = domain.StackResolvedEnvironment(v.Environment, v.Members)
			e = s.store.SaveStack(ctx, &v)
			if e == nil {
				s.catalog("stack.saved", v)
			}
			respondAction(w, v, e)
		default:
			method(w)
		}
		return
	}
	id := parts[0]
	if len(parts) > 1 {
		if r.Method != http.MethodPost {
			method(w)
			return
		}
		switch parts[1] {
		case "start":
			if !s.accepting(w) {
				return
			}
			var input stackStartInput
			if !decodeOptional(w, r, &input) {
				return
			}
			if input.CommandIDs != nil && len(*input.CommandIDs) == 0 {
				writeError(w, http.StatusBadRequest, "command_ids must not be empty when provided")
				return
			}
			if input.SkipChecks {
				ctx = runtimepkg.WithSkippedStackChecks(ctx)
			}
			v, e := s.manager.StartStackMembersWithPrerequisites(ctx, id, sliceValue(input.CommandIDs), input.Parameters, input.StartPrerequisites, input.Environment)
			respondAction(w, v, e)
		case "stop":
			v, e := s.manager.StopStack(ctx, id)
			respondAction(w, v, e)
		case "restart":
			if !s.accepting(w) {
				return
			}
			var input stackStartInput
			if !decodeOptional(w, r, &input) {
				return
			}
			if input.SkipChecks {
				ctx = runtimepkg.WithSkippedStackChecks(ctx)
			}
			v, e := s.manager.RestartStackWithPrerequisites(ctx, id, input.Parameters, input.StartPrerequisites, input.Environment)
			respondAction(w, v, e)
		default:
			writeError(w, 404, "not found")
		}
		return
	}
	switch r.Method {
	case http.MethodGet:
		v, e := s.stackView(ctx, id)
		respond(w, v, e)
	case http.MethodPut:
		var patch stackPatch
		if !decode(w, r, &patch) {
			return
		}
		v, e := s.store.Stack(ctx, id)
		if e != nil {
			respond(w, nil, e)
			return
		}
		patch.apply(&v)
		v.UpdatedAt = time.Now().UTC()
		defaultsStack(&v)
		e = validateStack(ctx, s.store, &v)
		if e != nil {
			writeError(w, http.StatusBadRequest, e.Error())
			return
		}
		if e = s.validateStackRelations(ctx, &v); e != nil {
			writeError(w, http.StatusBadRequest, e.Error())
			return
		}
		v.ResolvedEnvironment = domain.StackResolvedEnvironment(v.Environment, v.Members)
		e = s.store.SaveStack(ctx, &v)
		if e == nil {
			s.catalog("stack.saved", v)
		}
		respond(w, v, e)
	case http.MethodDelete:
		view, viewErr := s.stackView(ctx, id)
		if viewErr != nil {
			respond(w, nil, viewErr)
			return
		}
		if view.RunningCount > 0 {
			fail(w, fmt.Errorf("%w: stop all stack members before deleting it", store.ErrConflict))
			return
		}
		e := s.store.DeleteStack(ctx, id)
		if e == nil {
			s.catalog("stack.deleted", map[string]string{"id": id})
		}
		respond(w, map[string]bool{"deleted": e == nil}, e)
	default:
		method(w)
	}
}

func (s *Server) sse(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		method(w)
		return
	}
	fl, ok := w.(http.Flusher)
	if !ok {
		writeError(w, 500, "stream unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("Cache-Control", "no-cache")
	// ?types=a,b yalnız o türlerdeki olayları ve olay düşürmeden akıtır (köprüler yalnız connectors_changed ister: tüm olay akışını okumazlar, son olay kaybolmaz).
	var eventsCh <-chan events.Event
	var cancel func()
	if raw := strings.TrimSpace(r.URL.Query().Get("types")); raw != "" {
		eventsCh, cancel = s.bus.SubscribeTypes(strings.Split(raw, ",")...)
	} else {
		eventsCh, cancel = s.bus.Subscribe()
	}
	defer cancel()
	// ?notify=app|web bu bağlantının bildirim gösterebildiğini söyler. Bildirim Slack taslağı taşıdığı için yalnız panele ve Mac uygulamasına açılır.
	var notices <-chan runtimepkg.Notice
	if kind := r.URL.Query().Get("notify"); (kind == runtimepkg.NotifierApp || kind == runtimepkg.NotifierWeb) && s.dashboardRequest(r) {
		var stop func()
		notices, stop = s.manager.SubscribeNotices(kind)
		defer stop()
	}
	fmt.Fprint(w, ": connected\n\n")
	fl.Flush()
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-s.manager.Done():
			return
		case <-r.Context().Done():
			return
		case <-ticker.C:
			fmt.Fprint(w, ": keepalive\n\n")
			fl.Flush()
		case notice := <-notices:
			b, _ := json.Marshal(notice)
			fmt.Fprintf(w, "event: notice\ndata: %s\n\n", b)
			fl.Flush()
		case e, ok := <-eventsCh:
			if !ok {
				return
			}
			b, _ := json.Marshal(e.Data)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", e.Type, b)
			fl.Flush()
		}
	}
}

func (s *Server) catalog(action string, data any) {
	s.bus.Publish(events.Event{Type: "catalog", Data: map[string]any{"action": action, "entity": data}})
	// Kaydedilen docker launcher'ının container'ları zaten çalışıyor olabilir: Run'ı hemen bağla.
	if c, ok := data.(domain.CommandDefinition); (ok && c.Driver == domain.DriverDocker) || action == "catalog.applied" {
		s.manager.AdoptDockerLaunchers()
	}
}

type commandView struct {
	domain.CommandDefinition
	Status            string                    `json:"status"`
	ActiveRunID       string                    `json:"active_run_id,omitempty"`
	LastRun           *domain.Run               `json:"last_run,omitempty"`
	CanStop           bool                      `json:"can_stop"`
	StateDetail       string                    `json:"state_detail,omitempty"`
	ObservedState     string                    `json:"observed_state,omitempty"`
	StateConfidence   string                    `json:"state_confidence,omitempty"`
	RunCount          int                       `json:"run_count"`
	PortVerifications []domain.PortVerification `json:"port_verifications,omitempty"`
	Origin            string                    `json:"origin,omitempty"`
	Containers        []domain.ContainerState   `json:"containers,omitempty"`
	DockerNote        string                    `json:"docker_note,omitempty"`
	DockerReachable   *bool                     `json:"docker_reachable,omitempty"`
}

func (s *Server) commandViews(ctx context.Context) ([]commandView, error) {
	return s.commandViewsFiltered(ctx, nil, nil, nil)
}
func (s *Server) commandViewsFiltered(ctx context.Context, projectID, collectionID, workspaceID *string) ([]commandView, error) {
	ownerFilter := projectID
	if workspaceID != nil {
		ownerFilter = nil
	}
	commands, err := s.store.CommandsFiltered(ctx, ownerFilter, collectionID)
	if err != nil {
		return nil, err
	}
	// Deneme kurulumlarının (package_test) launcher ve komutları Komutlar listesinde görünmez.
	if hidden, _ := s.testInstanceObjects(ctx); len(hidden) > 0 {
		visible := commands[:0]
		for _, c := range commands {
			if !hidden[c.ID] {
				visible = append(visible, c)
			}
		}
		commands = visible
	}
	if workspaceID != nil {
		filtered := commands[:0]
		for _, c := range commands {
			if domain.VisibleInWorkspace(c.ProjectID, c.VisibleIn, *workspaceID) {
				filtered = append(filtered, c)
			}
		}
		commands = filtered
	}
	runs, err := s.store.Runs(ctx, 1000)
	if err != nil {
		return nil, err
	}
	byCommand := map[string][]domain.Run{}
	for _, r := range runs {
		if r.CommandDefinitionID != "" {
			byCommand[r.CommandDefinitionID] = append(byCommand[r.CommandDefinitionID], r)
		}
	}
	out := make([]commandView, 0, len(commands))
	for _, c := range commands {
		v := makeCommandView(c, byCommand[c.ID])
		s.decorateDockerView(&v)
		if workspaceID != nil {
			v.Origin = domain.VisibilityOrigin(c.ProjectID, *workspaceID)
		}
		out = append(out, v)
	}
	return out, nil
}
func (s *Server) commandView(ctx context.Context, id string) (commandView, error) {
	c, err := s.store.Command(ctx, id)
	if err != nil {
		return commandView{}, err
	}
	runs, err := s.store.Runs(ctx, 1000)
	if err != nil {
		return commandView{}, err
	}
	var own []domain.Run
	for _, r := range runs {
		if r.CommandDefinitionID == id {
			own = append(own, r)
		}
	}
	view := makeCommandView(c, own)
	s.decorateDockerView(&view)
	return view, nil
}
func makeCommandView(c domain.CommandDefinition, runs []domain.Run) commandView {
	// Worktree çalışmaları launcher'ın durumuna, son çalışmasına ve sayacına girmez.
	runs = slices.DeleteFunc(slices.Clone(runs), func(r domain.Run) bool { return r.Worktree != nil })
	v := commandView{CommandDefinition: c, Status: "stopped", RunCount: len(runs)}
	// Docker launcher'ının durumu Docker'dan gelir; external (port) dalları ona hiç uygulanmaz.
	if c.Driver == domain.DriverDocker {
		return makeDockerCommandView(v, runs)
	}
	if c.LifecycleMode == "external" {
		v.ObservedState = "unknown"
		v.StateConfidence = "unknown"
	}
	if len(runs) > 0 {
		copy := runs[0]
		v.LastRun = &copy
		v.PortVerifications = append([]domain.PortVerification(nil), copy.PortVerifications...)
	}
	for _, r := range runs {
		if r.Active() {
			v.PortVerifications = append([]domain.PortVerification(nil), r.PortVerifications...)
			if c.LifecycleMode == "external" && r.LifecycleAction == "stop" {
				v.Status = "stopping"
				v.ObservedState = "checking"
				v.StateConfidence = "action"
				v.StateDetail = "External stop action is running."
			} else if c.LifecycleMode == "external" {
				v.Status = "starting"
				v.ObservedState = "checking"
				v.StateConfidence = "action"
				v.CanStop = true
				v.StateDetail = "External start action is running."
			} else {
				v.Status = string(r.Status)
				v.CanStop = true
			}
			v.ActiveRunID = r.ID
			return v
		}
	}
	if c.LifecycleMode != "external" {
		return v
	}
	for _, r := range runs {
		v.PortVerifications = append([]domain.PortVerification(nil), r.PortVerifications...)
		observation := domain.ObserveExternalRun(r)
		v.ObservedState = observation.State
		v.StateConfidence = observation.Confidence
		switch r.LifecycleAction {
		case "start", "restart":
			if r.Status == domain.RunCompleted {
				v.Status = "external"
				v.CanStop = observation.State != "stopped"
				v.StateDetail = externalStartStateDetail(r.PortVerifications)
			} else if r.Status == domain.RunFailed {
				v.Status = "failed"
				v.CanStop = observation.State != "stopped"
				v.StateDetail = "The external start action failed and may have partially changed resources."
			}
			return v
		case "stop":
			if r.Status == domain.RunFailed {
				v.Status = "failed"
				v.CanStop = observation.State != "stopped"
				v.StateDetail = "The external stop action failed; resources may still be active."
			} else if hasPortVerification(r.PortVerifications, "still_listening") {
				v.Status = "external"
				v.CanStop = true
				v.StateDetail = "The stop action completed, but one or more expected ports are still listening."
			} else if hasPortVerification(r.PortVerifications, "pending") {
				v.Status = "stopping"
				v.StateDetail = "The stop action completed; AgentShell is checking whether expected ports close."
			} else if hasCurrentPortState(r.PortVerifications, "listening") {
				v.StateDetail = "The stop action closed expected ports, but at least one is currently listening again. It is not attributed to this launcher."
			} else if len(r.PortVerifications) > 0 {
				v.StateDetail = "The external stop action completed and expected ports are closed."
			} else {
				v.StateDetail = "The external stop action completed."
			}
			return v
		}
	}
	v.Status = "unknown"
	v.CanStop = true
	v.StateDetail = "External lifecycle was configured after earlier Runs; current resource state is not verified."
	return v
}

func hasPortVerification(verifications []domain.PortVerification, status string) bool {
	for _, verification := range verifications {
		if verification.Status == status {
			return true
		}
	}
	return false
}

func hasCurrentPortState(verifications []domain.PortVerification, state string) bool {
	for _, verification := range verifications {
		if verification.Current == state {
			return true
		}
	}
	return false
}

func externalStartStateDetail(verifications []domain.PortVerification) string {
	if len(verifications) == 0 {
		return "The start action succeeded; external process health is not verified."
	}
	verified, preexisting, unavailable, pending := 0, 0, 0, 0
	for _, verification := range verifications {
		switch verification.Status {
		case "verified":
			verified++
		case "preexisting":
			preexisting++
		case "unavailable":
			unavailable++
		case "pending":
			pending++
		}
	}
	if verified == len(verifications) {
		for _, verification := range verifications {
			if verification.Current == "closed" {
				return "Expected ports opened after start, but at least one verified external port is currently closed. Process ownership is not managed."
			}
		}
		return "All expected ports changed from closed to listening after start. External health is verified; process ownership is not managed."
	}
	if pending > 0 {
		return "The start action succeeded; AgentShell is checking expected external ports."
	}
	if preexisting > 0 && verified == 0 && unavailable == 0 {
		return "Expected ports were already listening before start, so AgentShell cannot attribute them to this launcher."
	}
	return fmt.Sprintf("External port check: %d verified, %d pre-existing, %d unavailable. Process ownership is not managed.", verified, preexisting, unavailable)
}

type stackMemberView struct {
	CommandID         string                    `json:"command_id"`
	Position          int                       `json:"position"`
	DependsOn         []string                  `json:"depends_on,omitempty"`
	WaitFor           string                    `json:"wait_for"`
	WaitTimeoutMS     int                       `json:"wait_timeout_ms"`
	Name              string                    `json:"name"`
	ProjectID         string                    `json:"project_id,omitempty"`
	Status            string                    `json:"status"`
	LifecycleMode     string                    `json:"lifecycle_mode,omitempty"`
	ObservedState     string                    `json:"observed_state,omitempty"`
	StateConfidence   string                    `json:"state_confidence,omitempty"`
	StateDetail       string                    `json:"state_detail,omitempty"`
	PortVerifications []domain.PortVerification `json:"port_verifications,omitempty"`
	ActiveRunID       string                    `json:"active_run_id,omitempty"`
	CanStop           bool                      `json:"can_stop"`
	Environment       string                    `json:"environment,omitempty"`
	Env               map[string]string         `json:"env,omitempty"`
}
type stackView struct {
	ID                  string                       `json:"id"`
	ProjectID           string                       `json:"project_id,omitempty"`
	VisibleIn           []string                     `json:"visible_in,omitempty"`
	Origin              string                       `json:"origin,omitempty"`
	CollectionID        string                       `json:"collection_id,omitempty"`
	StableKey           string                       `json:"stable_key,omitempty"`
	Name                string                       `json:"name"`
	Description         string                       `json:"description,omitempty"`
	StartStrategy       string                       `json:"start_strategy"`
	FailurePolicy       string                       `json:"failure_policy"`
	Favorite            bool                         `json:"favorite"`
	Members             []stackMemberView            `json:"members"`
	DependsOnStacks     []domain.StackPrerequisite   `json:"depends_on_stacks,omitempty"`
	Environment         string                       `json:"environment,omitempty"`
	Env                 map[string]map[string]string `json:"env,omitempty"`
	ResolvedEnvironment string                       `json:"resolved_environment,omitempty"`
	RunningCount        int                          `json:"running_count"`
	TotalCount          int                          `json:"total_count"`
	UnknownCount        int                          `json:"unknown_count,omitempty"`
	ForeignMemberCount  int                          `json:"foreign_member_count,omitempty"`
	Status              string                       `json:"status"`
	CreatedAt           time.Time                    `json:"created_at"`
	UpdatedAt           time.Time                    `json:"updated_at"`
}

func (s *Server) stackViews(ctx context.Context) ([]stackView, error) {
	return s.stackViewsFiltered(ctx, nil, nil, nil)
}
func (s *Server) stackViewsFiltered(ctx context.Context, projectID, collectionID, workspaceID *string) ([]stackView, error) {
	ownerFilter := projectID
	if workspaceID != nil {
		ownerFilter = nil
	}
	stacks, err := s.store.StacksFiltered(ctx, ownerFilter, collectionID)
	if err != nil {
		return nil, err
	}
	if hidden, _ := s.testInstanceObjects(ctx); len(hidden) > 0 {
		visible := stacks[:0]
		for _, st := range stacks {
			if !hidden[st.ID] {
				visible = append(visible, st)
			}
		}
		stacks = visible
	}
	if workspaceID != nil {
		filtered := stacks[:0]
		for _, st := range stacks {
			if domain.VisibleInWorkspace(st.ProjectID, st.VisibleIn, *workspaceID) {
				filtered = append(filtered, st)
			}
		}
		stacks = filtered
	}
	commands, err := s.commandViews(ctx)
	if err != nil {
		return nil, err
	}
	byID := map[string]commandView{}
	for _, c := range commands {
		byID[c.ID] = c
	}
	out := make([]stackView, 0, len(stacks))
	for _, st := range stacks {
		v := makeStackView(st, byID)
		if workspaceID != nil {
			v.Origin = domain.VisibilityOrigin(st.ProjectID, *workspaceID)
		}
		out = append(out, v)
	}
	return out, nil
}
func (s *Server) stackView(ctx context.Context, id string) (stackView, error) {
	st, err := s.store.Stack(ctx, id)
	if err != nil {
		return stackView{}, err
	}
	commands, err := s.commandViews(ctx)
	if err != nil {
		return stackView{}, err
	}
	byID := map[string]commandView{}
	for _, c := range commands {
		byID[c.ID] = c
	}
	return makeStackView(st, byID), nil
}
func makeStackView(st domain.Stack, commands map[string]commandView) stackView {
	v := stackView{ID: st.ID, ProjectID: st.ProjectID, VisibleIn: st.VisibleIn, CollectionID: st.CollectionID, StableKey: st.StableKey, Name: st.Name, Description: st.Description, StartStrategy: st.StartStrategy, FailurePolicy: st.FailurePolicy, Favorite: st.Favorite, Members: []stackMemberView{}, DependsOnStacks: append([]domain.StackPrerequisite(nil), st.DependsOnStacks...), Environment: st.Environment, Env: st.Env, ResolvedEnvironment: domain.StackResolvedEnvironment(st.Environment, st.Members), TotalCount: len(st.Members), Status: "stopped", CreatedAt: st.CreatedAt, UpdatedAt: st.UpdatedAt}
	for _, m := range st.Members {
		c := commands[m.CommandID]
		mv := stackMemberView{CommandID: m.CommandID, Position: m.Position, DependsOn: m.DependsOn, WaitFor: m.WaitFor, WaitTimeoutMS: m.WaitTimeoutMS, Name: c.Name, ProjectID: c.ProjectID, Status: c.Status, LifecycleMode: c.LifecycleMode, ObservedState: c.ObservedState, StateConfidence: c.StateConfidence, StateDetail: c.StateDetail, PortVerifications: append([]domain.PortVerification(nil), c.PortVerifications...), ActiveRunID: c.ActiveRunID, CanStop: c.CanStop, Environment: m.Environment, Env: m.Env}
		if st.ProjectID != "" && c.ProjectID != "" && c.ProjectID != st.ProjectID {
			v.ForeignMemberCount++
		}
		if c.LifecycleMode == "external" && c.ObservedState == "unknown" {
			v.UnknownCount++
		}
		if c.ActiveRunID != "" || (c.LifecycleMode == "external" && (c.ObservedState == "running" || c.ObservedState == "checking")) || (c.LifecycleMode != "external" && c.CanStop) {
			v.RunningCount++
		}
		v.Members = append(v.Members, mv)
	}
	if v.TotalCount > 0 && v.RunningCount == v.TotalCount {
		v.Status = "running"
	} else if v.RunningCount > 0 {
		v.Status = "partial"
	} else if v.UnknownCount > 0 {
		v.Status = "unknown"
	}
	return v
}
func (s *Server) static(w http.ResponseWriter, r *http.Request) {
	if s.web == nil {
		if r.URL.Path == "/" {
			writeJSON(w, 200, map[string]string{"name": "AgentShell", "status": "running"})
		} else {
			http.NotFound(w, r)
		}
		return
	}
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if name == "." || name == "" {
		name = "index.html"
	}
	if _, e := fs.Stat(s.web, name); e != nil {
		name = "index.html"
	}
	http.ServeFileFS(w, r, s.web, name)
}

func split(v string) []string {
	raw := strings.Split(strings.Trim(v, "/"), "/")
	out := raw[:0]
	for _, x := range raw {
		if x != "" {
			out = append(out, x)
		}
	}
	return out
}
func queryFilter(r *http.Request, key string) *string {
	if values, ok := r.URL.Query()[key]; ok {
		value := ""
		if len(values) > 0 {
			value = values[0]
		}
		return &value
	}
	return nil
}
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if e := d.Decode(v); e != nil {
		writeError(w, 400, e.Error())
		return false
	}
	return true
}

type actionOptions struct {
	WaitFor        string            `json:"wait_for,omitempty"`
	WaitTimeoutMS  *int              `json:"wait_timeout_ms,omitempty"`
	RunTimeoutMS   *int              `json:"run_timeout_ms,omitempty"`
	GraceTimeoutMS *int              `json:"grace_timeout_ms,omitempty"`
	Parameters     map[string]string `json:"parameters,omitempty"`
	// Worktree doluysa launcher o git worktree'sinden ikinci kopya olarak başlar; Upstreams launcher kimliği -> run kimliğidir.
	Worktree  *string           `json:"worktree,omitempty"`
	Upstreams map[string]string `json:"upstreams,omitempty"`
}

type stackStartInput struct {
	CommandIDs         *[]string                    `json:"command_ids,omitempty"`
	Parameters         map[string]map[string]string `json:"parameters,omitempty"`
	StartPrerequisites bool                         `json:"start_prerequisites,omitempty"`
	// SkipChecks kullanıcının before_start kontrollerine rağmen başlatma kararıdır.
	SkipChecks  bool   `json:"skip_checks,omitempty"`
	Environment string `json:"environment,omitempty"`
}

func sliceValue(value *[]string) []string {
	if value == nil {
		return nil
	}
	return *value
}

func decodeOptional(w http.ResponseWriter, r *http.Request, v any) bool {
	if r.Body == nil || r.ContentLength == 0 {
		return true
	}
	return decode(w, r, v)
}
func durationMS(v *int) time.Duration {
	if v == nil {
		return 0
	}
	return time.Duration(*v) * time.Millisecond
}

type commandPatch struct {
	Name              *string                    `json:"name,omitempty"`
	Command           *string                    `json:"command,omitempty"`
	Cwd               *string                    `json:"cwd,omitempty"`
	Shell             *string                    `json:"shell,omitempty"`
	Kind              *string                    `json:"kind,omitempty"`
	ProjectID         *string                    `json:"project_id,omitempty"`
	VisibleIn         *[]string                  `json:"visible_in,omitempty"`
	CollectionID      *string                    `json:"collection_id,omitempty"`
	Description       *string                    `json:"description,omitempty"`
	CreatedBy         *string                    `json:"created_by,omitempty"`
	CreatedFromRunID  *string                    `json:"created_from_run_id,omitempty"`
	DiscoverySource   *string                    `json:"discovery_source,omitempty"`
	StableKey         *string                    `json:"stable_key,omitempty"`
	LifecycleMode     *string                    `json:"lifecycle_mode,omitempty"`
	StopCommand       *string                    `json:"stop_command,omitempty"`
	RestartCommand    *string                    `json:"restart_command,omitempty"`
	Parameters        *[]domain.CommandParameter `json:"parameters,omitempty"`
	Env               *map[string]string         `json:"env,omitempty"`
	ExpectedPorts     *[]domain.ExpectedPort     `json:"expected_ports,omitempty"`
	Tags              *[]string                  `json:"tags,omitempty"`
	ConcurrencyPolicy *string                    `json:"concurrency_policy,omitempty"`
	Favorite          *bool                      `json:"favorite,omitempty"`
	Driver            *string                    `json:"driver,omitempty"`
	Docker            *domain.DockerSpec         `json:"docker,omitempty"`
	Worktree          *domain.WorktreeSpec       `json:"worktree,omitempty"`
}

func (p commandPatch) apply(v *domain.CommandDefinition) {
	if p.Name != nil {
		v.Name = *p.Name
	}
	if p.Command != nil {
		v.Command = *p.Command
	}
	if p.Cwd != nil {
		v.Cwd = *p.Cwd
	}
	if p.Shell != nil {
		v.Shell = *p.Shell
	}
	if p.Kind != nil {
		v.Kind = *p.Kind
	}
	if p.ProjectID != nil {
		v.ProjectID = *p.ProjectID
	}
	if p.VisibleIn != nil {
		v.VisibleIn = *p.VisibleIn
	}
	if p.CollectionID != nil {
		v.CollectionID = *p.CollectionID
	}
	if p.Description != nil {
		v.Description = *p.Description
	}
	if p.CreatedBy != nil {
		v.CreatedBy = *p.CreatedBy
	}
	if p.CreatedFromRunID != nil {
		v.CreatedFromRunID = *p.CreatedFromRunID
	}
	if p.DiscoverySource != nil {
		v.DiscoverySource = *p.DiscoverySource
	}
	if p.StableKey != nil {
		v.StableKey = *p.StableKey
	}
	if p.LifecycleMode != nil {
		v.LifecycleMode = *p.LifecycleMode
	}
	if p.StopCommand != nil {
		v.StopCommand = *p.StopCommand
	}
	if p.RestartCommand != nil {
		v.RestartCommand = *p.RestartCommand
	}
	if p.Parameters != nil {
		v.Parameters = *p.Parameters
	}
	if p.Env != nil {
		v.Env = *p.Env
	}
	if p.ExpectedPorts != nil {
		v.ExpectedPorts = *p.ExpectedPorts
	}
	if p.Tags != nil {
		v.Tags = *p.Tags
	}
	if p.ConcurrencyPolicy != nil {
		v.ConcurrencyPolicy = *p.ConcurrencyPolicy
	}
	if p.Favorite != nil {
		v.Favorite = *p.Favorite
	}
	if p.Driver != nil {
		v.Driver = strings.TrimSpace(*p.Driver)
		// Docker sürücüsünden çıkarken blok da gider; yeni blok verilmediyse eski kalmaz.
		if v.Driver != domain.DriverDocker && p.Docker == nil {
			v.Docker = nil
		}
	}
	if p.Docker != nil {
		spec := *p.Docker
		v.Docker = &spec
	}
	// Boş ports listeli blok ayarı kaldırır; alan hiç verilmezse ayar korunur.
	if p.Worktree != nil {
		v.Worktree = nil
		if len(p.Worktree.Ports) > 0 {
			spec := *p.Worktree
			v.Worktree = &spec
		}
	}
}

type stackInput struct {
	ProjectID       string                       `json:"project_id,omitempty"`
	VisibleIn       []string                     `json:"visible_in,omitempty"`
	CollectionID    string                       `json:"collection_id,omitempty"`
	StableKey       string                       `json:"stable_key,omitempty"`
	Name            string                       `json:"name"`
	Description     string                       `json:"description,omitempty"`
	CommandIDs      []string                     `json:"command_ids,omitempty"`
	Members         []domain.StackMember         `json:"members,omitempty"`
	StartStrategy   string                       `json:"start_strategy,omitempty"`
	FailurePolicy   string                       `json:"failure_policy,omitempty"`
	Favorite        bool                         `json:"favorite,omitempty"`
	DependsOnStacks []domain.StackPrerequisite   `json:"depends_on_stacks,omitempty"`
	Environment     string                       `json:"environment,omitempty"`
	Env             map[string]map[string]string `json:"env,omitempty"`
}

func (v stackInput) stack() domain.Stack {
	members := v.Members
	if len(v.CommandIDs) > 0 {
		members = make([]domain.StackMember, len(v.CommandIDs))
		for i, id := range v.CommandIDs {
			members[i] = domain.StackMember{CommandID: id, Position: i}
		}
	}
	return domain.Stack{ProjectID: v.ProjectID, VisibleIn: v.VisibleIn, CollectionID: v.CollectionID, StableKey: v.StableKey, Name: v.Name, Description: v.Description, Members: members, StartStrategy: v.StartStrategy, FailurePolicy: v.FailurePolicy, Favorite: v.Favorite, DependsOnStacks: v.DependsOnStacks, Environment: v.Environment, Env: v.Env}
}

type stackPatch struct {
	ProjectID       *string                       `json:"project_id,omitempty"`
	VisibleIn       *[]string                     `json:"visible_in,omitempty"`
	CollectionID    *string                       `json:"collection_id,omitempty"`
	StableKey       *string                       `json:"stable_key,omitempty"`
	Name            *string                       `json:"name,omitempty"`
	Description     *string                       `json:"description,omitempty"`
	CommandIDs      *[]string                     `json:"command_ids,omitempty"`
	Members         *[]domain.StackMember         `json:"members,omitempty"`
	StartStrategy   *string                       `json:"start_strategy,omitempty"`
	FailurePolicy   *string                       `json:"failure_policy,omitempty"`
	Favorite        *bool                         `json:"favorite,omitempty"`
	DependsOnStacks *[]domain.StackPrerequisite   `json:"depends_on_stacks,omitempty"`
	Environment     *string                       `json:"environment,omitempty"`
	Env             *map[string]map[string]string `json:"env,omitempty"`
}

func (p stackPatch) apply(v *domain.Stack) {
	if p.ProjectID != nil {
		v.ProjectID = *p.ProjectID
	}
	if p.VisibleIn != nil {
		v.VisibleIn = *p.VisibleIn
	}
	if p.CollectionID != nil {
		v.CollectionID = *p.CollectionID
	}
	if p.StableKey != nil {
		v.StableKey = *p.StableKey
	}
	if p.Name != nil {
		v.Name = *p.Name
	}
	if p.Description != nil {
		v.Description = *p.Description
	}
	if p.CommandIDs != nil {
		members := make([]domain.StackMember, len(*p.CommandIDs))
		for i, id := range *p.CommandIDs {
			members[i] = domain.StackMember{CommandID: id, Position: i}
		}
		v.Members = members
	} else if p.Members != nil {
		v.Members = *p.Members
	}
	if p.StartStrategy != nil {
		v.StartStrategy = *p.StartStrategy
	}
	if p.FailurePolicy != nil {
		v.FailurePolicy = *p.FailurePolicy
	}
	if p.Favorite != nil {
		v.Favorite = *p.Favorite
	}
	if p.DependsOnStacks != nil {
		v.DependsOnStacks = *p.DependsOnStacks
	}
	if p.Environment != nil {
		if p.Members == nil {
			domain.ApplyStackEnvironment(v, *p.Environment)
		} else {
			v.Environment = *p.Environment
		}
	}
	if p.Env != nil {
		v.Env = *p.Env
	}
}
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
func method(w http.ResponseWriter) { writeError(w, http.StatusMethodNotAllowed, "method not allowed") }
func fail(w http.ResponseWriter, e error) {
	status := 500
	// Worktree reddi alt sebep olarak ErrNotFound taşıyabilir (ör. upstream Run'ı yok): önce o denetlenir.
	if errors.Is(e, runtimepkg.ErrWorktree) || errors.Is(e, runtimepkg.ErrMainBlocked) {
		status = http.StatusConflict
	} else if errors.Is(e, store.ErrNotFound) {
		status = 404
	} else if errors.Is(e, store.ErrConflict) || errors.Is(e, domain.ErrFlowChanged) {
		status = http.StatusConflict
	} else if errors.Is(e, runtimepkg.ErrConnectorRun) {
		status = http.StatusConflict
	} else if errors.Is(e, runtimepkg.ErrDiskCritical) {
		status = http.StatusInsufficientStorage
	} else if errors.Is(e, domain.ErrInvalidCommandParameters) || errors.Is(e, domain.ErrInvalidEnvironment) || errors.Is(e, domain.ErrHTTPRequest) || errors.Is(e, domain.ErrWorkItemRef) || errors.Is(e, domain.ErrWorkItemPhase) || errors.Is(e, domain.ErrWorkItemDate) || errors.Is(e, domain.ErrWorkItemStep) || errors.Is(e, domain.ErrWorkItemRefDependency) || errors.Is(e, domain.ErrWorkItemRefParent) || errors.Is(e, domain.ErrWorkSprints) || errors.Is(e, domain.ErrReminder) || errors.Is(e, domain.ErrReview) || errors.Is(e, domain.ErrWatcher) || errors.Is(e, domain.ErrFlow) || errors.Is(e, domain.ErrFavorite) {
		status = http.StatusBadRequest
	}
	writeError(w, status, e.Error())
}
func respond(w http.ResponseWriter, v any, e error) {
	if e != nil {
		fail(w, e)
		return
	}
	writeJSON(w, 200, v)
}
func respondAction(w http.ResponseWriter, v any, e error) {
	if errors.Is(e, runtimepkg.ErrAlreadyRunning) {
		writeJSON(w, 409, map[string]any{"error": e.Error(), "run": v})
		return
	}
	var prereq *runtimepkg.ErrPrerequisites
	if errors.As(e, &prereq) {
		writeJSON(w, http.StatusConflict, map[string]any{"error": prereq.Error(), "needed_stacks": prereq.Needed})
		return
	}
	var gate *runtimepkg.ErrStackGate
	if errors.As(e, &gate) {
		writeJSON(w, http.StatusConflict, map[string]any{"error": gate.Error(), "failed_checks": gate.Failed})
		return
	}
	if e != nil {
		fail(w, e)
		return
	}
	writeJSON(w, 201, v)
}
func validateProject(v *domain.Project) error {
	if strings.TrimSpace(v.Name) == "" {
		return errors.New("name is required")
	}
	v.Kind = domain.NormalizeProjectKind(v.Kind)
	if v.Kind != domain.ProjectKindProduct && v.Kind != domain.ProjectKindFocus {
		return errors.New("kind must be product or focus")
	}
	if v.Kind == domain.ProjectKindProduct && strings.TrimSpace(v.RootPath) == "" {
		return errors.New("root_path is required")
	}
	return nil
}
func defaultsCommand(v *domain.CommandDefinition) {
	if v.Kind == "" {
		v.Kind = "service"
	}
	if v.ConcurrencyPolicy == "" {
		v.ConcurrencyPolicy = "forbid"
	}
	if v.Env == nil {
		v.Env = map[string]string{}
	}
	if v.LifecycleMode == "" {
		v.LifecycleMode = "managed"
	}
}
func validateCommand(v *domain.CommandDefinition) error {
	v.Name = strings.TrimSpace(v.Name)
	v.Command = strings.TrimSpace(v.Command)
	v.Cwd = strings.TrimSpace(v.Cwd)
	v.Description = strings.TrimSpace(v.Description)
	v.LifecycleMode = strings.TrimSpace(v.LifecycleMode)
	v.StopCommand = strings.TrimSpace(v.StopCommand)
	v.RestartCommand = strings.TrimSpace(v.RestartCommand)
	if strings.TrimSpace(v.Name) == "" || strings.TrimSpace(v.Command) == "" || strings.TrimSpace(v.Cwd) == "" {
		return errors.New("name, command and cwd are required")
	}
	normalizedEnv, envIDErr := domain.NormalizePackageEnvIDs(v.PackageEnv)
	if envIDErr != nil {
		return envIDErr
	}
	v.PackageEnv = normalizedEnv
	if len(v.PackageEnv) > 0 && v.Driver == domain.DriverDocker {
		return errors.New("package_env is not used by the docker driver")
	}
	if len(v.Name) > 200 || len(v.Description) > 4000 || len(v.Command) > 65536 || len(v.StopCommand) > 65536 || len(v.RestartCommand) > 65536 || len(v.Cwd) > 4096 {
		return errors.New("command field exceeds maximum length")
	}
	seenTags := map[string]bool{}
	for i, tag := range v.Tags {
		tag = strings.TrimSpace(tag)
		if tag == "" || len(tag) > 100 {
			return errors.New("tags must be non-empty and at most 100 characters")
		}
		if seenTags[tag] {
			return errors.New("duplicate tag: " + tag)
		}
		seenTags[tag] = true
		v.Tags[i] = tag
	}
	if len(v.Tags) > 64 {
		return errors.New("too many tags")
	}
	for key := range v.Env {
		if key == "" || strings.ContainsAny(key, "=\x00") {
			return errors.New("invalid environment variable name")
		}
	}
	if v.Kind != "service" && v.Kind != "task" {
		return errors.New("kind must be service or task")
	}
	if v.ConcurrencyPolicy != "forbid" && v.ConcurrencyPolicy != "replace" && v.ConcurrencyPolicy != "allow" {
		return errors.New("invalid concurrency_policy")
	}
	if v.LifecycleMode != "managed" && v.LifecycleMode != "external" {
		return errors.New("lifecycle_mode must be managed or external")
	}
	if v.LifecycleMode == "external" {
		if v.Kind != "service" {
			return errors.New("external lifecycle is supported only for service commands")
		}
		if v.StopCommand == "" {
			return errors.New("stop_command is required for external lifecycle")
		}
	} else if v.StopCommand != "" || v.RestartCommand != "" {
		return errors.New("stop_command and restart_command require external lifecycle")
	}
	for _, p := range v.ExpectedPorts {
		if p.Port < 1 || p.Port > 65535 {
			return errors.New("invalid expected port")
		}
	}
	if err := domain.ValidateCommandParameters(v.Parameters); err != nil {
		return err
	}
	return domain.ValidateWorktreeSpec(*v)
}
func (s *Server) validateCommandRelations(ctx context.Context, v *domain.CommandDefinition) error {
	if e := s.requireProductOwner(ctx, v.ProjectID, "launchers"); e != nil {
		return e
	}
	ids, e := s.normalizeVisibleIn(ctx, v.ProjectID, v.VisibleIn)
	if e != nil {
		return e
	}
	v.VisibleIn = ids
	if v.CollectionID != "" {
		c, e := s.store.Collection(ctx, v.CollectionID)
		if e != nil {
			return fmt.Errorf("collection_id: %w", e)
		}
		if c.ProjectID != v.ProjectID {
			return errors.New("collection must belong to the command project")
		}
	}
	return nil
}
func defaultsStack(v *domain.Stack) {
	if v.StartStrategy == "" {
		v.StartStrategy = "parallel"
	}
	if v.FailurePolicy == "" {
		v.FailurePolicy = "continue"
	}
	sort.SliceStable(v.Members, func(i, j int) bool { return v.Members[i].Position < v.Members[j].Position })
	referenced := map[string]bool{}
	for i := range v.Members {
		for _, dependency := range v.Members[i].DependsOn {
			referenced[strings.TrimSpace(dependency)] = true
		}
	}
	for i := range v.Members {
		v.Members[i].CommandID = strings.TrimSpace(v.Members[i].CommandID)
		v.Members[i].Position = i
		if v.Members[i].WaitFor == "" {
			if referenced[v.Members[i].CommandID] {
				v.Members[i].WaitFor = "ready"
			} else {
				v.Members[i].WaitFor = "spawn"
			}
		}
		if v.Members[i].WaitTimeoutMS == 0 {
			v.Members[i].WaitTimeoutMS = 30000
		}
	}
	v.DependsOnStacks = domain.NormalizeStackPrerequisites(v.DependsOnStacks)
}
func validateStack(ctx context.Context, s *store.Store, v *domain.Stack) error {
	v.Name = strings.TrimSpace(v.Name)
	v.Description = strings.TrimSpace(v.Description)
	if strings.TrimSpace(v.Name) == "" {
		return errors.New("name is required")
	}
	if len(v.Name) > 200 || len(v.Description) > 4000 {
		return errors.New("stack field exceeds maximum length")
	}
	if v.StartStrategy != "parallel" && v.StartStrategy != "sequential" {
		return errors.New("invalid start_strategy")
	}
	if v.FailurePolicy != "continue" && v.FailurePolicy != "stop" {
		return errors.New("invalid failure_policy")
	}
	seen := map[string]bool{}
	for _, m := range v.Members {
		if m.CommandID == "" {
			return errors.New("stack member command_id is required")
		}
		if seen[m.CommandID] {
			return errors.New("duplicate stack member")
		}
		seen[m.CommandID] = true
		if m.WaitFor != "spawn" && m.WaitFor != "ready" && m.WaitFor != "exit" {
			return fmt.Errorf("command %s has invalid wait_for", m.CommandID)
		}
		if m.WaitTimeoutMS < 100 || m.WaitTimeoutMS > 600000 {
			return fmt.Errorf("command %s wait_timeout_ms must be between 100 and 600000", m.CommandID)
		}
		command, e := s.Command(ctx, m.CommandID)
		if e != nil {
			return fmt.Errorf("command %s: %w", m.CommandID, e)
		}
		if m.WaitFor == "ready" && command.LifecycleMode == "external" && len(command.ExpectedPorts) == 0 {
			return fmt.Errorf("command %s uses external lifecycle and requires expected_ports for wait_for=ready", m.CommandID)
		}
	}
	dependencies := make(map[string][]string, len(v.Members))
	for i := range v.Members {
		member := &v.Members[i]
		unique := map[string]bool{}
		clean := make([]string, 0, len(member.DependsOn))
		for _, raw := range member.DependsOn {
			dependency := strings.TrimSpace(raw)
			if dependency == "" || !seen[dependency] {
				return fmt.Errorf("command %s depends on unknown stack member %q", member.CommandID, dependency)
			}
			if dependency == member.CommandID {
				return fmt.Errorf("command %s cannot depend on itself", member.CommandID)
			}
			if unique[dependency] {
				return fmt.Errorf("command %s has duplicate dependency %s", member.CommandID, dependency)
			}
			unique[dependency] = true
			clean = append(clean, dependency)
		}
		member.DependsOn = clean
		dependencies[member.CommandID] = clean
	}
	visiting, visited := map[string]bool{}, map[string]bool{}
	var visit func(string) error
	visit = func(id string) error {
		if visiting[id] {
			return fmt.Errorf("stack dependency cycle includes command %s", id)
		}
		if visited[id] {
			return nil
		}
		visiting[id] = true
		for _, dependency := range dependencies[id] {
			if err := visit(dependency); err != nil {
				return err
			}
		}
		delete(visiting, id)
		visited[id] = true
		return nil
	}
	for id := range dependencies {
		if err := visit(id); err != nil {
			return err
		}
	}
	if err := validateStackPrerequisites(ctx, s, v); err != nil {
		return err
	}
	return validateStackEnvironments(ctx, s, v)
}

func validateStackPrerequisites(ctx context.Context, s *store.Store, v *domain.Stack) error {
	v.DependsOnStacks = domain.NormalizeStackPrerequisites(v.DependsOnStacks)
	seen := map[string]bool{}
	for _, edge := range v.DependsOnStacks {
		if v.ID != "" && edge.StackID == v.ID {
			return errors.New("stack cannot depend on itself")
		}
		if seen[edge.StackID] {
			return fmt.Errorf("duplicate prerequisite stack %s", edge.StackID)
		}
		seen[edge.StackID] = true
		if edge.WaitTimeoutMS < 100 || edge.WaitTimeoutMS > 600000 {
			return fmt.Errorf("prerequisite stack %s wait_timeout_ms must be between 100 and 600000", edge.StackID)
		}
		if _, err := s.Stack(ctx, edge.StackID); err != nil {
			return fmt.Errorf("unknown prerequisite stack %s", edge.StackID)
		}
	}
	all, err := s.Stacks(ctx)
	if err != nil {
		return err
	}
	graph := make(map[string][]string, len(all))
	for _, item := range all {
		if item.ID == v.ID {
			continue
		}
		ids := make([]string, 0, len(item.DependsOnStacks))
		for _, edge := range domain.NormalizeStackPrerequisites(item.DependsOnStacks) {
			ids = append(ids, edge.StackID)
		}
		graph[item.ID] = ids
	}
	if id := domain.StackPrerequisiteCycle(v.ID, v.DependsOnStacks, graph); id != "" {
		return fmt.Errorf("stack prerequisite cycle includes %s", id)
	}
	return nil
}
func (s *Server) validateStackRelations(ctx context.Context, v *domain.Stack) error {
	if e := s.requireProductOwner(ctx, v.ProjectID, "stacks"); e != nil {
		return e
	}
	ids, e := s.normalizeVisibleIn(ctx, v.ProjectID, v.VisibleIn)
	if e != nil {
		return e
	}
	v.VisibleIn = ids
	if v.CollectionID != "" {
		c, e := s.store.Collection(ctx, v.CollectionID)
		if e != nil {
			return fmt.Errorf("collection_id: %w", e)
		}
		if c.ProjectID != v.ProjectID {
			return errors.New("collection must belong to the stack project")
		}
	}
	for _, m := range v.Members {
		member, e := s.store.Command(ctx, m.CommandID)
		if e != nil {
			return e
		}
		// Docker Run'ı uzun ömürlüdür: "exit" beklemek sonsuza dek beklemek olur.
		if member.Driver == domain.DriverDocker && m.WaitFor == "exit" {
			return errors.New(errDockerWaitForExit)
		}
	}
	return nil
}

func (s *Server) normalizeVisibleIn(ctx context.Context, ownerID string, ids []string) ([]string, error) {
	normalized := domain.NormalizeVisibleIn(ownerID, ids)
	for _, id := range normalized {
		if _, e := s.store.Project(ctx, id); e != nil {
			return nil, fmt.Errorf("add a reference to see this item in that workspace: unknown workspace %s", id)
		}
	}
	return normalized, nil
}

func (s *Server) requireProductOwner(ctx context.Context, projectID, resource string) error {
	if projectID == "" {
		return nil
	}
	p, e := s.store.Project(ctx, projectID)
	if e != nil {
		return fmt.Errorf("project_id: %w", e)
	}
	if !domain.ProjectCanOwnCatalog(p.Kind) {
		return errors.New(domain.FocusCannotOwnMessage(p.Name, resource))
	}
	return nil
}

func (s *Server) guardProjectKindChange(ctx context.Context, old, next domain.Project) error {
	if domain.ProjectCanOwnCatalog(next.Kind) || !domain.ProjectCanOwnCatalog(old.Kind) {
		return nil
	}
	id := old.ID
	commands, err := s.store.CommandsFiltered(ctx, &id, nil)
	if err != nil {
		return err
	}
	stacks, err := s.store.StacksFiltered(ctx, &id, nil)
	if err != nil {
		return err
	}
	collections, err := s.store.Collections(ctx, &id)
	if err != nil {
		return err
	}
	if len(commands)+len(stacks)+len(collections) == 0 {
		return nil
	}
	return fmt.Errorf("focus workspace cannot own catalog items; keep %s as a product workspace or move ownership first", old.Name)
}
