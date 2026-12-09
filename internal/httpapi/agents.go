package httpapi

import (
	"encoding/json"
	"errors"
	"hash/fnv"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/agents"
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

// screenshotTypes sunulabilecek görüntü uzantıları ve içerik türleridir.
var screenshotTypes = map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".webp": "image/webp"}

// agentView oturumu panelin ihtiyaç duyduğu türetilmiş alanlarla birlikte sunar.
type agentView struct {
	domain.AgentSession
	EffectiveState string `json:"effective_state"`
	Color          int    `json:"color"`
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
	r.Body = http.MaxBytesReader(w, r.Body, agentEventMaxBody)
	var h agents.HookInput
	if err := json.NewDecoder(r.Body).Decode(&h); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "request body is too large")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := h.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	reply, err := s.manager.IngestAgentEvent(rest[0], h)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	if reply != "" {
		// İzleme komutu: Claude Code, 2xx JSON gövdesindeki additionalContext'i istemin yanına bağlama ekler.
		writeJSON(w, http.StatusOK, map[string]any{"hookSpecificOutput": map[string]string{"hookEventName": "UserPromptSubmit", "additionalContext": reply}})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// agentsAPI /api/agents yollarını sunar: liste, tek oturum, olaylar ve ekran görüntüsü.
func (s *Server) agentsAPI(w http.ResponseWriter, r *http.Request, rest []string) {
	if len(rest) == 2 && (rest[1] == "track" || rest[1] == "untrack") {
		s.agentTracking(w, r, rest[0], rest[1] == "track")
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
	filter := store.AgentSessionFilter{IncludeEnded: query.Get("include_ended") == "true"}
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
	out := make([]agentView, 0, len(sessions))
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
		out = append(out, newAgentView(session, now))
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
	contentType, ok := screenshotTypes[strings.ToLower(filepath.Ext(path))]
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
func claudeHookURL(listenAddr string) (string, error) {
	host, port, err := net.SplitHostPort(listenAddr)
	if err != nil {
		return "", errors.New("listen address is unknown")
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port) + agents.HookPath, nil
}

// claudeSettings kurulum yollarının ortak ön koşullarını denetler: ayar yolu ve hook adresi.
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

// integrationsAPI /api/integrations/claude-code: hook durumu, kurulum ve kaldırma (yalnız panel içindir, MCP'de yoktur).
// Kurulum ve kaldırma varsayılan olarak kuru çalışır; dosyayı yalnız {"dry_run": false, "expected_sha256": <önizlemenin after_sha256 değeri>}
// değiştirir. Dosya önizlemeden sonra değiştiyse 409 döner.
func (s *Server) integrationsAPI(w http.ResponseWriter, r *http.Request, rest []string) {
	if len(rest) == 0 || rest[0] != "claude-code" || len(rest) > 2 {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	path, hookURL, ok := s.claudeSettings(w)
	if !ok {
		return
	}
	switch {
	case len(rest) == 1:
		if r.Method != http.MethodGet {
			method(w)
			return
		}
		status, err := agents.HookStatusOf(path, hookURL)
		if err != nil {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"status": status, "settings_path": path, "hook_url": hookURL, "stats": s.manager.AgentStats()})
	case rest[1] == "install" || rest[1] == "uninstall":
		if r.Method != http.MethodPost {
			method(w)
			return
		}
		var input struct {
			DryRun         *bool  `json:"dry_run"`
			ExpectedSHA256 string `json:"expected_sha256"`
		}
		if !decodeOptional(w, r, &input) {
			return
		}
		install := rest[1] == "install"
		if input.DryRun == nil || *input.DryRun {
			plan := agents.PlanUninstall
			if install {
				plan = agents.PlanInstall
			}
			before, after, err := plan(path, hookURL)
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
		apply := agents.ApplyUninstallChecked
		if install {
			apply = agents.ApplyInstallChecked
		}
		backup, err := apply(path, hookURL, time.Now(), input.ExpectedSHA256)
		if errors.Is(err, agents.ErrSettingsChanged) {
			writeError(w, http.StatusConflict, "Ayar dosyası önizlemeden sonra değişti. Önizlemeyi yenileyip değişikliği yeniden onaylayın.")
			return
		}
		if err != nil {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"backup": backup})
	default:
		writeError(w, http.StatusNotFound, "not found")
	}
}
