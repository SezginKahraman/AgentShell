package httpapi

import (
	"net/http"
	"strings"
	"testing"
)

func TestEnvironmentLibraryHTTP(t *testing.T) {
	srv, _ := testServer(t)
	client := srv.Client()
	var lib map[string]any
	if status := request(t, client, http.MethodGet, srv.URL+"/api/environments", nil, &lib); status != http.StatusOK {
		t.Fatalf("get status=%d body=%v", status, lib)
	}
	names, _ := lib["names"].([]any)
	if len(names) != 4 || names[0] != "local" || names[1] != "prod" || names[2] != "stage" || names[3] != "test" {
		t.Fatalf("seeded library=%v", lib)
	}
	if status := request(t, client, http.MethodPut, srv.URL+"/api/environments", map[string]any{"names": []string{}}, &lib); status != http.StatusBadRequest {
		t.Fatalf("empty names status=%d body=%v", status, lib)
	}
	if status := request(t, client, http.MethodPut, srv.URL+"/api/environments", map[string]any{"names": []string{"custom"}}, &lib); status != http.StatusBadRequest {
		t.Fatalf("custom status=%d body=%v", status, lib)
	}
	if status := request(t, client, http.MethodPut, srv.URL+"/api/environments", map[string]any{
		"names":  []string{"local", "prod"},
		"keys":   []string{"API_URL"},
		"values": map[string]map[string]string{"API_URL": {"local": "http://127.0.0.1", "prod": "https://api"}},
	}, &lib); status != http.StatusOK {
		t.Fatalf("put status=%d body=%v", status, lib)
	}
	if got := lib["names"].([]any); len(got) != 2 || got[1] != "prod" {
		t.Fatalf("saved names=%v", lib["names"])
	}
}

func TestEnvironmentLibraryHTTPRedactsAndRestoresSecrets(t *testing.T) {
	srv, _ := testServer(t)
	client := srv.Client()
	var lib map[string]any
	if status := request(t, client, http.MethodPut, srv.URL+"/api/environments", map[string]any{
		"names":       []string{"local", "prod"},
		"keys":        []string{"API_URL", "GOOGLE_TOKEN"},
		"secret_keys": []string{"GOOGLE_TOKEN"},
		"values":      map[string]map[string]string{"API_URL": {"local": "http://127.0.0.1"}, "GOOGLE_TOKEN": {"local": "tok-live"}},
	}, &lib); status != http.StatusOK {
		t.Fatalf("put status=%d body=%v", status, lib)
	}
	if lib["values"].(map[string]any)["GOOGLE_TOKEN"].(map[string]any)["local"] != "tok-live" {
		t.Fatalf("dashboard put must return the stored secret: %v", lib)
	}
	if status := request(t, client, http.MethodGet, srv.URL+"/api/environments", nil, &lib); status != http.StatusOK {
		t.Fatalf("get status=%d body=%v", status, lib)
	}
	if lib["values"].(map[string]any)["GOOGLE_TOKEN"].(map[string]any)["local"] != "tok-live" {
		t.Fatalf("dashboard get must return the stored secret: %v", lib)
	}
	if status := request(t, client, http.MethodGet, srv.URL+"/api/environments?redact_secrets=1", nil, &lib); status != http.StatusOK {
		t.Fatalf("redacted get status=%d body=%v", status, lib)
	}
	if lib["values"].(map[string]any)["GOOGLE_TOKEN"].(map[string]any)["local"] != "***" {
		t.Fatalf("mcp get must redact: %v", lib)
	}
	if status := request(t, client, http.MethodPut, srv.URL+"/api/environments?redact_secrets=1", map[string]any{
		"names":       []string{"local", "prod"},
		"keys":        []string{"API_URL", "GOOGLE_TOKEN"},
		"secret_keys": []string{"GOOGLE_TOKEN"},
		"values":      map[string]map[string]string{"API_URL": {"local": "http://127.0.0.1"}, "GOOGLE_TOKEN": {"local": "***"}},
	}, &lib); status != http.StatusOK {
		t.Fatalf("redacted put status=%d body=%v", status, lib)
	}
	if lib["values"].(map[string]any)["GOOGLE_TOKEN"].(map[string]any)["local"] != "***" {
		t.Fatalf("mcp put response must stay redacted: %v", lib)
	}
	if status := request(t, client, http.MethodGet, srv.URL+"/api/environments", nil, &lib); status != http.StatusOK {
		t.Fatalf("reload status=%d body=%v", status, lib)
	}
	if lib["values"].(map[string]any)["GOOGLE_TOKEN"].(map[string]any)["local"] != "tok-live" {
		t.Fatalf("*** must keep the stored secret: %v", lib)
	}
}

func TestStackEnvironmentValidationAndResolvedName(t *testing.T) {
	srv, _ := testServer(t)
	client := srv.Client()
	var lib map[string]any
	request(t, client, http.MethodPut, srv.URL+"/api/environments", map[string]any{"names": []string{"local", "prod"}, "keys": []string{"API_URL"}, "values": map[string]map[string]string{"API_URL": {"local": "http://127.0.0.1", "prod": "https://api"}}}, &lib)
	var command map[string]any
	if status := request(t, client, http.MethodPost, srv.URL+"/api/commands", map[string]any{"name": "API", "command": "true", "cwd": t.TempDir(), "kind": "task", "concurrency_policy": "allow"}, &command); status != http.StatusCreated {
		t.Fatalf("command status=%d body=%v", status, command)
	}
	commandID := command["id"].(string)
	var failure map[string]any
	if status := request(t, client, http.MethodPost, srv.URL+"/api/stacks", map[string]any{"name": "Bad", "command_ids": []string{commandID}, "environment": "staging"}, &failure); status != http.StatusBadRequest || !strings.Contains(fmtString(failure["error"]), "unknown") {
		t.Fatalf("unknown env status=%d body=%v", status, failure)
	}
	var stack map[string]any
	if status := request(t, client, http.MethodPost, srv.URL+"/api/stacks", map[string]any{
		"name":        "Hotel meta",
		"environment": "prod",
		"env":         map[string]map[string]string{"FEATURE": {"prod": "1"}},
		"members":     []map[string]any{{"command_id": commandID, "environment": "local"}},
	}, &stack); status != http.StatusCreated {
		t.Fatalf("stack status=%d body=%v", status, stack)
	}
	if stack["environment"] != "prod" || stack["resolved_environment"] != "custom" {
		t.Fatalf("create stack=%v", stack)
	}
	var view map[string]any
	if status := request(t, client, http.MethodGet, srv.URL+"/api/stacks/"+stack["id"].(string), nil, &view); status != http.StatusOK || view["resolved_environment"] != "custom" {
		t.Fatalf("get stack status=%d view=%v", status, view)
	}
	if status := request(t, client, http.MethodPut, srv.URL+"/api/stacks/"+stack["id"].(string), map[string]any{"environment": "prod"}, &view); status != http.StatusOK {
		t.Fatalf("switch status=%d body=%v", status, view)
	}
	if view["environment"] != "prod" || view["resolved_environment"] != "prod" {
		t.Fatalf("cleared pins view=%v", view)
	}
	members, _ := view["members"].([]any)
	if len(members) != 1 {
		t.Fatalf("members=%v", members)
	}
	member := members[0].(map[string]any)
	if member["environment"] != nil && member["environment"] != "" {
		t.Fatalf("pin still set: %v", member)
	}
	if status := request(t, client, http.MethodPut, srv.URL+"/api/environments", map[string]any{"names": []string{"local"}, "keys": []string{"API_URL"}}, &lib); status != http.StatusOK {
		t.Fatalf("drop prod status=%d body=%v", status, lib)
	}
	if status := request(t, client, http.MethodGet, srv.URL+"/api/stacks/"+stack["id"].(string), nil, &view); status != http.StatusOK || view["environment"] != "local" {
		t.Fatalf("remapped stack status=%d view=%v", status, view)
	}
}

func TestImportPostmanEnvironmentHTTP(t *testing.T) {
	srv, _ := testServer(t)
	client := srv.Client()
	var imported map[string]any
	if status := request(t, client, http.MethodPost, srv.URL+"/api/environments/import?redact_secrets=1", map[string]any{
		"name": "LOCAL",
		"values": []map[string]any{
			{"key": "token", "value": "sekret", "type": "secret"},
			{"key": "User-Agent", "value": "AgentShell"},
		},
	}, &imported); status != http.StatusOK {
		t.Fatalf("status=%d body=%v", status, imported)
	}
	values, _ := imported["values"].(map[string]any)
	token, _ := values["token"].(map[string]any)
	agent, _ := values["User_Agent"].(map[string]any)
	if token["local"] != "***" || agent["local"] != "AgentShell" {
		t.Fatalf("imported=%v", imported)
	}
	warnings, _ := imported["warnings"].([]any)
	if len(warnings) == 0 {
		t.Fatalf("expected a rename warning: %v", imported)
	}
}

func TestEnvironmentPostmanExportHTTP(t *testing.T) {
	srv, _ := testServer(t)
	client := srv.Client()
	var lib map[string]any
	if status := request(t, client, http.MethodPut, srv.URL+"/api/environments", map[string]any{
		"names":       []string{"local", "prod"},
		"keys":        []string{"API_URL", "GOOGLE_TOKEN"},
		"secret_keys": []string{"GOOGLE_TOKEN"},
		"values":      map[string]map[string]string{"API_URL": {"prod": "https://api"}, "GOOGLE_TOKEN": {"prod": "tok-live"}},
	}, &lib); status != http.StatusOK {
		t.Fatalf("put status=%d body=%v", status, lib)
	}
	var doc map[string]any
	if status := request(t, client, http.MethodGet, srv.URL+"/api/environments/postman?column=prod", nil, &doc); status != http.StatusOK {
		t.Fatalf("export status=%d body=%v", status, doc)
	}
	values, _ := doc["values"].([]any)
	if doc["name"] != "prod" || len(values) != 2 {
		t.Fatalf("doc=%v", doc)
	}
	secret, _ := values[1].(map[string]any)
	if secret["type"] != "secret" || secret["value"] != "" {
		t.Fatalf("secret must be redacted by default: %v", secret)
	}
	if status := request(t, client, http.MethodGet, srv.URL+"/api/environments/postman?column=prod&reveal_secrets=1", nil, &doc); status != http.StatusOK {
		t.Fatalf("reveal status=%d body=%v", status, doc)
	}
	if doc["values"].([]any)[1].(map[string]any)["value"] != "tok-live" {
		t.Fatalf("revealed=%v", doc)
	}
	if status := request(t, client, http.MethodGet, srv.URL+"/api/environments/postman?column=nope", nil, &doc); status != http.StatusBadRequest {
		t.Fatalf("unknown column status=%d", status)
	}
}
