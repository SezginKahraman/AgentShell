package httpapi

import (
	"net"
	"net/http"
	"net/url"
	"strings"
)

// mcpClientHeader MCP köprüsünün her isteğe eklediği başlıktır; panele özel uçlar bunu taşıyan istekleri reddeder.
const mcpClientHeader = "X-AgentShell-MCP-Client"

// dashboardRequest isteğin AgentShell panelinden geldiğini söyler: MCP köprü başlığı yok, Host 127.0.0.1:<port> ya da localhost:<port>
// (DNS yeniden bağlama saldırısı farklı bir Host taşır) ve Origin ya aynı iki adresten biri ve aynı port ya da hiç yok. Tarayıcılar aynı kaynaktan
// yapılan GET isteklerine Origin eklemez; bu durumda Sec-Fetch-Site "same-origin" olmalıdır (başka sitenin sayfası "cross-site" gönderir).
// Başlıklar yerel bir süreç tarafından taklit edilebilir: bu denetim tarayıcıdaki başka sitelere ve MCP köprüsüne karşıdır, kimlik doğrulama değildir.
func (s *Server) dashboardRequest(r *http.Request) bool {
	if r.Header.Get(mcpClientHeader) != "" {
		return false
	}
	hostName, port, err := net.SplitHostPort(r.Host)
	if err != nil || !loopbackName(hostName) || port == "" {
		return false
	}
	if s.listenAddr != "" {
		if _, listenPort, listenErr := net.SplitHostPort(s.listenAddr); listenErr == nil && listenPort != port {
			return false
		}
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return r.Header.Get("Sec-Fetch-Site") == "same-origin"
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Scheme != "http" || parsed.Path != "" || parsed.User != nil {
		return false
	}
	return loopbackName(parsed.Hostname()) && parsed.Port() == port
}

func loopbackName(name string) bool {
	return name == "127.0.0.1" || strings.EqualFold(name, "localhost")
}

// dashboardOnly panele özel uçların girişidir: panel dışından gelen isteğe 403 yazar ve false döner. Sohbet başlatma, durdurma ve onay uçları da aynı denetimi kullanır.
func (s *Server) dashboardOnly(w http.ResponseWriter, r *http.Request) bool {
	if s.dashboardRequest(r) {
		return true
	}
	writeError(w, http.StatusForbidden, "Bu uç yalnız AgentShell panelinden kullanılabilir")
	return false
}
