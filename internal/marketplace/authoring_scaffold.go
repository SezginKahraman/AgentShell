package marketplace

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// package_init: yerel kaynağa bir paket iskeleti yazar. Hiçbir zaman var olanın üzerine yazmaz; iskelet package_validate'in statik denetiminden olduğu gibi geçer.

// InitInput package_init girdisidir. From isteğe bağlıdır: app için imaj başvurusu ya da yerel bir kökteki compose dosyasının mutlak yolu; mcp için komut satırı, http(s) adresi ya da yerel
// bir kökteki server.json'un mutlak yolu.
type InitInput struct {
	Name        string
	Kind        string
	Description string
	From        string
}

// InitResult package_init sonucudur. Problems iskeletin (özellikle kullanıcının verdiği compose dosyasından türeyenin) statik denetimde bulduğu sorunlardır; boşsa iskelet olduğu gibi geçerlidir.
type InitResult struct {
	Path      string             `json:"path"`
	Files     []string           `json:"files"`
	SchemaURL string             `json:"schema_url"`
	Next      string             `json:"next"`
	Problems  []AuthoringProblem `json:"problems,omitempty"`
}

var (
	initNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*/[a-z0-9][a-z0-9-]*$`)
	imageRefPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/:@-]{0,254}$`)
)

// Init bir paket iskeleti yazar (bkz. InitInput).
func (s *Service) Init(ctx context.Context, in InitInput) (InitResult, error) {
	name := strings.TrimSpace(in.Name)
	if len(name) > 100 || !initNamePattern.MatchString(name) || strings.HasPrefix(name, "agentshell/") || isExternalName(name) {
		return InitResult{}, fmt.Errorf("%w: ad <yayıncı>/<ad> biçiminde olmalı (küçük harf, rakam ve tire; agentshell/, dockerhub/ ve mcpregistry/ ayrılmıştır)", ErrBadParameter)
	}
	switch in.Kind {
	case CapApp, CapMCP, CapCatalog:
	default:
		return InitResult{}, fmt.Errorf("%w: kind app, mcp ya da catalog olmalı", ErrBadParameter)
	}
	root := s.cfg.Registry.LocalDir()
	if root == "" {
		return InitResult{}, errors.New("yerel paket klasörü belirlenemedi")
	}
	folder := strings.ReplaceAll(name, "/", "-")
	final := filepath.Join(root, folder)
	if _, err := os.Lstat(final); err == nil {
		return InitResult{}, ErrAuthoringExists
	}
	if s.findLocalPackageByName(ctx, name) != "" {
		return InitResult{}, ErrAuthoringExists
	}
	meta := newScaffoldMeta(name, in.Description)
	var files map[string][]byte
	var err error
	switch in.Kind {
	case CapApp:
		files, err = s.appScaffold(ctx, meta, strings.TrimSpace(in.From))
	case CapMCP:
		files, err = s.mcpScaffold(ctx, meta, strings.TrimSpace(in.From))
	default:
		files, err = catalogScaffold(meta), nil
	}
	if err != nil {
		return InitResult{}, err
	}
	files["README.md"] = []byte(scaffoldReadme(meta, in.Kind))
	if err = os.MkdirAll(root, 0o755); err != nil {
		return InitResult{}, fmt.Errorf("yerel paket klasörü oluşturulamadı: %v", causeOf(err))
	}
	// Önce gizli bir geçici klasöre yazılıp denetlenir (yerel kaynak gizli klasörleri taramaz), sonra yerine taşınır.
	tmp, err := os.MkdirTemp(root, ".yazim-")
	if err != nil {
		return InitResult{}, fmt.Errorf("paket yazılamadı: %v", causeOf(err))
	}
	defer os.RemoveAll(tmp)
	names := make([]string, 0, len(files))
	for file, data := range files {
		if err = os.WriteFile(filepath.Join(tmp, file), data, 0o644); err != nil {
			return InitResult{}, fmt.Errorf("paket yazılamadı: %v", causeOf(err))
		}
		names = append(names, file)
	}
	sort.Strings(names)
	_, problems := staticValidate(tmp)
	if _, statErr := os.Lstat(final); statErr == nil {
		return InitResult{}, ErrAuthoringExists
	}
	if err = os.Rename(tmp, final); err != nil {
		return InitResult{}, fmt.Errorf("paket yazılamadı: %v", causeOf(err))
	}
	if real, linkErr := filepath.EvalSymlinks(final); linkErr == nil {
		final = real
	}
	return InitResult{Path: final, Files: names, SchemaURL: SchemaURL, Next: "package_validate", Problems: problems}, nil
}

// scaffoldMeta iskeletlerin ortak alanlarıdır.
type scaffoldMeta struct {
	Name, Title, Description, Publisher, Short string
}

func newScaffoldMeta(name, description string) scaffoldMeta {
	publisher, short, _ := strings.Cut(name, "/")
	title := strings.ToUpper(short[:1]) + strings.ReplaceAll(short[1:], "-", " ")
	description = plainText(description, 300)
	if description == "" {
		description = title + " paketi."
	}
	return scaffoldMeta{Name: name, Title: title, Description: description, Publisher: publisher, Short: short}
}

// yq bir metni YAML skaleri olarak (gerekirse tırnaklı) yazar.
func yq(text string) string {
	out, err := yaml.Marshal(text)
	if err != nil {
		return strconv.Quote(text)
	}
	return strings.TrimRight(string(out), "\n")
}

// header iskeletlerin ortak üst bölümüdür.
func (m scaffoldMeta) header(kind, tag, icon string) string {
	return "# " + m.Title + ": AgentShell " + kind + " paketi. Alanların tamamı ve açıklamaları: " + SchemaURL + "\n" +
		"# Sıra: package_validate (statik denetim), package_test (geçici kurulum; kullanıcı onayı ister), package_pack (ekip deposu girdisi).\n" +
		"apiVersion: " + APIVersion + "\nkind: " + KindPackage + "\nname: " + m.Name + "\nversion: 0.1.0\ntitle: " + yq(m.Title) + "\ndescription: " + yq(m.Description) + "\npublisher: " + yq(m.Publisher) +
		"\ntags: [" + tag + "]\nicon: " + icon + "\n"
}

func scaffoldReadme(m scaffoldMeta, kind string) string {
	return "# " + m.Title + "\n\n" + m.Description + "\n\nBu paket `package_init` ile oluşturuldu (tür: " + kind + ").\n\n## Sonraki adımlar\n\n" +
		"1. `agentshell-package.yaml` dosyasını ihtiyacına göre düzenle (alanlar: " + SchemaURL + ").\n" +
		"2. `package_validate` ile statik denetimi çalıştır; sorunların yanındaki `fix` ipuçlarını uygula. `dry_run: true` bir süreç başlatır ya da bir adrese bağlanır, bu yüzden kullanıcı onayı ister.\n" +
		"3. `package_test` ile geçici bir kurulum dene (kullanıcı panelden onaylar; bitince kaldırılır).\n" +
		"4. `package_pack` ile ekip kayıt defteri için dizin girdisini üret.\n"
}

// ----- app -----

// portEntryPattern bir compose port girdisini (kısa biçim) ayırır: [ip:][ana makine portu:]konteyner portu[/protokol]; ana makine kısmı ${...} olabilir.
var portEntryPattern = regexp.MustCompile(`^(?:(\d{1,3}(?:\.\d{1,3}){3}):)?(?:(\$\{[^}]*\}|[0-9]+(?:-[0-9]+)?)?:)?([0-9]+(?:-[0-9]+)?)(/[A-Za-z]+)?$`)

// composePort bir compose port girdisinin ayrıştırılmış hâlidir.
type composePort struct {
	hostIP, host, container, proto string
	mapForm                        bool
}

func parseComposePort(entry any) (composePort, bool) {
	switch value := entry.(type) {
	case string:
		match := portEntryPattern.FindStringSubmatch(strings.TrimSpace(value))
		if match == nil {
			return composePort{}, false
		}
		return composePort{hostIP: match[1], host: match[2], container: match[3], proto: strings.TrimPrefix(match[4], "/")}, true
	case int:
		return composePort{container: strconv.Itoa(value)}, true
	case map[string]any:
		port := composePort{mapForm: true}
		port.container = fmt.Sprint(value["target"])
		if published := value["published"]; published != nil {
			port.host = fmt.Sprint(published)
		}
		port.hostIP = fmt.Sprint(valueOr(value["host_ip"], ""))
		port.proto = fmt.Sprint(valueOr(value["protocol"], ""))
		return port, port.container != "" && port.container != "<nil>"
	}
	return composePort{}, false
}

func valueOr(value any, fallback string) any {
	if value == nil {
		return fallback
	}
	return value
}

// compose ilkenin kabul ettiği biçimde yazar: 127.0.0.1:<ana makine>:<konteyner>[/protokol]; ana makine boşsa Docker rastgele verir.
func (p composePort) String(host string) string {
	out := "127.0.0.1:" + host + ":" + p.container
	if p.proto != "" && p.proto != "tcp" {
		out += "/" + p.proto
	}
	return out
}

// firstContainerPort bir port değerinin ilk konteyner portunu sayı olarak verir (aralıkta ilki).
func firstContainerPort(container string) int {
	head, _, _ := strings.Cut(container, "-")
	n, _ := strconv.Atoi(head)
	return n
}

// rewriteComposePorts bütün servislerin port girdilerini ilkenin kabul ettiği 127.0.0.1 biçimine çevirir; hostFor (servis, girdi sırası, ayrıştırılmış port) ana makine kısmını verir (boş: Docker seçer).
// Ayrıştırılamayan girdi olduğu gibi kalır (ilke zaten reddeder). Servis adı sırasıyla gezilir.
func rewriteComposePorts(doc map[string]any, hostFor func(service string, port composePort) string) {
	services, _ := doc["services"].(map[string]any)
	names := make([]string, 0, len(services))
	for name := range services {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		service, _ := services[name].(map[string]any)
		ports, _ := service["ports"].([]any)
		for i, entry := range ports {
			port, ok := parseComposePort(entry)
			if !ok {
				continue
			}
			ports[i] = port.String(hostFor(name, port))
		}
	}
}

// appScaffold app iskeleti dosyalarını üretir.
func (s *Service) appScaffold(ctx context.Context, meta scaffoldMeta, from string) (map[string][]byte, error) {
	image, composeData := "nginx:1.27-alpine", []byte(nil)
	switch {
	case from == "":
	case filepath.IsAbs(from):
		data, err := s.readAuthoringFile(ctx, from)
		if err != nil {
			return nil, err
		}
		composeData = data
	default:
		if !imageRefPattern.MatchString(from) {
			return nil, fmt.Errorf("%w: from bir imaj başvurusu (ör. nginx:1.27-alpine) ya da yerel bir kökteki compose dosyasının mutlak yolu olmalı", ErrBadParameter)
		}
		image = from
	}
	services, containerPort, hostDefault := []string{"app"}, 8080, 8080
	var compose []byte
	if composeData != nil {
		var doc map[string]any
		if err := yaml.Unmarshal(composeData, &doc); err != nil {
			return nil, fmt.Errorf("%w: compose dosyası ayrıştırılamadı", ErrBadParameter)
		}
		svcMap, _ := doc["services"].(map[string]any)
		if len(svcMap) == 0 {
			return nil, fmt.Errorf("%w: compose dosyasında services yok", ErrBadParameter)
		}
		services = sortedAnyKeys(svcMap)
		// İlk portlu servisin ilk portu APP_PORT parametresi olur; ötekiler Docker'ın seçtiği 127.0.0.1 portudur.
		first, firstService := true, ""
		rewriteComposePorts(doc, func(service string, port composePort) string {
			if first {
				first, firstService = false, service
				containerPort = firstContainerPort(port.container)
				if n, convErr := strconv.Atoi(port.host); convErr == nil && n > 0 {
					hostDefault = n
				} else {
					hostDefault = containerPort
				}
				return "${APP_PORT}"
			}
			return ""
		})
		if firstService == "" {
			containerPort = 0
		} else {
			services = append([]string{firstService}, withoutString(services, firstService)...)
		}
		out, err := yaml.Marshal(doc)
		if err != nil {
			return nil, err
		}
		compose = out
	} else {
		compose = []byte("# Servis adı provides[].services listesiyle aynı olmalı. Port yalnız 127.0.0.1 üzerinden yayınlanır.\n" +
			"services:\n  app:\n    # KENDİ imajını yaz (etiketi sabitle).\n    image: " + image + "\n    restart: \"no\"\n    ports:\n      - \"127.0.0.1:${APP_PORT}:" + strconv.Itoa(containerPort) + "\"\n")
	}
	return map[string][]byte{ManifestFileName: []byte(appManifest(meta, services, containerPort, hostDefault)), "compose.yaml": compose}, nil
}

func withoutString(list []string, drop string) []string {
	var out []string
	for _, item := range list {
		if item != drop {
			out = append(out, item)
		}
	}
	return out
}

func appManifest(m scaffoldMeta, services []string, containerPort, hostDefault int) string {
	var b strings.Builder
	b.WriteString(m.header("uygulama", "app", "app"))
	if containerPort > 0 {
		b.WriteString("\nparameters:\n  # Ana makinede yalnız 127.0.0.1 üzerinden yayınlanan port; compose.yaml bunu ${APP_PORT} ile kullanır.\n  - name: APP_PORT\n    type: int\n    default: " + strconv.Itoa(hostDefault) + "\n    description: Ana makine portu (yalnız 127.0.0.1).\n")
	}
	b.WriteString("\nrequires:\n  docker: true\n\npermissions:\n  network: [127.0.0.1]\n\nprovides:\n  - type: app\n    id: app\n    compose: compose.yaml\n    services: [" + strings.Join(services, ", ") + "]\n")
	if containerPort > 0 {
		svc := services[0]
		b.WriteString("    # Hazır olma denetimi: konteynerin dinlediği port (konteyner portu).\n    ready:\n      - service: " + svc + "\n        kind: tcp\n        port: " + strconv.Itoa(containerPort) + "\n        timeout_seconds: 60\n")
		b.WriteString("    # Kullanıcıya gösterilen bağlantı çıktıları; ${port:<servis>:<konteyner portu>} yayınlanan ana makine portunu verir.\n    connection:\n      APP_URL: \"http://127.0.0.1:${port:" + svc + ":" + strconv.Itoa(containerPort) + "}\"\n")
	}
	b.WriteString("    stop_policy: stop\n")
	return b.String()
}

// ----- catalog -----

func catalogScaffold(m scaffoldMeta) map[string][]byte {
	manifest := m.header("katalog", "catalog", "package") +
		"\nprovides:\n  - type: catalog\n    id: ornek\n    # Katalog demeti: koleksiyon ve komutlar (apply_catalog biçimi).\n    bundle: catalog.json\n"
	bundle := map[string]any{
		"project":     map[string]any{"name": m.Title, "root_path": "/tmp"},
		"collections": []any{map[string]any{"key": "ornek", "name": m.Title + " komutları"}},
		"commands": []any{map[string]any{
			"key": "selam", "name": "Selam", "description": "Örnek tek komut: kendi komutunla değiştir.", "command": "echo merhaba", "cwd": "/tmp", "kind": "task", "collection_key": "ornek",
		}},
	}
	encoded, _ := json.MarshalIndent(bundle, "", "  ")
	return map[string][]byte{ManifestFileName: []byte(manifest), "catalog.json": append(encoded, '\n')}
}

// ----- mcp -----

// checksPlaceholder yazmayan bir araç bilinmediğinde bildirime konan yorum satırlarıdır.
func checksPlaceholder(indent string) string {
	return indent + "# checks: kurulumdan sonra hazır sayılmadan önce çalışan denetim. tools/list sonucundan veri DEĞİŞTİRMEYEN bir aracı yaz:\n" +
		indent + "# checks:\n" + indent + "#   - tool: <yazmayan_bir_arac>\n" + indent + "#     expect: ok\n"
}

func (s *Service) mcpScaffold(ctx context.Context, meta scaffoldMeta, from string) (map[string][]byte, error) {
	id := mcpCapabilityID(meta.Short)
	switch {
	case from == "":
		return map[string][]byte{ManifestFileName: []byte(mcpStdioManifest(meta, id, "npx", []string{"-y", "KENDI-MCP-PAKETINIZ@1.0.0"}))}, nil
	case strings.HasPrefix(from, "https://") || strings.HasPrefix(from, "http://"):
		if err := checkConnectorURL(from); err != nil || strings.ContainsAny(from, " \t\r\n\"'") {
			return nil, fmt.Errorf("%w: from geçerli bir http(s) adresi olmalı (kullanıcı bilgisi içeremez)", ErrBadParameter)
		}
		parsed, _ := url.Parse(from)
		return map[string][]byte{ManifestFileName: []byte(mcpHTTPManifest(meta, id, from, parsed.Hostname()))}, nil
	case isServerJSONPath(from):
		return s.serverJSONScaffold(ctx, meta, from)
	}
	argv, err := splitCommandLine(from)
	if err != nil || len(argv) == 0 {
		return nil, fmt.Errorf("%w: from geçerli bir komut satırı olmalı", ErrBadParameter)
	}
	return map[string][]byte{ManifestFileName: []byte(mcpStdioManifest(meta, id, argv[0], argv[1:]))}, nil
}

// isServerJSONPath from değerinin bir server.json dosya yolu olup olmadığını söyler: boşluksuz ve .json ile biten tek parça. Başka her şey (mutlak yollu komutlar dahil) komut satırıdır.
func isServerJSONPath(from string) bool {
	return !strings.ContainsAny(from, " \t") && strings.HasSuffix(strings.ToLower(from), ".json")
}

func jsonList(items []string) string {
	if items == nil {
		items = []string{}
	}
	encoded, _ := json.Marshal(items)
	return string(encoded)
}

func mcpStdioManifest(m scaffoldMeta, id, command string, args []string) string {
	var b strings.Builder
	b.WriteString(m.header("MCP bağlayıcı", "mcp", "terminal"))
	b.WriteString("\npermissions:\n  # Çalıştırılan komut TAM olarak (ad ya da yol) listelenir; kullanıcı onay ekranında görür.\n  exec: [" + yq(command) + "]\n\nprovides:\n")
	b.WriteString("  # Yetenek kimliği bağlayıcı takma adıdır: araçlar " + id + "__<araç> adıyla görünür.\n  - type: mcp\n    id: " + id + "\n    transport: stdio\n    command: " + yq(command) + "\n    args: " + jsonList(args) + "\n")
	b.WriteString("    # on_demand: araçlar connector_search ile bulunur ve connector_call ile çağrılır (araç listesi şişmez).\n    expose: on_demand\n")
	b.WriteString("    tools:\n      allow: [\"*\"]\n      # Veri DEĞİŞTİREN araçları (ör. create_*, delete_*) yaz: kullanıcı onaylamadan çalışmazlar.\n      writes: []\n")
	b.WriteString(checksPlaceholder("    "))
	return b.String()
}

func mcpHTTPManifest(m scaffoldMeta, id, address, host string) string {
	var b strings.Builder
	b.WriteString(m.header("MCP bağlayıcı", "mcp", "cloud"))
	b.WriteString("\npermissions:\n  network: [" + yq(host) + "]\n\nprovides:\n")
	b.WriteString("  - type: mcp\n    id: " + id + "\n    transport: http\n    url: " + yq(address) + "\n")
	b.WriteString("    # Erişim anahtarı gerekiyorsa gizli bir parametre tanımla ve başlıkta ${AD} ile ver (anahtar adrese yazılmaz).\n    expose: on_demand\n")
	b.WriteString("    tools:\n      allow: [\"*\"]\n      writes: []\n")
	b.WriteString(checksPlaceholder("    "))
	return b.String()
}

// serverJSONScaffold yerel bir kökteki server.json'u M3.3 eşleyicisiyle (tüm sertleştirmesiyle) bir yerel pakete çevirir.
func (s *Service) serverJSONScaffold(ctx context.Context, meta scaffoldMeta, path string) (map[string][]byte, error) {
	data, err := s.readAuthoringFile(ctx, path)
	if err != nil {
		return nil, err
	}
	server := serverOf(json.RawMessage(data))
	if server == nil || server.str("name") == "" {
		return nil, fmt.Errorf("%w: server.json okunamadı (JSON bir sunucu nesnesi olmalı)", ErrBadParameter)
	}
	mapped := mapMCPServer(server)
	if mapped.pkg == nil {
		return nil, fmt.Errorf("%w: server.json eşlenemedi: %s", ErrBadParameter, mapped.reason)
	}
	pkg := mapped.pkg
	pkg.Name, pkg.Title, pkg.Publisher, pkg.Tags = meta.Name, meta.Title, meta.Publisher, []string{"mcp"}
	pkg.Description = meta.Description
	if _, err = ParseVersion(pkg.Version); err != nil {
		pkg.Version = "0.1.0"
	}
	manifest, err := orderedManifestYAML(pkg)
	if err != nil {
		return nil, err
	}
	text := "# " + meta.Title + ": server.json'dan türetilen AgentShell MCP paketi (M3.3 eşleyicisi: sıkı kimlik denetimi, çalışma argümanı yok).\n" +
		"# Sunucunun araç listesi bilinmediği için tools.writes [\"*\"] gelir: her araç çağrısı onay ister; yazmayan araçları bilince daralt.\n" + string(manifest)
	text = insertAfterExpose(text, checksPlaceholder)
	return map[string][]byte{ManifestFileName: []byte(text)}, nil
}

var exposeLine = regexp.MustCompile(`(?m)^(\s*)expose: on_demand\n`)

// insertAfterExpose "expose: on_demand" satırından sonra, aynı girintiyle bir yorum bloğu ekler.
func insertAfterExpose(text string, block func(indent string) string) string {
	return exposeLine.ReplaceAllStringFunc(text, func(line string) string {
		indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
		return line + block(indent)
	})
}

// splitCommandLine bir komut satırını tek ve çift tırnağı gözeterek öğelere ayırır (kabuk yorumlamaz: $, ` ve ; sıradan karakterdir).
func splitCommandLine(text string) ([]string, error) {
	var args []string
	var current strings.Builder
	var quote rune
	started := false
	for _, r := range text {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				current.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote, started = r, true
		case r == ' ' || r == '\t':
			if started || current.Len() > 0 {
				args = append(args, current.String())
				current.Reset()
				started = false
			}
		case r < 0x20 || r == 0x7f:
			return nil, errors.New("denetim karakteri")
		default:
			current.WriteRune(r)
		}
	}
	if quote != 0 {
		return nil, errors.New("kapanmamış tırnak")
	}
	if started || current.Len() > 0 {
		args = append(args, current.String())
	}
	return args, nil
}

var (
	topLevelOrder   = []string{"apiVersion", "kind", "name", "version", "title", "description", "publisher", "tags", "icon", "parameters", "requires", "permissions", "provides"}
	capabilityOrder = []string{"type", "id", "transport", "command", "args", "url", "headers", "env", "expose", "tools", "checks"}
)

// orderedManifestYAML bir paketi okunaklı alan sırasıyla (şemadaki sıra) YAML'a yazar: yamlOf haritadan ürettiği için alanları alfabetik sıralar.
func orderedManifestYAML(pkg *Package) ([]byte, error) {
	encoded, err := json.Marshal(pkg)
	if err != nil {
		return nil, err
	}
	var generic map[string]any
	if err = json.Unmarshal(encoded, &generic); err != nil {
		return nil, err
	}
	if provides, ok := generic["provides"].([]any); ok {
		for i, item := range provides {
			if capability, isMap := item.(map[string]any); isMap {
				provides[i] = orderedNode(capability, capabilityOrder)
			}
		}
	}
	root := orderedNode(generic, topLevelOrder)
	return yaml.Marshal(root)
}

// orderedNode bir haritayı verilen anahtar sırasıyla (kalanlar alfabetik sonda) bir YAML düğümüne çevirir.
func orderedNode(values map[string]any, order []string) *yaml.Node {
	node := &yaml.Node{Kind: yaml.MappingNode}
	seen := map[string]bool{}
	add := func(key string) {
		value, ok := values[key]
		if !ok || seen[key] {
			return
		}
		seen[key] = true
		keyNode := &yaml.Node{Kind: yaml.ScalarNode, Value: key}
		valueNode := &yaml.Node{}
		if existing, isNode := value.(*yaml.Node); isNode {
			valueNode = existing
		} else if err := valueNode.Encode(value); err != nil {
			valueNode = &yaml.Node{Kind: yaml.ScalarNode, Value: fmt.Sprint(value)}
		}
		node.Content = append(node.Content, keyNode, valueNode)
	}
	for _, key := range order {
		add(key)
	}
	rest := make([]string, 0, len(values))
	for key := range values {
		if !seen[key] {
			rest = append(rest, key)
		}
	}
	sort.Strings(rest)
	for _, key := range rest {
		add(key)
	}
	return node
}
