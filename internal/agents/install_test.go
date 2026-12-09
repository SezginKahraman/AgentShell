package agents

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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

// legacySettings önceki kurulumun yazdığı biçimde (dokuz olay, her biri kendi grubunda) AgentShell girdileri olan,
// kullanıcının başka ayarlarını da taşıyan bir settings.json üretir.
func legacySettings(url string, timeout int) string {
	var events []string
	for _, event := range HookEvents {
		events = append(events, fmt.Sprintf(`    %q: [{"hooks": [{"type": "http", "url": %q, "timeout": %d}]}]`, event, url, timeout))
	}
	return `{
  "theme": "dark",
  "permissions": {"allow": ["Bash(ls:*)"]},
  "hooks": {
    "PreToolUse": [
      {"matcher": "Bash", "hooks": [{"type": "command", "command": "echo a && echo b"}]}
    ],
` + strings.Join(events, ",\n") + `
  },
  "env": {"A": "1"}
}
`
}

func TestPlanUninstallDoesNotWrite(t *testing.T) {
	content := legacySettings(testHookURL, 2)
	path := writeSettings(t, content)
	before, after, err := PlanUninstall(path, testHookURL)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != content || strings.Contains(string(after), "agent-events/claude-code") {
		t.Fatalf("before/after beklenen gibi değil:\n%s\n---\n%s", before, after)
	}
	if readFile(t, path) != content {
		t.Fatal("PlanUninstall dosyaya yazdı")
	}
	if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 1 {
		t.Fatalf("dizinde fazladan dosya: %v", entries)
	}
}

func TestUninstallRefusesInvalidJSON(t *testing.T) {
	for _, content := range []string{`{"hooks":`, `[1,2]`, `{"hooks": 5}`, `{"hooks":{"Stop":{}}}`, `{} trailing`} {
		path := writeSettings(t, content)
		if _, err := ApplyUninstall(path, testHookURL, installNow); err == nil {
			t.Errorf("%q kabul edildi", content)
		}
		if _, _, err := PlanUninstall(path, testHookURL); err == nil {
			t.Errorf("PlanUninstall %q kabul etti", content)
		}
		if got := readFile(t, path); got != content {
			t.Errorf("%q değişti: %q", content, got)
		}
		if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 1 {
			t.Errorf("%q için yedek ya da geçici dosya kaldı: %v", content, entries)
		}
	}
}

func TestUninstallRemovesOnlyAgentShellAndKeepsTheRest(t *testing.T) {
	mixed := `{
  "theme": "dark",
  "hooks": {
    "Stop": [
      {"hooks": [
        {"type": "command", "command": "notify-send done"},
        {"type": "http", "url": "http://127.0.0.1:4242/api/agent-events/claude-code", "timeout": 5}
      ]}
    ],
    "PreToolUse": [
      {"matcher": "Bash", "hooks": [{"type": "command", "command": "echo a && echo b"}]}
    ],
    "PostToolUse": [
      {"hooks": [{"type": "http", "url": "http://127.0.0.1:4243/api/agent-events/claude-code", "timeout": 2}]}
    ]
  },
  "permissions": {"allow": ["Bash(ls:*)"]}
}
`
	path := writeSettings(t, mixed)
	backup, err := ApplyUninstall(path, testHookURL, installNow)
	if err != nil || backup == "" {
		t.Fatalf("backup=%q err=%v", backup, err)
	}
	if readFile(t, backup) != mixed {
		t.Error("yedek özgün içerik olmalı")
	}
	got := readFile(t, path)
	after := parseJSON(t, got)
	if strings.Contains(got, "/api/agent-events/claude-code") {
		t.Fatalf("AgentShell girdileri kaldı:\n%s", got)
	}
	hooks := after["hooks"].(map[string]any)
	stop := hooks["Stop"].([]any)
	if len(stop) != 1 || len(stop[0].(map[string]any)["hooks"].([]any)) != 1 {
		t.Fatalf("Stop grubundaki başka hook korunmalı: %v", stop)
	}
	if _, has := hooks["PreToolUse"]; !has || len(hooks) != 2 {
		t.Fatalf("boşalan olaylar silinmeli, diğerleri kalmalı: %v", hooks)
	}
	if after["theme"] != "dark" || after["permissions"] == nil || !strings.Contains(got, "echo a && echo b") {
		t.Error("kullanıcının ayarları korunmalı")
	}
	// Anahtar sırası korunur.
	if strings.Index(got, `"theme"`) > strings.Index(got, `"hooks"`) || strings.Index(got, `"hooks"`) > strings.Index(got, `"permissions"`) {
		t.Errorf("anahtar sırası bozuldu:\n%s", got)
	}
	// Kaldıracak bir şey yoksa dosya olduğu gibi kalır, yedek alınmaz.
	again := readFile(t, path)
	if backup, err = ApplyUninstall(path, testHookURL, installNow.Add(time.Minute)); err != nil || backup != "" || readFile(t, path) != again {
		t.Fatalf("ikinci kaldırma: backup=%q err=%v", backup, err)
	}
	// Eksik dosya için kaldırma bir şey oluşturmaz.
	missing := filepath.Join(t.TempDir(), "nope", "settings.json")
	if backup, err = ApplyUninstall(missing, testHookURL, installNow); err != nil || backup != "" {
		t.Fatalf("eksik dosya: %q %v", backup, err)
	}
	if _, statErr := os.Stat(missing); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatal("eksik dosya için dosya oluşturuldu")
	}
}

func TestUninstallRemovesTheEmptiedHooksObjectOnlyWhenWeEmptiedIt(t *testing.T) {
	var events []string
	for _, event := range HookEvents {
		events = append(events, fmt.Sprintf(`%q: [{"hooks": [{"type": "http", "url": %q, "timeout": 2}]}]`, event, testHookURL))
	}
	path := writeSettings(t, `{"theme": "dark", "hooks": {`+strings.Join(events, ",")+`}}`+"\n")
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

func TestUninstallFollowsSymlinkAndKeepsTheMode(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "dotfiles-settings.json")
	if err := os.WriteFile(target, []byte(legacySettings(testHookURL, 2)), 0o640); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "settings.json")
	if err := os.Symlink(target, link); err != nil {
		t.Skip("symlink yok")
	}
	backup, err := ApplyUninstall(link, testHookURL, installNow)
	if err != nil {
		t.Fatal(err)
	}
	if info, lerr := os.Lstat(link); lerr != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("sembolik bağ korunmalı: %v %v", info, lerr)
	}
	if strings.Contains(readFile(t, target), testHookURL) {
		t.Error("hedef dosya güncellenmedi")
	}
	for _, p := range []string{target, backup} {
		if info, serr := os.Stat(p); serr != nil || info.Mode().Perm() != 0o640 {
			t.Errorf("%s izinleri: %v %v", p, info, serr)
		}
	}
}

func TestHookStatus(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nope.json")
	if st, err := HookStatusOf(missing, testHookURL); err != nil || st.Installed || st.Outdated || len(st.Events) != 0 {
		t.Fatalf("eksik dosya: %+v %v", st, err)
	}
	if st, _ := HookStatusOf(writeSettings(t, userSettings), testHookURL); st.Installed || st.Outdated {
		t.Fatalf("girdisiz: %+v", st)
	}
	st, err := HookStatusOf(writeSettings(t, legacySettings(testHookURL, 2)), testHookURL)
	if err != nil || !st.Installed || st.Outdated || len(st.Events) != len(HookEvents) {
		t.Fatalf("kurulu: %+v %v", st, err)
	}
	// Başka port ya da eski zaman aşımı eskimiş sayılır.
	if st, _ = HookStatusOf(writeSettings(t, legacySettings("http://127.0.0.1:4243/api/agent-events/claude-code", 2)), testHookURL); !st.Outdated || st.Installed {
		t.Fatalf("eski port: %+v", st)
	}
	if st, _ = HookStatusOf(writeSettings(t, legacySettings(testHookURL, 5)), testHookURL); !st.Outdated || st.Installed || len(st.Events) != 0 {
		t.Fatalf("eski zaman aşımı: %+v", st)
	}
	if _, err = HookStatusOf(writeSettings(t, "{bozuk"), testHookURL); err == nil {
		t.Error("bozuk JSON için hata beklenirdi")
	}
}

func TestHasAgentShellHookEntries(t *testing.T) {
	if HasAgentShellHookEntries(filepath.Join(t.TempDir(), "yok.json")) {
		t.Error("eksik dosya")
	}
	if HasAgentShellHookEntries(writeSettings(t, userSettings)) || HasAgentShellHookEntries(writeSettings(t, "{bozuk")) {
		t.Error("AgentShell girdisi yok")
	}
	if !HasAgentShellHookEntries(writeSettings(t, legacySettings("http://127.0.0.1:9999/api/agent-events/claude-code", 5))) {
		t.Error("başka port ya da zaman aşımıyla da olsa eski girdi bulunmalı")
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
	path := writeSettings(t, legacySettings(testHookURL, 2))
	_, after, err := PlanUninstall(path, testHookURL)
	if err != nil {
		t.Fatal(err)
	}
	hash := SettingsSHA256(after)
	if len(hash) != 64 {
		t.Fatalf("sha256 hex 64 karakter olmalı: %q", hash)
	}
	// Önizlemeden sonra dosya değişirse uygulama reddedilir ve dosyaya dokunulmaz.
	changed := strings.Replace(legacySettings(testHookURL, 2), `"theme": "dark"`, `"theme": "light"`, 1)
	if err = os.WriteFile(path, []byte(changed), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err = ApplyUninstallChecked(path, testHookURL, installNow, hash); !errors.Is(err, ErrSettingsChanged) {
		t.Fatalf("beklenen ErrSettingsChanged, gelen %v", err)
	}
	if readFile(t, path) != changed {
		t.Fatal("reddedilen uygulama dosyayı değiştirdi")
	}
	if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 1 {
		t.Fatalf("reddedilen uygulama yedek bıraktı: %v", entries)
	}
	_, after, _ = PlanUninstall(path, testHookURL)
	if _, err = ApplyUninstallChecked(path, testHookURL, installNow, SettingsSHA256(after)); err != nil {
		t.Fatal(err)
	}
}

func TestBackupsInTheSameSecondDoNotOverwriteEachOther(t *testing.T) {
	path := writeSettings(t, legacySettings(testHookURL, 2))
	first, err := ApplyUninstall(path, testHookURL, installNow)
	if err != nil || first == "" {
		t.Fatalf("ilk kaldırma: %q %v", first, err)
	}
	// Dosya yeniden bozulur (başka bir yazar girdileri geri getirir) ve aynı saniyede yeniden kaldırılır.
	if err = os.WriteFile(path, []byte(legacySettings(testHookURL, 2)), 0o600); err != nil {
		t.Fatal(err)
	}
	second, err := ApplyUninstall(path, testHookURL, installNow)
	if err != nil || second == "" || first == second {
		t.Fatalf("aynı saniyede aynı yedek adı: %q %q %v", first, second, err)
	}
	if !strings.Contains(readFile(t, first), testHookURL) || !strings.Contains(readFile(t, second), testHookURL) {
		t.Error("iki yedek de girdili özgün içeriği taşımalı")
	}
}

func TestConcurrentAppliesAreSerialized(t *testing.T) {
	path := writeSettings(t, legacySettings(testHookURL, 2))
	var wg sync.WaitGroup
	backups := make(chan string, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if backup, err := ApplyUninstall(path, testHookURL, installNow); err != nil {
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
	if HasAgentShellHookEntries(path) {
		t.Fatal("girdiler kaldırılmalıydı")
	}
}
