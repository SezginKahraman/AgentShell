package httpapi

import (
	"net/http"
	"strings"
	"testing"
)

func TestUsageAndSearchAreReadOnlyByTheDashboard(t *testing.T) {
	srv, _ := testServer(t)
	agent := map[string]string{}
	bridge := map[string]string{"Origin": srv.URL, mcpClientHeader: "claude-code"}
	for _, path := range []string{"/api/usage?days=7", "/api/search?q=gizli"} {
		for _, headers := range []map[string]string{agent, bridge} {
			if code, raw := panelDo(t, srv, http.MethodGet, path, nil, headers); code != http.StatusForbidden {
				t.Fatalf("%s %v = %d %s", path, headers, code, raw)
			}
		}
	}
	report := map[string]any{"flow": "ozet", "step": "a", "models": map[string]any{"claude-haiku-5-5": map[string]any{"input": 1, "output": 2, "cost": 0.5}}}
	if code, raw := panelDo(t, srv, http.MethodPost, "/api/usage", report, agent); code != http.StatusNoContent {
		t.Fatalf("bildirim = %d %s", code, raw)
	}
	if code, _ := panelDo(t, srv, http.MethodPost, "/api/usage", map[string]any{}, agent); code != http.StatusBadRequest {
		t.Fatalf("boş bildirim = %d", code)
	}
	code, raw := panelDo(t, srv, http.MethodGet, "/api/usage?days=7", nil, nil)
	for _, want := range []string{`"limits":[]`, `"id":"ozet"`, `"share":1`, `"steps":[{"id":"a"`, `"scanning":false`, `"name":"Haiku 5.5"`} {
		if code != http.StatusOK || !strings.Contains(string(raw), want) {
			t.Fatalf("eksik %s: %d %s", want, code, raw)
		}
	}
	if code, _ = panelDo(t, srv, http.MethodGet, "/api/usage?days=3", nil, nil); code != http.StatusBadRequest {
		t.Fatalf("days=3 = %d", code)
	}
	code, raw = panelDo(t, srv, http.MethodGet, "/api/search?q=yok", nil, nil)
	if want := `{"groups":[{"kind":"work_item","total":0,"hits":[]},{"kind":"lounge","total":0,"hits":[]},{"kind":"page","total":0,"hits":[]},{"kind":"chat","total":0,"hits":[]}],"scanning":false}`; code != http.StatusOK || strings.TrimSpace(string(raw)) != want {
		t.Fatalf("arama = %d %s", code, raw)
	}
}
