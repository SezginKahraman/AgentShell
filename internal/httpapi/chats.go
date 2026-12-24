package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/chat"
	"github.com/agentshell/agentshell/internal/domain"
	runtimepkg "github.com/agentshell/agentshell/internal/runtime"
	"github.com/agentshell/agentshell/internal/store"
)

// WithChats web sohbet çalıştırıcısını /api/chats uçlarına bağlar; verilmezse uçlar 503 döner.
func WithChats(runner *chat.Runner) Option {
	return func(server *Server) { server.chats = runner }
}

// chatError çalıştırıcı hatalarını HTTP durumuna çevirir.
func chatError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, chat.ErrInvalid), errors.Is(err, runtimepkg.ErrInvalidWorkItemKey):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, chat.ErrUnknownSession), errors.Is(err, chat.ErrNoApproval):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, chat.ErrTooMany):
		writeError(w, http.StatusTooManyRequests, err.Error())
	case errors.Is(err, chat.ErrNotRunning), errors.Is(err, chat.ErrCLINotFound):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, chat.ErrModeTimeout):
		writeError(w, http.StatusGatewayTimeout, err.Error())
	default:
		fail(w, err)
	}
}

// chatsAPI /api/chats: web'den sohbet başlatma, mesaj gönderme, durdurma, onay verme, durum ve olay akışı. Hepsi yalnız panele açıktır (MCP'de yoktur).
func (s *Server) chatsAPI(w http.ResponseWriter, r *http.Request, rest []string) {
	if !s.dashboardOnly(w, r) {
		return
	}
	if s.chats == nil {
		writeError(w, http.StatusServiceUnavailable, "sohbet çalıştırıcısı yapılandırılmadı")
		return
	}
	switch {
	case len(rest) == 0:
		s.chatStart(w, r)
	case len(rest) == 1 && rest[0] == "folders":
		s.chatFolders(w, r)
	case len(rest) == 1 && rest[0] == "capabilities":
		s.chatCapabilities(w, r)
	case len(rest) == 1:
		s.chatState(w, r, rest[0])
	case len(rest) == 2 && rest[1] == "messages":
		s.chatSend(w, r, rest[0])
	case len(rest) == 2 && rest[1] == "mode":
		s.chatMode(w, r, rest[0])
	case len(rest) == 2 && rest[1] == "interrupt":
		s.chatInterrupt(w, r, rest[0])
	case len(rest) == 2 && rest[1] == "events":
		s.chatEvents(w, r, rest[0])
	case len(rest) == 3 && rest[1] == "approvals":
		s.chatDecide(w, r, rest[0], rest[2])
	default:
		writeError(w, http.StatusNotFound, "not found")
	}
}

type folderChoice struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// chatFolders GET /api/chats/folders: "Yeni sohbet" penceresinin klasör önerileri. recent takipteki sohbetlerin en son kullanılan repo kökleridir
// (en yeni önce, en çok 8); projects ~/projects altındaki alt klasörlerdir (gizli olanlar hariç, ada göre, en çok 200); root ~/projects'in kendisidir (yoksa boş).
func (s *Server) chatFolders(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		method(w)
		return
	}
	recent := []folderChoice{}
	sessions, err := s.store.AgentSessions(r.Context(), store.AgentSessionFilter{IncludeEnded: true, Limit: 200})
	if err != nil {
		fail(w, err)
		return
	}
	seen := map[string]bool{}
	for _, session := range sessions {
		dir := session.RepoRoot
		if dir == "" {
			dir = session.Cwd
		}
		if dir == "" || seen[dir] || len(recent) >= 8 {
			continue
		}
		seen[dir] = true
		recent = append(recent, folderChoice{Name: filepath.Base(dir), Path: dir})
	}
	projects, projectsRoot := []folderChoice{}, ""
	if home, homeErr := os.UserHomeDir(); homeErr == nil {
		root := filepath.Join(home, "projects")
		if entries, readErr := os.ReadDir(root); readErr == nil {
			projectsRoot = root
			for _, entry := range entries {
				if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") || len(projects) >= 200 {
					continue
				}
				projects = append(projects, folderChoice{Name: entry.Name(), Path: filepath.Join(root, entry.Name())})
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"recent": recent, "projects": projects, "root": projectsRoot})
}

type chatStartInput struct {
	Cwd            string `json:"cwd"`
	Prompt         string `json:"prompt"`
	Model          string `json:"model"`
	PermissionMode string `json:"permission_mode"`
	Title          string `json:"title"`
	WorkItem       string `json:"work_item"`
}

// chatStart POST /api/chats: yeni bir sohbet başlatır (201 {id, session}).
func (s *Server) chatStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		method(w)
		return
	}
	var in chatStartInput
	if !decode(w, r, &in) {
		return
	}
	workItem := domain.NormalizeWorkItemKey(in.WorkItem)
	if workItem != "" && !runtimepkg.ValidWorkItemKey(workItem) {
		writeError(w, http.StatusBadRequest, runtimepkg.ErrInvalidWorkItemKey.Error())
		return
	}
	id, err := s.chats.Start(r.Context(), chat.StartSpec{
		Cwd: in.Cwd, Prompt: in.Prompt, Model: in.Model, PermissionMode: in.PermissionMode, Title: in.Title, WorkItem: workItem,
	})
	if err != nil {
		chatError(w, err)
		return
	}
	session, err := s.store.AgentSession(r.Context(), id)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": id, "session": newAgentView(session, time.Now())})
}

// chatState GET /api/chats/{id}: süreç durumu, bekleyen onaylar, son hata ve şimdiye dek maliyet.
func (s *Server) chatState(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodGet {
		method(w)
		return
	}
	state, err := s.chats.State(r.Context(), id)
	if err != nil {
		chatError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "state": state})
}

// chatSend POST /api/chats/{id}/messages {text}: mesajı sürece yazar (süreç kapalıysa --resume ile açar).
func (s *Server) chatSend(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		method(w)
		return
	}
	var in struct {
		Text string `json:"text"`
	}
	if !decode(w, r, &in) {
		return
	}
	if err := s.chats.Send(r.Context(), id, in.Text); err != nil {
		chatError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true})
}

// chatMode POST /api/chats/{id}/mode {mode}: sohbetin izin kipini değiştirir (default, acceptEdits, plan; bypassPermissions 400). Süreç açıksa CLI'ye bildirilir
// ve yanıtı beklenir, değilse kip saklanır ve sonraki başlatmada geçer. Yanıt geçerli kipi taşır.
func (s *Server) chatMode(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		method(w)
		return
	}
	var in struct {
		Mode string `json:"mode"`
	}
	if !decode(w, r, &in) {
		return
	}
	mode, err := s.chats.SetMode(r.Context(), id, in.Mode)
	if err != nil {
		chatError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "mode": mode})
}

// chatInterrupt POST /api/chats/{id}/interrupt: çalışan turu durdurur (Durdur düğmesi); süreç açık kalır.
func (s *Server) chatInterrupt(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		method(w)
		return
	}
	if err := s.chats.Interrupt(r.Context(), id); err != nil {
		chatError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true})
}

// chatDecide POST /api/chats/{id}/approvals/{request_id} {behavior, message?, answers?}: bekleyen onay isteğine izin ya da red verir.
func (s *Server) chatDecide(w http.ResponseWriter, r *http.Request, id, requestID string) {
	if r.Method != http.MethodPost {
		method(w)
		return
	}
	var in chat.Decision
	if !decode(w, r, &in) {
		return
	}
	if err := s.chats.Decide(r.Context(), id, requestID, in); err != nil {
		chatError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// chatEvents GET /api/chats/{id}/events: sunucu gönderimli olay akışı. İlk olay anlık durumdur; sonra asistan blokları, araç sonuçları, onaylar, tur sonucu
// (maliyetle) ve süreç durumu gelir. Yavaş istemci olay kaçırabilir; sayfa geçmişi konuşma dosyasından yeniden okur.
func (s *Server) chatEvents(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodGet {
		method(w)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "stream unsupported")
		return
	}
	feed, cancel, err := s.chats.Subscribe(r.Context(), id)
	if err != nil {
		chatError(w, err)
		return
	}
	defer cancel()
	state, err := s.chats.State(r.Context(), id)
	if err != nil {
		chatError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("Cache-Control", "no-cache")
	writeChatEvent(w, chat.Event{Type: chat.EventState, SessionID: id, At: time.Now().UTC(), State: &state})
	flusher.Flush()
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
			flusher.Flush()
		case event, open := <-feed:
			if !open {
				return
			}
			writeChatEvent(w, event)
			flusher.Flush()
		}
	}
}

func writeChatEvent(w http.ResponseWriter, event chat.Event) {
	data, _ := json.Marshal(event)
	fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event.Type, data)
}
