package marketplace

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Icons sabit simge kümesidir; icon bunlardan biri ya da pakete göre göreli bir .svg yolu olmalıdır.
var Icons = []string{"app", "cache", "chart", "chat", "cloud", "database", "git", "issues", "mail", "package", "search", "server", "terminal"}

// Validate bir paket klasörünü bütünüyle denetler: bildirim şemaya uyar (alan yollu), sürüm ve ad biçimleri, referans verilen dosyalar paket içinde ve var (".." ve
// dışarı işaret eden bağ yok), ${...} başvuruları parametrelere ya da bilinen işlevlere (port:<servis>:<port>) çözülür, permissions.exec mcp komutunu kapsar,
// app'in compose dosyası ayrışır ve listelenen servisler içinde vardır. Sorunsuzsa nil döner.
func Validate(dir string) []Problem {
	pkg, problems := LoadManifest(dir)
	if len(problems) > 0 {
		return problems
	}
	return ValidatePackage(dir, pkg)
}

type validator struct {
	dir      string
	pkg      *Package
	params   map[string]Parameter
	problems []Problem
}

func (v *validator) fail(path, format string, args ...any) {
	v.problems = append(v.problems, Problem{Path: path, Message: fmt.Sprintf(format, args...)})
}

// ValidatePackage ayrıştırılmış bir paketin dosyaya ve anlama bakan denetimlerini yapar.
func ValidatePackage(dir string, pkg *Package) []Problem {
	v := &validator{dir: dir, pkg: pkg, params: map[string]Parameter{}}
	v.parameters()
	v.requires()
	v.icon()
	v.noSymlinks()
	seen := map[string]int{}
	hasApp := false
	for i, capability := range pkg.Provides {
		path := fmt.Sprintf("provides[%d]", i)
		if first, dup := seen[capability.ID]; dup {
			v.fail(path+".id", "yinelenen yetenek kimliği %q (provides[%d] ile aynı)", capability.ID, first)
		}
		seen[capability.ID] = i
		switch capability.Type {
		case CapApp:
			hasApp = true
			v.app(path, capability.App)
		case CapCatalog:
			v.catalog(path, capability.Catalog)
		case CapMCP:
			v.mcp(path, capability.MCP)
		}
	}
	if hasApp && !pkg.Requires.Docker {
		v.fail("requires.docker", "app yeteneği Docker gerektirir: requires.docker: true olmalı")
	}
	return v.problems
}

func (v *validator) parameters() {
	for i, parameter := range v.pkg.Parameters {
		path := fmt.Sprintf("parameters[%d]", i)
		if _, dup := v.params[parameter.Name]; dup {
			v.fail(path+".name", "yinelenen parametre %q", parameter.Name)
		}
		v.params[parameter.Name] = parameter
		if parameter.Type != ParamChoice && len(parameter.Choices) > 0 {
			v.fail(path+".choices", "seçenek listesi yalnız choice türünde olur")
		}
		if parameter.Type == ParamChoice && len(parameter.Choices) == 0 {
			v.fail(path+".choices", "choice türünde seçenek listesi gerekli")
		}
		if parameter.Default == nil {
			continue
		}
		switch parameter.Type {
		case ParamSecret:
			v.fail(path+".default", "gizli parametrenin varsayılanı olamaz; değer yalnız panelde girilir")
		case ParamInt:
			if kind, name := kindOf(parameter.Default); kind != "integer" {
				v.fail(path+".default", "tam sayı olmalı (şu an: %s)", name)
			}
		case ParamBool:
			if _, ok := parameter.Default.(bool); !ok {
				_, name := kindOf(parameter.Default)
				v.fail(path+".default", "doğru/yanlış olmalı (şu an: %s)", name)
			}
		default:
			text, ok := parameter.Default.(string)
			if !ok {
				_, name := kindOf(parameter.Default)
				v.fail(path+".default", "metin olmalı (şu an: %s)", name)
			} else if parameter.Type == ParamChoice && !contains(parameter.Choices, text) {
				v.fail(path+".default", "varsayılan %q seçenekler arasında değil (%s)", text, strings.Join(parameter.Choices, ", "))
			}
		}
	}
}

func contains(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

func (v *validator) requires() {
	if text := v.pkg.Requires.AgentShell; text != "" {
		if _, err := ParseRange(text); err != nil {
			v.fail("requires.agentshell", "%v", err)
		}
	}
	for i, req := range v.pkg.Requires.Packages {
		if req.Version == "" {
			continue
		}
		if _, err := ParseRange(req.Version); err != nil {
			v.fail(fmt.Sprintf("requires.packages[%d].version", i), "%v", err)
		}
	}
}

func (v *validator) icon() {
	icon := v.pkg.Icon
	if icon == "" || contains(Icons, icon) {
		return
	}
	if !strings.HasSuffix(strings.ToLower(icon), ".svg") {
		v.fail("icon", "bilinmeyen simge %q (%s) ya da pakete göre göreli bir .svg yolu olmalı", icon, strings.Join(Icons, ", "))
		return
	}
	v.file("icon", icon)
}

// file referans verilen dosyanın paket içinde, var ve düz bir dosya olduğunu denetler; sorun varsa bildirir ve boş döner.
func (v *validator) file(path, rel string) (string, bool) {
	resolved, err := ResolveInside(v.dir, rel)
	if err != nil {
		v.fail(path, "%v", err)
		return "", false
	}
	return resolved, true
}

// ResolveInside pakete göre göreli bir yolu paket klasörünün içinde çözer: mutlak yol, ".." ve dışarı işaret eden sembolik bağ reddedilir; dosya var ve düz olmalıdır.
func ResolveInside(dir, rel string) (string, error) {
	if rel == "" || filepath.IsAbs(rel) || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, "\\") {
		return "", fmt.Errorf("göreli bir yol olmalı: %q", rel)
	}
	clean := filepath.Clean(rel)
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("yol paket klasörünün dışına çıkıyor: %q", rel)
	}
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", fmt.Errorf("paket klasörü okunamadı: %v", err)
	}
	full := filepath.Join(root, clean)
	info, err := os.Lstat(full)
	if err != nil {
		return "", fmt.Errorf("dosya bulunamadı: %s", rel)
	}
	real, err := filepath.EvalSymlinks(full)
	if err != nil {
		return "", fmt.Errorf("dosya bulunamadı: %s", rel)
	}
	if within, relErr := filepath.Rel(root, real); relErr != nil || within == ".." || strings.HasPrefix(within, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("yol paket klasörünün dışına çıkıyor: %q", rel)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("sembolik bağ kabul edilmez: %s", rel)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("düz bir dosya olmalı: %s", rel)
	}
	return full, nil
}

// noSymlinks paket klasöründe hiçbir sembolik bağa izin vermez (özet ve kurulum yalnız düz dosyaları kapsar).
func (v *validator) noSymlinks() {
	_ = filepath.WalkDir(v.dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			rel, _ := filepath.Rel(v.dir, path)
			v.fail(filepath.ToSlash(rel), "sembolik bağ kabul edilmez")
		}
		return nil
	})
}

// refs bir metindeki şablon başvurularını denetler. services boşsa ${port:...} kullanılamaz; secretOK kapalıysa gizli parametre başvurusu hatadır (argv ve URL).
func (v *validator) refs(path, text string, services []string, secretOK bool) {
	refs, errs := ExtractRefs(text)
	for _, err := range errs {
		v.fail(path, "%v", err)
	}
	for _, ref := range refs {
		if ref.Port {
			if len(services) == 0 {
				v.fail(path, "%s burada kullanılamaz: yalnız app yeteneğinin servisleri için tanımlıdır", ref.Raw)
			} else if !contains(services, ref.Service) {
				v.fail(path, "%s: %q servisi bu yeteneğin services listesinde yok", ref.Raw, ref.Service)
			}
			continue
		}
		parameter, known := v.params[ref.Name]
		switch {
		case !known:
			v.fail(path, "%s bir parametreye çözülmüyor: %q tanımlı değil (parameters içinde olmalı)", ref.Raw, ref.Name)
		case parameter.Type == ParamSecret && !secretOK:
			v.fail(path, "gizli parametre %q komut satırına ya da adrese giremez; env ya da headers kullan", ref.Name)
		}
	}
}

func (v *validator) app(path string, app *AppCapability) {
	compose, ok := v.file(path+".compose", app.Compose)
	for _, key := range sortedStringKeys(app.Connection) {
		v.refs(fmt.Sprintf("%s.connection.%s", path, key), app.Connection[key], app.Services, true)
	}
	for i, ready := range app.Ready {
		readyPath := fmt.Sprintf("%s.ready[%d]", path, i)
		if !contains(app.Services, ready.Service) {
			v.fail(readyPath+".service", "%q servisi bu yeteneğin services listesinde yok", ready.Service)
		}
		switch ready.Kind {
		case ReadyTCP, ReadyHTTP:
			if ready.Port == 0 {
				v.fail(readyPath+".port", "%s denetimi için konteyner portu zorunlu", ready.Kind)
			}
		case ReadyLog:
			if ready.Contains == "" {
				v.fail(readyPath+".contains", "log denetimi için aranan metin zorunlu")
			}
		}
		if ready.Path != "" && ready.Kind != ReadyHTTP {
			v.fail(readyPath+".path", "yol yalnız http denetiminde olur")
		}
	}
	if !ok {
		return
	}
	data, err := os.ReadFile(compose)
	if err != nil {
		v.fail(path+".compose", "okunamadı: %v", err)
		return
	}
	var doc struct {
		Services map[string]any `yaml:"services"`
	}
	if err = yaml.Unmarshal(data, &doc); err != nil {
		v.fail(path+".compose", "compose dosyası ayrıştırılamadı: %v", err)
		return
	}
	if len(doc.Services) == 0 {
		v.fail(path+".compose", "compose dosyasında services yok")
		return
	}
	for i, service := range app.Services {
		if _, present := doc.Services[service]; !present {
			v.fail(fmt.Sprintf("%s.services[%d]", path, i), "compose dosyasında böyle bir servis yok: %q (var olanlar: %s)", service, strings.Join(sortedAnyKeys(doc.Services), ", "))
		}
	}
	// Compose metnindeki başvurular parametrelere çözülmeli ("${DB_PASSWORD}"); port başvurusu compose'ta anlamsızdır.
	// "$$" compose kaçışıdır ($${VAR} konteynerin kendi kabuğuna bırakılır): şablon başvurusu sayılmaz.
	v.refs(path+".compose", strings.ReplaceAll(string(data), "$$", ""), nil, true)
}

func (v *validator) catalog(path string, catalog *CatalogCapability) {
	full, ok := v.file(path+".bundle", catalog.Bundle)
	if !ok {
		return
	}
	data, err := os.ReadFile(full)
	if err != nil {
		v.fail(path+".bundle", "okunamadı: %v", err)
		return
	}
	if !json.Valid(data) {
		v.fail(path+".bundle", "geçerli JSON değil")
	}
}

func (v *validator) mcp(path string, mcp *MCPCapability) {
	switch mcp.Transport {
	case "stdio":
		if mcp.Command == "" {
			v.fail(path+".command", "stdio taşıması için komut zorunlu")
		}
		if mcp.URL != "" {
			v.fail(path+".url", "stdio taşımasında adres olmaz")
		}
	case "http":
		if mcp.URL == "" {
			v.fail(path+".url", "http taşıması için adres zorunlu")
		}
		if mcp.Command != "" {
			v.fail(path+".command", "http taşımasında komut olmaz")
		}
	}
	if mcp.Command != "" {
		v.refs(path+".command", mcp.Command, nil, false)
		base := filepath.Base(mcp.Command)
		if !contains(v.pkg.Permissions.Exec, mcp.Command) && !contains(v.pkg.Permissions.Exec, base) {
			v.fail(path+".command", "%q permissions.exec içinde yok: çalıştırılan komutlar izinlerde listelenmeli", mcp.Command)
		}
	}
	for i, arg := range mcp.Args {
		v.refs(fmt.Sprintf("%s.args[%d]", path, i), arg, nil, false)
	}
	if mcp.URL != "" {
		v.refs(path+".url", mcp.URL, nil, false)
	}
	for _, key := range sortedStringKeys(mcp.Headers) {
		v.refs(fmt.Sprintf("%s.headers.%s", path, key), mcp.Headers[key], nil, true)
	}
	for _, key := range sortedStringKeys(mcp.Env) {
		v.refs(fmt.Sprintf("%s.env.%s", path, key), mcp.Env[key], nil, true)
	}
	for i, check := range mcp.Checks {
		if check.Args != nil {
			encoded, _ := json.Marshal(check.Args)
			v.refs(fmt.Sprintf("%s.checks[%d].args", path, i), string(encoded), nil, true)
		}
	}
}

func sortedStringKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func sortedAnyKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
