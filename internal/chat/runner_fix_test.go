package chat

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func withMode(mode string) func(*Config) {
	return func(c *Config) {
		c.Env = append(c.Env, "FAKE_MODE="+mode)
		c.InitTimeout = 30 * time.Millisecond
		c.TermGrace = 150 * time.Millisecond
	}
}

// within işlemin süre içinde döndüğünü doğrular (kilit ya da boru yüzünden asılı kalan çağrıyı yakalar).
func within(t *testing.T, d time.Duration, what string, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { fn(); close(done) }()
	select {
	case <-done:
	case <-time.After(d):
		t.Fatalf("%s %v içinde dönmedi (asıldı)", what, d)
	}
}

// unitConv süreç başlatmadan bir sohbet ve sahte bir süreç kurar (satır işleme birim testleri için).
func unitConv(h *harness) (*conv, *proc) {
	c := h.runner.add(&conv{id: newUUID(), cwd: h.cwd})
	p := &proc{pending: map[string]*pendingApproval{}, stderr: &tail{}, done: make(chan struct{}), reader: make(chan struct{}), quit: make(chan struct{}), wake: make(chan struct{}, 1), initID: "init-x"}
	c.mu.Lock()
	c.p = p
	c.mu.Unlock()
	h.sessions.cwds[c.id] = h.cwd
	h.sessions.webRun[c.id] = true
	h.t.Cleanup(func() { c.mu.Lock(); c.p = nil; c.mu.Unlock() })
	return c, p
}

func approvalLine(id string) []byte {
	return []byte(`{"type":"control_request","request_id":"` + id + `","request":{"subtype":"can_use_tool","tool_name":"Write","input":{"file_path":"/work/project/a.txt","content":"hello"},"tool_use_id":"toolu_x"}}`)
}

var resultLine = []byte(`{"type":"result","subtype":"success","is_error":false,"terminal_reason":"aborted_streaming"}`)

// I1: bir sürece büyük mesajlar yazılırken (süreç stdin'i okumuyor) hiçbir çağrı boruda asılmaz; Close sınırlı sürede döner.
func TestNoPipeWriteUnderLock(t *testing.T) {
	h := newHarness(t, withMode("stall"))
	id := h.start("ilk")
	big := strings.Repeat("x", 150<<10)
	for i := 0; i < 4; i++ {
		within(t, 3*time.Second, "Send", func() { _ = h.runner.Send(context.Background(), id, big) })
	}
	within(t, 2*time.Second, "State", func() { _, _ = h.runner.State(context.Background(), id) })
	within(t, 2*time.Second, "Subscribe", func() { _, cancel, _ := h.runner.Subscribe(context.Background(), id); cancel() })
	within(t, 2*time.Second, "Decide", func() { _ = h.runner.Decide(context.Background(), id, "yok", Decision{Behavior: "allow"}) })
	within(t, 2*time.Second, "Interrupt", func() { _ = h.runner.Interrupt(context.Background(), id) })
	within(t, 5*time.Second, "Close", h.runner.Close)
}

// Yazma hatası ölü süreci işaretler ve sonraki gönderim hata döner (200 değil).
func TestWriteErrorSurfacesAsNotRunning(t *testing.T) {
	h := newHarness(t, withMode("closestdin"))
	id := h.start("ilk")
	big := strings.Repeat("y", 100<<10)
	eventually(t, "yazma hatası bildirildi", func() bool {
		return errors.Is(h.runner.Send(context.Background(), id, big), ErrNotRunning)
	})

	// Ölü süreç: kuyruk reddeder, Send/Decide/Interrupt hata döner.
	c, p := unitConv(h)
	p.markDead()
	if err := p.enqueue([]byte("x\n"), false); !errors.Is(err, ErrNotRunning) {
		t.Errorf("enqueue: %v", err)
	}
	if err := h.runner.Send(context.Background(), c.id, "merhaba"); !errors.Is(err, ErrNotRunning) {
		t.Errorf("Send: %v", err)
	}
	if err := h.runner.Interrupt(context.Background(), c.id); !errors.Is(err, ErrNotRunning) {
		t.Errorf("Interrupt: %v", err)
	}
}

// I2: Durdur bekleyen onayı düşürür; durum needs_approval'dan çıkar.
func TestInterruptClearsPendingApprovals(t *testing.T) {
	h := newHarness(t, nil)
	id, _ := h.startWith(StartSpec{Prompt: "NEEDAPPROVAL x"})
	events := h.collectNow(id)
	events.wait(t, EventApproval)
	eventually(t, "needs_approval", func() bool { return h.sessions.lastState(id) == "needs_approval" })
	if err := h.runner.Interrupt(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	st, _ := h.runner.State(context.Background(), id)
	if len(st.PendingApprovals) != 0 {
		t.Fatalf("bekleyen onay kalmamalı: %+v", st.PendingApprovals)
	}
	events.wait(t, EventApprovalDone)
	eventually(t, "needs_approval'dan çıktı", func() bool { return h.sessions.lastState(id) != "needs_approval" })
	eventually(t, "tur bitti", func() bool { return h.sessions.lastState(id) == "your_turn" })
}

// I2: tur sonucu geldiğinde bekleyen onay kalmaz ve durum her zaman sırada-sende olur.
func TestResultClearsPendingApprovals(t *testing.T) {
	h := newHarness(t, nil)
	c, p := unitConv(h)
	c.handleLine(p, approvalLine("req-a"))
	c.handleLine(p, approvalLine("req-b"))
	if got := h.sessions.lastState(c.id); got != "needs_approval" {
		t.Fatalf("durum = %q", got)
	}
	events := h.collect(c.id)
	c.handleLine(p, resultLine)
	st, _ := h.runner.State(context.Background(), c.id)
	if len(st.PendingApprovals) != 0 || st.Turn {
		t.Errorf("state = %+v", st)
	}
	if got := h.sessions.lastState(c.id); got != "your_turn" {
		t.Errorf("sonuçtan sonra durum = %q", got)
	}
	eventually(t, "iki approval_done", func() bool { return events.count(EventApprovalDone) == 2 })
	events.wait(t, EventResult)
}

// I2: control_cancel_request bekleyen isteği düşürür.
func TestCancelRequestDropsThePendingApproval(t *testing.T) {
	h := newHarness(t, nil)
	c, p := unitConv(h)
	p.turn = true
	c.handleLine(p, approvalLine("req-a"))
	c.handleLine(p, approvalLine("req-b"))
	events := h.collect(c.id)
	c.handleLine(p, []byte(`{"type":"control_cancel_request","request_id":"req-a"}`))
	st, _ := h.runner.State(context.Background(), c.id)
	if len(st.PendingApprovals) != 1 || st.PendingApprovals[0].RequestID != "req-b" {
		t.Fatalf("pending = %+v", st.PendingApprovals)
	}
	if got := h.sessions.lastState(c.id); got != "needs_approval" {
		t.Errorf("hâlâ bekleyen var: %q", got)
	}
	c.handleLine(p, []byte(`{"type":"control_cancel_request","request_id":"req-b"}`))
	if got := h.sessions.lastState(c.id); got != "working" {
		t.Errorf("tur sürüyor, durum = %q", got)
	}
	events.wait(t, EventApprovalDone)
}

// Aynı request_id iki kez gelirse panik olmaz: ikinci kayıt ilkinin yerine geçer, karardan sonra State çalışır.
func TestDuplicateRequestIDDoesNotPanic(t *testing.T) {
	h := newHarness(t, nil)
	c, p := unitConv(h)
	c.handleLine(p, approvalLine("req-dup"))
	c.handleLine(p, approvalLine("req-dup"))
	st, _ := h.runner.State(context.Background(), c.id)
	if len(st.PendingApprovals) != 1 {
		t.Fatalf("tek kayıt beklenirdi: %+v", st.PendingApprovals)
	}
	if err := h.runner.Decide(context.Background(), c.id, "req-dup", Decision{Behavior: "deny"}); err != nil {
		t.Fatal(err)
	}
	st, _ = h.runner.State(context.Background(), c.id)
	if len(st.PendingApprovals) != 0 || len(p.order) != 0 {
		t.Errorf("state = %+v order=%v", st, p.order)
	}
}

// I4: UUID olmayan kimlik hiçbir yerden komut satırına ulaşmaz; değerler `=` biçimindedir ve "-" ile başlayan başlık yalnız başlıktır.
func TestSessionIDAndTitleCannotInjectFlags(t *testing.T) {
	h := newHarness(t, nil)
	for _, bad := range []string{"--dangerously-skip-permissions", "--settings=/tmp/x.json", "abc", "00000000-0000-4000-8000-00000000000g", ""} {
		h.sessions.cwds[bad] = h.cwd
		h.sessions.webRun[bad] = true
		if err := h.runner.Send(context.Background(), bad, "x"); !errors.Is(err, ErrUnknownSession) {
			t.Errorf("Send(%q): %v", bad, err)
		}
		if _, _, err := h.runner.Subscribe(context.Background(), bad); !errors.Is(err, ErrUnknownSession) {
			t.Errorf("Subscribe(%q): %v", bad, err)
		}
		if _, err := buildArgs(bad, true, "", "", ""); !errors.Is(err, ErrInvalid) {
			t.Errorf("buildArgs(%q): %v", bad, err)
		}
	}
	h.sessions.lost = []string{"--settings=/tmp/x.json"}
	h.runner.Recover(context.Background())
	if _, err := os.Stat(h.log); err == nil {
		t.Errorf("hiçbir süreç başlamamalı: %v", h.logLines())
	}

	if _, err := h.runner.Start(context.Background(), StartSpec{Cwd: h.cwd, Prompt: "x", Title: "--dangerously-skip-permissions", Model: "haiku"}); err != nil {
		t.Fatal(err)
	}
	h.waitLog("argv", "ARGV")
	argv := h.logLines()[0]
	if !strings.Contains(argv, " --name=--dangerously-skip-permissions") || strings.Contains(argv, " --dangerously-skip-permissions") || !strings.Contains(argv, " --model=haiku") {
		t.Errorf("argv = %q", argv)
	}
}

// "default" açıkça geçilir (kullanıcının ayar dosyaları kipi genişletemez); yeniden başlatma sonrası kurulan sohbet de aynı.
func TestDefaultPermissionModeIsAlwaysExplicit(t *testing.T) {
	h := newHarness(t, nil)
	id := newUUID()
	h.sessions.cwds[id] = h.cwd
	h.sessions.webRun[id] = true
	if err := h.runner.Send(context.Background(), id, "devam"); err != nil {
		t.Fatal(err)
	}
	h.waitLog("argv", "ARGV")
	argv := h.logLines()[0]
	if !strings.Contains(argv, " --resume="+id) || !strings.Contains(argv, " --permission-mode=default") {
		t.Errorf("argv = %q", argv)
	}
}

// I5: kanalı dolan abone olay düşürülmeden kapatılır (sayfa yeniden bağlanıp durumu okur).
func TestSlowSubscriberIsDisconnectedNotDropped(t *testing.T) {
	h := newHarness(t, nil)
	c, _ := unitConv(h)
	ch, cancel, err := h.runner.Subscribe(context.Background(), c.id)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	for i := 0; i < 300; i++ {
		c.emit(Event{Type: EventAssistant, Text: "x"})
	}
	c.emit(Event{Type: EventApproval, Approval: &Approval{RequestID: "r"}})
	n := 0
	for range ch { // kapanana dek boşalt
		n++
	}
	if n != 128 {
		t.Errorf("kanaldaki olaylar bozulmadan teslim edilmeli: %d", n)
	}
	// Kapanmış abonelik iptali güvenlidir; yeni abone sonraki olayları alır.
	cancel()
	ch2, cancel2, _ := h.runner.Subscribe(context.Background(), c.id)
	defer cancel2()
	c.emit(Event{Type: EventResult})
	select {
	case e := <-ch2:
		if e.Type != EventResult {
			t.Errorf("olay = %s", e.Type)
		}
	case <-time.After(time.Second):
		t.Error("yeni abone olay almalı")
	}
}

func TestEventTextIsCapped(t *testing.T) {
	h := newHarness(t, nil)
	c, _ := unitConv(h)
	ch, cancel, _ := h.runner.Subscribe(context.Background(), c.id)
	defer cancel()
	c.emit(Event{Type: EventAssistant, Text: strings.Repeat("a", maxEventText*2)})
	e := <-ch
	if len(e.Text) > maxEventText+8 || !strings.HasSuffix(e.Text, "…") {
		t.Errorf("metin kesilmeli: %d", len(e.Text))
	}
}

// Kademeli kapatma: SIGTERM'i yok sayan ve stdout'u torunla tutan süreç Close ile (SIGKILL'e kadar) ölür; Close takılmaz.
func TestCloseEscalatesToKill(t *testing.T) {
	h := newHarness(t, withMode("stubborn"))
	h.start("ilk")
	h.waitLog("pid", "PID ")
	pid := 0
	for _, line := range h.logLines() {
		if strings.HasPrefix(line, "PID ") {
			pid, _ = strconv.Atoi(strings.TrimPrefix(line, "PID "))
		}
	}
	if pid == 0 {
		t.Fatal("pid okunamadı")
	}
	start := time.Now()
	within(t, 6*time.Second, "Close", h.runner.Close)
	if time.Since(start) < 250*time.Millisecond {
		t.Errorf("SIGTERM yok sayıldığı için SIGKILL'e kadar beklenmeliydi: %v", time.Since(start))
	}
	eventually(t, "süreç öldü", func() bool { return syscall.Kill(pid, 0) != nil || reaped(pid) })
}

// reaped sıfırlanmış (zombi) süreci "yok" sayar.
func reaped(pid int) bool {
	out, err := exec.Command("ps", "-o", "stat=", "-p", strconv.Itoa(pid)).Output()
	return err != nil || strings.HasPrefix(strings.TrimSpace(string(out)), "Z") || strings.TrimSpace(string(out)) == ""
}

// Torun süreç stdout'u tutarken ana süreç çıkarsa çıkış yine görülür (Wait boru EOF'una bağlı değil).
func TestExitIsSeenWhenAGrandchildHoldsStdout(t *testing.T) {
	h := newHarness(t, withMode("orphan"))
	id := h.start("ilk")
	started := time.Now()
	eventually(t, "Run kapandı", func() bool {
		h.sessions.mu.Lock()
		defer h.sessions.mu.Unlock()
		for _, failure := range h.sessions.runs {
			if failure == "" {
				return true
			}
		}
		return false
	})
	if time.Since(started) > 4*time.Second {
		t.Errorf("çıkış torun süreci beklememeli: %v", time.Since(started))
	}
	st, _ := h.runner.State(context.Background(), id)
	if st.Running {
		t.Error("süreç çalışıyor görünmemeli")
	}
}

// Ana süreç temiz (0) çıkar ama torun süreç stderr ve stdout borularını tutar: bu bir hata değildir. Çıkış görülür, süreç grubu temizlenir ve Run hatasız kapanır.
// TermGrace büyük tutulur: yazma hatasından (EPIPE) doğan kademeli kapatma torunu kendiliğinden SIGTERM ile öldürüp sonucu şansa bağlamasın (eski test bu yüzden zamanlamaya bağlıydı).
func TestCleanExitWithGrandchildHoldingPipesIsNotAFailure(t *testing.T) {
	h := newHarness(t, func(c *Config) {
		withMode("orphan")(c)
		c.TermGrace = 30 * time.Second
	})
	id := h.start("ilk")
	started := time.Now()
	var failure string
	eventually(t, "Run kapandı", func() bool {
		h.sessions.mu.Lock()
		defer h.sessions.mu.Unlock()
		for _, f := range h.sessions.runs {
			if f != "-" {
				failure = f
				return true
			}
		}
		return false
	})
	if failure != "" {
		t.Errorf("temiz çıkış hata sayıldı: %q", failure)
	}
	if elapsed := time.Since(started); elapsed > 4*time.Second {
		t.Errorf("çıkış torun süreci beklememeli: %v", elapsed)
	}
	st, _ := h.runner.State(context.Background(), id)
	if st.Running || st.LastError != "" {
		t.Errorf("durum: running=%v lastError=%q", st.Running, st.LastError)
	}
}

// Eşzamanlı süreç sınırı: dokuzuncu (burada üçüncü) başlatma ErrTooMany; satır yazılmaz; süreç çıkınca yer açılır.
func TestProcessCapReturnsTooMany(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.MaxProcesses = 2 })
	h.start("SLOW bir")
	h.start("SLOW iki")
	_, err := h.runner.Start(context.Background(), h.spec("SLOW üç"))
	if !errors.Is(err, ErrTooMany) {
		t.Fatalf("üçüncü: %v", err)
	}
	h.sessions.mu.Lock()
	rows := len(h.sessions.registered)
	h.sessions.mu.Unlock()
	if rows != 2 {
		t.Errorf("reddedilen başlatma satır yazmamalı: %d", rows)
	}
	if !strings.Contains(ErrTooMany.Error(), "8") {
		t.Errorf("mesaj sınırı söylemeli: %v", ErrTooMany)
	}

	// Çıkan süreç sayacı düşürür.
	h2 := newHarness(t, func(c *Config) { c.MaxProcesses = 1 })
	id, _ := h2.startWith(StartSpec{Prompt: "FAILNOW"})
	eventually(t, "süreç çıktı", func() bool { st, _ := h2.runner.State(context.Background(), id); return !st.Running })
	if _, err = h2.runner.Start(context.Background(), h2.spec("SLOW tekrar")); err != nil {
		t.Errorf("yer açılmalıydı: %v", err)
	}
}

// Run kaydına stderr yazılmaz (mesaj parçası içerebilir): sabit metin ve çıkış durumu; stderr yalnız bellekte.
func TestRunRecordKeepsNoStderr(t *testing.T) {
	h := newHarness(t, nil)
	id, _ := h.startWith(StartSpec{Prompt: "FAILNOW"})
	eventually(t, "Run hata ile kapandı", func() bool {
		h.sessions.mu.Lock()
		defer h.sessions.mu.Unlock()
		for _, failure := range h.sessions.runs {
			if failure != "" && failure != "-" {
				return true
			}
		}
		return false
	})
	h.sessions.mu.Lock()
	for _, failure := range h.sessions.runs {
		if strings.Contains(failure, "boom") || strings.Contains(failure, "claude failed") {
			t.Errorf("Run kaydında stderr var: %q", failure)
		}
	}
	h.sessions.mu.Unlock()
	st, _ := h.runner.State(context.Background(), id)
	if !strings.Contains(st.LastError, "boom") {
		t.Errorf("stderr sayfa için bellekte kalmalı: %q", st.LastError)
	}
}

// Durum sırası: Decide ile gelen sonuç yarışsa bile son yazılan durum anlık gerçektir.
func TestStateWritesFollowTheLatestTruth(t *testing.T) {
	h := newHarness(t, nil)
	id, _ := h.startWith(StartSpec{Prompt: "NEEDAPPROVAL x"})
	h.collectNow(id).wait(t, EventApproval)
	if err := h.runner.Decide(context.Background(), id, "req-approval-1", Decision{Behavior: "allow"}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "tur bitti", func() bool { st, _ := h.runner.State(context.Background(), id); return !st.Turn })
	time.Sleep(100 * time.Millisecond)
	if got := h.sessions.lastState(id); got != "your_turn" {
		t.Errorf("son durum = %q (%v)", got, h.sessions.states[id])
	}
}
