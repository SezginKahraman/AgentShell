package domain

import "time"

// Pazar yeri kurulum kayıtları. Gizli parametre değerleri hiçbir kayıtta tutulmaz: yalnız adları saklanır, değerler örnek klasöründeki 0600 .env dosyasındadır.

// Örnek (instance) durumları.
const (
	PackageInstalling = "installing"
	PackageReady      = "ready"
	// PackageNotReady "hazır değil": nesneler oluşturuldu ama hazır olma denetimi geçmedi; nesneler kullanıcı kaldırana dek incelenebilir kalır.
	PackageNotReady = "not_ready"
	PackageFailed   = "failed"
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
	Ports     map[string]int `json:"ports,omitempty"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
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
