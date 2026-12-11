package marketplace

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Compose ilkesi: bir app paketinin compose dosyası kullanıcının makinesinde Docker ile çalışır; bu yüzden yalnız zararsız bir alt küme kabul edilir. Her ihlal
// "compose.yaml: services.db.ports[0]: ..." biçiminde yollu bir sorundur. Çalıştırılan şey kullanıcının onayından geçse de onay ekranı bunu satır satır
// gösteremez; kural doğrulayıcıdadır.

// alwaysDeniedHostPaths hiçbir izinle bağlanamayan ana makine yollarıdır.
var alwaysDeniedHostPaths = []string{"/", "/etc", "/var/run", "/run"}

// composeCheck tek bir compose dosyasının denetimidir.
type composeCheck struct {
	v    *validator
	file string // compose dosyasının pakete göre göreli yolu (hata yollarında ve göreli çözümlemede)
	home string // kullanıcının ev klasörü ("~" için; bilinmiyorsa boş)
}

func (c *composeCheck) fail(yamlPath, format string, args ...any) {
	c.v.fail(c.file+": "+yamlPath, format, args...)
}

// checkCompose ayrıştırılmış compose belgesini ilkeye göre denetler.
func (v *validator) checkCompose(file string, doc map[string]any) {
	home, _ := os.UserHomeDir()
	c := &composeCheck{v: v, file: file, home: home}
	c.interpolation(doc)
	for _, key := range []string{"include"} {
		if _, present := doc[key]; present {
			c.fail(key, "%s bu sürümde desteklenmez: dosyanın tamamı pakette ve denetlenebilir olmalı", key)
		}
	}
	services, _ := doc["services"].(map[string]any)
	for _, name := range sortedAnyKeys(services) {
		if service, ok := services[name].(map[string]any); ok {
			c.service("services."+name, service)
		}
	}
	c.topLevel(doc)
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
	case []any:
		for i, item := range value {
			c.walk(fmt.Sprintf("%s[%d]", yamlPath, i), item, -1, inEnv)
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
	if _, present := service["extends"]; present {
		c.fail(base+".extends", "extends bu sürümde desteklenmez: dosyanın tamamı pakette ve denetlenebilir olmalı")
	}
	if _, present := service["container_name"]; present {
		c.fail(base+".container_name", "container_name sabit bir ad verir: aynı paketin iki kurulumu çakışır; adı Compose'a bırak")
	}
	for _, key := range []string{"volumes_from", "external_links"} {
		if _, present := service[key]; present {
			c.fail(base+"."+key, "%s kullanıcının başka konteynerlerine erişim açar; desteklenmez", key)
		}
	}
	if value, present := service["privileged"]; present && !isFalse(value) {
		c.fail(base+".privileged", "privileged desteklenmez: konteynere ana makinenin tam yetkisini verir")
	}
	for _, key := range []string{"network_mode", "pid", "ipc", "uts", "cgroup", "userns_mode"} {
		if value, present := service[key]; present {
			if text, _ := value.(string); text == "host" || strings.HasPrefix(text, "container:") || !isString(value) {
				c.fail(base+"."+key, "%s: host ya da başka bir konteynerin ad alanı paylaşılamaz (şu an: %v)", key, value)
			}
		}
	}
	for _, key := range []string{"cap_add", "devices", "security_opt", "device_cgroup_rules"} {
		if value, present := service[key]; present && !isEmpty(value) {
			c.fail(base+"."+key, "%s desteklenmez: konteynerin yetkisini genişletir", key)
		}
	}
	c.ports(base, service["ports"])
	c.volumes(base, service["volumes"])
	c.build(base, service["build"])
	c.envFiles(base, service["env_file"])
}

func isString(v any) bool { _, ok := v.(string); return ok }

func isFalse(v any) bool {
	switch value := v.(type) {
	case bool:
		return !value
	case string:
		return value == "false" || value == "0" || value == "no" || value == "off"
	}
	return false
}

func isEmpty(v any) bool {
	switch value := v.(type) {
	case nil:
		return true
	case []any:
		return len(value) == 0
	case map[string]any:
		return len(value) == 0
	}
	return false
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
			if strings.HasPrefix(source, "$") {
				c.fail(path, "bağlama kaynağı parametreden gelemez (ana makine yolu belirsiz): kaynağı yaz ve gerekirse permissions.filesystem'a ekle")
			} else if strings.HasPrefix(source, "/") || strings.HasPrefix(source, ".") || strings.HasPrefix(source, "~") {
				c.bindSource(path, source)
			}
		case map[string]any:
			kind, _ := value["type"].(string)
			source, _ := value["source"].(string)
			switch kind {
			case "bind":
				c.bindSource(path+".source", source)
			case "npipe":
				c.fail(path+".type", "npipe desteklenmez")
			}
		}
	}
}

// bindSource bir ana makine yolunu denetler: paket klasörü içinde ya da permissions.filesystem altında olmalı; kök, /etc, /var/run ve ev klasörünün kendisi hiçbir izinle bağlanamaz.
func (c *composeCheck) bindSource(path, source string) {
	if source == "" {
		c.fail(path, "bağlama kaynağı boş")
		return
	}
	if strings.HasPrefix(source, "$") {
		c.fail(path, "bağlama kaynağı parametreden gelemez (ana makine yolu belirsiz): kaynağı yaz ve gerekirse permissions.filesystem'a ekle")
		return
	}
	expanded := c.expandHome(source)
	if filepath.IsAbs(expanded) {
		clean := filepath.Clean(expanded)
		if c.isDeniedHostPath(clean) {
			c.fail(path, "%q hiçbir izinle bağlanamaz (kök, /etc, /var/run ve ev klasörünün kendisi yasak)", source)
			return
		}
		for _, allowed := range c.v.pkg.Permissions.Filesystem {
			if within(clean, filepath.Clean(c.expandHome(allowed))) {
				return
			}
		}
		c.fail(path, "%q paket klasörünün dışında: permissions.filesystem içinde listelenmeli (kullanıcı kurulumdan önce görür)", source)
		return
	}
	// Göreli yol compose dosyasının klasörüne göredir; paket klasöründen çıkamaz.
	if !c.insidePackage(path, source) {
		return
	}
}

func (c *composeCheck) expandHome(p string) string {
	if c.home != "" && (p == "~" || strings.HasPrefix(p, "~/")) {
		return filepath.Join(c.home, strings.TrimPrefix(p, "~"))
	}
	return p
}

func (c *composeCheck) isDeniedHostPath(clean string) bool {
	for _, denied := range alwaysDeniedHostPaths {
		if clean == denied {
			return true
		}
	}
	if within(clean, "/var/run") || within(clean, "/run") {
		return true
	}
	return c.home != "" && clean == filepath.Clean(c.home)
}

// within p yolunun root'un kendisi ya da altında olup olmadığını söyler.
func within(p, root string) bool {
	if root == "/" {
		return true
	}
	return p == root || strings.HasPrefix(p, root+string(filepath.Separator))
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
		c.buildContext(base+".build", value)
	case map[string]any:
		context := "."
		if text, ok := value["context"].(string); ok {
			context = text
		}
		if c.buildContext(base+".build.context", context) {
			if dockerfile, ok := value["dockerfile"].(string); ok {
				c.insidePackage(base+".build.dockerfile", path.Join(context, dockerfile))
			}
		}
		if extra, present := value["additional_contexts"]; present {
			switch contexts := extra.(type) {
			case map[string]any:
				for _, name := range sortedAnyKeys(contexts) {
					if text, ok := contexts[name].(string); ok {
						c.buildContext(base+".build.additional_contexts."+name, text)
					}
				}
			case []any:
				for i, item := range contexts {
					if text, ok := item.(string); ok {
						if eq := strings.Index(text, "="); eq >= 0 {
							text = text[eq+1:]
						}
						c.buildContext(fmt.Sprintf("%s.build.additional_contexts[%d]", base, i), text)
					}
				}
			}
		}
	}
}

func (c *composeCheck) buildContext(yamlPath, context string) bool {
	return c.insidePackage(yamlPath, context)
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

func (c *composeCheck) topLevel(doc map[string]any) {
	for _, section := range []string{"volumes", "networks", "secrets", "configs"} {
		entries, _ := doc[section].(map[string]any)
		for _, name := range sortedAnyKeys(entries) {
			entry, _ := entries[name].(map[string]any)
			base := section + "." + name
			if external, present := entry["external"]; present && !isFalse(external) {
				c.fail(base+".external", "external desteklenmez: kullanıcının var olan %s kaynağına bağlanır", strings.TrimSuffix(section, "s"))
			}
			switch section {
			case "secrets", "configs":
				if file, ok := entry["file"].(string); ok {
					c.insidePackage(base+".file", file)
				}
				if _, present := entry["environment"]; present {
					c.fail(base+".environment", "environment ana makinenin ortam değişkenini okur; desteklenmez")
				}
			case "volumes":
				if opts, ok := entry["driver_opts"].(map[string]any); ok {
					if device, ok := opts["device"].(string); ok {
						c.bindSource(base+".driver_opts.device", device)
					}
				}
			}
		}
	}
}
