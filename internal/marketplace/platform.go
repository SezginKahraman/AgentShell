package marketplace

import (
	"context"

	"github.com/agentshell/agentshell/internal/domain"
)

// Repo kurulum kayıtlarının deposudur (*store.Store uygular). Gizli değer hiçbir kayda yazılmaz.
type Repo interface {
	SavePackageInstance(ctx context.Context, v *domain.PackageInstance) error
	PackageInstance(ctx context.Context, id string) (domain.PackageInstance, error)
	PackageInstances(ctx context.Context) ([]domain.PackageInstance, error)
	DeletePackageInstance(ctx context.Context, id string) error
	SavePackageInstall(ctx context.Context, v *domain.PackageInstall) error
	PackageInstall(ctx context.Context, id string) (domain.PackageInstall, error)
	PackageInstalls(ctx context.Context, status string) ([]domain.PackageInstall, error)
	AddPackageObject(ctx context.Context, o domain.PackageObject) error
	PackageObjects(ctx context.Context, instanceID string) ([]domain.PackageObject, error)
	RemovePackageObject(ctx context.Context, instanceID, kind, objectID string) error
}

// Nesne türleri (PackageObject.Kind).
const (
	ObjectLauncher   = "launcher"
	ObjectStack      = "stack"
	ObjectCollection = "collection"
	// ObjectProject bir katalog kurulumunun KENDİ oluşturduğu projedir (kaldırmada yalnız hâlâ örneğin ve boşsa silinir); var olan bir kullanıcı projesi hiçbir zaman bu türle kaydedilmez.
	ObjectProject = "project"
	ObjectCommand = "command"
	// ObjectConnector bir MCP bağlayıcı kaydıdır (M2); kaldırmada durdurulup silinir.
	ObjectConnector = "connector"
)

// LauncherSpec bir uygulama servisi için oluşturulacak Docker sürücülü launcher'dır. Dir örnek klasörüdür (compose dosyası ve .env orada); Project as-<kısa kimlik>.
type LauncherSpec struct {
	Name        string
	Description string
	// Dir compose komutunun çalıştığı klasör (mutlak); ComposeFile ona göre göreli yoldur.
	Dir         string
	ComposeFile string
	Project     string
	Service     string
	StopPolicy  string
	Tags        []string
}

// ContainerStatus bir compose projesindeki tek container'ın anlık durumudur. HostPorts konteyner portundan yayınlanan ana makine portuna eşlemedir.
type ContainerStatus struct {
	Service   string
	Name      string
	State     string // running, exited, ...
	Health    string // healthy, unhealthy, starting, none
	HealthLog string
	HostPorts map[int]int
}

// CatalogRequest bir katalog yeteneğinin uygulanma isteğidir: demet örneğin kısa kimliğiyle ön eklenir ve örnek adında bir koleksiyonun altına konur.
type CatalogRequest struct {
	// InstanceID kurulumu yapan örnektir: katalogdaki proje yalnız bu örneğin kendi oluşturduğu bir projeyse yeniden kullanılabilir.
	InstanceID string
	ShortID    string
	Name       string
	Bundle     []byte
}

// CreatedObject platformun oluşturduğu bir nesnedir.
type CreatedObject struct {
	Kind string
	ID   string
}

// ConnectResult bir bağlayıcının ilk bağlantısının sonucudur: Status ready, not_ready ya da failed (örnek durumlarıyla aynı), Reason yolsuz ve gizli değersiz bir nedendir.
type ConnectResult struct {
	Status string
	Reason string
}

// Platform AgentShell'in gerçek işleri yapan tarafıdır (launcher/stack kayıtları, Docker, katalog); testler sahtesini verir. Yalnız as-* compose projelerine dokunur.
type Platform interface {
	// DockerAvailable Docker'ın kullanılabilir olup olmadığını denetler.
	DockerAvailable(ctx context.Context) error
	CreateLauncher(ctx context.Context, spec LauncherSpec) (string, error)
	CreateStack(ctx context.Context, name, description string, launcherIDs []string) (string, error)
	StartLauncher(ctx context.Context, id string, recreate bool) error
	StopLauncher(ctx context.Context, id string) error
	DeleteLauncher(ctx context.Context, id string) error
	DeleteStack(ctx context.Context, id string) error
	Containers(ctx context.Context, project string) ([]ContainerStatus, error)
	ServiceLogs(ctx context.Context, project, service string, tail int) (string, error)
	ComposeDown(ctx context.Context, dir string, files []string, project string, removeVolumes bool) error
	Volumes(ctx context.Context, project string) ([]string, error)
	ApplyCatalog(ctx context.Context, req CatalogRequest) ([]CreatedObject, error)
	DeleteCatalogObject(ctx context.Context, kind, id string) error
	// CreateConnector bağlayıcı kaydını oluşturur (takma adı platform seçer) ve kimliğini döner; bağlanmaz. shortID örnek kısa kimliğidir (takma ad çakışmasında ek olur).
	CreateConnector(ctx context.Context, rec domain.Connector, shortID string) (string, error)
	// UpdateConnector kaydın yapılandırmasını (parametre güncellemesinden sonra) yeniler.
	UpdateConnector(ctx context.Context, id string, rec domain.Connector) error
	// ConnectConnector bağlayıcıyı (yeniden) bağlar ve initialize, tools/list ve bildirimdeki denetimlerin sonucunu bekler.
	ConnectConnector(ctx context.Context, id string) ConnectResult
	// ConnectorState bağlayıcının ŞU ANKİ canlı durumunu verir ("disabled" ya da başka); kurulum işi son sonucu yazarken bağlayıcı bu arada devre dışı kaldıysa örneği eşlemek içindir.
	ConnectorState(ctx context.Context, id string) (state, reason string)
	// ConnectorCapability bağlayıcının yetenek kimliğini verir: nesne satırlarını mcp yeteneklerine KİMLİKLE eşlemek içindir. Kayıt yoksa ("", nil) döner; okuma hatası hata olarak döner (hata "kimlik yok" DEĞİLDİR:
	// geçici bir okuma hatası sağlam bir bağlayıcının silinmesine yol açmamalı).
	ConnectorCapability(ctx context.Context, id string) (string, error)
	// DeleteConnector bağlayıcıyı durdurur (süreç ve oturum) ve kaydını siler.
	DeleteConnector(ctx context.Context, id string) error
}
