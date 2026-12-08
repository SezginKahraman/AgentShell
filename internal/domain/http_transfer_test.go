package domain

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func sampleCollection() HTTPCollection {
	return HTTPCollection{
		ID:          "httpcol_1",
		Name:        "Hotel Meta API",
		Description: "Rates",
		ProjectID:   "project_1",
		StackID:     "stack_1",
		Environment: "local",
		SortOrder:   3,
		CreatedAt:   time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		UpdatedAt:   time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC),
		Requests: []HTTPRequest{{
			ID:           "httpreq_1",
			CollectionID: "httpcol_1",
			Name:         "List hotels",
			Method:       "POST",
			URL:          "{{API_URL}}/v1/hotels",
			Headers:      map[string]string{"Accept": "application/json"},
			Body:         `{"city":"IST"}`,
			BodyTemplates: []HTTPBodyTemplate{
				{ID: "default", Name: "Default", Body: `{"city":"IST"}`},
				{ID: "promo", Name: "Promo", Body: `{"city":"ANK"}`},
			},
			ActiveBodyID: "promo",
			TimeoutMS:    5000,
			LastResult:   &HTTPResult{Status: 200, Body: "tok-live"},
		}},
	}
}

func TestExportHTTPCollectionOmitsLocalState(t *testing.T) {
	got := ExportHTTPCollection(sampleCollection())
	if got.Kind != HTTPCollectionExportKind {
		t.Fatalf("kind=%q", got.Kind)
	}
	if got.Name != "Hotel Meta API" || got.Description != "Rates" || got.Environment != "local" {
		t.Fatalf("collection fields: %+v", got)
	}
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "httpcol_1") || strings.Contains(string(raw), "stack_1") || strings.Contains(string(raw), "project_1") || strings.Contains(string(raw), "tok-live") || strings.Contains(string(raw), "created_at") {
		t.Fatalf("export leaked local state: %s", raw)
	}
	if len(got.Requests) != 1 {
		t.Fatalf("requests=%d", len(got.Requests))
	}
	req := got.Requests[0]
	if req.Name != "List hotels" || req.Method != "POST" || req.URL != "{{API_URL}}/v1/hotels" || req.TimeoutMS != 5000 || req.ActiveBodyID != "promo" {
		t.Fatalf("request=%+v", req)
	}
	if req.Headers["Accept"] != "application/json" || len(req.BodyTemplates) != 2 || req.Body != `{"city":"IST"}` {
		t.Fatalf("request body/headers=%+v", req)
	}
}

func TestExportHTTPCollectionFileName(t *testing.T) {
	if got := ExportHTTPCollectionFileName("Hotel Meta API"); got != "Hotel Meta API.json" {
		t.Fatalf("got=%q", got)
	}
	if got := ExportHTTPCollectionFileName("a/b:c"); got != "a-b-c.json" {
		t.Fatalf("sanitized=%q", got)
	}
	if got := ExportHTTPCollectionFileName("   "); got != "collection.json" {
		t.Fatalf("empty=%q", got)
	}
}

func TestParseNativeHTTPCollectionExport(t *testing.T) {
	raw, err := json.Marshal(ExportHTTPCollection(sampleCollection()))
	if err != nil {
		t.Fatal(err)
	}
	got, err := ParseHTTPCollectionDocument(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Hotel Meta API" || got.Environment != "local" || len(got.Requests) != 1 {
		t.Fatalf("parsed=%+v", got)
	}
	if got.Requests[0].ActiveBodyID != "promo" || len(got.Requests[0].BodyTemplates) != 2 {
		t.Fatalf("templates=%+v", got.Requests[0])
	}
}

func TestParsePostmanCollectionV21(t *testing.T) {
	raw := []byte(`{
		"info": {
			"name": "Hotel Ads",
			"description": "Preview",
			"schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"
		},
		"auth": {"type": "apikey", "apikey": [
			{"key": "key", "value": "X-Api-Key"},
			{"key": "value", "value": "{{API_KEY}}"},
			{"key": "in", "value": "header"}
		]},
		"item": [
			{
				"name": "Auth",
				"item": [
					{
						"name": "Login",
						"request": {
							"method": "POST",
							"header": [
								{"key": "Content-Type", "value": "application/json"},
								{"key": "X-Skip", "value": "1", "disabled": true}
							],
							"auth": {"type": "bearer", "bearer": [{"key": "token", "value": "{{TOKEN}}"}]},
							"body": {"mode": "raw", "raw": "{\"user\":\"a\"}"},
							"url": {"raw": "{{API_URL}}/login"}
						}
					}
				]
			},
			{
				"name": "Health",
				"request": "https://example.com/health"
			},
			{
				"name": "Disabled",
				"disabled": true,
				"request": {"method": "GET", "url": "https://example.com/skip"}
			}
		]
	}`)
	got, err := ParseHTTPCollectionDocument(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Hotel Ads" || got.Description != "Preview" || got.Environment != "" {
		t.Fatalf("collection=%+v", got)
	}
	if len(got.Requests) != 2 {
		t.Fatalf("requests=%d %+v", len(got.Requests), got.Requests)
	}
	login := got.Requests[0]
	if login.Name != "Auth / Login" || login.Method != "POST" || login.URL != "{{API_URL}}/login" || login.Body != `{"user":"a"}` {
		t.Fatalf("login=%+v", login)
	}
	if login.Headers["Content-Type"] != "application/json" || login.Headers["Authorization"] != "Bearer {{TOKEN}}" {
		t.Fatalf("login headers=%v", login.Headers)
	}
	if _, ok := login.Headers["X-Skip"]; ok {
		t.Fatalf("disabled header leaked: %v", login.Headers)
	}
	if _, ok := login.Headers["X-Api-Key"]; ok {
		t.Fatalf("collection apikey should not override request bearer: %v", login.Headers)
	}
	health := got.Requests[1]
	if health.Name != "Health" || health.Method != "GET" || health.URL != "https://example.com/health" {
		t.Fatalf("health=%+v", health)
	}
	if health.Headers["X-Api-Key"] != "{{API_KEY}}" {
		t.Fatalf("inherited apikey=%v", health.Headers)
	}
}

func TestParsePostmanAuthBodiesAndMerge(t *testing.T) {
	raw := []byte(`{
		"info": {"name": "Intern", "schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},
		"variable": [{"key": "base", "value": "https://example.com"}],
		"item": [{
			"name": "InternApi",
			"description": "folder note",
			"auth": {"type": "bearer", "bearer": [{"key": "token", "value": "folder-token"}]},
			"item": [
				{
					"name": "Hotel A",
					"event": [{"listen": "prerequest", "script": {"exec": ["pm.environment.set('a', 'b')"]}}, {"listen": "test", "script": {"exec": ["pm.test('x', function() {})"]}}],
					"request": {
						"method": "POST",
						"header": [{"key": "apiKey", "value": "literal-key"}],
						"body": {"mode": "raw", "raw": "{\"password\":\"s3cret\",\"client_secret\":\"abc\",\"city\":\"IST\"}", "options": {"raw": {"language": "json"}}},
						"url": {"raw": "{{API_URL}}/hotels"},
						"auth": {"type": "noauth"}
					},
					"response": [{
						"name": "Ankara",
						"originalRequest": {"method": "POST", "body": {"mode": "raw", "raw": "{\"password\":\"s3cret\",\"city\":\"ANK\"}"}}
					}]
				},
				{
					"name": "Hotel B",
					"request": {
						"method": "POST",
						"header": [{"key": "apiKey", "value": "literal-key"}],
						"body": {"mode": "raw", "raw": "{\"password\":\"s3cret\",\"client_secret\":\"abc\",\"city\":\"AYT\"}", "options": {"raw": {"language": "json"}}},
						"url": "{{API_URL}}/hotels",
						"auth": {"type": "noauth"}
					}
				},
				{
					"name": "Upload",
					"request": {
						"method": "POST",
						"body": {"mode": "formdata", "formdata": [{"key": "a", "value": "b"}, {"key": "file", "type": "file", "value": "/tmp/a"}]},
						"url": "https://example.com/upload",
						"auth": {"type": "basic", "basic": [{"key": "username", "value": "user"}, {"key": "password", "value": "pass"}]}
					}
				},
				{
					"name": "Search",
					"request": {
						"method": "GET",
						"url": "https://example.com/search",
						"auth": {"type": "apikey", "apikey": [{"key": "key", "value": "api_key"}, {"key": "value", "value": "{{API_KEY}}"}, {"key": "in", "value": "query"}]}
					}
				},
				{
					"name": "OAuth",
					"request": {
						"method": "GET",
						"url": "https://example.com/oauth",
						"auth": {"type": "oauth2", "oauth2": [{"key": "accessToken", "value": "{{TOKEN}}"}, {"key": "headerPrefix", "value": "Bearer"}]}
					}
				},
				{
					"name": "Inherited",
					"request": {"method": "GET", "url": "https://example.com/inherited"}
				}
			]
		}]
	}`)
	got, err := ImportHTTPCollectionDocument(raw)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]HTTPRequestDocument{}
	for _, req := range got.Document.Requests {
		byName[req.Name] = req
	}
	hotels, ok := byName["InternApi"]
	if !ok {
		t.Fatalf("merged request missing: %+v", got.Document.Requests)
	}
	if hotels.Headers["Content-Type"] != "application/json" || hotels.Headers["apiKey"] != "{{API_KEY}}" {
		t.Fatalf("hotel headers=%v", hotels.Headers)
	}
	if _, auth := hotels.Headers["Authorization"]; auth {
		t.Fatalf("noauth should not inherit folder bearer: %v", hotels.Headers)
	}
	if !strings.Contains(hotels.Body, `"password":"{{PASSWORD}}"`) || !strings.Contains(hotels.Body, `"client_secret":"{{CLIENT_SECRET}}"`) {
		t.Fatalf("body=%s", hotels.Body)
	}
	if len(hotels.BodyTemplates) < 2 {
		t.Fatalf("templates=%+v", hotels.BodyTemplates)
	}
	var sawB, sawExample bool
	for _, item := range hotels.BodyTemplates {
		if item.Name == "Hotel B" && strings.Contains(item.Body, "AYT") {
			sawB = true
		}
		if item.Name == "Ankara" {
			sawExample = true
		}
	}
	if !sawB || !sawExample {
		t.Fatalf("templates=%+v", hotels.BodyTemplates)
	}
	upload := byName["InternApi / Upload"]
	if upload.Headers["Content-Type"] != "application/x-www-form-urlencoded" || upload.Body != "a=b" {
		t.Fatalf("upload=%+v", upload)
	}
	if upload.Headers["Authorization"] != "Basic dXNlcjpwYXNz" {
		t.Fatalf("basic=%v", upload.Headers["Authorization"])
	}
	search := byName["InternApi / Search"]
	if search.URL != "https://example.com/search?api_key={{API_KEY}}" {
		t.Fatalf("query auth=%q", search.URL)
	}
	oauth := byName["InternApi / OAuth"]
	if oauth.Headers["Authorization"] != "Bearer {{TOKEN}}" {
		t.Fatalf("oauth=%v", oauth.Headers)
	}
	inherited := byName["InternApi / Inherited"]
	if inherited.Headers["Authorization"] != "Bearer folder-token" {
		t.Fatalf("folder auth=%v", inherited.Headers)
	}
	secretValues := map[string]string{}
	for _, secret := range got.Secrets {
		secretValues[secret.Key] = secret.Value
	}
	if secretValues["API_KEY"] != "literal-key" || secretValues["PASSWORD"] != "s3cret" || secretValues["CLIENT_SECRET"] != "abc" {
		t.Fatalf("secrets=%v", got.Secrets)
	}
	joined := strings.Join(got.Warnings, "\n")
	for _, want := range []string{"pre-request", "test scripts", "request descriptions", "collection or folder variables", "example responses", "file fields", "merged 1 requests"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("warnings missing %q: %s", want, joined)
		}
	}
}

func TestImportPostmanEnvironmentColumn(t *testing.T) {
	lib := EnvironmentLibrary{Names: []string{"local", "prod"}, Keys: []string{"API_URL"}, Values: map[string]map[string]string{
		"API_URL": {"local": "http://local"},
	}}
	raw := []byte(`{
		"name": "PROD",
		"values": [
			{"key": "API_URL", "value": "https://prod.example", "enabled": true},
			{"key": "token", "value": "sekret", "type": "secret"},
			{"key": "User-Agent", "value": "AgentShell"},
			{"key": "X-Mobile App", "value": "ios"},
			{"key": "1bad!", "value": "x"},
			{"key": "skip", "value": "no", "enabled": false}
		]
	}`)
	got, warnings, err := ImportPostmanEnvironment(lib, raw, "")
	if err != nil {
		t.Fatal(err)
	}
	if got.Values["API_URL"]["local"] != "http://local" || got.Values["API_URL"]["prod"] != "https://prod.example" {
		t.Fatalf("values=%v", got.Values)
	}
	if got.Values["token"]["prod"] != "sekret" || got.Values["User_Agent"]["prod"] != "AgentShell" || got.Values["X_Mobile_App"]["prod"] != "ios" {
		t.Fatalf("imported=%v", got.Values)
	}
	if got.Values["_1bad"]["prod"] != "x" {
		t.Fatalf("normalized=%v warnings=%v", got.Values, warnings)
	}
	if !stringListHas(got.SecretKeys, "token") {
		t.Fatalf("secret_keys=%v", got.SecretKeys)
	}
	if stringListHas(got.SecretKeys, "API_URL") || stringListHas(got.SecretKeys, "User_Agent") || stringListHas(got.SecretKeys, "X_Mobile_App") {
		t.Fatalf("non-secrets marked secret: %v", got.SecretKeys)
	}
	joined := strings.Join(warnings, "\n")
	if !strings.Contains(joined, "disabled") || !strings.Contains(joined, "1bad!") || !strings.Contains(joined, "User-Agent") || !strings.Contains(joined, "X-Mobile App") {
		t.Fatalf("warnings=%v", warnings)
	}
}

func TestImportPostmanLiftsFormJSONAndReusesKey(t *testing.T) {
	raw := []byte(`{
		"info": {"name": "Secrets", "schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},
		"item": [
			{
				"name": "InternApi",
				"item": [{
					"name": "UrlShortener",
					"request": {
						"method": "POST",
						"url": "https://example.com/short",
						"body": {"mode": "urlencoded", "urlencoded": [{"key": "apiKey", "value": "literal-key"}, {"key": "name", "value": "home"}]}
					},
					"response": [{
						"name": "Success",
						"originalRequest": {"method": "POST", "body": {"mode": "urlencoded", "urlencoded": [{"key": "apiKey", "value": "literal-key"}, {"key": "name", "value": "other"}]}}
					}]
				}]
			},
			{
				"name": "Account / App / Login",
				"request": {
					"method": "POST",
					"url": "https://example.com/login",
					"body": {"mode": "raw", "raw": "{\"username\":\"ada@example.com\",\"nickname\":\"admin\",\"password\":\"s3cret\",\"apiKey\":\"literal-key\",\"city\":\"IST\"}", "options": {"raw": {"language": "json"}}}
				},
				"response": [{
					"name": "Retry",
					"originalRequest": {"method": "POST", "body": {"mode": "raw", "raw": "{\"username\":\"ada@example.com\",\"apiKey\":\"literal-key\",\"city\":\"ANK\"}", "options": {"raw": {"language": "json"}}}}
				}]
			}
		]
	}`)
	got, err := ImportHTTPCollectionDocument(raw)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]HTTPRequestDocument{}
	for _, req := range got.Document.Requests {
		byName[req.Name] = req
	}
	shortener := byName["InternApi / UrlShortener"]
	if shortener.Body != "apiKey={{API_KEY}}&name=home" {
		t.Fatalf("form body=%q", shortener.Body)
	}
	var success string
	for _, item := range shortener.BodyTemplates {
		if item.Name == "Success" {
			success = item.Body
		}
	}
	if success != "apiKey={{API_KEY}}&name=other" {
		t.Fatalf("success template=%q templates=%+v", success, shortener.BodyTemplates)
	}
	login := byName["Account / App / Login"]
	if !strings.Contains(login.Body, `"apiKey":"{{API_KEY}}"`) || !strings.Contains(login.Body, `"username":"{{USERNAME}}"`) || !strings.Contains(login.Body, `"password":"{{PASSWORD}}"`) || !strings.Contains(login.Body, `"nickname":"admin"`) || !strings.Contains(login.Body, `"city":"IST"`) {
		t.Fatalf("login body=%s", login.Body)
	}
	var retry string
	for _, item := range login.BodyTemplates {
		if item.Name == "Retry" {
			retry = item.Body
		}
	}
	if !strings.Contains(retry, `"apiKey":"{{API_KEY}}"`) || !strings.Contains(retry, `"username":"{{USERNAME}}"`) || !strings.Contains(retry, `"city":"ANK"`) {
		t.Fatalf("retry template=%s", retry)
	}
	lib := EnvironmentLibrary{
		Names: []string{"local"}, Keys: []string{"internApiKey"}, SecretKeys: []string{"internApiKey"},
		Values: map[string]map[string]string{"internApiKey": {"local": "literal-key"}},
	}
	next, renames, warnings, err := StoreImportedSecrets(lib, "local", got.Secrets)
	if err != nil {
		t.Fatal(err)
	}
	RewriteImportPlaceholders(&got.Document, renames)
	if renames["API_KEY"] != "internApiKey" || stringListHas(next.Keys, "API_KEY") {
		t.Fatalf("renames=%v keys=%v warnings=%v", renames, next.Keys, warnings)
	}
	if !strings.Contains(got.Document.Requests[0].Body, "{{internApiKey}}") {
		t.Fatalf("rewritten=%+v", got.Document.Requests[0])
	}
	if next.Values["internApiKey"]["local"] != "literal-key" || !stringListHas(next.SecretKeys, "USERNAME") || !stringListHas(next.SecretKeys, "PASSWORD") {
		t.Fatalf("library=%+v", next)
	}
}

func TestImportPostmanEnvironmentSuffixColumnAndSecretNames(t *testing.T) {
	lib := EnvironmentLibrary{Names: []string{"local", "prod"}, Keys: []string{"API_URL"}, Values: map[string]map[string]string{
		"API_URL": {"local": "http://local"},
	}}
	raw := []byte(`{"name":"HOT-CORE-LOCAL","values":[{"key":"clientSecret","value":"abc"},{"key":"db_password","value":"p"}]}`)
	got, warnings, err := ImportPostmanEnvironment(lib, raw, "")
	if err != nil {
		t.Fatal(err)
	}
	if got.Values["clientSecret"]["local"] != "abc" || got.Values["db_password"]["local"] != "p" || got.Values["API_URL"]["local"] != "http://local" {
		t.Fatalf("values=%v", got.Values)
	}
	if _, ok := got.Values["clientSecret"]["hot-core-local"]; ok {
		t.Fatalf("opened a custom column: %v", got.Names)
	}
	if !stringListHas(got.SecretKeys, "clientSecret") || !stringListHas(got.SecretKeys, "db_password") {
		t.Fatalf("secret_keys=%v", got.SecretKeys)
	}
	if !strings.Contains(strings.Join(warnings, "\n"), `mapped environment "HOT-CORE-LOCAL" to column "local"`) {
		t.Fatalf("warnings=%v", warnings)
	}
	forced, notes, err := ImportPostmanEnvironment(lib, raw, "prod")
	if err != nil {
		t.Fatal(err)
	}
	if forced.Values["clientSecret"]["prod"] != "abc" || forced.Values["clientSecret"]["local"] != "" {
		t.Fatalf("override=%v", forced.Values)
	}
	if !strings.Contains(strings.Join(notes, "\n"), `into column "prod"`) {
		t.Fatalf("notes=%v", notes)
	}
	if _, _, err := ImportPostmanEnvironment(lib, raw, "custom"); err == nil {
		t.Fatal("reserved column accepted")
	}
}

func TestOmitHTTPResultBodies(t *testing.T) {
	list := []HTTPCollection{{Requests: []HTTPRequest{{LastResult: &HTTPResult{Status: 200, Body: "huge", Headers: map[string]string{"Content-Type": "text/plain"}}}}}}
	got := OmitHTTPResultBodies(list)
	if got[0].Requests[0].LastResult.Body != "" || got[0].Requests[0].LastResult.Status != 200 || got[0].Requests[0].LastResult.Headers["Content-Type"] != "text/plain" {
		t.Fatalf("stripped=%+v", got[0].Requests[0].LastResult)
	}
	if list[0].Requests[0].LastResult.Body != "huge" {
		t.Fatal("omit mutated the source body")
	}
}

func TestParseHTTPCollectionDocumentRejectsUnknown(t *testing.T) {
	_, err := ParseHTTPCollectionDocument([]byte(`{"foo":1}`))
	if err == nil || !errors.Is(err, ErrHTTPCollectionImport) {
		t.Fatalf("err=%v", err)
	}
}

func TestExportPostmanCollectionShape(t *testing.T) {
	raw, err := json.Marshal(ExportPostmanCollection(sampleCollection()))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Info struct {
			Name   string `json:"name"`
			Schema string `json:"schema"`
		} `json:"info"`
		Item []struct {
			Name    string `json:"name"`
			Request struct {
				Method string                        `json:"method"`
				Header []struct{ Key, Value string } `json:"header"`
				URL    struct{ Raw string }          `json:"url"`
				Body   struct {
					Mode    string `json:"mode"`
					Raw     string `json:"raw"`
					Options struct {
						Raw struct{ Language string } `json:"raw"`
					} `json:"options"`
				} `json:"body"`
			} `json:"request"`
			Response []struct {
				Name            string `json:"name"`
				OriginalRequest struct {
					Body struct{ Raw string } `json:"body"`
				} `json:"originalRequest"`
			} `json:"response"`
		} `json:"item"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Info.Name != "Hotel Meta API" || doc.Info.Schema != PostmanCollectionSchemaV21 {
		t.Fatalf("info=%+v", doc.Info)
	}
	if len(doc.Item) != 1 {
		t.Fatalf("items=%d", len(doc.Item))
	}
	item := doc.Item[0]
	if item.Request.Method != "POST" || item.Request.URL.Raw != "{{API_URL}}/v1/hotels" || item.Request.Body.Mode != "raw" || item.Request.Body.Options.Raw.Language != "json" {
		t.Fatalf("request=%+v", item.Request)
	}
	if len(item.Request.Header) != 1 || item.Request.Header[0].Key != "Accept" {
		t.Fatalf("headers=%+v", item.Request.Header)
	}
	if len(item.Response) != 2 || item.Response[1].Name != "Promo" || item.Response[1].OriginalRequest.Body.Raw != `{"city":"ANK"}` {
		t.Fatalf("examples=%+v", item.Response)
	}
	if strings.Contains(string(raw), "tok-live") || strings.Contains(string(raw), "stack_1") {
		t.Fatalf("export leaked local state: %s", raw)
	}
}

// AgentShell → Postman → AgentShell turu kayıpsız olmalı: scriptler, timeout, template id'leri ve
// birebir aynı iki istek korunur.
func TestPostmanExportRoundTripIsLossless(t *testing.T) {
	collection := sampleCollection()
	collection.Requests[0].PreScript = "package hook\n\nfunc Pre(req *Request) error { return nil }"
	collection.Requests[0].Body = `{"city":"ANK"}` // gövde her zaman aktif template'tir (Promo)
	collection.Requests = append(collection.Requests,
		HTTPRequest{Name: "Health", Method: "GET", URL: "{{API_URL}}/health", TimeoutMS: 2000},
		HTTPRequest{Name: "Health", Method: "GET", URL: "{{API_URL}}/health", TimeoutMS: 2000},
	)
	raw, err := json.Marshal(ExportPostmanCollection(collection))
	if err != nil {
		t.Fatal(err)
	}
	got, err := ImportHTTPCollectionDocument(raw)
	if err != nil {
		t.Fatal(err)
	}
	want := ExportHTTPCollection(collection)
	want.Kind = ""
	gotJSON, _ := json.Marshal(got.Document)
	wantJSON, _ := json.Marshal(want)
	if string(gotJSON) != string(wantJSON) {
		t.Fatalf("round trip changed the collection\n got=%s\nwant=%s", gotJSON, wantJSON)
	}
	if len(got.Warnings) != 0 {
		t.Fatalf("warnings=%v", got.Warnings)
	}
}

func TestExportPostmanCollectionFileName(t *testing.T) {
	if got := ExportPostmanCollectionFileName("Trivago / Meta"); got != "Trivago - Meta.postman_collection.json" {
		t.Fatalf("got=%q", got)
	}
}

func TestPostmanEnvironmentExportShapeAndRedaction(t *testing.T) {
	lib := EnvironmentLibrary{
		Names:      []string{"local", "prod"},
		Keys:       []string{"API_URL", "API_KEY"},
		SecretKeys: []string{"API_KEY"},
		Values: map[string]map[string]string{
			"API_URL": {"local": "http://127.0.0.1:8091", "prod": "https://prod.example"},
			"API_KEY": {"local": "local-key", "prod": "prod-key"},
		},
	}
	doc, err := ExportPostmanEnvironment(lib, "prod", false)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Name != "prod" || doc.Scope != "environment" || len(doc.Values) != 2 {
		t.Fatalf("doc=%+v", doc)
	}
	if doc.Values[0].Key != "API_URL" || doc.Values[0].Value != "https://prod.example" || doc.Values[0].Type != "default" || !doc.Values[0].Enabled {
		t.Fatalf("url=%+v", doc.Values[0])
	}
	if doc.Values[1].Type != "secret" || doc.Values[1].Value != "" {
		t.Fatalf("secret must be typed and redacted: %+v", doc.Values[1])
	}
	revealed, _ := ExportPostmanEnvironment(lib, "prod", true)
	if revealed.Values[1].Value != "prod-key" {
		t.Fatalf("revealed=%+v", revealed.Values[1])
	}
	if _, err := ExportPostmanEnvironment(lib, "stage", false); err == nil {
		t.Fatal("unknown column must fail")
	}
}

// AgentShell'in yazdığı environment geri gelince secret listesi aynı kalmalı: adında TOKEN geçen ama
// secret olmayan bir değişken secret'a dönüşmez.
func TestPostmanEnvironmentRoundTripKeepsSecretFlags(t *testing.T) {
	lib := EnvironmentLibrary{
		Names:      []string{"local"},
		Keys:       []string{"APP_ACCESS_TOKEN", "WEBHOOK_SECRET"},
		SecretKeys: []string{"WEBHOOK_SECRET"},
		Values: map[string]map[string]string{
			"APP_ACCESS_TOKEN": {"local": "public-test-token"},
			"WEBHOOK_SECRET":   {"local": "s3cret"},
		},
	}
	doc, err := ExportPostmanEnvironment(lib, "local", true)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(doc)
	got, _, err := ImportPostmanEnvironment(EnvironmentLibrary{Names: []string{"local"}}, raw, "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got.SecretKeys, ",") != "WEBHOOK_SECRET" {
		t.Fatalf("secret_keys=%v", got.SecretKeys)
	}
	if got.Values["WEBHOOK_SECRET"]["local"] != "s3cret" || got.Values["APP_ACCESS_TOKEN"]["local"] != "public-test-token" {
		t.Fatalf("values=%v", got.Values)
	}
}
