package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/dockerapi"
	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/marketplace"
	runtimepkg "github.com/agentshell/agentshell/internal/runtime"
	"github.com/agentshell/agentshell/internal/store"
)

// livePlatform marketplace.Platform'un gerçek uygulamasıdır: launcher ve yığınlar AgentShell kayıtlarıdır, Docker'a Manager üzerinden gidilir. Yalnız as-* compose
// projelerine dokunur (Compose.Down bunu ayrıca zorlar).
type livePlatform struct{ s *Server }

func (p livePlatform) DockerAvailable(ctx context.Context) error {
	_, err := p.s.manager.DockerEngine(ctx)
	if err != nil {
		return dockerConfigError(err)
	}
	if _, err = p.s.manager.DockerCompose(ctx, true); err != nil {
		return dockerConfigError(err)
	}
	return nil
}

func (p livePlatform) CreateLauncher(ctx context.Context, spec marketplace.LauncherSpec) (string, error) {
	now := time.Now().UTC()
	c := domain.CommandDefinition{
		ID: runtimepkg.NewID("command"), Name: spec.Name, Description: spec.Description, Cwd: spec.Dir, Shell: "/bin/sh", Kind: "service",
		Command: "docker: " + spec.Service, Tags: spec.Tags, CreatedBy: "marketplace", DiscoverySource: "marketplace",
		Driver: domain.DriverDocker, LifecycleMode: "managed", ConcurrencyPolicy: "forbid", Env: map[string]string{},
		Docker:    &domain.DockerSpec{ComposeFiles: []string{spec.ComposeFile}, ComposeProject: spec.Project, ComposeServices: []string{spec.Service}, StopPolicy: spec.StopPolicy, CleanEnv: true},
		CreatedAt: now, UpdatedAt: now,
	}
	domain.NormalizeDockerSpec(c.Docker)
	if err := domain.ValidateDockerCommand(c); err != nil {
		return "", err
	}
	if err := p.s.checkDockerOverlap(ctx, c); err != nil {
		return "", err
	}
	if err := validateCommand(&c); err != nil {
		return "", err
	}
	if err := p.s.store.SaveCommand(ctx, &c); err != nil {
		return "", err
	}
	return c.ID, nil
}

func (p livePlatform) CreateStack(ctx context.Context, name, description string, launcherIDs []string) (string, error) {
	now := time.Now().UTC()
	members := make([]domain.StackMember, len(launcherIDs))
	for i, id := range launcherIDs {
		members[i] = domain.StackMember{CommandID: id, Position: i}
	}
	st := domain.Stack{ID: runtimepkg.NewID("stack"), Name: name, Description: description, Members: members, CreatedAt: now, UpdatedAt: now}
	defaultsStack(&st)
	if err := p.s.store.SaveStack(ctx, &st); err != nil {
		return "", err
	}
	return st.ID, nil
}

func (p livePlatform) StartLauncher(ctx context.Context, id string, recreate bool) error {
	var err error
	if recreate {
		_, err = p.s.manager.RecreateCommand(ctx, id)
	} else {
		_, err = p.s.manager.StartCommand(ctx, id, "")
	}
	if errors.Is(err, runtimepkg.ErrAlreadyRunning) {
		return nil
	}
	return err
}

func (p livePlatform) StopLauncher(ctx context.Context, id string) error {
	_, err := p.s.manager.StopCommand(ctx, id)
	return err
}

func (p livePlatform) DeleteLauncher(ctx context.Context, id string) error {
	err := p.s.store.DeleteCommand(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	return err
}

func (p livePlatform) DeleteStack(ctx context.Context, id string) error {
	err := p.s.store.DeleteStack(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	return err
}

func (p livePlatform) Containers(ctx context.Context, project string) ([]marketplace.ContainerStatus, error) {
	client, err := p.s.manager.DockerEngine(ctx)
	if err != nil {
		return nil, err
	}
	infos, err := client.List(ctx, map[string]string{dockerapi.ComposeProjectLabel: project}, nil)
	if err != nil {
		return nil, err
	}
	out := make([]marketplace.ContainerStatus, 0, len(infos))
	for _, info := range infos {
		state := info.ToState()
		out = append(out, marketplace.ContainerStatus{Service: state.Service, Name: state.Name, State: state.State, Health: state.Health, HealthLog: state.HealthLog, HostPorts: info.HostPorts()})
	}
	return out, nil
}

func (p livePlatform) ServiceLogs(ctx context.Context, project, service string, tail int) (string, error) {
	client, err := p.s.manager.DockerEngine(ctx)
	if err != nil {
		return "", err
	}
	infos, err := client.List(ctx, map[string]string{dockerapi.ComposeProjectLabel: project, dockerapi.ComposeServiceLabel: service}, nil)
	if err != nil || len(infos) == 0 {
		return "", err
	}
	return client.LogsTail(ctx, infos[0].ID, tail, infos[0].Config.Tty)
}

func (p livePlatform) ComposeDown(ctx context.Context, dir string, files []string, project string, removeVolumes bool) error {
	compose, err := p.s.manager.DockerCompose(ctx, true)
	if err != nil {
		return dockerConfigError(err)
	}
	return compose.Down(ctx, dir, files, project, removeVolumes)
}

// Volumes projenin birimlerini döner: compose'un etiketlediği adlandırılmış birimler ile projenin konteynerlerinin bağladığı (imajın VOLUME'undan doğan anonim olanlar dahil) birimler.
// Konteynerler silinmeden ÖNCE çağrılmalıdır (anonim birimler yalnız konteyner üzerinden bulunur).
func (p livePlatform) Volumes(ctx context.Context, project string) ([]string, error) {
	client, err := p.s.manager.DockerEngine(ctx)
	if err != nil {
		return nil, err
	}
	names, err := client.Volumes(ctx, project)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, name := range names {
		seen[name] = true
	}
	infos, err := client.List(ctx, map[string]string{dockerapi.ComposeProjectLabel: project}, nil)
	if err != nil {
		return nil, err
	}
	for _, info := range infos {
		for _, name := range info.VolumeNames() {
			if !seen[name] {
				seen[name] = true
				names = append(names, name)
			}
		}
	}
	return names, nil
}

// ApplyCatalog paketin katalog demetini örnek kısa kimliğiyle ön ekleyip uygular: demetteki her anahtar "<kısa kimlik>-" ile başlar ve her şey örnek adında bir kök
// koleksiyonun altına girer. Her örnek KENDİ projesini alır: kimliği örnek kimliğinden türer ("prj_<örnek kimliği>"), adı demetin proje adıdır; o ad başka bir projede kullanılıyorsa "<ad> (<kısa kimlik>)".
// Böylece aynı paket iki kez kurulabilir ve kullanıcının var olan hiçbir projesi yeniden adlandırılmaz, ezilmez ya da yeniden kullanılmaz (`project.id` yok sayılır; aynı kök yolu bile eşleştirilmez).
// Proje ObjectProject olarak ilk sırada döner (kaldırmada en son ve yalnız boşsa silinir). Katalog var olan bir komutu ya da koleksiyonu güncelleyecek/yeniden kullanacaksa hiçbir şey yazılmadan
// ErrCatalogConflict ile reddedilir. Yalnız bu çağrının OLUŞTURDUĞU nesneler döner.
func (p livePlatform) ApplyCatalog(ctx context.Context, req marketplace.CatalogRequest) ([]marketplace.CreatedObject, error) {
	var input catalogApplyInput
	if err := json.Unmarshal(req.Bundle, &input); err != nil {
		return nil, fmt.Errorf("katalog demeti okunamadı: %v", err)
	}
	projectID, projectName, err := p.catalogProjectFor(ctx, req, strings.TrimSpace(input.Project.Name))
	if err != nil {
		return nil, err
	}
	input.Project.ID, input.Project.Name = projectID, projectName
	prefixCatalog(&input, req.ShortID, req.Name)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, "/api/catalog/apply", nil)
	if err != nil {
		return nil, err
	}
	bundle, err := p.s.validateCatalogInput(httpReq, &input)
	if err != nil {
		return nil, err
	}
	// Kuru çalıştırma: var olan bir komut ya da koleksiyonu güncelleyecek ya da yeniden kullanacak katalog, geri alınamayacağı için hiç uygulanmaz.
	preview, err := p.s.store.ApplyCatalog(ctx, bundle, true)
	if err != nil {
		return nil, err
	}
	for _, item := range append(append([]store.CatalogResultItem{}, preview.Updated...), preview.Reused...) {
		if item.Type != "project" {
			return nil, fmt.Errorf("%w: katalog var olan bir %s nesnesini değiştirirdi; hiçbir şey değiştirilmedi", marketplace.ErrCatalogConflict, catalogTypeLabel(item.Type))
		}
	}
	result, err := p.s.store.ApplyCatalog(ctx, bundle, false)
	if err != nil {
		return nil, err
	}
	var out []marketplace.CreatedObject
	for _, item := range result.Created {
		switch item.Type {
		case "project":
			out = append(out, marketplace.CreatedObject{Kind: marketplace.ObjectProject, ID: item.ID})
		case "collection":
			out = append(out, marketplace.CreatedObject{Kind: marketplace.ObjectCollection, ID: item.ID})
		case "command":
			out = append(out, marketplace.CreatedObject{Kind: marketplace.ObjectCommand, ID: item.ID})
		case "stack":
			out = append(out, marketplace.CreatedObject{Kind: marketplace.ObjectStack, ID: item.ID})
		}
	}
	// Proje her zaman ilk kaydedilir: kaldırma nesneleri ters sırayla sildiği için en son silinir.
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Kind == marketplace.ObjectProject && out[j].Kind != marketplace.ObjectProject
	})
	return out, nil
}

// catalogTypeLabel katalog sonuç türünün kullanıcıya gösterilen Türkçe adıdır.
func catalogTypeLabel(kind string) string {
	switch kind {
	case "command":
		return "komut"
	case "collection":
		return "koleksiyon"
	case "stack":
		return "yığın"
	}
	return kind
}

// catalogProjectFor örneğin kendi projesinin kimliğini ve adını verir. Kimlik örnek kimliğinden türer; o kimlikle bir proje zaten varsa (güncelleme: önceki sürümün boş kalmayan projesi) yalnız bu örnek oluşturduysa
// yeniden kullanılır ve adı korunur. Ad, başka bir projede kullanılıyorsa kısa kimlikle ayrıştırılır.
func (p livePlatform) catalogProjectFor(ctx context.Context, req marketplace.CatalogRequest, name string) (id, finalName string, err error) {
	id = "prj_" + req.InstanceID
	projects, err := p.s.store.Projects(ctx)
	if err != nil {
		return "", "", err
	}
	taken := false
	for _, existing := range projects {
		if existing.ID == id {
			owned := false
			if objects, objErr := p.s.store.PackageObjects(ctx, req.InstanceID); objErr == nil {
				for _, object := range objects {
					if object.Kind == marketplace.ObjectProject && object.ObjectID == id {
						owned = true
					}
				}
			}
			if !owned {
				return "", "", fmt.Errorf("%w: proje kimliği %q başka bir kayıtta kullanılıyor; hiçbir şey değiştirilmedi", marketplace.ErrCatalogConflict, id)
			}
			return id, existing.Name, nil
		}
		if existing.Name == name {
			taken = true
		}
	}
	if taken {
		name = fmt.Sprintf("%s (%s)", name, req.ShortID)
	}
	return id, name, nil
}

// prefixCatalog demetteki bütün anahtarları kısa kimlikle ön eker ve kök koleksiyon ekler.
func prefixCatalog(input *catalogApplyInput, shortID, name string) {
	rootKey := shortID
	prefix := func(key string) string {
		if key == "" {
			return ""
		}
		return shortID + "-" + key
	}
	for i := range input.Collections {
		c := &input.Collections[i]
		c.Key = prefix(c.Key)
		if c.ParentKey == "" {
			c.ParentKey = rootKey
		} else {
			c.ParentKey = prefix(c.ParentKey)
		}
	}
	input.Collections = append([]catalogCollectionInput{{Key: rootKey, Name: name}}, input.Collections...)
	for i := range input.Commands {
		c := &input.Commands[i]
		c.Key = prefix(c.Key)
		if c.CollectionKey == "" {
			c.CollectionKey = rootKey
		} else {
			c.CollectionKey = prefix(c.CollectionKey)
		}
	}
	for i := range input.Stacks {
		st := &input.Stacks[i]
		st.Key = prefix(st.Key)
		if st.CollectionKey == "" {
			st.CollectionKey = rootKey
		} else {
			st.CollectionKey = prefix(st.CollectionKey)
		}
		for j := range st.CommandKeys {
			st.CommandKeys[j] = prefix(st.CommandKeys[j])
		}
		for j := range st.Members {
			st.Members[j].CommandKey = prefix(st.Members[j].CommandKey)
			for k := range st.Members[j].DependsOnKeys {
				st.Members[j].DependsOnKeys[k] = prefix(st.Members[j].DependsOnKeys[k])
			}
		}
	}
}

func (p livePlatform) DeleteCatalogObject(ctx context.Context, kind, id string) error {
	var err error
	switch kind {
	case marketplace.ObjectProject:
		// Yalnız boşsa silinir: kullanıcı projeye başka bir şey eklediyse (komut, koleksiyon, yığın, HTTP istemcisi) proje yerinde kalır.
		holds, holdErr := p.s.store.ProjectHoldsObjects(ctx, id)
		if holdErr != nil {
			return holdErr
		}
		if holds {
			return nil
		}
		err = p.s.store.DeleteProject(ctx, id)
	case marketplace.ObjectCollection:
		err = p.s.store.DeleteCollection(ctx, id)
	case marketplace.ObjectCommand:
		err = p.s.store.DeleteCommand(ctx, id)
	case marketplace.ObjectStack:
		err = p.s.store.DeleteStack(ctx, id)
	default:
		return fmt.Errorf("bilinmeyen nesne türü %q", kind)
	}
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	return err
}
