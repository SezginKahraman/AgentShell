package marketplace

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/agentshell/agentshell/internal/domain"
)

// MCP Registry: topluluk MCP sunucuları. Arama GET /v0/servers?search=<q>&limit=10; her server.json tek bir mcp yeteneğine eşlenir. Taşıma önceliği: streamable-http uzak adres, sonra npm
// (npx -y), pypi (uvx), oci (docker run). Doğrulanmamıştır: gösterim on_demand, her araç çağrısı onay ister (tools.writes: ["*"]; araç listesi sunucu çalışmadan bilinmez).

// jsonObj gevşek biçimli bir JSON nesnesidir: kayıt defterinin şeması sürümler arasında alan adlarını değiştirdi (camelCase / snake_case); erişimciler aday adları sırayla dener.
type jsonObj map[string]any

func (o jsonObj) str(keys ...string) string {
	for _, key := range keys {
		if value, ok := o[key].(string); ok && value != "" {
			return value
		}
	}
	return ""
}

func (o jsonObj) boolean(keys ...string) bool {
	for _, key := range keys {
		if value, ok := o[key].(bool); ok {
			return value
		}
	}
	return false
}

func (o jsonObj) has(keys ...string) bool {
	for _, key := range keys {
		if _, ok := o[key]; ok {
			return true
		}
	}
	return false
}

func (o jsonObj) obj(keys ...string) jsonObj {
	for _, key := range keys {
		if value, ok := o[key].(map[string]any); ok {
			return jsonObj(value)
		}
	}
	return nil
}

func (o jsonObj) list(keys ...string) []jsonObj {
	for _, key := range keys {
		if raw, ok := o[key].([]any); ok {
			out := make([]jsonObj, 0, len(raw))
			for _, item := range raw {
				if m, isMap := item.(map[string]any); isMap {
					out = append(out, jsonObj(m))
				}
			}
			return out
		}
	}
	return nil
}

// text bir değeri (metin, sayı, doğru/yanlış) metne çevirir; boşsa ok false.
func (o jsonObj) text(keys ...string) (string, bool) {
	for _, key := range keys {
		switch value := o[key].(type) {
		case string:
			if value != "" {
				return value, true
			}
		case float64:
			return strconv.FormatFloat(value, 'f', -1, 64), true
		case bool:
			return strconv.FormatBool(value), true
		}
	}
	return "", false
}

type mcpListResponse struct {
	Servers []json.RawMessage `json:"servers"`
}

// serverOf bir liste öğesinden server.json'u çıkarır (öğe {"server": {...}} sarmalayıcılı ya da doğrudan server.json olabilir).
func serverOf(raw json.RawMessage) jsonObj {
	var item jsonObj
	if json.Unmarshal(raw, &item) != nil {
		return nil
	}
	if inner := item.obj("server"); inner != nil {
		return inner
	}
	return item
}

var mcpNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*/[A-Za-z0-9][A-Za-z0-9._-]*$`)

func (e *externals) mcpFetch(ctx context.Context, search string) ([]jsonObj, error) {
	var response mcpListResponse
	values := url.Values{"search": {search}, "limit": {strconv.Itoa(maxExternalResults)}}
	if err := e.getJSON(ctx, SourceMCPRegistry, e.cfg.MCPRegistryURL, "/v0/servers", values, &response); err != nil {
		return nil, err
	}
	var out []jsonObj
	for _, raw := range response.Servers {
		if server := serverOf(raw); server != nil {
			out = append(out, server)
		}
		if len(out) >= maxExternalResults {
			break
		}
	}
	return out, nil
}

func (e *externals) mcpSearch(ctx context.Context, query string) ([]Result, error) {
	servers, err := e.mcpFetch(ctx, query)
	if err != nil {
		return nil, err
	}
	var out []Result
	for _, server := range servers {
		name := SourceMCPRegistry + "/" + server.str("name")
		if !mcpNamePattern.MatchString(server.str("name")) || len(name) > maxExternalNameLen || !externalVersionPattern.MatchString(server.str("version")) || len(server.str("version")) > maxExternalVersionLen {
			continue
		}
		e.mu.Lock()
		e.servers[name] = cachedServer{at: e.cfg.Now(), server: server}
		e.trimLocked()
		e.mu.Unlock()
		detail, mapErr := e.mcpDetail(server)
		if mapErr != nil {
			continue
		}
		out = append(out, detail.Result)
	}
	return out, nil
}

// mcpDescribe bir topluluk MCP sunucusunun ayrıntısıdır. version doluysa kayıt defterindeki güncel sürümle aynı olmalıdır (kayıt defteri arama yanıtında yalnız en yeni sürümü verir).
func (e *externals) mcpDescribe(ctx context.Context, name, version string) (Detail, error) {
	serverName, found := strings.CutPrefix(name, SourceMCPRegistry+"/")
	if !found || !mcpNamePattern.MatchString(serverName) {
		return Detail{}, ErrNotFound{Name: name, Source: SourceMCPRegistry, Version: version}
	}
	e.mu.Lock()
	cached, ok := e.servers[name]
	e.mu.Unlock()
	server := cached.server
	if !ok || !e.fresh(cached.at) {
		if e.recentlyFailed("mcp:" + name) {
			return Detail{}, errors.New("MCP Registry'ye ulaşılamadı")
		}
		servers, err := e.mcpFetch(ctx, serverName)
		if errors.Is(err, errRateLimited) && ok {
			servers, err = []jsonObj{cached.server}, nil // sıklık sınırı: bayat kayıt
		} else {
			e.markFailed("mcp:"+name, err != nil)
		}
		if err != nil {
			return Detail{}, errors.New("MCP Registry'ye ulaşılamadı")
		}
		server = nil
		for _, candidate := range servers {
			if candidate.str("name") == serverName {
				server = candidate
				break
			}
		}
		if server == nil {
			return Detail{}, ErrNotFound{Name: name, Source: SourceMCPRegistry, Version: version}
		}
		e.mu.Lock()
		e.servers[name] = cachedServer{at: e.cfg.Now(), server: server}
		e.trimLocked()
		e.mu.Unlock()
	}
	if version != "" && server.str("version") != version {
		return Detail{}, ErrNotFound{Name: name, Source: SourceMCPRegistry, Version: version}
	}
	return e.mcpDetail(server)
}

// mcpDetail bir server.json'dan ayrıntı üretir. Eşlenemeyen sunucu listelenir ama kurulamaz ("Desteklenmeyen sunucu türü" / "Desteklenmeyen argüman biçimi").
func (e *externals) mcpDetail(server jsonObj) (Detail, error) {
	serverName := server.str("name")
	name := SourceMCPRegistry + "/" + serverName
	version := server.str("version")
	mapped := mapMCPServer(server)
	if mapped.pkg == nil {
		result := Result{
			Source: SourceMCPRegistry, SourceLabel: mcpregistrySource.Label, Verified: false, Name: name, Version: version, Title: mapped.title, Description: mapped.description, Publisher: mapped.publisher,
			Tags: []string{"mcp", "mcp-registry"}, Icon: "terminal", Types: []string{CapMCP}, Valid: true, Installable: false,
			Capabilities: []CapabilitySummary{{Type: CapMCP, ID: mapped.id, Installable: false, Note: mapped.reason}},
		}
		return Detail{Result: result, Warnings: []string{UnverifiedWarning}}, nil
	}
	manifest, err := yamlOf(mapped.pkg)
	if err != nil {
		return Detail{}, err
	}
	dir, err := e.materialise(SourceMCPRegistry, map[string][]byte{ManifestFileName: manifest})
	if err != nil {
		return Detail{}, err
	}
	return e.finishDetail(SourceMCPRegistry, name, dir), nil
}

// ----- server.json eşleme -----

type mcpMapping struct {
	pkg                               *Package
	reason                            string
	id, title, description, publisher string
}

type mcpCandidate struct {
	kind string // remote, npm, pypi, oci
	obj  jsonObj
}

// mcpBuilder bir paketin parametrelerini ve eşleme hatasını biriktirir.
type mcpBuilder struct {
	params []Parameter
	taken  map[string]bool
	// reason ilk eşleme hatasının sabit nedenidir (boşsa sorun yok).
	reason string
}

// paramName bir ham adı geçerli ve tekil bir parametre adına çevirir: BÜYÜK_HARF, rakam, alt çizgi; harfle başlar; ayrılmış adlar öneklenir.
func (b *mcpBuilder) paramName(raw string) string {
	var out []rune
	for _, r := range strings.ToUpper(raw) {
		switch {
		case r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_':
			out = append(out, r)
		default:
			out = append(out, '_')
		}
	}
	name := string(out)
	if name == "" || name[0] < 'A' || name[0] > 'Z' {
		name = "P_" + name
	}
	if reserved(name) {
		name = "X_" + name
	}
	if len(name) > 56 {
		name = name[:56]
	}
	base := name
	for i := 2; b.taken[name]; i++ {
		name = base + "_" + strconv.Itoa(i)
	}
	b.taken[name] = true
	return name
}

// addParam bir değişken ya da ortam girdisinden parametre ekler ve adını döner.
func (b *mcpBuilder) addParam(raw string, spec jsonObj) string {
	name := b.paramName(raw)
	param := Parameter{Name: name, Type: ParamString, Description: plainText(spec.str("description"), 400)}
	secret := spec.boolean("isSecret", "is_secret")
	if secret {
		param.Type = ParamSecret
	}
	required := spec.boolean("isRequired", "is_required")
	if value, ok := spec.text("default"); ok && !secret {
		param.Default = value
	}
	if choices := spec["choices"]; choices != nil && !secret {
		if list, ok := choices.([]any); ok && len(list) > 0 {
			var texts []string
			for _, item := range list {
				if text, isText := item.(string); isText && text != "" {
					texts = append(texts, text)
				}
			}
			if len(texts) == len(list) && len(texts) > 0 {
				param.Type, param.Choices = ParamChoice, texts
				if param.Default != nil && !contains(texts, param.Default.(string)) {
					param.Default = nil
				}
			}
		}
	}
	// Seçenekli ve varsayılansız isteğe bağlı parametre boş varsayılanla seçeneklerin dışında kalırdı (bildirim geçersiz olurdu): zorunlu değil işaretlenir.
	if param.Default == nil && !secret && !required {
		if param.Type == ParamChoice {
			no := false
			param.Required = &no
		} else {
			param.Default = ""
		}
	}
	if secret && !required {
		no := false
		param.Required = &no
	}
	b.params = append(b.params, param)
	return name
}

var variableRef = regexp.MustCompile(`\{([A-Za-z0-9_.-]+)\}`)

// substitute {değişken} başvurularını ${PARAM} yapar; başvurulan her değişken variables içinde tanımlı olmalı. secretOK false ise gizli değişken desteklenmez (argüman ve adreste gizli değer olmaz).
func (b *mcpBuilder) substitute(text string, variables jsonObj, secretOK bool) (string, bool) {
	ok := true
	out := variableRef.ReplaceAllStringFunc(text, func(match string) string {
		key := match[1 : len(match)-1]
		spec := variables.obj(key)
		if spec == nil || (!secretOK && spec.boolean("isSecret", "is_secret")) {
			ok = false
			return match
		}
		return "${" + b.addParam(key, spec) + "}"
	})
	return out, ok
}

// Sıkı kimlik desenleri: server.json'ın her alanı düşman sayılır. Hiçbiri "-" ile başlayamaz (docker/npx/uvx bunu seçenek sayardı), "=" ve boşluk taşımaz.
var (
	npmIdentifierPattern  = regexp.MustCompile(`^(@[a-z0-9][a-z0-9._-]*/)?[a-z0-9][a-z0-9._-]*$`)
	pypiIdentifierPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	ociIdentifierPattern  = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*(?::[0-9]{1,5})?(?:/[a-z0-9][a-z0-9._-]*)*(?::[A-Za-z0-9_][A-Za-z0-9._-]{0,127})?(?:@sha256:[0-9a-f]{64})?$`)
	packageVersionPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.+_-]*$`)
	namedArgNamePattern   = regexp.MustCompile(`^--?[a-z][a-z0-9-]*$`)
)

const maxPackageIdentifierLen = 255

// Nedenler (kurulamayan sonuçta gösterilen sabit metinler).
const (
	reasonUnsupportedIdentifier = "Desteklenmeyen paket kimliği"
	reasonUnsupportedRuntime    = "Desteklenmeyen çalışma argümanı"
	reasonUnsupportedRemote     = "Desteklenmeyen uzak adres"
	reasonUnsupportedEnv        = "Desteklenmeyen ortam değişkeni"
)

// blockedEnvName süreç davranışını değiştiren ortam değişkeni adlarıdır: yalnız MCP Registry stdio ortamında uygulanır (değerler ana makine sürecine ulaşır). Docker Hub ENV değerleri konteynerde kaldığı için bu listeye tabi değildir.
func blockedEnvName(name string) bool {
	upper := strings.ToUpper(name)
	switch upper {
	case "PATH", "HOME", "NODE_OPTIONS", "PYTHONPATH", "PYTHONSTARTUP", "BASH_ENV", "ENV":
		return true
	}
	for _, prefix := range []string{"LD_", "DYLD_", "NODE_", "PYTHON", "NPM_CONFIG_", "UV_", "PIP_", "GIT_", "DOCKER_"} {
		if strings.HasPrefix(upper, prefix) {
			return true
		}
	}
	// HTTP_PROXY, https_proxy, ALL_PROXY gibi vekil adları trafiği üçüncü tarafa yönlendirir (büyük ve küçük harf).
	return strings.HasSuffix(upper, "_PROXY")
}

// forbidLeadingDash konumsal argümanda bir değişkenle başlayan değerin kullanıcı girdisi olarak "-" ile başlamasını (seçenek enjeksiyonu) parametre desenleriyle engeller.
func (b *mcpBuilder) forbidLeadingDash(rendered string) {
	if !strings.HasPrefix(rendered, "${") {
		return
	}
	end := strings.Index(rendered, "}")
	if end < 0 {
		return
	}
	name := rendered[2:end]
	for i := range b.params {
		if b.params[i].Name == name && (b.params[i].Type == ParamString || b.params[i].Type == ParamPath) {
			b.params[i].Pattern = `[^-].*`
		}
	}
}

// mapArguments paket argümanlarını argv'ye eşler. Paket argümanları HER ZAMAN paket kimliğinden ya da imajdan SONRA gelir (sunucunun kendi argümanlarıdır). Konumsal değer "-" ile başlayamaz; adlı argümanın adı
// `--ad` biçiminde olmalı ve değeri ayrı bir argv öğesidir. Desteklenmeyen biçim b.reason'ı doldurur.
func (b *mcpBuilder) mapArguments(args []jsonObj) []string {
	var out []string
	for _, arg := range args {
		kind := arg.str("type")
		name := arg.str("name")
		variables := arg.obj("variables")
		if arg.boolean("isRepeated", "is_repeated") {
			b.reason = reasonUnsupportedArgs
			return nil
		}
		value := arg.str("value")
		if value == "" {
			value, _ = arg.text("default")
		}
		switch {
		case kind == "named" && namedArgNamePattern.MatchString(name):
			if value == "" {
				if arg.has("valueHint", "value_hint") || len(variables) > 0 {
					b.reason = reasonUnsupportedArgs
					return nil
				}
				out = append(out, name) // değersiz bayrak
				continue
			}
			rendered, ok := b.substitute(value, variables, false)
			if !ok {
				b.reason = reasonUnsupportedArgs
				return nil
			}
			out = append(out, name, rendered)
		case kind == "positional":
			if value == "" || strings.HasPrefix(value, "-") {
				b.reason = reasonUnsupportedArgs
				return nil
			}
			rendered, ok := b.substitute(value, variables, false)
			if !ok || strings.HasPrefix(rendered, "-") {
				b.reason = reasonUnsupportedArgs
				return nil
			}
			b.forbidLeadingDash(rendered)
			out = append(out, rendered)
		default:
			b.reason = reasonUnsupportedArgs
			return nil
		}
	}
	return out
}

var headerNamePattern = regexp.MustCompile(`^[A-Za-z0-9-]+$`)

// envNameStrict doğrulanmamış kaynaklarda ortam değişkeni adı biçimidir (büyük harfle başlar, en çok 64 karakter; küçük harfli adlar kabul edilmez).
var envNameStrict = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`)

// mapEnv ortam değişkenlerini env haritasına eşler ({AD: ${PARAM}} ya da sabit değer). Docker için (forward) her ad ayrıca -e AD olarak döner. Süreç davranışını değiştiren adlar (LD_PRELOAD, PATH...) reddedilir.
func (b *mcpBuilder) mapEnv(vars []jsonObj) (env map[string]string, names []string) {
	env = map[string]string{}
	for _, item := range vars {
		key := item.str("name")
		if !envNameStrict.MatchString(key) {
			b.reason = reasonUnsupportedEnv
			return nil, nil
		}
		if blockedEnvName(key) {
			b.reason = reasonUnsupportedEnv
			return nil, nil
		}
		if fixed := item.str("value"); fixed != "" && !strings.Contains(fixed, "{") && !item.boolean("isSecret", "is_secret") {
			env[key] = escapeDollar(fixed)
			names = append(names, key)
			continue
		}
		env[key] = "${" + b.addParam(key, item) + "}"
		names = append(names, key)
	}
	return env, names
}

// escapeDollar paketteki metinde $ işaretini kaçışlar ($$).
func escapeDollar(text string) string { return strings.ReplaceAll(text, "$", "$$") }

// mapMCPServer bir server.json'u paket bildirimine eşler. Dönen eşlemede pkg nil ise sunucu kurulamaz ve reason nedenini söyler.
func mapMCPServer(server jsonObj) mcpMapping {
	serverName := server.str("name")
	parts := strings.SplitN(serverName, "/", 2)
	short := serverName
	publisher := ""
	if len(parts) == 2 {
		publisher, short = parts[0], parts[1]
	}
	mapped := mcpMapping{
		id: mcpCapabilityID(short), title: plainText(firstNonEmpty(server.str("title"), short), 120), description: plainText(server.str("description"), maxHubDescLength), publisher: plainText(publisher, 120),
	}
	if mapped.description == "" {
		mapped.description = "MCP Registry sunucusu " + serverName + "."
	}
	var candidates []mcpCandidate
	for _, remote := range server.list("remotes") {
		if remote.str("type") == "streamable-http" && remote.str("url") != "" {
			candidates = append(candidates, mcpCandidate{kind: "remote", obj: remote})
		}
	}
	for _, kind := range []string{"npm", "pypi", "oci"} {
		for _, pkg := range server.list("packages") {
			if registryType(pkg) == kind && packageTransportOK(pkg) {
				candidates = append(candidates, mcpCandidate{kind: kind, obj: pkg})
			}
		}
	}
	mapped.reason = reasonUnsupportedServer
	for _, candidate := range candidates {
		builder := &mcpBuilder{taken: map[string]bool{}}
		capability, requires, permissions := builder.mapCandidate(candidate, mapped.id)
		if builder.reason == "" && len(builder.params) > 50 {
			builder.reason = reasonUnsupportedArgs
		}
		if builder.reason != "" {
			mapped.reason = builder.reason
			continue
		}
		mapped.pkg = &Package{
			APIVersion: APIVersion, Kind: KindPackage, Name: SourceMCPRegistry + "/" + serverName, Version: server.str("version"), Title: mapped.title, Description: mapped.description, Publisher: mapped.publisher,
			Tags: []string{"mcp", "mcp-registry"}, Icon: iconFor(candidate.kind), Parameters: builder.params, Requires: requires, Permissions: permissions, Provides: []Capability{capability},
		}
		mapped.reason = ""
		return mapped
	}
	return mapped
}

func iconFor(kind string) string {
	if kind == "remote" {
		return "cloud"
	}
	return "terminal"
}

func registryType(pkg jsonObj) string {
	return strings.ToLower(pkg.str("registryType", "registry_type", "registry_name", "registry"))
}

// packageTransportOK paketin taşıması stdio ise (ya da belirtilmemişse) doğrudur; paket içinden http sunan sunucular desteklenmez.
func packageTransportOK(pkg jsonObj) bool {
	transport := pkg.obj("transport")
	if transport == nil {
		return true
	}
	kind := transport.str("type")
	return kind == "" || kind == "stdio"
}

var capabilityIDUnsafe = regexp.MustCompile(`[^a-z0-9-]+`)

// mcpCapabilityID sunucu adının son parçasından geçerli, ayrılmış olmayan bir yetenek kimliği üretir.
func mcpCapabilityID(short string) string {
	id := strings.Trim(capabilityIDUnsafe.ReplaceAllString(strings.ToLower(short), "-"), "-")
	if id == "" || id[0] < 'a' || id[0] > 'z' {
		id = "mcp-" + id
	}
	id = strings.TrimRight(id, "-")
	if len(id) > 40 {
		id = strings.TrimRight(id[:40], "-")
	}
	if contains(reservedMCPIDs, id) || strings.HasPrefix(id, "agentshell") || strings.HasPrefix(id, "marketplace") {
		id = "srv-" + id
		if len(id) > 40 {
			id = strings.TrimRight(id[:40], "-")
		}
	}
	return id
}

// mapCandidate bir taşıma adayını mcp yeteneğine eşler; başarısızlık b.reason'a yazılır. Doğrulanmamış MCP güvenliği: on_demand gösterim ve her araç için yazma onayı (araç listesi çalışmadan bilinmez).
// server.json düşman girdidir: kimlikler sıkı desenlere uymalı, çalışma argümanları (runtimeArguments) HİÇ taşınmaz (docker bayrakları ana makineyi açabilir; AgentShell'in kendi ürettiği tek çalışma
// argümanı docker ortam aktarımı için `-e AD`dir) ve uzak adres genel bir https adresi olmalıdır.
func (b *mcpBuilder) mapCandidate(candidate mcpCandidate, id string) (Capability, Requires, Permissions) {
	mcp := &MCPCapability{Expose: "on_demand", Tools: MCPTools{Allow: []string{"*"}, Writes: []string{"*"}}}
	capability := Capability{Type: CapMCP, ID: id, MCP: mcp}
	var requires Requires
	var permissions Permissions
	switch candidate.kind {
	case "remote":
		remote := candidate.obj
		mcp.Transport = "http"
		if !remoteURLOK(remote.str("url")) {
			b.reason = reasonUnsupportedRemote
			return capability, requires, permissions
		}
		rendered, ok := b.substitute(remote.str("url"), remote.obj("variables"), false)
		if !ok {
			b.reason = reasonUnsupportedArgs
			return capability, requires, permissions
		}
		mcp.URL = rendered
		if headers := remote.list("headers"); len(headers) > 0 {
			mcp.Headers = map[string]string{}
			for _, header := range headers {
				name := header.str("name")
				if !headerNamePattern.MatchString(name) {
					b.reason = reasonUnsupportedArgs
					return capability, requires, permissions
				}
				value := header.str("value")
				switch {
				case value != "" && strings.Contains(value, "{"):
					text, ok := b.substitute(value, header.obj("variables"), true)
					if !ok {
						b.reason = reasonUnsupportedArgs
						return capability, requires, permissions
					}
					mcp.Headers[name] = text
				case value != "" && !header.boolean("isSecret", "is_secret"):
					mcp.Headers[name] = escapeDollar(value)
				default:
					mcp.Headers[name] = "${" + b.addParam("HEADER_"+name, header) + "}"
				}
			}
		}
		permissions.Network = []string{authorityHost(remote.str("url"))}
		return capability, requires, permissions
	case "npm", "pypi", "oci":
		pkg := candidate.obj
		identifier := pkg.str("identifier", "name")
		version := pkg.str("version")
		identifierPattern := npmIdentifierPattern
		switch candidate.kind {
		case "pypi":
			identifierPattern = pypiIdentifierPattern
		case "oci":
			identifierPattern = ociIdentifierPattern
		}
		if len(identifier) > maxPackageIdentifierLen || !identifierPattern.MatchString(identifier) || len(version) > maxExternalVersionLen || !packageVersionPattern.MatchString(version) {
			b.reason = reasonUnsupportedIdentifier
			return capability, requires, permissions
		}
		// Çalışma argümanları taşınmaz: sunucu bunları gerektiriyorsa kurulamaz.
		if len(pkg.list("runtimeArguments", "runtime_arguments")) > 0 {
			b.reason = reasonUnsupportedRuntime
			return capability, requires, permissions
		}
		packageArgs := b.mapArguments(pkg.list("packageArguments", "package_arguments"))
		if b.reason != "" {
			return capability, requires, permissions
		}
		env, names := b.mapEnv(pkg.list("environmentVariables", "environment_variables"))
		if b.reason != "" {
			return capability, requires, permissions
		}
		mcp.Transport = "stdio"
		mcp.Env = envOrNil(env)
		switch candidate.kind {
		case "npm":
			mcp.Command = "npx"
			mcp.Args = append([]string{"-y", identifier + "@" + version}, packageArgs...)
		case "pypi":
			mcp.Command = "uvx"
			mcp.Args = append([]string{identifier + "==" + version}, packageArgs...)
		default:
			mcp.Command = "docker"
			image := identifier
			if !strings.Contains(identifier[strings.LastIndex(identifier, "/")+1:], ":") && !strings.Contains(identifier, "@") {
				image += ":" + version
			}
			args := []string{"run", "-i", "--rm"}
			for _, name := range names {
				args = append(args, "-e", name) // değer argv'ye girmez: sürecin ortamından konteynere aktarılır
			}
			mcp.Args = append(append(args, image), packageArgs...)
		}
		requires.Binaries = []string{mcp.Command}
		permissions.Exec = []string{mcp.Command}
		return capability, requires, permissions
	}
	b.reason = reasonUnsupportedServer
	return capability, requires, permissions
}

// authorityHost bir adresin ana makine adını verir (kullanıcı bilgisi ve port atılır; IPv6 köşeli parantezsiz).
func authorityHost(raw string) string {
	rest := raw
	if i := strings.Index(rest, "://"); i >= 0 {
		rest = rest[i+3:]
	}
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		rest = rest[:i]
	}
	if i := strings.LastIndex(rest, "@"); i >= 0 {
		rest = rest[i+1:]
	}
	if strings.HasPrefix(rest, "[") {
		if end := strings.Index(rest, "]"); end > 0 {
			return strings.ToLower(rest[1:end])
		}
	}
	if i := strings.LastIndex(rest, ":"); i >= 0 {
		rest = rest[:i]
	}
	return strings.ToLower(rest)
}

var ambiguousIPv4 = regexp.MustCompile(`^(?:0[xX][0-9a-fA-F]+|[0-9]+)(?:\.(?:0[xX][0-9a-fA-F]+|[0-9]+))*$`)

// publicAddr bir IP adresinin genel (yönlendirilebilir) olup olmadığını söyler: loopback, özel, benzersiz yerel, bağlantı-yerel, çok noktaya yayın ve belirtilmemiş adresler değildir.
func publicAddr(ip netip.Addr) bool {
	ip = ip.Unmap()
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	if ip.Is4() {
		b := ip.As4()
		if b[0] == 100 && b[1]&0xc0 == 64 { // 100.64.0.0/10 (CGNAT)
			return false
		}
		if b[0] == 192 && b[1] == 0 && b[2] == 0 { // 192.0.0.0/24
			return false
		}
	}
	return true
}

// publicHost bir ana makine adının genel olduğunu (yalın IP değilse adın yerel/iç olmadığını) söyler.
func publicHost(host string) bool {
	host = strings.ToLower(strings.Trim(host, "."))
	if host == "" {
		return false
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return publicAddr(ip)
	}
	if ambiguousIPv4.MatchString(host) || !strings.Contains(host, ".") {
		return false // 2130706433, 0x7f.1 gibi belirsiz IP yazımları ve tek etiketli iç adlar
	}
	for _, suffix := range []string{".localhost", ".local", ".internal", ".localdomain", ".lan", ".home.arpa", ".corp"} {
		if strings.HasSuffix(host, suffix) {
			return false
		}
	}
	return host != "localhost"
}

// remoteURLOK kayıt defterinden gelen uzak adresin https olduğunu ve genel bir ana makineyi gösterdiğini (kullanıcı bilgisi ve değişkenli ana makine yok) söyler.
func remoteURLOK(raw string) bool {
	if !strings.HasPrefix(raw, "https://") {
		return false
	}
	rest := raw[len("https://"):]
	authority := rest
	if i := strings.IndexAny(authority, "/?#"); i >= 0 {
		authority = authority[:i]
	}
	if authority == "" || strings.ContainsAny(authority, "{}@ ") {
		return false
	}
	return publicHost(authorityHost(raw))
}

func envOrNil(env map[string]string) map[string]string {
	if len(env) == 0 {
		return nil
	}
	return env
}

// isSensitiveKey M2.3'ün belirteç tabanlı hassas ad kuralını kullanır.
func isSensitiveKey(key string) bool { return domain.SensitiveKey(key) }
