package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"hash/fnv"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/agents"
	"github.com/agentshell/agentshell/internal/claudeplugin"
	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/store"
)

const (
	agentEventMaxBody   = 16 << 20
	agentEventsDefault  = 50
	agentEventsMax      = 200
	agentColorCount     = 8
	agentProjectScanMax = 1000
)

// imageTypes tarayıcıda olduğu gibi açılan görüntü uzantıları ve içerik türleridir. SVG yoktur: panelin adresinde betik çalıştırabilir.
var imageTypes = map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp"}

// agentView oturumu panelin ihtiyaç duyduğu türetilmiş alanlarla birlikte sunar.
type agentView struct {
	domain.AgentSession
	EffectiveState string `json:"effective_state"`
	Color          int    `json:"color"`
	// App sohbetin açık olduğu, kapalıysa açılacağı uygulamadır (yalnız liste doldurur).
	App string `json:"app,omitempty"`
}

func newAgentView(session domain.AgentSession, now time.Time) agentView {
	return agentView{AgentSession: session, EffectiveState: domain.EffectiveAgentState(session, now), Color: agentColor(session.ID)}
}

// agentColor oturum kimliğinden kararlı bir renk dizini (0..7) üretir (FNV-1a 32).
func agentColor(id string) int {
	h := fnv.New32a()
	_, _ = h.Write([]byte(id))
	return int(h.Sum32() % agentColorCount)
}

// agentEventsAPI POST /api/agent-events/claude-code: hook'un gönderdiği olayı alır. Ortak decode kullanılmaz:
// gövde 16 MiB'a kadar olabilir ve bilinmeyen alanlar (hook şeması büyür) reddedilmez.
func (s *Server) agentEventsAPI(w http.ResponseWriter, r *http.Request, rest []string) {
	if len(rest) != 1 || rest[0] != "claude-code" {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if r.Method != http.MethodPost {
		method(w)
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, agentEventMaxBody))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "request body is too large")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	// İlk geçiş yalnız oturum kimliğini, olay adını ve istemi okur (araç alanları kopyalanmaz); takipte olmayan oturumların
	// olayları kapıdan dönüp gövdesi hiç çözülmeden 204 alır. Çözülemeyen ya da eksik gövde tam çözümde 400 verir.
	var peek struct {
		SessionID     json.RawMessage `json:"session_id"`
		HookEventName json.RawMessage `json:"hook_event_name"`
		Prompt        json.RawMessage `json:"prompt"`
		ToolName      json.RawMessage `json:"tool_name"`
		Transcript    json.RawMessage `json:"transcript_path"`
	}
	if json.NewDecoder(bytes.NewReader(raw)).Decode(&peek) == nil {
		var sessionID, hookEvent, prompt string
		_ = json.Unmarshal(peek.SessionID, &sessionID)
		_ = json.Unmarshal(peek.HookEventName, &hookEvent)
		_ = json.Unmarshal(peek.Prompt, &prompt)
		var toolName, transcript string
		_ = json.Unmarshal(peek.ToolName, &toolName)
		_ = json.Unmarshal(peek.Transcript, &transcript)
		// Araç öncesi olay her komutta gelir: bakılacak bir şey yoksa sohbeti bekletmeden döner.
		if hookEvent == agents.GuardEvent && !agents.SendsSlack(toolName) && !s.manager.HasDenied(sessionID) {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if _, command := agents.TrackCommand(prompt); sessionID != "" && !command {
			s.manager.AutoTrackAgent(sessionID, hookEvent, transcript)
		}
		// Meydana yazan sohbet takipte olmasa da mesajının sahibi olur; bunun dışında takipsiz sohbetin olayı okunmaz.
		if sessionID != "" && hookEvent != "" && !agents.IsLoungePost(hookEvent, toolName) && !s.manager.AgentGate(sessionID, hookEvent, prompt) {
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}
	var h agents.HookInput
	if err = json.NewDecoder(bytes.NewReader(raw)).Decode(&h); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := h.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	// Araç öncesi: Slack'e giden kopya mesaj durur, otomatik kontrolün az önce durdurduğu çağrı kullanıcıya sorulur.
	if h.HookEventName == agents.GuardEvent {
		decide := func(decision, reason string) {
			writeHookOutput(w, h, map[string]any{"permissionDecision": decision, "permissionDecisionReason": reason})
		}
		if reason := s.manager.GuardSlackSend(h); reason != "" {
			decide("deny", reason)
			return
		}
		if s.manager.AskDenied(h) {
			decide("ask", "Otomatik izin kontrolü bunu durdurdu, kararı kullanıcı verir.")
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if h.HookEventName == agents.DeniedEvent {
		if s.manager.NoteDenied(r.Context(), h) {
			writeHookOutput(w, h, map[string]any{"retry": true})
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	// İzin penceresi açıldı: kanca, kullanıcı panelden cevaplayana ya da pencere kapanana kadar bekler.
	if h.HookEventName == agents.PermissionEvent {
		s.awaitPermission(w, r, h)
		return
	}
	s.manager.NotePermissionEvent(h)
	s.manager.NoteSlackSend(h)
	s.manager.NoteSaidInChat(h)
	reply, err := s.manager.IngestAgentEvent(rest[0], h)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	if reply != "" {
		// İzleme komutu: Claude Code, 2xx JSON gövdesindeki additionalContext'i istemin yanına bağlama ekler.
		writeHookOutput(w, h, map[string]any{"additionalContext": reply})
		return
	}
	// Düşen aracın hatası bilinen bir hataysa çözümü ajana hatanın yanında ulaşır.
	if note := s.manager.AgentLessons(h); note != "" {
		writeHookOutput(w, h, map[string]any{"additionalContext": note})
		return
	}
	// Kullanıcının Meydan'daki mesajı çalışan ajana kancanın yanıtıyla ulaşır.
	if note := s.manager.LoungeInbox(h); note != "" {
		writeHookOutput(w, h, map[string]any{"additionalContext": note})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// writeHookOutput kancanın yanıtını, geldiği olayın adıyla Claude Code'un beklediği biçimde yazar.
func writeHookOutput(w http.ResponseWriter, h agents.HookInput, fields map[string]any) {
	fields["hookEventName"] = h.HookEventName
	writeJSON(w, http.StatusOK, map[string]any{"hookSpecificOutput": fields})
}

// agentsAPI /api/agents yollarını sunar: liste, tek oturum, olaylar ve ekran görüntüsü.
func (s *Server) agentsAPI(w http.ResponseWriter, r *http.Request, rest []string) {
	if len(rest) == 2 && (rest[1] == "track" || rest[1] == "untrack") {
		s.agentTracking(w, r, rest[0], rest[1] == "track")
		return
	}
	if len(rest) == 2 && rest[1] == "open-folder" {
		s.agentOpenFolder(w, r, rest[0])
		return
	}
	if len(rest) == 2 && rest[1] == "work-item" {
		s.agentWorkItem(w, r, rest[0])
		return
	}
	if r.Method != http.MethodGet {
		method(w)
		return
	}
	switch {
	case len(rest) == 0:
		s.agentList(w, r)
	case len(rest) == 1:
		session, err := s.store.AgentSession(r.Context(), rest[0])
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, newAgentView(session, time.Now()))
	case len(rest) == 2 && rest[1] == "events":
		s.agentEventList(w, r, rest[0])
	case len(rest) == 2 && rest[1] == "messages":
		s.agentMessages(w, r, rest[0])
	case len(rest) == 2 && rest[1] == "last-message":
		s.agentLastMessage(w, r, rest[0])
	case len(rest) == 2 && rest[1] == "turns":
		s.agentTurns(w, r, rest[0])
	case len(rest) == 4 && rest[1] == "events" && rest[3] == "screenshot":
		s.agentScreenshot(w, r, rest[0], rest[2])
	default:
		writeError(w, http.StatusNotFound, "not found")
	}
}

// agentTracking POST /api/agents/{id}/track ve /untrack: bilinen bir konuşmayı panelden takibe alır ya da bırakır.
func (s *Server) agentTracking(w http.ResponseWriter, r *http.Request, id string, tracked bool) {
	if r.Method != http.MethodPost {
		method(w)
		return
	}
	if err := s.manager.SetAgentTracked(r.Context(), id, tracked); err != nil {
		fail(w, err)
		return
	}
	session, err := s.store.AgentSession(r.Context(), id)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, newAgentView(session, time.Now()))
}

func (s *Server) agentList(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	query := r.URL.Query()
	filter := store.AgentSessionFilter{IncludeEnded: query.Get("include_ended") == "true", IncludeUntracked: query.Get("include_untracked") == "true"}
	limit, _ := strconv.Atoi(query.Get("limit"))
	filter.Limit = limit
	projectRoot := ""
	if projectID := query.Get("project_id"); projectID != "" {
		project, err := s.store.Project(ctx, projectID)
		if err != nil {
			fail(w, err)
			return
		}
		projectRoot = filepath.Clean(project.RootPath)
		if strings.TrimSpace(project.RootPath) == "" {
			projectRoot = ""
		}
		// Süzgeç liste sınırından sonra uygulanamaz: önce geniş çekilir, süzülür, sonra kesilir.
		filter.Limit = agentProjectScanMax
	}
	sessions, err := s.store.AgentSessions(ctx, filter)
	if err != nil {
		fail(w, err)
		return
	}
	now := time.Now()
	out, appOf := make([]agentView, 0, len(sessions)), s.manager.ChatApps(ctx)
	for _, listed := range sessions {
		if limit > 0 && len(out) >= limit {
			break
		}
		session, loadErr := s.store.AgentSession(ctx, listed.ID)
		if loadErr != nil {
			continue
		}
		if r.URL.Query().Has("project_id") && !agentInProject(session, projectRoot) {
			continue
		}
		view := newAgentView(session, now)
		view.App = appOf(session)
		out = append(out, view)
	}
	writeJSON(w, http.StatusOK, map[string]any{"agents": out})
}

// agentInProject oturumun en az bir repo kökü (repo yoksa cwd) proje kökünün içindeyse true döner.
func agentInProject(session domain.AgentSession, root string) bool {
	if root == "" {
		return false
	}
	if len(session.Repos) == 0 {
		return session.Cwd != "" && pathWithin(root, session.Cwd)
	}
	for _, repo := range session.Repos {
		if pathWithin(root, repo.RepoRoot) {
			return true
		}
	}
	return false
}

func (s *Server) agentEventList(w http.ResponseWriter, r *http.Request, id string) {
	ctx := r.Context()
	if _, err := s.store.AgentSession(ctx, id); err != nil {
		fail(w, err)
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = agentEventsDefault
	}
	if limit > agentEventsMax {
		limit = agentEventsMax
	}
	list, next, err := s.store.AgentEvents(ctx, id, r.URL.Query().Get("cursor"), limit)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": list, "next_cursor": next})
}

// agentScreenshot olayın refs.screenshot alanındaki dosyayı sunar. Başka hiçbir yol kabul edilmez:
// sorgu parametresi yoktur, uzantı görüntü olmalı ve dosya düz bir dosya olmalıdır. Göreli bir ad
// (Playwright çoğu zaman yalnız dosya adı yazar) oturumun çalışma klasörüne göre çözülür.
func (s *Server) agentScreenshot(w http.ResponseWriter, r *http.Request, sessionID, eventID string) {
	if r.URL.RawQuery != "" {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	event, err := s.store.AgentEvent(r.Context(), sessionID, eventID)
	if err != nil {
		fail(w, err)
		return
	}
	path, _ := event.Refs["screenshot"].(string)
	contentType, ok := imageTypes[strings.ToLower(filepath.Ext(path))]
	if !ok {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if !filepath.IsAbs(path) {
		session, sessionErr := s.store.AgentSession(r.Context(), sessionID)
		if sessionErr != nil || !filepath.IsAbs(session.Cwd) {
			writeError(w, http.StatusNotFound, "not found")
			return
		}
		path = filepath.Join(session.Cwd, path)
	}
	serveRegularFile(w, r, path, contentType)
}

// serveRegularFile düz bir dosyayı verilen içerik türüyle sunar; başka her şey 404'tür.
func serveRegularFile(w http.ResponseWriter, r *http.Request, path, contentType string) {
	// FIFO ya da aygıt açılırsa istek takılır: açmadan önce düz dosya olduğu denetlenir.
	if info, statErr := os.Stat(path); statErr != nil || !info.Mode().IsRegular() {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	file, err := os.Open(path)
	if err != nil {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	w.Header().Set("Content-Type", contentType)
	http.ServeContent(w, r, "", info.ModTime(), file)
}

// claudeHookURL dinlenen adresten Claude Code hook'unun çağıracağı adresi türetir. Dinleme adresi
// tüm arayüzleri gösteriyorsa (boş, 0.0.0.0, ::) hook yerel döngüye bağlanır.
func claudeHookURL(listenAddr string) (string, error) { return agents.HookURLFor(listenAddr) }

// claudeSettings eski kancaların kaldırılması için ayar yolunu ve hook adresini denetler.
func (s *Server) claudeSettings(w http.ResponseWriter) (path, hookURL string, ok bool) {
	if s.claudeSettingsPath == "" {
		writeError(w, http.StatusServiceUnavailable, "claude settings path is not configured")
		return "", "", false
	}
	hookURL, err := claudeHookURL(s.listenAddr)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return "", "", false
	}
	return s.claudeSettingsPath, hookURL, true
}

// pluginActions bir kurulum ya da kaldırmanın yapacağı işleri okunur satırlar olarak sıralar (onay penceresi bunu gösterir).
func pluginActions(steps [][]string, writesFolder string) []string {
	var actions []string
	if writesFolder != "" {
		actions = append(actions, "Eklenti klasörü yazılır: "+writesFolder)
	}
	for _, step := range steps {
		actions = append(actions, "claude "+strings.Join(step, " "))
	}
	return actions
}

type repairState struct {
	Enabled bool                        `json:"enabled"`
	Recent  []claudeplugin.RepairResult `json:"recent"`
}

func (s *Server) repairState(r *http.Request) repairState {
	state := repairState{Enabled: s.store.ClaudePluginRepair(r.Context()), Recent: []claudeplugin.RepairResult{}}
	if s.repair != nil {
		state.Recent = append(state.Recent, s.repair.Results()...)
	}
	return state
}

// integrationsAPI /api/integrations/claude-code: eklenti durumu, kurulum, kaldırma, etkinleştirme, onarım ayarı ve eski kancaların kaldırılması
// (yalnız panel içindir, MCP'de yoktur). Kurulum, kaldırma ve etkinleştirme {"confirm": true} gelmedikçe yapılacak komutları döner ve hiçbir
// şey çalıştırmaz. AgentShell hiçbir şeyi settings.json'a yazarak kurmaz; yazdığı tek yer, onaylı fark sonrası eski kanca
// girdilerinin kaldırılmasıdır (remove-old-hooks, varsayılan kuru çalışma ve expected_sha256 denetimi).
func (s *Server) integrationsAPI(w http.ResponseWriter, r *http.Request, rest []string) {
	if len(rest) == 0 || rest[0] != "claude-code" || len(rest) > 2 {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if s.plugin == nil {
		writeError(w, http.StatusServiceUnavailable, "claude plugin service is not configured")
		return
	}
	switch {
	case len(rest) == 1:
		if r.Method != http.MethodGet {
			method(w)
			return
		}
		view := map[string]any{
			"plugin": s.plugin.Status(r.Context()), "repair": s.repairState(r), "stats": s.manager.AgentStats(), "auto_track": s.manager.AutoTrack(),
			"settings_path": s.claudeSettingsPath, "hook_url": s.plugin.HookURL, "plugin_dir": s.plugin.Dir(),
		}
		if s.chats != nil {
			// Web sohbetlerinin çalıştırdığı claude ikilisi: yol, kaynak (setting, vscode, path) ve --version çıktısı.
			view["cli"] = s.chats.CLIInfo(r.Context())
		}
		writeJSON(w, http.StatusOK, view)
	case rest[1] == "install" || rest[1] == "uninstall" || rest[1] == "enable":
		if r.Method != http.MethodPost {
			method(w)
			return
		}
		var input struct {
			Confirm bool `json:"confirm"`
			// Repair yalnız kurulumda anlamlıdır: kurulum başarılı olursa onarım ayarı bu değere yazılır (verilmezse dokunulmaz).
			Repair *bool `json:"repair"`
		}
		if !decodeOptional(w, r, &input) {
			return
		}
		steps, folder, run := s.plugin.UninstallSteps(), "", s.plugin.Uninstall
		switch rest[1] {
		case "install":
			steps, folder, run = s.plugin.InstallSteps(), s.plugin.Dir(), s.plugin.Install
		case "enable":
			steps, run = s.plugin.EnableSteps(), s.plugin.Enable
		}
		actions := pluginActions(steps, folder)
		if !input.Confirm {
			writeJSON(w, http.StatusOK, map[string]any{"confirm_required": true, "actions": actions})
			return
		}
		if err := run(r.Context()); err != nil {
			writeError(w, http.StatusBadGateway, err.Error())
			return
		}
		// Kaldırma onarımı kapatır (yeniden kurulunca sessizce geri açılmasın); kurulumda onay penceresindeki seçim yazılır.
		switch {
		case rest[1] == "uninstall":
			_ = s.store.SetClaudePluginRepair(r.Context(), false)
		case rest[1] == "install" && input.Repair != nil:
			if err := s.store.SetClaudePluginRepair(r.Context(), *input.Repair); err != nil {
				fail(w, err)
				return
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "actions": actions, "repair": s.repairState(r)})
	case rest[1] == "auto-track":
		if r.Method != http.MethodPut {
			method(w)
			return
		}
		var input struct {
			Enabled bool `json:"enabled"`
		}
		if !decode(w, r, &input) {
			return
		}
		if err := s.manager.SetAutoTrack(r.Context(), input.Enabled); err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"enabled": input.Enabled})
	case rest[1] == "repair":
		if r.Method != http.MethodPut {
			method(w)
			return
		}
		var input struct {
			Enabled bool `json:"enabled"`
		}
		if !decode(w, r, &input) {
			return
		}
		if err := s.store.SetClaudePluginRepair(r.Context(), input.Enabled); err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, s.repairState(r))
	case rest[1] == "remove-old-hooks":
		s.removeOldHooks(w, r)
	default:
		writeError(w, http.StatusNotFound, "not found")
	}
}

// removeOldHooks önceki kurulumdan kalan AgentShell kanca girdilerini settings.json'dan kaldırır: önce fark gösterilir
// (dry_run varsayılan), yazma yalnız önizlemenin özetiyle gelen onayla yapılır ve dosya o arada değiştiyse 409 döner.
func (s *Server) removeOldHooks(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		method(w)
		return
	}
	path, hookURL, ok := s.claudeSettings(w)
	if !ok {
		return
	}
	var input struct {
		DryRun         *bool  `json:"dry_run"`
		ExpectedSHA256 string `json:"expected_sha256"`
	}
	if !decodeOptional(w, r, &input) {
		return
	}
	if input.DryRun == nil || *input.DryRun {
		before, after, err := agents.PlanUninstall(path, hookURL)
		if err != nil {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		// Önizleme gizli değerleri maskeler (env, header); özet ise yazılacak ham içeriğe aittir.
		writeJSON(w, http.StatusOK, map[string]string{
			"before": string(agents.MaskSettingsSecrets(before)), "after": string(agents.MaskSettingsSecrets(after)), "after_sha256": agents.SettingsSHA256(after),
		})
		return
	}
	if input.ExpectedSHA256 == "" {
		writeError(w, http.StatusBadRequest, "expected_sha256 gerekli: önce önizleme alın ve onay verirken önizlemenin özetini gönderin")
		return
	}
	backup, err := agents.ApplyUninstallChecked(path, hookURL, time.Now(), input.ExpectedSHA256)
	if errors.Is(err, agents.ErrSettingsChanged) {
		writeError(w, http.StatusConflict, "Ayar dosyası önizlemeden sonra değişti. Önizlemeyi yenileyip değişikliği yeniden onaylayın.")
		return
	}
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"backup": backup})
}
