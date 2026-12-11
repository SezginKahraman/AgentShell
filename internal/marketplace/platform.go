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
	ObjectCommand    = "command"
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
	ShortID string
	Name    string
	Bundle  []byte
}

// CreatedObject platformun oluşturduğu bir nesnedir.
type CreatedObject struct {
	Kind string
	ID   string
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
}
