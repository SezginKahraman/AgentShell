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
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/agentshell/agentshell/internal/agents"
	"github.com/agentshell/agentshell/internal/domain"
)

const (
	defaultIdleTimeout = 30 * time.Minute
	defaultInitTimeout = 5 * time.Second
	killGrace          = 3 * time.Second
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
)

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
}

// Config çalıştırıcının ayarlarıdır.
type Config struct {
	Sessions Sessions
	// CLI claude ikilisini her süreç başlatılırken çözer (ayar değişirse sonraki süreç yeni yolu kullanır).
	CLI         func(ctx context.Context) (path, source string, err error)
	IdleTimeout time.Duration
	InitTimeout time.Duration
	// Env sürece eklenen ortam değişkenleridir (testler içindir).
	Env []string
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
}

// Runner sohbet başına bir claude süreci çalıştırır.
type Runner struct {
	cfg    Config
	mu     sync.Mutex
	convs  map[string]*conv
	closed bool
}

// NewRunner çalıştırıcıyı kurar.
func NewRunner(cfg Config) *Runner {
	if cfg.IdleTimeout <= 0 {
		cfg.IdleTimeout = defaultIdleTimeout
	}
	if cfg.InitTimeout <= 0 {
		cfg.InitTimeout = defaultInitTimeout
	}
	return &Runner{cfg: cfg, convs: map[string]*conv{}}
}

type pendingApproval struct {
	Approval
	raw json.RawMessage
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
	cost      float64
	lastError string

	subsMu  sync.RWMutex
	subs    map[int]chan Event
	nextSub int
}

type proc struct {
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	initID  string
	ready   bool
	queue   [][]byte
	turn    bool
	closing bool
	pending map[string]*pendingApproval
	order   []string
	idle    *time.Timer
	stderr  *tail
	runID   string
	done    chan struct{}
	seq     int
}

// tail bir akışın son baytlarını tutar (süreç hata ile çıkınca stderr kuyruğu gösterilir).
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

// buildArgs sürecin komut satırını kurar. İstem asla burada yer almaz (stdin'den gider); izin kipi yalnız izinli listeden gelir ve bypassPermissions hiçbir yoldan eklenmez.
func buildArgs(id string, resume bool, model, mode, title string) ([]string, error) {
	if !permissionModes[mode] {
		return nil, fmt.Errorf("%w: izin kipi default, acceptEdits ya da plan olmalı", ErrInvalid)
	}
	if model != "" && !modelPattern.MatchString(model) {
		return nil, fmt.Errorf("%w: model adı geçersiz", ErrInvalid)
	}
	args := []string{"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose", "--permission-prompt-tool", "stdio"}
	if resume {
		args = append(args, "--resume", id)
	} else {
		args = append(args, "--session-id", id)
	}
	if model != "" {
		args = append(args, "--model", model)
	}
	if mode != "" && mode != "default" {
		args = append(args, "--permission-mode", mode)
	}
	if title = strings.TrimSpace(title); title != "" {
		args = append(args, "-n", title)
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
	if _, err = buildArgs("x", false, spec.Model, spec.PermissionMode, spec.Title); err != nil {
		return "", err
	}
	if _, _, err = r.cfg.CLI(ctx); err != nil {
		return "", err
	}
	id := newUUID()
	title := strings.TrimSpace(spec.Title)
	if title == "" {
		title = firstLineTitle(prompt)
	}
	if err = r.cfg.Sessions.RegisterChat(ctx, id, title, cwd, strings.TrimSpace(spec.WorkItem)); err != nil {
		return "", err
	}
	c := r.add(&conv{id: id, cwd: cwd, mode: spec.PermissionMode, model: spec.Model, explicitTitle: strings.TrimSpace(spec.Title)})
	c.mu.Lock()
	err = c.spawnLocked(false)
	started := false
	if err == nil {
		started = c.sendLocked(prompt)
	}
	c.mu.Unlock()
	if started {
		r.cfg.Sessions.SetChatState(ctx, id, domain.AgentWorking)
	}
	if err != nil {
		r.remove(id)
		r.cfg.Sessions.SetChatState(context.Background(), id, domain.AgentEnded)
		return "", err
	}
	return id, nil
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

// conv oturumun bellekteki sohbetini döner; yoksa oturum satırından (çalışma klasörü) kurar. Takipli ya da web_run olmayan oturum ErrUnknownSession verir.
func (r *Runner) conv(ctx context.Context, id string) (*conv, error) {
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
	c = &conv{r: r, id: id, cwd: cwd, subs: map[int]chan Event{}}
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

// Send bir mesajı sohbetin sürecine yazar: süreç yoksa (ilk kez, boşta kapanmış ya da çökmüş) `--resume` ile yeniden başlatılır; tur sürerken de hemen stdin'e
// yazılır (kuyruğa alınır, düşmez). Takipli bir VS Code konuşmasına da yazılabilir: çalışma klasörü oturum satırından gelir.
func (r *Runner) Send(ctx context.Context, sessionID, text string) error {
	text = strings.TrimSpace(text)
	if text == "" || len(text) > maxPrompt {
		return fmt.Errorf("%w: mesaj boş olamaz ve %d KiB'ı aşamaz", ErrInvalid, maxPrompt>>10)
	}
	c, err := r.conv(ctx, sessionID)
	if err != nil {
		return err
	}
	c.mu.Lock()
	// Boşta kapanmakta olan süreç bitene dek beklenir; sonra `--resume` ile yeniden başlatılır.
	for c.p != nil && c.p.closing {
		closing := c.p
		c.mu.Unlock()
		<-closing.done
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
	started := c.sendLocked(text)
	c.mu.Unlock()
	_ = r.cfg.Sessions.MarkChatWebRun(ctx, sessionID)
	if started {
		r.cfg.Sessions.SetChatState(ctx, sessionID, domain.AgentWorking)
	}
	return nil
}

// Interrupt çalışan turu durdurur (süreç açık kalır).
func (r *Runner) Interrupt(ctx context.Context, sessionID string) error {
	c, err := r.conv(ctx, sessionID)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.p == nil {
		return ErrNotRunning
	}
	c.p.seq++
	c.writeLocked(interruptLine(fmt.Sprintf("int-%d", c.p.seq)))
	c.emit(Event{Type: EventInterrupted})
	return nil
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
	c.writeLocked(line)
	delete(p.pending, requestID)
	for i, id := range p.order {
		if id == requestID {
			p.order = append(p.order[:i], p.order[i+1:]...)
			break
		}
	}
	more := len(p.pending) > 0
	c.emit(Event{Type: EventApprovalDone, RequestID: requestID})
	c.mu.Unlock()
	if !more {
		r.cfg.Sessions.SetChatState(ctx, sessionID, domain.AgentWorking)
	}
	return nil
}

// Subscribe sohbetin olaylarına abone olur; dönen işlev aboneliği kapatır. Yavaş abone olay kaçırır (sayfa konuşma dosyasından yeniden okuyabilir).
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

// State sohbetin anlık durumunu döner (bilinmeyen oturum için boş durum).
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
	state := State{PendingApprovals: []Approval{}, LastError: c.lastError, CostUSD: c.cost}
	if c.p != nil {
		state.Running, state.Turn = true, c.p.turn
		for _, id := range c.p.order {
			state.PendingApprovals = append(state.PendingApprovals, c.p.pending[id].Approval)
		}
	}
	return state
}

// Close bütün süreçleri kapatır: stdin kapanır, süreç grubuna SIGTERM gider, süre dolarsa SIGKILL.
func (r *Runner) Close() {
	r.mu.Lock()
	r.closed = true
	var procs []*proc
	for _, c := range r.convs {
		c.mu.Lock()
		if c.p != nil {
			c.p.closing = true
			procs = append(procs, c.p)
		}
		c.mu.Unlock()
	}
	r.mu.Unlock()
	for _, p := range procs {
		_ = p.stdin.Close()
		signalGroup(p.cmd, syscall.SIGTERM)
	}
	for _, p := range procs {
		select {
		case <-p.done:
		case <-time.After(killGrace):
			signalGroup(p.cmd, syscall.SIGKILL)
			<-p.done
		}
	}
}

func signalGroup(cmd *exec.Cmd, sig syscall.Signal) {
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, sig)
	}
}

// ---- süreç yaşam döngüsü ----

// spawnLocked süreci başlatır ve initialize satırını yazar (c.mu tutulurken çağrılır).
func (c *conv) spawnLocked(resume bool) error {
	if c.r.closed {
		return fmt.Errorf("%w: AgentShell kapanıyor", ErrInvalid)
	}
	path, _, err := c.r.cfg.CLI(context.Background())
	if err != nil {
		return err
	}
	title, model := c.explicitTitle, c.model
	if resume {
		title, model = "", c.model
	}
	args, err := buildArgs(c.id, resume, model, c.mode, title)
	if err != nil {
		return err
	}
	cmd := exec.Command(path, args...)
	cmd.Dir = c.cwd
	cmd.Env = append(os.Environ(), c.r.cfg.Env...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	p := &proc{cmd: cmd, stdin: stdin, pending: map[string]*pendingApproval{}, stderr: &tail{}, done: make(chan struct{}), initID: "init-" + newUUID()[:8]}
	cmd.Stderr = p.stderr
	if err = cmd.Start(); err != nil {
		return fmt.Errorf("claude başlatılamadı: %w", err)
	}
	c.p, c.lastError = p, ""
	p.runID = c.r.cfg.Sessions.ChatRunStarted(context.Background(), c.id, c.cwd, cmd.Process.Pid)
	p.idle = time.AfterFunc(c.r.cfg.IdleTimeout, func() { c.idleClose(p) })
	// Süreç initialize isteğini ister (2.1.317+); onaylanana ya da süre dolana dek mesajlar kuyrukta bekler.
	_, _ = stdin.Write(initializeLine(p.initID))
	time.AfterFunc(c.r.cfg.InitTimeout, func() {
		c.mu.Lock()
		c.markReadyLocked(p)
		c.mu.Unlock()
	})
	go func() {
		c.readStdout(p, stdout)
		err := cmd.Wait()
		c.onExit(p, err)
	}()
	state := c.stateLocked()
	c.emit(Event{Type: EventState, State: &state})
	return nil
}

func (c *conv) markReadyLocked(p *proc) {
	if p.ready || c.p != p {
		return
	}
	p.ready = true
	for _, line := range p.queue {
		_, _ = p.stdin.Write(line)
	}
	p.queue = nil
}

// writeLocked bir satırı sürece yazar; süreç henüz hazır değilse kuyruğa alır.
func (c *conv) writeLocked(line []byte) {
	p := c.p
	if p == nil {
		return
	}
	if !p.ready {
		p.queue = append(p.queue, line)
		return
	}
	_, _ = p.stdin.Write(line)
}

// sendLocked bir kullanıcı mesajını yazar ve turu başlatılmış sayar; yeni bir tur başladıysa true döner (çağıran kilidi bırakınca durumu "çalışıyor" yazar).
func (c *conv) sendLocked(text string) bool {
	p := c.p
	if p == nil {
		return false
	}
	c.touchLocked(p)
	c.writeLocked(userLine(text))
	started := !p.turn
	p.turn = true
	c.emit(Event{Type: EventUserMessage, Text: text})
	return started
}

func (c *conv) touchLocked(p *proc) {
	if p.idle != nil {
		p.idle.Reset(c.r.cfg.IdleTimeout)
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
		p.idle.Reset(c.r.cfg.IdleTimeout)
		c.mu.Unlock()
		return
	}
	p.closing = true
	_ = p.stdin.Close()
	c.mu.Unlock()
	time.AfterFunc(killGrace, func() {
		select {
		case <-p.done:
		default:
			signalGroup(p.cmd, syscall.SIGTERM)
		}
	})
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

// onExit süreç çıkınca kayıtları kapatır: bekleyen onaylar düşer, hata varsa stderr kuyruğu LastError olur.
func (c *conv) onExit(p *proc, waitErr error) {
	c.mu.Lock()
	if p.idle != nil {
		p.idle.Stop()
	}
	hadTurn := p.turn || len(p.pending) > 0
	if c.p == p {
		c.p = nil
	}
	failure := ""
	if waitErr != nil && !p.closing {
		failure = p.stderr.String()
		if failure == "" {
			failure = waitErr.Error()
		}
		c.lastError = failure
	}
	state := c.stateLocked()
	c.mu.Unlock()
	close(p.done) // c.p artık nil: bekleyen Send yeniden başlatabilir
	c.emit(Event{Type: EventExit, Error: failure, State: &state})
	c.r.cfg.Sessions.ChatRunEnded(context.Background(), p.runID, failure)
	// AgentShell kapanırken yarım kalan tur "sırada sen"e çevrilmez: satır çalışıyor kalır ki açılışta Recover onu yarım kalmış olarak işaretlesin.
	if hadTurn && !c.r.isClosed() {
		c.r.cfg.Sessions.SetChatState(context.Background(), c.id, domain.AgentYourTurn)
	}
}

func (r *Runner) isClosed() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.closed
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
	case "control_response":
		if line.RequestID == "" {
			var inner struct {
				RequestID string `json:"request_id"`
			}
			_ = json.Unmarshal(line.Response, &inner)
			line.RequestID = inner.RequestID
		}
		if line.RequestID == p.initID {
			c.mu.Lock()
			c.markReadyLocked(p)
			c.mu.Unlock()
		}
	case "result":
		c.mu.Lock()
		// total_cost_usd konuşmanın o ana dek toplamıdır (devam ettirilen süreç de bütününü bildirir): toplanmaz, son değer geçerlidir.
		if line.TotalCostUSD > 0 {
			c.cost = line.TotalCostUSD
		}
		p.turn = false
		still := len(p.pending) > 0
		c.touchLocked(p)
		cost := c.cost
		c.mu.Unlock()
		c.emit(Event{Type: EventResult, CostUSD: cost, IsError: line.IsError, TerminalReason: line.TerminalReason})
		if !still {
			c.r.cfg.Sessions.SetChatState(context.Background(), c.id, domain.AgentYourTurn)
		}
	}
}

func (c *conv) handleRequest(p *proc, line incoming) {
	approval, ok := parseApproval(line.RequestID, line.Request, time.Now().UTC())
	if !ok {
		// Tanımadığımız bir istek: süreç yanıt beklerken takılmasın diye hata yanıtı verilir.
		c.mu.Lock()
		c.writeLocked(errorResponseLine(line.RequestID, "desteklenmiyor"))
		c.mu.Unlock()
		return
	}
	var req canUseTool
	_ = json.Unmarshal(line.Request, &req)
	c.mu.Lock()
	p.pending[approval.RequestID] = &pendingApproval{Approval: approval, raw: req.Input}
	p.order = append(p.order, approval.RequestID)
	c.touchLocked(p)
	c.mu.Unlock()
	c.r.cfg.Sessions.SetChatState(context.Background(), c.id, domain.AgentNeedsApproval)
	c.emit(Event{Type: EventApproval, Approval: &approval})
}

func (c *conv) emitTouch(p *proc, e Event) {
	c.mu.Lock()
	c.touchLocked(p)
	c.mu.Unlock()
	c.emit(e)
}

// emit olayı abonelere yollar (bloklamaz).
func (c *conv) emit(e Event) {
	e.SessionID, e.At = c.id, time.Now().UTC()
	if e.Type == EventState && e.State == nil {
		c.mu.Lock()
		state := c.stateLocked()
		c.mu.Unlock()
		e.State = &state
	}
	c.subsMu.RLock()
	defer c.subsMu.RUnlock()
	for _, ch := range c.subs {
		select {
		case ch <- e:
		default:
		}
	}
}
