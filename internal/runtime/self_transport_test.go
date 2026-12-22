package runtime

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// Kayıtlı bir HTTP isteği AgentShell'in kendisine panel başlıklarıyla gidemez: ajan isteği olarak işaretlenir, yönlendirmeyle de kaçamaz.
func TestOwnRequestsAreMarkedAsAgentRequests(t *testing.T) {
	var marks []string
	self := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		marks = append(marks, r.Header.Get("X-AgentShell-MCP-Client"))
	}))
	defer self.Close()
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-AgentShell-MCP-Client") != "" {
			t.Error("başka sunucuya işaret gitmemeli")
		}
		http.Redirect(w, r, self.URL+"/api/lounge/messages", http.StatusTemporaryRedirect)
	}))
	defer other.Close()
	m, _, _ := agentGateManager(t, Config{AgentSelfAddr: strings.TrimPrefix(self.URL, "http://")})
	for _, raw := range []string{self.URL, strings.Replace(self.URL, "127.0.0.1", "localhost", 1), other.URL} {
		target, _ := url.Parse(raw)
		if result := m.doHTTPRequest(context.Background(), http.MethodPost, target, map[string]string{"Origin": self.URL, "X-AgentShell-MCP-Client": ""}, "{}", 2000); result.Error != "" {
			t.Fatal(result.Error)
		}
	}
	if len(marks) != 3 || strings.Join(marks, ",") != "http-request,http-request,http-request" {
		t.Fatalf("işaretler = %v", marks)
	}
}
