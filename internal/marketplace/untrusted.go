package marketplace

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/agentshell/agentshell/internal/domain"
)

// Doğrulanmamış kaynakların (Docker Hub, MCP Registry) metinleri üçüncü tarafındır ve düşman sayılır (prompt enjeksiyonu): panel bunları düz metin olarak gösterir (çift yönlü ve denetim karakterleri
// atılmış), ajanlar ise HİÇ görmez. Ajan görünümünde açıklama, başlık, yayıncı ve parametre açıklamaları yerine sabit bir metin vardır.

// UntrustedDescription doğrulanmamış bir paketin ajanlara verilen sabit açıklamasıdır.
const UntrustedDescription = "Doğrulanmamış kaynak; açıklama gösterilmiyor."

// UntrustedProblem doğrulanmamış bir paketin ajanlara verilen sabit doğrulama sorunu iletisidir (ayrıntı panelde).
const UntrustedProblem = "Paket bildirimi geçersiz; ayrıntı panelde."

// AgentView doğrulanmamış bir sonucun ajan görünümüdür: üçüncü taraf metni yok. Doğrulanmış sonuç değişmez.
func (r Result) AgentView() Result {
	if r.Verified {
		return r
	}
	r.Description, r.Title, r.Publisher = UntrustedDescription, r.Name, ""
	// Doğrulama iletileri paketteki değerleri (varsayılan, seçenek) yansıtabilir: yalnız sabit "Desteklenmeyen ..." nedenleri ajana gider, gerisi sabit metindir.
	r.Problems = agentProblems(r.Problems)
	return r
}

// agentProblems sorun listesini ajan görünümüne indirir: yolu korur, iletiyi sabit metne çevirir (sabit "Desteklenmeyen ..." nedenleri kalır).
func agentProblems(problems []Problem) []Problem {
	if len(problems) == 0 {
		return problems
	}
	out := make([]Problem, len(problems))
	for i, problem := range problems {
		if !strings.HasPrefix(problem.Message, "Desteklenmeyen ") {
			problem.Message = UntrustedProblem
		}
		out[i] = problem
	}
	return out
}

// UntrustedReason doğrulanmamış kaynağın başarısız kurulumunda ajanlara verilen sabit nedendir (ayrıntı panelde).
const UntrustedReason = "Kurulum tamamlanamadı; ayrıntı panelde."

// AgentInstallReason doğrulanmamış kaynağın başarısız kurulum nedenini ajan görünümüne indirir: yalnız sabit nedenler ("Desteklenmeyen ...", kaynak kapalı) olduğu gibi gider, gerisi (paket değeri
// yansıtabilen doğrulama ve çalıştırma iletileri) sabit metin olur. Doğrulanmış kaynak ve başarısız olmayan kurulum değişmez.
func AgentInstallReason(source, status, reason string) string {
	if reason == "" || !IsExternalSource(source) || status != domain.InstallFailed {
		return reason
	}
	// "kurulabilir değil: <tür> <kimlik>: <not>" iletisinde yalnız sabit not korunur.
	if prefix := ErrNotInstallable.Error() + ": "; strings.HasPrefix(reason, prefix) {
		if i := strings.LastIndex(reason, ": "); i >= 0 {
			reason = reason[i+2:]
		}
	}
	if strings.HasPrefix(reason, "Desteklenmeyen ") || reason == SourceDisabledReason {
		return reason
	}
	return UntrustedReason
}

// AgentView doğrulanmamış bir ayrıntının ajan görünümüdür: üçüncü taraf metni yok. Açıklama, başlık, yayıncı ve parametre açıklamaları sabit metinle değiştirilir ya da atılır; parametreler yalnız ad, tür,
// zorunluluk ve gizlilik taşır (varsayılan, seçenek ve desen yok); MCP yeteneğinde argümanlar, ortam ve başlık DEĞERLERİ atılır, yalnız çalışma zamanı (npx, uvx, docker ya da http) ile doğrulanmış paket
// kimliği ya da ana makine kalır. Panel tam metni görmeye devam eder.
func (d Detail) AgentView() Detail {
	if d.Verified {
		return d
	}
	d.Result = d.Result.AgentView()
	if d.Manifest != nil {
		manifest := *d.Manifest
		manifest.Description, manifest.Title, manifest.Publisher = UntrustedDescription, d.Name, ""
		manifest.Parameters = make([]Parameter, len(d.Manifest.Parameters))
		for i, parameter := range d.Manifest.Parameters {
			required := parameter.IsRequired()
			manifest.Parameters[i] = Parameter{Name: parameter.Name, Type: parameter.Type, Required: &required}
		}
		manifest.Provides = make([]Capability, len(d.Manifest.Provides))
		for i, capability := range d.Manifest.Provides {
			if capability.MCP != nil {
				capability.MCP = agentMCP(capability.MCP)
			}
			manifest.Provides[i] = capability
		}
		d.Manifest = &manifest
	}
	return d
}

// agentMCP bir MCP yeteneğinin ajan görünümüdür: çalışma zamanı ve doğrulanmış paket kimliği/ana makine dışında üçüncü tarafın serbest değerleri yoktur (argümanlar, sabit ortam ve başlık değerleri).
func agentMCP(mcp *MCPCapability) *MCPCapability {
	view := &MCPCapability{Transport: mcp.Transport, Command: mcp.Command, Expose: mcp.Expose, Tools: mcp.Tools}
	if identifier := validatedIdentifier(mcp.Command, mcp.Args); identifier != "" {
		view.Args = []string{identifier}
	}
	if mcp.URL != "" {
		if host := authorityHost(mcp.URL); host != "" {
			view.URL = "https://" + host
		}
	}
	if len(mcp.Headers) > 0 {
		view.Headers = map[string]string{}
		for name := range mcp.Headers {
			view.Headers[name] = ""
		}
	}
	if len(mcp.Env) > 0 {
		view.Env = map[string]string{}
		for name := range mcp.Env {
			view.Env[name] = ""
		}
	}
	return view
}

var safeIdentifier = regexp.MustCompile(`^[A-Za-z0-9@][A-Za-z0-9@._:/+=-]{0,254}$`)

// validatedIdentifier kayıt defteri eşlemesinin ürettiği argv'den paket kimliğini (npx: kimlik@sürüm, uvx: kimlik==sürüm, docker: imaj) çıkarır; sıkı desene uymazsa boş döner. Yalnız AgentShell'in kendi
// ürettiği argv biçimini tanır (bkz. mapCandidate).
func validatedIdentifier(command string, args []string) string {
	identifier := ""
	switch command {
	case "npx":
		if len(args) >= 2 && args[0] == "-y" {
			identifier = args[1]
		}
	case "uvx":
		if len(args) >= 1 {
			identifier = args[0]
		}
	case "docker":
		i := 0
		for i < len(args) && (args[i] == "run" || args[i] == "-i" || args[i] == "--rm") {
			i++
		}
		for i+1 < len(args) && args[i] == "-e" {
			i += 2
		}
		if i < len(args) {
			identifier = args[i]
		}
	}
	if !safeIdentifier.MatchString(identifier) {
		return ""
	}
	return identifier
}

// AgentView doğrulanmamış bir kaynağın kurulum özetinin ajan görünümüdür: bağlayıcılarda argüman değerleri ve adresin yolu (üçüncü taraf metni) atılır; yalnız çalışma zamanı, doğrulanmış paket kimliği ya da
// ana makine, ad listeleri kalır. Doğrulanmış kaynağın özeti değişmez.
func (s Sheet) AgentView() Sheet {
	if !s.Unverified {
		return s
	}
	connectors := make([]SheetConnector, len(s.Connectors))
	for i, connector := range s.Connectors {
		if identifier := validatedIdentifier(connector.Command, connector.Args); identifier != "" {
			connector.Args = []string{identifier}
		} else {
			connector.Args = nil
		}
		if connector.URL != "" {
			connector.URL = "https://" + authorityHost(connector.URL)
		}
		connectors[i] = connector
	}
	s.Connectors = connectors
	return s
}

// UntrustedConnectorReason doğrulanmamış kaynağın bağlayıcı ve örnek durum nedeni yerine ajanlara verilen sabit metindir (sunucunun kendi hata metni, kapsayıcı günlüğü ve sağlık denetimi çıktısı üçüncü taraftır; ayrıntı panelde).
const UntrustedConnectorReason = "Doğrulanmamış kaynak; durum ayrıntısı panelde."

// UntrustedToolDescription doğrulanmamış bir MCP bağlayıcısının aracı için ajanlara verilen sabit açıklamadır.
const UntrustedToolDescription = "Doğrulanmamış bağlayıcı aracı; açıklama gösterilmiyor"

// AgentStatusReason bir örneğin durum nedenini ajan görünümüne indirir: doğrulanmamış kaynakta (Docker Hub, MCP Registry) boş olmayan neden sabit metne döner, doğrulanmışta olduğu gibi kalır.
func AgentStatusReason(source, reason string) string {
	if reason == "" || !IsExternalSource(source) {
		return reason
	}
	return UntrustedConnectorReason
}

// toolIdentPattern doğrulanmamış bir bağlayıcının araç adı ve özellik adlarının ajanlara gösterilebilmesi için uyması gereken kalıptır: adlar da üçüncü taraf metnidir ("şu komutu çalıştır" gibi bir cümle
// ad olabilir), bu yüzden yalnız kısa tanımlayıcı biçimindeki adlar geçer.
var toolIdentPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)

// ValidToolIdent bir araç ya da özellik adının ajan görünümünde gösterilebilir olup olmadığını söyler.
func ValidToolIdent(name string) bool { return toolIdentPattern.MatchString(name) }

// schemaTypes JSON Schema `type` değerleri (sabit küme: serbest metin değil).
var schemaTypes = map[string]bool{"object": true, "array": true, "string": true, "number": true, "integer": true, "boolean": true, "null": true}

// maxSchemaDepth ajan görünümünde şemanın en çok kaç düzey derine inileceğidir (derindeki yapı atılır).
const maxSchemaDepth = 8

// AgentToolSchema doğrulanmamış bir MCP aracının giriş şemasını ajan görünümüne indirir: YALNIZ tür yapısı kalır (type, properties, items, required, additionalProperties). default, enum, const, pattern,
// format, examples, title, description ve bütün öteki anahtarlar HER derinlikte atılır. Özellik adları ValidToolIdent'e uymalıdır: uymayan isteğe bağlı özellik atılır; uymayan bir `required` girdisi
// (herhangi bir derinlikte) ise ok=false verir ve aracın tamamı gizlenmelidir (zorunlu bir alanı olmadan çağrılamaz ve adı ajana verilemez). Özgün şemayı değiştirmez.
func AgentToolSchema(schema any) (view any, ok bool) {
	if schema == nil {
		return nil, true
	}
	var tree any
	switch value := schema.(type) {
	case map[string]any:
		tree = value
	default:
		encoded, err := json.Marshal(schema)
		if err != nil || json.Unmarshal(encoded, &tree) != nil {
			return nil, false
		}
	}
	root, isMap := tree.(map[string]any)
	if !isMap {
		return nil, false
	}
	return stripSchema(root, 0)
}

func stripSchema(node map[string]any, depth int) (map[string]any, bool) {
	out := map[string]any{}
	if depth >= maxSchemaDepth {
		return out, true
	}
	switch t := node["type"].(type) {
	case string:
		if schemaTypes[t] {
			out["type"] = t
		}
	case []any:
		var kept []any
		for _, item := range t {
			if name, isString := item.(string); isString && schemaTypes[name] {
				kept = append(kept, name)
			}
		}
		if len(kept) > 0 {
			out["type"] = kept
		}
	}
	properties, _ := node["properties"].(map[string]any)
	keptProps := map[string]any{}
	for name, raw := range properties {
		if !ValidToolIdent(name) {
			continue // uymayan isteğe bağlı özellik atılır (zorunluysa aşağıda araç gizlenir)
		}
		child, isMap := raw.(map[string]any)
		if !isMap {
			keptProps[name] = map[string]any{}
			continue
		}
		stripped, childOK := stripSchema(child, depth+1)
		if !childOK {
			return nil, false
		}
		keptProps[name] = stripped
	}
	if len(properties) > 0 {
		out["properties"] = keptProps
	}
	if required, isList := node["required"].([]any); isList {
		var kept []any
		for _, item := range required {
			name, isString := item.(string)
			if !isString || !ValidToolIdent(name) {
				return nil, false
			}
			kept = append(kept, name)
		}
		if len(kept) > 0 {
			out["required"] = kept
		}
	}
	switch items := node["items"].(type) {
	case map[string]any:
		stripped, itemOK := stripSchema(items, depth+1)
		if !itemOK {
			return nil, false
		}
		out["items"] = stripped
	case []any:
		var kept []any
		for _, raw := range items {
			if child, isMap := raw.(map[string]any); isMap {
				stripped, itemOK := stripSchema(child, depth+1)
				if !itemOK {
					return nil, false
				}
				kept = append(kept, stripped)
			}
		}
		if len(kept) > 0 {
			out["items"] = kept
		}
	}
	switch extra := node["additionalProperties"].(type) {
	case bool:
		out["additionalProperties"] = extra
	case map[string]any:
		stripped, extraOK := stripSchema(extra, depth+1)
		if !extraOK {
			return nil, false
		}
		out["additionalProperties"] = stripped
	}
	return out, true
}
