package agents

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

const testHookURL = "http://127.0.0.1:4242/api/agent-events/claude-code"

var installNow = time.Date(2026, 12, 9, 10, 30, 0, 0, time.UTC)

// Anahtar sırası kasıtlı olarak alfabetik değil; kullanıcının dosyası olduğu gibi korunmalı.
const userSettings = `{
  "theme": "dark",
  "permissions": {"allow": ["Bash(ls:*)"]},
  "hooks": {
    "PreToolUse": [
      {"matcher": "Bash", "hooks": [{"type": "command", "command": "echo a && echo b"}]}
    ]
  },
  "env": {"A": "1"}
}
`

func writeSettings(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func parseJSON(t *testing.T, raw string) map[string]any {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		t.Fatalf("geçersiz JSON: %v\n%s", err, raw)
	}
	return v
}

func countOurHooks(t *testing.T, settings map[string]any, url string) int {
	t.Helper()
	n := 0
	hooks, _ := settings["hooks"].(map[string]any)
	for _, groups := range hooks {
		for _, g := range groups.([]any) {
			for _, h := range g.(map[string]any)["hooks"].([]any) {
				if h.(map[string]any)["url"] == url {
					n++
				}
			}
		}
	}
	return n
}

func TestInstallMergesAndIsIdempotent(t *testing.T) {
	path := writeSettings(t, userSettings)
	backup, err := ApplyInstall(path, testHookURL, installNow)
	if err != nil || backup == "" {
		t.Fatalf("backup=%q err=%v", backup, err)
	}
	first := readFile(t, path)
	settings := parseJSON(t, first)
	if settings["theme"] != "dark" || settings["permissions"] == nil || settings["env"] == nil {
		t.Fatalf("diğer anahtarlar kayboldu: %v", settings)
	}
	if countOurHooks(t, settings, testHookURL) != len(HookEvents) {
		t.Fatalf("%d AgentShell girdisi, beklenen %d", countOurHooks(t, settings, testHookURL), len(HookEvents))
	}
	hooks := settings["hooks"].(map[string]any)
	for _, event := range HookEvents {
		groups, ok := hooks[event].([]any)
		if !ok || len(groups) == 0 {
			t.Fatalf("%s için grup yok", event)
		}
	}
	pre := hooks["PreToolUse"].([]any)
	if len(pre) != 1 || !strings.Contains(first, `echo a && echo b`) {
		t.Fatalf("kullanıcının PreToolUse hook'u bozuldu: %v", pre)
	}
	// Her AgentShell girdisi kendi grubunda, matcher'sız.
	postTool := hooks["PostToolUse"].([]any)[0].(map[string]any)
	if _, has := postTool["matcher"]; has {
		t.Errorf("matcher olmamalı: %v", postTool)
	}
	entry := postTool["hooks"].([]any)[0].(map[string]any)
	if !reflect.DeepEqual(entry, map[string]any{"type": "http", "url": testHookURL, "timeout": float64(2)}) {
		t.Errorf("girdi = %v", entry)
	}
	order := regexp.MustCompile(`"type": "http",\s+"url": "` + regexp.QuoteMeta(testHookURL) + `",\s+"timeout": 2\s+}`)
	if !order.MatchString(first) {
		t.Errorf("girdinin alan sırası type, url, timeout olmalı:\n%s", first)
	}
	// Anahtar sırası korunur.
	if !(strings.Index(first, `"theme"`) < strings.Index(first, `"permissions"`) &&
		strings.Index(first, `"permissions"`) < strings.Index(first, `"hooks"`) &&
		strings.Index(first, `"hooks"`) < strings.Index(first, `"env"`)) {
		t.Errorf("anahtar sırası bozuldu:\n%s", first)
	}
	if !strings.HasSuffix(first, "}\n") || !strings.Contains(first, "\n  \"theme\"") {
		t.Errorf("2 boşluk girinti ve sonda satır sonu bekleniyordu:\n%s", first)
	}

	backup2, err := ApplyInstall(path, testHookURL, installNow.Add(time.Hour))
	if err != nil || backup2 != "" {
		t.Fatalf("ikinci kurulum: backup=%q err=%v", backup2, err)
	}
	if readFile(t, path) != first {
		t.Fatal("ikinci kurulum dosyayı değiştirdi")
	}
}

func TestPlanInstallDoesNotWrite(t *testing.T) {
	path := writeSettings(t, userSettings)
	before, after, err := PlanInstall(path, testHookURL)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != userSettings || !strings.Contains(string(after), testHookURL) {
		t.Fatalf("before/after beklenen gibi değil:\n%s\n---\n%s", before, after)
	}
	if readFile(t, path) != userSettings {
		t.Fatal("PlanInstall dosyaya yazdı")
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Fatalf("dizinde fazladan dosya: %v", entries)
	}
}

func TestInstallRefusesInvalidJSON(t *testing.T) {
	for _, content := range []string{`{"hooks":`, `[1,2]`, `{"hooks": 5}`, `{"hooks":{"Stop":{}}}`, `{} trailing`} {
		path := writeSettings(t, content)
		if _, err := ApplyInstall(path, testHookURL, installNow); err == nil {
			t.Errorf("%q kabul edildi", content)
		}
		if _, _, err := PlanInstall(path, testHookURL); err == nil {
			t.Errorf("PlanInstall %q kabul etti", content)
		}
		if got := readFile(t, path); got != content {
			t.Errorf("%q değişti: %q", content, got)
		}
		if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 1 {
			t.Errorf("%q için yedek ya da geçici dosya kaldı: %v", content, entries)
		}
	}
}

func TestInstallCreatesBackup(t *testing.T) {
	path := writeSettings(t, userSettings)
	backup, err := ApplyInstall(path, testHookURL, installNow)
	if err != nil {
		t.Fatal(err)
	}
	dir, _ := filepath.EvalSymlinks(filepath.Dir(path)) // macOS'ta /var, /private/var'a bağlı
	if filepath.Dir(backup) != dir || !strings.Contains(filepath.Base(backup), "20261209-103000") {
		t.Errorf("yedek adı: %s", backup)
	}
	if readFile(t, backup) != userSettings {
		t.Error("yedek özgün içerikle aynı değil")
	}
	for _, p := range []string{path, backup} {
		info, err := os.Stat(p)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s izinleri: %v %v", p, info, err)
		}
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 2 {
		t.Errorf("geçici dosya kalmış olabilir: %v", entries)
	}
}

func TestInstallCreatesMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".claude", "settings.json")
	backup, err := ApplyInstall(path, testHookURL, installNow)
	if err != nil || backup != "" {
		t.Fatalf("backup=%q err=%v", backup, err)
	}
	settings := parseJSON(t, readFile(t, path))
	if countOurHooks(t, settings, testHookURL) != len(HookEvents) {
		t.Fatalf("settings = %v", settings)
	}
}

func TestInstallFollowsSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "dotfiles-settings.json")
	if err := os.WriteFile(target, []byte(userSettings), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "settings.json")
	if err := os.Symlink(target, link); err != nil {
		t.Skip("symlink yok")
	}
	if _, err := ApplyInstall(link, testHookURL, installNow); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("sembolik bağ korunmalı: %v %v", info, err)
	}
	if !strings.Contains(readFile(t, target), testHookURL) {
		t.Error("hedef dosya güncellenmedi")
	}
}

func TestUninstallRemovesOnlyAgentShell(t *testing.T) {
	mixed := `{
  "hooks": {
    "Stop": [
      {"hooks": [
        {"type": "command", "command": "notify-send done"},
        {"type": "http", "url": "http://127.0.0.1:4242/api/agent-events/claude-code", "timeout": 5}
      ]}
    ],
    "PreToolUse": [
      {"matcher": "Bash", "hooks": [{"type": "command", "command": "echo a && echo b"}]}
    ]
  },
  "theme": "dark"
}
`
	path := writeSettings(t, mixed)
	if _, err := ApplyInstall(path, testHookURL, installNow); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyUninstall(path, testHookURL, installNow.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	after := parseJSON(t, readFile(t, path))
	if countOurHooks(t, after, testHookURL) != 0 || strings.Contains(readFile(t, path), "/api/agent-events/claude-code") {
		t.Fatalf("AgentShell girdileri kaldı:\n%s", readFile(t, path))
	}
	hooks := after["hooks"].(map[string]any)
	stop := hooks["Stop"].([]any)
	if len(stop) != 1 || len(stop[0].(map[string]any)["hooks"].([]any)) != 1 {
		t.Fatalf("Stop grubundaki başka hook korunmalı: %v", stop)
	}
	if _, has := hooks["PreToolUse"]; !has || len(hooks) != 2 {
		t.Fatalf("boşalan olaylar silinmeli, diğerleri kalmalı: %v", hooks)
	}
	if after["theme"] != "dark" {
		t.Error("theme kayboldu")
	}
	// Kaldıracak bir şey yoksa dosya olduğu gibi kalır, yedek alınmaz.
	again := readFile(t, path)
	backup, err := ApplyUninstall(path, testHookURL, installNow.Add(2*time.Minute))
	if err != nil || backup != "" || readFile(t, path) != again {
		t.Fatalf("ikinci kaldırma: backup=%q err=%v", backup, err)
	}
}

func TestUninstallRemovesEmptiedHooksObjectOnlyWhenWeEmptiedIt(t *testing.T) {
	path := writeSettings(t, "{\"theme\": \"dark\"}\n")
	if _, err := ApplyInstall(path, testHookURL, installNow); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyUninstall(path, testHookURL, installNow); err != nil {
		t.Fatal(err)
	}
	after := parseJSON(t, readFile(t, path))
	if _, has := after["hooks"]; has || after["theme"] != "dark" {
		t.Fatalf("after = %v", after)
	}
	// Hiç dokunmadığımız boş hooks nesnesi olduğu gibi kalır.
	untouched := writeSettings(t, "{\"hooks\": {}}\n")
	if backup, err := ApplyUninstall(untouched, testHookURL, installNow); err != nil || backup != "" || readFile(t, untouched) != "{\"hooks\": {}}\n" {
		t.Fatalf("backup=%q err=%v", backup, err)
	}
}

func TestHookStatus(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nope.json")
	if st, err := HookStatusOf(missing, testHookURL); err != nil || st.Installed || st.Outdated || len(st.Events) != 0 {
		t.Fatalf("eksik dosya: %+v %v", st, err)
	}
	path := writeSettings(t, userSettings)
	if st, _ := HookStatusOf(path, testHookURL); st.Installed || st.Outdated {
		t.Fatalf("kurulmamış: %+v", st)
	}
	if _, err := ApplyInstall(path, testHookURL, installNow); err != nil {
		t.Fatal(err)
	}
	st, err := HookStatusOf(path, testHookURL)
	if err != nil || !st.Installed || st.Outdated || len(st.Events) != len(HookEvents) {
		t.Fatalf("kurulu: %+v %v", st, err)
	}
	if _, err = HookStatusOf(writeSettings(t, "{bozuk"), testHookURL); err == nil {
		t.Error("bozuk JSON için hata beklenirdi")
	}
}

func TestHookStatusOutdated(t *testing.T) {
	const oldURL = "http://127.0.0.1:4243/api/agent-events/claude-code"
	path := writeSettings(t, userSettings)
	if _, err := ApplyInstall(path, oldURL, installNow); err != nil {
		t.Fatal(err)
	}
	st, err := HookStatusOf(path, testHookURL)
	if err != nil || !st.Outdated || st.Installed {
		t.Fatalf("eski port: %+v %v", st, err)
	}
	// Yeniden kurulum eski girdileri değiştirir: yenisi var, eskisi kalmaz, kullanıcınınki durur.
	if _, err = ApplyInstall(path, testHookURL, installNow.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, path); strings.Contains(got, ":4243") || !strings.Contains(got, "echo a && echo b") {
		t.Fatalf("eski girdi kaldı ya da kullanıcı hook'u gitti:\n%s", got)
	}
	st, _ = HookStatusOf(path, testHookURL)
	if !st.Installed || st.Outdated {
		t.Fatalf("yeniden kurulumdan sonra: %+v", st)
	}
}

func TestHookStatusOldTimeoutIsOutdatedAndReinstallUpdatesIt(t *testing.T) {
	var events []string
	for _, event := range HookEvents {
		events = append(events, fmt.Sprintf(`%q: [{"hooks": [{"type": "http", "url": %q, "timeout": 5}]}]`, event, testHookURL))
	}
	path := writeSettings(t, "{\"hooks\": {"+strings.Join(events, ",")+"}}\n")
	st, err := HookStatusOf(path, testHookURL)
	if err != nil || !st.Outdated || st.Installed || len(st.Events) != 0 {
		t.Fatalf("eski zaman aşımı: %+v %v", st, err)
	}
	backup, err := ApplyInstall(path, testHookURL, installNow)
	if err != nil || backup == "" {
		t.Fatalf("backup=%q err=%v", backup, err)
	}
	got := readFile(t, path)
	if strings.Contains(got, `"timeout": 5`) || strings.Count(got, testHookURL) != len(HookEvents) {
		t.Fatalf("eski girdiler değişmeli, yinelenmemeli:\n%s", got)
	}
	if st, _ = HookStatusOf(path, testHookURL); !st.Installed || st.Outdated {
		t.Fatalf("yeniden kurulumdan sonra: %+v", st)
	}
}

func TestMaskSettingsSecrets(t *testing.T) {
	raw := `{
  "theme": "dark",
  "env": {"API_TOKEN": "sk-live-abc", "N": "1"},
  "apiHeaders": {"Authorization": "Bearer zzz"},
  "mcpServers": {"x": {"command": "npx", "env": {"K": "v1"}, "httpHeaders": ["a: b"], "headers": {"X": {"deep": "hdr-secret"}}}},
  "hooks": {"Stop": [{"hooks": [{"type": "http", "url": "http://127.0.0.1:4242/api/agent-events/claude-code", "headers": {"Authorization": "Bearer hook-secret"}}]}]},
  "permissions": {"allow": ["Bash(ls:*)"]}
}
`
	out := string(MaskSettingsSecrets([]byte(raw)))
	for _, leaked := range []string{"sk-live-abc", "Bearer zzz", "v1", "a: b", "hdr-secret", "hook-secret"} {
		if strings.Contains(out, leaked) {
			t.Errorf("%q maskelenmedi:\n%s", leaked, out)
		}
	}
	for _, kept := range []string{`"theme": "dark"`, `"command": "npx"`, `Bash(ls:*)`, `"type": "http"`, `agent-events/claude-code`, `"API_TOKEN"`} {
		if !strings.Contains(out, kept) {
			t.Errorf("%q korunmalıydı:\n%s", kept, out)
		}
	}
	if parseJSON(t, out)["env"].(map[string]any)["API_TOKEN"] != "***" {
		t.Errorf("çıktı geçerli JSON ve değer *** olmalı:\n%s", out)
	}
	// Çözülemeyen ya da boş girdi olduğu gibi döner.
	if string(MaskSettingsSecrets([]byte("{bozuk"))) != "{bozuk" || len(MaskSettingsSecrets(nil)) != 0 {
		t.Error("geçersiz girdi değişmemeli")
	}
	// Önce ve sonra aynı biçimde yazıldığı için fark yalnız gerçek değişikliği gösterir.
	if string(MaskSettingsSecrets([]byte(out))) != out {
		t.Error("maskeleme tekrar uygulanınca değişmemeli")
	}
}

func TestApplyChecksTheExpectedHash(t *testing.T) {
	path := writeSettings(t, userSettings)
	_, after, err := PlanInstall(path, testHookURL)
	if err != nil {
		t.Fatal(err)
	}
	hash := SettingsSHA256(after)
	if len(hash) != 64 {
		t.Fatalf("sha256 hex 64 karakter olmalı: %q", hash)
	}
	// Önizlemeden sonra dosya değişirse uygulama reddedilir ve dosyaya dokunulmaz.
	changed := strings.Replace(userSettings, `"theme": "dark"`, `"theme": "light"`, 1)
	if err = os.WriteFile(path, []byte(changed), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err = ApplyInstallChecked(path, testHookURL, installNow, hash); !errors.Is(err, ErrSettingsChanged) {
		t.Fatalf("beklenen ErrSettingsChanged, gelen %v", err)
	}
	if readFile(t, path) != changed {
		t.Fatal("reddedilen uygulama dosyayı değiştirdi")
	}
	if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 1 {
		t.Fatalf("reddedilen uygulama yedek bıraktı: %v", entries)
	}
	// Doğru özetle uygulanır; kaldırma da aynı denetimi yapar.
	_, after, _ = PlanInstall(path, testHookURL)
	if _, err = ApplyInstallChecked(path, testHookURL, installNow, SettingsSHA256(after)); err != nil {
		t.Fatal(err)
	}
	if _, err = ApplyUninstallChecked(path, testHookURL, installNow, "yanlis"); !errors.Is(err, ErrSettingsChanged) {
		t.Fatalf("uninstall: %v", err)
	}
}

func TestBackupsInTheSameSecondDoNotOverwriteEachOther(t *testing.T) {
	path := writeSettings(t, userSettings)
	first, err := ApplyInstall(path, testHookURL, installNow)
	if err != nil || first == "" {
		t.Fatalf("install: %q %v", first, err)
	}
	second, err := ApplyUninstall(path, testHookURL, installNow)
	if err != nil || second == "" {
		t.Fatalf("uninstall: %q %v", second, err)
	}
	if first == second {
		t.Fatalf("aynı saniyede aynı yedek adı: %s", first)
	}
	if readFile(t, first) != userSettings {
		t.Error("ilk yedek özgün içeriği taşımalı ve ezilmemeli")
	}
	if !strings.Contains(readFile(t, second), testHookURL) {
		t.Error("ikinci yedek kurulu hâli taşımalı")
	}
}

func TestConcurrentAppliesAreSerialized(t *testing.T) {
	path := writeSettings(t, userSettings)
	var wg sync.WaitGroup
	backups := make(chan string, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if backup, err := ApplyInstall(path, testHookURL, installNow); err != nil {
				t.Error(err)
			} else if backup != "" {
				backups <- backup
			}
		}()
	}
	wg.Wait()
	close(backups)
	n := 0
	for range backups {
		n++
	}
	// Seri çalışınca yalnız ilk uygulama değişiklik yapar ve yedek alır; diğerleri "değişiklik yok" der.
	if n != 1 {
		t.Fatalf("%d yedek alındı, beklenen 1", n)
	}
	if countOurHooks(t, parseJSON(t, readFile(t, path)), testHookURL) != len(HookEvents) {
		t.Fatal("dosya bozuldu")
	}
}
