package claudeplugin

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/agents"
)

const testHookURL = "http://127.0.0.1:4242/api/agent-events/claude-code"

// fakeCLI çağrıları kaydeder; hata verilirse ilgili çağrıdan sonra döner.
type fakeCLI struct {
	mu     sync.Mutex
	calls  [][]string
	failOn string // doluysa bu argümanı içeren çağrı hata verir
}

func (f *fakeCLI) Run(_ context.Context, args ...string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, append([]string(nil), args...))
	if f.failOn != "" && strings.Contains(strings.Join(args, " "), f.failOn) {
		return "başarısız", errors.New("exit 1")
	}
	return "ok", nil
}

func (f *fakeCLI) lines() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, len(f.calls))
	for i, c := range f.calls {
		out[i] = strings.Join(c, " ")
	}
	return out
}

func readJSON(t *testing.T, path string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var v map[string]any
	if err = json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("%s: %v\n%s", path, err, raw)
	}
	return v
}

func TestWritePluginContent(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "claude-plugin")
	url := "http://127.0.0.1:4243/api/agent-events/claude-code"
	if err := WritePlugin(dir, url, "v0.2.0"); err != nil {
		t.Fatal(err)
	}
	market := readJSON(t, filepath.Join(dir, ".claude-plugin", "marketplace.json"))
	plugins := market["plugins"].([]any)
	first := plugins[0].(map[string]any)
	if market["name"] != "agentshell-local" || market["owner"].(map[string]any)["name"] != "AgentShell" || len(plugins) != 1 ||
		first["name"] != "agentshell" || first["source"] != "./agentshell" || first["description"] == "" {
		t.Fatalf("marketplace.json = %v", market)
	}
	manifest := readJSON(t, filepath.Join(dir, "agentshell", ".claude-plugin", "plugin.json"))
	if manifest["name"] != "agentshell" || manifest["version"] != "0.2.0" || manifest["description"] == "" {
		t.Fatalf("plugin.json = %v", manifest)
	}
	hooks := readJSON(t, filepath.Join(dir, "agentshell", "hooks", "hooks.json"))["hooks"].(map[string]any)
	if len(hooks) != 12 {
		t.Fatalf("%d olay, beklenen 12", len(hooks))
	}
	// İzin kancası kullanıcıyı bekler; ötekiler gibi 2 saniyede kesilmez.
	if ask := hooks["PermissionRequest"].([]any)[0].(map[string]any)["hooks"].([]any)[0].(map[string]any); ask["url"] != url || ask["timeout"].(float64) < 3600 {
		t.Fatalf("PermissionRequest = %v", ask)
	}
	// Araç öncesi ve otomatik ret yalnız komutlarda ve MCP araçlarında gelir: dosya okuyan çağrıyı yavaşlatmasın.
	for _, event := range []string{"PreToolUse", "PermissionDenied"} {
		if guard := hooks[event].([]any)[0].(map[string]any); guard["matcher"] != "Bash|mcp__.*" {
			t.Fatalf("%s = %v", event, guard)
		}
	}
	for _, event := range agents.HookEvents {
		groups, ok := hooks[event].([]any)
		if !ok || len(groups) != 1 {
			t.Fatalf("%s grupları = %v", event, hooks[event])
		}
		group := groups[0].(map[string]any)
		if _, has := group["matcher"]; has {
			t.Errorf("%s: matcher olmamalı", event)
		}
		entry := group["hooks"].([]any)[0].(map[string]any)
		if !reflect.DeepEqual(entry, map[string]any{"type": "http", "url": url, "timeout": float64(2)}) {
			t.Errorf("%s girdisi = %v", event, entry)
		}
	}
	for name, word := range map[string]string{"track.md": "takibe", "untrack.md": "takibinden"} {
		raw, err := os.ReadFile(filepath.Join(dir, "agentshell", "commands", name))
		if err != nil {
			t.Fatal(err)
		}
		text := string(raw)
		if !strings.HasPrefix(text, "---\ndescription: ") || !strings.Contains(text, word) || !strings.Contains(strings.SplitN(text, "\n---\n", 2)[0], "\ndisable-model-invocation: true") {
			t.Errorf("%s başlığı: %q", name, text)
		}
		for _, want := range []string{`"AgentShell:"`, "tek satırda", "ulaşılamadı", "hiçbir araç çağırma"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s gövdesinde %q yok:\n%s", name, want, text)
			}
		}
		if strings.Contains(text, "!`") {
			t.Errorf("%s kabuk adımı içermemeli", name)
		}
	}
	// Yeniden yazmak aynı içeriği üretir (idempotent) ve yeni sürümü yansıtır.
	before, _ := os.ReadFile(filepath.Join(dir, "agentshell", "hooks", "hooks.json"))
	if err := WritePlugin(dir, url, "v0.2.0"); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(filepath.Join(dir, "agentshell", "hooks", "hooks.json"))
	if string(before) != string(after) {
		t.Error("ikinci yazma içeriği değiştirdi")
	}
	if err := WritePlugin(dir, url, "0.3.1-beta+7"); err != nil {
		t.Fatal(err)
	}
	if readJSON(t, filepath.Join(dir, "agentshell", ".claude-plugin", "plugin.json"))["version"] != "0.3.1" {
		t.Error("sürüm x.y.z olarak sadeleştirilmeli")
	}
}

func TestNormalizeVersion(t *testing.T) {
	for in, want := range map[string]string{"0.2.0": "0.2.0", "v0.2.0": "0.2.0", "1.2": "1.2.0", "3": "3.0.0", "1.2.3-rc.1": "1.2.3", "1.2.3+build": "1.2.3", "dev": "0.0.0", "": "0.0.0"} {
		if got := NormalizeVersion(in); got != want {
			t.Errorf("NormalizeVersion(%q) = %q, want %q", in, got, want)
		}
	}
}

func newService(t *testing.T) (*Service, *fakeCLI, string) {
	t.Helper()
	home := t.TempDir()
	cli := &fakeCLI{}
	svc := &Service{Home: home, Version: "0.2.0", HookURL: testHookURL, CLI: cli, Probe: func(context.Context) (string, bool) { return "2.1.227 (Claude Code)", true }}
	return svc, cli, home
}

func TestInstallCommandLines(t *testing.T) {
	svc, cli, home := newService(t)
	if err := svc.Install(context.Background()); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, ".agentshell", "claude-plugin")
	want := []string{"plugin marketplace add " + dir, "plugin install agentshell@agentshell-local --scope user"}
	if !reflect.DeepEqual(cli.lines(), want) {
		t.Fatalf("calls = %v", cli.lines())
	}
	// Eklenti klasörü komutlardan önce yazılmış olmalı.
	if _, err := os.Stat(filepath.Join(dir, "agentshell", "hooks", "hooks.json")); err != nil {
		t.Fatal(err)
	}
	// settings.json'a hiç dokunulmaz.
	if _, err := os.Stat(filepath.Join(home, ".claude", "settings.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Install settings.json yazdı: %v", err)
	}
	// Bir adım hata verirse kalanı çalışmaz ve hata çıktıyla birlikte döner.
	svc2, cli2, _ := newService(t)
	cli2.failOn = "marketplace add"
	if err := svc2.Install(context.Background()); err == nil || len(cli2.lines()) != 1 {
		t.Fatalf("err=%v calls=%v", err, cli2.lines())
	}
}

func TestUninstallCommandLines(t *testing.T) {
	svc, cli, _ := newService(t)
	if err := svc.Uninstall(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := []string{"plugin uninstall agentshell@agentshell-local --scope user", "plugin marketplace remove agentshell-local"}
	if !reflect.DeepEqual(cli.lines(), want) {
		t.Fatalf("calls = %v", cli.lines())
	}
}

func TestEnableAndUpdateCommandLines(t *testing.T) {
	svc, cli, home := newService(t)
	ctx := context.Background()
	if err := svc.Enable(ctx); err != nil {
		t.Fatal(err)
	}
	if err := svc.Update(ctx); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"plugin enable agentshell@agentshell-local --scope user",
		"plugin marketplace update agentshell-local",
		"plugin update agentshell@agentshell-local --scope user",
	}
	if !reflect.DeepEqual(cli.lines(), want) {
		t.Fatalf("calls = %v", cli.lines())
	}
	// Update önce eklenti klasörünü yeni sürümle yeniden yazar.
	svc.Version = "0.3.0"
	if err := svc.Update(ctx); err != nil {
		t.Fatal(err)
	}
	manifest := readJSON(t, filepath.Join(home, ".agentshell", "claude-plugin", "agentshell", ".claude-plugin", "plugin.json"))
	if manifest["version"] != "0.3.0" {
		t.Fatalf("plugin.json = %v", manifest)
	}
}

func writeClaudeFile(t *testing.T, home, name, content string) string {
	t.Helper()
	path := filepath.Join(home, ".claude", name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

const installedJSON = `{"version": 2, "plugins": {"other@x": [{"scope": "user", "version": "1.0.0"}], "agentshell@agentshell-local": [{"scope": "user", "installPath": "/c/agentshell/%s", "version": "%s"}]}}`

func TestStatusOutdated(t *testing.T) {
	svc, _, home := newService(t)
	writeClaudeFile(t, home, "plugins/installed_plugins.json", strings.NewReplacer("%s", "0.0.3").Replace(installedJSON))
	writeClaudeFile(t, home, "settings.json", `{"enabledPlugins": {"agentshell@agentshell-local": true}}`)
	st := svc.Status(context.Background())
	if !st.CLIFound || st.CLIVersion != "2.1.227 (Claude Code)" || !st.Installed || st.InstalledVersion != "0.0.3" || !st.Outdated || st.Enabled != EnabledTrue || st.OldHooks {
		t.Fatalf("status = %+v", st)
	}
	writeClaudeFile(t, home, "plugins/installed_plugins.json", strings.NewReplacer("%s", "0.2.0").Replace(installedJSON))
	if st = svc.Status(context.Background()); st.Outdated || !st.Installed || st.InstalledVersion != "0.2.0" {
		t.Fatalf("güncel sürüm eskimiş sayıldı: %+v", st)
	}
	// Kurulu değilse eskimiş de sayılmaz.
	writeClaudeFile(t, home, "plugins/installed_plugins.json", `{"version": 2, "plugins": {}}`)
	if st = svc.Status(context.Background()); st.Installed || st.Outdated || st.InstalledVersion != "" {
		t.Fatalf("kurulu olmayan: %+v", st)
	}
}

func TestStatusEnabledStatesAndOldHooks(t *testing.T) {
	svc, _, home := newService(t)
	if st := svc.Status(context.Background()); st.Installed || st.Enabled != EnabledMissing {
		t.Fatalf("hiç dosya yok: %+v", st)
	}
	writeClaudeFile(t, home, "settings.json", `{"enabledPlugins": {"agentshell@agentshell-local": false}}`)
	if st := svc.Status(context.Background()); st.Enabled != EnabledFalse {
		t.Fatalf("false: %+v", st)
	}
	writeClaudeFile(t, home, "settings.json", `{"enabledPlugins": {"other@x": true}, "hooks": {"Stop": [{"hooks": [{"type": "http", "url": "http://127.0.0.1:4242/api/agent-events/claude-code", "timeout": 5}]}]}}`)
	st := svc.Status(context.Background())
	if st.Enabled != EnabledMissing || !st.OldHooks {
		t.Fatalf("eski kancalar işaretlenmeli: %+v", st)
	}
	for _, broken := range []string{"{bozuk", "", "   \n", "[1,2]", "null", `{"enabledPlugins": 5}`, `{"enabledPlugins": {"agentshell@agentshell-local": {}}}`, `{"enabledPlugins": {"agentshell@agentshell-local": "true"}}`} {
		writeClaudeFile(t, home, "settings.json", broken)
		if st = svc.Status(context.Background()); st.Enabled != EnabledUnreadable || st.OldHooks {
			t.Fatalf("%q okunamayan durum olmalı: %+v", broken, st)
		}
	}
	// Geçerli nesnede girdi ya da enabledPlugins hiç yoksa "yok" sayılır.
	for _, valid := range []string{`{}`, `{"theme": "dark"}`, `{"enabledPlugins": {}}`} {
		writeClaudeFile(t, home, "settings.json", valid)
		if st = svc.Status(context.Background()); st.Enabled != EnabledMissing {
			t.Fatalf("%q girdi yok olmalı: %+v", valid, st)
		}
	}
}

func TestStatusCLIMissing(t *testing.T) {
	svc, _, home := newService(t)
	svc.Probe = func(context.Context) (string, bool) { return "", false }
	writeClaudeFile(t, home, "plugins/installed_plugins.json", strings.NewReplacer("%s", "0.2.0").Replace(installedJSON))
	st := svc.Status(context.Background())
	if st.CLIFound || st.CLIVersion != "" || !st.Installed {
		t.Fatalf("status = %+v", st)
	}
	svc.Probe = nil
	if st = svc.Status(context.Background()); st.CLIFound {
		t.Fatalf("Probe yoksa CLI bulunmuş sayılmamalı: %+v", st)
	}
}

func TestShellQuote(t *testing.T) {
	cases := map[string]string{"plugin": "plugin", "agentshell@agentshell-local": "agentshell@agentshell-local", "--scope": "--scope", "/a b/c": "'/a b/c'", "it's": `'it'\''s'`, "": "''", "$HOME": "'$HOME'"}
	for in, want := range cases {
		if got := shellQuote(in); got != want {
			t.Errorf("shellQuote(%q) = %q, want %q", in, got, want)
		}
	}
}

type fakeTasks struct {
	label, command string
	out            string
	err            error
}

func (f *fakeTasks) RunTask(_ context.Context, label, command string) (string, error) {
	f.label, f.command = label, command
	return f.out, f.err
}

func TestExecCLIRunsAVisibleTaskThroughTheLoginShell(t *testing.T) {
	tasks := &fakeTasks{out: "yüklendi"}
	cli := ExecCLI{Tasks: tasks}
	out, err := cli.Run(context.Background(), "plugin", "marketplace", "add", "/Users/me/my dir")
	if err != nil || out != "yüklendi" {
		t.Fatalf("out=%q err=%v", out, err)
	}
	if tasks.command != "claude plugin marketplace add '/Users/me/my dir'" || tasks.label != "claude plugin marketplace add /Users/me/my dir" {
		t.Fatalf("command=%q label=%q", tasks.command, tasks.label)
	}
	tasks.err = errors.New("exit 1")
	if _, err = cli.Run(context.Background(), "plugin", "list"); err == nil {
		t.Fatal("hata iletilmeli")
	}
}

// Yalnız Claude Desktop kuruluysa PATH'te claude yoktur: hem yoklama hem kurulum bulunan ikiliyi çalıştırır, PATH'teki varsa o kazanır.
func TestCLIFallsBackToTheFoundBinary(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	fake := func(name, version string) string {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("#!/bin/sh\necho "+version+" \"$@\"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return path
	}
	desktop := fake("Application Support/desk-claude", "desktop")
	find := func(context.Context) string { return desktop }
	run := func(path, command string) string {
		cmd := exec.Command("/bin/sh", "-c", command)
		cmd.Env = []string{"PATH=" + path}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return strings.TrimSpace(string(out))
	}
	tasks := &fakeTasks{}
	if _, err := (ExecCLI{Tasks: tasks, Find: find}).Run(ctx, "plugin", "list"); err != nil || tasks.label != "claude plugin list" {
		t.Fatalf("%v %q", err, tasks.label)
	}
	if got := run("/usr/bin:/bin", tasks.command); got != "desktop plugin list" {
		t.Errorf("yedek ikili: %q", got)
	}
	fake("bin/claude", "path")
	if got := run(filepath.Join(dir, "bin")+":/usr/bin:/bin", tasks.command); got != "path plugin list" {
		t.Errorf("PATH önce gelmeli: %q", got)
	}
}

var epoch = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

func TestInstallIsIdempotentWhenAlreadyRegistered(t *testing.T) {
	ctx := context.Background()
	dirOf := func(home string) string { return filepath.Join(home, ".agentshell", "claude-plugin") }

	// Pazar yeri kayıtlı, eklenti kurulu değil: marketplace update + install.
	svc, cli, home := newService(t)
	writeClaudeFile(t, home, "plugins/known_marketplaces.json", `{"claude-plugins-official": {}, "agentshell-local": {"source": {"source": "directory"}}}`)
	if err := svc.Install(ctx); err != nil {
		t.Fatal(err)
	}
	want := []string{"plugin marketplace update agentshell-local", "plugin install agentshell@agentshell-local --scope user"}
	if !reflect.DeepEqual(cli.lines(), want) {
		t.Fatalf("pazar yeri kayıtlı: %v", cli.lines())
	}

	// Pazar yeri kayıtlı değil, eklenti kurulu: marketplace add + update.
	svc, cli, home = newService(t)
	writeClaudeFile(t, home, "plugins/installed_plugins.json", strings.NewReplacer("%s", "0.0.3").Replace(installedJSON))
	if err := svc.Install(ctx); err != nil {
		t.Fatal(err)
	}
	want = []string{"plugin marketplace add " + dirOf(home), "plugin update agentshell@agentshell-local --scope user"}
	if !reflect.DeepEqual(cli.lines(), want) {
		t.Fatalf("eklenti kurulu: %v", cli.lines())
	}

	// İkisi de kayıtlı: iki güncelleme.
	svc, cli, home = newService(t)
	writeClaudeFile(t, home, "plugins/known_marketplaces.json", `{"agentshell-local": {}}`)
	writeClaudeFile(t, home, "plugins/installed_plugins.json", strings.NewReplacer("%s", "0.2.0").Replace(installedJSON))
	if err := svc.Install(ctx); err != nil {
		t.Fatal(err)
	}
	want = []string{"plugin marketplace update agentshell-local", "plugin update agentshell@agentshell-local --scope user"}
	if !reflect.DeepEqual(cli.lines(), want) {
		t.Fatalf("ikisi de kayıtlı: %v", cli.lines())
	}
	// Adımlar önizleme için de aynı listeyi verir; bozuk kayıt dosyası "kayıtlı değil" sayılır.
	if !reflect.DeepEqual(svc.InstallSteps(), [][]string{{"plugin", "marketplace", "update", "agentshell-local"}, {"plugin", "update", "agentshell@agentshell-local", "--scope", "user"}}) {
		t.Fatalf("InstallSteps = %v", svc.InstallSteps())
	}
	writeClaudeFile(t, home, "plugins/known_marketplaces.json", "{bozuk")
	if got := svc.InstallSteps()[0]; got[2] != "add" {
		t.Fatalf("bozuk dosya: %v", got)
	}
}

func TestStatusProbeIsCachedForAMinuteAndResetAfterLifecycleCommands(t *testing.T) {
	svc, _, _ := newService(t)
	probes := 0
	svc.Probe = func(context.Context) (string, bool) { probes++; return "2.1.227", true }
	now := epoch
	svc.now = func() time.Time { return now }
	ctx := context.Background()
	svc.Status(ctx)
	svc.Status(ctx)
	now = now.Add(59 * time.Second)
	svc.Status(ctx)
	if probes != 1 {
		t.Fatalf("1 dakika içinde %d yoklama", probes)
	}
	now = now.Add(2 * time.Second)
	svc.Status(ctx)
	if probes != 2 {
		t.Fatalf("1 dakika sonra yeniden yoklanmalı: %d", probes)
	}
	for name, run := range map[string]func(context.Context) error{"install": svc.Install, "uninstall": svc.Uninstall, "enable": svc.Enable, "update": svc.Update} {
		before := probes
		svc.Status(ctx) // önbellekten
		if probes != before {
			t.Fatalf("%s öncesi yoklama: %d", name, probes)
		}
		if err := run(ctx); err != nil {
			t.Fatal(err)
		}
		svc.Status(ctx)
		if probes != before+1 {
			t.Fatalf("%s sonrası önbellek geçersiz kılınmalı: %d -> %d", name, before, probes)
		}
	}
}
