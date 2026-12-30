package httpapi

import (
	"net/http"
	"strings"
	"testing"
)

func TestWatchersAreShownOnlyInTheDashboard(t *testing.T) {
	srv, _ := testServer(t)
	agent := map[string]string{} // Origin yok: istek panelden değil
	put := func(body map[string]any) int {
		t.Helper()
		code, _ := panelDo(t, srv, http.MethodPut, "/api/watchers", body, agent)
		return code
	}
	good := map[string]any{"name": "slack", "title": "Slack", "every_seconds": 180, "notes": []map[string]any{{"at": "2026-12-30T10:00:00Z", "text": "DM", "detail": "özel yazışma"}}}
	if code := put(good); code != http.StatusNoContent {
		t.Fatalf("kayıt = %d", code)
	}
	if code := put(good); code != http.StatusNoContent { // aynı ad üstüne yazılır
		t.Fatalf("ikinci kayıt = %d", code)
	}
	_, panel := panelDo(t, srv, http.MethodGet, "/api/lounge", nil, nil)
	if got := string(panel); strings.Count(got, `"name":"slack"`) != 1 || !strings.Contains(got, "özel yazışma") {
		t.Fatalf("panel = %s", got)
	}
	if _, other := panelDo(t, srv, http.MethodGet, "/api/lounge", nil, agent); strings.Contains(string(other), "özel yazışma") {
		t.Fatal("yazışma Meydan'ı okuyan ajana gitti")
	}
	for name, body := range map[string]map[string]any{
		"adsız":       {"title": "x", "every_seconds": 1},
		"süresiz":     {"name": "x", "title": "x"},
		"http adresi": {"name": "x", "title": "x", "every_seconds": 1, "notes": []map[string]any{{"at": "2026-12-30T10:00:00Z", "text": "a", "url": "javascript:alert(1)"}}},
		"renk":        {"name": "x", "title": "x", "every_seconds": 1, "notes": []map[string]any{{"at": "2026-12-30T10:00:00Z", "text": "a", "tone": "pembe"}}},
	} {
		if code := put(body); code != http.StatusBadRequest {
			t.Errorf("%s = %d", name, code)
		}
	}
}

func TestOnlyAWatcherCanWakeTheWaitingChat(t *testing.T) {
	srv, _ := testServer(t)
	post := func(session string) int {
		code, _ := panelDo(t, srv, http.MethodPost, "/api/lounge/messages", map[string]any{"text": "haber", "news": true, "session_id": session}, map[string]string{})
		return code
	}
	if code := post("4f1c9a52-0000-4000-8000-000000000000"); code != http.StatusBadRequest {
		t.Fatalf("sohbet = %d", code)
	}
	if code := post("watcher:slack"); code != http.StatusCreated {
		t.Fatalf("nöbetçi = %d", code)
	}
}
