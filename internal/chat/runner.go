package chat

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/agentshell/agentshell/internal/agents"
	"github.com/agentshell/agentshell/internal/domain"
)

const (
	defaultIdleTimeout = 30 * time.Minute
	// wokenIdleTimeout Meydan'dan uyandırılan kapalı sohbetin işi bitince açık kaldığı süredir: her süreç 1 GB kadar bellek tutar.
	wokenIdleTimeout   = 5 * time.Minute
	defaultInitTimeout = 5 * time.Second
	// defaultTermGrace süreç kapatılırken her basamağın süresidir: stdin kapanır, 5 sn sonra SIGTERM, 5 sn sonra SIGKILL.
	defaultTermGrace = 5 * time.Second
	// exitGrace süreç çıktıktan sonra stdout'un kapanması için beklenen süredir; torun süreç borunun ucunu tutuyorsa süre dolunca süreç grubu öldürülür.
	exitGrace = 2 * time.Second
	// maxQueueBytes bir sürece yazılmayı bekleyen satırların toplam üst sınırıdır (süreç okumuyorsa kuyruk sınırsız şişmesin).
	maxQueueBytes = 8 << 20
	// maxEventText bir olaydaki metnin üst sınırıdır; daha uzunu kesilir (tam metin konuşma dosyasından okunur).
	maxEventText        = 128 << 10
	defaultMaxProcesses = 8
	// maxLineBytes süreçten okunan tek bir satırın en büyük boyutudur; daha büyük satır (dev bir araç sonucu) okunup atılır, süreç takılmaz.
	maxLineBytes = 16 << 20
	stderrTail   = 4 << 10
	titleRunes   = 80
	maxPrompt    = 200 << 10
	// LostTurnMessage AgentShell yeniden başlarken yarım kalan turu anlatan metindir.
	LostTurnMessage = "AgentShell yeniden başladı, tur yarım kaldı"
)

// Hatalar.
var (
	ErrNotRunning     = errors.New("sohbet süreci çalışmıyor")
	ErrNoApproval     = errors.New("bu istek için bekleyen onay yok")
	ErrUnknownSession = errors.New("sohbet bulunamadı")
	ErrInvalid        = errors.New("geçersiz istek")
	// ErrModeTimeout süreç izin kipi isteğine zamanında yanıt vermediğinde döner (kip değişmiş sayılmaz).
	ErrModeTimeout = errors.New("claude izin kipi isteğine zamanında yanıt vermedi")
	// ErrTooMany eşzamanlı sohbet süreci sınırı dolduğunda döner.
	ErrTooMany = errors.New("aynı anda en çok 8 sohbet süreci çalışabilir; biri kapanınca tekrar dene")
)

var sessionIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// validSessionID oturum kimliğinin UUID olup olmadığını söyler. Kimlik komut satırına gider; UUID dışı bir değer (ör. "--settings=...") bayrak olarak okunabilirdi.
func validSessionID(id string) bool { return sessionIDPattern.MatchString(id) }

// placeholderID Start'ta bağımsız doğrulama için kullanılan geçerli bir UUID'dir.
const placeholderID = "00000000-0000-4000-8000-000000000000"

var modelPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:\-\[\]]{0,80}$`)

// Sessions çalıştırıcının AgentShell'in geri kalanıyla konuştuğu dikiş yeridir (runtime.Manager uygular): oturum satırı, durum, Run kaydı.
type Sessions interface {
	// RegisterChat oturum satırını takipli ve web_run olarak yazar (süreç başlamadan önce) ve workItem doluysa açıkça bağlar.
	RegisterChat(ctx context.Context, id, title, cwd, workItem string) error
	// ChatSession bir oturumun çalışma klasörünü ve okunabilirlik bayraklarını döner; oturum yoksa hata.
	ChatSession(ctx context.Context, id string) (cwd string, tracked, webRun bool, err error)
	MarkChatWebRun(ctx context.Context, id string) error
	// SetChatState oturumun durumunu yazar (working, needs_approval, your_turn, ended) ve panele haber verir.
	SetChatState(ctx context.Context, id, state string)
	// ChatRunStarted süreç için bir Run kaydı (tür chat) açar; ChatRunEnded kapatır (failure boşsa tamamlandı).
	ChatRunStarted(ctx context.Context, sessionID, cwd string, pid int) string
	ChatRunEnded(ctx context.Context, runID, failure string)
	// LostChats AgentShell kapanırken tur ortasında olan web_run oturumlarını döner (yeniden başlatmada yarım kalmış sayılır).
	LostChats(ctx context.Context) []string
	// ChatPermissionMode oturumda saklı izin kipini döner (boş: hiç seçilmemiş). SetChatPermissionMode kipi kalıcı yazar; announce açıksa zaman çizelgesine
	// "İzin modu: <ad>" satırı da yazılır (mesaj metni taşımaz).
	ChatPermissionMode(ctx context.Context, id string) string
	SetChatPermissionMode(ctx context.Context, id, mode string, announce bool) error
}

// Config çalıştırıcının ayarlarıdır.
type Config struct {
	Sessions Sessions
	// CLI claude ikilisini her süreç başlatılırken çözer (ayar değişirse sonraki süreç yeni yolu kullanır).
	CLI         func(ctx context.Context) (path, source string, err error)
	IdleTimeout time.Duration
	InitTimeout time.Duration
	// TermGrace kapatmada basamak süresidir (varsayılan 5 sn); MaxProcesses eşzamanlı süreç sınırıdır (varsayılan 8).
	TermGrace    time.Duration
	MaxProcesses int
	// Env sürece eklenen ortam değişkenleridir (testler içindir).
	Env []string
	// FilesDir panelden eklenen dosyaların klasörüdür: sohbet bu klasörü okurken izin istemez. Boşsa verilmez.
	FilesDir string
	// ModeTimeout set_permission_mode yanıtı için bekleme süresidir (varsayılan 10 sn).
	ModeTimeout time.Duration
}

// StartSpec yeni bir sohbetin başlangıç isteğidir. Title yalnız kullanıcı yazdıysa verilir (süreç komut satırına -n ile geçer); boşsa satır başlığı istemin ilk
// satırından (80 karaktere kesilmiş) türetilir ve yalnız AgentShell'in satırında durur: istem metni komut satırına asla konmaz.
type StartSpec struct {
	Cwd            string
	Prompt         string
	Model          string
	PermissionMode string
	Title          string
	WorkItem       string
	// Background kullanıcı başında değilken açılan sohbettir: işi bitince süreci erken kapanır, sohbet yerlerini tutmaz.
	Background bool
}

// Runner sohbet başına bir claude süreci çalıştırır.
type Runner struct {
	cfg    Config
	mu     sync.Mutex
	convs  map[string]*conv
	live   int
	closed atomic.Bool
}

// NewRunner çalıştırıcıyı kurar.
func NewRunner(cfg Config) *Runner {
	if cfg.IdleTimeout <= 0 {
		cfg.IdleTimeout = defaultIdleTimeout
	}
	if cfg.InitTimeout <= 0 {
		cfg.InitTimeout = defaultInitTimeout
	}
	if cfg.TermGrace <= 0 {
		cfg.TermGrace = defaultTermGrace
	}
	if cfg.MaxProcesses <= 0 {
		cfg.MaxProcesses = defaultMaxProcesses
	}
	if cfg.ModeTimeout <= 0 {
		cfg.ModeTimeout = 10 * time.Second
	}
	return &Runner{cfg: cfg, convs: map[string]*conv{}}
}

type pendingApproval struct {
	Approval
	raw    json.RawMessage
	helper bool
}

type conv struct {
	r    *Runner
	id   string
	cwd  string
	mode string
	// model ve explicitTitle yalnız bellekte tutulur; yeniden başlatmada (resume) model verilmez.
	model         string
	explicitTitle string

	mu        sync.Mutex
	p         *proc
	lastError string

	// stateMu durum yazımlarını sıraya koyar: durum, kilit altında anlık gerçeklikten türetilir, böylece geç kalan bir çağrı eski durumu yazamaz.
	stateMu sync.Mutex

	subsMu  sync.Mutex
	subs    map[int]chan Event
	nextSub int
}

type wline struct {
	b     []byte
	early bool
}

type proc struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	initID string

	// c.mu ile korunanlar.
	turn    bool
	closing bool
	pending map[string]*pendingApproval
	order   []string
	idle    *time.Timer
	idleFor time.Duration
	// fresh sürecin daha mesaj almadığını söyler: ilk mesaj idleFor'u belirler, sonrakiler yalnız uzatır.
	fresh bool
	runID string
	seq   int
	// waiters bekleyen control_request'lerin (set_permission_mode) yanıt kanallarıdır, istek kimliğine göre.
	waiters map[string]chan controlResult

	stderr *tail
	// done süreç çıktıktan, okuyucu bittikten ve onExit çalıştıktan sonra kapanır.
	done   chan struct{}
	reader chan struct{}
	quit   chan struct{}

	// Yazıcı durumu (wmu ile korunur): hiçbir yerde boru yazımı kilit altında yapılmaz, satırlar kuyruğa girer ve tek yazıcı goroutine boruya yazar.
	wmu    sync.Mutex
	wq     []wline
	wbytes int
	ready  bool
	dead   bool
	wake   chan struct{}

	shutdownOnce sync.Once
}

// enqueue bir satırı yazma kuyruğuna alır (bloklamaz). early açıksa süreç hazır olmadan da yazılır (initialize). Süreç ölmüşse ya da kuyruk dolmuşsa ErrNotRunning döner.
func (p *proc) enqueue(line []byte, early bool) error {
	p.wmu.Lock()
	defer p.wmu.Unlock()
	if p.dead {
		return ErrNotRunning
	}
	if p.wbytes+len(line) > maxQueueBytes {
		return fmt.Errorf("%w: süreç yazılanı okumuyor, kuyruk dolu", ErrNotRunning)
	}
	p.wq = append(p.wq, wline{b: line, early: early})
	p.wbytes += len(line)
	p.signal()
	return nil
}

func (p *proc) signal() {
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

func (p *proc) setReady() {
	p.wmu.Lock()
	p.ready = true
	p.signal()
	p.wmu.Unlock()
}

func (p *proc) markDead() {
	p.wmu.Lock()
	p.dead, p.wq, p.wbytes = true, nil, 0
	p.wmu.Unlock()
}

// takeBatch yazılabilir satırları sırayla alır; hazır olmayan süreçte yalnız early satırlar çıkar, diğerleri sırasını koruyarak bekler.
func (p *proc) takeBatch() []wline {
	p.wmu.Lock()
	defer p.wmu.Unlock()
	var batch, rest []wline
	for _, l := range p.wq {
		if l.early || p.ready {
			batch = append(batch, l)
			p.wbytes -= len(l.b)
		} else {
			rest = append(rest, l)
		}
	}
	p.wq = rest
	return batch
}

// writer sürecin stdin'ine yazan tek goroutine'dir; hiçbir kilit tutmadan yazar. Yazma hatası süreci ölü sayar ve kapatır.
func (c *conv) writer(p *proc) {
	for {
		batch := p.takeBatch()
		if len(batch) == 0 {
			select {
			case <-p.wake:
				continue
			case <-p.quit:
				return
			}
		}
		for _, l := range batch {
			if _, err := p.stdin.Write(l.b); err != nil {
				p.markDead()
				c.shutdown(p)
				return
			}
		}
	}
}

// shutdown süreci kademeli kapatır (bir kez): stdin kapanır, TermGrace sonra süreç grubuna SIGTERM, bir TermGrace sonra SIGKILL. Bloklamaz.
func (c *conv) shutdown(p *proc) {
	p.shutdownOnce.Do(func() {
		grace := c.r.cfg.TermGrace
		go func() {
			if p.stdin != nil {
				_ = p.stdin.Close()
			}
			select {
			case <-p.done:
				return
			case <-time.After(grace):
			}
			signalGroup(p.cmd, syscall.SIGTERM)
			select {
			case <-p.done:
				return
			case <-time.After(grace):
			}
			signalGroup(p.cmd, syscall.SIGKILL)
		}()
	})
}

// tail bir akışın son baytlarını tutar (süreç hata ile çıkınca stderr kuyruğu sayfada gösterilir; veritabanına yazılmaz).
type tail struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > stderrTail {
		t.buf = t.buf[len(t.buf)-stderrTail:]
	}
	t.mu.Unlock()
	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	text := strings.TrimSpace(string(t.buf))
	if !utf8.ValidString(text) {
		text = strings.ToValidUTF8(text, "?")
	}
	return text
}

func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b[:])
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

func firstLineTitle(prompt string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(prompt), "\n")
	line = strings.TrimSpace(line)
	if runes := []rune(line); len(runes) > titleRunes {
		line = string(runes[:titleRunes])
	}
	return line
}

// buildArgs sürecin komut satırını kurar. İstem asla burada yer almaz (stdin'den gider). Değerli bayraklar `=` biçimiyle verilir: değer bayrak gibi okunamaz
// (ör. başlığı "--dangerously-skip-permissions" olan bir sohbet yalnız başlık olur). Oturum kimliği UUID olmalıdır. İzin kipi yalnız izinli listeden gelir ve her
// zaman açıkça geçilir ("default" dahil), böylece kullanıcının ayar dosyaları kipi genişletemez; bypassPermissions hiçbir yoldan eklenmez.
func buildArgs(id string, resume bool, model, mode, title string) ([]string, error) {
	if !validSessionID(id) {
		return nil, fmt.Errorf("%w: oturum kimliği UUID olmalı", ErrInvalid)
	}
	if !permissionModes[mode] {
		return nil, fmt.Errorf("%w: izin kipi default, acceptEdits, plan, auto ya da dontAsk olmalı", ErrInvalid)
	}
	if model != "" && !modelPattern.MatchString(model) {
		return nil, fmt.Errorf("%w: model adı geçersiz", ErrInvalid)
	}
	args := []string{"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose", "--permission-prompt-tool", "stdio"}
	if resume {
		args = append(args, "--resume="+id)
	} else {
		args = append(args, "--session-id="+id)
	}
	if model != "" {
		args = append(args, "--model="+model)
	}
	if mode == "" {
		mode = "default"
	}
	args = append(args, "--permission-mode="+mode)
	if title = strings.TrimSpace(title); title != "" {
		args = append(args, "--name="+title)
	}
	return args, nil
}

// Start yeni bir sohbet başlatır: oturum satırını takipli yazar (süreçten önce), süreci başlatır ve istemi stdin'den gönderir. Dönen kimlik oturum kimliğidir.
// Art arda iki Start iki ayrı oturum ve iki ayrı süreç üretir.
func (r *Runner) Start(ctx context.Context, spec StartSpec) (string, error) {
	cwd, err := canonicalDir(spec.Cwd)
	if err != nil {
		return "", err
	}
	prompt := strings.TrimSpace(spec.Prompt)
	if prompt == "" || len(prompt) > maxPrompt {
		return "", fmt.Errorf("%w: ilk mesaj boş olamaz ve %d KiB'ı aşamaz", ErrInvalid, maxPrompt>>10)
	}
	if _, err = buildArgs(placeholderID, false, spec.Model, spec.PermissionMode, spec.Title); err != nil {
		return "", err
	}
	if spec.PermissionMode != "" && !settableModes[spec.PermissionMode] {
		return "", fmt.Errorf("%w: izin kipi default, acceptEdits, plan, auto ya da dontAsk olmalı", ErrInvalid)
	}
	if _, _, err = r.cfg.CLI(ctx); err != nil {
		return "", err
	}
	if r.liveCount() >= r.cfg.MaxProcesses {
		return "", ErrTooMany
	}
	id := newUUID()
	title := strings.TrimSpace(spec.Title)
	if title == "" {
		title = firstLineTitle(domain.TextWithFileNames(prompt, r.cfg.FilesDir))
	}
	if err = r.cfg.Sessions.RegisterChat(ctx, id, title, cwd, strings.TrimSpace(spec.WorkItem)); err != nil {
		return "", err
	}
	if spec.PermissionMode != "" {
		_ = r.cfg.Sessions.SetChatPermissionMode(ctx, id, spec.PermissionMode, false)
	}
	c := r.add(&conv{id: id, cwd: cwd, mode: spec.PermissionMode, model: spec.Model, explicitTitle: strings.TrimSpace(spec.Title)})
	c.mu.Lock()
	err = c.spawnLocked(false)
	if err == nil {
		if spec.Background {
			c.p.idleFor = min(wokenIdleTimeout, r.cfg.IdleTimeout)
		}
		err = c.sendLocked(prompt)
	}
	c.mu.Unlock()
	if err != nil {
		r.remove(id)
		r.cfg.Sessions.SetChatState(context.Background(), id, domain.AgentEnded)
		return "", err
	}
	c.syncState()
	return id, nil
}

func (r *Runner) liveCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.live
}

func (r *Runner) reserve() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.live >= r.cfg.MaxProcesses {
		return ErrTooMany
	}
	r.live++
	return nil
}

func (r *Runner) release() {
	r.mu.Lock()
	r.live--
	r.mu.Unlock()
}

func canonicalDir(path string) (string, error) {
	path = strings.TrimSpace(path)
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("%w: çalışma klasörü mutlak bir yol olmalı", ErrInvalid)
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", fmt.Errorf("%w: çalışma klasörü bulunamadı", ErrInvalid)
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("%w: çalışma klasörü bir klasör değil", ErrInvalid)
	}
	return resolved, nil
}

func (r *Runner) add(c *conv) *conv {
	c.r = r
	c.subs = map[int]chan Event{}
	r.mu.Lock()
	r.convs[c.id] = c
	r.mu.Unlock()
	return c
}

func (r *Runner) remove(id string) {
	r.mu.Lock()
	delete(r.convs, id)
	r.mu.Unlock()
}

// conv oturumun bellekteki sohbetini döner; yoksa oturum satırından (çalışma klasörü) kurar. UUID olmayan kimlik, takipli ya da web_run olmayan oturum ErrUnknownSession verir.
func (r *Runner) conv(ctx context.Context, id string) (*conv, error) {
	if !validSessionID(id) {
		return nil, ErrUnknownSession
	}
	r.mu.Lock()
	c := r.convs[id]
	r.mu.Unlock()
	if c != nil {
		return c, nil
	}
	cwd, tracked, webRun, err := r.cfg.Sessions.ChatSession(ctx, id)
	if err != nil || (!tracked && !webRun) {
		return nil, ErrUnknownSession
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if existing := r.convs[id]; existing != nil {
		return existing, nil
	}
	// Saklı izin kipi (sonraki süreç başlatma bunu geçer); tanınmayan değer sessizce varsayılana döner.
	mode := r.cfg.Sessions.ChatPermissionMode(ctx, id)
	if !settableModes[mode] {
		mode = ""
	}
	c = &conv{r: r, id: id, cwd: cwd, mode: mode, subs: map[int]chan Event{}}
	r.convs[id] = c
	return c, nil
}

// Recover açılışta, kapanırken tur ortasında kalmış web_run sohbetlerini "yarım kaldı" olarak işaretler: durum sırada-sende olur ve State bunu LastError'da taşır.
func (r *Runner) Recover(ctx context.Context) {
	for _, id := range r.cfg.Sessions.LostChats(ctx) {
		if c, err := r.conv(ctx, id); err == nil {
			c.mu.Lock()
			c.lastError = LostTurnMessage
			c.mu.Unlock()
		}
		r.cfg.Sessions.SetChatState(ctx, id, domain.AgentYourTurn)
	}
}

// Send bir mesajı sohbetin sürecine yazar: süreç yoksa (ilk kez, boşta kapanmış ya da çökmüş) `--resume` ile yeniden başlatılır; tur sürerken de hemen
// yazma kuyruğuna alınır (düşmez). Takipli bir VS Code konuşmasına da yazılabilir: çalışma klasörü oturum satırından gelir.
func (r *Runner) Send(ctx context.Context, sessionID, text string) error {
	return r.send(ctx, sessionID, text, r.cfg.IdleTimeout)
}

// Wake kapalı bir sohbeti arka planda sürdürür. İşi bitince süreç kısa süre sonra kapanır; panelden yazılırsa (Send) olağan süreye döner.
func (r *Runner) Wake(ctx context.Context, sessionID, text string) error {
	return r.send(ctx, sessionID, text, min(wokenIdleTimeout, r.cfg.IdleTimeout))
}

// Running sohbetin AgentShell'de çalışan bir süreci olduğunu söyler.
func (r *Runner) Running(sessionID string) bool {
	r.mu.Lock()
	c := r.convs[sessionID]
	r.mu.Unlock()
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.p != nil && !c.p.closing
}

// Owns verilen sürecin bu sohbeti sürdüren AgentShell süreci olduğunu söyler.
func (r *Runner) Owns(sessionID string, pid int) bool {
	r.mu.Lock()
	c := r.convs[sessionID]
	r.mu.Unlock()
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.p != nil && c.p.cmd.Process != nil && c.p.cmd.Process.Pid == pid
}

// Release sohbet başka bir pencerede açılınca boştaki süreci kapatır: aynı konuşmayı iki süreç yazmasın. Tur sürüyorsa dokunmaz ve false döner.
func (r *Runner) Release(sessionID string) bool {
	r.mu.Lock()
	c := r.convs[sessionID]
	r.mu.Unlock()
	if c == nil {
		return true
	}
	c.mu.Lock()
	p := c.p
	if p == nil || p.closing {
		c.mu.Unlock()
		return true
	}
	if p.turn || len(p.pending) > 0 {
		c.mu.Unlock()
		return false
	}
	p.closing = true
	c.mu.Unlock()
	go c.shutdown(p)
	return true
}

func (r *Runner) send(ctx context.Context, sessionID, text string, idle time.Duration) error {
	text = strings.TrimSpace(text)
	if text == "" || len(text) > maxPrompt {
		return fmt.Errorf("%w: mesaj boş olamaz ve %d KiB'ı aşamaz", ErrInvalid, maxPrompt>>10)
	}
	c, err := r.conv(ctx, sessionID)
	if err != nil {
		return err
	}
	c.mu.Lock()
	// Boşta kapanmakta olan süreç bitene dek beklenir (istek iptal edilirse vazgeçilir); sonra `--resume` ile yeniden başlatılır.
	for c.p != nil && c.p.closing {
		closing := c.p
		c.mu.Unlock()
		select {
		case <-closing.done:
		case <-ctx.Done():
			return ctx.Err()
		}
		c.mu.Lock()
	}
	if c.p == nil {
		if c.cwd == "" {
			c.mu.Unlock()
			return fmt.Errorf("%w: oturumun çalışma klasörü bilinmiyor", ErrInvalid)
		}
		if err = c.spawnLocked(true); err != nil {
			c.mu.Unlock()
			return err
		}
	}
	if idle > c.p.idleFor || c.p.fresh {
		c.p.idleFor = idle
	}
	c.p.fresh = false
	err = c.sendLocked(text)
	c.mu.Unlock()
	if err != nil {
		return err
	}
	_ = r.cfg.Sessions.MarkChatWebRun(context.Background(), sessionID)
	c.syncState()
	return nil
}

// Interrupt çalışan turu durdurur (süreç açık kalır). Bekleyen onaylar hemen düşer: CLI turu bitirince onları geçersiz sayar.
func (r *Runner) Interrupt(ctx context.Context, sessionID string) error {
	c, err := r.conv(ctx, sessionID)
	if err != nil {
		return err
	}
	c.mu.Lock()
	p := c.p
	if p == nil {
		c.mu.Unlock()
		return ErrNotRunning
	}
	p.seq++
	if err = p.enqueue(interruptLine(fmt.Sprintf("int-%d", p.seq)), false); err != nil {
		c.mu.Unlock()
		return err
	}
	cleared := c.clearPendingLocked(p)
	c.mu.Unlock()
	for _, id := range cleared {
		c.emit(Event{Type: EventApprovalDone, RequestID: id})
	}
	c.emit(Event{Type: EventInterrupted})
	c.syncState()
	return nil
}

// Asks sohbetin evet/hayır ile cevaplanan bekleyen izinleridir, geliş sırasıyla. Soru ve plan yalnız sohbetin sayfasında cevaplanır.
func (r *Runner) Asks(sessionID string) (out []domain.ChatAsk) {
	r.mu.Lock()
	c := r.convs[sessionID]
	r.mu.Unlock()
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.p == nil {
		return nil
	}
	for _, id := range c.p.order {
		if ask := c.p.pending[id]; ask != nil && ask.ToolName != "AskUserQuestion" && ask.ToolName != "ExitPlanMode" {
			out = append(out, domain.ChatAsk{ID: id, Tool: ask.ToolName, Input: ask.raw, Helper: ask.helper, At: ask.At})
		}
	}
	return out
}

// Answer bekleyen izne evet ya da hayır der.
func (r *Runner) Answer(ctx context.Context, sessionID, requestID string, allow bool) error {
	if allow {
		return r.Decide(ctx, sessionID, requestID, Decision{Behavior: "allow"})
	}
	return r.Decide(ctx, sessionID, requestID, Decision{Behavior: "deny", Message: "Kullanıcı AgentShell panelinden reddetti."})
}

// Decide bekleyen bir onay isteğine karar verir.
func (r *Runner) Decide(ctx context.Context, sessionID, requestID string, d Decision) error {
	c, err := r.conv(ctx, sessionID)
	if err != nil {
		return err
	}
	c.mu.Lock()
	p := c.p
	if p == nil {
		c.mu.Unlock()
		return ErrNotRunning
	}
	pend := p.pending[requestID]
	if pend == nil {
		c.mu.Unlock()
		return ErrNoApproval
	}
	line, err := decisionLine(pend.Approval, pend.raw, d)
	if err != nil {
		c.mu.Unlock()
		return fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if err = p.enqueue(line, false); err != nil {
		c.mu.Unlock()
		return err
	}
	c.removePendingLocked(p, requestID)
	c.mu.Unlock()
	c.emit(Event{Type: EventApprovalDone, RequestID: requestID})
	c.syncState()
	return nil
}

// clearPendingLocked bütün bekleyen onayları düşürür ve kimliklerini döner (çağıran approval_done olaylarını kilitsiz yollar).
func (c *conv) clearPendingLocked(p *proc) []string {
	ids := p.order
	p.pending, p.order = map[string]*pendingApproval{}, nil
	return ids
}

func (c *conv) removePendingLocked(p *proc, id string) {
	delete(p.pending, id)
	for i, existing := range p.order {
		if existing == id {
			p.order = append(p.order[:i:i], p.order[i+1:]...)
			break
		}
	}
}

// Subscribe sohbetin olaylarına abone olur; dönen işlev aboneliği kapatır. Abone olayları yetiştiremezse (kanal dolarsa) hiçbir olay sessizce düşmez: abonelik kapatılır,
// sayfa yeniden bağlanır ve durumu (bekleyen onaylar dahil) yeniden okur.
func (r *Runner) Subscribe(ctx context.Context, sessionID string) (<-chan Event, func(), error) {
	c, err := r.conv(ctx, sessionID)
	if err != nil {
		return nil, nil, err
	}
	c.subsMu.Lock()
	id := c.nextSub
	c.nextSub++
	ch := make(chan Event, 128)
	c.subs[id] = ch
	c.subsMu.Unlock()
	return ch, func() {
		c.subsMu.Lock()
		if old, ok := c.subs[id]; ok {
			delete(c.subs, id)
			close(old)
		}
		c.subsMu.Unlock()
	}, nil
}

// State sohbetin anlık durumunu döner (bekleyen onaylar dahil).
func (r *Runner) State(ctx context.Context, sessionID string) (State, error) {
	c, err := r.conv(ctx, sessionID)
	if err != nil {
		return State{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stateLocked(), nil
}

func (c *conv) stateLocked() State {
	state := State{PendingApprovals: []Approval{}, LastError: c.lastError, Mode: c.mode}
	if state.Mode == "" {
		state.Mode = "default"
	}
	if c.p != nil {
		state.Running, state.Turn = true, c.p.turn
		for _, id := range c.p.order {
			if pend := c.p.pending[id]; pend != nil {
				state.PendingApprovals = append(state.PendingApprovals, pend.Approval)
			}
		}
	}
	return state
}

// desiredLocked sürecin anlık gerçeğinden satır durumunu türetir; süreç yoksa boş döner (yazılacak bir şey yok).
func (c *conv) desiredLocked() string {
	p := c.p
	switch {
	case p == nil:
		return ""
	case len(p.pending) > 0:
		return domain.AgentNeedsApproval
	case p.turn:
		return domain.AgentWorking
	default:
		return domain.AgentYourTurn
	}
}

// syncState satır durumunu anlık gerçeğe göre yazar. Türetme ve yazma aynı sırada kilit altındadır: iki çağrı yarışırsa son yazılan her zaman en güncel durumdur.
func (c *conv) syncState() {
	c.stateMu.Lock()
	defer c.stateMu.Unlock()
	c.mu.Lock()
	state := c.desiredLocked()
	c.mu.Unlock()
	if state != "" {
		c.r.cfg.Sessions.SetChatState(context.Background(), c.id, state)
	}
}

// Close bütün süreçleri kapatır: stdin kapanır, süreç grubuna 5 sn sonra SIGTERM, 5 sn sonra SIGKILL. Bekleme sınırlıdır.
func (r *Runner) Close() {
	r.closed.Store(true)
	r.mu.Lock()
	convs := make([]*conv, 0, len(r.convs))
	for _, c := range r.convs {
		convs = append(convs, c)
	}
	r.mu.Unlock()
	var procs []*proc
	for _, c := range convs {
		c.mu.Lock()
		p := c.p
		if p != nil {
			p.closing = true
			procs = append(procs, p)
		}
		c.mu.Unlock()
		if p != nil {
			c.shutdown(p)
		}
	}
	deadline := time.After(2*r.cfg.TermGrace + exitGrace + time.Second)
	for _, p := range procs {
		select {
		case <-p.done:
		case <-deadline:
			return
		}
	}
}

func signalGroup(cmd *exec.Cmd, sig syscall.Signal) {
	if cmd != nil && cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, sig)
	}
}

// ---- süreç yaşam döngüsü ----

// spawnLocked süreci başlatır ve initialize satırını kuyruğa alır (c.mu tutulurken çağrılır; boruya burada yazılmaz).
func (c *conv) spawnLocked(resume bool) error {
	if c.r.closed.Load() {
		return fmt.Errorf("%w: AgentShell kapanıyor", ErrInvalid)
	}
	path, _, err := c.r.cfg.CLI(context.Background())
	if err != nil {
		return err
	}
	title, model := c.explicitTitle, c.model
	if resume {
		title = ""
	}
	args, err := buildArgs(c.id, resume, model, c.mode, title)
	if err != nil {
		return err
	}
	if err = c.r.reserve(); err != nil {
		return err
	}
	if c.r.cfg.FilesDir != "" {
		args = append(args, "--add-dir="+c.r.cfg.FilesDir)
	}
	cmd := exec.Command(path, args...)
	cmd.Dir = c.cwd
	cmd.Env = append(cleanEnv(os.Environ()), c.r.cfg.Env...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	// stdout ve stderr birer *os.File olarak verilir: Wait boru kapanmasını beklemez (torun süreç uçları tutsa bile süreç çıkışı görülür ve temiz çıkış hata sayılmaz).
	// stderr'i exec'in kopyalama goroutine'ine bırakmak, torun ucu tuttuğunda Wait'i WaitDelay kadar bekletip temiz bir çıkışı "WaitDelay expired" hatasına çevirirdi.
	pr, pw, err := os.Pipe()
	if err != nil {
		c.r.release()
		return err
	}
	prErr, pwErr, err := os.Pipe()
	if err != nil {
		pr.Close()
		pw.Close()
		c.r.release()
		return err
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		pr.Close()
		pw.Close()
		prErr.Close()
		pwErr.Close()
		c.r.release()
		return err
	}
	p := &proc{
		cmd: cmd, stdin: stdin, pending: map[string]*pendingApproval{}, stderr: &tail{}, done: make(chan struct{}), reader: make(chan struct{}), quit: make(chan struct{}),
		wake: make(chan struct{}, 1), initID: "init-" + newUUID()[:8], waiters: map[string]chan controlResult{},
	}
	cmd.Stdout, cmd.Stderr = pw, pwErr
	if err = cmd.Start(); err != nil {
		pr.Close()
		pw.Close()
		prErr.Close()
		pwErr.Close()
		c.r.release()
		return fmt.Errorf("claude başlatılamadı: %w", err)
	}
	pw.Close()
	pwErr.Close()
	c.p, c.lastError = p, ""
	p.runID = c.r.cfg.Sessions.ChatRunStarted(context.Background(), c.id, c.cwd, cmd.Process.Pid)
	p.idleFor, p.fresh = c.r.cfg.IdleTimeout, true
	p.idle = time.AfterFunc(p.idleFor, func() { c.idleClose(p) })
	// Süreç initialize isteğini ister (2.1.317+); onaylanana ya da süre dolana dek mesajlar kuyrukta bekler.
	_ = p.enqueue(initializeLine(p.initID), true)
	time.AfterFunc(c.r.cfg.InitTimeout, p.setReady)
	go c.writer(p)
	go func() {
		c.readStdout(p, pr)
		close(p.reader)
	}()
	stderrDone := make(chan struct{})
	go func() {
		_, _ = io.Copy(p.stderr, prErr)
		close(stderrDone)
	}()
	go func() {
		waitErr := cmd.Wait()
		// Süreç çıktı; boruların (stdout ve stderr) boşalması için exitGrace beklenir. Torun süreç uçları tutuyorsa süre dolunca süreç grubu öldürülür, okuyucular bırakılır.
		deadline := time.After(exitGrace)
		timedOut := false
		for _, done := range []chan struct{}{p.reader, stderrDone} {
			select {
			case <-done:
			case <-deadline:
				timedOut = true
			}
			if timedOut {
				break
			}
		}
		if timedOut {
			signalGroup(cmd, syscall.SIGKILL)
			pr.Close()
			prErr.Close()
			<-p.reader
			<-stderrDone
		}
		pr.Close()
		prErr.Close()
		c.onExit(p, waitErr)
	}()
	state := c.stateLocked()
	c.emitLocked(Event{Type: EventState, State: &state})
	return nil
}

// sendLocked bir kullanıcı mesajını yazma kuyruğuna alır ve turu başlatılmış sayar. Süreç ölmüşse ErrNotRunning döner (mesaj düşmez, 200 dönmez).
func (c *conv) sendLocked(text string) error {
	p := c.p
	if p == nil {
		return ErrNotRunning
	}
	if err := p.enqueue(userLine(text), false); err != nil {
		return err
	}
	c.touchLocked(p)
	p.turn = true
	c.emitLocked(Event{Type: EventUserMessage})
	return nil
}

func (c *conv) touchLocked(p *proc) {
	if p.idle != nil {
		p.idle.Reset(p.idleFor)
	}
}

// idleClose boşta kalan süreci kapatır; tur sürüyorsa ya da onay bekliyorsa süreyi uzatır.
func (c *conv) idleClose(p *proc) {
	c.mu.Lock()
	if c.p != p || p.closing {
		c.mu.Unlock()
		return
	}
	if p.turn || len(p.pending) > 0 {
		p.idle.Reset(p.idleFor)
		c.mu.Unlock()
		return
	}
	p.closing = true
	c.mu.Unlock()
	c.shutdown(p)
}

// readStdout süreçten gelen satırları okur; dev satırlar atılır.
func (c *conv) readStdout(p *proc, r io.Reader) {
	reader := bufio.NewReaderSize(r, 64<<10)
	var line []byte
	oversized := false
	for {
		chunk, isPrefix, err := reader.ReadLine()
		if len(chunk) > 0 && !oversized {
			if len(line)+len(chunk) > maxLineBytes {
				oversized, line = true, nil
			} else {
				line = append(line, chunk...)
			}
		}
		if err != nil {
			return
		}
		if isPrefix {
			continue
		}
		if !oversized && len(bytes.TrimSpace(line)) > 0 {
			c.handleLine(p, line)
		}
		line, oversized = nil, false
	}
}

// onExit süreç çıkınca kayıtları kapatır: bekleyen onaylar düşer, hata varsa stderr kuyruğu LastError olur (yalnız bellekte; Run kaydına sabit bir metin yazılır).
func (c *conv) onExit(p *proc, waitErr error) {
	c.mu.Lock()
	if p.idle != nil {
		p.idle.Stop()
	}
	hadTurn := p.turn || len(p.pending) > 0
	if c.p == p {
		c.p = nil
	}
	failure, runFailure := "", ""
	if waitErr != nil && !p.closing {
		failure = p.stderr.String()
		if failure == "" {
			failure = waitErr.Error()
		}
		runFailure = "süreç hata ile çıktı: " + waitErr.Error()
		c.lastError = failure
	}
	dropped := c.clearPendingLocked(p)
	state := c.stateLocked()
	c.mu.Unlock()
	close(p.quit)
	p.markDead()
	close(p.done) // c.p artık nil: bekleyen Send yeniden başlatabilir
	c.r.release()
	for _, id := range dropped {
		c.emit(Event{Type: EventApprovalDone, RequestID: id})
	}
	c.emit(Event{Type: EventExit, Error: failure, State: &state})
	c.r.cfg.Sessions.ChatRunEnded(context.Background(), p.runID, runFailure)
	// AgentShell kapanırken yarım kalan tur "sırada sen"e çevrilmez: satır çalışıyor kalır ki açılışta Recover onu yarım kalmış olarak işaretlesin.
	if hadTurn && !c.r.closed.Load() {
		c.stateMu.Lock()
		c.r.cfg.Sessions.SetChatState(context.Background(), c.id, domain.AgentYourTurn)
		c.stateMu.Unlock()
	}
}

// handleLine süreçten gelen tek bir stream-json satırını işler; tanınmayan türler ve alanlar atlanır.
func (c *conv) handleLine(p *proc, raw []byte) {
	line, ok := parseIncoming(raw)
	if !ok {
		return
	}
	switch line.Type {
	case "assistant":
		side := line.ParentToolUseID != nil
		for _, block := range blocksOf(line.Message) {
			switch block.Type {
			case "text":
				if strings.TrimSpace(block.Text) != "" {
					c.emitTouch(p, Event{Type: EventAssistant, Text: block.Text, Sidechain: side})
				}
			case "tool_use":
				c.emitTouch(p, Event{Type: EventToolUse, Tool: agents.NewToolCall(block.ID, block.Name, block.Input), Sidechain: side})
			}
		}
	case "user":
		side := line.ParentToolUseID != nil
		for _, block := range blocksOf(line.Message) {
			if block.Type == "tool_result" {
				c.emitTouch(p, Event{Type: EventToolResult, Result: agents.NewToolResult(block.ToolUseID, block.Content, block.IsError), Sidechain: side})
			}
		}
	case "control_request":
		c.handleRequest(p, line)
	case "control_cancel_request":
		// CLI bekleyen bir izin isteğini geri çekti (tur durduruldu ya da araç başka yoldan karara bağlandı): kart düşer.
		c.mu.Lock()
		_, existed := p.pending[line.RequestID]
		if existed {
			c.removePendingLocked(p, line.RequestID)
		}
		c.mu.Unlock()
		if existed {
			c.emit(Event{Type: EventApprovalDone, RequestID: line.RequestID})
			c.syncState()
		}
	case "control_response":
		if line.RequestID == "" {
			var inner struct {
				RequestID string `json:"request_id"`
			}
			_ = json.Unmarshal(line.Response, &inner)
			line.RequestID = inner.RequestID
		}
		if line.RequestID == p.initID {
			p.setReady()
		}
		c.mu.Lock()
		waiter := p.waiters[line.RequestID]
		delete(p.waiters, line.RequestID)
		c.mu.Unlock()
		if waiter != nil {
			waiter <- parseControlResult(line.Response)
		}
	case "system":
		// CLI izin kipini kendisi değiştirdiğinde (ör. plan onayından sonra) ya da başlarken bildirir; yalnız izinli kipler izlenir.
		if line.Subtype == "status" && settableModes[line.PermissionMode] {
			_ = c.applyMode(context.Background(), line.PermissionMode)
		}
	case "result":
		c.mu.Lock()
		p.turn = false
		// Tur bitti: bekleyen izin istekleri artık geçersizdir (ör. Durdur sonrası).
		dropped := c.clearPendingLocked(p)
		c.touchLocked(p)
		c.mu.Unlock()
		for _, id := range dropped {
			c.emit(Event{Type: EventApprovalDone, RequestID: id})
		}
		c.emit(Event{Type: EventResult, IsError: line.IsError, TerminalReason: line.TerminalReason})
		c.syncState()
	}
}

func (c *conv) handleRequest(p *proc, line incoming) {
	approval, ok := parseApproval(line.RequestID, line.Request, time.Now().UTC())
	if !ok {
		// Tanımadığımız bir istek: süreç yanıt beklerken takılmasın diye hata yanıtı verilir.
		_ = p.enqueue(errorResponseLine(line.RequestID, "desteklenmiyor"), false)
		return
	}
	var req canUseTool
	_ = json.Unmarshal(line.Request, &req)
	c.mu.Lock()
	// Aynı kimlikle ikinci bir istek ilkinin yerine geçer (sıra listesinde tek kayıt kalır).
	if _, dup := p.pending[approval.RequestID]; !dup {
		p.order = append(p.order, approval.RequestID)
	}
	p.pending[approval.RequestID] = &pendingApproval{Approval: approval, raw: req.Input, helper: req.AgentID != ""}
	c.touchLocked(p)
	c.mu.Unlock()
	c.emit(Event{Type: EventApproval, Approval: &approval})
	c.syncState()
}

func (c *conv) emitTouch(p *proc, e Event) {
	c.mu.Lock()
	c.touchLocked(p)
	c.mu.Unlock()
	c.emit(e)
}

// emit olayı abonelere yollar (bloklamaz).
func (c *conv) emit(e Event) {
	if e.Type == EventState && e.State == nil {
		c.mu.Lock()
		state := c.stateLocked()
		c.mu.Unlock()
		e.State = &state
	}
	c.emitLocked(e)
}

// emitLocked c.mu tutulurken de çağrılabilir (yalnız abone kilidini alır). Kanalı dolan abone olay düşürülmeden kapatılır: sayfa yeniden bağlanıp durumu okur.
func (c *conv) emitLocked(e Event) {
	e.SessionID, e.At = c.id, time.Now().UTC()
	if len(e.Text) > maxEventText {
		e.Text = strings.ToValidUTF8(e.Text[:maxEventText], "") + "…"
	}
	c.subsMu.Lock()
	defer c.subsMu.Unlock()
	for id, ch := range c.subs {
		select {
		case ch <- e:
		default:
			close(ch)
			delete(c.subs, id)
		}
	}
}

// controlResult bir control_request'in yanıtıdır (set_permission_mode: başarıda geçerli kip, hatada CLI'nin metni).
type controlResult struct {
	ok   bool
	mode string
	err  string
}

func parseControlResult(raw json.RawMessage) controlResult {
	var r struct {
		Subtype  string `json:"subtype"`
		Error    string `json:"error"`
		Response struct {
			Mode string `json:"mode"`
		} `json:"response"`
	}
	if json.Unmarshal(raw, &r) != nil {
		return controlResult{err: "yanıt okunamadı"}
	}
	return controlResult{ok: r.Subtype == "success", mode: r.Response.Mode, err: r.Error}
}

// SetMode sohbetin izin kipini değiştirir (yalnız default, acceptEdits, plan; bypassPermissions hiçbir yoldan kabul edilmez). Süreç açıksa CLI'ye set_permission_mode
// control_request'i gönderilir ve control_response beklenir; CLI reddederse hata döner ve kip değişmez. Süreç yoksa (boşta kapanmış ya da hiç açılmamış) kip oturuma
// kalıcı yazılır ve sonraki başlatma ya da resume `--permission-mode=<kip>` ile açılır. Dönen değer şimdi geçerli (ya da sonraki başlatmada geçerli olacak) kiptir.
func (r *Runner) SetMode(ctx context.Context, sessionID, mode string) (string, error) {
	if !settableModes[mode] {
		return "", fmt.Errorf("%w: izin kipi default, acceptEdits, plan, auto ya da dontAsk olmalı", ErrInvalid)
	}
	c, err := r.conv(ctx, sessionID)
	if err != nil {
		return "", err
	}
	c.mu.Lock()
	p := c.p
	if p == nil || p.closing {
		c.mu.Unlock()
		return mode, c.applyMode(ctx, mode)
	}
	p.seq++
	requestID := fmt.Sprintf("mode-%d", p.seq)
	wait := make(chan controlResult, 1)
	p.waiters[requestID] = wait
	if err = p.enqueue(setModeLine(requestID, mode), false); err != nil {
		delete(p.waiters, requestID)
		c.mu.Unlock()
		if errors.Is(err, ErrNotRunning) {
			return mode, c.applyMode(ctx, mode)
		}
		return "", err
	}
	c.mu.Unlock()
	select {
	case res := <-wait:
		if !res.ok {
			message := res.err
			if message == "" {
				message = "claude kipi değiştirmedi"
			}
			return "", fmt.Errorf("%w: %s", ErrInvalid, message)
		}
		applied := mode
		if settableModes[res.mode] {
			applied = res.mode
		}
		return applied, c.applyMode(ctx, applied)
	case <-p.done:
		// Yanıtlamadan çıktı: kip sonraki başlatmada geçer.
		return mode, c.applyMode(ctx, mode)
	case <-time.After(r.cfg.ModeTimeout):
		c.mu.Lock()
		delete(p.waiters, requestID)
		c.mu.Unlock()
		return "", ErrModeTimeout
	case <-ctx.Done():
		c.mu.Lock()
		delete(p.waiters, requestID)
		c.mu.Unlock()
		return "", ctx.Err()
	}
}

// applyMode bellekteki ve saklı kipi günceller; kip gerçekten değiştiyse zaman çizelgesine satır yazılır ve abonelere durum olayı gider.
func (c *conv) applyMode(ctx context.Context, mode string) error {
	c.mu.Lock()
	changed := c.mode != mode && !(c.mode == "" && mode == "default")
	c.mode = mode
	c.mu.Unlock()
	err := c.r.cfg.Sessions.SetChatPermissionMode(ctx, c.id, mode, changed)
	if changed {
		c.emit(Event{Type: EventState})
	}
	return err
}
