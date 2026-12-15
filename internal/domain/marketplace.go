package domain

import (
	"regexp"
	"strings"
	"time"
)

// Pazar yeri kurulum kayıtları. Gizli parametre değerleri hiçbir kayıtta tutulmaz: yalnız adları saklanır, değerler örnek klasöründeki 0600 .env dosyasındadır.

// Örnek (instance) durumları.
const (
	PackageInstalling = "installing"
	PackageReady      = "ready"
	// PackageNotReady "hazır değil": nesneler oluşturuldu ama hazır olma denetimi geçmedi; nesneler kullanıcı kaldırana dek incelenebilir kalır.
	PackageNotReady = "not_ready"
	PackageFailed   = "failed"
	// PackageDisabled bağlayıcı art arda çöktüğü için kapatıldı; panelden yeniden etkinleştirilir (M2).
	PackageDisabled = "disabled"
)

// Kurulum isteği durumları.
const (
	InstallPending  = "pending"
	InstallApproved = "approved"
	InstallRejected = "rejected"
	InstallFailed   = "failed"
)

// PackageInstance kurulu bir paket örneğidir. Aynı paket farklı parametrelerle iki kez kurulabilir; her örneğin kendi kısa kimliği, compose projesi ve nesneleri vardır.
type PackageInstance struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Version string `json:"version"`
	Source  string `json:"source"`
	Digest  string `json:"digest"`
	// ShortID kullanıcıya görünen kısa kimliktir (compose projesi as-<ShortID>).
	ShortID string `json:"short_id"`
	// Params gizli olmayan parametre değerleridir; SecretNames gizli parametrelerin yalnız adlarıdır.
	Params      map[string]string `json:"params,omitempty"`
	SecretNames []string          `json:"secret_names,omitempty"`
	// Files onaylanan paketin dosya listesidir (özetin kapsadığı kümeler; örnek klasörü yalnız bu dosyalara göre doğrulanır). API'ye yazılmaz.
	Files  []string `json:"-"`
	Status string   `json:"status"`
	// StatusReason durumun nedenidir (ör. hazır olma denetiminin başarısızlık metni).
	StatusReason string `json:"status_reason,omitempty"`
	// Outputs bağlantı çıktılarıdır; gizli parçalar *** ile maskelidir (gerçek değer yalnız panelde, istek üzerine yeniden üretilir).
	Outputs map[string]string `json:"outputs,omitempty"`
	// SecretOutputs gizli parametre içeren (maskeli) bağlantı çıktılarının adlarıdır; ajanlara dönen yanıtlarda bu çıktılar secret: true ile işaretlenir.
	SecretOutputs []string `json:"secret_outputs,omitempty"`
	// Ports yayınlanan ana makine portlarıdır ("servis:konteyner portu" -> ana makine portu).
	Ports map[string]int `json:"ports,omitempty"`
	// History örneğin geçmiş satırlarıdır (ör. "1.2.0 → 1.3.0 güncellendi"); gizli değer taşımaz. UpdateError son başarısız güncellemenin (yolsuz, gizli değersiz) nedenidir: örnek önceki sürümde
	// çalışmaya devam eder; başarılı güncelleme ya da yeni bir deneme onu temizler.
	History     []InstanceEvent `json:"history,omitempty"`
	UpdateError string          `json:"update_error,omitempty"`
	// UpdateMarker "güncelleme sürüyor" işaretidir (API'ye yazılmaz): kayıt güncelleme hazır olana dek ESKİ sürüm ve özette kalır, işaret hedefi ve yedeği tarif eder. Açılışta işaret görülürse
	// güncelleme yarıda kalmıştır ve önceki sürüm geri yüklenir.
	UpdateMarker *UpdateMarker `json:"-"`
	CreatedAt    time.Time     `json:"created_at"`
	UpdatedAt    time.Time     `json:"updated_at"`
	// Test geçici bir deneme kurulumudur (package_test): Kurulu listesinde görünmez, güncelleme önerilmez, bitince kaldırılır; çökme ya da yeniden başlatmada açılış süpürmesi kaldırır.
	Test bool `json:"test,omitempty"`
}

// UpdateMarker sürmekte olan bir güncellemenin kaydıdır: geri dönülecek sürüm ve özet (kayıtla aynı) ve hedef sürüm, özet ve dosya listesi (özet denetimi güncelleme sırasında ikisini de kabul eder).
// Yedek klasörü <kısa kimlik>.bak'tır.
type UpdateMarker struct {
	FromVersion string   `json:"from_version"`
	FromDigest  string   `json:"from_digest"`
	ToVersion   string   `json:"to_version"`
	ToDigest    string   `json:"to_digest"`
	ToFiles     []string `json:"to_files"`
}

// InstanceEvent bir örneğin geçmişindeki tek satırdır.
type InstanceEvent struct {
	At   time.Time `json:"at"`
	Text string    `json:"text"`
}

// PackageInstall bir kurulum isteğidir: bekleyen istek kullanıcı panelden onaylayana dek hiçbir şey indirmez ya da başlatmaz.
type PackageInstall struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Version string `json:"version"`
	Source  string `json:"source"`
	// Digest istek anındaki içerik özetidir; onayda paket klasörü değişmişse onay reddedilir.
	Digest string `json:"digest"`
	// Params istekte verilen gizli olmayan parametre değerleridir.
	Params map[string]string `json:"params,omitempty"`
	// RequestedBy isteği yapan: "user" ya da ajan oturum kimliği.
	RequestedBy string `json:"requested_by"`
	// DecidedBy onayı ya da reddi veren taraftır (panelden gelen karar "panel"); sunucu çıkarır, istemci beyanı değildir.
	DecidedBy  string     `json:"decided_by,omitempty"`
	Status     string     `json:"status"`
	Reason     string     `json:"reason,omitempty"`
	InstanceID string     `json:"instance_id,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	DecidedAt  *time.Time `json:"decided_at,omitempty"`
}

// PackageObject bir örneğin oluşturduğu nesnedir; kaldırma yalnız bunları siler (ters sırada).
type PackageObject struct {
	InstanceID string `json:"instance_id"`
	Kind       string `json:"kind"` // launcher, stack, collection, command, project
	ObjectID   string `json:"object_id"`
	Position   int    `json:"position"`
}

// Connector bir MCP bağlayıcı kaydıdır; bir örneğe aittir (nesne türü "connector") ve örnekle birlikte silinir. Taşıma yapılandırması onayda parametrelerden üretilir:
// komut, argümanlar ve adres tam çözülmüş; başlık, ortam ve denetim argümanlarındaki gizli parametre başvuruları ${AD} olarak KALIR (değer hiçbir kayda yazılmaz, her bağlantıda örneğin
// .env dosyasından okunur). Metin değerlerindeki gerçek "$" işareti "$$" olarak saklanır (bkz. connectors.ResolveStored).
type Connector struct {
	ID           string `json:"id"`
	InstanceID   string `json:"instance_id"`
	CapabilityID string `json:"capability_id"`
	// Alias araç adlarının ön ekidir (<alias>__<araç>); yetenek kimliğidir, başka bir bağlayıcı aynısını kullanıyorsa kısa kimliğin ilk 4 karakteri eklenir.
	Alias     string            `json:"alias"`
	Transport string            `json:"transport"`
	Command   string            `json:"command,omitempty"`
	Args      []string          `json:"args,omitempty"`
	URL       string            `json:"url,omitempty"`
	Headers   map[string]string `json:"headers,omitempty"`
	Env       map[string]string `json:"env,omitempty"`
	Expose    string            `json:"expose,omitempty"`
	Allow     []string          `json:"allow,omitempty"`
	Writes    []string          `json:"writes,omitempty"`
	Checks    []ConnectorCheck  `json:"checks,omitempty"`
	// Dir stdio sürecinin çalışma klasörüdür (örnek klasörü).
	Dir string `json:"-"`
	// Test deneme kurulumunun (package_test) bağlayıcısıdır: süreç Run'ları oluşturulurken Test işaretlenir ve listelerde görünmez.
	Test      bool      `json:"test,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// TestLauncherTag deneme kurulumunun launcher'larına yazılan etikettir; bu launcher'lardan doğan Run'lar Run satırında Test işaretiyle oluşturulur.
const TestLauncherTag = "marketplace-test"

// ConnectorCheck bir bağlayıcı denetimidir (bağlandıktan sonra aynı çağrı yolundan koşar).
type ConnectorCheck struct {
	Tool   string         `json:"tool"`
	Args   map[string]any `json:"args,omitempty"`
	Expect string         `json:"expect,omitempty"`
}

// ConnectorCall bir bağlayıcı çağrısının kaydıdır. Sonuç İÇERİĞİ tutulmaz (yalnız boyutu); Args maskelenmiş ve kısaltılmış özettir, gerçek argüman değil.
type ConnectorCall struct {
	ID          int64     `json:"id"`
	At          time.Time `json:"at"`
	Alias       string    `json:"alias"`
	ConnectorID string    `json:"connector_id"`
	InstanceID  string    `json:"instance_id"`
	Tool        string    `json:"tool"`
	RealTool    string    `json:"real_tool"`
	Caller      string    `json:"caller"`
	DurationMS  int64     `json:"duration_ms"`
	Status      string    `json:"status"`
	IsError     bool      `json:"is_error"`
	ResultBytes int       `json:"result_bytes"`
	Args        string    `json:"args"`
}

// SelfCommand bir bağlayıcı komutu olarak "bu agentshell ikilisi" anlamına gelen ayrılmış değerdir. Kayıtta sabit "agentshell" olarak saklanır ve HER BAĞLANTIDA os.Executable() yoluna
// çözülür (ikili sonradan taşınır ya da güncellenirse kayıt eskimez). Yalnız SelfSubcommands içindeki gizli alt komutlarla kullanılabilir ve ortam değişkeni (env) alamaz: başka hiçbir şey
// bu yolla çalıştırılamaz.
const SelfCommand = "agentshell"

// SelfSubcommands SelfCommand ile çalıştırılabilen gizli alt komutlardır.
var SelfSubcommands = []string{"connector-notes"}

// SelfArgsAllowed SelfCommand için argümanların izinli olup olmadığını söyler: tam olarak bir argüman, o da izinli alt komutlardan biri.
func SelfArgsAllowed(args []string) bool {
	if len(args) != 1 {
		return false
	}
	for _, sub := range SelfSubcommands {
		if args[0] == sub {
			return true
		}
	}
	return false
}

// Ekip kayıt defteri (git) durumları.
const (
	// RegistryPending henüz bir kez bile başarıyla çekilmedi.
	RegistryPending = "pending"
	RegistryOK      = "ok"
	// RegistryError son çekme başarısız; son iyi önbellek (varsa) kullanılmaya devam eder.
	RegistryError = "error"
)

// TeamRegistry kullanıcının panelden eklediği bir git kayıt defteridir (kök dizinde index.yaml). Kimlik bilgisi tutulmaz: kimlik doğrulama kullanıcının kendi git kimlik bilgileridir (auth "system").
type TeamRegistry struct {
	ID string `json:"id"`
	// Name index.yaml'daki registry adıdır (ilk başarılı çekmeden sonra dolar); kaynak kimliği ADA değil kayıt defteri kimliğine bağlıdır: "team:tr_<id>".
	Name string `json:"name"`
	URL  string `json:"url"`
	// Ref dal ya da etiket; boşsa uzak HEAD.
	Ref  string `json:"ref"`
	Auth string `json:"auth"`
	// AutoApprove bu kayıt defterinden gelen kurulum isteklerinin koşullar uygunsa kendiliğinden onaylanmasıdır (varsayılan kapalı; yalnız panelden değişir).
	AutoApprove bool   `json:"auto_approve"`
	Status      string `json:"status"`
	// Error son çekmenin (yolsuz) hata iletisidir.
	Error string `json:"error,omitempty"`
	// LastFetchAt son BAŞARILI çekme; LastAttemptAt son deneme (başarısız olsa da).
	LastFetchAt   *time.Time `json:"last_fetch_at,omitempty"`
	LastAttemptAt *time.Time `json:"last_attempt_at,omitempty"`
	PackageCount  int        `json:"package_count"`
	CreatedAt     time.Time  `json:"created_at"`
}

// Yazım aracı onay türleri ve durumları (M4a). Deneme çalıştırması (dry_run) bir süreç başlatır ya da bir adrese bağlanır; deneme kurulumu (test_install) geçici bir örnek kurar. İkisi de paket özeti
// başına bir kez kullanıcının panelden onayını ister (ajan onaylayamaz).
const (
	AuthoringDryRun      = "dry_run"
	AuthoringTestInstall = "test_install"
	// AuthoringExpired bekleyen bir isteğin 1 saat içinde karara bağlanmadığını söyler (kayıt kalır, onaylanamaz).
	AuthoringExpired = "expired"
)

// AuthoringApproval yazım aracının bir kullanıcı onayı isteğidir. Digest paket klasörünün özetidir; değişen paket yeni onay ister. ParamsHash deneme kurulumunda ajanın verdiği gizli olmayan
// parametrelerin özetidir (parametre değişince yeni onay). Gizli değer hiçbir kayıtta tutulmaz.
type AuthoringApproval struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	Version    string `json:"version"`
	Digest     string `json:"digest"`
	ParamsHash string `json:"params_hash,omitempty"`
	// Params ajanın verdiği gizli olmayan parametre değerleridir (onay ekranında gösterilir).
	Params map[string]string `json:"params,omitempty"`
	// Summary onay ekranında gösterilen "ne çalışacak" satırlarıdır (komut, adres, imaj; gizli değer yok).
	Summary []string `json:"summary,omitempty"`
	// SecretNames onay ekranının sorduğu gizli parametre adlarıdır (yalnız deneme kurulumu).
	SecretNames []string   `json:"secret_names,omitempty"`
	RequestedBy string     `json:"requested_by"`
	Status      string     `json:"status"`
	CreatedAt   time.Time  `json:"created_at"`
	DecidedAt   *time.Time `json:"decided_at,omitempty"`
}

// writesEntryPattern tools.writes girdisinin geçerli biçimidir: yalnız "*" ya da araç adı karakterleri (harf, rakam, "_", "-", ".", ":") ve "*" joker karakteri. "/", "[", "?" gibi karakterler geçersizdir.
var writesEntryPattern = regexp.MustCompile(`^[A-Za-z0-9_.:*-]{1,128}$`)

// ValidWritesEntry bir tools.writes girdisinin geçerli olup olmadığını söyler (geçersiz girdi sessizce yok sayılmaz, doğrulama sorunudur).
func ValidWritesEntry(entry string) bool { return writesEntryPattern.MatchString(entry) }

// WritesMatch bir araç adının tools.writes girdilerinden biriyle eşleşip eşleşmediğini söyler. "*" her karakter dizisini ("/" dahil) eşler: MCP araç adları "/" içerebilir ve "*" ya da "delete_*" onlardan kaçmamalıdır.
func WritesMatch(entries []string, tool string) bool {
	for _, entry := range entries {
		if wildcardMatch(entry, tool) {
			return true
		}
	}
	return false
}

// wildcardMatch yalnız "*" jokerini destekleyen basit eşleştiricidir.
func wildcardMatch(pattern, name string) bool {
	if !strings.Contains(pattern, "*") {
		return pattern == name
	}
	parts := strings.Split(pattern, "*")
	if !strings.HasPrefix(name, parts[0]) {
		return false
	}
	name = name[len(parts[0]):]
	last := parts[len(parts)-1]
	for _, part := range parts[1 : len(parts)-1] {
		index := strings.Index(name, part)
		if index < 0 {
			return false
		}
		name = name[index+len(part):]
	}
	return strings.HasSuffix(name, last)
}
