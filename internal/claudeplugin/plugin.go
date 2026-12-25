// Package claudeplugin AgentShell'in Claude Code eklentisini yazar, kurar, onarır ve kaldırır. Kurulum, etkinleştirme,
// güncelleme ve kaldırma yalnız `claude plugin` komutlarıyla yapılır; AgentShell ~/.claude/settings.json'a kendisi
// bir şey yazmaz (eski kanca girdilerini kaldırmak dışında, bkz. internal/agents).
package claudeplugin

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/agentshell/agentshell/internal/agents"
)

const (
	// MarketplaceName yerel pazar yerinin, PluginName eklentinin adıdır.
	MarketplaceName = "agentshell-local"
	PluginName      = "agentshell"
	// PluginKey Claude Code'un eklentiyi kayıtlarında (installed_plugins.json, enabledPlugins) andığı anahtardır.
	PluginKey = PluginName + "@" + MarketplaceName

	hookTimeoutSeconds = 2
	// permissionTimeoutSeconds izin kancasının kullanıcıyı bekleyeceği süredir. Pencere bu sırada açık kalır, süre dolunca yalnız orada cevaplanır.
	permissionTimeoutSeconds = 12 * 60 * 60
)

//go:embed template/track.md template/untrack.md
var templates embed.FS

// hookEntry eklentinin hooks.json'undaki tek kanca girdisidir (alan sırası type, url, timeout).
type hookEntry struct {
	Type    string `json:"type"`
	URL     string `json:"url"`
	Timeout int    `json:"timeout"`
}

type hookGroup struct {
	Matcher string      `json:"matcher,omitempty"`
	Hooks   []hookEntry `json:"hooks"`
}

var versionPattern = regexp.MustCompile(`^v?(\d+)(?:\.(\d+))?(?:\.(\d+))?`)

// NormalizeVersion yapı sürümünü x.y.z biçimine getirir: baştaki "v", "-rc.1" ve "+build" gibi ekler atılır,
// eksik parçalar 0 olur. Tanınmayan sürüm "0.0.0" olur.
func NormalizeVersion(version string) string {
	m := versionPattern.FindStringSubmatch(strings.TrimSpace(version))
	if m == nil {
		return "0.0.0"
	}
	parts := make([]string, 3)
	for i := range parts {
		parts[i] = "0"
		if m[i+1] != "" {
			parts[i] = m[i+1]
		}
	}
	return strings.Join(parts, ".")
}

func marshalIndent(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// guardEvent araç çalışmadan önce gelir; yalnız Slack'e mesaj yazan araçlarda dinlenir (kopya mesaj denetimi).
const guardEvent = "PreToolUse"

// WritePlugin yerel pazar yerini ve eklentiyi dir altına yazar: .claude-plugin/marketplace.json,
// agentshell/.claude-plugin/plugin.json, agentshell/hooks/hooks.json (dokuz olay ve izin penceresi matcher'sız, Slack gönderiminin öncesi matcher'lı, hookURL'ye http kancası)
// ve agentshell/commands/track.md, untrack.md. Aynı girdiyle yeniden yazmak aynı baytları üretir.
func WritePlugin(dir, hookURL, version string) error {
	entries := []hookEntry{{Type: "http", URL: hookURL, Timeout: hookTimeoutSeconds}}
	hooks := map[string][]hookGroup{guardEvent: {{Matcher: agents.SlackSendMatcher, Hooks: entries}}}
	for _, event := range agents.HookEvents {
		hooks[event] = []hookGroup{{Hooks: entries}}
	}
	hooks[agents.PermissionEvent] = []hookGroup{{Hooks: []hookEntry{{Type: "http", URL: hookURL, Timeout: permissionTimeoutSeconds}}}}
	order := append([]string{guardEvent, agents.PermissionEvent}, agents.HookEvents...)
	// Olay sırası sabit kalsın diye hooks.json elle sıralı yazılır (map anahtarları alfabetik olurdu).
	var hooksJSON bytes.Buffer
	hooksJSON.WriteString("{\n  \"hooks\": {\n")
	for i, event := range order {
		body, err := marshalIndent(hooks[event])
		if err != nil {
			return err
		}
		fmt.Fprintf(&hooksJSON, "    %q: %s", event, indentFrom(strings.TrimRight(string(body), "\n"), "    "))
		if i < len(order)-1 {
			hooksJSON.WriteString(",")
		}
		hooksJSON.WriteString("\n")
	}
	hooksJSON.WriteString("  }\n}\n")

	type marketplacePlugin struct {
		Name        string `json:"name"`
		Source      string `json:"source"`
		Description string `json:"description"`
	}
	marketplace, err := marshalIndent(struct {
		Name    string              `json:"name"`
		Owner   map[string]string   `json:"owner"`
		Plugins []marketplacePlugin `json:"plugins"`
	}{MarketplaceName, map[string]string{"name": "AgentShell"}, []marketplacePlugin{{PluginName, "./" + PluginName, "AgentShell sohbet takibi: kancalar ve /agentshell:track komutu"}}})
	if err != nil {
		return err
	}
	manifest, err := marshalIndent(struct {
		Name        string `json:"name"`
		Version     string `json:"version"`
		Description string `json:"description"`
	}{PluginName, NormalizeVersion(version), "AgentShell sohbet takibi"})
	if err != nil {
		return err
	}
	files := map[string][]byte{
		filepath.Join(".claude-plugin", "marketplace.json"):        marketplace,
		filepath.Join(PluginName, ".claude-plugin", "plugin.json"): manifest,
		filepath.Join(PluginName, "hooks", "hooks.json"):           hooksJSON.Bytes(),
	}
	for _, name := range []string{"track", "untrack"} {
		body, readErr := templates.ReadFile("template/" + name + ".md")
		if readErr != nil {
			return readErr
		}
		files[filepath.Join(PluginName, "commands", name+".md")] = body
	}
	for rel, content := range files {
		if err = writeFile(filepath.Join(dir, rel), content); err != nil {
			return err
		}
	}
	return nil
}

// indentFrom ilk satır dışındaki satırlara prefix ekler (iç içe JSON girintisi için).
func indentFrom(text, prefix string) string {
	return strings.ReplaceAll(text, "\n", "\n"+prefix)
}

// writeFile içeriği aynı dizindeki geçici bir dosyaya yazıp yerine taşır; içerik aynıysa dosyaya dokunmaz.
func writeFile(path string, content []byte) error {
	if existing, err := os.ReadFile(path); err == nil && bytes.Equal(existing, content) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".agentshell-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err = tmp.Write(content); err == nil {
		err = tmp.Chmod(0o644)
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(name, path)
}

// Service eklentinin kurulum yaşam döngüsünü yönetir. Home kullanıcının ev dizinidir (testlerde geçici dizin).
type Service struct {
	Home    string
	Version string
	HookURL string
	CLI     CLI
	// Probe `claude` komutunu bulur ve sürümünü döner; nil ya da bulamazsa CLI yok sayılır.
	Probe func(ctx context.Context) (version string, found bool)

	// now testler içindir; probe sonucu 1 dakika önbelleklenir ve yaşam döngüsü komutlarından sonra geçersiz kılınır.
	now        func() time.Time
	probeMu    sync.Mutex
	probeAt    time.Time
	probeVer   string
	probeFound bool
}

const probeCacheTTL = time.Minute

func (s *Service) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// probe Probe sonucunu bir dakika önbellekler: Ayarlar durumu her okuduğunda oturum kabuğu açılmasın.
func (s *Service) probe(ctx context.Context) (string, bool) {
	if s.Probe == nil {
		return "", false
	}
	s.probeMu.Lock()
	defer s.probeMu.Unlock()
	if !s.probeAt.IsZero() && s.clock().Sub(s.probeAt) < probeCacheTTL {
		return s.probeVer, s.probeFound
	}
	s.probeVer, s.probeFound = s.Probe(ctx)
	s.probeAt = s.clock()
	return s.probeVer, s.probeFound
}

func (s *Service) invalidateProbe() {
	s.probeMu.Lock()
	s.probeAt = time.Time{}
	s.probeMu.Unlock()
}

// Dir eklentinin yazıldığı yerel pazar yeri klasörüdür (~/.agentshell/claude-plugin).
func (s *Service) Dir() string { return filepath.Join(s.Home, ".agentshell", "claude-plugin") }

func (s *Service) settingsPath() string { return filepath.Join(s.Home, ".claude", "settings.json") }

func (s *Service) installedPath() string {
	return filepath.Join(s.Home, ".claude", "plugins", "installed_plugins.json")
}

func (s *Service) run(ctx context.Context, steps ...[]string) error {
	// Komutlar claude'un kendisini değiştirebilir (kurulum, güncelleme): sürüm bilgisi yeniden okunsun.
	defer s.invalidateProbe()
	if s.CLI == nil {
		return errors.New("claude CLI is not configured")
	}
	for _, args := range steps {
		if out, err := s.CLI.Run(ctx, args...); err != nil {
			return fmt.Errorf("claude %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(out))
		}
	}
	return nil
}

func (s *Service) knownMarketplacesPath() string {
	return filepath.Join(s.Home, ".claude", "plugins", "known_marketplaces.json")
}

// InstallSteps Install'un çalıştıracağı `claude` komutlarını (argüman listeleri) döner. Komutlar yeniden çalıştırılabilir
// olsun diye durum okunur: pazar yeri Claude Code'da zaten kayıtlıysa `marketplace add` yerine `marketplace update`,
// eklenti zaten kuruluysa `install` yerine `update` kullanılır.
func (s *Service) InstallSteps() [][]string {
	marketplace := []string{"plugin", "marketplace", "add", s.Dir()}
	if marketplaceKnown(s.knownMarketplacesPath()) {
		marketplace = []string{"plugin", "marketplace", "update", MarketplaceName}
	}
	plugin := []string{"plugin", "install", PluginKey, "--scope", "user"}
	if _, installed := readInstalledVersion(s.installedPath()); installed {
		plugin = []string{"plugin", "update", PluginKey, "--scope", "user"}
	}
	return [][]string{marketplace, plugin}
}

// UninstallSteps Uninstall'un çalıştıracağı komutlardır.
func (s *Service) UninstallSteps() [][]string {
	return [][]string{
		{"plugin", "uninstall", PluginKey, "--scope", "user"},
		{"plugin", "marketplace", "remove", MarketplaceName},
	}
}

// Install eklenti klasörünü yazar, ardından InstallSteps komutlarını çalıştırır.
func (s *Service) Install(ctx context.Context) error {
	if err := WritePlugin(s.Dir(), s.HookURL, s.Version); err != nil {
		return err
	}
	return s.run(ctx, s.InstallSteps()...)
}

// Uninstall eklentiyi kaldırır, ardından pazar yerini siler.
func (s *Service) Uninstall(ctx context.Context) error {
	return s.run(ctx, s.UninstallSteps()...)
}

// EnableSteps Enable'ın çalıştıracağı komutlardır.
func (s *Service) EnableSteps() [][]string {
	return [][]string{{"plugin", "enable", PluginKey, "--scope", "user"}}
}

// Enable eklentiyi kullanıcı kapsamında yeniden etkinleştirir (onarım ve Ayarlar'daki Etkinleştir düğmesi bunu kullanır).
func (s *Service) Enable(ctx context.Context) error {
	return s.run(ctx, s.EnableSteps()...)
}

// Update eklenti klasörünü güncel sürümle yeniden yazar, pazar yerini ve eklentiyi güncelletir (port değişince de bu kullanılır).
func (s *Service) Update(ctx context.Context) error {
	if err := WritePlugin(s.Dir(), s.HookURL, s.Version); err != nil {
		return err
	}
	return s.run(ctx,
		[]string{"plugin", "marketplace", "update", MarketplaceName},
		[]string{"plugin", "update", PluginKey, "--scope", "user"})
}

// Enabled değerleri: settings.json enabledPlugins içinde eklenti girdisi yok, true ya da false.
const (
	EnabledMissing = "missing"
	EnabledTrue    = "true"
	EnabledFalse   = "false"
	// EnabledUnreadable ayar dosyası okunamıyor, boş, bozuk ya da girdi beklenmeyen bir değer taşıyor demektir.
	// Bu durumda hiçbir şey yapılmaz (özellikle onarım): kullanıcının dosyası yarım yazılmış olabilir.
	EnabledUnreadable = "unreadable"
)

// PluginStatus Ayarlar'da gösterilen eklenti durumudur.
type PluginStatus struct {
	CLIFound         bool   `json:"cli_found"`
	CLIVersion       string `json:"cli_version,omitempty"`
	Installed        bool   `json:"installed"`
	InstalledVersion string `json:"installed_version,omitempty"`
	Enabled          string `json:"enabled"`
	// Outdated kurulu sürüm AgentShell'inkinden farklıysa true olur.
	Outdated bool `json:"outdated"`
	// OldHooks settings.json'da önceki kurulumdan kalma AgentShell kanca girdileri varsa true olur (olaylar ikilenir).
	OldHooks bool `json:"old_hooks"`
}

// Status Claude Code'un kayıt dosyalarını okuyarak eklentinin durumunu döner; hiçbir dosyaya yazmaz.
func (s *Service) Status(ctx context.Context) PluginStatus {
	st := PluginStatus{Enabled: EnabledMissing}
	st.CLIVersion, st.CLIFound = s.probe(ctx)
	st.InstalledVersion, st.Installed = readInstalledVersion(s.installedPath())
	st.Enabled, _ = readEnabled(s.settingsPath())
	if st.Installed {
		st.Outdated = NormalizeVersion(st.InstalledVersion) != NormalizeVersion(s.Version)
	}
	st.OldHooks = agents.HasAgentShellHookEntries(s.settingsPath())
	return st
}

// readInstalledVersion installed_plugins.json'da eklenti girdisini arar; kullanıcı kapsamlı kayıt varsa onu tercih eder.
func readInstalledVersion(path string) (version string, installed bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	var doc struct {
		Plugins map[string][]struct {
			Scope   string `json:"scope"`
			Version string `json:"version"`
		} `json:"plugins"`
	}
	if json.Unmarshal(raw, &doc) != nil {
		return "", false
	}
	records := doc.Plugins[PluginKey]
	if len(records) == 0 {
		return "", false
	}
	for _, r := range records {
		if r.Scope == "user" {
			return r.Version, true
		}
	}
	return records[0].Version, true
}

// readEnabled settings.json enabledPlugins girdisini okur. İkinci değer, dosyanın geçerli bir JSON nesnesi olarak
// çözüldüğünü söyler. Dosya yoksa ("missing", false) döner; okunamayan, boş, bozuk, nesne olmayan dosya ya da
// beklenmeyen değerli girdi "unreadable" olur. Geçerli nesnede girdi ya da enabledPlugins hiç yoksa ("missing", true).
func readEnabled(path string) (state string, parsed bool) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return EnabledMissing, false
	}
	if err != nil || len(bytes.TrimSpace(raw)) == 0 {
		return EnabledUnreadable, false
	}
	var doc map[string]json.RawMessage
	if json.Unmarshal(raw, &doc) != nil || doc == nil {
		return EnabledUnreadable, false
	}
	section, present := doc["enabledPlugins"]
	if !present {
		return EnabledMissing, true
	}
	var entries map[string]json.RawMessage
	if json.Unmarshal(section, &entries) != nil || entries == nil {
		return EnabledUnreadable, false
	}
	value, present := entries[PluginKey]
	if !present {
		return EnabledMissing, true
	}
	switch strings.TrimSpace(string(value)) {
	case "true":
		return EnabledTrue, true
	case "false":
		return EnabledFalse, true
	}
	return EnabledUnreadable, false
}

// marketplaceKnown known_marketplaces.json'da AgentShell pazar yerinin kayıtlı olup olmadığını söyler.
func marketplaceKnown(path string) bool {
	raw, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var doc map[string]json.RawMessage
	if json.Unmarshal(raw, &doc) != nil {
		return false
	}
	_, known := doc[MarketplaceName]
	return known
}
