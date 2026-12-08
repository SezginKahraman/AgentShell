package httpapi

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// historyAPI bir upstream, local ortamı ve bu upstream'e giden kayıtlı bir istek kurar.
func historyAPI(t *testing.T) (srvURL string, client *http.Client, requestID string, setBody func(string)) {
	t.Helper()
	var body atomic.Value
	body.Store(`{"rate":100}`)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, body.Load().(string))
	}))
	t.Cleanup(upstream.Close)
	srv, _ := testServer(t)
	client = srv.Client()
	var lib map[string]any
	if status := request(t, client, http.MethodPut, srv.URL+"/api/environments", map[string]any{
		"names": []string{"local"}, "keys": []string{"API_URL"},
		"values": map[string]map[string]string{"API_URL": {"local": upstream.URL}},
	}, &lib); status != http.StatusOK {
		t.Fatalf("env status=%d body=%v", status, lib)
	}
	var collection, created map[string]any
	if status := request(t, client, http.MethodPost, srv.URL+"/api/http-collections", map[string]any{"name": "API"}, &collection); status != http.StatusCreated {
		t.Fatalf("collection status=%d body=%v", status, collection)
	}
	if status := request(t, client, http.MethodPost, srv.URL+"/api/http-requests", map[string]any{"collection_id": collection["id"], "name": "Rate", "method": "GET", "url": "{{API_URL}}/rate"}, &created); status != http.StatusCreated {
		t.Fatalf("request status=%d body=%v", status, created)
	}
	return srv.URL, client, created["id"].(string), func(next string) { body.Store(next) }
}

func send(t *testing.T, base string, client *http.Client, id string) {
	t.Helper()
	var sent map[string]any
	if status := request(t, client, http.MethodPost, base+"/api/http-requests/"+id+"/send", nil, &sent); status != http.StatusOK {
		t.Fatalf("send status=%d body=%v", status, sent)
	}
}

func TestHTTPHistoryListEntryAndCompareRoutes(t *testing.T) {
	base, client, id, setBody := historyAPI(t)
	send(t, base, client, id)
	setBody(`{"rate":120,"extra":true}`)
	send(t, base, client, id)

	var list []map[string]any
	if status := request(t, client, http.MethodGet, base+"/api/http-requests/"+id+"/history", nil, &list); status != http.StatusOK || len(list) != 2 {
		t.Fatalf("list status=%d body=%v", status, list)
	}
	if list[0]["status"] != float64(200) || list[0]["environment"] != "local" || list[0]["method"] != "GET" {
		t.Fatalf("summary = %v", list[0])
	}
	if _, hasBody := list[0]["body"]; hasBody {
		t.Fatalf("summaries must not carry bodies: %v", list[0])
	}
	newest, oldest := list[0]["id"].(string), list[1]["id"].(string)

	var entry map[string]any
	if status := request(t, client, http.MethodGet, base+"/api/http-requests/"+id+"/history/"+newest, nil, &entry); status != http.StatusOK || entry["body"] != `{"rate":120,"extra":true}` {
		t.Fatalf("entry status=%d body=%v", status, entry)
	}

	var result map[string]any
	if status := request(t, client, http.MethodPost, base+"/api/http-requests/"+id+"/history/compare", map[string]any{"left": oldest, "right": newest}, &result); status != http.StatusOK {
		t.Fatalf("compare status=%d body=%v", status, result)
	}
	left, _ := result["left"].(map[string]any)
	diff, _ := result["diff"].(map[string]any)
	if left["environment"] != "local" || left["sent_at"] == nil || diff == nil || len(diff["entries"].([]any)) != 2 {
		t.Fatalf("compare result = %v", result)
	}
}

func TestHTTPHistoryErrors(t *testing.T) {
	base, client, id, _ := historyAPI(t)
	send(t, base, client, id)
	var list []map[string]any
	request(t, client, http.MethodGet, base+"/api/http-requests/"+id+"/history", nil, &list)
	own := list[0]["id"].(string)

	var failure map[string]any
	if status := request(t, client, http.MethodGet, base+"/api/http-requests/missing/history", nil, &failure); status != http.StatusNotFound {
		t.Fatalf("unknown request status=%d", status)
	}
	if status := request(t, client, http.MethodGet, base+"/api/http-requests/"+id+"/history/nope", nil, &failure); status != http.StatusNotFound {
		t.Fatalf("unknown entry status=%d", status)
	}
	if status := request(t, client, http.MethodPost, base+"/api/http-requests/"+id+"/history/compare", map[string]any{"left": own, "right": "nope"}, &failure); status != http.StatusNotFound {
		t.Fatalf("compare with a missing entry status=%d", status)
	}
	// Başka isteğin girişi bu isteğin yolundan okunamaz.
	var created map[string]any
	var collection map[string]any
	request(t, client, http.MethodPost, base+"/api/http-collections", map[string]any{"name": "Other"}, &collection)
	request(t, client, http.MethodPost, base+"/api/http-requests", map[string]any{"collection_id": collection["id"], "name": "Other", "method": "GET", "url": "{{API_URL}}/o"}, &created)
	otherID := created["id"].(string)
	if status := request(t, client, http.MethodGet, base+"/api/http-requests/"+otherID+"/history/"+own, nil, &failure); status != http.StatusNotFound {
		t.Fatalf("an entry of another request status=%d", status)
	}
	if status := request(t, client, http.MethodPost, base+"/api/http-requests/"+otherID+"/history/compare", map[string]any{"left": own, "right": own}, &failure); status != http.StatusNotFound {
		t.Fatalf("compare with an entry of another request status=%d", status)
	}
	if status := request(t, client, http.MethodDelete, base+"/api/http-requests/"+id+"/history", nil, &failure); status != http.StatusMethodNotAllowed {
		t.Fatalf("delete status=%d", status)
	}
}

func TestSettingsReadWriteAndValidateTheHistoryLimit(t *testing.T) {
	base, client, id, _ := historyAPI(t)
	var settings map[string]any
	if status := request(t, client, http.MethodGet, base+"/api/settings", nil, &settings); status != http.StatusOK || settings["http_history_limit"] != float64(5) {
		t.Fatalf("default settings status=%d body=%v", status, settings)
	}
	if status := request(t, client, http.MethodPut, base+"/api/settings", map[string]any{"http_history_limit": 2}, &settings); status != http.StatusOK || settings["http_history_limit"] != float64(2) {
		t.Fatalf("put status=%d body=%v", status, settings)
	}
	for _, bad := range []int{0, 51, -3} {
		var failure map[string]any
		if status := request(t, client, http.MethodPut, base+"/api/settings", map[string]any{"http_history_limit": bad}, &failure); status != http.StatusBadRequest {
			t.Fatalf("limit %d status=%d body=%v", bad, status, failure)
		}
	}
	var failure map[string]any
	if status := request(t, client, http.MethodPut, base+"/api/settings", map[string]any{"unknown": 1}, &failure); status != http.StatusBadRequest {
		t.Fatalf("unknown key status=%d", status)
	}
	request(t, client, http.MethodGet, base+"/api/settings", nil, &settings)
	if settings["http_history_limit"] != float64(2) {
		t.Fatalf("a rejected write changed the limit: %v", settings)
	}

	// Yeni sınır sonraki gönderimde uygulanır.
	for i := 0; i < 3; i++ {
		send(t, base, client, id)
	}
	var list []map[string]any
	request(t, client, http.MethodGet, base+"/api/http-requests/"+id+"/history", nil, &list)
	if len(list) != 2 {
		t.Fatalf("history has %d entries, want the limit of 2", len(list))
	}
}

func TestDeletingARequestRemovesItsHistoryRoute(t *testing.T) {
	base, client, id, _ := historyAPI(t)
	send(t, base, client, id)
	if status := request(t, client, http.MethodDelete, base+"/api/http-requests/"+id, nil, nil); status != http.StatusNoContent {
		t.Fatalf("delete status=%d", status)
	}
	var failure map[string]any
	if status := request(t, client, http.MethodGet, base+"/api/http-requests/"+id+"/history", nil, &failure); status != http.StatusNotFound {
		t.Fatalf("history of a deleted request status=%d", status)
	}
}
