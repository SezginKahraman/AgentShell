package marketplace

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// Compose ilkesi: bir app paketinin compose dosyası kullanıcının makinesinde Docker ile çalışır; bu yüzden yalnız zararsız bir alt küme kabul edilir. Her ihlal
// "compose.yaml: services.db.ports[0]: ..." biçiminde yollu bir sorundur. Çalıştırılan şey kullanıcının onayından geçse de onay ekranı bunu satır satır
// gösteremez; kural doğrulayıcıdadır.

// composeCheck tek bir compose dosyasının denetimidir.
type composeCheck struct {
	v    *validator
	file string // compose dosyasının pakete göre göreli yolu (hata yollarında ve göreli çözümlemede)
	home string // kullanıcının ev klasörü ("~" için; bilinmiyorsa boş)
}

func (c *composeCheck) fail(yamlPath, format string, args ...any) {
	c.v.fail(c.file+": "+yamlPath, format, args...)
}

// İzin listesi (allow-list): listede olmayan her anahtar, adı ve yamlıyla bildirilerek reddedilir. Tehlikeli anahtarları tek tek saymak (deny-list) her yeni compose
// özelliğinde delinirdi (provider:, build.ssh, macvlan ağ...).
var (
	// version: eski Compose sürüm satırıdır; zararsızdır, kabul edilir ve yok sayılır.
	allowedTopLevel = map[string]bool{"services": true, "volumes": true, "networks": true, "version": true}
	allowedService  = setOf("image", "command", "entrypoint", "environment", "env_file", "ports", "expose", "volumes", "tmpfs", "healthcheck", "depends_on", "working_dir", "user",
		"restart", "labels", "stop_signal", "stop_grace_period", "init", "read_only", "shm_size", "hostname", "networks", "build", "deploy")
	allowedBuild    = setOf("context", "dockerfile", "args", "target")
	allowedResource = setOf("limits", "reservations")
	allowedLimits   = setOf("cpus", "memory", "pids")
	allowedReserve  = setOf("cpus", "memory")
	allowedNetwork  = setOf("driver", "internal", "labels", "attachable")
	allowedVolume   = setOf("driver", "labels")
)

func setOf(keys ...string) map[string]bool {
	out := make(map[string]bool, len(keys))
	for _, key := range keys {
		out[key] = true
	}
	return out
}

// keyHints bazı bilinen anahtarlar için "neden olmaz"ı söyler.
var keyHints = map[string]string{
	"container_name": "sabit ad verir: aynı paketin iki kurulumu çakışır; adı Compose'a bırak",
	"privileged":     "konteynere ana makinenin tam yetkisini verir",
	"extends":        "dosyanın tamamı pakette ve denetlenebilir olmalı",
	"include":        "dosyanın tamamı pakette ve denetlenebilir olmalı",
	"provider":       "ana makinede bir ikili çalıştırır",
	"secrets":        "bu sürümde desteklenmez; gizli değer environment ile verilir",
	"configs":        "bu sürümde desteklenmez",
	"name":           "proje adını AgentShell verir (as-<kısa kimlik>); sabit ad iki kurulumu çakıştırır",
	"volumes_from":   "kullanıcının başka konteynerlerine erişim açar",
	"external_links": "kullanıcının başka konteynerlerine erişim açar",
	"cap_add":        "konteynerin yetkisini genişletir",
	"devices":        "ana makine aygıtlarını açar",
	"security_opt":   "güvenlik profilini gevşetir",
	"network_mode":   "ana makine ya da başka konteyner ağını paylaşır",
	"pid":            "ana makine ya da başka konteyner süreç alanını paylaşır",
	"ipc":            "ana makine ya da başka konteyner IPC alanını paylaşır",
	"userns_mode":    "kullanıcı ad alanını gevşetir",
}

func (c *composeCheck) rejectKey(yamlPath, key string, allowed map[string]bool) {
	hint := keyHints[key]
	if hint != "" {
		hint = ": " + hint
	}
	c.fail(yamlPath, "%q anahtarı desteklenmez%s (izinli anahtarlar: %s)", key, hint, strings.Join(sortedBoolKeys(allowed), ", "))
}

func sortedBoolKeys(m map[string]bool) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// checkCompose ayrıştırılmış compose belgesini ilkeye göre denetler.
func (v *validator) checkCompose(file string, doc map[string]any) {
	home, _ := os.UserHomeDir()
	c := &composeCheck{v: v, file: file, home: home}
	c.interpolation(doc)
	for _, key := range sortedAnyKeys(doc) {
		if !allowedTopLevel[key] && !strings.HasPrefix(key, "x-") {
			c.rejectKey(key, key, allowedTopLevel)
		}
	}
	services, _ := doc["services"].(map[string]any)
	for _, name := range sortedAnyKeys(services) {
		if service, ok := services[name].(map[string]any); ok {
			c.service("services."+name, service)
		} else {
			c.fail("services."+name, "servis bir harita olmalı")
		}
	}
	c.volumeEntries(doc["volumes"])
	c.networkEntries(doc["networks"])
}

// ----- ${...} başvuruları ve gizli parametrenin yeri -----

// interpolation belgedeki her metin değerinde (ve anahtarında) $ kullanımını denetler: yalnız ${AD}, ${AD:-varsayılan} ve $$ vardır; her AD tanımlı bir parametre olmalıdır;
// gizli parametre yalnız services.<servis>.environment değerlerinde geçebilir. Başka her yer (command, entrypoint, healthcheck, labels, image...) gizli değeri süreç
// listesine ya da `docker inspect` çıktısına taşır.
func (c *composeCheck) interpolation(doc map[string]any) {
	c.walk("", doc, 0, false)
}

// Düzey: 0 belge kökü, 1 services altı (servis adları), 2 bir servisin gövdesi, -1 diğer. inEnv environment altındadır.
func (c *composeCheck) walk(yamlPath string, node any, level int, inEnv bool) {
	switch value := node.(type) {
	case map[string]any:
		for _, key := range sortedAnyKeys(value) {
			child := joinYAML(yamlPath, key)
			c.text(child+" (anahtar)", key, false)
			next, env := -1, inEnv
			switch {
			case level == 0 && key == "services":
				next = 1
			case level == 1:
				next = 2
			case level == 2 && key == "environment":
				env = true
			}
			c.walk(child, value[key], next, env)
		}
	case map[any]any:
		// Anahtarı metin olmayan harita Compose'un kendisince de reddedilir; denetim ona güvenmez ve bu bloğu taramadan geçirmez.
		c.fail(yamlPath, "haritanın anahtarları metin olmalı (metin olmayan anahtar var)")
	case []any:
		for i, item := range value {
			child := fmt.Sprintf("%s[%d]", yamlPath, i)
			if text, isText := item.(string); isText && inEnv {
				// Liste biçimi "ANAHTAR=değer": gizli parametre yalnız değer kısmında olabilir.
				if key, val, found := strings.Cut(text, "="); found {
					c.text(child+" (anahtar)", key, false)
					c.text(child, val, true)
				} else {
					c.text(child, text, false)
				}
				continue
			}
			c.walk(child, item, -1, inEnv)
		}
	case string:
		c.text(yamlPath, value, inEnv)
	}
}

func joinYAML(base, key string) string {
	if base == "" {
		return key
	}
	return base + "." + key
}

func (c *composeCheck) text(yamlPath, text string, secretOK bool) {
	if strings.Contains(strings.ToLower(text), "docker.sock") {
		c.fail(yamlPath, "docker.sock hiçbir yerde kullanılamaz: konteynere Docker'ın tam yetkisini verir")
	}
	for i := 0; i < len(text); i++ {
		if text[i] != '$' {
			continue
		}
		if i+1 >= len(text) {
			c.fail(yamlPath, "geçersiz '$' kullanımı: '$' işaretini kendisi olarak yazmak için '$$' yaz")
			return
		}
		switch next := text[i+1]; {
		case next == '$':
			i++
		case next == '{':
			end := strings.IndexByte(text[i:], '}')
			if end < 0 {
				c.fail(yamlPath, "kapanmayan ${ başvurusu")
				return
			}
			inner := text[i+2 : i+end]
			if strings.ContainsAny(inner, "${") {
				c.fail(yamlPath, "iç içe başvuru ya da varsayılan desteklenmez: ${%s}", inner)
			} else {
				c.reference(yamlPath, inner, secretOK)
			}
			i += end
		case next == '_' || (next >= 'A' && next <= 'Z') || (next >= 'a' && next <= 'z'):
			end := i + 1
			for end < len(text) && (text[end] == '_' || (text[end] >= '0' && text[end] <= '9') || (text[end] >= 'A' && text[end] <= 'Z') || (text[end] >= 'a' && text[end] <= 'z')) {
				end++
			}
			name := text[i+1 : end]
			c.fail(yamlPath, "süslü parantezsiz başvuru kabul edilmez: $%s yerine ${%s} yaz (kabuk değişkeni için $$%s)", name, name, name)
			i = end - 1
		default:
			c.fail(yamlPath, "geçersiz '$' kullanımı: '$' işaretini kendisi olarak yazmak için '$$' yaz")
		}
	}
}

func (c *composeCheck) reference(yamlPath, inner string, secretOK bool) {
	ref, err := ParseRef(inner)
	if err != nil {
		c.fail(yamlPath, "%v", err)
		return
	}
	if ref.Port {
		c.fail(yamlPath, "%s burada kullanılamaz: yayınlanan port compose'ta değil, connection çıktılarında kullanılır", ref.Raw)
		return
	}
	parameter, known := c.v.params[ref.Name]
	switch {
	case !known:
		c.fail(yamlPath, "%s bir parametreye çözülmüyor: %q tanımlı değil (parameters içinde olmalı)", ref.Raw, ref.Name)
	case parameter.Type == ParamSecret && !secretOK:
		c.fail(yamlPath, "gizli parametre %q yalnız services.<servis>.environment değerlerinde kullanılabilir; command, entrypoint, healthcheck, labels ya da image süreç listesine ve `docker inspect` çıktısına sızar", ref.Name)
	}
}

// ----- servis kuralları -----

func (c *composeCheck) service(base string, service map[string]any) {
	for _, key := range sortedAnyKeys(service) {
		if !allowedService[key] {
			c.rejectKey(base+"."+key, key, allowedService)
		}
	}
	c.ports(base, service["ports"])
	c.volumes(base, service["volumes"])
	c.build(base, service["build"])
	c.envFiles(base, service["env_file"])
	c.deploy(base, service["deploy"])
	c.serviceNetworks(base, service["networks"])
}

// deploy yalnız resources taşıyabilir; resources de yalnız limits/reservations (cpus, memory, pids). reservations.devices (GPU) yoktur.
func (c *composeCheck) deploy(base string, node any) {
	deploy, ok := node.(map[string]any)
	if !ok {
		return
	}
	for _, key := range sortedAnyKeys(deploy) {
		if key != "resources" {
			c.fail(base+".deploy."+key, "%q anahtarı desteklenmez (deploy altında yalnız resources izinli)", key)
		}
	}
	resources, _ := deploy["resources"].(map[string]any)
	for _, key := range sortedAnyKeys(resources) {
		if !allowedResource[key] {
			c.rejectKey(base+".deploy.resources."+key, key, allowedResource)
			continue
		}
		allowed := allowedLimits
		if key == "reservations" {
			allowed = allowedReserve
		}
		inner, _ := resources[key].(map[string]any)
		for _, name := range sortedAnyKeys(inner) {
			if !allowed[name] {
				c.rejectKey(base+".deploy.resources."+key+"."+name, name, allowed)
			}
		}
	}
}

// serviceNetworks servis düzeyinde yalnız ağ adları ve aliases kabul edilir (sabit IP, mac adresi vb. yok).
func (c *composeCheck) serviceNetworks(base string, node any) {
	networks, ok := node.(map[string]any)
	if !ok {
		return
	}
	for _, name := range sortedAnyKeys(networks) {
		entry, _ := networks[name].(map[string]any)
		for _, key := range sortedAnyKeys(entry) {
			if key != "aliases" {
				c.fail(base+".networks."+name+"."+key, "%q anahtarı desteklenmez (servis ağında yalnız aliases izinli)", key)
			}
		}
	}
}

const loopback = "127.0.0.1"

func (c *composeCheck) ports(base string, node any) {
	list, _ := node.([]any)
	for i, item := range list {
		path := fmt.Sprintf("%s.ports[%d]", base, i)
		switch value := item.(type) {
		case string:
			if !strings.HasPrefix(value, loopback+":") || len(value) == len(loopback)+1 {
				c.fail(path, `port yalnız 127.0.0.1 üzerinden yayınlanabilir: "127.0.0.1::<konteyner portu>" ya da "127.0.0.1:<ana makine portu>:<konteyner portu>" yaz (şu an: %q)`, value)
			}
		case map[string]any:
			if hostIP, _ := value["host_ip"].(string); hostIP != loopback {
				c.fail(path+".host_ip", `host_ip "127.0.0.1" olmalı: yayınlanan port yerel ağa açılamaz`)
			}
		default:
			c.fail(path, `port yalnız 127.0.0.1 üzerinden yayınlanabilir: "127.0.0.1::<konteyner portu>" biçiminde yaz (yalnız konteyner portu yazmak tüm arayüzlerde yayınlar)`)
		}
	}
}

func (c *composeCheck) volumes(base string, node any) {
	list, _ := node.([]any)
	for i, item := range list {
		path := fmt.Sprintf("%s.volumes[%d]", base, i)
		switch value := item.(type) {
		case string:
			parts := strings.Split(value, ":")
			if len(parts) < 2 {
				continue // adsız birim ("/data")
			}
			source := parts[0]
			if strings.Contains(source, "$") {
				c.fail(path, "bağlama kaynağı değişken ($) içeremez (ana makine yolu belirsiz): kaynağı sabit yaz ve gerekirse permissions.filesystem'a ekle")
			} else if strings.HasPrefix(source, "/") || strings.HasPrefix(source, ".") || strings.HasPrefix(source, "~") {
				c.bindSource(path, source)
			}
		case map[string]any:
			kind, _ := value["type"].(string)
			source, _ := value["source"].(string)
			switch kind {
			case "bind":
				c.bindSource(path+".source", source)
			case "volume", "tmpfs":
			default:
				c.fail(path+".type", "type yalnız bind, volume ya da tmpfs olabilir (şu an: %v); image, npipe ve cluster desteklenmez", value["type"])
			}
		}
	}
}

// bindSource bir ana makine yolunu denetler: paket klasörü içinde ya da permissions.filesystem altında olmalı; yasak yollar (kök, /etc, /var/run, /run, ev klasörü, bunların
// altı ve üst klasörleri; takma ad, büyük/küçük harf ve sembolik bağ çözülür) hiçbir izinle bağlanamaz.
func (c *composeCheck) bindSource(path, source string) {
	if source == "" {
		c.fail(path, "bağlama kaynağı boş")
		return
	}
	if strings.Contains(source, "$") {
		c.fail(path, "bağlama kaynağı değişken ($) içeremez (ana makine yolu belirsiz): kaynağı sabit yaz ve gerekirse permissions.filesystem'a ekle")
		return
	}
	expanded := c.expandHome(source)
	if filepath.IsAbs(expanded) {
		if denied, why := deniedHostPath(expanded, c.home); denied {
			c.fail(path, "%q hiçbir izinle bağlanamaz: %s", source, why)
			return
		}
		canonical := canonicalHostPath(expanded, c.home)
		for _, allowed := range c.v.pkg.Permissions.Filesystem {
			if hostUnder(canonical, canonicalHostPath(allowed, c.home)) {
				return
			}
		}
		c.fail(path, "%q paket klasörünün dışında: permissions.filesystem içinde listelenmeli (kullanıcı kurulumdan önce görür)", source)
		return
	}
	// Göreli yol compose dosyasının klasörüne göredir; paket klasöründen çıkamaz.
	c.insidePackage(path, source)
}

func (c *composeCheck) expandHome(p string) string {
	if c.home != "" && (p == "~" || strings.HasPrefix(p, "~/")) {
		return filepath.Join(c.home, strings.TrimPrefix(p, "~"))
	}
	return p
}

// insidePackage compose dosyasının klasörüne göre göreli bir yolun paket içinde kaldığını ve özetin atladığı bir ada (.git, .DS_Store) değinmediğini denetler.
func (c *composeCheck) insidePackage(yamlPath, rel string) bool {
	if strings.Contains(rel, "://") || strings.HasPrefix(rel, "git@") {
		c.fail(yamlPath, "uzak adres desteklenmez: dosyalar pakette olmalı (%q)", rel)
		return false
	}
	if strings.Contains(rel, "$") {
		c.fail(yamlPath, "yol parametreden gelemez: dosyalar pakette ve denetlenebilir olmalı (%q)", rel)
		return false
	}
	if filepath.IsAbs(rel) || strings.HasPrefix(rel, "~") {
		c.fail(yamlPath, "mutlak yol paket klasörünün dışına çıkar: dosyalar pakette ve göreli olmalı (%q)", rel)
		return false
	}
	joined := path.Clean(path.Join(path.Dir(filepath.ToSlash(c.file)), filepath.ToSlash(rel)))
	if joined == ".." || strings.HasPrefix(joined, "../") {
		c.fail(yamlPath, "yol paket klasörünün dışına çıkıyor: %q", rel)
		return false
	}
	if skipped := digestSkippedComponent(joined); skipped != "" {
		c.fail(yamlPath, "%q özete girmeyen %q altına değiniyor: dosya paketin özetiyle korunmaz", rel, skipped)
		return false
	}
	return true
}

// digestSkippedComponent yolda özetin atladığı bir ad varsa onu döner.
func digestSkippedComponent(rel string) string {
	for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
		if digestSkip[part] {
			return part
		}
	}
	return ""
}

func (c *composeCheck) build(base string, node any) {
	switch value := node.(type) {
	case string:
		c.insidePackage(base+".build", value)
	case map[string]any:
		for _, key := range sortedAnyKeys(value) {
			if !allowedBuild[key] {
				c.rejectKey(base+".build."+key, key, allowedBuild)
			}
		}
		context := "."
		if text, ok := value["context"].(string); ok {
			context = text
		}
		if c.insidePackage(base+".build.context", context) {
			if dockerfile, ok := value["dockerfile"].(string); ok {
				c.insidePackage(base+".build.dockerfile", path.Join(context, dockerfile))
			}
		}
	}
}

func (c *composeCheck) envFiles(base string, node any) {
	var entries []any
	switch value := node.(type) {
	case string:
		entries = []any{value}
	case []any:
		entries = value
	default:
		return
	}
	for i, entry := range entries {
		yamlPath := fmt.Sprintf("%s.env_file[%d]", base, i)
		required := true
		var rel string
		switch value := entry.(type) {
		case string:
			rel = value
		case map[string]any:
			rel, _ = value["path"].(string)
			if flag, ok := value["required"].(bool); ok {
				required = flag
			}
			yamlPath += ".path"
		}
		if rel == "" || !c.insidePackage(yamlPath, rel) {
			continue
		}
		joined := path.Clean(path.Join(path.Dir(filepath.ToSlash(c.file)), rel))
		if _, err := ResolveInside(c.v.dir, joined); err != nil && required {
			c.fail(yamlPath, "%v", err)
		}
	}
}

// ----- üst düzey bölümler -----

// volumeEntries üst düzey birimler: yalnız driver (yok ya da local) ve labels. name, external, driver_opts yoktur (var olan bir birime bağlanmak ve iki kurulumu
// aynı birimde buluşturmak mümkün olmasın).
func (c *composeCheck) volumeEntries(node any) {
	entries, _ := node.(map[string]any)
	for _, name := range sortedAnyKeys(entries) {
		entry, _ := entries[name].(map[string]any)
		base := "volumes." + name
		for _, key := range sortedAnyKeys(entry) {
			if !allowedVolume[key] {
				c.rejectKey(base+"."+key, key, allowedVolume)
			}
		}
		if driver, present := entry["driver"]; present && driver != "local" {
			c.fail(base+".driver", "driver yalnız local olabilir (şu an: %v)", driver)
		}
	}
}

// networkEntries üst düzey ağlar: yalnız driver (yok ya da bridge), internal, labels, attachable. driver_opts, ipam, name, external yoktur.
func (c *composeCheck) networkEntries(node any) {
	entries, _ := node.(map[string]any)
	for _, name := range sortedAnyKeys(entries) {
		entry, _ := entries[name].(map[string]any)
		base := "networks." + name
		for _, key := range sortedAnyKeys(entry) {
			if !allowedNetwork[key] {
				c.rejectKey(base+"."+key, key, allowedNetwork)
			}
		}
		if driver, present := entry["driver"]; present && driver != "bridge" {
			c.fail(base+".driver", "driver yalnız bridge olabilir (şu an: %v)", driver)
		}
	}
}
