package httpapi

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHTTPRequestCompareEndpoint(t *testing.T) {
	serve := func(body string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, body)
		}))
	}
	local, prod := serve(`{"rate":100,"state":"ok"}`), serve(`{"rate":120,"state":"ok"}`)
	defer local.Close()
	defer prod.Close()
	srv, _ := testServer(t)
	client := srv.Client()
	if status := request(t, client, http.MethodPut, srv.URL+"/api/environments", map[string]any{
		"names": []string{"local", "prod"}, "keys": []string{"API_URL"},
		"values": map[string]map[string]string{"API_URL": {"local": local.URL, "prod": prod.URL}},
	}, nil); status != http.StatusOK {
		t.Fatalf("env status=%d", status)
	}
	var collection map[string]any
	if status := request(t, client, http.MethodPost, srv.URL+"/api/http-collections", map[string]any{"name": "Rates"}, &collection); status != http.StatusCreated {
		t.Fatalf("collection status=%d", status)
	}
	create := func(method string) map[string]any {
		var saved map[string]any
		if status := request(t, client, http.MethodPost, srv.URL+"/api/http-requests", map[string]any{"collection_id": collection["id"], "name": method + " rates", "method": method, "url": "{{API_URL}}/rates"}, &saved); status != http.StatusCreated {
			t.Fatalf("request status=%d", status)
		}
		return saved
	}
	get, post := create("GET"), create("POST")
	path := func(item map[string]any) string {
		return srv.URL + "/api/http-requests/" + item["id"].(string) + "/compare"
	}

	var result map[string]any
	if status := request(t, client, http.MethodPost, path(get), map[string]any{"environments": []string{"local", "prod"}}, &result); status != http.StatusOK {
		t.Fatalf("compare status=%d body=%v", status, result)
	}
	diff, _ := result["diff"].(map[string]any)
	entries, _ := diff["entries"].([]any)
	if len(entries) != 1 || entries[0].(map[string]any)["path"] != "rate" || entries[0].(map[string]any)["kind"] != "changed" {
		t.Fatalf("diff=%v", result["diff"])
	}
	if result["left"].(map[string]any)["environment"] != "local" || result["right"].(map[string]any)["status"] != float64(200) {
		t.Fatalf("sides=%v / %v", result["left"], result["right"])
	}
	var stored map[string]any
	request(t, client, http.MethodGet, srv.URL+"/api/http-requests/"+get["id"].(string), nil, &stored)
	if stored["last_result"] != nil {
		t.Fatalf("compare must not write last_result: %v", stored["last_result"])
	}

	var failure map[string]any
	for name, body := range map[string]map[string]any{
		"one environment": {"environments": []string{"local"}},
		"same twice":      {"environments": []string{"local", "local"}},
		"unknown profile": {"environments": []string{"local", "qa"}},
	} {
		if status := request(t, client, http.MethodPost, path(get), body, &failure); status != http.StatusBadRequest {
			t.Errorf("%s: status=%d body=%v", name, status, failure)
		}
	}
	if status := request(t, client, http.MethodPost, path(post), map[string]any{"environments": []string{"local", "prod"}}, &failure); status != http.StatusBadRequest {
		t.Fatalf("POST without confirm_unsafe must be 400, got %d %v", status, failure)
	}
	if status := request(t, client, http.MethodPost, path(post), map[string]any{"environments": []string{"local", "prod"}, "confirm_unsafe": true}, &result); status != http.StatusOK {
		t.Fatalf("confirmed POST status=%d body=%v", status, result)
	}
	if status := request(t, client, http.MethodGet, path(get), nil, nil); status != http.StatusMethodNotAllowed {
		t.Fatalf("GET compare must be 405, got %d", status)
	}
}
