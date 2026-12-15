package connectors

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/agentshell/agentshell/internal/connectors/connectortest"
	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/store"
)

type memRepo struct {
	mu   sync.Mutex
	recs map[string]domain.Connector
}

func newRepo() *memRepo { return &memRepo{recs: map[string]domain.Connector{}} }

func (r *memRepo) Connector(_ context.Context, id string) (domain.Connector, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, ok := r.recs[id]
	if !ok {
		return rec, store.ErrNotFound
	}
	return rec, nil
}
func (r *memRepo) Connectors(context.Context) ([]domain.Connector, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []domain.Connector
	for _, rec := range r.recs {
		out = append(out, rec)
	}
	return out, nil
}
func (r *memRepo) SaveConnector(_ context.Context, v *domain.Connector) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.recs[v.ID] = *v
	return nil
}
func (r *memRepo) DeleteConnector(_ context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.recs, id)
	return nil
}

// execLauncher stdio sürecini gerçekten (test ikilisini yeniden çalıştırarak) başlatır ve çalışan süreçleri sayar.
type countingCloser struct {
	io.ReadCloser
	count *atomic.Int32
}

func (c countingCloser) Close() error {
	c.count.Add(1)
	return c.ReadCloser.Close()
}

type countingWriter struct {
	io.WriteCloser
	count *atomic.Int32
}

func (c countingWriter) Close() error {
	c.count.Add(1)
	return c.WriteCloser.Close()
}

type execLauncher struct {
	closes  atomic.Int32
	running atomic.Int32
	started atomic.Int32
	specs   []StdioSpec
	mu      sync.Mutex
}

func (l *execLauncher) StartStdio(_ context.Context, spec StdioSpec) (*StdioProc, error) {
	l.mu.Lock()
	l.specs = append(l.specs, spec)
	l.mu.Unlock()
	binary := spec.Command
	if binary == "fake" {
		binary = os.Args[0]
	}
	cmd := exec.Command(binary)
	cmd.Env = []string{}
	for k, v := range spec.Env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	for k, v := range spec.SecretEnv {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	l.running.Add(1)
	l.started.Add(1)
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		l.running.Add(-1)
		close(exited)
	}()
	return &StdioProc{
		RunID: fmt.Sprintf("run_%d", l.started.Load()), Stdin: countingWriter{stdin, &l.closes}, Stdout: countingCloser{io.NopCloser(stdout), &l.closes},
		Stop: func(ctx context.Context) {
			_ = cmd.Process.Kill()
			select {
			case <-exited:
			case <-ctx.Done():
			}
		},
	}, nil
}

type statusLog struct {
	mu    sync.Mutex
	items []string
}

func (s *statusLog) add(instanceID, status, reason string) {
	s.mu.Lock()
	s.items = append(s.items, instanceID+"|"+status+"|"+reason)
	s.mu.Unlock()
}
func (s *statusLog) all() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.items...)
}

type harness struct {
	m        *Manager
	repo     *memRepo
	launcher *execLauncher
	statuses *statusLog
	values   map[string]string
	secrets  []string
}

func newHarness(t *testing.T, mutate ...func(*Config)) *harness {
	t.Helper()
	h := &harness{repo: newRepo(), launcher: &execLauncher{}, statuses: &statusLog{}, values: map[string]string{}}
	cfg := Config{
		Repo: h.repo, Launcher: h.launcher, OnStatus: h.statuses.add,
		Values: func(context.Context, string) (map[string]string, []string, error) {
			return h.values, h.secrets, nil
		},
		Backoff: []time.Duration{5 * time.Millisecond, 10 * time.Millisecond, 20 * time.Millisecond}, CrashLimit: 5, CrashWindow: time.Minute,
		StableAfter: time.Hour, CallTimeout: 5 * time.Second, ConnectTimeout: 10 * time.Second, StopTimeout: 2 * time.Second,
	}
	for _, fn := range mutate {
		fn(&cfg)
	}
	h.m = NewManager(cfg)
	t.Cleanup(h.m.Close)
	return h
}

func sha(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// stdioRec bir stdio bağlayıcı kaydı kurar (Create alias atar).
func (h *harness) create(t *testing.T, rec domain.Connector, short string) domain.Connector {
	t.Helper()
	if rec.ID == "" {
		rec.ID = fmt.Sprintf("cn_%s", short)
	}
	if rec.InstanceID == "" {
		rec.InstanceID = "pk_" + short
	}
	if rec.Transport == "" {
		rec.Transport = "stdio"
		rec.Command = "fake"
		if rec.Env == nil {
			rec.Env = map[string]string{}
		}
		rec.Env[connectortest.EnvMode] = "stdio"
	}
	created, err := h.m.Create(context.Background(), rec, short+"0000")
	if err != nil {
		t.Fatal(err)
	}
	return created
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("zamanında gerçekleşmedi: %s", what)
}

func statusOf(m *Manager, alias string) string {
	for _, info := range m.List() {
		if info.Alias == alias {
			return info.Status
		}
	}
	return ""
}

func textOf(t *testing.T, result *mcp.CallToolResult) string {
	t.Helper()
	if len(result.Content) == 0 {
		t.Fatal("içerik boş")
	}
	return result.Content[0].(*mcp.TextContent).Text
}

func TestNamesAliasCollisionAndShortening(t *testing.T) {
	taken := map[string]bool{"jira": true}
	if got := AssignAlias("jira", "ab12cd", func(a string) bool { return taken[a] }); got != "jira_ab12" {
		t.Fatalf("çakışan takma ad: %q", got)
	}
	if got := AssignAlias("pg", "ab12cd", func(a string) bool { return taken[a] }); got != "pg" {
		t.Fatalf("serbest takma ad: %q", got)
	}
	long := strings.Repeat("x", 90)
	name := ExposedName("jira", long, nil)
	if len(name) != MaxNameLen || !ValidName(name) || !strings.HasPrefix(name, "jira__x") {
		t.Fatalf("kısaltılan ad: %q (%d)", name, len(name))
	}
	if again := ExposedName("jira", long, nil); again != name {
		t.Error("kısaltma kararlı olmalı")
	}
	if other := ExposedName("jira", long+"y", nil); other == name {
		t.Error("farklı araçların kısaltması ayrışmalı")
	}
	if got := ExposedName("jira", "weird.name:x", nil); got != "jira__weird_name_x" {
		t.Errorf("geçersiz karakter: %q", got)
	}
	if got := ExposedName("jira", "get_issue", func(n string) bool { return n == "jira__get_issue" }); got == "jira__get_issue" || !ValidName(got) {
		t.Errorf("çakışan ad ayrışmalı: %q", got)
	}
	if got, err := ResolveStored("a$$b ${TOKEN} c", map[string]string{"TOKEN": "x"}); err != nil || got != "a$b x c" {
		t.Errorf("saklanan şablon: %q %v", got, err)
	}
	if _, err := ResolveStored("${YOK}", nil); err == nil {
		t.Error("değeri olmayan başvuru hata olmalı")
	}
}

func TestStdioConnectsListsToolsAndCalls(t *testing.T) {
	h := newHarness(t)
	rec := h.create(t, domain.Connector{CapabilityID: "fake", Allow: []string{"echo", "add", "slow", "a_very*", "weird*", "grow", "peek", "crash", "fail"}, Writes: []string{"add"}}, "aaaa11")
	outcome := h.m.Connect(context.Background(), rec.ID)
	if outcome.Status != domain.PackageReady {
		t.Fatalf("%+v", outcome)
	}
	tools := h.m.Tools("", "fake", "")
	names := map[string]ToolInfo{}
	for _, tool := range tools {
		names[tool.Name] = tool
	}
	if _, ok := names["fake__other_family"]; ok {
		t.Error("allow süzgeci dışındaki araç listelenmemeli")
	}
	if !names["fake__add"].Writes || names["fake__echo"].Writes {
		t.Errorf("writes bayrağı: %+v", names)
	}
	if len(h.m.Tools("topla", "", "")) != 1 || len(h.m.Tools("ADD TOPLAR", "", "")) != 1 || len(h.m.Tools("zzz", "", "")) != 0 {
		t.Error("sorgu ad ve açıklamada, bütün sözcüklerle, büyük/küçük harfe duyarsız eşleşmeli")
	}
	result, err := h.m.Call(context.Background(), "fake__echo", map[string]any{"text": "merhaba"})
	if err != nil || textOf(t, result) != "merhaba" {
		t.Fatalf("%v %+v", err, result)
	}
	result, err = h.m.Call(context.Background(), "fake__add", map[string]any{"a": 2, "b": 3})
	if err != nil || textOf(t, result) != "5" {
		t.Fatalf("%v %+v", err, result)
	}
	// Araç hatası isError olarak olduğu gibi geçer; bilinmeyen araç ErrUnknownTool.
	result, err = h.m.Call(context.Background(), "fake__fail", nil)
	if err != nil || !result.IsError {
		t.Fatalf("araç hatası isError olmalı: %v %+v", err, result)
	}
	if _, err = h.m.Call(context.Background(), "fake__yok", nil); !errors.Is(err, ErrUnknownTool) {
		t.Errorf("%v", err)
	}
	if info := h.m.List(); len(info) != 1 || info[0].Status != "ready" || info[0].ToolCount != len(tools) || info[0].Transport != "stdio" {
		t.Errorf("%+v", info)
	}
}

func TestAllowGlobsFilterAndLongAndOddToolNamesStayCallable(t *testing.T) {
	h := newHarness(t)
	rec := h.create(t, domain.Connector{CapabilityID: "a-very-long-connector-alias-for-names", Allow: []string{"a_very*", "weird*", "echo"}}, "bbbb22")
	if h.m.Connect(context.Background(), rec.ID).Status != domain.PackageReady {
		t.Fatal("bağlanamadı")
	}
	tools := h.m.Tools("", "", "")
	if len(tools) != 3 {
		t.Fatalf("allow: %+v", tools)
	}
	for _, tool := range tools {
		if !ValidName(tool.Name) {
			t.Errorf("geçersiz ad: %q", tool.Name)
		}
		if tool.Tool == "a_very_long_tool_name_that_goes_on_and_on_and_exceeds_every_sensible_limit_by_far" && len(tool.Name) != MaxNameLen {
			t.Errorf("uzun ad 64'e kısaltılmalı: %q", tool.Name)
		}
		// Kısaltılmış ya da düzeltilmiş ad gerçek araca eşlenir ve çağrılabilir.
		args := map[string]any{}
		args["text"] = "x"
		if result, err := h.m.Call(context.Background(), tool.Name, args); err != nil || result.IsError {
			t.Errorf("%s (%s): %v %+v", tool.Name, tool.Tool, err, result)
		}
	}
}

func TestToolsListChangedRefreshesTheCache(t *testing.T) {
	h := newHarness(t)
	rec := h.create(t, domain.Connector{CapabilityID: "fake", Env: map[string]string{"AGENTSHELL_FAKE_EXTRA": "sonradan"}}, "cccc33")
	if h.m.Connect(context.Background(), rec.ID).Status != domain.PackageReady {
		t.Fatal("bağlanamadı")
	}
	if len(h.m.Tools("sonradan", "", "")) != 0 {
		t.Fatal("ek araç henüz yok")
	}
	if _, err := h.m.Call(context.Background(), "fake__grow", nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "araç önbelleği yenilenmeli", func() bool { return len(h.m.Tools("sonradan", "", "")) == 1 })
	if result, err := h.m.Call(context.Background(), "fake__sonradan", nil); err != nil || textOf(t, result) != "sonradan" {
		t.Errorf("%v %+v", err, result)
	}
}

func TestSecretEnvReachesTheProcessButNotTheStoredRecord(t *testing.T) {
	h := newHarness(t)
	h.values = map[string]string{"TOKEN": "cok-gizli-deger-7"}
	h.secrets = []string{"cok-gizli-deger-7"}
	rec := h.create(t, domain.Connector{CapabilityID: "fake", Env: map[string]string{
		"FAKE_TOKEN": "${TOKEN}", "AGENTSHELL_FAKE_EXPECT": "FAKE_TOKEN=" + sha("cok-gizli-deger-7"), "PLAIN": "acik",
	}, Checks: []domain.ConnectorCheck{{Tool: "peek", Expect: "ok"}}}, "dddd44")
	// Kayıtta değer yok, yalnız ${TOKEN} başvurusu.
	stored, _ := h.repo.Connector(context.Background(), rec.ID)
	if strings.Contains(fmt.Sprint(stored), "cok-gizli-deger-7") {
		t.Fatal("gizli değer kayda yazılmış")
	}
	// peek, süreçteki FAKE_TOKEN'ın özetini beklenenle karşılaştırır; denetim geçerse gizli değer sürece ulaşmıştır.
	// (Beklenen özet açık env'de durur: değer değil, özet.)
	if outcome := h.m.Connect(context.Background(), rec.ID); outcome.Status != domain.PackageReady {
		t.Fatalf("%+v", outcome)
	}
	h.launcher.mu.Lock()
	spec := h.launcher.specs[0]
	h.launcher.mu.Unlock()
	if spec.SecretEnv["FAKE_TOKEN"] != "cok-gizli-deger-7" || spec.Env["FAKE_TOKEN"] != "" || spec.Env["PLAIN"] != "acik" {
		t.Errorf("gizli ortam yalnız SecretEnv'de olmalı: %+v", spec)
	}
	for _, arg := range append([]string{spec.Command}, spec.Args...) {
		if strings.Contains(arg, "cok-gizli-deger-7") {
			t.Error("argv gizli değer taşımamalı")
		}
	}
}

func TestChecksGateReadiness(t *testing.T) {
	h := newHarness(t)
	rec := h.create(t, domain.Connector{CapabilityID: "ok", Checks: []domain.ConnectorCheck{{Tool: "add", Args: map[string]any{"a": 1, "b": 2}, Expect: "ok"}, {Tool: "fail", Expect: "error"}}}, "eeee55")
	if outcome := h.m.Connect(context.Background(), rec.ID); outcome.Status != domain.PackageReady {
		t.Fatalf("%+v", outcome)
	}
	bad := h.create(t, domain.Connector{CapabilityID: "bad", Checks: []domain.ConnectorCheck{{Tool: "fail", Expect: "ok"}}}, "ffff66")
	outcome := h.m.Connect(context.Background(), bad.ID)
	if outcome.Status != domain.PackageNotReady || !strings.Contains(outcome.Reason, "denetim başarısız: fail") {
		t.Fatalf("%+v", outcome)
	}
	if statusOf(h.m, "bad") != "not_ready" {
		t.Errorf("durum: %q", statusOf(h.m, "bad"))
	}
	if _, err := h.m.Call(context.Background(), "bad__echo", map[string]any{"text": "x"}); err == nil {
		t.Error("hazır olmayan bağlayıcıya çağrı reddedilmeli")
	} else if nr := new(NotReadyError); !errors.As(err, &nr) || nr.State != "not_ready" {
		t.Errorf("%v", err)
	}
	missing := h.create(t, domain.Connector{CapabilityID: "miss", Checks: []domain.ConnectorCheck{{Tool: "yok_boyle_arac", Expect: "ok"}}}, "gggg77")
	if outcome = h.m.Connect(context.Background(), missing.ID); outcome.Status != domain.PackageNotReady || !strings.Contains(outcome.Reason, "araç bağlayıcıda yok") {
		t.Fatalf("%+v", outcome)
	}
}

func TestConnectFailureIsFailedAndDoesNotRetry(t *testing.T) {
	h := newHarness(t)
	rec := h.create(t, domain.Connector{ID: "cn_x", CapabilityID: "kirik", Transport: "stdio", Command: "/usr/bin/false"}, "hhhh88")
	// Süreç hemen çıkar: MCP oturumu açılamaz.
	outcome := h.m.Connect(context.Background(), rec.ID)
	if outcome.Status != domain.PackageFailed || outcome.Reason == "" {
		t.Fatalf("%+v", outcome)
	}
	time.Sleep(100 * time.Millisecond)
	if h.launcher.started.Load() != 1 {
		t.Errorf("başarısız ilk bağlantı yeniden denenmemeli: %d", h.launcher.started.Load())
	}
	if h.launcher.running.Load() != 0 {
		t.Error("süreç kalmamalı")
	}
}

func crash(t *testing.T, h *harness, alias string) {
	t.Helper()
	if _, err := h.m.Call(context.Background(), alias+"__crash", nil); err == nil {
		t.Fatal("çöküş çağrısı hata dönmeli")
	}
}

func TestCrashRestartsWithBackoffThenDisablesAndEnableRecovers(t *testing.T) {
	var clock atomic.Int64
	h := newHarness(t, func(c *Config) {
		c.Backoff = []time.Duration{30 * time.Millisecond, 60 * time.Millisecond}
		c.Now = func() time.Time { return time.Unix(1_700_000_000+clock.Add(1), 0) }
	})
	rec := h.create(t, domain.Connector{CapabilityID: "fake"}, "iiii99")
	if h.m.Connect(context.Background(), rec.ID).Status != domain.PackageReady {
		t.Fatal("bağlanamadı")
	}
	crash(t, h, "fake")
	// Yeniden başlatma sürerken çağrı beklemez: Türkçe ve hızlı hata.
	waitFor(t, "yeniden başlatma durumu", func() bool { return statusOf(h.m, "fake") == "restarting" })
	began := time.Now()
	_, err := h.m.Call(context.Background(), "fake__echo", map[string]any{"text": "x"})
	var notReady *NotReadyError
	if !errors.As(err, &notReady) || notReady.Alias != "fake" || !strings.Contains(err.Error(), "yeniden başlatılıyor") || time.Since(began) > 20*time.Millisecond {
		t.Fatalf("çağrı hızlı reddedilmeli: %v (%v)", err, time.Since(began))
	}
	waitFor(t, "geri döndü", func() bool { return statusOf(h.m, "fake") == "ready" })
	if h.launcher.started.Load() != 2 {
		t.Fatalf("başlatma sayısı: %d", h.launcher.started.Load())
	}
	// Beş çöküş: dördüncü ve beşinci dahil; limit dolunca devre dışı.
	for i := 0; i < 4; i++ {
		before := h.launcher.started.Load()
		crash(t, h, "fake")
		if i < 3 {
			// Yeni süreç başlayıp hazır olana dek bekle (durum, çöküş fark edilene dek eski "ready" olarak kalabilir).
			waitFor(t, "geri döndü", func() bool { return h.launcher.started.Load() > before && statusOf(h.m, "fake") == "ready" })
		}
	}
	waitFor(t, "devre dışı", func() bool { return statusOf(h.m, "fake") == "disabled" })
	info := h.m.List()[0]
	if !strings.HasPrefix(info.Reason, "art arda çöktü: ") {
		t.Errorf("neden: %q", info.Reason)
	}
	logged := h.statuses.all()
	if len(logged) == 0 || !strings.Contains(logged[len(logged)-1], "|disabled|art arda çöktü: ") {
		t.Errorf("örnek durumu bildirilmeli: %v", logged)
	}
	if _, err = h.m.Call(context.Background(), "fake__echo", map[string]any{"text": "x"}); !errors.As(err, &notReady) || notReady.State != "disabled" {
		t.Errorf("devre dışıyken çağrı reddedilmeli: %v", err)
	}
	waitFor(t, "süreç kalmadı", func() bool { return h.launcher.running.Load() == 0 })
	// Etkinleştirme sayacı sıfırlar ve yeniden bağlar.
	if err = h.m.Enable("fake"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "etkinleştirilince hazır", func() bool { return statusOf(h.m, "fake") == "ready" })
	if result, callErr := h.m.Call(context.Background(), "fake__echo", map[string]any{"text": "geri"}); callErr != nil || textOf(t, result) != "geri" {
		t.Errorf("%v", callErr)
	}
	last := h.statuses.all()
	if !strings.Contains(last[len(last)-1], "|ready|") {
		t.Errorf("etkinleştirme sonrası örnek hazır bildirilmeli: %v", last)
	}
	if err = h.m.Enable("fake"); !errors.Is(err, ErrNotDisabled) {
		t.Errorf("devre dışı olmayan etkinleştirilemez: %v", err)
	}
}

func TestSlowCallTimesOut(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.CallTimeout = 150 * time.Millisecond })
	rec := h.create(t, domain.Connector{CapabilityID: "fake"}, "jjjj00")
	if h.m.Connect(context.Background(), rec.ID).Status != domain.PackageReady {
		t.Fatal("bağlanamadı")
	}
	_, err := h.m.Call(context.Background(), "fake__slow", map[string]any{"ms": 3000})
	var timeout *TimeoutError
	if !errors.As(err, &timeout) {
		t.Fatalf("%v", err)
	}
	// Zaman aşımı bağlayıcıyı düşürmez.
	if result, callErr := h.m.Call(context.Background(), "fake__echo", map[string]any{"text": "hala"}); callErr != nil || textOf(t, result) != "hala" {
		t.Errorf("%v", callErr)
	}
}

func TestDeleteStopsTheProcessAndCloseStopsEverything(t *testing.T) {
	h := newHarness(t)
	a := h.create(t, domain.Connector{CapabilityID: "bir"}, "kkkk11")
	b := h.create(t, domain.Connector{CapabilityID: "iki"}, "llll22")
	for _, rec := range []domain.Connector{a, b} {
		if h.m.Connect(context.Background(), rec.ID).Status != domain.PackageReady {
			t.Fatal("bağlanamadı")
		}
	}
	if h.launcher.running.Load() != 2 {
		t.Fatalf("çalışan: %d", h.launcher.running.Load())
	}
	if err := h.m.Delete(context.Background(), a.ID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "silinen bağlayıcının süreci durmalı", func() bool { return h.launcher.running.Load() == 1 })
	if _, err := h.repo.Connector(context.Background(), a.ID); err == nil {
		t.Error("kayıt silinmeli")
	}
	if len(h.m.List()) != 1 {
		t.Errorf("%+v", h.m.List())
	}
	h.m.Close()
	waitFor(t, "kapanışta süreç kalmamalı", func() bool { return h.launcher.running.Load() == 0 })
	if outcome := h.m.Connect(context.Background(), b.ID); outcome.Status != domain.PackageFailed {
		t.Errorf("kapanıştan sonra bağlanılamaz: %+v", outcome)
	}
}

func TestResumeReconnectsEligibleConnectors(t *testing.T) {
	h := newHarness(t, func(c *Config) {
		c.InstanceState = func(_ context.Context, instanceID string) (string, string, bool) {
			if instanceID == "pk_down00" {
				return domain.PackageFailed, "bağlanamadı", true
			}
			return domain.PackageReady, "", true
		}
	})
	up := h.create(t, domain.Connector{CapabilityID: "up"}, "up0000")
	h.create(t, domain.Connector{CapabilityID: "down", InstanceID: "pk_down00"}, "down00")
	_ = up
	if err := h.m.Resume(context.Background()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "uygun bağlayıcı hazır", func() bool { return statusOf(h.m, "up") == "ready" })
	if statusOf(h.m, "down") != "stopped" || h.launcher.started.Load() != 1 {
		t.Errorf("failed örneğin bağlayıcısı kapalı girdi olarak listelenmeli, bağlanmamalı: %q (%d)", statusOf(h.m, "down"), h.launcher.started.Load())
	}
	// Açılışta denetim sonucu örnek durumuna bildirilir.
	waitFor(t, "durum bildirimi", func() bool {
		for _, line := range h.statuses.all() {
			if strings.HasPrefix(line, "pk_up0000|ready|") {
				return true
			}
		}
		return false
	})
}

func httpRecord(url string, headers map[string]string) domain.Connector {
	return domain.Connector{CapabilityID: "web", Transport: "http", URL: url, Headers: headers}
}

func TestHTTPNeedsTheHeaderAndResolvesItAtConnectTime(t *testing.T) {
	srv := httptest.NewServer(connectortest.HTTPHandler("X-Token", "sirli-anahtar-5", connectortest.Options{}))
	defer srv.Close()
	h := newHarness(t)
	h.values = map[string]string{"TOKEN": "sirli-anahtar-5"}
	h.secrets = []string{"sirli-anahtar-5"}
	good := h.create(t, httpRecord(srv.URL, map[string]string{"X-Token": "${TOKEN}"}), "mmmm33")
	if outcome := h.m.Connect(context.Background(), good.ID); outcome.Status != domain.PackageReady {
		t.Fatalf("%+v", outcome)
	}
	stored, _ := h.repo.Connector(context.Background(), good.ID)
	if strings.Contains(fmt.Sprint(stored), "sirli-anahtar-5") {
		t.Fatal("gizli değer kayda yazılmış")
	}
	if result, err := h.m.Call(context.Background(), "web__echo", map[string]any{"text": "merhaba"}); err != nil || textOf(t, result) != "merhaba" {
		t.Fatalf("%v", err)
	}
	// Başlık değeri sonradan değişirse (parametre güncelleme) yeniden bağlanınca yeni değer kullanılır; yanlış değer bağlanamaz ve neden gizli değeri taşımaz.
	h.values = map[string]string{"TOKEN": "yanlis-deger-123"}
	h.secrets = []string{"yanlis-deger-123"}
	bad := h.m.Connect(context.Background(), good.ID)
	if bad.Status != domain.PackageFailed || strings.Contains(bad.Reason, "yanlis-deger-123") || bad.Reason == "" {
		t.Fatalf("%+v", bad)
	}
}

func TestSSEOnlyServerFailsWithAClearReason(t *testing.T) {
	srv := httptest.NewServer(connectortest.SSEOnlyHandler())
	defer srv.Close()
	h := newHarness(t)
	rec := h.create(t, httpRecord(srv.URL, nil), "nnnn44")
	outcome := h.m.Connect(context.Background(), rec.ID)
	if outcome.Status != domain.PackageFailed || !strings.Contains(outcome.Reason, "SSE") {
		t.Fatalf("%+v", outcome)
	}
}

func TestHookRunsAfterResolutionAndBeforeTheCall(t *testing.T) {
	h := newHarness(t)
	rec := h.create(t, domain.Connector{CapabilityID: "fake", Writes: []string{"echo"}}, "oooo55")
	if h.m.Connect(context.Background(), rec.ID).Status != domain.PackageReady {
		t.Fatal("bağlanamadı")
	}
	var seen []CallInfo
	h.m.SetHook(func(_ context.Context, call CallInfo) error {
		seen = append(seen, call)
		if call.Arguments["text"] == "yasak" {
			return errors.New("kanca reddetti")
		}
		return nil
	})
	if _, err := h.m.Call(context.Background(), "fake__echo", map[string]any{"text": "serbest"}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.m.Call(context.Background(), "fake__echo", map[string]any{"text": "yasak"}); err == nil || err.Error() != "kanca reddetti" {
		t.Fatalf("kanca hatası çağrıyı durdurmalı: %v", err)
	}
	if len(seen) != 2 || seen[0].Alias != "fake" || seen[0].Tool != "echo" || seen[0].Exposed != "fake__echo" || !seen[0].Write || seen[0].Source != "agent" {
		t.Errorf("%+v", seen)
	}
}

// Doğrulanmamış MCP (M3.3): araç listesi sunucu çalışmadan bilinmez; tools.writes ["*"] her aracı yazan sayar ve her çağrı onay kancasına yazan olarak gider.
func TestWritesStarMarksEveryToolAsAWriteAndGatesEveryCall(t *testing.T) {
	h := newHarness(t)
	rec := h.create(t, domain.Connector{CapabilityID: "fake", Allow: []string{"*"}, Writes: []string{"*"}}, "wwww66")
	if h.m.Connect(context.Background(), rec.ID).Status != domain.PackageReady {
		t.Fatal("bağlanamadı")
	}
	tools := h.m.Tools("", "fake", "")
	if len(tools) < 3 {
		t.Fatalf("araçlar beklenirdi: %+v", tools)
	}
	for _, tool := range tools {
		if !tool.Writes {
			t.Errorf("writes: [\"*\"] her aracı yazan saymalı: %+v", tool)
		}
	}
	var seen []CallInfo
	h.m.SetHook(func(_ context.Context, call CallInfo) error {
		seen = append(seen, call)
		return nil
	})
	if _, err := h.m.Call(context.Background(), "fake__echo", map[string]any{"text": "a"}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.m.Call(context.Background(), "fake__add", map[string]any{"a": 1, "b": 2}); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 2 || !seen[0].Write || !seen[1].Write {
		t.Errorf("her çağrı yazan olarak onay kancasına gitmeli: %+v", seen)
	}
}
