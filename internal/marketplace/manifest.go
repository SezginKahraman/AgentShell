// Package marketplace paket biçimini (agentshell-package.yaml), şemasını, doğrulayıcısını ve kaynaklarını tanımlar. Bir paket; uygulama (compose), MCP bağlayıcısı ve katalog
// paketi yeteneklerinden (capability) oluşur. Hata iletileri Türkçedir ve alan yoluyla başlar ("provides[1].ready[0].kind: ...").
package marketplace

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/agentshell/agentshell/internal/domain"
)

// Sabitler: manifest dosyası adı, API sürümü ve tür adı.
const (
	APIVersion       = "agentshell.dev/v1"
	KindPackage      = "Package"
	ManifestFileName = "agentshell-package.yaml"
)

// Yetenek (capability) türleri. Yeni türler eklenebilir (additive); bilinmeyen tür v1 tarafından açık bir iletiyle reddedilir.
const (
	CapApp     = "app"
	CapCatalog = "catalog"
	CapMCP     = "mcp"
)

// Parametre türleri.
const (
	ParamString = "string"
	ParamSecret = "secret"
	ParamInt    = "int"
	ParamBool   = "bool"
	ParamChoice = "choice"
	ParamPath   = "path"
)

// Hazır olma (readiness) denetimi türleri.
const (
	ReadyDockerHealth = "docker_health"
	ReadyTCP          = "tcp"
	ReadyHTTP         = "http"
	ReadyLog          = "log"
)

// Package bir paketin bildirimidir.
type Package struct {
	APIVersion  string       `json:"apiVersion"`
	Kind        string       `json:"kind"`
	Name        string       `json:"name"`
	Version     string       `json:"version"`
	Title       string       `json:"title"`
	Description string       `json:"description,omitempty"`
	Publisher   string       `json:"publisher,omitempty"`
	Tags        []string     `json:"tags,omitempty"`
	Icon        string       `json:"icon,omitempty"`
	Parameters  []Parameter  `json:"parameters,omitempty"`
	Requires    Requires     `json:"requires,omitempty"`
	Permissions Permissions  `json:"permissions,omitempty"`
	Provides    []Capability `json:"provides"`
}

// Parameter kurulumda bir kez sorulan ve örnek başına saklanan değerdir. secret türü yalnız panelde girilir; ajanlara hiçbir yanıtta görünmez.
type Parameter struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Default     any      `json:"default,omitempty"`
	Description string   `json:"description,omitempty"`
	Required    *bool    `json:"required,omitempty"`
	Choices     []string `json:"choices,omitempty"`
	// Generate secret türünde kurulumda AgentShell'in rastgele bir değer üretip gizli olarak saklamasını ister (Length uzunluk; boşsa 24). Kullanıcı panelde değeri yine de kendisi girebilir.
	Generate bool `json:"generate,omitempty"`
	Length   int  `json:"length,omitempty"`
	// Pattern string/path türünde değerin TAMAMININ uyması gereken düzenli ifadedir (Go RE2; ^ ve $ kendiliğinden eklenir). Varsayılan da desene uymalıdır.
	Pattern string `json:"pattern,omitempty"`
	// Multiline yalnız string türünde değerin birden çok satır olabileceğini söyler (panelde çok satırlı alan; ham imaj tarifinin PORTS ve ENV parametreleri). Satır sonları .env dosyasında kaçışlanır.
	Multiline bool `json:"multiline,omitempty"`
}

// IsRequired parametrenin kurulumda zorunlu olup olmadığını söyler: açıkça belirtilmediyse varsayılanı olmayan parametre zorunludur.
func (p Parameter) IsRequired() bool {
	if p.Required != nil {
		return *p.Required
	}
	return p.Default == nil && !p.Generate
}

// DefaultSecretLength üretilen gizli değerin varsayılan uzunluğudur.
const DefaultSecretLength = 24

// SecretLength üretilecek gizli değerin uzunluğunu verir.
func (p Parameter) SecretLength() int {
	if p.Length > 0 {
		return p.Length
	}
	return DefaultSecretLength
}

// Requires paketin ihtiyaçlarıdır; kurulumdan önce denetlenir.
type Requires struct {
	AgentShell string       `json:"agentshell,omitempty"`
	Docker     bool         `json:"docker,omitempty"`
	Binaries   []string     `json:"binaries,omitempty"`
	Packages   []PackageReq `json:"packages,omitempty"`
}

// PackageReq başka bir pakete (ad ve sürüm aralığı) bağımlılıktır.
type PackageReq struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
}

// Permissions kullanıcıya kurulumdan önce gösterilen izinlerdir (ağ, dosya sistemi, çalıştırılan komutlar).
type Permissions struct {
	Network    []string `json:"network,omitempty"`
	Filesystem []string `json:"filesystem,omitempty"`
	Exec       []string `json:"exec,omitempty"`
}

// Ready bir uygulama servisinin hazır olma denetimidir.
type Ready struct {
	Service        string `json:"service"`
	Kind           string `json:"kind"`
	Port           int    `json:"port,omitempty"`
	Path           string `json:"path,omitempty"`
	Contains       string `json:"contains,omitempty"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty"`
}

// AppCapability compose tabanlı bir uygulamadır (Docker sürücüsü üzerinde çalışır).
type AppCapability struct {
	Compose    string            `json:"compose"`
	Services   []string          `json:"services"`
	Ready      []Ready           `json:"ready,omitempty"`
	Connection map[string]string `json:"connection,omitempty"`
	StopPolicy string            `json:"stop_policy,omitempty"`
}

// CatalogCapability var olan apply_catalog paket biçimindeki bir katalog demetidir.
type CatalogCapability struct {
	Bundle string `json:"bundle"`
}

// SelfCommand bir mcp yeteneğinin komutu olarak "bu agentshell ikilisi" anlamına gelen ayrılmış değerdir (bkz. domain.SelfCommand): her bağlantıda os.Executable() yoluna çözülür, yalnız izinli
// gizli alt komutlarla ve ortam değişkeni olmadan kullanılabilir.
const SelfCommand = domain.SelfCommand

// selfSubcommands SelfCommand ile çalıştırılabilen gizli alt komutlardır.
var selfSubcommands = domain.SelfSubcommands

// selfArgsAllowed SelfCommand için argümanların izinli olup olmadığını söyler: tam olarak bir argüman, o da izinli alt komutlardan biri.
func selfArgsAllowed(args []string) bool { return domain.SelfArgsAllowed(args) }

// MCPTools bağlayıcının araç süzgeçleridir: allow glob listesi (boşsa hepsi), writes onay isteyebilen yazan araçlar.
type MCPTools struct {
	Allow  []string `json:"allow,omitempty"`
	Writes []string `json:"writes,omitempty"`
}

// MCPCheck bir bağlayıcı denetimidir: araç çağrısı ve beklenen sonuç (ok ya da error).
type MCPCheck struct {
	Tool   string         `json:"tool"`
	Args   map[string]any `json:"args,omitempty"`
	Expect string         `json:"expect,omitempty"`
}

// MCPCapability bir MCP bağlayıcısıdır. Kurulumda bir bağlayıcı kaydı oluşur; daemon onu çalıştırır (internal/connectors).
type MCPCapability struct {
	Transport string            `json:"transport"`
	Command   string            `json:"command,omitempty"`
	Args      []string          `json:"args,omitempty"`
	URL       string            `json:"url,omitempty"`
	Headers   map[string]string `json:"headers,omitempty"`
	Env       map[string]string `json:"env,omitempty"`
	Expose    string            `json:"expose,omitempty"`
	Tools     MCPTools          `json:"tools,omitempty"`
	Checks    []MCPCheck        `json:"checks,omitempty"`
}

// Capability paketin sunduğu bir yetenektir: type'a göre app, catalog ya da mcp bloğundan yalnız biri dolu olur (etiketli birleşim).
type Capability struct {
	Type    string
	ID      string
	App     *AppCapability
	Catalog *CatalogCapability
	MCP     *MCPCapability
}

type capabilityHead struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

func strictDecode(data []byte, into any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	return decoder.Decode(into)
}

// UnmarshalJSON type alanına göre doğru bloğu doldurur; bilinmeyen alan ya da tür hatadır.
func (c *Capability) UnmarshalJSON(data []byte) error {
	var head capabilityHead
	if err := json.Unmarshal(data, &head); err != nil {
		return err
	}
	c.Type, c.ID = head.Type, head.ID
	// type ve id ortak alanlardır; bloğa verilirken çıkarılır.
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	delete(raw, "type")
	delete(raw, "id")
	rest, err := json.Marshal(raw)
	if err != nil {
		return err
	}
	switch head.Type {
	case CapApp:
		c.App = &AppCapability{}
		return strictDecode(rest, c.App)
	case CapCatalog:
		c.Catalog = &CatalogCapability{}
		return strictDecode(rest, c.Catalog)
	case CapMCP:
		c.MCP = &MCPCapability{}
		return strictDecode(rest, c.MCP)
	}
	return fmt.Errorf("bilinmeyen yetenek türü %q", head.Type)
}

// MarshalJSON yeteneği type ve id ile birlikte düz bir nesne olarak yazar.
func (c Capability) MarshalJSON() ([]byte, error) {
	var block any
	switch {
	case c.App != nil:
		block = c.App
	case c.Catalog != nil:
		block = c.Catalog
	case c.MCP != nil:
		block = c.MCP
	default:
		block = struct{}{}
	}
	inner, err := json.Marshal(block)
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if err = json.Unmarshal(inner, &fields); err != nil {
		return nil, err
	}
	fields["type"], _ = json.Marshal(c.Type)
	fields["id"], _ = json.Marshal(c.ID)
	return json.Marshal(fields)
}

// Problem bir doğrulama sorunudur: alan yolu ve Türkçe ileti.
type Problem struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

// Error "yol: ileti" biçimindedir (yol boşsa yalnız ileti).
func (p Problem) Error() string {
	if p.Path == "" {
		return p.Message
	}
	return p.Path + ": " + p.Message
}
