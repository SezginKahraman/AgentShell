package agents

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// HookEvents AgentShell'in Claude Code'dan dinlediği hook olaylarıdır.
var HookEvents = []string{"SessionStart", "UserPromptSubmit", "PostToolUse", "PostToolUseFailure", "Notification", "Stop", "SubagentStart", "SubagentStop", "SessionEnd"}

const (
	// HookPath AgentShell hook girdilerini tanıyan URL yoludur.
	HookPath = "/api/agent-events/claude-code"
	// hookTimeoutSeconds hook isteğinin zaman aşımıdır; hook Claude Code'u yavaşlatmamalı.
	hookTimeoutSeconds = 2
)

// ErrSettingsChanged ayar dosyası önizlemeden sonra değiştiği için uygulamanın reddedildiğini bildirir.
var ErrSettingsChanged = errors.New("settings changed since the preview")

// applyMu uygulama ve kaldırmayı sırayla çalıştırır: çift tıklama ya da eşzamanlı istek yedeği ve dosyayı karıştırmasın.
var applyMu sync.Mutex

// SettingsSHA256 yazılacak içeriğin özetidir; önizleme bunu döner, uygulama bunu geri ister.
func SettingsSHA256(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

// HookStatus Claude Code ayar dosyasındaki AgentShell hook'larının durumudur.
// Outdated, AgentShell yolunu taşıyan ama beklenen girdiden (host, port, tür ya da zaman aşımı) farklı girdiler varsa true olur.
type HookStatus struct {
	Installed bool     `json:"installed"`
	Outdated  bool     `json:"outdated"`
	Events    []string `json:"events"`
}

// HookStatusOf ayar dosyasını okuyup hook durumunu döner; dosya yoksa hiçbir şey kurulu değildir.
func HookStatusOf(settingsPath, hookURL string) (HookStatus, error) {
	status := HookStatus{Events: []string{}}
	raw, _, err := readSettings(settingsPath)
	if err != nil {
		return status, err
	}
	_, hooks, err := parseSettings(raw)
	if err != nil {
		return status, err
	}
	found := map[string]bool{}
	for _, key := range hooks.keys {
		groups, err := parseGroups(key, hooks.values[key])
		if err != nil {
			return status, err
		}
		for _, group := range groups {
			for _, hook := range groupHooks(group) {
				entry, ok := parseAgentShellEntry(hook)
				if !ok {
					continue
				}
				if entry.current(hookURL) {
					found[key] = true
				} else {
					status.Outdated = true
				}
			}
		}
	}
	for _, event := range HookEvents {
		if found[event] {
			status.Events = append(status.Events, event)
		}
	}
	status.Installed = len(status.Events) == len(HookEvents)
	return status, nil
}

// PlanInstall kurulumun yazacağı içeriği hesaplar ama hiçbir şey yazmaz. before ayar dosyasının
// mevcut baytlarıdır (dosya yoksa boş), after kurulumdan sonraki hâlidir.
func PlanInstall(settingsPath, hookURL string) (before, after []byte, err error) {
	return plan(settingsPath, func(root, hooks *jsonObject) (bool, error) { return installInto(root, hooks, hookURL) })
}

// PlanUninstall kaldırmanın yazacağı içeriği hesaplar ama hiçbir şey yazmaz.
func PlanUninstall(settingsPath, hookURL string) (before, after []byte, err error) {
	return plan(settingsPath, uninstallFrom)
}

// ApplyInstall hook'ları kurar. Dosya değişecekse önce yanındaki bir yedeğe kopyalanır (yedek yolu döner);
// zaten kuruluysa hiçbir şey yazılmaz ve yedek yolu boştur.
func ApplyInstall(settingsPath, hookURL string, now time.Time) (backupPath string, err error) {
	return ApplyInstallChecked(settingsPath, hookURL, now, "")
}

// ApplyInstallChecked ApplyInstall gibidir; expectedSHA256 doluysa yazılacak içeriğin özeti ona eşit olmalıdır,
// değilse (dosya önizlemeden sonra değişti) ErrSettingsChanged döner ve hiçbir şey yazılmaz.
func ApplyInstallChecked(settingsPath, hookURL string, now time.Time, expectedSHA256 string) (backupPath string, err error) {
	return apply(settingsPath, now, expectedSHA256, func(root, hooks *jsonObject) (bool, error) { return installInto(root, hooks, hookURL) })
}

// ApplyUninstall AgentShell yolunu taşıyan bütün hook girdilerini ve onların boşalttığı grupları kaldırır.
func ApplyUninstall(settingsPath, hookURL string, now time.Time) (backupPath string, err error) {
	return ApplyUninstallChecked(settingsPath, hookURL, now, "")
}

// ApplyUninstallChecked ApplyUninstall'ın özet denetimli hâlidir (bkz. ApplyInstallChecked).
func ApplyUninstallChecked(settingsPath, hookURL string, now time.Time, expectedSHA256 string) (backupPath string, err error) {
	return apply(settingsPath, now, expectedSHA256, uninstallFrom)
}

type edit func(root, hooks *jsonObject) (changed bool, err error)

func plan(settingsPath string, fn edit) (before, after []byte, err error) {
	before, _, err = readSettings(settingsPath)
	if err != nil {
		return nil, nil, err
	}
	after, err = rewrite(before, fn)
	return before, after, err
}

func apply(settingsPath string, now time.Time, expectedSHA256 string, fn edit) (string, error) {
	applyMu.Lock()
	defer applyMu.Unlock()
	target := resolveTarget(settingsPath)
	before, exists, err := readSettings(target)
	if err != nil {
		return "", err
	}
	after, err := rewrite(before, fn)
	if err != nil {
		return "", err
	}
	if expectedSHA256 != "" && SettingsSHA256(after) != expectedSHA256 {
		return "", ErrSettingsChanged
	}
	if bytes.Equal(before, after) {
		return "", nil
	}
	perm := os.FileMode(0o600)
	backupPath := ""
	if exists {
		info, statErr := os.Stat(target)
		if statErr != nil {
			return "", statErr
		}
		perm = info.Mode().Perm()
		backupPath = freeBackupPath(target + ".agentshell-backup-" + now.Format("20060102-150405"))
		if err = writeFile(backupPath, before, perm); err != nil {
			return "", fmt.Errorf("backup settings: %w", err)
		}
	} else if err = os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return "", err
	}
	if err = writeFile(target, after, perm); err != nil {
		return "", err
	}
	return backupPath, nil
}

// freeBackupPath aynı saniyede alınan yedeklerin birbirini ezmemesi için var olan bir adın sonuna sayaç ekler.
func freeBackupPath(base string) string {
	path := base
	for n := 2; ; n++ {
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			return path
		}
		path = base + "-" + strconv.Itoa(n)
	}
}

// MaskSettingsSecrets ayar metnini önizlemede göstermek için gizli değerlerden arındırır: "env" nesnelerinin
// (mcpServers.*.env dahil) ve adında "header" geçen anahtarların altındaki bütün metin değerleri "***" olur.
// Metin 2 boşluk girintiyle yeniden yazılır; önce ve sonra aynı biçimde olduğundan fark yalnız gerçek değişikliği
// gösterir. Dosyaya yazılan içerik maskelenmez. Çözülemeyen girdi olduğu gibi döner.
func MaskSettingsSecrets(raw []byte) []byte {
	if len(bytes.TrimSpace(raw)) == 0 {
		return raw
	}
	masked, err := maskValue(bytes.TrimSpace(raw), false)
	if err != nil {
		return raw
	}
	var out bytes.Buffer
	if json.Indent(&out, masked, "", "  ") != nil {
		return raw
	}
	out.WriteByte('\n')
	return out.Bytes()
}

func maskValue(raw json.RawMessage, hidden bool) (json.RawMessage, error) {
	switch raw[0] {
	case '{':
		obj, err := parseObject(raw)
		if err != nil {
			return nil, err
		}
		for _, key := range obj.keys {
			lower := strings.ToLower(key)
			child, err := maskValue(obj.values[key], hidden || lower == "env" || strings.Contains(lower, "header"))
			if err != nil {
				return nil, err
			}
			obj.values[key] = child
		}
		return obj.bytes(), nil
	case '[':
		var items []json.RawMessage
		if err := json.Unmarshal(raw, &items); err != nil {
			return nil, err
		}
		for i, item := range items {
			child, err := maskValue(bytes.TrimSpace(item), hidden)
			if err != nil {
				return nil, err
			}
			items[i] = child
		}
		return joinArray(items), nil
	case '"':
		if hidden {
			return json.RawMessage(`"***"`), nil
		}
	}
	return raw, nil
}

// rewrite ayarı çözer, fn ile düzenler ve değişiklik varsa 2 boşluk girintili, sonda satır sonlu hâlini döner.
// Değişiklik yoksa girdi baytları aynen döner (dosya yeniden biçimlendirilmez).
func rewrite(raw []byte, fn edit) ([]byte, error) {
	root, hooks, err := parseSettings(raw)
	if err != nil {
		return nil, err
	}
	changed, err := fn(root, hooks)
	if err != nil {
		return nil, err
	}
	if !changed {
		return raw, nil
	}
	if len(hooks.keys) == 0 {
		root.remove("hooks")
	} else {
		root.set("hooks", hooks.bytes())
	}
	var out bytes.Buffer
	if err = json.Indent(&out, root.bytes(), "", "  "); err != nil {
		return nil, err
	}
	out.WriteByte('\n')
	return out.Bytes(), nil
}

// installInto dokuz olayın her birine, adresi hookURL olan tek bir grup ekler. Bu adrese ait yinelenen girdiler
// ve AgentShell yolunu taşıyan eski adresli girdiler kaldırılır; kullanıcının diğer girdilerine dokunulmaz.
func installInto(root, hooks *jsonObject, hookURL string) (bool, error) {
	changed := false
	for _, event := range HookEvents {
		groups, err := parseGroups(event, hooks.values[event])
		if err != nil {
			return false, err
		}
		haveCurrent := false
		groups, groupsChanged, err := filterGroups(groups, func(e agentShellEntry) bool {
			if !e.current(hookURL) || haveCurrent {
				return false
			}
			haveCurrent = true
			return true
		})
		if err != nil {
			return false, err
		}
		if !haveCurrent {
			entry, err := newGroup(hookURL)
			if err != nil {
				return false, err
			}
			groups, groupsChanged = append(groups, entry), true
		}
		if groupsChanged {
			hooks.set(event, joinArray(groups))
			changed = true
		}
	}
	return changed, nil
}

// uninstallFrom AgentShell yolunu taşıyan her girdiyi kaldırır; boşalan grup ve olay anahtarı da silinir.
func uninstallFrom(root, hooks *jsonObject) (bool, error) {
	changed := false
	for _, event := range append([]string(nil), hooks.keys...) {
		groups, err := parseGroups(event, hooks.values[event])
		if err != nil {
			return false, err
		}
		groups, groupsChanged, err := filterGroups(groups, func(agentShellEntry) bool { return false })
		if err != nil {
			return false, err
		}
		if !groupsChanged {
			continue
		}
		changed = true
		if len(groups) == 0 {
			hooks.remove(event)
		} else {
			hooks.set(event, joinArray(groups))
		}
	}
	return changed, nil
}

// filterGroups AgentShell girdilerinden keep(girdi) false dönenleri atar; hook'ları boşalan grubu da atar.
func filterGroups(groups []json.RawMessage, keep func(agentShellEntry) bool) ([]json.RawMessage, bool, error) {
	var out []json.RawMessage
	changed := false
	for _, group := range groups {
		inner := groupHooks(group)
		var kept []json.RawMessage
		dropped := false
		for _, hook := range inner {
			if entry, ok := parseAgentShellEntry(hook); ok && !keep(entry) {
				dropped = true
				continue
			}
			kept = append(kept, hook)
		}
		if !dropped {
			out = append(out, group)
			continue
		}
		changed = true
		if len(kept) == 0 {
			continue
		}
		obj, err := parseObject(group)
		if err != nil {
			return nil, false, err
		}
		obj.set("hooks", joinArray(kept))
		out = append(out, obj.bytes())
	}
	return out, changed, nil
}

func newGroup(hookURL string) (json.RawMessage, error) {
	type hook struct {
		Type    string `json:"type"`
		URL     string `json:"url"`
		Timeout int    `json:"timeout"`
	}
	return marshalNoEscape(map[string][]hook{"hooks": {{Type: "http", URL: hookURL, Timeout: hookTimeoutSeconds}}})
}

// agentShellEntry AgentShell yolunu taşıyan bir hook girdisidir.
type agentShellEntry struct {
	Type    string   `json:"type"`
	URL     string   `json:"url"`
	Timeout *float64 `json:"timeout"`
}

// parseAgentShellEntry hook girdisinin URL'si AgentShell yolunu taşıyorsa girdiyi döner.
func parseAgentShellEntry(hook json.RawMessage) (agentShellEntry, bool) {
	var e agentShellEntry
	if json.Unmarshal(hook, &e) != nil || e.URL == "" {
		return e, false
	}
	u, err := url.Parse(e.URL)
	if err != nil || u.Path != HookPath {
		return e, false
	}
	return e, true
}

// current girdinin AgentShell'in bugün yazacağı girdiyle aynı olduğunu söyler: aynı adres, http türü, aynı zaman aşımı.
func (e agentShellEntry) current(hookURL string) bool {
	return sameEndpoint(e.URL, hookURL) && e.Type == "http" && e.Timeout != nil && *e.Timeout == hookTimeoutSeconds
}

func sameEndpoint(a, b string) bool {
	ua, errA := url.Parse(a)
	ub, errB := url.Parse(b)
	return errA == nil && errB == nil && ua.Host == ub.Host && ua.Path == ub.Path
}

// groupHooks bir grubun hooks dizisini döner; grup nesne değilse ya da dizisi yoksa boş.
func groupHooks(group json.RawMessage) []json.RawMessage {
	var g struct {
		Hooks []json.RawMessage `json:"hooks"`
	}
	if json.Unmarshal(group, &g) != nil {
		return nil
	}
	return g.Hooks
}

func parseGroups(event string, raw json.RawMessage) ([]json.RawMessage, error) {
	if raw == nil {
		return nil, nil
	}
	var groups []json.RawMessage
	if err := json.Unmarshal(raw, &groups); err != nil {
		return nil, fmt.Errorf("hooks.%s is not an array", event)
	}
	return groups, nil
}

func joinArray(items []json.RawMessage) json.RawMessage {
	var b bytes.Buffer
	b.WriteByte('[')
	for i, item := range items {
		if i > 0 {
			b.WriteByte(',')
		}
		b.Write(item)
	}
	b.WriteByte(']')
	return b.Bytes()
}

func marshalNoEscape(v any) (json.RawMessage, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(b.Bytes(), "\n"), nil
}

// jsonObject anahtar sırasını koruyan, değerleri ham JSON olarak tutan bir nesnedir:
// kullanıcının ayar dosyasındaki bilmediğimiz kısımlar yeniden yazılırken bozulmaz.
type jsonObject struct {
	keys   []string
	values map[string]json.RawMessage
}

func newObject() *jsonObject { return &jsonObject{values: map[string]json.RawMessage{}} }

func parseObject(raw []byte) (*jsonObject, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return nil, errors.New("not a JSON object")
	}
	obj := newObject()
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, _ := keyTok.(string)
		var value json.RawMessage
		if err = dec.Decode(&value); err != nil {
			return nil, err
		}
		obj.set(key, value)
	}
	if _, err = dec.Token(); err != nil {
		return nil, err
	}
	if _, err = dec.Token(); err != io.EOF {
		return nil, errors.New("unexpected data after the JSON object")
	}
	return obj, nil
}

func (o *jsonObject) set(key string, value json.RawMessage) {
	if _, exists := o.values[key]; !exists {
		o.keys = append(o.keys, key)
	}
	o.values[key] = value
}

func (o *jsonObject) remove(key string) {
	if _, exists := o.values[key]; !exists {
		return
	}
	delete(o.values, key)
	for i, k := range o.keys {
		if k == key {
			o.keys = append(o.keys[:i], o.keys[i+1:]...)
			break
		}
	}
}

func (o *jsonObject) bytes() []byte {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, key := range o.keys {
		if i > 0 {
			b.WriteByte(',')
		}
		name, _ := marshalNoEscape(key)
		b.Write(name)
		b.WriteByte(':')
		b.Write(o.values[key])
	}
	b.WriteByte('}')
	return b.Bytes()
}

// parseSettings ayar dosyasını (boşsa `{}`) üst nesne ve hooks nesnesi olarak çözer; hooks yoksa boş bir nesne döner.
func parseSettings(raw []byte) (root, hooks *jsonObject, err error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = []byte("{}")
	}
	if root, err = parseObject(raw); err != nil {
		return nil, nil, fmt.Errorf("settings.json is not a valid JSON object: %w", err)
	}
	hooks = newObject()
	if value, ok := root.values["hooks"]; ok {
		if hooks, err = parseObject(value); err != nil {
			return nil, nil, fmt.Errorf("settings.json: hooks is not an object: %w", err)
		}
	}
	return root, hooks, nil
}

// resolveTarget ayar dosyası bir sembolik bağsa (ör. dotfiles) gerçek dosyanın yolunu döner;
// yazma bağı değil hedefi güncellemelidir.
func resolveTarget(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return path
}

func readSettings(path string) (raw []byte, exists bool, err error) {
	raw, err = os.ReadFile(resolveTarget(path))
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	return raw, err == nil, err
}

// writeFile içeriği aynı dizindeki geçici bir dosyaya yazıp yerine taşır; yarım dosya bırakmaz.
func writeFile(path string, data []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".agentshell-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err = tmp.Write(data); err == nil {
		err = tmp.Chmod(perm)
	}
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(name, path)
}
