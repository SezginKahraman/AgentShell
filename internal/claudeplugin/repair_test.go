package claudeplugin

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const entryKey = "agentshell@agentshell-local"

// repairFixture kurulu bir eklenti ve ilk (girdisi olan) settings.json ile bir onarım kurar.
func repairFixture(t *testing.T) (*Repair, *fakeCLI, string) {
	t.Helper()
	svc, cli, home := newService(t)
	writeClaudeFile(t, home, "plugins/installed_plugins.json", strings.NewReplacer("%s", "0.2.0").Replace(installedJSON))
	writeSettings(t, home, `{"enabledPlugins": {"agentshell@agentshell-local": true}}`, 1)
	r := &Repair{Service: svc, Enabled: func() bool { return true }}
	r.Tick(context.Background(), epoch) // temel mtime kaydedilir, onarım yok
	if len(cli.lines()) != 0 {
		t.Fatalf("ilk yoklama onarım yaptı: %v", cli.lines())
	}
	return r, cli, home
}

// writeSettings settings.json'u yazar ve mtime'ı epoch+offsetSeconds yapar (dosya sistemi çözünürlüğünden bağımsız).
func writeSettings(t *testing.T, home, content string, offsetSeconds int) {
	t.Helper()
	path := writeClaudeFile(t, home, "settings.json", content)
	at := epoch.Add(time.Duration(offsetSeconds) * time.Second)
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

const wiped = `{"theme": "dark"}`

func TestRepairOnMissingEntry(t *testing.T) {
	r, cli, home := repairFixture(t)
	ctx := context.Background()
	writeSettings(t, home, wiped, 2) // başka bir süreç settings.json'u yeniden yazdı, girdi kayboldu
	r.Tick(ctx, epoch.Add(2*time.Second))
	r.Tick(ctx, epoch.Add(3*time.Second))
	if len(cli.lines()) != 0 {
		t.Fatalf("2 sn bekleme dolmadan onarım yapıldı: %v", cli.lines())
	}
	r.Tick(ctx, epoch.Add(4*time.Second))
	if got := cli.lines(); len(got) != 1 || got[0] != "plugin enable agentshell@agentshell-local --scope user" {
		t.Fatalf("calls = %v", got)
	}
	results := r.Results()
	if len(results) != 1 || !results[0].OK || !results[0].At.Equal(epoch.Add(4*time.Second)) || results[0].Message == "" {
		t.Fatalf("results = %+v", results)
	}
	r.Tick(ctx, epoch.Add(10*time.Second)) // değişiklik yok: yeniden onarım yok
	if len(cli.lines()) != 1 {
		t.Fatalf("değişiklik olmadan yeniden onarıldı: %v", cli.lines())
	}
}

func TestNoRepairWhenFalse(t *testing.T) {
	r, cli, home := repairFixture(t)
	ctx := context.Background()
	// Kullanıcı eklentiyi bilerek kapattı: girdi var ve false.
	writeSettings(t, home, `{"enabledPlugins": {"agentshell@agentshell-local": false}}`, 2)
	for i := 2; i <= 10; i++ {
		r.Tick(ctx, epoch.Add(time.Duration(i)*time.Second))
	}
	if len(cli.lines()) != 0 || len(r.Results()) != 0 {
		t.Fatalf("false girdi onarıldı: %v %v", cli.lines(), r.Results())
	}
	// Girdi yeniden true olduysa da yapılacak bir şey yok.
	writeSettings(t, home, `{"enabledPlugins": {"agentshell@agentshell-local": true}}`, 20)
	for i := 20; i <= 30; i++ {
		r.Tick(ctx, epoch.Add(time.Duration(i)*time.Second))
	}
	if len(cli.lines()) != 0 {
		t.Fatalf("true girdi için komut: %v", cli.lines())
	}
}

func TestRepairOffByDefault(t *testing.T) {
	r, cli, home := repairFixture(t)
	r.Enabled = nil
	writeSettings(t, home, wiped, 2)
	for i := 2; i <= 10; i++ {
		r.Tick(context.Background(), epoch.Add(time.Duration(i)*time.Second))
	}
	if len(cli.lines()) != 0 {
		t.Fatalf("onarım kapalıyken komut çalıştı: %v", cli.lines())
	}
	r.Enabled = func() bool { return false }
	writeSettings(t, home, `{"theme": "light"}`, 12)
	for i := 12; i <= 20; i++ {
		r.Tick(context.Background(), epoch.Add(time.Duration(i)*time.Second))
	}
	if len(cli.lines()) != 0 {
		t.Fatalf("ayar kapalıyken komut çalıştı: %v", cli.lines())
	}
}

func TestRepairIgnoresAPluginThatIsNotInstalled(t *testing.T) {
	r, cli, home := repairFixture(t)
	writeClaudeFile(t, home, "plugins/installed_plugins.json", `{"version": 2, "plugins": {}}`)
	writeSettings(t, home, wiped, 2)
	for i := 2; i <= 10; i++ {
		r.Tick(context.Background(), epoch.Add(time.Duration(i)*time.Second))
	}
	if len(cli.lines()) != 0 {
		t.Fatalf("kurulu olmayan eklenti etkinleştirilmeye çalışıldı: %v", cli.lines())
	}
}

func TestRepairDebounceAndRateLimit(t *testing.T) {
	r, cli, home := repairFixture(t)
	ctx := context.Background()
	tick := func(seconds int) { r.Tick(ctx, epoch.Add(time.Duration(seconds)*time.Second)) }

	// Art arda değişiklikler bekleme süresini yeniden başlatır ve tek onarım yapılır.
	writeSettings(t, home, wiped, 2)
	tick(2)
	writeSettings(t, home, `{"theme": "light"}`, 3)
	tick(3)
	tick(4)
	if len(cli.lines()) != 0 {
		t.Fatalf("ikinci değişiklik beklemeyi sıfırlamalıydı: %v", cli.lines())
	}
	tick(5)
	if len(cli.lines()) != 1 {
		t.Fatalf("calls = %v", cli.lines())
	}

	// Dakikada en çok bir onarım: yeni bozulma beklemeye alınır, dakika dolunca uygulanır.
	writeSettings(t, home, `{"theme": "blue"}`, 10)
	tick(10)
	tick(12)
	tick(30)
	if len(cli.lines()) != 1 {
		t.Fatalf("1 dakika dolmadan ikinci onarım: %v", cli.lines())
	}
	tick(64)
	if len(cli.lines()) != 1 {
		t.Fatalf("59 sn sonra onarım: %v", cli.lines())
	}
	tick(66)
	if len(cli.lines()) != 2 {
		t.Fatalf("bekleyen onarım dakika dolunca yapılmalı: %v", cli.lines())
	}
	// Bekleme sırasında girdi geri geldiyse bekleyen onarım düşer.
	writeSettings(t, home, `{"theme": "x"}`, 70)
	tick(70)
	tick(72)
	writeSettings(t, home, `{"enabledPlugins": {"agentshell@agentshell-local": true}}`, 80)
	tick(80)
	tick(140)
	if len(cli.lines()) != 2 {
		t.Fatalf("girdi geri gelmişken onarım yapıldı: %v", cli.lines())
	}
}

func TestRepairKeepsTheLast20ResultsAndReportsFailures(t *testing.T) {
	r, cli, home := repairFixture(t)
	r.MinGap = time.Nanosecond
	ctx := context.Background()
	seconds := 1
	for i := 0; i < 25; i++ {
		if i == 24 {
			cli.failOn = "plugin enable"
		}
		writeSettings(t, home, `{"n": `+strings.Repeat("1", i+1)+`}`, seconds)
		r.Tick(ctx, epoch.Add(time.Duration(seconds)*time.Second))
		r.Tick(ctx, epoch.Add(time.Duration(seconds+3)*time.Second))
		seconds += 800 // saatte en çok 5 onarım sınırına takılmasın
	}
	results := r.Results()
	if len(results) != 20 {
		t.Fatalf("%d sonuç tutuldu, beklenen 20", len(results))
	}
	if results[0].OK || !strings.Contains(results[0].Message, "başarısız") || !results[1].OK {
		t.Fatalf("en yeni sonuç başarısız ve başta olmalı: %+v", results[:2])
	}
}

func TestRepairRunStopsWithTheContext(t *testing.T) {
	r, _, _ := repairFixture(t)
	r.Poll = 5 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { r.Run(ctx); close(done) }()
	time.Sleep(30 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run bağlam iptalinde durmadı")
	}
	_ = filepath.Join
}

func TestRepairEvaluatesOnceAtStart(t *testing.T) {
	svc, cli, home := newService(t)
	writeClaudeFile(t, home, "plugins/installed_plugins.json", strings.NewReplacer("%s", "0.2.0").Replace(installedJSON))
	// AgentShell kapalıyken settings.json yeniden yazıldı ve girdi kayboldu.
	writeSettings(t, home, wiped, 1)
	r := &Repair{Service: svc, Enabled: func() bool { return true }}
	ctx := context.Background()
	r.Tick(ctx, epoch) // temel kaydedilir, bekleme başlar
	r.Tick(ctx, epoch.Add(time.Second))
	if len(cli.lines()) != 0 {
		t.Fatalf("bekleme dolmadan onarım: %v", cli.lines())
	}
	r.Tick(ctx, epoch.Add(2*time.Second))
	if got := cli.lines(); len(got) != 1 || got[0] != "plugin enable agentshell@agentshell-local --scope user" {
		t.Fatalf("açılışta onarım yapılmalıydı: %v", got)
	}
	// Girdi varsa ya da false ise açılışta da dokunulmaz.
	svc2, cli2, home2 := newService(t)
	writeClaudeFile(t, home2, "plugins/installed_plugins.json", strings.NewReplacer("%s", "0.2.0").Replace(installedJSON))
	writeSettings(t, home2, `{"enabledPlugins": {"agentshell@agentshell-local": false}}`, 1)
	r2 := &Repair{Service: svc2, Enabled: func() bool { return true }}
	for i := 0; i <= 6; i++ {
		r2.Tick(ctx, epoch.Add(time.Duration(i)*time.Second))
	}
	if len(cli2.lines()) != 0 {
		t.Fatalf("false girdi açılışta onarıldı: %v", cli2.lines())
	}
}

func TestRepairDoesNothingWhenSettingsIsUnreadableEmptyOrMissing(t *testing.T) {
	cases := map[string]string{
		"kesik JSON":                 `{"enabledPlugins": {"other@x": true`,
		"boş dosya":                  "",
		"nesne değer":                `{"enabledPlugins": {"agentshell@agentshell-local": {}}}`,
		"metin değer":                `{"enabledPlugins": {"agentshell@agentshell-local": "true"}}`,
		"dizi kök":                   `[1, 2]`,
		"enabledPlugins nesne değil": `{"enabledPlugins": 7}`,
	}
	for name, content := range cases {
		r, cli, home := repairFixture(t)
		writeSettings(t, home, content, 2)
		for i := 2; i <= 10; i++ {
			r.Tick(context.Background(), epoch.Add(time.Duration(i)*time.Second))
		}
		if len(cli.lines()) != 0 || len(r.Results()) != 0 {
			t.Errorf("%s: okunamayan dosyada onarım yapıldı: %v", name, cli.lines())
		}
	}
	// Dosya hiç yoksa da dokunulmaz.
	r, cli, home := repairFixture(t)
	if err := os.Remove(filepath.Join(home, ".claude", "settings.json")); err != nil {
		t.Fatal(err)
	}
	for i := 2; i <= 10; i++ {
		r.Tick(context.Background(), epoch.Add(time.Duration(i)*time.Second))
	}
	if len(cli.lines()) != 0 {
		t.Fatalf("eksik dosyada onarım yapıldı: %v", cli.lines())
	}
	// Dosya geçerli bir nesneye dönünce (girdi yok) onarım yapılır.
	writeSettings(t, home, `{}`, 12)
	for i := 12; i <= 16; i++ {
		r.Tick(context.Background(), epoch.Add(time.Duration(i)*time.Second))
	}
	if len(cli.lines()) != 1 {
		t.Fatalf("geçerli nesnede girdi yokken onarım beklenirdi: %v", cli.lines())
	}
}

// blockingCLI Enable komutunu serbest bırakılana kadar bekletir.
type blockingCLI struct {
	started chan struct{}
	release chan struct{}
}

func (b *blockingCLI) Run(context.Context, ...string) (string, error) {
	close(b.started)
	<-b.release
	return "ok", nil
}

func TestResultsDoNotBlockWhileAnEnableIsRunning(t *testing.T) {
	r, _, home := repairFixture(t)
	slow := &blockingCLI{started: make(chan struct{}), release: make(chan struct{})}
	r.Service.CLI = slow
	writeSettings(t, home, wiped, 2)
	r.Tick(context.Background(), epoch.Add(2*time.Second))
	done := make(chan struct{})
	go func() { r.Tick(context.Background(), epoch.Add(4*time.Second)); close(done) }()
	select {
	case <-slow.started:
	case <-time.After(2 * time.Second):
		t.Fatal("Enable başlamadı")
	}
	got := make(chan []RepairResult, 1)
	go func() { got <- r.Results() }()
	select {
	case results := <-got:
		if len(results) != 0 {
			t.Fatalf("henüz sonuç olmamalı: %v", results)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("Results yavaş Enable sırasında bloklandı")
	}
	// Çakışan bir yoklama ikinci bir Enable başlatmaz.
	r.Tick(context.Background(), epoch.Add(5*time.Second))
	close(slow.release)
	<-done
	if results := r.Results(); len(results) != 1 || !results[0].OK {
		t.Fatalf("sonuç Enable bitince yazılmalı: %v", results)
	}
}

func TestRepairIsCappedAtFivePerHour(t *testing.T) {
	r, cli, home := repairFixture(t)
	r.MinGap = time.Nanosecond
	ctx := context.Background()
	at := 1
	repairAt := func(content string, seconds int) {
		writeSettings(t, home, content, seconds)
		r.Tick(ctx, epoch.Add(time.Duration(seconds)*time.Second))
		r.Tick(ctx, epoch.Add(time.Duration(seconds+3)*time.Second))
	}
	for i := 0; i < 7; i++ {
		repairAt(`{"n": `+strings.Repeat("1", i+1)+`}`, at)
		at += 10
	}
	if len(cli.lines()) != 5 {
		t.Fatalf("saatte en çok 5 onarım: %d çağrı", len(cli.lines()))
	}
	// Bir saat geçince bekleyen onarım yeniden yapılabilir.
	r.Tick(ctx, epoch.Add(61*time.Minute))
	if len(cli.lines()) != 6 {
		t.Fatalf("saat dolunca bekleyen onarım yapılmalı: %d çağrı", len(cli.lines()))
	}
}
