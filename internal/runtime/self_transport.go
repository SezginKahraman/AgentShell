package runtime

import (
	"net"
	"net/http"
)

// selfTransport AgentShell'in kendi adresine giden istekleri ajan isteği olarak işaretler (yönlendirmeler dahil). HTTP isteği ve check başlıklarını ajan yazabilir;
// işaret olmasa panelden gelmiş gibi başlık koyup kullanıcı adına yazabilir ya da panele özel onayları verebilirdi.
type selfTransport struct {
	base http.RoundTripper
	port string
}

func (m *Manager) agentTransport(base http.RoundTripper) http.RoundTripper {
	_, port, err := net.SplitHostPort(m.cfg.AgentSelfAddr)
	if err != nil {
		return base
	}
	return selfTransport{base: base, port: port}
}

func (t selfTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Port() == t.port {
		req = req.Clone(req.Context())
		req.Header.Set("X-AgentShell-MCP-Client", "http-request")
	}
	return t.base.RoundTrip(req)
}
