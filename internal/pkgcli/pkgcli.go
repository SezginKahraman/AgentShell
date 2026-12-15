// Package pkgcli `agentshell pkg <verb>` komutunun uygulamasıdır: çalışan daemon'un /api/marketplace/authoring uçlarına ince bir istemci. Kendi mantığı yoktur (denetim, deneme ve paketleme daemon'dadır).
// İstemci HER ZAMAN ajan olarak konuşur (X-AgentShell-MCP-Client başlığı): onay ve ret uçlarını hiçbir zaman çağıramaz; onay gerektiren bir adımda panel bağlantısını yazar ve --wait ile kararı bekler.
package pkgcli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

// Çıkış kodları.
const (
	ExitOK              = 0   // tamam ya da geçti
	ExitProblems        = 1   // sorun bulundu ya da deneme başarısız
	ExitUsage           = 2   // kullanım hatası
	ExitUnreachable     = 3   // daemon'a ulaşılamadı
	ExitWaitingApproval = 4   // onay bekleniyor (ve --wait verilmedi ya da süre doldu)
	ExitRunning         = 5   // deneme sürüyor (henüz sonuç yok): 0 yalnız tamam ya da geçti demektir
	ExitInterrupted     = 130 // Ctrl-C (SIGINT) ile kesildi
)

// UnreachableMessage daemon çalışmadığında yazılan sabit iletidir.
const UnreachableMessage = "AgentShell sunucusu çalışmıyor; `agentshell server` ile başlatın"

// TimeoutMessage istemci zaman aşımında yazılan sabit iletidir (çıkış 3: sunucu yanıt vermedi).
const TimeoutMessage = "Sunucu yanıt vermedi (zaman aşımı)"

// SecretMessage gizli değerin komut satırından alınmadığını söyleyen sabit iletidir.
const SecretMessage = "Gizli değerler panelden girilir"

// clientName istemcinin daemon'a bildirdiği addır ("ajan:agentshell pkg").
const clientName = "agentshell pkg"

// maxWaitSeconds --wait için üst sınırdır.
const maxWaitSeconds = 1800

// Options çalıştırma bağımlılıklarıdır (testler sahtesini verir).
type Options struct {
	// BaseURL daemon adresini bulur (hata: daemon çalışmıyor).
	BaseURL func() (string, error)
	Client  *http.Client
	Stdout  io.Writer
	Stderr  io.Writer
	// PollInterval onay beklerken yoklama aralığıdır (varsayılan 2 sn).
	PollInterval time.Duration
	Now          func() time.Time
}

type cli struct {
	opts Options
	base string
	json bool
}

// Run `agentshell pkg` komutunu çalıştırır ve çıkış kodunu döner.
func Run(ctx context.Context, args []string, opts Options) int {
	if opts.Stdout == nil {
		opts.Stdout = os.Stdout
	}
	if opts.Stderr == nil {
		opts.Stderr = os.Stderr
	}
	if opts.Client == nil {
		opts.Client = &http.Client{}
	}
	if opts.PollInterval <= 0 {
		opts.PollInterval = 2 * time.Second
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	c := &cli{opts: opts}
	if len(args) == 0 {
		c.usage()
		return ExitUsage
	}
	verb, rest := args[0], args[1:]
	switch verb {
	case "help", "-h", "--help":
		c.usage()
		return ExitOK
	case "init":
		return c.initCmd(ctx, rest)
	case "validate":
		return c.validateCmd(ctx, rest)
	case "test":
		return c.testCmd(ctx, rest)
	case "pack":
		return c.packCmd(ctx, rest)
	case "test-status":
		return c.statusCmd(ctx, rest)
	}
	fmt.Fprintf(c.opts.Stderr, "Bilinmeyen komut: %q\n\n", verb)
	c.usage()
	return ExitUsage
}

func (c *cli) usage() {
	fmt.Fprint(c.opts.Stderr, `Kullanım: agentshell pkg <komut> [seçenekler] [paket]

Komutlar:
  init <ad> --kind app|mcp|catalog [--from KAYNAK] [--description METIN]
      Yerel kaynağa paket iskeleti yazar (var olanın üzerine yazmaz).
  validate <paket|yol> [--dry-run] [--wait SN]
      Statik denetim; --dry-run süreç başlatır ya da adrese bağlanır ve kullanıcı onayı ister.
  test <paket|yol> [--param ANAHTAR=DEGER]... [--wait SN]
      Geçici bir örneğe kurar, dener ve kaldırır; kullanıcı onayı ister.
  test-status <kimlik> [--wait SN]
      Başlatılmış bir denemenin durumu.
  pack <paket|yol>
      Ekip kayıt defteri için index.yaml girdisini üretir (git çalıştırmaz).

Ortak seçenek: --json (HTTP yanıtını olduğu gibi yazar).
Çıkış kodları: 0 tamam ya da geçti, 1 sorun ya da başarısız, 2 kullanım hatası, 3 sunucu çalışmıyor ya da yanıt vermedi,
4 onay bekleniyor, 5 deneme sürüyor (sonuç için test-status), 130 Ctrl-C ile kesildi.
--wait onay beklerken panel bağlantısını hemen yazar, sonra kararı bekler.
Bu komut onay veremez: onay yalnız panelden verilir. Gizli değerler komut satırından alınmaz.
`)
}

// ----- argüman ayrıştırma -----

type repeated []string

func (r *repeated) String() string { return strings.Join(*r, ",") }
func (r *repeated) Set(v string) error {
	*r = append(*r, v)
	return nil
}

// parse bayrakları ve konumsal argümanları karışık sırada ayrıştırır (bayraklar konumsaldan önce ya da sonra gelebilir).
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	var positional []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			return positional, nil
		}
		positional = append(positional, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

func (c *cli) flagSet(name string) (*flag.FlagSet, *bool) {
	fs := flag.NewFlagSet("pkg "+name, flag.ContinueOnError)
	fs.SetOutput(c.opts.Stderr)
	asJSON := fs.Bool("json", false, "HTTP yanıtını olduğu gibi yaz")
	return fs, asJSON
}

func (c *cli) usageError(format string, args ...any) int {
	fmt.Fprintf(c.opts.Stderr, "Hata: "+format+"\n", args...)
	fmt.Fprintln(c.opts.Stderr, "Yardım için: agentshell pkg help")
	return ExitUsage
}

func parseWait(seconds int) (time.Duration, error) {
	if seconds < 0 || seconds > maxWaitSeconds {
		return 0, fmt.Errorf("--wait 0 ile %d saniye arasında olmalı", maxWaitSeconds)
	}
	return time.Duration(seconds) * time.Second, nil
}

// ----- HTTP -----

// Aktarım hatası türleri.
type failure int

const (
	failNone failure = iota
	failUnreachable
	failTimeout
	failInterrupted
)

// call isteği gönderir ve (durum kodu, gövde) döner; aktarım hatasında hata türü doludur: bağlanılamadı (sunucu çalışmıyor), zaman aşımı ya da Ctrl-C.
func (c *cli) call(ctx context.Context, method, path string, body any, timeout time.Duration) (status int, raw []byte, fail failure) {
	if c.base == "" {
		base, err := c.opts.BaseURL()
		if err != nil {
			return 0, nil, failUnreachable
		}
		c.base = strings.TrimRight(base, "/")
	}
	var reader io.Reader
	if body != nil {
		encoded, _ := json.Marshal(body)
		reader = bytes.NewReader(encoded)
	}
	parent := ctx
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, reader)
	if err != nil {
		return 0, nil, failUnreachable
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-AgentShell-MCP-Client", clientName)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.opts.Client.Do(req)
	if err != nil {
		switch {
		case parent.Err() != nil:
			return 0, nil, failInterrupted
		case errors.Is(err, context.DeadlineExceeded) || isTimeout(err):
			return 0, nil, failTimeout
		}
		return 0, nil, failUnreachable // bağlanılamadı: sunucu çalışmıyor sayılır
	}
	defer resp.Body.Close()
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if readErr != nil {
		if parent.Err() != nil {
			return 0, nil, failInterrupted
		}
		return 0, nil, failTimeout // gövde okunurken kesildi: yanıt tamamlanmadı
	}
	return resp.StatusCode, raw, failNone
}

func isTimeout(err error) bool {
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

// failed aktarım hatasını yazar ve çıkış kodunu verir.
func (c *cli) failed(fail failure) int {
	switch fail {
	case failTimeout:
		fmt.Fprintln(c.opts.Stderr, TimeoutMessage)
		return ExitUnreachable
	case failInterrupted:
		fmt.Fprintln(c.opts.Stderr, "Kesildi.")
		return ExitInterrupted
	}
	return c.unreachable()
}

func (c *cli) unreachable() int {
	fmt.Fprintln(c.opts.Stderr, UnreachableMessage)
	return ExitUnreachable
}

// httpFailure başarısız (2xx olmayan) bir yanıtı yazar ve çıkış kodunu verir; --json iken gövde olduğu gibi yazılır.
func (c *cli) httpFailure(status int, raw []byte) int {
	var body struct {
		Error    string    `json:"error"`
		Problems []problem `json:"problems"`
	}
	_ = json.Unmarshal(raw, &body)
	if c.json {
		fmt.Fprintln(c.opts.Stdout, strings.TrimRight(string(raw), "\n"))
	} else {
		message := body.Error
		if message == "" {
			message = fmt.Sprintf("sunucu %d döndü", status)
		}
		fmt.Fprintf(c.opts.Stderr, "Hata: %s\n", message)
		c.printProblems(c.opts.Stderr, body.Problems)
	}
	if strings.Contains(body.Error, SecretMessage) {
		return ExitUsage
	}
	return ExitProblems
}

func (c *cli) printJSON(raw []byte) {
	fmt.Fprintln(c.opts.Stdout, strings.TrimRight(string(raw), "\n"))
}

// ----- yanıt biçimleri -----

type problem struct {
	Path    string `json:"path"`
	Message string `json:"message"`
	Fix     string `json:"fix"`
}

func (c *cli) printProblems(w io.Writer, problems []problem) {
	for _, p := range problems {
		label := p.Path
		if label == "" {
			label = "(paket)"
		}
		fmt.Fprintf(w, "  - %s: %s\n", label, p.Message)
		if p.Fix != "" {
			fmt.Fprintf(w, "    Düzeltme: %s\n", p.Fix)
		}
	}
}

func (c *cli) approvalLine(link string) string {
	return fmt.Sprintf("Onay bekleniyor: kullanıcı panelden onaylamadan hiçbir şey çalışmaz.\n  %s%s", c.base, link)
}

// ----- init -----

func (c *cli) initCmd(ctx context.Context, args []string) int {
	fs, asJSON := c.flagSet("init")
	kind := fs.String("kind", "", "paket türü: app, mcp ya da catalog")
	from := fs.String("from", "", "kaynak: imaj, compose dosyası, komut, adres ya da server.json yolu")
	description := fs.String("description", "", "kısa açıklama")
	positional, err := parse(fs, args)
	if err != nil {
		return ExitUsage
	}
	if len(positional) != 1 {
		return c.usageError("paket adı gerekli: agentshell pkg init <yayıncı/ad> --kind app|mcp|catalog")
	}
	switch *kind {
	case "app", "mcp", "catalog":
	default:
		return c.usageError("--kind app, mcp ya da catalog olmalı")
	}
	c.json = *asJSON
	status, raw, fail := c.call(ctx, http.MethodPost, "/api/marketplace/authoring/init", map[string]any{"name": positional[0], "kind": *kind, "description": *description, "from": *from}, 0)
	if fail != failNone {
		return c.failed(fail)
	}
	if status != http.StatusCreated && status != http.StatusOK {
		return c.httpFailure(status, raw)
	}
	var result struct {
		Path      string    `json:"path"`
		Files     []string  `json:"files"`
		SchemaURL string    `json:"schema_url"`
		Next      string    `json:"next"`
		Problems  []problem `json:"problems"`
	}
	_ = json.Unmarshal(raw, &result)
	if c.json {
		c.printJSON(raw)
	} else {
		w := c.opts.Stdout
		fmt.Fprintf(w, "Paket oluşturuldu: %s\nDosyalar: %s\nŞema: %s%s\nSonraki adım: agentshell pkg validate %s\n", result.Path, strings.Join(result.Files, ", "), c.base, result.SchemaURL, positional[0])
		if len(result.Problems) > 0 {
			fmt.Fprintf(w, "İskelet statik denetimde %d sorun buldu:\n", len(result.Problems))
			c.printProblems(w, result.Problems)
		}
	}
	if len(result.Problems) > 0 {
		return ExitProblems
	}
	return ExitOK
}

// ----- validate -----

type dryRun struct {
	Status     string `json:"status"`
	ApprovalID string `json:"approval_id"`
	Link       string `json:"link"`
	Steps      []struct {
		Kind       string `json:"kind"`
		Capability string `json:"capability"`
		Status     string `json:"status"`
		Message    string `json:"message"`
	} `json:"steps"`
	Tools []struct {
		Name          string `json:"name"`
		Writes        bool   `json:"writes"`
		WriteDeclared bool   `json:"write_declared"`
	} `json:"tools"`
	Warnings []string `json:"warnings"`
}

type validateResult struct {
	Name     string    `json:"name"`
	Version  string    `json:"version"`
	Digest   string    `json:"digest"`
	Valid    bool      `json:"valid"`
	Problems []problem `json:"problems"`
	Warnings []string  `json:"warnings"`
	DryRun   *dryRun   `json:"dry_run"`
}

func (c *cli) validateCmd(ctx context.Context, args []string) int {
	fs, asJSON := c.flagSet("validate")
	dry := fs.Bool("dry-run", false, "deneme çalıştırması (süreç başlatır ya da adrese bağlanır; kullanıcı onayı ister)")
	waitSeconds := fs.Int("wait", 0, "onay için en çok beklenecek saniye")
	positional, err := parse(fs, args)
	if err != nil {
		return ExitUsage
	}
	if len(positional) != 1 {
		return c.usageError("paket adı ya da yolu gerekli: agentshell pkg validate <paket>")
	}
	wait, err := parseWait(*waitSeconds)
	if err != nil {
		return c.usageError("%v", err)
	}
	c.json = *asJSON
	deadline := c.opts.Now().Add(wait)
	announced := false
	for {
		status, raw, fail := c.call(ctx, http.MethodPost, "/api/marketplace/authoring/validate", map[string]any{"path": positional[0], "dry_run": *dry}, 3*time.Minute)
		if fail != failNone {
			return c.failed(fail)
		}
		if status != http.StatusOK {
			return c.httpFailure(status, raw)
		}
		var result validateResult
		_ = json.Unmarshal(raw, &result)
		if result.DryRun != nil && result.DryRun.Status == "pending_approval" {
			// Panel bağlantısı İLK yanıtta hemen yazılır (--wait beklerken kullanıcı ve ajan nereye gideceğini bilsin); --json iken bekleyen yanıt tek satır JSON olarak yazılır.
			if !announced {
				c.printValidate(raw, result)
				announced = true
			}
			if wait == 0 || !c.opts.Now().Before(deadline) {
				c.waitExpired(wait, announced)
				return ExitWaitingApproval
			}
			if !c.sleep(ctx) {
				return ExitInterrupted
			}
			continue
		}
		c.printValidate(raw, result)
		if !result.Valid || (result.DryRun != nil && result.DryRun.Status == "failed") {
			return ExitProblems
		}
		return ExitOK
	}
}

// waitExpired --wait süresi dolduğunda (bağlantı zaten yazılmıştır) kısa bir not yazar.
func (c *cli) waitExpired(wait time.Duration, announced bool) {
	if wait > 0 && announced && !c.json {
		fmt.Fprintf(c.opts.Stderr, "Onay beklenirken süre doldu (--wait %d sn); karar verilince aynı komutu yeniden çalıştırın.\n", int(wait.Seconds()))
	}
}

func (c *cli) sleep(ctx context.Context) bool {
	timer := time.NewTimer(c.opts.PollInterval)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}

func (c *cli) printValidate(raw []byte, result validateResult) {
	if c.json {
		c.printJSON(raw)
		return
	}
	w := c.opts.Stdout
	if result.Name != "" {
		fmt.Fprintf(w, "Paket: %s v%s\nÖzet: %s\n", result.Name, result.Version, result.Digest)
	}
	if result.Valid {
		fmt.Fprintln(w, "Statik denetim: sorun yok")
	} else {
		fmt.Fprintf(w, "Statik denetim: %d sorun\n", len(result.Problems))
		c.printProblems(w, result.Problems)
	}
	for _, warning := range result.Warnings {
		fmt.Fprintf(w, "Uyarı: %s\n", warning)
	}
	if result.DryRun == nil {
		return
	}
	fmt.Fprintf(w, "Deneme çalıştırması: %s\n", result.DryRun.Status)
	for _, step := range result.DryRun.Steps {
		fmt.Fprintf(w, "  [%s] %s %s: %s\n", step.Status, step.Kind, step.Capability, step.Message)
	}
	if len(result.DryRun.Tools) > 0 {
		names := make([]string, len(result.DryRun.Tools))
		for i, tool := range result.DryRun.Tools {
			names[i] = tool.Name
		}
		fmt.Fprintf(w, "  Araçlar: %s\n", strings.Join(names, ", "))
	}
	for _, warning := range result.DryRun.Warnings {
		fmt.Fprintf(w, "  Uyarı: %s\n", warning)
	}
	if result.DryRun.Status == "pending_approval" {
		fmt.Fprintln(w, c.approvalLine(result.DryRun.Link))
	}
}

// ----- test -----

type testResult struct {
	Status     string    `json:"status"`
	TestID     string    `json:"test_id"`
	Readiness  string    `json:"readiness"`
	Reason     string    `json:"reason"`
	Project    string    `json:"project"`
	ApprovalID string    `json:"approval_id"`
	Link       string    `json:"link"`
	Problems   []problem `json:"problems"`
	Checks     []struct {
		Name    string `json:"name"`
		OK      bool   `json:"ok"`
		Message string `json:"message"`
	} `json:"checks"`
	LogsTail string `json:"logs_tail"`
}

func (c *cli) testCmd(ctx context.Context, args []string) int {
	fs, asJSON := c.flagSet("test")
	var params repeated
	fs.Var(&params, "param", "ANAHTAR=DEGER (yalnız gizli olmayan; tekrarlanabilir)")
	waitSeconds := fs.Int("wait", 0, "onay ve sonuç için en çok beklenecek saniye")
	positional, err := parse(fs, args)
	if err != nil {
		return ExitUsage
	}
	if len(positional) != 1 {
		return c.usageError("paket adı ya da yolu gerekli: agentshell pkg test <paket>")
	}
	wait, err := parseWait(*waitSeconds)
	if err != nil {
		return c.usageError("%v", err)
	}
	parameters := map[string]string{}
	for _, item := range params {
		key, value, ok := strings.Cut(item, "=")
		if !ok || key == "" {
			return c.usageError("--param ANAHTAR=DEGER biçiminde olmalı: %q", item)
		}
		if domain.SensitiveKey(key) {
			fmt.Fprintf(c.opts.Stderr, "%s: %s\n", SecretMessage, key)
			return ExitUsage
		}
		parameters[key] = value
	}
	c.json = *asJSON
	deadline := c.opts.Now().Add(wait)
	announced := false
	for {
		body := map[string]any{"path": positional[0], "parameters": parameters}
		if remaining := deadline.Sub(c.opts.Now()); remaining > time.Second {
			body["wait"] = int(min(remaining, 120*time.Second).Seconds())
		}
		status, raw, fail := c.call(ctx, http.MethodPost, "/api/marketplace/authoring/test", body, wait+time.Minute)
		if fail != failNone {
			return c.failed(fail)
		}
		if status != http.StatusOK {
			return c.httpFailure(status, raw)
		}
		var result testResult
		_ = json.Unmarshal(raw, &result)
		switch result.Status {
		case "pending_approval":
			if !announced {
				c.printTest(raw, result)
				announced = true
			}
			if wait == 0 || !c.opts.Now().Before(deadline) {
				c.waitExpired(wait, announced)
				return ExitWaitingApproval
			}
			if !c.sleep(ctx) {
				return ExitInterrupted
			}
			continue
		case "running":
			return c.followTest(ctx, raw, result, deadline, wait)
		}
		c.printTest(raw, result)
		return testExit(result)
	}
}

// followTest sürmekte olan bir denemeyi bitene dek (en çok deadline) durum ucundan izler.
func (c *cli) followTest(ctx context.Context, raw []byte, result testResult, deadline time.Time, wait time.Duration) int {
	for result.Status == "running" && wait > 0 && c.opts.Now().Before(deadline) {
		remaining := min(deadline.Sub(c.opts.Now()), 120*time.Second)
		status, next, fail := c.call(ctx, http.MethodGet, "/api/marketplace/authoring/tests/"+url.PathEscape(result.TestID)+"?wait="+strconv.Itoa(max(1, int(remaining.Seconds()))), nil, remaining+time.Minute)
		if fail != failNone {
			return c.failed(fail)
		}
		if status != http.StatusOK {
			return c.httpFailure(status, next)
		}
		raw = next
		_ = json.Unmarshal(raw, &result)
	}
	c.printTest(raw, result)
	return testExit(result)
}

func testExit(result testResult) int {
	switch result.Status {
	case "failed", "invalid":
		return ExitProblems
	case "running":
		return ExitRunning // sonuç henüz yok: 0 yalnız geçti demektir
	}
	return ExitOK
}

func (c *cli) printTest(raw []byte, result testResult) {
	if c.json {
		c.printJSON(raw)
		return
	}
	w := c.opts.Stdout
	switch result.Status {
	case "pending_approval":
		fmt.Fprintln(w, c.approvalLine(result.Link))
		return
	case "invalid":
		fmt.Fprintf(w, "Paket statik denetimden geçmedi (%d sorun):\n", len(result.Problems))
		c.printProblems(w, result.Problems)
		return
	case "running":
		fmt.Fprintf(w, "Deneme sürüyor; sonuç için `agentshell pkg test-status %s`\n", result.TestID)
		return
	}
	label := "BAŞARISIZ"
	if result.Status == "passed" {
		label = "GEÇTİ"
	}
	fmt.Fprintf(w, "Deneme: %s", label)
	if result.Readiness != "" {
		fmt.Fprintf(w, " (hazır olma: %s)", result.Readiness)
	}
	fmt.Fprintln(w)
	if result.Reason != "" {
		fmt.Fprintf(w, "Neden: %s\n", result.Reason)
	}
	c.printProblems(w, result.Problems)
	for _, check := range result.Checks {
		mark := "ok"
		if !check.OK {
			mark = "BAŞARISIZ"
		}
		line := fmt.Sprintf("  [%s] %s", mark, check.Name)
		if check.Message != "" {
			line += ": " + check.Message
		}
		fmt.Fprintln(w, line)
	}
	if result.LogsTail != "" {
		fmt.Fprintf(w, "Günlük (son kısım):\n%s\n", result.LogsTail)
	}
}

// ----- test-status -----

func (c *cli) statusCmd(ctx context.Context, args []string) int {
	fs, asJSON := c.flagSet("test-status")
	waitSeconds := fs.Int("wait", 0, "bitmesi için en çok beklenecek saniye (0-120)")
	positional, err := parse(fs, args)
	if err != nil {
		return ExitUsage
	}
	if len(positional) != 1 {
		return c.usageError("deneme kimliği gerekli: agentshell pkg test-status <kimlik>")
	}
	if *waitSeconds < 0 || *waitSeconds > 120 {
		return c.usageError("--wait 0 ile 120 saniye arasında olmalı")
	}
	c.json = *asJSON
	path := "/api/marketplace/authoring/tests/" + url.PathEscape(positional[0])
	if *waitSeconds > 0 {
		path += "?wait=" + strconv.Itoa(*waitSeconds)
	}
	status, raw, fail := c.call(ctx, http.MethodGet, path, nil, time.Duration(*waitSeconds+30)*time.Second)
	if fail != failNone {
		return c.failed(fail)
	}
	if status != http.StatusOK {
		return c.httpFailure(status, raw)
	}
	var result testResult
	_ = json.Unmarshal(raw, &result)
	c.printTest(raw, result)
	return testExit(result)
}

// ----- pack -----

func (c *cli) packCmd(ctx context.Context, args []string) int {
	fs, asJSON := c.flagSet("pack")
	positional, err := parse(fs, args)
	if err != nil {
		return ExitUsage
	}
	if len(positional) != 1 {
		return c.usageError("paket adı ya da yolu gerekli: agentshell pkg pack <paket>")
	}
	c.json = *asJSON
	status, raw, fail := c.call(ctx, http.MethodPost, "/api/marketplace/authoring/pack", map[string]any{"path": positional[0]}, 0)
	if fail != failNone {
		return c.failed(fail)
	}
	if status != http.StatusOK {
		return c.httpFailure(status, raw)
	}
	var result struct {
		Name    string `json:"name"`
		Version string `json:"version"`
		Entry   string `json:"entry"`
		Folder  string `json:"folder"`
		Digest  string `json:"digest"`
		Note    string `json:"note"`
	}
	_ = json.Unmarshal(raw, &result)
	if c.json {
		c.printJSON(raw)
		return ExitOK
	}
	fmt.Fprintf(c.opts.Stdout, "Paket: %s v%s\nÖzet: %s\nKopyalanacak klasör: %s\n\nindex.yaml girdisi:\n%s\n%s\n", result.Name, result.Version, result.Digest, result.Folder, result.Entry, result.Note)
	return ExitOK
}
