// Package dockertest Unix soketi üzerinde çalışan sahte bir Docker Engine API sunar. dockerapi, runtime ve
// httpapi testleri gerçek Docker'a ihtiyaç duymadan aynı sahteyi kullanır.
package dockertest

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/dockerapi"
)

// maxSocketPath macOS'un unix soket yolu sınırının (~104 bayt) altında kalır.
const maxSocketPath = 100

var versionPrefix = regexp.MustCompile(`^/v[0-9.]+`)

// Server sahte Engine API'dir; tüm yöntemleri eşzamanlı kullanıma güvenlidir.
type Server struct {
	t      testing.TB
	dir    string
	socket string
	srv    *httptest.Server

	mu         sync.Mutex
	containers map[string]*dockerapi.ContainerInfo
	order      []string
	logs       map[string][]byte
	calls      []string
	subs       map[chan []byte]struct{}
	hooks      map[string][]func()
	volumes    map[string][]string
	running    bool
	done       chan struct{}

	once sync.Once
}

// NewServer kısa bir geçici dizinde soket açar ve sunucuyu başlatır; test bitince kapanır.
func NewServer(t testing.TB) *Server {
	t.Helper()
	dir, err := os.MkdirTemp("", "dk")
	if err != nil {
		t.Fatal(err)
	}
	if len(filepath.Join(dir, "s")) > maxSocketPath {
		_ = os.RemoveAll(dir)
		if dir, err = os.MkdirTemp("/tmp", "dk"); err != nil {
			t.Fatal(err)
		}
	}
	s := &Server{
		t: t, dir: dir, socket: filepath.Join(dir, "s"),
		containers: map[string]*dockerapi.ContainerInfo{}, logs: map[string][]byte{}, subs: map[chan []byte]struct{}{},
		hooks: map[string][]func(){},
	}
	s.listen()
	t.Cleanup(s.Close)
	return s
}

func (s *Server) listen() {
	listener, err := net.Listen("unix", s.socket)
	if err != nil {
		s.t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(s.handle))
	srv.Listener = listener
	s.mu.Lock()
	s.srv, s.done, s.running = srv, make(chan struct{}), true
	s.mu.Unlock()
	srv.Start()
}

// Socket sunucunun dinlediği unix soket yoludur.
func (s *Server) Socket() string { return s.socket }

// Stop dinlemeyi ve açık akışları keser ama container'ları, günlükleri ve çağrı kaydını korur
// (Docker'ın kapanması gibi). Restart aynı soket yolunda yeniden açar. Birden fazla çağrılabilir.
func (s *Server) Stop() {
	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		return
	}
	s.running = false
	srv, done := s.srv, s.done
	s.mu.Unlock()
	close(done)
	srv.CloseClientConnections()
	srv.Close()
}

// Restart Stop ile kapatılmış sunucuyu aynı soket yolunda ve aynı durumla yeniden başlatır.
func (s *Server) Restart() {
	s.mu.Lock()
	running := s.running
	s.mu.Unlock()
	if !running {
		s.listen()
	}
}

// Close sunucuyu, açık akışları ve geçici dizini kapatır; birden fazla çağrılabilir.
func (s *Server) Close() {
	s.once.Do(func() {
		s.Stop()
		_ = os.RemoveAll(s.dir)
	})
}

// AddContainer bir container ekler (aynı ID varsa değiştirir). ID zorunludur.
func (s *Server) AddContainer(info dockerapi.ContainerInfo) {
	if info.ID == "" {
		s.t.Fatal("dockertest: container needs an ID")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.containers[info.ID]; !exists {
		s.order = append(s.order, info.ID)
	}
	copied := info
	s.containers[info.ID] = &copied
}

// Remove bir container'ı siler; sonraki inspect 404 döner (docker compose down gibi).
func (s *Server) Remove(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	info := s.lookup(id)
	if info == nil {
		s.t.Fatalf("dockertest: unknown container %q", id)
	}
	delete(s.containers, info.ID)
	for i, candidate := range s.order {
		if candidate == info.ID {
			s.order = append(s.order[:i], s.order[i+1:]...)
			break
		}
	}
}

// OnCall method ve path (sürüm öneki ve sorgu olmadan, örn. "/containers/c1/stop") eşleşen her istekte,
// istek işlenmeden önce fn'i çağırır. Aynı yola birden fazla kanca eklenebilir; fn sunucu kilidi tutulmadan çalışır.
func (s *Server) OnCall(method, path string, fn func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := method + " " + path
	s.hooks[key] = append(s.hooks[key], fn)
}

// Update var olan bir container'ı mutate ile değiştirir.
func (s *Server) Update(id string, mutate func(*dockerapi.ContainerInfo)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	info := s.lookup(id)
	if info == nil {
		s.t.Fatalf("dockertest: unknown container %q", id)
	}
	mutate(info)
}

// SetLogs bir container'ın günlük akışına verilecek ham baytları ayarlar (çoğullama başlıkları dahil).
func (s *Server) SetLogs(id string, frames []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.logs[id] = append([]byte(nil), frames...)
}

// Calls sunucuya gelen istekleri sırayla döner: "POST /containers/x/stop". Sürüm öneki ve sorgu atılır; /_ping yazılmaz.
func (s *Server) Calls() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.calls...)
}

// Emit bir container olayını açık event akışlarına yayımlar. Time sıfırsa şimdiki zaman kullanılır.
func (s *Server) Emit(ev dockerapi.Event) {
	when := ev.Time
	if when.IsZero() {
		when = time.Now()
	}
	payload := map[string]any{
		"Type": "container", "Action": ev.Action,
		"Actor": map[string]any{"ID": ev.ContainerID, "Attributes": ev.Attributes},
		"time":  when.Unix(), "timeNano": when.UnixNano(),
	}
	raw, _ := json.Marshal(payload)
	raw = append(raw, '\n')
	s.mu.Lock()
	defer s.mu.Unlock()
	for ch := range s.subs {
		select {
		case ch <- raw:
		default:
		}
	}
}

// lookup ID, ID öneki ya da adla container bulur; çağıran s.mu'yu tutmalıdır.
func (s *Server) lookup(ref string) *dockerapi.ContainerInfo {
	ref = strings.TrimPrefix(ref, "/")
	if info, ok := s.containers[ref]; ok {
		return info
	}
	for _, id := range s.order {
		info := s.containers[id]
		if strings.TrimPrefix(info.Name, "/") == ref || (len(ref) >= 4 && strings.HasPrefix(id, ref)) {
			return info
		}
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func notFound(w http.ResponseWriter, ref string) {
	writeJSON(w, http.StatusNotFound, map[string]string{"message": "No such container: " + ref})
}

func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	path := versionPrefix.ReplaceAllString(r.URL.Path, "")
	if path != "/_ping" {
		call := r.Method + " " + path
		s.mu.Lock()
		s.calls = append(s.calls, call)
		hooks := append([]func(){}, s.hooks[call]...)
		s.mu.Unlock()
		for _, hook := range hooks {
			hook()
		}
	}
	switch {
	case path == "/_ping":
		_, _ = w.Write([]byte("OK"))
	case path == "/version":
		writeJSON(w, http.StatusOK, map[string]string{"Version": "test", "ApiVersion": "1.41"})
	case path == "/containers/json" && r.Method == http.MethodGet:
		s.list(w, r)
	case path == "/volumes" && r.Method == http.MethodGet:
		s.volumeList(w, r)
	case path == "/events" && r.Method == http.MethodGet:
		s.events(w, r)
	case strings.HasPrefix(path, "/containers/"):
		ref, action, ok := strings.Cut(strings.TrimPrefix(path, "/containers/"), "/")
		if !ok {
			http.NotFound(w, r)
			return
		}
		s.container(w, r, ref, action)
	default:
		http.NotFound(w, r)
	}
}

// SetVolumes bir compose projesinin birimlerini ayarlar (GET /volumes bunları etiketleriyle döner).
func (s *Server) SetVolumes(project string, names ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.volumes == nil {
		s.volumes = map[string][]string{}
	}
	s.volumes[project] = names
}

func (s *Server) volumeList(w http.ResponseWriter, r *http.Request) {
	var filters struct {
		Label []string `json:"label"`
	}
	if raw := r.URL.Query().Get("filters"); raw != "" {
		_ = json.Unmarshal([]byte(raw), &filters)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []map[string]any{}
	for project, names := range s.volumes {
		matches := true
		for _, want := range filters.Label {
			if want != "com.docker.compose.project="+project {
				matches = false
			}
		}
		if !matches {
			continue
		}
		for _, name := range names {
			out = append(out, map[string]any{"Name": name, "Labels": map[string]string{"com.docker.compose.project": project}})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"Volumes": out, "Warnings": nil})
}

func (s *Server) list(w http.ResponseWriter, r *http.Request) {
	var filters struct {
		Label []string `json:"label"`
	}
	if raw := r.URL.Query().Get("filters"); raw != "" {
		_ = json.Unmarshal([]byte(raw), &filters)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []map[string]any{}
	for _, id := range s.order {
		info := s.containers[id]
		matches := true
		for _, want := range filters.Label {
			key, value, hasValue := strings.Cut(want, "=")
			have, present := info.Config.Labels[key]
			if !present || (hasValue && have != value) {
				matches = false
			}
		}
		if !matches {
			continue
		}
		if !info.State.Running && r.URL.Query().Get("all") == "" {
			continue
		}
		out = append(out, map[string]any{"Id": info.ID, "Names": []string{info.Name}, "Labels": info.Config.Labels, "State": info.State.Status})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) container(w http.ResponseWriter, r *http.Request, ref, action string) {
	s.mu.Lock()
	info := s.lookup(ref)
	if info == nil {
		s.mu.Unlock()
		notFound(w, ref)
		return
	}
	switch {
	case action == "json" && r.Method == http.MethodGet:
		snapshot := *info
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, snapshot)
	case action == "start" && r.Method == http.MethodPost:
		if info.State.Running {
			s.mu.Unlock()
			w.WriteHeader(http.StatusNotModified)
			return
		}
		info.State.Running, info.State.Status, info.State.ExitCode, info.State.FinishedAt = true, "running", 0, "0001-01-01T00:00:00Z"
		s.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	case action == "stop" && r.Method == http.MethodPost:
		if !info.State.Running {
			s.mu.Unlock()
			w.WriteHeader(http.StatusNotModified)
			return
		}
		info.State.Running, info.State.Status, info.State.FinishedAt = false, "exited", time.Now().UTC().Format(time.RFC3339Nano)
		s.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	case action == "restart" && r.Method == http.MethodPost:
		info.State.Running, info.State.Status, info.State.ExitCode, info.State.FinishedAt = true, "running", 0, "0001-01-01T00:00:00Z"
		s.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	case action == "logs" && r.Method == http.MethodGet:
		frames := append([]byte(nil), s.logs[info.ID]...)
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/vnd.docker.raw-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(frames)
	default:
		s.mu.Unlock()
		http.NotFound(w, r)
	}
}

// events aboneliği başlıkları yollamadan önce kaydeder: istemci yanıtı aldığında Emit artık kaçmaz.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	ch := make(chan []byte, 64)
	s.mu.Lock()
	s.subs[ch] = struct{}{}
	done := s.done
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.subs, ch)
		s.mu.Unlock()
	}()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()
	for {
		select {
		case raw := <-ch:
			_, _ = w.Write(raw)
			flusher.Flush()
		case <-r.Context().Done():
			return
		case <-done:
			return
		}
	}
}
