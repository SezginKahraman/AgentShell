package connectors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/agentshell/agentshell/internal/domain"
)

// tool bir araç önbellek girdisidir.
type tool struct {
	real, exposed, description string
	schema                     any
	write                      bool
}

// conn bir bağlantı denemesinin ürünüdür: oturum, (stdio ise) süreç ve oturum kapanınca kapanan kanal.
type conn struct {
	sess   *mcp.ClientSession
	proc   *StdioProc
	closed chan struct{}
	err    error
	// health sağlık denetimi (ping) bağlantıyı kapattıysa nedenidir.
	health atomic.Value
	// secrets bu bağlantıda kullanılan gizli değerler (hata metinlerinde maskelenir).
	secrets []string
}

// close oturumu ve süreci kapatır: önce oturum (stdin kapanır, sunucu çıkar), sonra süreç Run'ı durdurulur.
func (c *conn) close(timeout time.Duration) {
	_ = c.sess.Close()
	if c.proc != nil {
		// Ebeveyn boru uçları açıkça kapatılır (oturum kapanışı SDK'ya bırakılırsa bağlanma hatalarında tanıtıcı sızar).
		_ = c.proc.Stdin.Close()
		_ = c.proc.Stdout.Close()
	}
	if c.proc != nil && c.proc.Stop != nil {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		c.proc.Stop(ctx)
	}
}

// entry bir bağlayıcının çalışma durumudur; tek bir izleme goroutine'i bağlanmayı, yeniden başlatmayı ve devre dışı bırakmayı yürütür.
type entry struct {
	m   *Manager
	rec domain.Connector

	mu       sync.Mutex
	state    string
	reason   string
	tools    []*tool
	byName   map[string]*tool
	serverNm map[string]bool // sunucudaki bütün gerçek araç adları (denetimler allow süzgecinden bağımsızdır)
	sess     *mcp.ClientSession
	secrets  []string
	runID    string
	crashes  []time.Time
	// note araç listesi sınırlarının kaydıdır (kesilen liste, atılan şema); hazırken neden olarak görünür.
	note string

	// Yaşam döngüsü: cancel/done/running/stopped e.mu ile korunur. stopCh durdurulunca kapanır (Connect bunu bekler).
	cancel  context.CancelFunc
	done    chan struct{}
	running bool
	stopped bool
	stopCh  chan struct{}
	enable  chan struct{}

	// list_changed yenilemesi tek uçuşludur: refreshing true iken yeni bildirimler yalnız refreshAgain'i kurar.
	refreshing   bool
	refreshAgain bool
	refreshSess  *mcp.ClientSession
}

// permanentError yeniden denenmemesi gereken bir bağlanma engelidir (ör. örnek klasörü değişti).
type permanentError struct{ err error }

func (p *permanentError) Error() string { return p.err.Error() }

func newEntry(m *Manager, rec domain.Connector) *entry {
	return &entry{m: m, rec: rec, state: stateConnecting, enable: make(chan struct{}, 1), stopCh: make(chan struct{})}
}

func (e *entry) setState(state, reason string) {
	e.mu.Lock()
	changed := e.state != state || e.reason != reason
	e.state, e.reason = state, reason
	e.mu.Unlock()
	if changed {
		e.m.notify()
	}
}

// redact bilinen gizli değerleri metinden siler.
func (e *entry) redact(text string) string {
	e.mu.Lock()
	secrets := append([]string(nil), e.secrets...)
	e.mu.Unlock()
	for _, secret := range secrets {
		if len(secret) >= 4 {
			text = strings.ReplaceAll(text, secret, "•••")
		}
	}
	return text
}

func (e *entry) info(scrub func(string) string) Info {
	e.mu.Lock()
	defer e.mu.Unlock()
	expose := e.rec.Expose
	if expose == "" {
		expose = "on_demand"
	}
	return Info{Alias: e.rec.Alias, InstanceID: e.rec.InstanceID, CapabilityID: e.rec.CapabilityID, Transport: e.rec.Transport, Status: e.state, Reason: scrub(e.reason), Exposure: expose, ToolCount: len(e.tools), RunID: e.runID, CreatedAt: e.rec.CreatedAt}
}

// start izleme goroutine'ini başlatır; girdi durdurulmuşsa başlatmaz ve false döner.
func (e *entry) start(first chan<- Outcome) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.stopped || e.running {
		return false
	}
	ctx, cancel := context.WithCancel(context.Background())
	e.cancel, e.done, e.running = cancel, make(chan struct{}), true
	go e.supervise(ctx, first)
	return true
}

// stop girdiyi kalıcı olarak durdurur: izleme goroutine'i iptal edilir ve bağlantının kapanması (sınırlı süre) beklenir. Hiç başlamamış bir girdide sonradan start da başlamaz.
func (e *entry) stop(timeout time.Duration) {
	e.mu.Lock()
	already := e.stopped
	e.stopped = true
	cancel, done := e.cancel, e.done
	if !already {
		close(e.stopCh)
	}
	e.mu.Unlock()
	if cancel != nil {
		cancel()
		select {
		case <-done:
		case <-time.After(timeout + time.Second):
		}
	}
	e.mu.Lock()
	e.state, e.sess, e.runID = stateStopped, nil, ""
	e.mu.Unlock()
}

// backoff n. ardışık başarısızlıktan sonraki bekleme süresidir (listenin son adımı tavandır).
func (e *entry) backoff(attempt int) time.Duration {
	steps := e.m.cfg.Backoff
	if attempt >= len(steps) {
		attempt = len(steps) - 1
	}
	return steps[attempt]
}

// failure bir başarısızlığı (bağlanamadı ya da çöktü) pencereye ekler; pencerede limit dolduysa true döner.
func (e *entry) failure() bool {
	now := e.m.cfg.Now()
	e.mu.Lock()
	defer e.mu.Unlock()
	kept := e.crashes[:0]
	for _, at := range e.crashes {
		if now.Sub(at) < e.m.cfg.CrashWindow {
			kept = append(kept, at)
		}
	}
	e.crashes = append(kept, now)
	return len(e.crashes) >= e.m.cfg.CrashLimit
}

func sleep(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// supervise bağlanma, denetim, çökmeyi bekleme ve geri çekilmeli yeniden başlatma döngüsüdür. first doluysa (kurulum) ilk sonuç oraya yazılır ve bağlanamazsa döngü tekrar denemeden biter.
func (e *entry) supervise(ctx context.Context, first chan<- Outcome) {
	defer func() {
		e.mu.Lock()
		e.running = false
		e.mu.Unlock()
		close(e.done)
	}()
	attempt := 0
	needChecks := true
	firstRun := true
	for {
		if ctx.Err() != nil {
			return
		}
		if firstRun {
			e.setState(stateConnecting, "")
		} else {
			e.setState(stateRestarting, e.currentReason())
		}
		c, err := e.dial(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			reason := e.m.cfg.Scrub(e.redact(err.Error()))
			var permanent *permanentError
			if errors.As(err, &permanent) {
				// Yeniden denemenin anlamı yok (ör. örnek klasörü değişti): durur, örnek "failed" olur.
				e.setState(stateStopped, reason)
				if first != nil {
					first <- Outcome{Status: domain.PackageFailed, Reason: reason}
				} else if e.m.cfg.OnStatus != nil {
					e.m.cfg.OnStatus(e.rec.InstanceID, domain.PackageFailed, reason)
				}
				return
			}
			if first != nil {
				e.setState(stateStopped, reason)
				first <- Outcome{Status: domain.PackageFailed, Reason: reason}
				return
			}
			if e.failure() {
				if !e.disable(ctx, reason) {
					return
				}
				attempt, needChecks, firstRun = 0, true, true
				continue
			}
			e.setState(stateRestarting, reason)
			if !sleep(ctx, e.backoff(attempt)) {
				return
			}
			attempt++
			firstRun = false
			continue
		}
		firstRun = false
		started := e.m.cfg.Now()
		if needChecks {
			e.setState(stateChecking, "")
			outcome := e.runChecks(ctx, c)
			needChecks = false
			if outcome.Status == domain.PackageNotReady {
				e.setState(stateNotReady, outcome.Reason)
			} else {
				e.setState(stateReady, e.noteText())
			}
			if first != nil {
				first <- outcome
				first = nil
			} else if e.m.cfg.OnStatus != nil {
				e.m.cfg.OnStatus(e.rec.InstanceID, outcome.Status, outcome.Reason)
			}
		} else {
			e.setState(stateReady, e.noteText())
		}
		select {
		case <-c.closed:
		case <-ctx.Done():
			e.detach(c)
			return
		}
		cause := "bağlantı koptu"
		if health, _ := c.health.Load().(string); health != "" {
			cause = health
		} else if c.err != nil {
			cause = "bağlantı koptu: " + c.err.Error()
		}
		e.detach(c)
		if ctx.Err() != nil {
			return
		}
		if e.m.cfg.Now().Sub(started) >= e.m.cfg.StableAfter {
			attempt = 0
		}
		reason := e.m.cfg.Scrub(e.redact(cause))
		if e.failure() {
			if !e.disable(ctx, reason) {
				return
			}
			attempt, needChecks, firstRun = 0, true, true
			continue
		}
		e.setState(stateRestarting, reason)
		if !sleep(ctx, e.backoff(attempt)) {
			return
		}
		attempt++
	}
}

func (e *entry) currentReason() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.reason
}

// disable bağlayıcıyı devre dışı bırakır ve panelden etkinleştirilene dek bekler; etkinleştirilirse true (sayaç sıfırlanmış), bağlam biterse false döner.
func (e *entry) disable(ctx context.Context, last string) bool {
	reason := "art arda çöktü: " + last
	e.setState(stateDisabled, reason)
	if e.m.cfg.OnStatus != nil {
		e.m.cfg.OnStatus(e.rec.InstanceID, domain.PackageDisabled, reason)
	}
	select {
	case <-e.enable:
		e.mu.Lock()
		e.crashes = nil
		e.mu.Unlock()
		return true
	case <-ctx.Done():
		return false
	}
}

// detach bağlantıyı bırakır (oturum ve süreç kapanır); araç önbelleği çağrı hızlı reddedilsin ve çözümleme sürsün diye korunur.
func (e *entry) detach(c *conn) {
	e.mu.Lock()
	if e.sess == c.sess {
		e.sess, e.runID = nil, ""
	}
	e.mu.Unlock()
	c.close(e.m.cfg.StopTimeout)
}

// runChecks bildirimdeki denetimleri aynı çağrı yolundan koşar: expect ok ise hata ve isError olmamalı, expect error ise isError olmalı.
func (e *entry) runChecks(ctx context.Context, c *conn) Outcome {
	if len(e.rec.Checks) == 0 {
		return Outcome{Status: domain.PackageReady}
	}
	values, _, err := e.m.cfg.Values(ctx, e.rec.InstanceID)
	if err != nil {
		return Outcome{Status: domain.PackageNotReady, Reason: "denetim parametreleri okunamadı"}
	}
	for _, check := range e.rec.Checks {
		fail := func(detail string) Outcome {
			return Outcome{Status: domain.PackageNotReady, Reason: e.m.cfg.Scrub(e.redact(fmt.Sprintf("denetim başarısız: %s: %s", check.Tool, detail)))}
		}
		e.mu.Lock()
		known := e.serverNm[check.Tool]
		e.mu.Unlock()
		if !known {
			return fail("araç bağlayıcıda yok")
		}
		resolved, err := ResolveStoredAny(check.Args, values)
		if err != nil {
			return fail(err.Error())
		}
		args, _ := resolved.(map[string]any)
		result, err := e.m.invoke(ctx, e, check.Tool, false, check.Tool, args, "check")
		if ctx.Err() != nil {
			return Outcome{Status: domain.PackageFailed, Reason: "iptal edildi"}
		}
		expectError := check.Expect == "error"
		switch {
		case err != nil && !expectError:
			return fail(err.Error())
		case err != nil && expectError:
			return fail("taşıma hatası: " + err.Error())
		case result.IsError && !expectError:
			return fail("araç hata döndü: " + resultText(result))
		case !result.IsError && expectError:
			return fail("hata bekleniyordu, araç başarılı döndü")
		}
	}
	return Outcome{Status: domain.PackageReady}
}

// resultText bir sonucun ilk metin içeriğini kısaltarak verir.
func resultText(result *mcp.CallToolResult) string {
	for _, content := range result.Content {
		if text, ok := content.(*mcp.TextContent); ok {
			t := strings.TrimSpace(text.Text)
			if len(t) > 200 {
				t = t[:200] + "…"
			}
			return t
		}
	}
	return "(metin yok)"
}

// attach oturumu ve araç listesini girdiye işler. Gösterilen adlar izin süzgecinden geçen araçlar için üretilir.
func (e *entry) attach(sess *mcp.ClientSession, proc *StdioProc, listed listing) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.sess = sess
	if proc != nil {
		e.runID = proc.RunID
	}
	e.setTools(listed)
	e.m.notify()
}

// setTools araç önbelleğini yeniler (e.mu tutulurken çağrılır).
func (e *entry) setTools(listed listing) {
	e.tools = nil
	e.byName = map[string]*tool{}
	e.serverNm = map[string]bool{}
	e.note = strings.Join(listed.notes, "; ")
	used := map[string]bool{}
	for _, item := range listed.tools {
		e.serverNm[item.Name] = true
		if !allowed(e.rec.Allow, item.Name) {
			continue
		}
		exposed := ExposedName(e.rec.Alias, item.Name, func(name string) bool { return used[name] })
		used[exposed] = true
		t := &tool{real: item.Name, exposed: exposed, description: item.Description, schema: item.InputSchema, write: matchesAny(e.rec.Writes, item.Name)}
		e.tools = append(e.tools, t)
		e.byName[exposed] = t
	}
	if e.state == stateReady {
		e.reason = e.note
	}
}

// noteText araç listesi sınırlarının kaydıdır (boş olabilir).
func (e *entry) noteText() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.note
}

// requestRefresh tools/list_changed bildirimini işler: tek uçuşlu ve 1 sn'lik gecikmeli (debounce). Bildirim seli en çok bir yenileme goroutine'i ve ardışık tek tools/list isteği açar.
func (e *entry) requestRefresh(sess *mcp.ClientSession) {
	e.mu.Lock()
	e.refreshSess = sess
	if e.refreshing {
		e.refreshAgain = true
		e.mu.Unlock()
		return
	}
	e.refreshing = true
	e.mu.Unlock()
	go e.refreshLoop()
}

func (e *entry) refreshLoop() {
	for {
		select {
		case <-time.After(e.m.cfg.RefreshDebounce):
		case <-e.stopCh:
			e.mu.Lock()
			e.refreshing = false
			e.mu.Unlock()
			return
		}
		e.mu.Lock()
		sess := e.refreshSess
		e.refreshAgain = false
		e.mu.Unlock()
		e.refresh(sess)
		e.mu.Lock()
		if !e.refreshAgain {
			e.refreshing = false
			e.mu.Unlock()
			return
		}
		e.mu.Unlock()
	}
}

// refresh araç listesini yeniden okur.
func (e *entry) refresh(sess *mcp.ClientSession) {
	ctx, cancel := context.WithTimeout(context.Background(), e.m.cfg.ConnectTimeout)
	defer cancel()
	listed, err := e.listTools(ctx, sess)
	if err != nil {
		return
	}
	e.mu.Lock()
	changed := e.sess == sess
	if changed {
		e.setTools(listed)
	}
	e.mu.Unlock()
	if changed {
		e.m.notify()
	}
}

// listing tools/list sonucudur: sınırlardan geçmiş araçlar ve atılan/kesilen şeylerin notları.
type listing struct {
	tools []*mcp.Tool
	notes []string
}

// maxNotes bir listelemede ayrı ayrı yazılan not sayısıdır; fazlası "(+N not daha)" olarak özetlenir (kötü niyetli sunucu nedeni şişiremesin).
const maxNotes = 5

// maxToolNameLen gerçek araç adı için üst sınırdır; daha uzun adlı araç atılır.
const maxToolNameLen = 128

// listTools araçları sayfa sayfa okur: en çok MaxPages sayfa ve MaxTools araç; açıklama DescriptionBytes'a kısaltılır; adı 128 karakteri ya da giriş şeması SchemaBytes'ı aşan araç atılır
// (notta adı geçer, uzun adlar kısaltılarak).
func (e *entry) listTools(ctx context.Context, sess *mcp.ClientSession) (listing, error) {
	limits := e.m.cfg.Limits
	var out listing
	extraNotes := 0
	note := func(text string) {
		if len(out.notes) < maxNotes {
			out.notes = append(out.notes, text)
		} else {
			extraNotes++
		}
	}
	finish := func() listing {
		if extraNotes > 0 {
			out.notes = append(out.notes, fmt.Sprintf("(+%d not daha)", extraNotes))
		}
		return out
	}
	cursor := ""
	for page := 0; ; page++ {
		if page >= limits.MaxPages {
			note(fmt.Sprintf("araç listesi %d sayfada kesildi", limits.MaxPages))
			break
		}
		result, err := sess.ListTools(ctx, &mcp.ListToolsParams{Cursor: cursor})
		if err != nil {
			return out, err
		}
		for _, item := range result.Tools {
			if len(out.tools) >= limits.MaxTools {
				note(fmt.Sprintf("araç listesi %d araçta kesildi", limits.MaxTools))
				return finish(), nil
			}
			if len(item.Name) > maxToolNameLen {
				note(fmt.Sprintf("%s aracı atıldı (ad %d karakteri aşıyor)", truncateText(item.Name, 24), maxToolNameLen))
				continue
			}
			if encoded, marshalErr := json.Marshal(item.InputSchema); marshalErr != nil || len(encoded) > limits.SchemaBytes {
				note(fmt.Sprintf("%s aracı atıldı (giriş şeması %d KiB sınırını aşıyor)", item.Name, limits.SchemaBytes>>10))
				continue
			}
			// Bütün bağlayıcılar için: açıklama ve şema içindeki her description görünmez/denetim karakterlerinden arındırılır (kırpmadan ÖNCE: gizli karakterlerle bayt sınırı atlatılmasın).
			item.Description = truncateText(sanitizeText(item.Description), limits.DescriptionBytes)
			item.InputSchema = sanitizeSchema(item.InputSchema)
			out.tools = append(out.tools, item)
		}
		if result.NextCursor == "" {
			break
		}
		cursor = result.NextCursor
	}
	return finish(), nil
}

// dial bir bağlantı kurar: örnek klasörünü onaylanan özetle karşılaştırır, gizli değerleri .env'den okur, taşımayı açar, initialize ve tools/list yapar.
func (e *entry) dial(ctx context.Context) (*conn, error) {
	// Her bağlanmada (ilk, yeniden başlatma, açılış, etkinleştirme): klasör onaydan sonra değiştiyse hiçbir şey çalıştırılmaz ve geri çekilme döngüsü denemez.
	if verify := e.m.cfg.Verify; verify != nil {
		if err := verify(ctx, e.rec.InstanceID); err != nil {
			var permanent *permanentError
			if errors.As(err, &permanent) {
				return nil, err
			}
			// Kalıcı olmayan doğrulama hatası (ör. geçici okuma hatası) normal geri çekilme yolundan geçer.
			return nil, fmt.Errorf("örnek klasörü doğrulanamadı: %v", err)
		}
	}
	values, secrets, err := e.m.cfg.Values(ctx, e.rec.InstanceID)
	if err != nil {
		return nil, fmt.Errorf("parametre değerleri okunamadı: %v", err)
	}
	e.mu.Lock()
	e.secrets = secrets
	e.mu.Unlock()
	client := mcp.NewClient(&mcp.Implementation{Name: "agentshell", Version: e.m.cfg.Version}, &mcp.ClientOptions{
		ToolListChangedHandler: func(_ context.Context, req *mcp.ToolListChangedRequest) {
			if sess, ok := req.GetSession().(*mcp.ClientSession); ok {
				e.requestRefresh(sess)
			}
		},
	})
	connectCtx, cancel := context.WithTimeout(ctx, e.m.cfg.ConnectTimeout)
	defer cancel()
	var (
		transport mcp.Transport
		proc      *StdioProc
		httpc     *http.Client
	)
	stopProc := func() {
		if proc != nil {
			if proc.Stdin != nil {
				_ = proc.Stdin.Close()
			}
			if proc.Stdout != nil {
				_ = proc.Stdout.Close()
			}
			if proc.Stop != nil {
				stopCtx, stopCancel := context.WithTimeout(context.Background(), e.m.cfg.StopTimeout)
				proc.Stop(stopCtx)
				stopCancel()
			}
		}
	}
	switch e.rec.Transport {
	case "stdio":
		spec, specErr := e.stdioSpec(values)
		if specErr != nil {
			return nil, specErr
		}
		proc, err = e.m.cfg.Launcher.StartStdio(ctx, spec)
		if err != nil {
			return nil, fmt.Errorf("süreç başlatılamadı: %v", err)
		}
		transport = &mcp.IOTransport{Reader: &valueLimitReader{ReadCloser: proc.Stdout, max: e.m.cfg.Limits.MessageBytes}, Writer: proc.Stdin}
	case "http":
		headers, hdrErr := resolveHeaders(e.rec.Headers, values)
		if hdrErr != nil {
			return nil, hdrErr
		}
		for name := range headers {
			if !validHeaderName(name) {
				return nil, fmt.Errorf("geçersiz başlık adı: %q", name)
			}
		}
		httpc = newHTTPClient(headers, e.m.cfg.Limits.MessageBytes)
		transport = &mcp.StreamableClientTransport{Endpoint: e.rec.URL, HTTPClient: httpc} // adres onayda tam çözülmüştür (gizli başvuru içeremez)
	default:
		return nil, fmt.Errorf("bilinmeyen taşıma: %q", e.rec.Transport)
	}
	sess, err := client.Connect(connectCtx, transport, nil)
	if err != nil {
		stopProc()
		return nil, e.connectError(ctx, err, proc != nil, httpc)
	}
	listed, err := e.listTools(connectCtx, sess)
	if err != nil {
		_ = sess.Close()
		stopProc()
		return nil, fmt.Errorf("araç listesi alınamadı: %v", err)
	}
	c := &conn{sess: sess, proc: proc, closed: make(chan struct{}), secrets: secrets}
	go func() {
		c.err = sess.Wait()
		close(c.closed)
	}()
	if httpc != nil {
		go e.ping(c)
	}
	e.attach(sess, proc, listed)
	return c, nil
}

// ping http bağlantısının sağlığını izler: her PingInterval'de MCP ping; art arda iki başarısızlık oturumu kapatır (normal yeniden bağlanma yolu devreye girer).
func (e *entry) ping(c *conn) {
	interval := e.m.cfg.PingInterval
	failures := 0
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-c.closed:
			return
		case <-ticker.C:
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		err := c.sess.Ping(ctx, nil)
		cancel()
		if err == nil {
			failures = 0
			continue
		}
		failures++
		if failures >= 2 {
			c.health.Store("sağlık denetimi başarısız (art arda 2 ping yanıtsız)")
			_ = c.sess.Close()
			return
		}
	}
}

// connectError bağlanma hatasını okunur bir nedene çevirir; http sunucusu yalnız eski SSE taşımasını konuşuyorsa bunu açıkça söyler.
func (e *entry) connectError(ctx context.Context, err error, stdio bool, httpc *http.Client) error {
	if stdio {
		return fmt.Errorf("süreç MCP oturumu açamadı (ayrıntı için Active Runs günlüğüne bak): %v", err)
	}
	if looksSSEOnly(ctx, httpc, e.rec.URL) {
		return errors.New("sunucu yalnız eski SSE taşımasını sunuyor; AgentShell streamable HTTP ister (v1'de SSE-only desteklenmez)")
	}
	return fmt.Errorf("sunucuya bağlanılamadı: %v", err)
}

func (e *entry) stdioSpec(values map[string]string) (StdioSpec, error) {
	spec := StdioSpec{Label: "connector " + e.rec.Alias, Command: e.rec.Command, Args: e.rec.Args, Dir: e.rec.Dir, Env: map[string]string{}, SecretEnv: map[string]string{}, Test: e.rec.Test}
	// Ayrılmış komut her bağlantıda bu ikilinin yoluna çözülür; yalnız izinli gizli alt komutla ve ortam değişkeni olmadan (kayıt başka yolla yazılsa bile başka bir şey çalışmaz).
	if e.rec.Command == domain.SelfCommand {
		if !domain.SelfArgsAllowed(e.rec.Args) || len(e.rec.Env) > 0 {
			return spec, fmt.Errorf("%q yalnız izinli gizli alt komutlarla ve ortam değişkeni olmadan çalıştırılabilir", domain.SelfCommand)
		}
		self, err := os.Executable()
		if err != nil {
			return spec, fmt.Errorf("agentshell ikilisinin yolu bulunamadı: %v", err)
		}
		spec.Command = self
	}
	for name, template := range e.rec.Env {
		resolved, err := ResolveStored(template, values)
		if err != nil {
			return spec, err
		}
		if hasSecretRef(template) {
			spec.SecretEnv[name] = resolved
		} else {
			spec.Env[name] = resolved
		}
	}
	return spec, nil
}

// hasSecretRef saklanan şablonda ${AD} başvurusu olup olmadığını söyler ("$$" kaçışları sayılmaz).
func hasSecretRef(template string) bool {
	for i := 0; i+1 < len(template); i++ {
		if template[i] != '$' {
			continue
		}
		if template[i+1] == '$' {
			i++
			continue
		}
		if template[i+1] == '{' {
			return true
		}
	}
	return false
}

func resolveMap(templates map[string]string, values map[string]string) (map[string]string, error) {
	out := make(map[string]string, len(templates))
	for name, template := range templates {
		resolved, err := ResolveStored(template, values)
		if err != nil {
			return nil, err
		}
		out[name] = resolved
	}
	return out, nil
}

// resolveHeaders başlık değerlerini çözer ve baştaki/sondaki boşlukları atar: "${AUTH_SCHEME} ${TOKEN}" gibi bir şablon şema boşken " <gizli>" üretir; HTTP başlık değeri boşlukla başlamaz.
func resolveHeaders(templates map[string]string, values map[string]string) (map[string]string, error) {
	out, err := resolveMap(templates, values)
	for name, value := range out {
		out[name] = strings.TrimSpace(value)
	}
	return out, err
}

func validHeaderName(name string) bool {
	if name == "" {
		return false
	}
	for _, c := range name {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("!#$%&'*+-.^_`|~", c)) {
			return false
		}
	}
	return true
}

// looksSSEOnly bağlanamayan bir adresin eski (yalnız SSE) taşımayı konuşup konuşmadığını anlar: initialize POST'u 404/405/410/501 döner VE GET text/event-stream açar.
// (Streamable HTTP sunucusu da GET'e event-stream verebilir; tek başına GET kanıt değildir.)
func looksSSEOnly(ctx context.Context, client *http.Client, url string) bool {
	if url == "" || client == nil {
		return false
	}
	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	post, err := http.NewRequestWithContext(probeCtx, http.MethodPost, url, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"agentshell-probe","version":"0"}}}`))
	if err != nil {
		return false
	}
	post.Header.Set("Content-Type", "application/json")
	post.Header.Set("Accept", "application/json, text/event-stream")
	resp, err := client.Do(post)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusGone, http.StatusNotImplemented:
	default:
		return false
	}
	get, err := http.NewRequestWithContext(probeCtx, http.MethodGet, url, nil)
	if err != nil {
		return false
	}
	get.Header.Set("Accept", "text/event-stream")
	resp, err = client.Do(get)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream")
}
