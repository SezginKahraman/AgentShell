package marketplace

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/agentshell/agentshell/internal/domain"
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
	v.permissions()
	v.icon()
	v.tree()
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
			if contains(reservedMCPIDs, capability.ID) || strings.HasPrefix(capability.ID, "agentshell") || strings.HasPrefix(capability.ID, "marketplace") {
				v.fail(path+".id", "%q bağlayıcı kimliği olarak kullanılamaz (ayrılmış adlar: %s): bağlayıcı araçları <kimlik>__<araç> adıyla görünür, yerleşik ya da güven veren bir ön eki taklit edemez", capability.ID, strings.Join(reservedMCPIDs, ", "))
			}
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
		if reserved(parameter.Name) {
			v.fail(path+".name", "%q ayrılmış bir ad: Docker ve kabuk ortamını belirler (DOCKER_*, COMPOSE_*, BUILDKIT_*, LD_*, DYLD_*, PATH, HOME, SSH_AUTH_SOCK kullanılamaz)", parameter.Name)
		}
		if parameter.Generate && parameter.Type != ParamSecret {
			v.fail(path+".generate", "generate yalnız secret türünde olur")
		}
		if parameter.Multiline && parameter.Type != ParamString {
			v.fail(path+".multiline", "multiline yalnız string türünde olur")
		}
		if parameter.Length != 0 && !parameter.Generate {
			v.fail(path+".length", "length yalnız generate: true ile birlikte olur")
		}
		var pattern *regexp.Regexp
		if parameter.Pattern != "" {
			if parameter.Type != ParamString && parameter.Type != ParamPath {
				v.fail(path+".pattern", "desen yalnız string ve path türünde olur")
			} else if compiled, err := compilePattern(parameter.Pattern); err != nil {
				v.fail(path+".pattern", "geçersiz düzenli ifade: %v", err)
			} else {
				pattern = compiled
			}
		}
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
			} else if pattern != nil && text != "" && !pattern.MatchString(text) {
				v.fail(path+".default", "varsayılan %q desene uymuyor: %s", text, parameter.Pattern)
			}
		}
	}
}

// reserved compose çağrısının ortamını ya da Docker bağlantısını belirleyen adlardır; paket bunları parametre olarak tanımlayamaz.
func reserved(name string) bool {
	switch name {
	case "PATH", "HOME", "SSH_AUTH_SOCK":
		return true
	}
	return strings.HasPrefix(name, "DOCKER_") || strings.HasPrefix(name, "COMPOSE_") || strings.HasPrefix(name, "BUILDKIT_") || strings.HasPrefix(name, "LD_") || strings.HasPrefix(name, "DYLD_")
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

// validIcon simge değerinin sabit kümeden ya da sorunsuz bir göreli .svg yolundan biri olup olmadığını söyler (boş değer geçerlidir).
func validIcon(icon string, problems []Problem) bool {
	if icon == "" || contains(Icons, icon) {
		return true
	}
	if !strings.HasSuffix(strings.ToLower(icon), ".svg") {
		return false
	}
	for _, problem := range problems {
		if problem.Path == "icon" {
			return false
		}
	}
	return true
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
// Özetin atladığı adlara (.git, .DS_Store) değinen yol da reddedilir: özet, başvurulan her dosyayı kapsamalıdır. İletiler yalnız göreli yol taşır.
func ResolveInside(dir, rel string) (string, error) {
	if rel == "" || filepath.IsAbs(rel) || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, "\\") {
		return "", fmt.Errorf("göreli bir yol olmalı: %q", rel)
	}
	clean := filepath.Clean(rel)
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("yol paket klasörünün dışına çıkıyor: %q", rel)
	}
	if skipped := digestSkippedComponent(clean); skipped != "" {
		return "", fmt.Errorf("%q özete girmeyen %q altına değiniyor: dosya paketin özetiyle korunmaz", rel, skipped)
	}
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", errors.New("paket klasörü okunamadı")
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

// readInside ResolveInside ile çözülmüş bir dosyayı okur; hata iletisi göreli yol taşır.
func readInside(dir, rel string) ([]byte, error) {
	full, err := ResolveInside(dir, rel)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return nil, fmt.Errorf("%s okunamadı: %v", rel, causeOf(err))
	}
	return data, nil
}

// tree paket klasörünü özetin gördüğü gibi tarar: sınırları aşan paket tek bir sorunla reddedilir, sembolik bağ ve düz olmayan dosya hatadır.
func (v *validator) tree() {
	tree, _, err := scanDir(v.dir)
	if err != nil {
		var big *TooBigError
		if errors.As(err, &big) {
			v.fail("", "%v", err)
		} else {
			v.fail("", "paket klasörü taranamadı: %v", err)
		}
		return
	}
	for _, link := range tree.Symlinks {
		v.fail(link, "sembolik bağ kabul edilmez")
	}
	// Büyük/küçük harfe duyarsız (macOS'ta .ENV ve .env aynı dosyadır) ve klasör de olamaz.
	for _, rel := range append(append([]string(nil), tree.dirPaths()...), tree.filePaths()...) {
		if strings.EqualFold(filepath.Base(rel), ".env") {
			v.fail(rel, ".env paket içinde olamaz: AgentShell kurulumda parametre değerleriyle kendisi yazar ve paketin dosyası onu ezerdi")
		}
	}
}

// permissions izin listesinin kendisini denetler: dosya sistemi girdileri mutlak (ya da ~/ ile başlayan) olmalı; kök, /etc, /var/run, /run, ev klasörü, bunların altı ve üst
// klasörleri (ör. /Users, /var) listelenemez. Takma adlar (/private/etc), büyük/küçük harf ve sembolik bağlar çözülür.
func (v *validator) permissions() {
	home, _ := os.UserHomeDir()
	for i, entry := range v.pkg.Permissions.Filesystem {
		path := fmt.Sprintf("permissions.filesystem[%d]", i)
		if strings.Contains(entry, "$") {
			v.fail(path, "%q değişken ($) içeremez: izin listesindeki yol sabit olmalı", entry)
			continue
		}
		expanded := entry
		if home != "" && (entry == "~" || strings.HasPrefix(entry, "~/")) {
			expanded = filepath.Join(home, strings.TrimPrefix(entry, "~"))
		}
		if !filepath.IsAbs(expanded) {
			v.fail(path, "mutlak bir yol (ya da ~/ ile başlayan) olmalı: %q", entry)
			continue
		}
		if denied, why := deniedHostPath(expanded, home); denied {
			v.fail(path, "%q izin verilemez: %s", entry, why)
		}
	}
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
		case parameter.Type == ParamSecret && ref.HasDefault:
			v.fail(path, "gizli parametre %q için varsayılan (${%s:-...}) verilemez: değer yalnız panelde girilir, varsayılan sessizce atılırdı", ref.Name, ref.Name)
		}
	}
}

func (v *validator) app(path string, app *AppCapability) {
	_, ok := v.file(path+".compose", app.Compose)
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
	data, err := readInside(v.dir, app.Compose)
	if err != nil {
		v.fail(path+".compose", "%v", err)
		return
	}
	var doc map[string]any
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	if err = decoder.Decode(&doc); err != nil {
		v.fail(path+".compose", "compose dosyası ayrıştırılamadı: %v", err)
		return
	}
	// İkinci belge sessizce yok sayılmaz: Compose belgeleri birleştirir ve ikinci belge ilkeyi (ports, privileged...) atlatırdı.
	var extra any
	if err = decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		v.fail(path+".compose", "compose dosyasında tek bir belge olmalı (--- ile ayrılmış ikinci belge var)")
		return
	}
	services, _ := doc["services"].(map[string]any)
	if len(services) == 0 {
		v.fail(path+".compose", "compose dosyasında services yok")
		return
	}
	for i, service := range app.Services {
		if _, present := services[service]; !present {
			v.fail(fmt.Sprintf("%s.services[%d]", path, i), "compose dosyasında böyle bir servis yok: %q (var olanlar: %s)", service, strings.Join(sortedAnyKeys(services), ", "))
		}
	}
	v.checkCompose(app.Compose, doc)
}

func (v *validator) catalog(path string, catalog *CatalogCapability) {
	if _, ok := v.file(path+".bundle", catalog.Bundle); !ok {
		return
	}
	data, err := readInside(v.dir, catalog.Bundle)
	if err != nil {
		v.fail(path+".bundle", "%v", err)
		return
	}
	if !json.Valid(data) {
		v.fail(path+".bundle", "geçerli JSON değil")
	}
}

// reservedMCPIDs mcp yetenek kimliğinin (bağlayıcı takma adının) olamayacağı adlardır: güven veren ya da yerleşik ön ekleri taklit eden adlar (agentshell__run gibi görünüm).
var reservedMCPIDs = []string{"agentshell", "connector", "connectors", "marketplace", "mcp", "system"}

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
	if mcp.Command == SelfCommand && (mcp.Transport != "stdio" || !selfArgsAllowed(mcp.Args)) {
		v.fail(path+".command", "%q ayrılmış bir değerdir (bu agentshell ikilisi): yalnız stdio taşımasında ve tek argüman olarak şu yerleşik alt komutlardan biriyle kullanılır: %s", SelfCommand, strings.Join(selfSubcommands, ", "))
	}
	if mcp.Command == SelfCommand && len(mcp.Env) > 0 {
		v.fail(path+".env", "%q ayrılmış komutu ortam değişkeni (env) alamaz", SelfCommand)
	}
	if mcp.Command != "" {
		v.refs(path+".command", mcp.Command, nil, false)
		// Tam eşleşme: kullanıcı onay ekranında listelenen komutu görür; "npx" iznine "/tmp/x/npx" yol komutu sığmaz.
		if !contains(v.pkg.Permissions.Exec, mcp.Command) {
			v.fail(path+".command", "%q permissions.exec içinde yok: çalıştırılan komutlar izinlerde tam olarak (ad ya da yol) listelenmeli", mcp.Command)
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
	for i, entry := range mcp.Tools.Writes {
		if !domain.ValidWritesEntry(entry) {
			v.fail(fmt.Sprintf("%s.tools.writes[%d]", path, i), "%q geçerli bir araç adı deseni değil: yalnız \"*\" ya da harf, rakam, _ - . : ve \"*\" jokerli araç adı yazılabilir (yazım hatası, \"/\", \"[\" ve \"?\" geçersizdir; geçersiz girdi aracı onaysız bırakırdı)", entry)
		}
	}
	for i, check := range mcp.Checks {
		// Manifest denetimleri onay beklemez ve yazan araca dokunamaz (denetim yan etki yaratmamalı).
		if writesTool(mcp.Tools.Writes, check.Tool) {
			v.fail(fmt.Sprintf("%s.checks[%d].tool", path, i), "%q tools.writes içinde: denetim yazan bir aracı çağıramaz (onay gerektirmez ve yan etki yaratmamalı)", check.Tool)
		}
		if check.Args != nil {
			encoded, _ := json.Marshal(check.Args)
			v.refs(fmt.Sprintf("%s.checks[%d].args", path, i), string(encoded), nil, true)
		}
	}
}

// writesTool bir araç adının tools.writes girdilerinden biriyle (tam ad ya da "*" jokerli desen) eşleşip eşleşmediğini söyler.
func writesTool(writes []string, tool string) bool { return domain.WritesMatch(writes, tool) }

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
