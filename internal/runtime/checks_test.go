package runtime

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/events"
	"github.com/agentshell/agentshell/internal/store"
)

type linkedCheckFixture struct {
	m       *Manager
	st      *store.Store
	stack   domain.Stack
	request domain.HTTPRequest
	check   domain.CheckDefinition
}

// newLinkedCheckFixture bağlı check testleri için stack'e bağlı koleksiyon, kayıtlı istek ve check kurar.
func newLinkedCheckFixture(t *testing.T, upstreamURL string, secretKeys []string) *linkedCheckFixture {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "linked.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	m := NewManager(st, events.New(), Config{DataDir: dir, StopGrace: 50 * time.Millisecond, PollInterval: 50 * time.Millisecond})
	t.Cleanup(m.Close)
	ctx := context.Background()
	now := time.Now().UTC()
	if err = st.SaveEnvironmentLibrary(ctx, domain.EnvironmentLibrary{
		Names:      []string{"local"},
		Keys:       []string{"API_URL", "API_TOKEN"},
		SecretKeys: secretKeys,
		Values:     map[string]map[string]string{"API_URL": {"local": upstreamURL}, "API_TOKEN": {"local": "tok-secret-123"}},
	}); err != nil {
		t.Fatal(err)
	}
	command := domain.CommandDefinition{ID: "cmd", Name: "API", Command: "true", Cwd: dir, Kind: "task", ConcurrencyPolicy: "allow", CreatedAt: now, UpdatedAt: now}
	if err = st.SaveCommand(ctx, &command); err != nil {
		t.Fatal(err)
	}
	stack := domain.Stack{ID: "stack", Name: "API", Environment: "local", StartStrategy: "parallel", FailurePolicy: "continue", Members: []domain.StackMember{{CommandID: command.ID}}, CreatedAt: now, UpdatedAt: now}
	if err = st.SaveStack(ctx, &stack); err != nil {
		t.Fatal(err)
	}
	collection := domain.HTTPCollection{ID: "col", Name: "API", StackID: stack.ID, CreatedAt: now, UpdatedAt: now}
	if err = st.SaveHTTPCollection(ctx, &collection); err != nil {
		t.Fatal(err)
	}
	// Pre betiği bilerek derlenemez: bağlı check hook çalıştırsaydı istek hata verirdi.
	request := domain.HTTPRequest{
		ID: "req", CollectionID: collection.ID, Name: "Search", Method: "POST", URL: "{{API_URL}}/search?t={{API_TOKEN}}",
		Headers: map[string]string{"X-Mode": "check"}, Body: `{"q":"istanbul"}`, PreScript: "this is not go", TimeoutMS: 5000, CreatedAt: now, UpdatedAt: now,
	}
	if err = st.SaveHTTPRequest(ctx, &request); err != nil {
		t.Fatal(err)
	}
	check := domain.CheckDefinition{
		ID: "check", OwnerType: "stack", OwnerID: stack.ID, Name: "Search works", Kind: "http", HTTPRequestID: request.ID,
		ExpectedStatus: []int{200}, TimeoutMS: 5000, Trigger: "manual", CreatedAt: now, UpdatedAt: now,
	}
	if err = st.SaveCheck(ctx, &check); err != nil {
		t.Fatal(err)
	}
	return &linkedCheckFixture{m: m, st: st, stack: stack, request: request, check: check}
}

func (f *linkedCheckFixture) run(t *testing.T) (domain.Run, string) {
	t.Helper()
	run, err := f.m.RunCheck(context.Background(), f.check, nil)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		current, loadErr := f.st.Run(context.Background(), run.ID)
		if loadErr != nil {
			t.Fatal(loadErr)
		}
		if !current.Active() {
			logs, _ := os.ReadFile(current.CombinedPath)
			return *current, string(logs)
		}
		if time.Now().After(deadline) {
			t.Fatalf("check Run did not finish: %+v", current)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func searchUpstream(t *testing.T, body string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		payload, _ := io.ReadAll(r.Body)
		if r.Method != http.MethodPost || r.URL.Path != "/search" || r.Header.Get("X-Mode") != "check" || string(payload) != `{"q":"istanbul"}` {
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestLinkedHTTPCheckRunsSavedRequestAndAssertions(t *testing.T) {
	upstream := searchUpstream(t, `{"hotels":[{"final_rate":1250.5}],"state":"ok"}`)
	f := newLinkedCheckFixture(t, upstream.URL, nil)
	f.check.Assertions = []domain.CheckAssertion{
		{Path: "hotels[0].final_rate", Op: "not_empty"},
		{Path: "state", Op: "equals", Value: "ok"},
	}
	run, logs := f.run(t)
	if run.Status != domain.RunCompleted || run.ExitCode == nil || *run.ExitCode != 0 {
		t.Fatalf("run=%+v logs=%s", run, logs)
	}
	for _, want := range []string{"> POST " + upstream.URL + "/search?t=tok-secret-123", "✓ hotels[0].final_rate not_empty", "✓ state equals ok"} {
		if !strings.Contains(logs, want) {
			t.Fatalf("logs missing %q:\n%s", want, logs)
		}
	}
	stored, err := f.st.HTTPRequest(context.Background(), f.request.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.LastResult != nil {
		t.Fatalf("a check run must not overwrite the request's last_result: %+v", stored.LastResult)
	}
}

func TestLinkedHTTPCheckFailsOnAssertionWithReason(t *testing.T) {
	upstream := searchUpstream(t, `{"hotels":[{"final_rate":null}]}`)
	f := newLinkedCheckFixture(t, upstream.URL, nil)
	f.check.Assertions = []domain.CheckAssertion{{Path: "hotels[0].final_rate", Op: "not_empty"}}
	run, logs := f.run(t)
	if run.Status != domain.RunFailed || !strings.Contains(run.StopReason, "assertion failed: hotels[0].final_rate not_empty: got null") {
		t.Fatalf("run=%+v", run)
	}
	if !strings.Contains(logs, "✗ hotels[0].final_rate not_empty: got null") {
		t.Fatalf("logs=%s", logs)
	}
}

func TestLinkedHTTPCheckSkipsAssertionsWhenStatusFails(t *testing.T) {
	upstream := searchUpstream(t, `{}`)
	f := newLinkedCheckFixture(t, upstream.URL, nil)
	f.check.ExpectedStatus = []int{201}
	f.check.Assertions = []domain.CheckAssertion{{Path: "a", Op: "exists"}}
	run, logs := f.run(t)
	if run.Status != domain.RunFailed || !strings.Contains(run.StopReason, "expected status 201; received 200") || strings.Contains(logs, "assertions:") {
		t.Fatalf("run=%+v logs=%s", run, logs)
	}
}

func TestLinkedHTTPCheckDeletedRequestFailsWithClearMessage(t *testing.T) {
	f := newLinkedCheckFixture(t, "http://127.0.0.1:1", nil)
	if err := f.st.DeleteHTTPRequest(context.Background(), f.request.ID); err != nil {
		t.Fatal(err)
	}
	run, logs := f.run(t)
	if run.Status != domain.RunFailed || run.StopReason != "linked HTTP request no longer exists" || !strings.Contains(logs, "linked HTTP request no longer exists") {
		t.Fatalf("run=%+v logs=%s", run, logs)
	}
}

func TestLinkedHTTPCheckUnresolvedPlaceholderFailsRun(t *testing.T) {
	f := newLinkedCheckFixture(t, "http://127.0.0.1:1", nil)
	f.request.URL = "{{MISSING_URL}}/search"
	if err := f.st.SaveHTTPRequest(context.Background(), &f.request); err != nil {
		t.Fatal(err)
	}
	run, _ := f.run(t)
	if run.Status != domain.RunFailed || !strings.Contains(run.StopReason, "MISSING_URL") {
		t.Fatalf("run=%+v", run)
	}
}

func TestLinkedHTTPCheckRedactsSecretValuesInRunRecords(t *testing.T) {
	upstream := searchUpstream(t, `{"echo":"tok-secret-123"}`)
	f := newLinkedCheckFixture(t, upstream.URL, []string{"API_TOKEN"})
	run, logs := f.run(t)
	if run.Status != domain.RunCompleted {
		t.Fatalf("run=%+v logs=%s", run, logs)
	}
	if strings.Contains(logs, "tok-secret-123") || strings.Contains(run.Command, "tok-secret-123") {
		t.Fatalf("secret leaked: command=%q logs=%s", run.Command, logs)
	}
}

func TestHTTPCheckAssertionsWorkWithoutLink(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"status":"up"}`)
	}))
	defer upstream.Close()
	f := newLinkedCheckFixture(t, upstream.URL, nil)
	f.check.HTTPRequestID = ""
	f.check.HTTPMethod, f.check.HTTPURL, f.check.HTTPScope = "GET", upstream.URL+"/health", "local"
	f.check.Assertions = []domain.CheckAssertion{{Path: "status", Op: "equals", Value: "up"}, {Path: "missing", Op: "exists"}}
	run, logs := f.run(t)
	if run.Status != domain.RunFailed || !strings.Contains(run.StopReason, "missing exists: path not found") || !strings.Contains(logs, "✓ status equals up") {
		t.Fatalf("run=%+v logs=%s", run, logs)
	}
}

func TestHTTPCheckAssertionsReadBodiesLargerThan256KiB(t *testing.T) {
	// 300 KiB'lık dolgudan sonra gelen alan, eski 256 KiB sınırında kesilirdi.
	large := `{"pad":"` + strings.Repeat("a", 300<<10) + `","state":"ok"}`
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, large)
	}))
	defer upstream.Close()
	f := newLinkedCheckFixture(t, upstream.URL, nil)
	f.check.HTTPRequestID = ""
	f.check.HTTPMethod, f.check.HTTPURL, f.check.HTTPScope = "GET", upstream.URL+"/big", "local"
	f.check.Assertions = []domain.CheckAssertion{{Path: "state", Op: "equals", Value: "ok"}}
	run, logs := f.run(t)
	if run.Status != domain.RunCompleted || !strings.Contains(logs, "✓ state equals ok") {
		t.Fatalf("assertions must see the whole body: status=%s reason=%q", run.Status, run.StopReason)
	}
	if !strings.Contains(logs, "[response body truncated]") || len(logs) > maxHTTPCheckBody+4096 {
		t.Fatalf("the log must stay capped at 256 KiB, got %d bytes", len(logs))
	}

	// Beklentisiz check eski sınırı korur: sondaki metin okunmaz.
	f.check.Assertions = nil
	f.check.BodyContains = `"state":"ok"`
	run, _ = f.run(t)
	if run.Status != domain.RunFailed || !strings.Contains(run.StopReason, "did not contain") {
		t.Fatalf("a check without assertions keeps the 256 KiB limit: status=%s reason=%q", run.Status, run.StopReason)
	}
}

func TestScopeForHost(t *testing.T) {
	for host, want := range map[string]string{"localhost": "local", "LOCALHOST.": "local", "127.0.0.1": "local", "::1": "local", "10.0.0.5": "remote", "api.example.com": "remote"} {
		if got := scopeForHost(host); got != want {
			t.Errorf("scopeForHost(%q) = %q, want %q", host, got, want)
		}
	}
}

func TestValidateHTTPCheckURLScopes(t *testing.T) {
	tests := []struct {
		name  string
		url   string
		scope string
		ok    bool
	}{
		{name: "local loopback", url: "http://127.0.0.1:8080/health", scope: "local", ok: true},
		{name: "local hostname", url: "http://localhost:8080/health", scope: "local", ok: true},
		{name: "remote public", url: "https://9984-b2b-ots.gcp.enuygun.dev/health", scope: "remote", ok: true},
		{name: "remote private vpn", url: "http://10.42.0.8:8080/ready", scope: "remote", ok: true},
		{name: "implicit remote blocked", url: "https://example.com/health", scope: "local", ok: false},
		{name: "mislabelled local blocked", url: "http://127.0.0.1:8080/health", scope: "remote", ok: false},
		{name: "metadata blocked", url: "http://169.254.169.254/latest/meta-data", scope: "remote", ok: false},
		{name: "credentials blocked", url: "https://user:secret@example.com/health", scope: "remote", ok: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := validateHTTPCheckURL(test.url, test.scope)
			if (err == nil) != test.ok {
				t.Fatalf("validate error=%v, want ok=%v", err, test.ok)
			}
		})
	}
}

func TestRemoteHTTPDialerRejectsDNSResolvingToLoopback(t *testing.T) {
	_, err := scopedHTTPDialer("remote")(context.Background(), "tcp", "localhost:4242")
	if err == nil || !strings.Contains(err.Error(), "forbidden local address") {
		t.Fatalf("dial error=%v", err)
	}
}
