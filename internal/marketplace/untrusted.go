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

// schemaTextKeys üçüncü tarafın serbest metin taşıyabildiği JSON Schema anahtarlarıdır (ajan görünümünde atılır; özellik adları, türler ve zorunluluk kalır).
var schemaTextKeys = map[string]bool{"description": true, "title": true, "examples": true, "example": true, "$comment": true}

// StripSchemaText bir araç giriş şemasından serbest metin anahtarlarını özyinelemeli olarak atar (özgün şemayı değiştirmez).
func StripSchemaText(schema any) any {
	switch schema.(type) {
	case nil, map[string]any, []any, string, bool, float64, json.Number:
	default:
		// Türlü şema değerleri (ör. şema yapıları) genel JSON ağacına çevrilir.
		var tree any
		if encoded, err := json.Marshal(schema); err == nil && json.Unmarshal(encoded, &tree) == nil {
			schema = tree
		}
	}
	switch value := schema.(type) {
	case map[string]any:
		out := make(map[string]any, len(value))
		for key, item := range value {
			// "properties" altındaki anahtarlar özellik adlarıdır (title/description adlı bir özellik atılmamalı): yalnız değerleri indirgenir.
			if key == "properties" {
				if props, ok := item.(map[string]any); ok {
					cleaned := make(map[string]any, len(props))
					for name, prop := range props {
						cleaned[name] = StripSchemaText(prop)
					}
					out[key] = cleaned
					continue
				}
			}
			if schemaTextKeys[key] {
				continue
			}
			out[key] = StripSchemaText(item)
		}
		return out
	case []any:
		out := make([]any, len(value))
		for i, item := range value {
			out[i] = StripSchemaText(item)
		}
		return out
	default:
		return schema
	}
}
