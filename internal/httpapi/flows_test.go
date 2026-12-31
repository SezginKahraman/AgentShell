package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/agentshell/agentshell/internal/domain"
)

func TestFlowsAreBuiltByAgentsAndPrivateResultsStayInTheDashboard(t *testing.T) {
	srv, _ := testServer(t)
	agent := map[string]string{} // Origin yok: istek panelden değil
	do := func(method, path string, body any, headers map[string]string, want int) string {
		t.Helper()
		code, raw := panelDo(t, srv, method, path, body, headers)
		if code != want {
			t.Fatalf("%s %s = %d %s", method, path, code, raw)
		}
		return string(raw)
	}
	// Nöbetçi kendi adımlarını her turda bildirir.
	do(http.MethodPut, "/api/watchers", map[string]any{"name": "slack", "title": "Slack", "every_seconds": 180, "steps": []map[string]any{{"id": "draft", "title": "Yazar", "model": "opus", "effort": "high", "open": true}}}, agent, http.StatusNoContent)
	do(http.MethodPut, "/api/flows/slack", map[string]any{"steps": []map[string]any{{"id": "draft", "model": "sonnet"}}}, agent, http.StatusOK)
	do(http.MethodPut, "/api/flows/slack", map[string]any{"mode": "shadow"}, agent, http.StatusBadRequest)
	do(http.MethodPut, "/api/flows/slack", map[string]any{"mode": "off", "every_minutes": 10}, agent, http.StatusOK)
	do(http.MethodPost, "/api/flows/slack/chat", map[string]any{"title": "x", "text": "y"}, agent, http.StatusBadRequest)

	do(http.MethodPost, "/api/flows/slack/proposal", map[string]any{"accept": true}, agent, http.StatusForbidden)

	flow := map[string]any{"title": "Özet", "at": []string{"09:00"}, "steps": []map[string]any{{"title": "Bak", "model": "haiku", "instruction": "bak"}}}
	do(http.MethodPut, "/api/flows/ozet", flow, agent, http.StatusOK)
	do(http.MethodPost, "/api/flows/ozet/try", nil, agent, http.StatusBadRequest) // çalıştırıcı hiç sormadı
	list := do(http.MethodGet, "/api/flows?runner=1", nil, agent, http.StatusOK)
	if !strings.Contains(list, `"claude-sonnet-5-6"`) || strings.Index(list, `"slack"`) > strings.Index(list, `"ozet"`) {
		t.Fatalf("liste = %s", list)
	}
	do(http.MethodPut, "/api/flows/ozet", map[string]any{"private": true}, agent, http.StatusBadRequest)
	do(http.MethodPut, "/api/flows/ozet", map[string]any{"private": true}, nil, http.StatusOK)
	var tried domain.Flow
	if err := json.Unmarshal([]byte(do(http.MethodPost, "/api/flows/ozet/try", nil, nil, http.StatusAccepted)), &tried); err != nil {
		t.Fatal(err)
	}
	do(http.MethodPut, "/api/flows/ozet/trial", map[string]any{"requested_at": tried.Trial.RequestedAt, "items": []map[string]any{{"title": "özel yazışma", "send": true}}}, agent, http.StatusNoContent)
	if got := do(http.MethodGet, "/api/flows/ozet", nil, agent, http.StatusOK); strings.Contains(got, "özel yazışma\"") {
		t.Fatalf("özel sonuç ajana gitti: %s", got)
	}
	if got := do(http.MethodGet, "/api/flows/ozet", nil, nil, http.StatusOK); !strings.Contains(got, "özel yazışma\"") {
		t.Fatalf("panel = %s", got)
	}
	do(http.MethodPut, "/api/flows/ozet", map[string]any{"title": "x", "seen": "2026-01-01T00:00:00Z"}, nil, http.StatusConflict)
	do(http.MethodDelete, "/api/flows/ozet", nil, agent, http.StatusNoContent)
	do(http.MethodGet, "/api/flows/ozet", nil, agent, http.StatusNotFound)
}
