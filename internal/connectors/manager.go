package connectors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/store"
)

// Bağlayıcı durumları (entry.state). Çağrılar yalnız "ready" iken yapılır; diğerlerinde hızlıca Türkçe bir hatayla reddedilir.
const (
	stateConnecting = "connecting" // ilk bağlantı kuruluyor
	stateChecking   = "checking"   // bağlandı, bildirimdeki denetimler koşuyor
	stateReady      = "ready"
	stateNotReady   = "not_ready" // bağlı ama denetimler geçmedi
	stateRestarting = "restarting"
	stateDisabled   = "disabled" // art arda çöktü; panelden etkinleştirilir
	stateStopped    = "stopped"  // bağlanamadı ya da kaldırıldı; kendiliğinden yeniden denenmez
)

var stateLabel = map[string]string{
	stateConnecting: "bağlanıyor", stateChecking: "denetleniyor", stateReady: "hazır", stateNotReady: "hazır değil",
	stateRestarting: "yeniden başlatılıyor", stateDisabled: "devre dışı", stateStopped: "durduruldu",
}

// Hatalar. API katmanı bunları durum koduna çevirir: bilinmeyen araç 404, hazır olmayan bağlayıcı 409, zaman aşımı 504.
var (
	ErrUnknownTool = errors.New("bilinmeyen araç")
	ErrNotDisabled = errors.New("bağlayıcı devre dışı değil")
	// ErrUnknownConnector takma adı olan bir bağlayıcı yok.
	ErrUnknownConnector = errors.New("bilinmeyen bağlayıcı")
)

// Permanent bir hatayı kalıcı işaretler: bağlanma bunu aldığında geri çekilme döngüsü yeniden denemez, bağlayıcı durur ve örnek "failed" olur (ör. paket klasörü değişti).
// İşaretsiz hata (geçici okuma hatası gibi) normal geri çekilmeye girer.
func Permanent(err error) error { return &permanentError{err: err} }

// NotReadyError bağlayıcı çağrıyı kabul edemeyecek durumdayken döner.
type NotReadyError struct{ Alias, State, Reason string }

func (e *NotReadyError) Error() string {
	text := fmt.Sprintf("bağlayıcı %q şu an hazır değil (%s)", e.Alias, stateLabel[e.State])
	if e.Reason != "" {
		text += ": " + e.Reason
	}
	return text
}

// TimeoutError araç çağrısı süresi içinde yanıt vermediğinde döner.
type TimeoutError struct {
	Tool    string
	Timeout time.Duration
}

func (e *TimeoutError) Error() string {
	return fmt.Sprintf("%s aracı %d sn içinde yanıt vermedi", e.Tool, int(e.Timeout.Seconds()))
}

// CallError bağlayıcıya ulaşan ama taşıma düzeyinde başarısız olan çağrıdır (süreç koptu, bağlantı kapandı).
type CallError struct{ Alias, Message string }

func (e *CallError) Error() string {
	return fmt.Sprintf("bağlayıcı %q çağrıyı tamamlayamadı: %s", e.Alias, e.Message)
}

// Repo bağlayıcı kayıtlarının deposudur (*store.Store uygular).
type Repo interface {
	Connector(ctx context.Context, id string) (domain.Connector, error)
	Connectors(ctx context.Context) ([]domain.Connector, error)
	SaveConnector(ctx context.Context, v *domain.Connector) error
	DeleteConnector(ctx context.Context, id string) error
}

// StdioSpec bir stdio bağlayıcı sürecinin tarifidir. Env gizli değer taşımayan, SecretEnv gizli parametre içeren ortam değerleridir (Run kaydına yazılmaz).
type StdioSpec struct {
	Label     string
	Command   string
	Args      []string
	Dir       string
	Env       map[string]string
	SecretEnv map[string]string
	// Test deneme kurulumunun (package_test) bağlayıcısıdır: süreç Run'ı Test işaretiyle oluşturulur.
	Test bool
}

// StdioProc çalışan bir stdio sürecidir: Stdin ve Stdout JSON-RPC kanalıdır (günlüğe yazılmaz). Stop süreci durdurur ve çıkmasını (sınırlı süre) bekler.
type StdioProc struct {
	RunID  string
	Stdin  io.WriteCloser
	Stdout io.ReadCloser
	Stop   func(ctx context.Context)
}

// Launcher stdio sürecini görünür bir Run (kind "connector") olarak başlatır (gerçeği httpapi'de, testlerde sahtesi).
type Launcher interface {
	StartStdio(ctx context.Context, spec StdioSpec) (*StdioProc, error)
}

// CallInfo bir çağrının çözülmüş hâlidir. Hook'a verilir.
type CallInfo struct {
	Alias      string
	InstanceID string
	// ConnectorID bağlayıcı kaydının kimliğidir (çağrı geçmişi buna bağlıdır: aynı takma adla yeniden kurulum temiz başlar).
	ConnectorID string
	Exposed     string
	Tool        string // bağlayıcının gerçek araç adı
	Write       bool   // bildirimde tools.writes ile işaretli
	// Arguments MASKELENMİŞ bir kopyadır (bilinen gizli değerler "•••"); gerçek çağrı özgün argümanlarla yapılır.
	Arguments map[string]any
	// ArgBytes GERÇEK argümanların JSON boyutudur (özet bunu "arg_bytes" olarak gösterir).
	ArgBytes int
	// Full GERÇEK argümanlardır ve YALNIZ kancaya (onay) verilir; gözlemciye boştur. Hiçbir yere maskesiz yazılmamalı ya da gösterilmemelidir.
	Full map[string]any
	// Source çağrının nereden geldiği: "agent" (çağrı ucu) ya da "check" (bildirim denetimi).
	Source string
}

// Hook çağrı yolundaki TEK kancadır: çözümlemeden sonra, çağrıdan önce çalışır; hata dönerse çağrı yapılmaz. M2.3 olayları ve yazma onayını buraya bağlar; şimdi boştur.
type Hook func(ctx context.Context, call CallInfo) error

// Config yöneticinin bağımlılıklarıdır.
type Config struct {
	Repo Repo
	// Values örneğin parametre değerlerini (gizliler dahil) .env'den okur; ikinci sonuç gizli olanların değerleridir (hata ve çıktılarda maskelemek için).
	Values   func(ctx context.Context, instanceID string) (map[string]string, []string, error)
	Launcher Launcher
	// Scrub ajanlara dönen metinlerden sunucu yollarını siler.
	Scrub func(string) string
	// OnStatus bağlayıcı kendiliğinden bir örnek durumu belirlediğinde çağrılır (açılışta denetim sonucu, art arda çökme, yeniden etkinleştirme).
	OnStatus func(instanceID, status, reason string)
	// InstanceState açılışta bir bağlayıcının örneğinin durumunu ve nedenini verir (ok false: örnek yok, bağlayıcı atlanır). ready ve not_ready yeniden bağlanır; disabled ve failed
	// kapalı girdi olarak listelenir (Enable ile açılabilir).
	InstanceState func(ctx context.Context, instanceID string) (status, reason string, ok bool)
	// Verify her bağlanmadan önce örnek klasörünü onaylanan özetle karşılaştırır (hata kalıcıdır: yeniden denenmez).
	Verify  func(ctx context.Context, instanceID string) error
	Version string
	// Aşağıdakiler varsayılanları bildirimdeki değerlerdir; testler kısaltır.
	Backoff        []time.Duration // 1, 2, 4, 8, 16, 30 sn (son adım tavan)
	CrashLimit     int             // 5
	CrashWindow    time.Duration   // 10 dk
	StableAfter    time.Duration   // bu kadar ayakta kalan bağlantı geri çekilme sayacını sıfırlar
	CallTimeout    time.Duration   // 60 sn
	ConnectTimeout time.Duration   // initialize + tools/list için 30 sn
	StopTimeout    time.Duration   // kapanışta tüm bağlayıcılar için toplam bekleme
	// OnChange bir bağlayıcının durumu, araç önbelleği ya da gösterimi değiştiğinde (kurulum, kaldırma, etkinleştirme dahil) çağrılır; olaylar birleştirilir (art arda değişiklik tek çağrı
	// olabilir) ve çağrı hiçbir kilit altında yapılmaz. Daemon bunu `connectors_changed` olayı olarak yayınlar.
	OnChange func()
	// RefreshDebounce list_changed yenilemesinin gecikmesi (1 sn); PingInterval http sağlık denetimi aralığı (60 sn); Limits kötü niyetli sunucu sınırları.
	RefreshDebounce time.Duration
	PingInterval    time.Duration
	Limits          Limits
	Now             func() time.Time
}

// Outcome ilk bağlantının sonucudur; Status örnek durumlarıyla aynıdır (ready, not_ready, failed).
type Outcome struct {
	Status string
	Reason string
}

// Manager daemon'daki bütün bağlayıcıların sahibidir.
type Manager struct {
	cfg      Config
	hook     Hook
	observer Observer

	// version her değişiklikte artar (GET /api/connectors döner): olayı kaçıran köprü sürüm farkından listesinin eskidiğini anlar.
	version atomic.Uint64
	// changed değişiklik bildirimlerini birleştirir (kapasite 1); notifier goroutine'i OnChange'i çağırır.
	changed  chan struct{}
	quit     chan struct{}
	quitOnce sync.Once

	createMu sync.Mutex
	mu       sync.Mutex
	entries  map[string]*entry
	closed   bool
}

// NewManager bir yönetici kurur; hiçbir bağlayıcıyı başlatmaz (Resume ya da Connect başlatır).
func NewManager(cfg Config) *Manager {
	if len(cfg.Backoff) == 0 {
		cfg.Backoff = []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 30 * time.Second}
	}
	if cfg.CrashLimit <= 0 {
		cfg.CrashLimit = 5
	}
	if cfg.CrashWindow <= 0 {
		cfg.CrashWindow = 10 * time.Minute
	}
	if cfg.StableAfter <= 0 {
		cfg.StableAfter = time.Minute
	}
	if cfg.CallTimeout <= 0 {
		cfg.CallTimeout = 60 * time.Second
	}
	if cfg.ConnectTimeout <= 0 {
		cfg.ConnectTimeout = 30 * time.Second
	}
	if cfg.StopTimeout <= 0 {
		cfg.StopTimeout = 6 * time.Second
	}
	if cfg.RefreshDebounce <= 0 {
		cfg.RefreshDebounce = time.Second
	}
	if cfg.PingInterval <= 0 {
		cfg.PingInterval = time.Minute
	}
	cfg.Limits = cfg.Limits.withDefaults()
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Scrub == nil {
		cfg.Scrub = func(s string) string { return s }
	}
	if cfg.Version == "" {
		cfg.Version = "dev"
	}
	m := &Manager{cfg: cfg, entries: map[string]*entry{}, changed: make(chan struct{}, 1), quit: make(chan struct{})}
	if cfg.OnChange != nil {
		go m.notifier()
	}
	return m
}

// Version bağlayıcı kümesinin değişiklik sayacıdır (durum, araç önbelleği, gösterim, kurulum ve kaldırma her biri artırır).
func (m *Manager) Version() uint64 { return m.version.Load() }

// notify bir değişikliği bildirir (engellemez; bekleyen bildirim varsa birleşir).
func (m *Manager) notify() {
	m.version.Add(1)
	select {
	case m.changed <- struct{}{}:
	default:
	}
}

func (m *Manager) notifier() {
	for {
		select {
		case <-m.changed:
			m.cfg.OnChange()
		case <-m.quit:
			return
		}
	}
}

// SetCallTimeout araç çağrısı zaman aşımını değiştirir (varsayılan 60 sn; testler kısaltır).
func (m *Manager) SetCallTimeout(d time.Duration) {
	m.mu.Lock()
	m.cfg.CallTimeout = d
	m.mu.Unlock()
}

// SetHook çağrı kancasını bağlar (M2.3). Çağrı yolunda tek kanca vardır.
func (m *Manager) SetHook(h Hook) {
	m.mu.Lock()
	m.hook = h
	m.mu.Unlock()
}

func (m *Manager) getHook() Hook {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.hook
}

// Create bir bağlayıcı kaydı oluşturur: takma adı belirler (yetenek kimliği, doluysa kısa kimlik eki) ve kaydeder. Bağlanmaz.
func (m *Manager) Create(ctx context.Context, rec domain.Connector, shortID string) (domain.Connector, error) {
	m.createMu.Lock()
	defer m.createMu.Unlock()
	existing, err := m.cfg.Repo.Connectors(ctx)
	if err != nil {
		return rec, err
	}
	taken := map[string]bool{}
	for _, item := range existing {
		taken[item.Alias] = true
	}
	rec.Alias = AssignAlias(rec.CapabilityID, shortID, func(alias string) bool { return taken[alias] })
	if rec.CreatedAt.IsZero() {
		rec.CreatedAt = m.cfg.Now().UTC()
	}
	err = m.cfg.Repo.SaveConnector(ctx, &rec)
	m.notify()
	return rec, err
}

// Update kaydın yapılandırmasını yeniler (takma ad ve örnek aynı kalır); bağlantıyı değiştirmez (Connect yeniden bağlar).
func (m *Manager) Update(ctx context.Context, id string, rec domain.Connector) error {
	current, err := m.cfg.Repo.Connector(ctx, id)
	if err != nil {
		return err
	}
	rec.ID, rec.InstanceID, rec.CapabilityID, rec.Alias, rec.CreatedAt = current.ID, current.InstanceID, current.CapabilityID, current.Alias, current.CreatedAt
	err = m.cfg.Repo.SaveConnector(ctx, &rec)
	m.notify() // gösterim (expose) değişmiş olabilir
	return err
}

// Delete bağlayıcıyı durdurur (süreç ve oturum kapanır) ve kaydını siler. Olmayan kayıt hata değildir.
func (m *Manager) Delete(ctx context.Context, id string) error {
	m.mu.Lock()
	e := m.entries[id]
	delete(m.entries, id)
	m.mu.Unlock()
	if e != nil {
		e.stop(m.cfg.StopTimeout)
	}
	err := m.cfg.Repo.DeleteConnector(ctx, id)
	m.notify()
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	return err
}

// Connect kayıtlı bağlayıcıyı (yeniden) bağlar ve ilk sonucu bekler: initialize, tools/list ve bildirimdeki denetimler. Başarılı bağlantı izlenmeye devam eder (çökerse yeniden başlatılır);
// bağlanamazsa tekrar denenmez ("failed"). Girdi bu sırada durdurulursa (kaldırma, kapanış, yer değiştirme) bağlam bitmeden döner.
func (m *Manager) Connect(ctx context.Context, id string) Outcome {
	rec, err := m.cfg.Repo.Connector(ctx, id)
	if err != nil {
		return Outcome{Status: domain.PackageFailed, Reason: "bağlayıcı kaydı okunamadı"}
	}
	e, ok := m.replaceEntry(rec)
	if !ok {
		return Outcome{Status: domain.PackageFailed, Reason: "sunucu kapanıyor"}
	}
	first := make(chan Outcome, 1)
	if !e.start(first) {
		return Outcome{Status: domain.PackageFailed, Reason: "bağlayıcı durduruldu"}
	}
	select {
	case outcome := <-first:
		return outcome
	case <-e.stopCh:
		select {
		case outcome := <-first:
			return outcome
		default:
		}
		return Outcome{Status: domain.PackageFailed, Reason: "bağlayıcı durduruldu"}
	case <-ctx.Done():
		e.stop(m.cfg.StopTimeout)
		return Outcome{Status: domain.PackageFailed, Reason: "iptal edildi"}
	}
}

// replaceEntry kayıt için yeni bir giriş açar; varsa eskisi önce durdurulur.
func (m *Manager) replaceEntry(rec domain.Connector) (*entry, bool) {
	e := newEntry(m, rec)
	return e, m.install(rec.ID, e)
}

// install girdiyi haritaya koyar (eskisini durdurarak); kapanmışsa false.
func (m *Manager) install(id string, e *entry) bool {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return false
	}
	old := m.entries[id]
	m.entries[id] = e
	m.mu.Unlock()
	if old != nil {
		old.stop(m.cfg.StopTimeout)
	}
	m.notify()
	return true
}

// Resume açılışta bağlayıcıları kurar: ready ve not_ready örneklerinin bağlayıcıları arka planda yeniden bağlanır; disabled ve failed olanlar KAPALI girdi olarak listelenir
// (disabled olan Enable ile açılabilir, failed kapalı kalır). Örneği olmayan kayıt atlanır.
func (m *Manager) Resume(ctx context.Context) error {
	records, err := m.cfg.Repo.Connectors(ctx)
	if err != nil {
		return err
	}
	for _, rec := range records {
		status, reason, ok := domain.PackageReady, "", true
		if m.cfg.InstanceState != nil {
			status, reason, ok = m.cfg.InstanceState(ctx, rec.InstanceID)
		}
		if !ok {
			continue
		}
		e := newEntry(m, rec)
		switch status {
		case domain.PackageReady, domain.PackageNotReady:
			if m.install(rec.ID, e) {
				e.start(nil)
			}
		case domain.PackageDisabled:
			e.state, e.reason = stateDisabled, m.cfg.Scrub(reason)
			m.install(rec.ID, e)
		default:
			e.state, e.reason = stateStopped, m.cfg.Scrub(reason)
			m.install(rec.ID, e)
		}
	}
	return nil
}

// Enable devre dışı bir bağlayıcıyı yeniden etkinleştirir: çökme sayacı sıfırlanır ve yeniden bağlanır. Daemon yeniden başladıktan sonra da çalışır (kapalı girdi bağlanır).
func (m *Manager) Enable(alias string) error {
	m.mu.Lock()
	var target *entry
	for _, e := range m.entries {
		if e.rec.Alias == alias {
			target = e
		}
	}
	m.mu.Unlock()
	if target == nil {
		return ErrUnknownConnector
	}
	target.mu.Lock()
	disabled, running := target.state == stateDisabled, target.running
	target.mu.Unlock()
	if !disabled {
		return ErrNotDisabled
	}
	if running {
		select {
		case target.enable <- struct{}{}:
		default:
		}
		return nil
	}
	// start çalışan bir izleme varsa kilit altında false döner: eşzamanlı iki etkinleştirme tek izleme goroutine'i başlatır.
	target.start(nil)
	return nil
}

// State bir bağlayıcının canlı durumunu ve nedenini verir (kayıt kimliğiyle); girdi yoksa ok false.
func (m *Manager) State(id string) (state, reason string, ok bool) {
	m.mu.Lock()
	e := m.entries[id]
	m.mu.Unlock()
	if e == nil {
		return "", "", false
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.state, e.reason, true
}

// StateDisabled panelde devre dışı gösterilen durumun adıdır.
const StateDisabled = stateDisabled

// Close bütün bağlayıcıları durdurur (kapanış bütçesi içinde); sonra yeni bağlantı kabul edilmez.
func (m *Manager) Close() {
	m.quitOnce.Do(func() { close(m.quit) })
	m.mu.Lock()
	m.closed = true
	entries := make([]*entry, 0, len(m.entries))
	for _, e := range m.entries {
		entries = append(entries, e)
	}
	m.mu.Unlock()
	var wg sync.WaitGroup
	for _, e := range entries {
		wg.Add(1)
		go func(e *entry) {
			defer wg.Done()
			e.stop(m.cfg.StopTimeout)
		}(e)
	}
	wg.Wait()
}

// Info bir bağlayıcının özetidir (GET /api/connectors).
type Info struct {
	Alias        string `json:"alias"`
	InstanceID   string `json:"instance_id"`
	CapabilityID string `json:"capability_id"`
	Transport    string `json:"transport"`
	Status       string `json:"status"`
	Reason       string `json:"reason,omitempty"`
	Exposure     string `json:"exposure"`
	ToolCount    int    `json:"tool_count"`
	RunID        string `json:"run_id,omitempty"`
	// CreatedAt kurulum sırasıdır (köprü doğrudan araç bütçesini bu sıraya göre dağıtır).
	CreatedAt time.Time `json:"created_at"`
}

// List bağlayıcıları takma ada göre sıralı döner.
func (m *Manager) List() []Info {
	m.mu.Lock()
	entries := make([]*entry, 0, len(m.entries))
	for _, e := range m.entries {
		entries = append(entries, e)
	}
	m.mu.Unlock()
	out := make([]Info, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.info(m.cfg.Scrub))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Alias < out[j].Alias })
	return out
}

// ToolInfo bir aracın ajanlara gösterilen hâlidir.
type ToolInfo struct {
	Name        string `json:"name"`
	Alias       string `json:"alias"`
	Tool        string `json:"tool"`
	Description string `json:"description,omitempty"`
	InputSchema any    `json:"input_schema,omitempty"`
	Writes      bool   `json:"writes"`
	Exposure    string `json:"exposure"`
	Status      string `json:"status"`
}

// Tools eşleşen araçları döner. query ad ve açıklamada (büyük/küçük harfe duyarsız) bütün sözcükleri arar; alias ve exposure doluysa o bağlayıcı/gösterim kipiyle sınırlar.
func (m *Manager) Tools(query, alias, exposure string) []ToolInfo {
	return m.ToolsMatching(query, alias, exposure, nil)
}

// ToolsMatching Tools'tur; nameOnly doluysa ve bağlayıcı takma adı için true dönerse o bağlayıcının araçları YALNIZ ad üzerinden aranır (açıklaması aramaya girmez: doğrulanmamış bağlayıcının gizlenen
// açıklaması bir arama kehaneti olmasın).
func (m *Manager) ToolsMatching(query, alias, exposure string, nameOnly func(alias string) bool) []ToolInfo {
	terms := strings.Fields(strings.ToLower(query))
	m.mu.Lock()
	entries := make([]*entry, 0, len(m.entries))
	for _, e := range m.entries {
		entries = append(entries, e)
	}
	m.mu.Unlock()
	var out []ToolInfo
	for _, e := range entries {
		if alias != "" && e.rec.Alias != alias {
			continue
		}
		expose := e.rec.Expose
		if expose == "" {
			expose = "on_demand"
		}
		if exposure != "" && exposure != expose {
			continue
		}
		e.mu.Lock()
		status := e.state
		for _, t := range e.tools {
			haystack := strings.ToLower(t.exposed + " " + t.real + " " + t.description)
			if nameOnly != nil && nameOnly(e.rec.Alias) {
				haystack = strings.ToLower(t.exposed + " " + t.real)
			}
			match := true
			for _, term := range terms {
				if !strings.Contains(haystack, term) {
					match = false
					break
				}
			}
			if match {
				out = append(out, ToolInfo{Name: t.exposed, Alias: e.rec.Alias, Tool: t.real, Description: t.description, InputSchema: t.schema, Writes: t.write, Exposure: expose, Status: status})
			}
		}
		e.mu.Unlock()
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Call gösterilen adla bir aracı çağırır ve MCP sonucunu olduğu gibi döner. Bilinmeyen araç ErrUnknownTool, hazır olmayan bağlayıcı *NotReadyError, süre aşımı *TimeoutError.
// Yeniden başlayan ya da devre dışı bir bağlayıcı için çağrı hızla reddedilir: hiçbir çağrı yeniden bağlanmayı beklemez.
func (m *Manager) Call(ctx context.Context, exposed string, args map[string]any) (*mcp.CallToolResult, error) {
	e, t := m.resolve(exposed)
	if t == nil {
		return nil, fmt.Errorf("%w: %s", ErrUnknownTool, exposed)
	}
	return m.invoke(ctx, e, t.real, t.write, exposed, args, "agent")
}

func (m *Manager) resolve(exposed string) (*entry, *tool) {
	m.mu.Lock()
	entries := make([]*entry, 0, len(m.entries))
	for _, e := range m.entries {
		entries = append(entries, e)
	}
	m.mu.Unlock()
	for _, e := range entries {
		e.mu.Lock()
		t := e.byName[exposed]
		e.mu.Unlock()
		if t != nil {
			return e, t
		}
	}
	return nil, nil
}

// Çağrı durumları (Outcome.Status): ok (çağrı döndü; bağlayıcının isError'ı ayrıca işaretlenir), error (taşıma/çağrı hatası), timeout, denied (kullanıcı reddetti), approval_timeout (onay
// süresi doldu), unavailable (bağlayıcı hazır değil ya da onay beklerken AgentShell kapandı).
const (
	StatusOK              = "ok"
	StatusError           = "error"
	StatusTimeout         = "timeout"
	StatusDenied          = "denied"
	StatusApprovalTimeout = "approval_timeout"
	StatusUnavailable     = "unavailable"
)

// Kanca ve onay hataları. Hook bunlardan birini dönerse çağrı yapılmaz; Outcome.Status buna göre belirlenir ve API katmanı kullanıcıya Türkçe isError sonucu verir.
var (
	ErrDenied              = errors.New("Kullanıcı bu çağrıyı reddetti")
	ErrApprovalTimeout     = errors.New("Onay zaman aşımına uğradı (120 sn); kullanıcı panelden onaylamadı")
	ErrApprovalUnavailable = errors.New("Onay beklenirken AgentShell kapandı; çağrı yapılmadı")
)

// CallOutcome bir çağrının sonucudur (Observer'a verilir). Sonuç İÇERİĞİ içermez, yalnız boyutu.
type CallOutcome struct {
	Status      string
	IsError     bool
	ResultBytes int
	Duration    time.Duration
	Err         error
}

// Observer her çağrının sonunda TAM BİR KEZ çalışır (ok, hata, zaman aşımı, ret, onay zaman aşımı, hazır değil dahil; manifest denetimleri de). info.Arguments maskelenmiş kopyadır.
type Observer func(ctx context.Context, info CallInfo, out CallOutcome)

// SetObserver çağrı gözlemcisini bağlar (olay kaydı). Çağrı yolunda tek kanca (SetHook) onay içindir, gözlemci yalnız sonucu izler.
func (m *Manager) SetObserver(o Observer) {
	m.mu.Lock()
	m.observer = o
	m.mu.Unlock()
}

func (m *Manager) getObserver() Observer {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.observer
}

type callerKey struct{}
type bridgeKey struct{}

// WithBridge çağrıyı yapan köprü örneğinin kimliğini bağlama koyar (ajan yalnız kendi köprüsünün bekleyen onaylarını görür).
func WithBridge(ctx context.Context, bridge string) context.Context {
	return context.WithValue(ctx, bridgeKey{}, bridge)
}

// BridgeFrom bağlamdaki köprü kimliğini verir (yoksa boş).
func BridgeFrom(ctx context.Context) string {
	bridge, _ := ctx.Value(bridgeKey{}).(string)
	return bridge
}

// WithCaller çağrının kimden geldiğini bağlama koyar ("panel", "ajan:<istemci>"); API katmanı sunucu tarafında türetir. Denetimler bağlamsızdır ve "check" sayılır.
func WithCaller(ctx context.Context, caller string) context.Context {
	return context.WithValue(ctx, callerKey{}, caller)
}

// CallerFrom bağlamdaki çağıran etiketini verir (yoksa boş).
func CallerFrom(ctx context.Context) string {
	caller, _ := ctx.Value(callerKey{}).(string)
	return caller
}

// invoke bütün çağrıların (ajan ve denetim) geçtiği tek yoldur.
func (m *Manager) invoke(ctx context.Context, e *entry, real string, write bool, exposed string, args map[string]any, source string) (*mcp.CallToolResult, error) {
	started := time.Now()
	// Kancaya ve gözlemciye yalnız maskelenmiş argümanlar gider: denetim argümanları çözülmüş gizli değer taşıyabilir. Gerçek çağrı özgün argümanlarla yapılır.
	e.mu.Lock()
	secrets := append([]string(nil), e.secrets...)
	state, reason, sess := e.state, e.reason, e.sess
	e.mu.Unlock()
	scrubbed, _ := scrubArgs(args, secrets).(map[string]any)
	argBytes := 0
	if encoded, err := json.Marshal(args); err == nil {
		argBytes = len(encoded)
	}
	info := CallInfo{Alias: e.rec.Alias, InstanceID: e.rec.InstanceID, ConnectorID: e.rec.ID, Exposed: exposed, Tool: real, Write: write, Arguments: scrubbed, ArgBytes: argBytes, Source: source}
	observe := func(status string, result *mcp.CallToolResult, size int, err error, from time.Time) {
		if observer := m.getObserver(); observer != nil {
			out := CallOutcome{Status: status, ResultBytes: size, Duration: time.Since(from), Err: err}
			if result != nil {
				out.IsError = result.IsError
			}
			observer(ctx, info, out)
		}
	}
	if sess == nil || !(state == stateReady || (source == "check" && state == stateChecking)) {
		err := &NotReadyError{Alias: e.rec.Alias, State: state, Reason: m.cfg.Scrub(reason)}
		observe(StatusUnavailable, nil, 0, err, started)
		return nil, err
	}
	// Çağrı yolundaki TEK kanca: çözümlemeden sonra, çağrıdan önce (yazma onayı burada bekler). Hata dönerse çağrı yapılmaz.
	if hook := m.getHook(); hook != nil {
		hookInfo := info
		hookInfo.Full = args
		if err := hook(ctx, hookInfo); err != nil {
			status := StatusError
			switch {
			case errors.Is(err, ErrDenied):
				status = StatusDenied
			case errors.Is(err, ErrApprovalTimeout):
				status = StatusApprovalTimeout
			case errors.Is(err, ErrApprovalUnavailable), errors.Is(err, ErrTooManyApprovals):
				status = StatusUnavailable
			}
			observe(status, nil, 0, err, started)
			return nil, err
		}
	}
	m.mu.Lock()
	timeout := m.cfg.CallTimeout
	m.mu.Unlock()
	callStarted := time.Now() // çağrı süresi onay beklemesini içermez
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	result, err := sess.CallTool(callCtx, &mcp.CallToolParams{Name: real, Arguments: args})
	if err != nil {
		if ctx.Err() == nil && errors.Is(callCtx.Err(), context.DeadlineExceeded) {
			timeoutErr := &TimeoutError{Tool: exposed, Timeout: timeout}
			observe(StatusTimeout, nil, 0, timeoutErr, callStarted)
			return nil, timeoutErr
		}
		if ctx.Err() != nil {
			observe(StatusError, nil, 0, ctx.Err(), callStarted)
			return nil, ctx.Err()
		}
		// Araç/protokol düzeyi hata (ör. geçersiz argüman) taşıma hatası değildir: ajan düzeltebilsin diye isError sonucu olarak iletilir.
		var rpcErr *jsonrpc.Error
		if errors.As(err, &rpcErr) {
			rpcResult := &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: m.cfg.Scrub(e.redact(rpcErr.Message))}}}
			observe(StatusOK, rpcResult, resultSize(rpcResult), nil, callStarted)
			return rpcResult, nil
		}
		callErr := &CallError{Alias: e.rec.Alias, Message: m.cfg.Scrub(e.redact(err.Error()))}
		observe(StatusError, nil, 0, callErr, callStarted)
		return nil, callErr
	}
	if big := oversizedResult(result, m.cfg.Limits.ResultBytes); big != nil {
		result = big
	}
	observe(StatusOK, result, resultSize(result), nil, callStarted)
	return result, nil
}

// resultSize bir sonucun JSON boyutudur (içeriği değil yalnız bayt sayısı kaydedilir).
func resultSize(result *mcp.CallToolResult) int {
	encoded, err := json.Marshal(result)
	if err != nil {
		return 0
	}
	return len(encoded)
}
