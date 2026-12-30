package chat

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeSessions Sessions dikiş yerinin bellekteki sahtesidir: yapılan çağrıları kaydeder.
type fakeSessions struct {
	mu         sync.Mutex
	registered map[string][2]string // id -> {title, workItem}
	cwds       map[string]string
	webRun     map[string]bool
	states     map[string][]string
	runs       map[string]string // runID -> failure ("" = tamamlandı), "-" = açık
	runCount   int
	lost       []string
	failReg    error
	// modes saklı izin kipleri; modeRows "İzin modu" satırı yazılan (announce açık) çağrılardır.
	modes    map[string]string
	modeRows []string
}

func newFakeSessions() *fakeSessions {
	return &fakeSessions{registered: map[string][2]string{}, cwds: map[string]string{}, webRun: map[string]bool{}, states: map[string][]string{}, runs: map[string]string{}, modes: map[string]string{}}
}

func (f *fakeSessions) RegisterChat(_ context.Context, id, title, cwd, workItem string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failReg != nil {
		return f.failReg
	}
	f.registered[id], f.cwds[id], f.webRun[id] = [2]string{title, workItem}, cwd, true
	return nil
}

func (f *fakeSessions) ChatSession(_ context.Context, id string) (string, bool, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	cwd, ok := f.cwds[id]
	if !ok {
		return "", false, false, ErrUnknownSession
	}
	return cwd, true, f.webRun[id], nil
}

func (f *fakeSessions) MarkChatWebRun(_ context.Context, id string) error {
	f.mu.Lock()
	f.webRun[id] = true
	f.mu.Unlock()
	return nil
}

func (f *fakeSessions) SetChatState(_ context.Context, id, state string) {
	f.mu.Lock()
	f.states[id] = append(f.states[id], state)
	f.mu.Unlock()
}

func (f *fakeSessions) ChatRunStarted(_ context.Context, _, _ string, _ int) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runCount++
	id := "run-" + string(rune('a'+f.runCount))
	f.runs[id] = "-"
	return id
}

func (f *fakeSessions) ChatRunEnded(_ context.Context, runID, failure string) {
	f.mu.Lock()
	f.runs[runID] = failure
	f.mu.Unlock()
}

func (f *fakeSessions) LostChats(context.Context) []string { return f.lost }

func (f *fakeSessions) ChatPermissionMode(_ context.Context, id string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.modes[id]
}

func (f *fakeSessions) SetChatPermissionMode(_ context.Context, id, mode string, announce bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.modes[id] = mode
	if announce {
		f.modeRows = append(f.modeRows, id+":"+mode)
	}
	return nil
}

func (f *fakeSessions) lastState(id string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if s := f.states[id]; len(s) > 0 {
		return s[len(s)-1]
	}
	return ""
}

func (f *fakeSessions) sawState(id, state string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, s := range f.states[id] {
		if s == state {
			return true
		}
	}
	return false
}

type harness struct {
	t        *testing.T
	sessions *fakeSessions
	runner   *Runner
	log      string
	cwd      string
}

func newHarness(t *testing.T, tune func(*Config)) *harness {
	t.Helper()
	script, err := filepath.Abs(filepath.Join("testdata", "fake-claude.sh"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	h := &harness{t: t, sessions: newFakeSessions(), log: filepath.Join(dir, "fake.log"), cwd: dir}
	cfg := Config{
		Sessions: h.sessions,
		CLI:      func(context.Context) (string, string, error) { return script, SourceSetting, nil },
		Env:      []string{"FAKE_LOG=" + h.log},
	}
	if tune != nil {
		tune(&cfg)
	}
	h.runner = NewRunner(cfg)
	t.Cleanup(h.runner.Close)
	return h
}

func (h *harness) spec(prompt string) StartSpec { return StartSpec{Cwd: h.cwd, Prompt: prompt} }

func (h *harness) logLines() []string {
	data, _ := os.ReadFile(h.log)
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

func (h *harness) waitLog(what, contains string) {
	h.t.Helper()
	eventually(h.t, what, func() bool { return strings.Contains(strings.Join(h.logLines(), "\n"), contains) })
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("zamanında gerçekleşmedi: %s", what)
}

// collector bir sohbetin olaylarını toplar.
type collector struct {
	mu     sync.Mutex
	events []Event
	cancel func()
}

func (h *harness) collect(id string) *collector {
	h.t.Helper()
	ch, cancel, err := h.runner.Subscribe(context.Background(), id)
	if err != nil {
		h.t.Fatal(err)
	}
	c := &collector{cancel: cancel}
	go func() {
		for e := range ch {
			c.mu.Lock()
			c.events = append(c.events, e)
			c.mu.Unlock()
		}
	}()
	h.t.Cleanup(cancel)
	return c
}

func (c *collector) find(kind string) *Event {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := range c.events {
		if c.events[i].Type == kind {
			e := c.events[i]
			return &e
		}
	}
	return nil
}

func (c *collector) count(kind string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, e := range c.events {
		if e.Type == kind {
			n++
		}
	}
	return n
}

func (c *collector) wait(t *testing.T, kind string) Event {
	t.Helper()
	var found *Event
	eventually(t, "olay: "+kind, func() bool { found = c.find(kind); return found != nil })
	return *found
}

// startAndCollect Start çağrısını abonelik açıkken yapar: olaylar Start'tan hemen sonra gelebilir, bu yüzden abonelik oturum kimliği belli olunca (Start dönünce) açılırsa
// ilk olaylar kaçabilir. Sahte hızlı yanıt verdiği için testler olayları State ve konuşma dosyasından değil abonelikten okur; bu yüzden başlangıç mesajı olayları yeniden
// gönderilir: ilk olaylar kaçarsa test ikinci bir Send ile tamamlanır (bkz. startAndWait).
func (h *harness) start(prompt string) string {
	h.t.Helper()
	id, err := h.runner.Start(context.Background(), h.spec(prompt))
	if err != nil {
		h.t.Fatal(err)
	}
	return id
}

func TestStartOpensTheFilesFolder(t *testing.T) {
	h := newHarness(t, func(cfg *Config) { cfg.FilesDir = "/data/files" })
	h.start("merhaba")
	h.waitLog("süreç başladı", "ARGV")
	if argv := h.logLines()[0]; !strings.Contains(argv, "--add-dir=/data/files") {
		t.Fatalf("argv = %q", argv)
	}
}

func TestStartSpawnsWithSessionIDAndStdinPrompt(t *testing.T) {
	h := newHarness(t, nil)
	id := h.start("merhaba dünya SECRETPROMPT")
	h.waitLog("istem stdin'e yazıldı", "SECRETPROMPT")
	lines := h.logLines()
	argv := lines[0]
	if !strings.HasPrefix(argv, "ARGV -p --input-format stream-json --output-format stream-json --verbose --permission-prompt-tool stdio") || !strings.Contains(argv, "--session-id="+id) {
		t.Fatalf("argv = %q", argv)
	}
	// İstem komut satırında asla yoktur; başlık bayrağı yalnız açıkça verilen başlıkla gelir.
	if strings.Contains(argv, "SECRETPROMPT") || strings.Contains(argv, "--name") || strings.Contains(argv, "--resume") || strings.Contains(argv, "--model") {
		t.Errorf("argv istem ya da gereksiz bayrak taşıyor: %q", argv)
	}
	// stdin'in ilk satırı initialize (2.1.317+), sonra istem.
	if !strings.HasPrefix(lines[1], `STDIN {"request":{"subtype":"initialize"},"request_id":"init-`) || !strings.Contains(lines[1], `"type":"control_request"`) {
		t.Errorf("ilk stdin satırı initialize olmalı: %q", lines[1])
	}
	if !strings.Contains(lines[2], `"type":"user"`) || !strings.Contains(lines[2], "SECRETPROMPT") {
		t.Errorf("ikinci stdin satırı kullanıcı mesajı olmalı: %q", lines[2])
	}
	// Oturum satırı süreçten önce yazılır; başlık istemin ilk satırından türer ve süreç komut satırına gitmez.
	h.sessions.mu.Lock()
	reg := h.sessions.registered[id]
	h.sessions.mu.Unlock()
	if reg[0] != "merhaba dünya SECRETPROMPT" {
		t.Errorf("satır başlığı: %q", reg[0])
	}
	eventually(t, "tur bitti", func() bool { return h.sessions.lastState(id) == "your_turn" })
	if !h.sessions.sawState(id, "working") {
		t.Error("tur sırasında çalışıyor durumu yazılmalı")
	}
	// Açık başlık, model ve izin kipi yalnız verildiyse bayrak olur.
	h2 := newHarness(t, nil)
	if _, err := h2.runner.Start(context.Background(), StartSpec{Cwd: h2.cwd, Prompt: "x", Title: "Benim başlığım", Model: "haiku", PermissionMode: "acceptEdits"}); err != nil {
		t.Fatal(err)
	}
	h2.waitLog("argv", "ARGV")
	argv2 := h2.logLines()[0]
	for _, want := range []string{"--name=Benim başlığım", "--model=haiku", "--permission-mode=acceptEdits"} {
		if !strings.Contains(argv2, want) {
			t.Errorf("argv %q içinde %q yok", argv2, want)
		}
	}
}

func TestSendWhileRunningQueues(t *testing.T) {
	h := newHarness(t, nil)
	id := h.start("SLOW başla")
	h.waitLog("ilk istem", "SLOW")
	eventually(t, "tur sürüyor", func() bool { st, _ := h.runner.State(context.Background(), id); return st.Running && st.Turn })
	// Tur sürerken gönderilen mesaj hemen stdin'e yazılır (kuyrukta bekleyip düşmez) ve sırayla gelir.
	for _, text := range []string{"ikinci", "üçüncü"} {
		if err := h.runner.Send(context.Background(), id, text); err != nil {
			t.Fatal(err)
		}
	}
	h.waitLog("üçüncü mesaj", "üçüncü")
	var users []string
	for _, line := range h.logLines() {
		if strings.HasPrefix(line, "STDIN") && strings.Contains(line, `"type":"user"`) {
			users = append(users, line)
		}
	}
	if len(users) != 3 || !strings.Contains(users[0], "SLOW") || !strings.Contains(users[1], "ikinci") || !strings.Contains(users[2], "üçüncü") {
		t.Fatalf("kullanıcı mesajları sırayla yazılmalı: %v", users)
	}
	// Süreç tek: argv bir kez yazıldı.
	argvs := 0
	for _, line := range h.logLines() {
		if strings.HasPrefix(line, "ARGV") {
			argvs++
		}
	}
	if argvs != 1 {
		t.Errorf("tek süreç beklenirdi: %d", argvs)
	}
	if err := h.runner.Send(context.Background(), id, "   "); !errors.Is(err, ErrInvalid) {
		t.Errorf("boş mesaj: %v", err)
	}
}

func TestResumeAfterIdleClose(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.IdleTimeout = 250 * time.Millisecond })
	id := h.start("ilk")
	eventually(t, "tur bitti", func() bool { return h.sessions.lastState(id) == "your_turn" })
	eventually(t, "süreç boşta kapandı", func() bool { st, _ := h.runner.State(context.Background(), id); return !st.Running })
	h.sessions.mu.Lock()
	ended := 0
	for _, failure := range h.sessions.runs {
		if failure == "" {
			ended++
		}
	}
	h.sessions.mu.Unlock()
	if ended != 1 {
		t.Errorf("Run tamamlandı olarak kapanmalı (hata değil): %v", h.sessions.runs)
	}
	events := h.collect(id)
	if err := h.runner.Send(context.Background(), id, "tekrar"); err != nil {
		t.Fatal(err)
	}
	events.wait(t, EventAssistant)
	var argvs []string
	for _, line := range h.logLines() {
		if strings.HasPrefix(line, "ARGV") {
			argvs = append(argvs, line)
		}
	}
	if len(argvs) != 2 || !strings.Contains(argvs[0], "--session-id="+id) || !strings.Contains(argvs[1], "--resume="+id) || strings.Contains(argvs[1], "--session-id") {
		t.Fatalf("ikinci süreç --resume ile başlamalı: %v", argvs)
	}
	st, _ := h.runner.State(context.Background(), id)
	if st.LastError != "" {
		t.Errorf("boşta kapanma hata değil: %q", st.LastError)
	}
}

func TestInterruptSendsControlRequest(t *testing.T) {
	h := newHarness(t, nil)
	id := h.start("SLOW uzun iş")
	eventually(t, "tur sürüyor", func() bool { st, _ := h.runner.State(context.Background(), id); return st.Running && st.Turn })
	events := h.collect(id)
	if err := h.runner.Interrupt(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	h.waitLog("interrupt satırı", `"subtype":"interrupt"`)
	result := events.wait(t, EventResult)
	if !result.IsError || result.TerminalReason != "aborted_streaming" {
		t.Errorf("result = %+v", result)
	}
	// Süreç açık kalır: sonraki mesaj aynı süreçle çalışır.
	st, _ := h.runner.State(context.Background(), id)
	if !st.Running || st.Turn {
		t.Errorf("state = %+v", st)
	}
	if err := h.runner.Interrupt(context.Background(), "yok"); !errors.Is(err, ErrUnknownSession) {
		t.Errorf("bilinmeyen oturum: %v", err)
	}
}

func TestApprovalRoundTrip(t *testing.T) {
	h := newHarness(t, nil)
	id, err := h.startWith(StartSpec{Prompt: "NEEDAPPROVAL dosya oluştur"})
	if err != nil {
		t.Fatal(err)
	}
	events := h.collectNow(id)
	approvalEvent := events.wait(t, EventApproval)
	a := approvalEvent.Approval
	// Gerçek 2.1.340 Write isteği (kaydedilmiş fixture).
	if a == nil || a.RequestID != "req-approval-1" || a.ToolName != "Write" || a.ToolUseID != "toolu_write_allow" || a.Description != "a.txt" ||
		!strings.Contains(string(a.Input), `"file_path":"/work/project/a.txt"`) || !strings.Contains(string(a.Input), `"content":"hello"`) {
		t.Fatalf("approval = %+v", a)
	}
	st, _ := h.runner.State(context.Background(), id)
	if len(st.PendingApprovals) != 1 || st.PendingApprovals[0].RequestID != "req-approval-1" {
		t.Fatalf("bekleyen onay: %+v", st.PendingApprovals)
	}
	eventually(t, "needs_approval yazıldı", func() bool { return h.sessions.lastState(id) == "needs_approval" })
	if err = h.runner.Decide(context.Background(), id, "yok", Decision{Behavior: "allow"}); !errors.Is(err, ErrNoApproval) {
		t.Errorf("olmayan istek: %v", err)
	}
	if err = h.runner.Decide(context.Background(), id, "req-approval-1", Decision{Behavior: "belki"}); !errors.Is(err, ErrInvalid) {
		t.Errorf("geçersiz karar: %v", err)
	}
	if err = h.runner.Decide(context.Background(), id, "req-approval-1", Decision{Behavior: "allow"}); err != nil {
		t.Fatal(err)
	}
	events.wait(t, EventToolResult)
	events.wait(t, EventResult)
	// control_response özgün girdiyi aynen geri verir.
	var decision string
	for _, line := range h.logLines() {
		if strings.Contains(line, `"type":"control_response"`) {
			decision = line
		}
	}
	for _, want := range []string{`"request_id":"req-approval-1"`, `"behavior":"allow"`, `"updatedInput":{"content":"hello","file_path":"/work/project/a.txt"}`} {
		if !strings.Contains(decision, want) {
			t.Errorf("karar satırı %q içermiyor: %s", want, decision)
		}
	}
	st, _ = h.runner.State(context.Background(), id)
	if len(st.PendingApprovals) != 0 {
		t.Errorf("state = %+v", st)
	}
	if !h.sessions.sawState(id, "working") || h.sessions.lastState(id) != "your_turn" {
		t.Errorf("durumlar: %v", h.sessions.states[id])
	}

	// Red gerekçeyle gider.
	h2 := newHarness(t, nil)
	id2, _ := h2.startWith(StartSpec{Prompt: "NEEDAPPROVAL ikinci"})
	events2 := h2.collectNow(id2)
	events2.wait(t, EventApproval)
	// Meydan'daki pencere aynı isteği kesilmemiş girdisiyle görür.
	if asks := h2.runner.Asks(id2); len(asks) != 1 || asks[0].ID != "req-approval-1" || asks[0].Tool != "Write" || !strings.Contains(string(asks[0].Input), `"hello"`) || h2.runner.Asks("yok") != nil {
		t.Fatalf("bekleyen izinler = %+v", asks)
	}
	if err = h2.runner.Decide(context.Background(), id2, "req-approval-1", Decision{Behavior: "deny", Message: "izin yok"}); err != nil {
		t.Fatal(err)
	}
	events2.wait(t, EventResult)
	var deny string
	for _, line := range h2.logLines() {
		if strings.Contains(line, `"behavior":"deny"`) {
			deny = line
		}
	}
	if !strings.Contains(deny, `"message":"izin yok"`) || !strings.Contains(deny, `"subtype":"success"`) {
		t.Errorf("deny satırı: %q", deny)
	}
}

func TestAskUserQuestionAnswers(t *testing.T) {
	h := newHarness(t, nil)
	id, _ := h.startWith(StartSpec{Prompt: "ASKQ veritabanı seç"})
	events := h.collectNow(id)
	approval := events.wait(t, EventApproval).Approval
	if approval == nil || approval.ToolName != "AskUserQuestion" || len(approval.Questions) != 1 || approval.Questions[0].Question != "Which database?" ||
		len(approval.Questions[0].Options) != 2 || approval.Questions[0].Options[1].Label != "SQLite" || approval.InputSummary != "Soru: Which database?" {
		t.Fatalf("approval = %+v", approval)
	}
	// Yanıtsız allow reddedilir, kayıt bekleyen kalır.
	if err := h.runner.Decide(context.Background(), id, "req-ask-1", Decision{Behavior: "allow"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("yanıtsız: %v", err)
	}
	if err := h.runner.Decide(context.Background(), id, "req-ask-1", Decision{Behavior: "allow", Answers: map[string]string{"Which database?": "SQLite", "başka": "yok sayılır"}}); err != nil {
		t.Fatal(err)
	}
	events.wait(t, EventResult)
	var decision string
	for _, line := range h.logLines() {
		if strings.Contains(line, `"type":"control_response"`) {
			decision = line
		}
	}
	if !strings.Contains(decision, `"answers":{"Which database?":"SQLite"}`) || !strings.Contains(decision, `"questions":[`) || strings.Contains(decision, "başka") {
		t.Errorf("karar satırı: %s", decision)
	}
}

func TestProcessExitReportsStderr(t *testing.T) {
	h := newHarness(t, nil)
	id, _ := h.startWith(StartSpec{Prompt: "FAILNOW"})
	events := h.collectNow(id)
	exit := events.wait(t, EventExit)
	if !strings.Contains(exit.Error, "boom: claude failed to start the turn") || exit.State == nil || exit.State.Running {
		t.Fatalf("exit = %+v", exit)
	}
	st, _ := h.runner.State(context.Background(), id)
	if st.Running || !strings.Contains(st.LastError, "boom") {
		t.Errorf("state = %+v", st)
	}
	eventually(t, "Run hata ile kapandı", func() bool {
		h.sessions.mu.Lock()
		defer h.sessions.mu.Unlock()
		for _, failure := range h.sessions.runs {
			if strings.Contains(failure, "exit status 3") {
				return true
			}
		}
		return false
	})
	eventually(t, "durum sırada-sende", func() bool { return h.sessions.lastState(id) == "your_turn" })
	// Sonraki mesaj süreci yeniden başlatır ve hatayı temizler.
	if err := h.runner.Send(context.Background(), id, "tekrar dene"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "yeniden başlatıldı", func() bool {
		n := 0
		for _, line := range h.logLines() {
			if strings.HasPrefix(line, "ARGV") && strings.Contains(line, "--resume="+id) {
				n++
			}
		}
		return n == 1
	})
}

func TestTwoStartsTwoSessions(t *testing.T) {
	h := newHarness(t, nil)
	var wg sync.WaitGroup
	ids := make([]string, 2)
	for i := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			id, err := h.runner.Start(context.Background(), h.spec("SLOW eşzamanlı"))
			if err != nil {
				t.Error(err)
			}
			ids[i] = id
		}()
	}
	wg.Wait()
	if ids[0] == "" || ids[1] == "" || ids[0] == ids[1] {
		t.Fatalf("iki ayrı oturum bekleniyordu: %v", ids)
	}
	eventually(t, "iki süreç", func() bool {
		n := 0
		for _, line := range h.logLines() {
			if strings.HasPrefix(line, "ARGV") {
				n++
			}
		}
		return n == 2
	})
	argv := strings.Join(h.logLines(), "\n")
	for _, id := range ids {
		if strings.Count(argv, "--session-id="+id) != 1 {
			t.Errorf("her oturumun kendi süreci olmalı: %s", id)
		}
	}
	h.sessions.mu.Lock()
	defer h.sessions.mu.Unlock()
	if len(h.sessions.registered) != 2 || len(h.sessions.runs) != 2 {
		t.Errorf("iki satır ve iki Run: %d %d", len(h.sessions.registered), len(h.sessions.runs))
	}
}

func TestNoBypassFlags(t *testing.T) {
	h := newHarness(t, nil)
	for _, mode := range []string{"bypassPermissions", "manual", "--dangerously-skip-permissions", "plan --foo", "BYPASSPERMISSIONS", "Auto", "dontask"} {
		if _, err := h.runner.Start(context.Background(), StartSpec{Cwd: h.cwd, Prompt: "x", PermissionMode: mode}); !errors.Is(err, ErrInvalid) {
			t.Errorf("izin kipi %q reddedilmeli: %v", mode, err)
		}
	}
	for _, model := range []string{"--dangerously-skip-permissions", "a b", "$(rm)", ""} {
		if model == "" {
			continue
		}
		if _, err := h.runner.Start(context.Background(), StartSpec{Cwd: h.cwd, Prompt: "x", Model: model}); !errors.Is(err, ErrInvalid) {
			t.Errorf("model %q reddedilmeli: %v", model, err)
		}
	}
	// Reddedilenler süreç başlatmadı ve oturum satırı yazmadı.
	if _, err := os.Stat(h.log); err == nil {
		t.Errorf("hiçbir süreç başlamamalıydı: %v", h.logLines())
	}
	h.sessions.mu.Lock()
	registered := len(h.sessions.registered)
	h.sessions.mu.Unlock()
	if registered != 0 {
		t.Errorf("reddedilen istek satır yazmamalı: %d", registered)
	}
	// İzinli kipler: default bayrak eklemez, acceptEdits ve plan eklenir; hiçbir argv bypass içermez.
	for _, mode := range []string{"", "default", "acceptEdits", "plan"} {
		if _, err := h.runner.Start(context.Background(), StartSpec{Cwd: h.cwd, Prompt: "x", PermissionMode: mode}); err != nil {
			t.Fatalf("%q: %v", mode, err)
		}
	}
	eventually(t, "dört süreç", func() bool {
		n := 0
		for _, line := range h.logLines() {
			if strings.HasPrefix(line, "ARGV") {
				n++
			}
		}
		return n == 4
	})
	all := strings.Join(h.logLines(), "\n")
	for _, bad := range []string{"bypassPermissions", "dangerously", "skip-permissions"} {
		if strings.Contains(all, bad) {
			t.Errorf("argv %q içermemeli", bad)
		}
	}
	if strings.Count(all, "--permission-mode=acceptEdits") != 1 || strings.Count(all, "--permission-mode=plan") != 1 || strings.Count(all, "--permission-mode=default") != 2 || strings.Count(all, "--permission-mode=") != 4 {
		t.Errorf("izin kipi bayrakları: %s", all)
	}
}

func TestUnsupportedControlRequestGetsErrorResponse(t *testing.T) {
	h := newHarness(t, nil)
	id, _ := h.startWith(StartSpec{Prompt: "UNSUPPORTED"})
	events := h.collectNow(id)
	events.wait(t, EventResult)
	h.waitLog("hata yanıtı", `"request_id":"req-unsupported-1"`)
	var response string
	for _, line := range h.logLines() {
		if strings.Contains(line, "req-unsupported-1") && strings.Contains(line, "control_response") {
			response = line
		}
	}
	if !strings.Contains(response, `"subtype":"error"`) {
		t.Errorf("desteklenmeyen istek hata yanıtı almalı: %q", response)
	}
}

func TestRecoverMarksLostTurn(t *testing.T) {
	h := newHarness(t, nil)
	lostID := newUUID()
	h.sessions.cwds[lostID] = h.cwd
	h.sessions.webRun[lostID] = true
	h.sessions.lost = []string{lostID}
	h.runner.Recover(context.Background())
	st, err := h.runner.State(context.Background(), lostID)
	if err != nil || st.LastError != LostTurnMessage || st.Running {
		t.Fatalf("state = %+v err=%v", st, err)
	}
	if h.sessions.lastState(lostID) != "your_turn" {
		t.Errorf("durum: %v", h.sessions.states[lostID])
	}
}

func TestStartFailuresLeaveNoDanglingState(t *testing.T) {
	h := newHarness(t, func(c *Config) {
		c.CLI = func(context.Context) (string, string, error) { return "", SourcePath, ErrCLINotFound }
	})
	if _, err := h.runner.Start(context.Background(), h.spec("x")); !errors.Is(err, ErrCLINotFound) {
		t.Fatalf("claude yok: %v", err)
	}
	h.sessions.mu.Lock()
	if len(h.sessions.registered) != 0 {
		t.Error("claude yokken oturum satırı yazılmamalı")
	}
	h.sessions.mu.Unlock()
	h2 := newHarness(t, nil)
	for name, spec := range map[string]StartSpec{
		"göreli klasör": {Cwd: "relative", Prompt: "x"}, "olmayan klasör": {Cwd: "/yok/yok", Prompt: "x"}, "boş istem": {Cwd: h2.cwd, Prompt: "  "},
	} {
		if _, err := h2.runner.Start(context.Background(), spec); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Spawn hatası (çalıştırılamayan ikili): satır ended olur, sohbet bellekten düşer.
	bad := filepath.Join(t.TempDir(), "claude")
	_ = os.WriteFile(bad, []byte("not executable"), 0o600)
	h3 := newHarness(t, func(c *Config) {
		c.CLI = func(context.Context) (string, string, error) { return bad, SourceSetting, nil }
	})
	if _, err := h3.runner.Start(context.Background(), h3.spec("x")); err == nil {
		t.Fatal("çalıştırılamayan ikili hata vermeli")
	}
	h3.sessions.mu.Lock()
	var id string
	for k := range h3.sessions.registered {
		id = k
	}
	h3.sessions.mu.Unlock()
	if id == "" || h3.sessions.lastState(id) != "ended" {
		t.Errorf("spawn hatasında satır ended olmalı: %q %v", id, h3.sessions.states)
	}
}

func TestCloseStopsEveryProcess(t *testing.T) {
	h := newHarness(t, nil)
	id := h.start("SLOW kapanış")
	eventually(t, "çalışıyor", func() bool { st, _ := h.runner.State(context.Background(), id); return st.Running })
	h.runner.Close()
	st, _ := h.runner.State(context.Background(), id)
	if st.Running {
		t.Error("Close sonrası süreç kalmamalı")
	}
	// Yarım kalan tur "sırada sen" olmaz: satır çalışıyor kalır, açılışta Recover yarım kalmış diye işaretler.
	if h.sessions.sawState(id, "your_turn") || h.sessions.lastState(id) != "working" {
		t.Errorf("kapanışta yarım tur durumu korunmalı: %v", h.sessions.states[id])
	}
	if _, err := h.runner.Start(context.Background(), h.spec("x")); err == nil {
		t.Error("kapanmış çalıştırıcı yeni süreç başlatmamalı")
	}
}

// startWith abonelik açılmadan Start çağırır ama oturum kimliği hemen alınabildiği için olayları yakalamak üzere önceden bir "ısınma" yapar:
// sahte yanıtlar süreç başladıktan en az bir okuma turu sonra gelir; yine de kaçırılabilecek olaylar için testler State'e ve stdin günlüğüne de bakar.
func (h *harness) startWith(spec StartSpec) (string, error) {
	if spec.Cwd == "" {
		spec.Cwd = h.cwd
	}
	return h.runner.Start(context.Background(), spec)
}

func (h *harness) collectNow(id string) *collector { return h.collect(id) }

// Sentezlenmiş Bash isteği: girdideki sır özetten maskelenir, ham girdi ayrıntı görünümü için kalır.
func TestApprovalSummaryMasksSecrets(t *testing.T) {
	h := newHarness(t, nil)
	id, err := h.startWith(StartSpec{Prompt: "NEEDSECRET"})
	if err != nil {
		t.Fatal(err)
	}
	a := h.collectNow(id).wait(t, EventApproval).Approval
	if a == nil || a.ToolName != "Bash" || strings.Contains(a.InputSummary, "supersecretvalue123") || !strings.Contains(a.InputSummary, "touch probe-file.txt") || !strings.Contains(string(a.Input), "supersecretvalue123") {
		t.Errorf("approval = %+v", a)
	}
}

// ---- Sohbet sırasında izin kipi ----

func TestSetModeRejectsBypassAndUnknownModes(t *testing.T) {
	h := newHarness(t, nil)
	id, err := h.runner.Start(context.Background(), h.spec("merhaba"))
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"bypassPermissions", "dangerously-skip-permissions", "manual", "", "bogus"} {
		if _, err := h.runner.SetMode(context.Background(), id, mode); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q reddedilmeli: %v", mode, err)
		}
	}
	// Süreç hiçbir reddedilen kip satırı görmedi ve kayıtlı kip değişmedi.
	if strings.Contains(strings.Join(h.logLines(), "\n"), "set_permission_mode") {
		t.Fatal("reddedilen kip sürece gitmemeli")
	}
	if len(h.sessions.modeRows) != 0 {
		t.Fatalf("satır yazılmamalı: %v", h.sessions.modeRows)
	}
	// Başlatırken de bypass kabul edilmez.
	if _, err := h.runner.Start(context.Background(), StartSpec{Cwd: h.cwd, Prompt: "x", PermissionMode: "bypassPermissions"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("Start bypass: %v", err)
	}
}

func TestSetModeOnALiveProcessSendsTheControlRequestAndWaitsForTheResponse(t *testing.T) {
	h := newHarness(t, nil)
	id, err := h.runner.Start(context.Background(), h.spec("merhaba"))
	if err != nil {
		t.Fatal(err)
	}
	feed, cancel, err := h.runner.Subscribe(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	mode, err := h.runner.SetMode(context.Background(), id, "acceptEdits")
	if err != nil || mode != "acceptEdits" {
		t.Fatalf("SetMode: %q %v", mode, err)
	}
	h.waitLog("control_request", `"mode":"acceptEdits","subtype":"set_permission_mode"`)
	state, _ := h.runner.State(context.Background(), id)
	if state.Mode != "acceptEdits" {
		t.Fatalf("durum kipi: %+v", state)
	}
	if h.sessions.modes[id] != "acceptEdits" {
		t.Fatalf("kalıcı kip: %v", h.sessions.modes)
	}
	// Yanıt ve CLI'nin status satırı aynı kipi bildirir; satır yalnız bir kez yazılır.
	time.Sleep(200 * time.Millisecond)
	h.sessions.mu.Lock()
	rows := append([]string(nil), h.sessions.modeRows...)
	h.sessions.mu.Unlock()
	if len(rows) != 1 || rows[0] != id+":acceptEdits" {
		t.Fatalf("zaman çizelgesi satırları: %v", rows)
	}
	// Abone güncel kipi taşıyan bir durum olayı aldı.
	sawMode := false
	for len(feed) > 0 {
		if e := <-feed; e.Type == EventState && e.State != nil && e.State.Mode == "acceptEdits" {
			sawMode = true
		}
	}
	if !sawMode {
		t.Fatal("durum olayı yeni kipi taşımalı")
	}
}

func TestSetModeIsRefusedByTheCLIAndNothingChanges(t *testing.T) {
	h := newHarness(t, func(cfg *Config) { cfg.Env = append(cfg.Env, "FAKE_REJECT_MODE=1") })
	id, err := h.runner.Start(context.Background(), h.spec("merhaba"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.runner.SetMode(context.Background(), id, "plan"); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "Cannot set permission mode") {
		t.Fatalf("CLI reddi: %v", err)
	}
	state, _ := h.runner.State(context.Background(), id)
	if state.Mode != "default" || len(h.sessions.modeRows) != 0 {
		t.Fatalf("kip değişmemeli: %+v %v", state, h.sessions.modeRows)
	}
}

func TestSetModeWithoutAProcessIsStoredAndUsedAtTheNextSpawn(t *testing.T) {
	h := newHarness(t, nil)
	// VS Code'dan gelen, süreci olmayan takipli oturum.
	id := "11111111-2222-4333-8444-555555555555"
	if err := h.sessions.RegisterChat(context.Background(), id, "eski", h.cwd, ""); err != nil {
		t.Fatal(err)
	}
	mode, err := h.runner.SetMode(context.Background(), id, "plan")
	if err != nil || mode != "plan" {
		t.Fatalf("SetMode: %q %v", mode, err)
	}
	if h.sessions.modes[id] != "plan" || len(h.sessions.modeRows) != 1 {
		t.Fatalf("saklı kip: %v %v", h.sessions.modes, h.sessions.modeRows)
	}
	if strings.Contains(strings.Join(h.logLines(), "\n"), "set_permission_mode") {
		t.Fatal("süreç yokken control_request gitmemeli")
	}
	// Sonraki mesaj --resume ile ve saklı kiple açar.
	if err := h.runner.Send(context.Background(), id, "devam"); err != nil {
		t.Fatal(err)
	}
	h.waitLog("argv", "--resume="+id)
	all := strings.Join(h.logLines(), "\n")
	if !strings.Contains(all, "--permission-mode=plan") || strings.Contains(all, "--permission-mode=default") {
		t.Fatalf("sonraki başlatma kipi: %s", all)
	}
}

func TestStoredModeSurvivesARunnerRestart(t *testing.T) {
	h := newHarness(t, nil)
	id := "22222222-3333-4444-8555-666666666666"
	_ = h.sessions.RegisterChat(context.Background(), id, "eski", h.cwd, "")
	h.sessions.modes[id] = "acceptEdits"
	state, err := h.runner.State(context.Background(), id)
	if err != nil || state.Mode != "acceptEdits" {
		t.Fatalf("saklı kip yüklenmeli: %+v %v", state, err)
	}
	// Tanınmayan saklı değer sessizce varsayılana döner (bypass asla yüklenmez).
	other := "33333333-4444-4555-8666-777777777777"
	_ = h.sessions.RegisterChat(context.Background(), other, "eski", h.cwd, "")
	h.sessions.modes[other] = "bypassPermissions"
	if err := h.runner.Send(context.Background(), other, "x"); err != nil {
		t.Fatal(err)
	}
	h.waitLog("argv", "--resume="+other)
	if strings.Contains(strings.Join(h.logLines(), "\n"), "bypassPermissions") {
		t.Fatal("bypass süreç satırına girmemeli")
	}
}

// auto ve dontAsk (Claude Code 2.1.340'ta doğrulandı) hem başlatırken hem canlı geçişte kabul edilir; bypassPermissions yine hiçbir yoldan geçmez.
func TestAutoAndDontAskAreAcceptedAtSpawnAndLive(t *testing.T) {
	h := newHarness(t, nil)
	for _, mode := range []string{"auto", "dontAsk"} {
		id, err := h.runner.Start(context.Background(), StartSpec{Cwd: h.cwd, Prompt: "x", PermissionMode: mode})
		if err != nil {
			t.Fatalf("%s başlatılmalı: %v", mode, err)
		}
		h.waitLog("argv "+mode, "--permission-mode="+mode)
		if h.sessions.modes[id] != mode {
			t.Errorf("%s saklanmalı: %v", mode, h.sessions.modes)
		}
	}
	id, err := h.runner.Start(context.Background(), h.spec("canlı"))
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"auto", "dontAsk", "plan"} {
		got, err := h.runner.SetMode(context.Background(), id, mode)
		if err != nil || got != mode {
			t.Fatalf("SetMode %s: %q %v", mode, got, err)
		}
		h.waitLog("control "+mode, `"mode":"`+mode+`","subtype":"set_permission_mode"`)
		if state, _ := h.runner.State(context.Background(), id); state.Mode != mode {
			t.Errorf("durum kipi %s: %+v", mode, state)
		}
	}
	if strings.Contains(strings.Join(h.logLines(), "\n"), "bypassPermissions") {
		t.Fatal("bypass hiçbir satıra girmemeli")
	}
}

func TestWokenChatClosesSoonAndIsReleasedForAnotherWindow(t *testing.T) {
	h := newHarness(t, nil)
	id, err := h.runner.Start(context.Background(), h.spec("merhaba"))
	if err != nil {
		t.Fatal(err)
	}
	idleFor := func() time.Duration {
		c, _ := h.runner.conv(context.Background(), id)
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.p.idleFor
	}
	eventually(t, "tur bitti", func() bool { return h.runner.Running(id) && h.runner.Release(id) })
	eventually(t, "süreç kapandı", func() bool { st, _ := h.runner.State(context.Background(), id); return !st.Running })
	if h.runner.Running(id) || !h.runner.Release(id) || !h.runner.Release("bilinmeyen") {
		t.Fatal("kapalı sohbet bırakılmış sayılmalı")
	}
	if err = h.runner.Wake(context.Background(), id, "uyan"); err != nil {
		t.Fatal(err)
	}
	if got := idleFor(); got != wokenIdleTimeout {
		t.Fatalf("uyandırılan sohbet %s açık kalıyor", got)
	}
	if err = h.runner.Send(context.Background(), id, "panelden"); err != nil {
		t.Fatal(err)
	}
	if err = h.runner.Wake(context.Background(), id, "uyan"); err != nil {
		t.Fatal(err)
	}
	if got := idleFor(); got != defaultIdleTimeout {
		t.Fatalf("panelde kullanılan sohbet %s sonra kapanacak", got)
	}
}
