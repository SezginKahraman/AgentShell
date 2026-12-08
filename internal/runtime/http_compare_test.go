package runtime

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/events"
	"github.com/agentshell/agentshell/internal/store"
)

type compareFixture struct {
	m       *Manager
	st      *store.Store
	request domain.HTTPRequest
}

// newCompareFixture iki ortam profilli (local, prod) bir kütüphane ve stack'e bağlı bir koleksiyon kurar.
func newCompareFixture(t *testing.T, localURL, prodURL string) *compareFixture {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "compare.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	m := NewManager(st, events.New(), Config{DataDir: dir, StopGrace: 50 * time.Millisecond, PollInterval: 50 * time.Millisecond})
	t.Cleanup(m.Close)
	ctx := context.Background()
	now := time.Now().UTC()
	if err = st.SaveEnvironmentLibrary(ctx, domain.EnvironmentLibrary{
		Names:      []string{"local", "prod", "stage"},
		Keys:       []string{"API_URL", "API_TOKEN"},
		SecretKeys: []string{"API_TOKEN"},
		Values: map[string]map[string]string{
			"API_URL":   {"local": localURL, "prod": prodURL, "stage": localURL},
			"API_TOKEN": {"local": "tok-local-123", "prod": "tok-prod-456"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	command := domain.CommandDefinition{ID: "cmd", Name: "API", Command: "true", Cwd: dir, Kind: "task", ConcurrencyPolicy: "allow", CreatedAt: now, UpdatedAt: now}
	if err = st.SaveCommand(ctx, &command); err != nil {
		t.Fatal(err)
	}
	// Stack ortamı bilerek stage: karşılaştırma bu seçimi atlayıp adlı profilleri kullanmalı.
	stack := domain.Stack{ID: "stack", Name: "API", Environment: "stage", StartStrategy: "parallel", FailurePolicy: "continue", Members: []domain.StackMember{{CommandID: command.ID}}, CreatedAt: now, UpdatedAt: now}
	if err = st.SaveStack(ctx, &stack); err != nil {
		t.Fatal(err)
	}
	collection := domain.HTTPCollection{ID: "col", Name: "API", StackID: stack.ID, CreatedAt: now, UpdatedAt: now}
	if err = st.SaveHTTPCollection(ctx, &collection); err != nil {
		t.Fatal(err)
	}
	request := domain.HTTPRequest{ID: "req", CollectionID: collection.ID, Name: "Search", Method: "GET", URL: "{{API_URL}}/search?t={{API_TOKEN}}", TimeoutMS: 5000, CreatedAt: now, UpdatedAt: now}
	if err = st.SaveHTTPRequest(ctx, &request); err != nil {
		t.Fatal(err)
	}
	return &compareFixture{m: m, st: st, request: request}
}

func jsonServer(t *testing.T, body string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestCompareHTTPRequestDiffsTwoProfilesWithoutTouchingLastResult(t *testing.T) {
	local := jsonServer(t, `{"state":"ok","rate":100,"only_local":true}`)
	prod := jsonServer(t, `{"state":"ok","rate":120,"only_prod":1}`)
	f := newCompareFixture(t, local.URL, prod.URL)
	result, err := f.m.CompareHTTPRequest(context.Background(), f.request, []string{"local", "prod"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.Left.Environment != "local" || result.Right.Environment != "prod" || result.Left.Status != 200 || result.Right.Status != 200 {
		t.Fatalf("sides=%+v / %+v", result.Left, result.Right)
	}
	if !strings.HasPrefix(result.Left.URL, local.URL) || !strings.HasPrefix(result.Right.URL, prod.URL) || result.Left.Host == "" || result.Left.Host == result.Right.Host {
		t.Fatalf("each side must resolve from its own profile: %q %q", result.Left.URL, result.Right.URL)
	}
	if result.Diff == nil {
		t.Fatalf("diff note=%q", result.DiffNote)
	}
	want := []domain.HTTPDiffEntry{
		{Path: "only_local", Kind: "removed", Left: "true"},
		{Path: "only_prod", Kind: "added", Right: "1"},
		{Path: "rate", Kind: "changed", Left: "100", Right: "120"},
	}
	if len(result.Diff.Entries) != len(want) {
		t.Fatalf("entries=%+v", result.Diff.Entries)
	}
	for i := range want {
		if result.Diff.Entries[i] != want[i] {
			t.Fatalf("entry %d = %+v, want %+v", i, result.Diff.Entries[i], want[i])
		}
	}
	stored, err := f.st.HTTPRequest(context.Background(), f.request.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.LastResult != nil {
		t.Fatalf("compare must never write last_result: %+v", stored.LastResult)
	}
}

func TestCompareHTTPRequestSendsBothSidesConcurrently(t *testing.T) {
	var mu sync.Mutex
	arrived := 0
	both := make(chan struct{})
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		arrived++
		if arrived == 2 {
			close(both)
		}
		mu.Unlock()
		select {
		case <-both:
			_, _ = io.WriteString(w, `{"concurrent":true}`)
		case <-time.After(3 * time.Second):
			http.Error(w, "the other side never arrived", http.StatusGatewayTimeout)
		}
	})
	local, prod := httptest.NewServer(handler), httptest.NewServer(handler)
	defer local.Close()
	defer prod.Close()
	f := newCompareFixture(t, local.URL, prod.URL)
	result, err := f.m.CompareHTTPRequest(context.Background(), f.request, []string{"local", "prod"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.Left.Status != 200 || result.Right.Status != 200 {
		t.Fatalf("sides must run at the same time: %d / %d", result.Left.Status, result.Right.Status)
	}
}

func TestCompareHTTPRequestValidatesEnvironmentsAndMethod(t *testing.T) {
	up := jsonServer(t, `{}`)
	f := newCompareFixture(t, up.URL, up.URL)
	ctx := context.Background()
	for name, envs := range map[string][]string{"one": {"local"}, "same": {"local", "local"}, "unknown": {"local", "qa"}, "three": {"local", "prod", "stage"}} {
		if _, err := f.m.CompareHTTPRequest(ctx, f.request, envs, false); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	post := f.request
	post.Method = "POST"
	if _, err := f.m.CompareHTTPRequest(ctx, post, []string{"local", "prod"}, false); err == nil || !strings.Contains(err.Error(), "confirm_unsafe") {
		t.Fatalf("POST without confirmation must be rejected, got %v", err)
	}
	if result, err := f.m.CompareHTTPRequest(ctx, post, []string{"local", "prod"}, true); err != nil || result.Method != "POST" {
		t.Fatalf("confirmed POST: result=%+v err=%v", result, err)
	}
	for _, method := range []string{"GET", "HEAD", "OPTIONS"} {
		safe := f.request
		safe.Method = method
		if _, err := f.m.CompareHTTPRequest(ctx, safe, []string{"local", "prod"}, false); err != nil {
			t.Errorf("%s must not need confirmation: %v", method, err)
		}
	}
}

func TestCompareHTTPRequestRedactsSecretsAndReportsSideErrors(t *testing.T) {
	echo := func() *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, `{"token":"`+r.URL.Query().Get("t")+`"}`)
		}))
	}
	local, prod := echo(), echo()
	defer local.Close()
	defer prod.Close()
	f := newCompareFixture(t, local.URL, prod.URL)
	result, err := f.m.CompareHTTPRequest(context.Background(), f.request, []string{"local", "prod"}, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{result.Left.URL, result.Left.Body, result.Right.URL, result.Right.Body} {
		if strings.Contains(text, "tok-local-123") || strings.Contains(text, "tok-prod-456") {
			t.Fatalf("secret leaked: %q", text)
		}
	}
	if result.Diff == nil || len(result.Diff.Entries) != 0 {
		t.Fatalf("redacted echoes are equal, diff=%+v note=%q", result.Diff, result.DiffNote)
	}

	// stage profilinde API_TOKEN yok: o taraf hata verir, gövde farkı üretilmez.
	result, err = f.m.CompareHTTPRequest(context.Background(), f.request, []string{"local", "stage"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.Left.Error != "" || !strings.Contains(result.Right.Error, "API_TOKEN") || result.Diff != nil || result.DiffNote != "right request failed" {
		t.Fatalf("result=%+v", result)
	}
}

func TestCompareHTTPRequestRunsPreScriptButNeitherPersistsEnvNorRunsPost(t *testing.T) {
	var mu sync.Mutex
	seen := map[string]string{}
	handler := func(label string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			seen[label] = r.Header.Get("X-Pre")
			mu.Unlock()
			_, _ = io.WriteString(w, `{"from":"`+label+`"}`)
		}
	}
	local, prod := httptest.NewServer(handler("local")), httptest.NewServer(handler("prod"))
	defer local.Close()
	defer prod.Close()
	f := newCompareFixture(t, local.URL, prod.URL)
	f.request.PreScript = "package hook\nfunc Pre(req *Request) error { req.Headers[\"X-Pre\"] = \"1\"; req.Env[\"WRITTEN_BY_PRE\"] = \"x\"; return nil }\nfunc Post(req *Request, res *Response) error { res.Body = \"mutated\"; return nil }\n"
	f.request.PostScript = f.request.PreScript
	result, err := f.m.CompareHTTPRequest(context.Background(), f.request, []string{"local", "prod"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if seen["local"] != "1" || seen["prod"] != "1" {
		t.Fatalf("pre_script must run on both sides: %v (errors %q / %q)", seen, result.Left.Error, result.Right.Error)
	}
	if strings.Contains(result.Left.Body, "mutated") || strings.Contains(result.Right.Body, "mutated") {
		t.Fatalf("post_script must not run: %q", result.Left.Body)
	}
	lib, err := f.st.EnvironmentLibrary(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, written := lib.Values["WRITTEN_BY_PRE"]; written {
		t.Fatal("pre_script req.Env writes must not be persisted")
	}
}

func TestResolveHTTPRequestEnvInOverridesStackEnvironment(t *testing.T) {
	up := jsonServer(t, `{}`)
	f := newCompareFixture(t, up.URL, "https://prod.example.com")
	_, name, vars, err := f.m.resolveHTTPRequestEnvIn(context.Background(), f.request, "prod")
	if err != nil || name != "prod" || vars["API_URL"] != "https://prod.example.com" {
		t.Fatalf("override: name=%q vars=%v err=%v", name, vars, err)
	}
	_, name, vars, err = f.m.resolveHTTPRequestEnv(context.Background(), f.request)
	if err != nil || name != "stage" || vars["API_URL"] != up.URL {
		t.Fatalf("default resolution must follow the stack: name=%q vars=%v err=%v", name, vars, err)
	}
	if _, _, _, err = f.m.resolveHTTPRequestEnvIn(context.Background(), f.request, "qa"); err == nil {
		t.Fatal("unknown profile must fail")
	}
}
