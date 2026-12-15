package marketplace

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Güncelleme farkı (M3.2): eski ve yeni paket bildirimi arasındaki YAPISAL fark. Amaç kullanıcının güncellemeyi uygulamadan önce neyin değiştiğini, özellikle YETKİ ARTIŞINI görmesidir.
// Her satır eklendi, kaldırıldı ya da değişti diye işaretlenir; artış sayılan satırlar (yeni izin, yeni yazan araç, yeni zorunlu ya da gizli parametre, yeni ya da değişen imaj, yeni komut, taşıma
// ya da adres değişikliği, yeni ortam değişkeni, yeni araç izni) Escalation true taşır. Açıklama gibi yalnız metin değişiklikleri hiçbir satır üretmez. Gizli parametre DEĞERİ hiçbir yerde yoktur
// (bildirimde değer olmaz; yalnız adı ve türü).

// Fark satırı türleri.
const (
	DiffAdded   = "added"
	DiffRemoved = "removed"
	DiffChanged = "changed"
)

// DiffChange yapısal farkın tek satırıdır.
type DiffChange struct {
	Kind  string `json:"kind"`
	Area  string `json:"area"`
	Label string `json:"label"`
	Old   string `json:"old,omitempty"`
	New   string `json:"new,omitempty"`
	// Escalation bu satırın yetki artışı olduğunu söyler; Why nedenini Türkçe yazar.
	Escalation bool   `json:"escalation"`
	Why        string `json:"why,omitempty"`
}

// PermissionDiff yapısal farktır: Escalations yetki artışı satırlarıdır (panelde en üstte, "Yetki artışı"), Changes bütün satırlardır (artışlar dahil, alana göre sıralı).
type PermissionDiff struct {
	Escalations []DiffChange `json:"escalations"`
	Changes     []DiffChange `json:"changes"`
}

type diffBuilder struct {
	changes []DiffChange
	// secrets gizli parametre adlarıdır (eski ve yeni sürümün birleşimi): bu parametrelerden gelen değerler fark metinlerinde maskelenir.
	secrets map[string]bool
}

var secretRef = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)[^}]*\}|\$([A-Za-z_][A-Za-z0-9_]*)`)

// mask metindeki gizli parametre başvurularını "<gizli: AD>" yapar (başlık, ortam ve compose değerleri gizli bir parametreden geliyorsa farkta görünmez).
func (d *diffBuilder) mask(text string) string {
	if len(d.secrets) == 0 {
		return text
	}
	return secretRef.ReplaceAllStringFunc(text, func(match string) string {
		groups := secretRef.FindStringSubmatch(match)
		name := groups[1]
		if name == "" {
			name = groups[2]
		}
		if d.secrets[name] {
			return "<gizli: " + name + ">"
		}
		return match
	})
}

func (d *diffBuilder) add(kind, area, label, oldValue, newValue, why string) {
	d.changes = append(d.changes, DiffChange{Kind: kind, Area: area, Label: label, Old: oldValue, New: newValue, Escalation: why != "", Why: why})
}

// setDiff iki dize kümesinin farkını yazar: eklenenler whyAdded ile (boşsa artış değil), kaldırılanlar artış değildir.
func (d *diffBuilder) setDiff(area, label string, oldSet, newSet []string, whyAdded string) {
	d.setDiffBoth(area, label, oldSet, newSet, whyAdded, "")
}

// setDiffBoth setDiff'tir; kaldırılanlar için de bir artış nedeni verilebilir (ör. yazan araç onayı kalkıyor).
func (d *diffBuilder) setDiffBoth(area, label string, oldSet, newSet []string, whyAdded, whyRemoved string) {
	for _, item := range newSet {
		if !containsString(oldSet, item) {
			d.add(DiffAdded, area, label, "", item, whyAdded)
		}
	}
	for _, item := range oldSet {
		if !containsString(newSet, item) {
			d.add(DiffRemoved, area, label, item, "", whyRemoved)
		}
	}
}

// valueMapDiff aynı anahtardaki değer değişimlerini yazar (başlık ve ortam şablonları); gizli parametreden gelen değerler maskelenir ve değişim artıştır.
func (d *diffBuilder) valueMapDiff(area, label string, oldMap, newMap map[string]string, why string) {
	for _, key := range sortedStringKeys(newMap) {
		if oldValue, ok := oldMap[key]; ok && oldValue != newMap[key] {
			d.add(DiffChanged, area, label+" · "+key, d.mask(oldValue), d.mask(newMap[key]), why)
		}
	}
}

// DiffPackages iki paket bildirimi arasındaki yapısal farkı çıkarır; oldDir ve newDir paket klasörleridir (compose ve katalog dosyaları için).
func DiffPackages(oldPkg *Package, oldDir string, newPkg *Package, newDir string) PermissionDiff {
	d := &diffBuilder{secrets: map[string]bool{}}
	for _, p := range append(append([]Parameter(nil), oldPkg.Parameters...), newPkg.Parameters...) {
		if p.Type == ParamSecret {
			d.secrets[p.Name] = true
		}
	}
	d.setDiff("permission", "Ağ izni", oldPkg.Permissions.Network, newPkg.Permissions.Network, "yeni izin")
	d.setDiff("permission", "Dosya sistemi izni", oldPkg.Permissions.Filesystem, newPkg.Permissions.Filesystem, "yeni izin")
	d.setDiff("permission", "Komut çalıştırma izni", oldPkg.Permissions.Exec, newPkg.Permissions.Exec, "yeni izin")
	diffRequires(d, oldPkg.Requires, newPkg.Requires)
	diffParameters(d, oldPkg.Parameters, newPkg.Parameters)

	if oldIDs, newIDs := mcpIDs(oldPkg), mcpIDs(newPkg); oldIDs != "" && oldIDs != newIDs {
		d.add(DiffChanged, "mcp", "Bağlayıcı yeniden oluşturulacak", oldIDs, newIDs, "")
		d.changes[len(d.changes)-1].Why = ""
		d.changes[len(d.changes)-1].Old = "yetenek kimliği: " + oldIDs
		d.changes[len(d.changes)-1].New = "yetenek kimliği: " + newIDs + " (yazma onayı ve gösterim ayarı varsayılana döner)"
	}
	oldCaps, newCaps := map[string]Capability{}, map[string]Capability{}
	var keys []string
	seen := map[string]bool{}
	for _, capability := range oldPkg.Provides {
		key := capability.Type + ":" + capability.ID
		oldCaps[key] = capability
		if !seen[key] {
			seen[key] = true
			keys = append(keys, key)
		}
	}
	for _, capability := range newPkg.Provides {
		key := capability.Type + ":" + capability.ID
		newCaps[key] = capability
		if !seen[key] {
			seen[key] = true
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	for _, key := range keys {
		oldCap, hadOld := oldCaps[key]
		newCap, hasNew := newCaps[key]
		switch {
		case hadOld && !hasNew:
			d.add(DiffRemoved, "capability", "Yetenek", key, "", "")
			continue
		case !hadOld && hasNew:
			d.add(DiffAdded, "capability", "Yetenek", "", key, "")
		}
		switch newOrOld := firstNonEmpty(newCap.Type, oldCap.Type); newOrOld {
		case CapMCP:
			diffMCP(d, key, oldCap.MCP, newCap.MCP)
		case CapApp:
			diffApp(d, key, oldCap, oldDir, newCap, newDir)
		case CapCatalog:
			diffCatalog(d, key, oldCap, oldDir, newCap, newDir)
		}
	}
	order := map[string]int{"capability": 0, "permission": 1, "parameter": 2, "mcp": 3, "app": 4, "catalog": 5, "requires": 6}
	sort.SliceStable(d.changes, func(i, j int) bool { return order[d.changes[i].Area] < order[d.changes[j].Area] })
	out := PermissionDiff{Escalations: []DiffChange{}, Changes: d.changes}
	if out.Changes == nil {
		out.Changes = []DiffChange{}
	}
	for _, change := range d.changes {
		if change.Escalation {
			out.Escalations = append(out.Escalations, change)
		}
	}
	return out
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func diffRequires(d *diffBuilder, oldReq, newReq Requires) {
	if oldReq.Docker != newReq.Docker {
		kind := DiffAdded
		if !newReq.Docker {
			kind = DiffRemoved
		}
		d.add(kind, "requires", "Docker gereksinimi", fmt.Sprint(oldReq.Docker), fmt.Sprint(newReq.Docker), "")
	}
	if oldReq.AgentShell != newReq.AgentShell {
		d.add(DiffChanged, "requires", "AgentShell sürümü", oldReq.AgentShell, newReq.AgentShell, "")
	}
	d.setDiff("requires", "Gereken komut", oldReq.Binaries, newReq.Binaries, "")
	toNames := func(list []PackageReq) []string {
		out := make([]string, 0, len(list))
		for _, item := range list {
			out = append(out, strings.TrimSpace(item.Name+" "+item.Version))
		}
		return out
	}
	d.setDiff("requires", "Gereken paket", toNames(oldReq.Packages), toNames(newReq.Packages), "")
}

func describeParameter(p Parameter) string {
	parts := []string{p.Type}
	if p.IsRequired() {
		parts = append(parts, "zorunlu")
	} else {
		parts = append(parts, "isteğe bağlı")
	}
	if p.Type != ParamSecret && p.Default != nil {
		parts = append(parts, "varsayılan "+defaultText(p.Default))
	}
	if p.Generate {
		parts = append(parts, "üretilir")
	}
	return strings.Join(parts, ", ")
}

func diffParameters(d *diffBuilder, oldList, newList []Parameter) {
	oldByName, newByName := map[string]Parameter{}, map[string]Parameter{}
	var names []string
	seen := map[string]bool{}
	for _, p := range oldList {
		oldByName[p.Name] = p
		if !seen[p.Name] {
			seen[p.Name] = true
			names = append(names, p.Name)
		}
	}
	for _, p := range newList {
		newByName[p.Name] = p
		if !seen[p.Name] {
			seen[p.Name] = true
			names = append(names, p.Name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		oldP, hadOld := oldByName[name]
		newP, hasNew := newByName[name]
		switch {
		case hadOld && !hasNew:
			d.add(DiffRemoved, "parameter", name, describeParameter(oldP), "", "")
		case !hadOld && hasNew:
			why := ""
			switch {
			case newP.Type == ParamSecret && newP.IsRequired():
				why = "yeni zorunlu gizli parametre"
			case newP.Type == ParamSecret:
				why = "yeni gizli parametre"
			case newP.IsRequired():
				why = "yeni zorunlu parametre"
			}
			d.add(DiffAdded, "parameter", name, "", describeParameter(newP), why)
		default:
			if oldP.Type != newP.Type || oldP.IsRequired() != newP.IsRequired() || defaultText(oldP.Default) != defaultText(newP.Default) || oldP.Generate != newP.Generate || oldP.Pattern != newP.Pattern || strings.Join(oldP.Choices, ",") != strings.Join(newP.Choices, ",") {
				why := ""
				switch {
				case oldP.Type != ParamSecret && newP.Type == ParamSecret:
					why = "parametre gizli oldu"
				case oldP.Type == ParamSecret && newP.Type != ParamSecret:
					why = "parametre artık gizli değil"
				case !oldP.IsRequired() && newP.IsRequired():
					why = "parametre zorunlu oldu"
				}
				d.add(DiffChanged, "parameter", name, describeParameter(oldP), describeParameter(newP), why)
			}
		}
	}
}

func joinOrNone(list []string) string { return strings.Join(list, " ") }

func diffMCP(d *diffBuilder, key string, oldMCP, newMCP *MCPCapability) {
	if newMCP == nil {
		return
	}
	label := func(what string) string { return what + " (" + key + ")" }
	empty := &MCPCapability{}
	oldMCP2 := oldMCP
	if oldMCP2 == nil {
		oldMCP2 = empty
	}
	isNew := oldMCP == nil
	if !isNew && oldMCP.Transport != newMCP.Transport {
		d.add(DiffChanged, "mcp", label("Taşıma"), oldMCP.Transport, newMCP.Transport, "taşıma değişti")
	}
	if oldMCP2.Command != newMCP.Command {
		kind, why := DiffChanged, "yeni komut"
		if oldMCP2.Command == "" {
			kind = DiffAdded
		}
		if newMCP.Command == "" {
			kind, why = DiffRemoved, ""
		}
		d.add(kind, "mcp", label("Komut"), oldMCP2.Command, newMCP.Command, why)
	}
	if joinOrNone(oldMCP2.Args) != joinOrNone(newMCP.Args) {
		why := ""
		if len(newMCP.Args) > 0 && newMCP.Command != "" {
			why = "komut argümanları değişti"
		}
		d.add(DiffChanged, "mcp", label("Argümanlar"), joinOrNone(oldMCP2.Args), joinOrNone(newMCP.Args), why)
	}
	if oldMCP2.URL != newMCP.URL {
		kind, why := DiffChanged, "adres değişti"
		if oldMCP2.URL == "" {
			kind = DiffAdded
		}
		if newMCP.URL == "" {
			kind, why = DiffRemoved, ""
		}
		d.add(kind, "mcp", label("Adres"), oldMCP2.URL, newMCP.URL, why)
	}
	d.setDiff("mcp", label("Başlık"), sortedStringKeys(oldMCP2.Headers), sortedStringKeys(newMCP.Headers), "")
	d.valueMapDiff("mcp", label("Başlık değeri"), oldMCP2.Headers, newMCP.Headers, "başlık değeri değişti")
	d.setDiff("mcp", label("Ortam değişkeni"), sortedStringKeys(oldMCP2.Env), sortedStringKeys(newMCP.Env), "yeni ortam değişkeni")
	d.valueMapDiff("mcp", label("Ortam değişkeni değeri"), oldMCP2.Env, newMCP.Env, "ortam değişkeni değeri değişti")
	// Yazan araç listesi: eklenen yeni yazan araçtır; KALDIRILAN ya da daralan giriş artıştır (o araç artık onaysız çalışır); liste tamamen boşalırsa yazma onayı varsayılan olarak da kapanır.
	whyRemoved := "yazan araç onayı kalkıyor"
	if len(oldMCP2.Tools.Writes) > 0 && len(newMCP.Tools.Writes) == 0 {
		whyRemoved = "yazan araç onayı varsayılan olarak kapanıyor"
	}
	d.setDiffBoth("mcp", label("Yazan araç"), oldMCP2.Tools.Writes, newMCP.Tools.Writes, "yeni yazan araç", whyRemoved)
	// Araç izni: boş liste "hepsi" demektir; sınırlı listeden hepsine geçmek ve yeni desen eklemek artıştır.
	switch {
	case len(oldMCP2.Tools.Allow) > 0 && len(newMCP.Tools.Allow) == 0:
		d.add(DiffChanged, "mcp", label("Araç izni"), joinOrNone(oldMCP2.Tools.Allow), "hepsi", "tüm araçlara izin")
	case len(oldMCP2.Tools.Allow) == 0 && len(newMCP.Tools.Allow) > 0 && !isNew:
		d.add(DiffChanged, "mcp", label("Araç izni"), "hepsi", joinOrNone(newMCP.Tools.Allow), "")
	default:
		d.setDiff("mcp", label("Araç izni"), oldMCP2.Tools.Allow, newMCP.Tools.Allow, "yeni araç izni")
	}
	if oldMCP2.Expose != newMCP.Expose && !(oldMCP2.Expose == "" && newMCP.Expose == "on_demand") && !(oldMCP2.Expose == "on_demand" && newMCP.Expose == "") {
		d.add(DiffChanged, "mcp", label("Gösterim"), oldMCP2.Expose, newMCP.Expose, "")
	}
	checkTools := func(list []MCPCheck) []string {
		out := make([]string, 0, len(list))
		for _, check := range list {
			out = append(out, check.Tool)
		}
		return out
	}
	d.setDiff("mcp", label("Denetim"), checkTools(oldMCP2.Checks), checkTools(newMCP.Checks), "")
}

func diffApp(d *diffBuilder, key string, oldCap Capability, oldDir string, newCap Capability, newDir string) {
	if newCap.App == nil {
		return
	}
	label := func(what string) string { return what + " (" + key + ")" }
	oldServices := map[string]SheetService{}
	if oldCap.App != nil {
		for _, service := range appServices(oldDir, oldCap) {
			oldServices[service.Name] = service
		}
		if oldCap.App.Compose != newCap.App.Compose {
			d.add(DiffChanged, "app", label("Compose dosyası"), oldCap.App.Compose, newCap.App.Compose, "")
		}
		if oldCap.App.StopPolicy != newCap.App.StopPolicy {
			d.add(DiffChanged, "app", label("Durdurma politikası"), oldCap.App.StopPolicy, newCap.App.StopPolicy, "")
		}
	}
	newServices := map[string]SheetService{}
	var names []string
	for _, service := range appServices(newDir, newCap) {
		newServices[service.Name] = service
		names = append(names, service.Name)
	}
	for name := range oldServices {
		if _, kept := newServices[name]; !kept {
			d.add(DiffRemoved, "app", label("Servis"), name, "", "")
		}
	}
	sort.Strings(names)
	for _, name := range names {
		newService := newServices[name]
		oldService, existed := oldServices[name]
		if !existed {
			d.add(DiffAdded, "app", label("Servis"), "", name+" ("+newService.Image+")", "yeni ya da değişen imaj")
		} else if oldService.Image != newService.Image {
			d.add(DiffChanged, "app", label("İmaj · "+name), oldService.Image, newService.Image, "yeni ya da değişen imaj")
		}
		d.composeFieldsDiff(label, name, oldCap, oldDir, newCap, newDir, existed)
		oldPorts, newPorts := oldService.Ports, newService.Ports
		for _, port := range newPorts {
			if !containsString(oldPorts, port) {
				why := ""
				if strings.HasPrefix(port, "Ağdaki herkese açık") {
					why = "ağdaki herkese açık yeni port"
				}
				d.add(DiffAdded, "app", label("Port · "+name), "", port, why)
			}
		}
		for _, port := range oldPorts {
			if !containsString(newPorts, port) {
				d.add(DiffRemoved, "app", label("Port · "+name), port, "", "")
			}
		}
		for _, volume := range newService.Volumes {
			if !containsString(oldService.Volumes, volume) {
				why := "yeni birim"
				if strings.HasPrefix(volume, "Klasör ") {
					why = "yeni ana makine klasörü"
				}
				d.add(DiffAdded, "app", label("Birim · "+name), "", volume, why)
			}
		}
		for _, volume := range oldService.Volumes {
			if !containsString(newService.Volumes, volume) {
				d.add(DiffRemoved, "app", label("Birim · "+name), volume, "", "")
			}
		}
	}
}

// composeRiskFields compose servisinde çalışan şeyi ya da ayrıcalığı belirleyen alanlardır: eklenmeleri ve değişmeleri yetki artışıdır.
var composeRiskFields = []string{"command", "entrypoint", "user", "privileged", "cap_add", "build", "environment", "env_file", "read_only", "networks", "labels", "network_mode", "pid", "devices", "security_opt"}

// composeServiceFields bir compose servisinin risk alanlarını okunur bir metin olarak verir (ortam değişkenleri sıralı "AD=değer" satırları; gizli parametreden gelen değerler çağıran tarafından maskelenir).
func composeServiceFields(dir, compose, service string) map[string]string {
	out := map[string]string{}
	data, err := readInside(dir, compose)
	if err != nil {
		return out
	}
	var doc struct {
		Services map[string]map[string]any `yaml:"services"`
	}
	if yaml.NewDecoder(bytes.NewReader(data)).Decode(&doc) != nil {
		return out
	}
	spec := doc.Services[service]
	for _, field := range composeRiskFields {
		value, ok := spec[field]
		if !ok {
			continue
		}
		if field == "environment" {
			var lines []string
			switch env := value.(type) {
			case map[string]any:
				for key, item := range env {
					lines = append(lines, fmt.Sprintf("%s=%v", key, item))
				}
			case []any:
				for _, item := range env {
					lines = append(lines, fmt.Sprint(item))
				}
			}
			sort.Strings(lines)
			out[field] = strings.Join(lines, "; ")
			continue
		}
		encoded, _ := json.Marshal(value)
		out[field] = string(encoded)
	}
	return out
}

// hasNewLines new metnindeki ("; " ile ayrılmış) girdilerden old'da olmayan var mı.
func hasNewLines(oldValue, newValue string) bool {
	for _, item := range strings.Split(newValue, "; ") {
		if !strings.Contains("; "+oldValue+"; ", "; "+item+"; ") {
			return true
		}
	}
	return false
}

// composeFieldsDiff bir servisin risk alanlarındaki değişimleri yazar.
func (d *diffBuilder) composeFieldsDiff(label func(string) string, service string, oldCap Capability, oldDir string, newCap Capability, newDir string, existed bool) {
	oldFields := map[string]string{}
	if existed && oldCap.App != nil {
		oldFields = composeServiceFields(oldDir, oldCap.App.Compose, service)
	}
	newFields := composeServiceFields(newDir, newCap.App.Compose, service)
	for _, field := range composeRiskFields {
		oldValue, hadOld := oldFields[field]
		newValue, hasNew := newFields[field]
		name := label("Compose · " + field + " · " + service)
		switch {
		case hasNew && !hadOld:
			d.add(DiffAdded, "app", name, "", d.mask(newValue), "compose servisi: "+field+" eklendi")
		case hasNew && oldValue != newValue:
			why := "compose servisi: " + field + " değişti"
			if field == "environment" && !hasNewLines(oldValue, newValue) {
				why = "" // yalnız değişken kaldırılmış: artış değil
			}
			d.add(DiffChanged, "app", name, d.mask(oldValue), d.mask(newValue), why)
		case hadOld && !hasNew:
			why := ""
			if field == "read_only" && oldValue == "true" {
				why = "compose servisi: read_only kalktı, dosya sistemi yazılabilir olur"
			}
			d.add(DiffRemoved, "app", name, d.mask(oldValue), "", why)
		}
	}
}

// maxBuildDiffs build bağlamlarından gelen metin farkı sayısının üst sınırıdır (her biri ayrıca 64 KiB ile sınırlıdır).
const maxBuildDiffs = 20

// composeBuildContexts compose dosyasındaki build bağlamlarının (ve bağlam dışına çıkan Dockerfile'ların) paket köküne göre yollarıdır. Uzak bağlamlar ve paket dışına çıkan yollar atlanır.
func composeBuildContexts(dir, compose string) []string {
	data, err := readInside(dir, compose)
	if err != nil {
		return nil
	}
	var doc struct {
		Services map[string]map[string]any `yaml:"services"`
	}
	if yaml.NewDecoder(bytes.NewReader(data)).Decode(&doc) != nil {
		return nil
	}
	base := path.Dir(filepath.ToSlash(compose))
	inside := func(rel string) (string, bool) {
		cleaned := path.Clean(path.Join(base, rel))
		if cleaned == ".." || strings.HasPrefix(cleaned, "../") || path.IsAbs(cleaned) {
			return "", false
		}
		return cleaned, true
	}
	var out []string
	for _, spec := range doc.Services {
		var context, dockerfile string
		switch build := spec["build"].(type) {
		case string:
			context = build
		case map[string]any:
			context, _ = build["context"].(string)
			dockerfile, _ = build["dockerfile"].(string)
		default:
			continue
		}
		if context == "" {
			context = "."
		}
		if strings.Contains(context, "://") || strings.HasPrefix(context, "git@") {
			continue
		}
		contextPath, ok := inside(context)
		if !ok {
			continue
		}
		out = append(out, contextPath)
		if dockerfile != "" {
			if file, ok := inside(path.Join(context, dockerfile)); ok {
				out = append(out, file)
			}
		}
	}
	sort.Strings(out)
	return out
}

// buildContextDiffs build bağlamındaki eklenen, kaldırılan ve değişen dosyaların metin farkıdır (Dockerfile dahil; compose dosyası kendi farkını zaten taşır). İkili dosyalar için metin yerine not yazılır.
func buildContextDiffs(oldDir, newDir string, newPkg *Package, files FileChanges, done []FileDiff, oldVersion, newVersion string) []FileDiff {
	var contexts []string
	for _, capability := range newPkg.Provides {
		if capability.Type == CapApp && capability.App != nil {
			contexts = append(contexts, composeBuildContexts(newDir, capability.App.Compose)...)
		}
	}
	if len(contexts) == 0 {
		return nil
	}
	skip := map[string]bool{}
	for _, diff := range done {
		skip[diff.Path] = true
	}
	for _, name := range manifestNames {
		skip[name] = true
	}
	inContext := func(rel string) bool {
		for _, prefix := range contexts {
			if prefix == "." || rel == prefix || strings.HasPrefix(rel, prefix+"/") {
				return true
			}
		}
		return false
	}
	candidates := append(append(append([]string(nil), files.Added...), files.Removed...), files.Changed...)
	sort.Strings(candidates)
	var out []FileDiff
	for _, rel := range candidates {
		if skip[rel] || !inContext(rel) {
			continue
		}
		if len(out) >= maxBuildDiffs {
			break
		}
		oldData, _ := readInside(oldDir, rel)
		newData, _ := readInside(newDir, rel)
		if containsString(files.Added, rel) {
			oldData = nil
		}
		if containsString(files.Removed, rel) {
			newData = nil
		}
		if bytes.IndexByte(oldData, 0) >= 0 || bytes.IndexByte(newData, 0) >= 0 {
			out = append(out, FileDiff{Path: rel, TextDiff: TextDiff{Text: "(ikili dosya: metin farkı gösterilmiyor)", Changed: true}})
			continue
		}
		out = append(out, FileDiff{Path: rel, TextDiff: UnifiedDiff(string(oldData), string(newData), rel+" ("+oldVersion+")", rel+" ("+newVersion+")")})
	}
	return out
}

func containsString(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

func diffCatalog(d *diffBuilder, key string, oldCap Capability, oldDir string, newCap Capability, newDir string) {
	if newCap.Catalog == nil {
		return
	}
	label := "Katalog komutu (" + key + ")"
	oldCommands := map[string]string{}
	if oldCap.Catalog != nil {
		for _, command := range catalogCommands(oldDir, oldCap) {
			oldCommands[command.Name] = command.Command
		}
	}
	newCommands := map[string]string{}
	var names []string
	for _, command := range catalogCommands(newDir, newCap) {
		newCommands[command.Name] = command.Command
		names = append(names, command.Name)
	}
	sort.Strings(names)
	for _, name := range names {
		oldCommand, existed := oldCommands[name]
		switch {
		case !existed:
			d.add(DiffAdded, "catalog", label, "", name+": "+newCommands[name], "yeni komut")
		case oldCommand != newCommands[name]:
			d.add(DiffChanged, "catalog", label+" · "+name, oldCommand, newCommands[name], "yeni komut")
		}
	}
	var removed []string
	for name := range oldCommands {
		if _, kept := newCommands[name]; !kept {
			removed = append(removed, name)
		}
	}
	sort.Strings(removed)
	for _, name := range removed {
		d.add(DiffRemoved, "catalog", label, name+": "+oldCommands[name], "", "")
	}
}
