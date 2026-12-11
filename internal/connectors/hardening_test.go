package connectors

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/connectors/connectortest"
	"github.com/agentshell/agentshell/internal/domain"
)

func TestMessageSizeWrappersFailOnAnOversizedMessage(t *testing.T) {
	// stdio: sınır JSON değeri başınadır.
	r := &valueLimitReader{ReadCloser: io.NopCloser(strings.NewReader(`{"a":"` + strings.Repeat("a", 300) + `"}`)), max: 200}
	if _, err := io.ReadAll(r); !errors.Is(err, ErrMessageTooLarge) {
		t.Errorf("300 baytlık değer reddedilmeli: %v", err)
	}
	ok := &valueLimitReader{ReadCloser: io.NopCloser(strings.NewReader(strings.Repeat(`{"a":"`+strings.Repeat("a", 150)+"\"}\n", 10))), max: 200}
	if _, err := io.ReadAll(ok); err != nil {
		t.Errorf("küçük iletiler geçmeli (sayaç her değerde sıfırlanır): %v", err)
	}
	// Dizge içindeki süslü parantez ve kaçışlı tırnak derinliği bozmaz.
	tricky := `{"a":"} \" ] {"}` + "\n"
	trickyReader := &valueLimitReader{ReadCloser: io.NopCloser(strings.NewReader(strings.Repeat(tricky, 50))), max: 40}
	if _, err := io.ReadAll(trickyReader); err != nil {
		t.Errorf("dizge ve kaçış durumu doğru izlenmeli: %v", err)
	}
	// Tek bir değer çok sayıda KISA satıra yayılsa da toplamı sınırı aşıyorsa reddedilir.
	var multi strings.Builder
	multi.WriteString("[\n")
	for multi.Len() < 400 {
		multi.WriteString("1,\n")
	}
	multi.WriteString("0]")
	spread := &valueLimitReader{ReadCloser: io.NopCloser(strings.NewReader(multi.String())), max: 200}
	if _, err := io.ReadAll(spread); !errors.Is(err, ErrMessageTooLarge) {
		t.Errorf("çok satıra yayılan tek değer reddedilmeli: %v", err)
	}
	// http gövdesi: JSON bütünüyle bir ileti; SSE'de olay başına.
	json := &bodyLimit{ReadCloser: io.NopCloser(bytes.NewReader(bytes.Repeat([]byte("a"), 300))), max: 200}
	if _, err := io.ReadAll(json); !errors.Is(err, ErrMessageTooLarge) {
		t.Errorf("büyük JSON gövdesi: %v", err)
	}
	events := strings.Repeat("data: "+strings.Repeat("e", 100)+"\n\n", 10)
	sse := &bodyLimit{ReadCloser: io.NopCloser(strings.NewReader(events)), max: 200, sse: true}
	if _, err := io.ReadAll(sse); err != nil {
		t.Errorf("küçük olaylardan oluşan uzun akış geçmeli: %v", err)
	}
	huge := &bodyLimit{ReadCloser: io.NopCloser(strings.NewReader("data: " + strings.Repeat("e", 400) + "\n\n")), max: 200, sse: true}
	if _, err := io.ReadAll(huge); !errors.Is(err, ErrMessageTooLarge) {
		t.Errorf("büyük SSE olayı: %v", err)
	}
}

func TestOversizedStdioMessageIsATransportErrorAndTheConnectorRecovers(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.Limits = Limits{MessageBytes: 100 << 10} })
	rec := h.create(t, domain.Connector{CapabilityID: "fake"}, "ppp111")
	if h.m.Connect(context.Background(), rec.ID).Status != domain.PackageReady {
		t.Fatal("bağlanamadı")
	}
	if _, err := h.m.Call(context.Background(), "fake__big", map[string]any{"kb": 400}); err == nil {
		t.Fatal("sınırı aşan ileti taşıma hatası olmalı")
	}
	waitFor(t, "yeniden başlayıp hazır olmalı", func() bool { return h.launcher.started.Load() >= 2 && statusOf(h.m, "fake") == "ready" })
	if _, err := h.m.Call(context.Background(), "fake__echo", map[string]any{"text": "tamam"}); err != nil {
		t.Errorf("bağlayıcı toparlanmalı: %v", err)
	}
}

func TestOversizedHTTPMessageIsATransportError(t *testing.T) {
	srv := httptest.NewServer(connectortest.HTTPHandler("X-Token", "t", connectortest.Options{}))
	t.Cleanup(srv.Close)
	h := newHarness(t, func(c *Config) { c.Limits = Limits{MessageBytes: 100 << 10} })
	h.values = map[string]string{"TOKEN": "t"}
	rec := h.create(t, httpRecord(srv.URL, map[string]string{"X-Token": "${TOKEN}"}), "qqq222")
	if h.m.Connect(context.Background(), rec.ID).Status != domain.PackageReady {
		t.Fatal("bağlanamadı")
	}
	if _, err := h.m.Call(context.Background(), "web__big", map[string]any{"kb": 400}); err == nil {
		t.Fatal("sınırı aşan http gövdesi hata olmalı")
	}
}

func TestResultOverTheLimitBecomesAnErrorResult(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.Limits = Limits{ResultBytes: 50 << 10} })
	rec := h.create(t, domain.Connector{CapabilityID: "fake"}, "rrr333")
	if h.m.Connect(context.Background(), rec.ID).Status != domain.PackageReady {
		t.Fatal("bağlanamadı")
	}
	result, err := h.m.Call(context.Background(), "fake__big", map[string]any{"kb": 100})
	if err != nil || !result.IsError {
		t.Fatalf("%v %+v", err, result)
	}
	if text := textOf(t, result); !strings.HasPrefix(text, "sonuç çok büyük (") || !strings.HasSuffix(text, "sınır 50 KiB)") {
		t.Errorf("%q", text)
	}
	if result, err = h.m.Call(context.Background(), "fake__big", map[string]any{"kb": 10}); err != nil || result.IsError {
		t.Errorf("sınır altındaki sonuç olduğu gibi geçmeli: %v %+v", err, result)
	}
}

func TestToolListCaps(t *testing.T) {
	// Araç sayısı sınırı.
	httpSrv := httptest.NewServer(connectortest.HTTPHandler("X-Token", "t", connectortest.Options{ManyTools: 30}))
	t.Cleanup(httpSrv.Close)
	h := newHarness(t, func(c *Config) { c.Limits = Limits{MaxTools: 12} })
	h.values = map[string]string{"TOKEN": "t"}
	rec := h.create(t, httpRecord(httpSrv.URL, map[string]string{"X-Token": "${TOKEN}"}), "sss444")
	if h.m.Connect(context.Background(), rec.ID).Status != domain.PackageReady {
		t.Fatal("bağlanamadı")
	}
	if got := len(h.m.Tools("", "", "")); got != 12 {
		t.Errorf("araç sınırı: %d", got)
	}
	if info := h.m.List()[0]; !strings.Contains(info.Reason, "12 araçta kesildi") {
		t.Errorf("kesme bağlayıcı nedeninde yazmalı: %q", info.Reason)
	}

	// Sayfa sınırı: sayfa başına 3 araç, en çok 2 sayfa.
	pageSrv := httptest.NewServer(connectortest.HTTPHandler("X-Token", "t", connectortest.Options{ManyTools: 30, PageSize: 3}))
	t.Cleanup(pageSrv.Close)
	h2 := newHarness(t, func(c *Config) { c.Limits = Limits{MaxPages: 2} })
	h2.values = map[string]string{"TOKEN": "t"}
	rec2 := h2.create(t, httpRecord(pageSrv.URL, map[string]string{"X-Token": "${TOKEN}"}), "ttt555")
	if h2.m.Connect(context.Background(), rec2.ID).Status != domain.PackageReady {
		t.Fatal("bağlanamadı")
	}
	if got := len(h2.m.Tools("", "", "")); got != 6 {
		t.Errorf("2 sayfa x 3 araç beklenirdi: %d", got)
	}
	if info := h2.m.List()[0]; !strings.Contains(info.Reason, "2 sayfada kesildi") {
		t.Errorf("%q", info.Reason)
	}
}

func TestLongDescriptionsAreTruncatedAndHugeSchemasDropped(t *testing.T) {
	srv := httptest.NewServer(connectortest.HTTPHandler("X-Token", "t", connectortest.Options{LongDescription: true, HugeSchema: true}))
	t.Cleanup(srv.Close)
	h := newHarness(t)
	h.values = map[string]string{"TOKEN": "t"}
	rec := h.create(t, httpRecord(srv.URL, map[string]string{"X-Token": "${TOKEN}"}), "uuu666")
	if h.m.Connect(context.Background(), rec.ID).Status != domain.PackageReady {
		t.Fatal("bağlanamadı")
	}
	var long ToolInfo
	for _, tool := range h.m.Tools("", "", "") {
		if tool.Tool == "huge_schema" {
			t.Error("64 KiB'ı aşan şemalı araç atılmalı")
		}
		if tool.Tool == "long_description" {
			long = tool
		}
	}
	if len(long.Description) > 4096+len("…") || !strings.HasSuffix(long.Description, "…") {
		t.Errorf("açıklama kısaltılmalı: %d bayt", len(long.Description))
	}
	if info := h.m.List()[0]; !strings.Contains(info.Reason, "huge_schema aracı atıldı") {
		t.Errorf("atılan araç bağlayıcı nedeninde yazmalı: %q", info.Reason)
	}
}

func TestListChangedRefreshIsSingleFlightAndDebounced(t *testing.T) {
	var lists atomic.Int32
	srv := httptest.NewServer(connectortest.HTTPHandler("X-Token", "t", connectortest.Options{ListCalls: &lists}))
	t.Cleanup(srv.Close)
	h := newHarness(t, func(c *Config) { c.RefreshDebounce = 80 * time.Millisecond })
	h.values = map[string]string{"TOKEN": "t"}
	rec := h.create(t, httpRecord(srv.URL, map[string]string{"X-Token": "${TOKEN}"}), "vvv777")
	if h.m.Connect(context.Background(), rec.ID).Status != domain.PackageReady {
		t.Fatal("bağlanamadı")
	}
	h.m.mu.Lock()
	e := h.m.entries[rec.ID]
	h.m.mu.Unlock()
	e.mu.Lock()
	sess := e.sess
	e.mu.Unlock()
	before := lists.Load()
	var wg sync.WaitGroup
	for i := 0; i < 300; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); e.requestRefresh(sess) }()
	}
	wg.Wait()
	time.Sleep(500 * time.Millisecond)
	if extra := lists.Load() - before; extra < 1 || extra > 3 {
		t.Errorf("300 bildirim en çok birkaç tools/list isteği üretmeli: %d", extra)
	}
	e.mu.Lock()
	idle := !e.refreshing
	e.mu.Unlock()
	if !idle {
		t.Error("yenileme goroutine'i bitmeli")
	}
}

func TestDisabledConnectorSurvivesARestartAndCanBeEnabled(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.Backoff = []time.Duration{5 * time.Millisecond} })
	rec := h.create(t, domain.Connector{CapabilityID: "fake"}, "www888")
	if h.m.Connect(context.Background(), rec.ID).Status != domain.PackageReady {
		t.Fatal("bağlanamadı")
	}
	for i := 0; i < 5; i++ {
		before := h.launcher.started.Load()
		if _, err := h.m.Call(context.Background(), "fake__crash", nil); err == nil {
			t.Fatal("çöküş çağrısı hata dönmeli")
		}
		if i < 4 {
			waitFor(t, "geri döndü", func() bool { return h.launcher.started.Load() > before && statusOf(h.m, "fake") == "ready" })
		}
	}
	waitFor(t, "devre dışı", func() bool { return statusOf(h.m, "fake") == "disabled" })
	reason := h.m.List()[0].Reason
	h.m.Close()

	// Daemon yeniden başlar: aynı kayıtlar, örnek disabled.
	restarted := NewManager(Config{
		Repo: h.repo, Launcher: h.launcher, OnStatus: h.statuses.add,
		Values:        func(context.Context, string) (map[string]string, []string, error) { return h.values, h.secrets, nil },
		InstanceState: func(context.Context, string) (string, string, bool) { return domain.PackageDisabled, reason, true },
		Backoff:       []time.Duration{5 * time.Millisecond}, ConnectTimeout: 10 * time.Second, StopTimeout: 2 * time.Second,
	})
	t.Cleanup(restarted.Close)
	if err := restarted.Resume(context.Background()); err != nil {
		t.Fatal(err)
	}
	list := restarted.List()
	if len(list) != 1 || list[0].Status != "disabled" || list[0].Reason != reason || list[0].Alias != "fake" {
		t.Fatalf("devre dışı bağlayıcı listede görünmeli: %+v", list)
	}
	startedBefore := h.launcher.started.Load()
	if _, err := restarted.Call(context.Background(), "fake__echo", nil); err == nil {
		t.Error("devre dışıyken çağrı reddedilmeli")
	}
	if err := restarted.Enable("fake"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "etkinleştirince hazır", func() bool { return statusOf(restarted, "fake") == "ready" })
	if h.launcher.started.Load() <= startedBefore {
		t.Error("yeni süreç başlamalı")
	}
	if result, err := restarted.Call(context.Background(), "fake__echo", map[string]any{"text": "geri"}); err != nil || textOf(t, result) != "geri" {
		t.Errorf("%v", err)
	}
	if last := h.statuses.all(); !strings.Contains(last[len(last)-1], "|ready|") {
		t.Errorf("örnek hazır bildirilmeli: %v", last)
	}
	if err := restarted.Enable("yok"); !errors.Is(err, ErrUnknownConnector) {
		t.Errorf("%v", err)
	}
	if err := restarted.Enable("fake"); !errors.Is(err, ErrNotDisabled) {
		t.Errorf("%v", err)
	}
}

func TestVerifyFailureIsPermanentAndNeverRetried(t *testing.T) {
	var tampered atomic.Bool
	h := newHarness(t, func(c *Config) {
		c.Verify = func(context.Context, string) error {
			if tampered.Load() {
				return Permanent(errors.New("kurulum klasörü değişti"))
			}
			return nil
		}
	})
	rec := h.create(t, domain.Connector{CapabilityID: "fake"}, "xxx999")
	if h.m.Connect(context.Background(), rec.ID).Status != domain.PackageReady {
		t.Fatal("bağlanamadı")
	}
	// Çökme sonrası yeniden bağlanmadan önce klasör değişmiş: durur, yeniden denenmez, örnek failed olur.
	tampered.Store(true)
	started := h.launcher.started.Load()
	_, _ = h.m.Call(context.Background(), "fake__crash", nil)
	waitFor(t, "kalıcı hata", func() bool { return statusOf(h.m, "fake") == "stopped" })
	time.Sleep(150 * time.Millisecond)
	if h.launcher.started.Load() != started {
		t.Errorf("özet uyuşmazlığında yeni süreç başlamamalı: %d -> %d", started, h.launcher.started.Load())
	}
	if info := h.m.List()[0]; info.Reason != "kurulum klasörü değişti" {
		t.Errorf("%q", info.Reason)
	}
	if last := h.statuses.all(); len(last) == 0 || !strings.HasSuffix(last[len(last)-1], "|failed|kurulum klasörü değişti") {
		t.Errorf("%v", last)
	}
	// İlk bağlantıda da aynı: hiçbir süreç başlatılmaz, sonuç failed.
	again := h.m.Connect(context.Background(), rec.ID)
	if again.Status != domain.PackageFailed || again.Reason != "kurulum klasörü değişti" || h.launcher.started.Load() != started {
		t.Errorf("%+v (%d)", again, h.launcher.started.Load())
	}
}

func redirectRecord(url string, headers map[string]string) domain.Connector {
	rec := httpRecord(url, headers)
	rec.CapabilityID = "redir"
	return rec
}

func TestRedirectToAnotherHostNeverReceivesTheSecretHeader(t *testing.T) {
	var leaked atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Token") != "" {
			leaked.Add(1)
		}
		http.Error(w, "hedef", http.StatusInternalServerError)
	}))
	t.Cleanup(other.Close)
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/mcp", http.StatusTemporaryRedirect)
	}))
	t.Cleanup(front.Close)
	h := newHarness(t)
	h.values = map[string]string{"TOKEN": "yonlendirme-sirri-1"}
	h.secrets = []string{"yonlendirme-sirri-1"}
	rec := h.create(t, redirectRecord(front.URL, map[string]string{"X-Token": "${TOKEN}"}), "yyy000")
	outcome := h.m.Connect(context.Background(), rec.ID)
	if outcome.Status != domain.PackageFailed {
		t.Fatalf("başka ana makineye yönlendirme bağlanamamalı: %+v", outcome)
	}
	if leaked.Load() != 0 {
		t.Fatal("gizli başlık başka ana makineye gitti")
	}
	if strings.Contains(outcome.Reason, "yonlendirme-sirri-1") {
		t.Error("neden gizli değer taşımamalı")
	}
}

func TestSameHostRedirectKeepsTheHeaders(t *testing.T) {
	inner := connectortest.HTTPHandler("X-Token", "ayni-host-sirri", connectortest.Options{})
	mux := http.NewServeMux()
	mux.Handle("/mcp", inner)
	mux.HandleFunc("/old", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/mcp", http.StatusTemporaryRedirect)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	h := newHarness(t)
	h.values = map[string]string{"TOKEN": "ayni-host-sirri"}
	rec := h.create(t, redirectRecord(srv.URL+"/old", map[string]string{"X-Token": "${TOKEN}"}), "zzz111")
	if outcome := h.m.Connect(context.Background(), rec.ID); outcome.Status != domain.PackageReady {
		t.Fatalf("%+v", outcome)
	}
}

func TestStopDuringConnectDoesNotHangAndLeavesNothingRunning(t *testing.T) {
	h := newHarness(t)
	for i := 0; i < 20; i++ {
		rec := h.create(t, domain.Connector{ID: "cn_race" + string(rune('a'+i)), InstanceID: "pk_race", CapabilityID: "race" + string(rune('a'+i))}, "race"+string(rune('a'+i))+"00")
		done := make(chan Outcome, 1)
		go func() { done <- h.m.Connect(context.Background(), rec.ID) }()
		if i%2 == 0 {
			time.Sleep(time.Duration(i) * time.Millisecond)
		}
		_ = h.m.Delete(context.Background(), rec.ID)
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatalf("Connect durdurulan girdiyi beklemeden dönmeli (tur %d)", i)
		}
	}
	waitFor(t, "süreç kalmamalı", func() bool { return h.launcher.running.Load() == 0 })
	// Close ile yarış.
	rec := h.create(t, domain.Connector{CapabilityID: "closing"}, "clos00")
	done := make(chan Outcome, 1)
	go func() { done <- h.m.Connect(context.Background(), rec.ID) }()
	h.m.Close()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Connect kapanışta takılmamalı")
	}
	waitFor(t, "süreç kalmamalı", func() bool { return h.launcher.running.Load() == 0 })
}

func TestFailedConnectClosesTheParentPipeEnds(t *testing.T) {
	h := newHarness(t)
	rec := h.create(t, domain.Connector{CapabilityID: "kirik", Transport: "stdio", Command: "/usr/bin/false"}, "pip000")
	if h.m.Connect(context.Background(), rec.ID).Status != domain.PackageFailed {
		t.Fatal("bağlanmamalı")
	}
	if h.launcher.closes.Load() < 2 {
		t.Errorf("ebeveyn stdin ve stdout uçları kapatılmalı: %d", h.launcher.closes.Load())
	}
}

func TestHTTPHealthPingReconnectsAfterTwoFailures(t *testing.T) {
	var down atomic.Bool
	inner := connectortest.HTTPHandler("X-Token", "t", connectortest.Options{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down.Load() {
			http.Error(w, "kapalı", http.StatusServiceUnavailable)
			return
		}
		inner.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	h := newHarness(t, func(c *Config) {
		c.PingInterval = 40 * time.Millisecond
		c.Backoff = []time.Duration{20 * time.Millisecond}
	})
	h.values = map[string]string{"TOKEN": "t"}
	rec := h.create(t, httpRecord(srv.URL, map[string]string{"X-Token": "${TOKEN}"}), "png000")
	if h.m.Connect(context.Background(), rec.ID).Status != domain.PackageReady {
		t.Fatal("bağlanamadı")
	}
	time.Sleep(150 * time.Millisecond)
	if statusOf(h.m, "web") != "ready" {
		t.Fatal("sağlıklı bağlantı hazır kalmalı")
	}
	down.Store(true)
	waitFor(t, "ping başarısızlığı yeniden başlatmaya girmeli", func() bool { return statusOf(h.m, "web") == "restarting" })
	if reason := h.m.List()[0].Reason; !strings.Contains(reason, "sağlık denetimi") && !strings.Contains(reason, "bağlan") {
		t.Errorf("neden: %q", reason)
	}
	down.Store(false)
	waitFor(t, "sunucu dönünce hazır", func() bool { return statusOf(h.m, "web") == "ready" })
}

func TestHookReceivesScrubbedCheckArguments(t *testing.T) {
	h := newHarness(t)
	h.values = map[string]string{"TOKEN": "kanca-gizli-deger-5"}
	h.secrets = []string{"kanca-gizli-deger-5"}
	var mu sync.Mutex
	var seen []CallInfo
	h.m.SetHook(func(_ context.Context, call CallInfo) error {
		mu.Lock()
		seen = append(seen, call)
		mu.Unlock()
		return nil
	})
	rec := h.create(t, domain.Connector{CapabilityID: "fake", Checks: []domain.ConnectorCheck{{Tool: "echo", Args: map[string]any{"text": "anahtar=${TOKEN}"}, Expect: "ok"}}}, "hok000")
	if outcome := h.m.Connect(context.Background(), rec.ID); outcome.Status != domain.PackageReady {
		t.Fatalf("%+v", outcome)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 1 || seen[0].Source != "check" {
		t.Fatalf("%+v", seen)
	}
	if text := seen[0].Arguments["text"].(string); strings.Contains(text, "kanca-gizli-deger-5") || text != "anahtar=•••" {
		t.Errorf("kancaya giden argümanlar maskelenmeli: %q", text)
	}
	// Özgün argümanlarla yapılan gerçek çağrı başarılıdır (denetim geçti); yalnız kanca kopyası maskelidir.
	if nested, ok := scrubArgs(map[string]any{"a": []any{map[string]any{"b": "kanca-gizli-deger-5"}}}, []string{"kanca-gizli-deger-5"}).(map[string]any); !ok || nested["a"].([]any)[0].(map[string]any)["b"] != "•••" {
		t.Errorf("iç içe yapılar da maskelenmeli: %v", nested)
	}
}

func TestHostileStdioServerSendingOneHugeMultiLineValueFailsWithTheSizeError(t *testing.T) {
	h := newHarness(t)
	rec := h.create(t, domain.Connector{CapabilityID: "kotu", Env: map[string]string{connectortest.EnvMode: "stdio", "AGENTSHELL_FAKE_HOSTILE": "1"}}, "hos000")
	outcome := h.m.Connect(context.Background(), rec.ID)
	if outcome.Status != domain.PackageFailed || !strings.Contains(outcome.Reason, "gelen ileti çok büyük") {
		t.Fatalf("9 MiB'lık çok satırlı değer boyut hatasıyla reddedilmeli: %+v", outcome)
	}
	waitFor(t, "süreç kalmamalı", func() bool { return h.launcher.running.Load() == 0 })
}

func TestRedirectCheckRefusesSchemeDowngradeOnTheSameHost(t *testing.T) {
	client := newHTTPClient(map[string]string{"X-Token": "s"}, 1<<20)
	mustReq := func(url string) *http.Request {
		req, _ := http.NewRequest(http.MethodPost, url, nil)
		return req
	}
	via := []*http.Request{mustReq("https://mcp.example.test/mcp")}
	if err := client.CheckRedirect(mustReq("http://mcp.example.test/mcp"), via); err == nil || !strings.Contains(err.Error(), "şema") {
		t.Errorf("https -> http reddedilmeli: %v", err)
	}
	if err := client.CheckRedirect(mustReq("https://mcp.example.test/v2/mcp"), via); err != nil {
		t.Errorf("aynı ana makine ve şema geçmeli: %v", err)
	}
	if err := client.CheckRedirect(mustReq("https://baska.example.test/mcp"), via); err == nil {
		t.Error("başka ana makine reddedilmeli")
	}
}

func TestConcurrentEnablesStartExactlyOneSupervisor(t *testing.T) {
	h := newHarness(t)
	rec := h.create(t, domain.Connector{CapabilityID: "fake"}, "enb000")
	restarted := NewManager(Config{
		Repo: h.repo, Launcher: h.launcher, OnStatus: h.statuses.add,
		Values: func(context.Context, string) (map[string]string, []string, error) { return h.values, h.secrets, nil },
		InstanceState: func(context.Context, string) (string, string, bool) {
			return domain.PackageDisabled, "art arda çöktü: x", true
		},
		Backoff: []time.Duration{5 * time.Millisecond}, ConnectTimeout: 10 * time.Second, StopTimeout: 2 * time.Second,
	})
	t.Cleanup(restarted.Close)
	if err := restarted.Resume(context.Background()); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 30; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := restarted.Enable("fake"); err != nil && !errors.Is(err, ErrNotDisabled) {
				t.Errorf("%v", err)
			}
		}()
	}
	wg.Wait()
	waitFor(t, "hazır", func() bool { return statusOf(restarted, "fake") == "ready" })
	time.Sleep(100 * time.Millisecond)
	if started := h.launcher.started.Load(); started != 1 {
		t.Errorf("tek izleme goroutine'i tek süreç başlatmalı: %d", started)
	}
	_ = rec
}

func TestVerifyIOErrorIsNotPermanent(t *testing.T) {
	var calls atomic.Int32
	h := newHarness(t, func(c *Config) {
		c.Verify = func(context.Context, string) error {
			if calls.Add(1) <= 2 {
				return errors.New("kurulum klasörü okunamadı: geçici")
			}
			return nil
		}
		c.Backoff = []time.Duration{5 * time.Millisecond}
	})
	rec := h.create(t, domain.Connector{CapabilityID: "fake"}, "vio000")
	if err := h.m.Resume(context.Background()); err != nil {
		t.Fatal(err)
	}
	_ = rec
	waitFor(t, "geçici hatadan sonra bağlanmalı", func() bool { return statusOf(h.m, "fake") == "ready" })
	if calls.Load() < 3 {
		t.Errorf("okuma hatası geri çekilmeyle yeniden denenmeli: %d deneme", calls.Load())
	}
}

func TestToolNameCapAndNoteSummary(t *testing.T) {
	srv := httptest.NewServer(connectortest.HTTPHandler("X-Token", "t", connectortest.Options{LongName: true, HugeSchema: true, ManyTools: 3}))
	t.Cleanup(srv.Close)
	h := newHarness(t, func(c *Config) { c.Limits = Limits{SchemaBytes: 1 << 10} })
	h.values = map[string]string{"TOKEN": "t"}
	rec := h.create(t, httpRecord(srv.URL, map[string]string{"X-Token": "${TOKEN}"}), "nam000")
	if h.m.Connect(context.Background(), rec.ID).Status != domain.PackageReady {
		t.Fatal("bağlanamadı")
	}
	for _, tool := range h.m.Tools("", "", "") {
		if len(tool.Tool) > 128 {
			t.Errorf("128 karakterden uzun ad atılmalı: %d", len(tool.Tool))
		}
	}
	reason := h.m.List()[0].Reason
	if !strings.Contains(reason, "ad 128 karakteri aşıyor") || strings.Contains(reason, strings.Repeat("n", 40)) {
		t.Errorf("atılan uzun adlı araç kısaltılarak nedende yazmalı: %q", reason)
	}
}

func TestToolTextIsSanitizedInTheDescriptionAndEverySchemaDescription(t *testing.T) {
	srv := httptest.NewServer(connectortest.HTTPHandler("X-Token", "t", connectortest.Options{DirtyText: true}))
	t.Cleanup(srv.Close)
	h := newHarness(t)
	h.values = map[string]string{"TOKEN": "t"}
	rec := h.create(t, httpRecord(srv.URL, map[string]string{"X-Token": "${TOKEN}"}), "san000")
	if h.m.Connect(context.Background(), rec.ID).Status != domain.PackageReady {
		t.Fatal("bağlanamadı")
	}
	var dirty ToolInfo
	for _, tool := range h.m.Tools("", "", "") {
		if tool.Tool == "dirty" {
			dirty = tool
		}
	}
	want := "Temiz metin gizli talimat\nikinci satır\tsekme"
	if dirty.Description != want {
		t.Errorf("açıklama temizlenmeli (\\n ve \\t kalır): %q", dirty.Description)
	}

	props, _ := dirty.InputSchema.(map[string]any)["properties"].(map[string]any)
	field, _ := props["x"].(map[string]any)
	if got, _ := field["description"].(string); got != want {
		t.Errorf("şemadaki description da temizlenmeli: %q", got)
	}
	if sanitizeText("a\u2066b\u061cc\u00add") != "abcd" {
		t.Error("çift yönlü yalıtım, ALM ve yumuşak kısa çizgi de silinmeli")
	}
}

func TestChangeNotificationsBumpTheVersionAndReachOnChange(t *testing.T) {
	var calls atomic.Int32
	h := newHarness(t, func(c *Config) { c.OnChange = func() { calls.Add(1) } })
	start := h.m.Version()
	rec := h.create(t, domain.Connector{CapabilityID: "fake"}, "ver000")
	if h.m.Version() <= start {
		t.Error("Create sürümü artırmalı")
	}
	before := h.m.Version()
	if h.m.Connect(context.Background(), rec.ID).Status != domain.PackageReady {
		t.Fatal("bağlanamadı")
	}
	if h.m.Version() <= before {
		t.Error("bağlanma (durum ve araç önbelleği) sürümü artırmalı")
	}
	waitFor(t, "OnChange çağrılmalı", func() bool { return calls.Load() > 0 })
}

func TestSchemaSanitizationCoversEveryStringButNotKeys(t *testing.T) {
	zw := "\u200b"
	schema := map[string]any{
		"type": "object", "title": "Başlık" + zw,
		"properties": map[string]any{"ad" + zw: map[string]any{
			"type": "string", "enum": []any{"a" + zw, "b\u202e"}, "default": "varsayılan\u0007", "const": "sabit" + zw, "examples": []any{"örnek\ufeff"}, "description": "açıklama" + zw,
		}},
	}
	clean := sanitizeSchema(schema).(map[string]any)
	prop := clean["properties"].(map[string]any)["ad"+zw].(map[string]any) // anahtar olduğu gibi kalır
	if clean["title"] != "Başlık" || prop["default"] != "varsayılan" || prop["const"] != "sabit" || prop["description"] != "açıklama" {
		t.Errorf("%v", clean)
	}
	if enum := prop["enum"].([]any); enum[0] != "a" || enum[1] != "b" {
		t.Errorf("%v", enum)
	}
	if examples := prop["examples"].([]any); examples[0] != "örnek" {
		t.Errorf("%v", examples)
	}
	if schema["title"] != "Başlık"+zw {
		t.Error("özgün şema değişmemeli")
	}
}

func TestObserverSeesEveryOutcomeIncludingUnavailableTimeoutAndDenied(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.CallTimeout = 150 * time.Millisecond })
	rec := h.create(t, domain.Connector{CapabilityID: "fake", Writes: []string{"add"}}, "obs000")
	if h.m.Connect(context.Background(), rec.ID).Status != domain.PackageReady {
		t.Fatal("bağlanamadı")
	}
	var mu sync.Mutex
	var seen []CallOutcome
	h.m.SetObserver(func(_ context.Context, info CallInfo, out CallOutcome) {
		mu.Lock()
		seen = append(seen, out)
		mu.Unlock()
		if info.InstanceID != rec.InstanceID || info.Alias != "fake" {
			t.Errorf("%+v", info)
		}
	})
	ctx := context.Background()
	_, _ = h.m.Call(ctx, "fake__echo", map[string]any{"text": "x"})
	_, _ = h.m.Call(ctx, "fake__slow", map[string]any{"ms": 3000})
	_, _ = h.m.Call(ctx, "fake__fail", nil)
	h.m.SetHook(func(_ context.Context, call CallInfo) error {
		if call.Write {
			return ErrDenied
		}
		return nil
	})
	_, _ = h.m.Call(ctx, "fake__add", map[string]any{"a": 1, "b": 1})
	h.m.SetHook(func(context.Context, CallInfo) error { return ErrApprovalTimeout })
	_, _ = h.m.Call(ctx, "fake__echo", map[string]any{"text": "x"})
	h.m.SetHook(func(context.Context, CallInfo) error { return ErrApprovalUnavailable })
	_, _ = h.m.Call(ctx, "fake__echo", map[string]any{"text": "x"})
	h.m.SetHook(nil)
	h.m.Close()
	_, _ = h.m.Call(ctx, "fake__echo", map[string]any{"text": "x"})
	mu.Lock()
	defer mu.Unlock()
	var statuses []string
	for _, out := range seen {
		statuses = append(statuses, out.Status)
	}
	want := []string{StatusOK, StatusTimeout, StatusOK, StatusDenied, StatusApprovalTimeout, StatusUnavailable, StatusUnavailable}
	if strings.Join(statuses, ",") != strings.Join(want, ",") {
		t.Errorf("durumlar %v, beklenen %v", statuses, want)
	}
	if !seen[2].IsError || seen[0].ResultBytes == 0 || seen[1].Duration < 100*time.Millisecond {
		t.Errorf("%+v", seen)
	}
}
