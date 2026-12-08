package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/store"
)

// dockerRunShell docker Run'larının Shell değeridir (runtime.dockerShell ile aynı).
const dockerRunShell = "native/docker"

const (
	errDockerBinaryMissing = "docker binary not found (looked in PATH and ~/.orbstack/bin)"
	errNotConvertible      = "this launcher's commands are not a recognizable docker compose up or docker start"
	errStopBeforeConvert   = "stop the launcher before converting it"
	errDockerWaitForExit   = "wait_for exit is not allowed for docker launchers"
)

// catalogOverlap katalog uygulamasında docker üye çakışmalarını denetler: kayıtlı docker launcher'larına karşı
// (uygulamanın yerine geçeceği launcher hariç) ve aynı katalogdaki önceki launcher'lara karşı.
type catalogOverlap struct {
	existing  []domain.CommandDefinition
	projectID string
	claimed   map[string]string // üye anahtarı -> katalogdaki launcher adı
}

// newCatalogOverlap katalog projesini (id ya da kök yoluyla) çözer; henüz yoksa projeye ait launcher da yoktur.
func (s *Server) newCatalogOverlap(ctx context.Context, project domain.Project) (*catalogOverlap, error) {
	existing, err := s.store.Commands(ctx)
	if err != nil {
		return nil, err
	}
	overlap := &catalogOverlap{existing: existing, projectID: project.ID, claimed: map[string]string{}}
	if overlap.projectID == "" {
		projects, listErr := s.store.Projects(ctx)
		if listErr != nil {
			return nil, listErr
		}
		for _, candidate := range projects {
			if candidate.RootPath == project.RootPath {
				overlap.projectID = candidate.ID
			}
		}
	}
	return overlap, nil
}

// check key'li katalog launcher'ının üyelerini denetler ve sahipliğini kaydeder. Yerine geçeceği kayıtlı launcher
// aynı projede aynı stable_key'e ya da aynı parmak izine sahip olandır; yalnız o dışlanır.
func (o *catalogOverlap) check(key string, c domain.CommandDefinition) error {
	if c.Driver != domain.DriverDocker || c.Docker == nil {
		return nil
	}
	fingerprint := ""
	if o.projectID != "" {
		probe := c
		probe.ProjectID, probe.StableKey = o.projectID, key
		fingerprint = domain.CommandFingerprint(probe)
	}
	members := c.Docker.MemberKeys()
	for _, other := range o.existing {
		if other.Driver != domain.DriverDocker || other.Docker == nil {
			continue
		}
		if o.projectID != "" && other.ProjectID == o.projectID && ((key != "" && other.StableKey == key) || other.Fingerprint == fingerprint) {
			continue
		}
		for _, theirs := range other.Docker.MemberKeys() {
			for _, mine := range members {
				if mine == theirs {
					return fmt.Errorf("%w: %s is already managed by launcher %q", store.ErrConflict, dockerMemberLabel(mine), other.Name)
				}
			}
		}
	}
	for _, mine := range members {
		if owner, taken := o.claimed[mine]; taken {
			return fmt.Errorf("%w: %s is claimed by both launcher %q and launcher %q in this catalog", store.ErrConflict, dockerMemberLabel(mine), owner, c.Name)
		}
	}
	for _, mine := range members {
		o.claimed[mine] = c.Name
	}
	return nil
}

// dockerAPI /api/docker/* yollarını sunar.
func (s *Server) dockerAPI(w http.ResponseWriter, r *http.Request, parts []string) {
	switch {
	case len(parts) == 1 && parts[0] == "status":
		if r.Method != http.MethodGet {
			method(w)
			return
		}
		writeJSON(w, http.StatusOK, s.manager.DockerStatus())
	case len(parts) == 2 && parts[0] == "compose" && parts[1] == "inspect":
		if r.Method != http.MethodPost {
			method(w)
			return
		}
		s.inspectCompose(w, r)
	default:
		writeError(w, http.StatusNotFound, "not found")
	}
}

type composeInspectInput struct {
	Cwd             string   `json:"cwd"`
	ComposeFiles    []string `json:"compose_files,omitempty"`
	ComposeProfiles []string `json:"compose_profiles,omitempty"`
}

type composeServiceView struct {
	Name          string `json:"name"`
	Image         string `json:"image,omitempty"`
	ContainerName string `json:"container_name,omitempty"`
	Ports         []int  `json:"ports,omitempty"`
	Healthcheck   bool   `json:"healthcheck"`
}

type composeInspectView struct {
	Name     string               `json:"name"`
	Services []composeServiceView `json:"services"`
}

// inspectCompose `docker compose config` çıktısını hizmet listesi olarak döner (içe aktarma sihirbazı için).
func (s *Server) inspectCompose(w http.ResponseWriter, r *http.Request) {
	var input composeInspectInput
	if !decode(w, r, &input) {
		return
	}
	input.Cwd = strings.TrimSpace(input.Cwd)
	if input.Cwd == "" {
		writeError(w, http.StatusBadRequest, "cwd is required")
		return
	}
	cwd, err := existingDir(input.Cwd)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	project, err := s.manager.DockerComposeConfig(r.Context(), cwd, trimStrings(input.ComposeFiles), trimStrings(input.ComposeProfiles))
	if err != nil {
		writeError(w, http.StatusBadRequest, dockerConfigError(err).Error())
		return
	}
	view := composeInspectView{Name: project.Name, Services: make([]composeServiceView, 0, len(project.Services))}
	for name, service := range project.Services {
		view.Services = append(view.Services, composeServiceView{Name: name, Image: service.Image, ContainerName: service.ContainerName, Ports: service.Ports, Healthcheck: service.Healthcheck})
	}
	sort.Slice(view.Services, func(i, j int) bool { return view.Services[i].Name < view.Services[j].Name })
	writeJSON(w, http.StatusOK, view)
}

func trimStrings(values []string) []string {
	var out []string
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			out = append(out, value)
		}
	}
	return out
}

// dockerConfigError docker ikilisi bulunamadığında kullanıcıya sabit, açıklayıcı bir mesaj verir.
func dockerConfigError(err error) error {
	if strings.HasPrefix(err.Error(), "docker binary not found") {
		return errors.New(errDockerBinaryMissing)
	}
	return err
}

// prepareDockerCommand sürücü alanlarını doğrular ve kayıt için hazırlar: bilinmeyen sürücüyü ve sahipsiz docker
// bloğunu reddeder, spec'i normalleştirir, compose projesini `docker compose config` çıktısından türetir (statik
// çözümleme; daemon kapalıyken de çalışır), hizmetlerin var olduğunu denetler, Command'ı özetle doldurur ve başka bir
// docker launcher'ıyla üye çakışmasını 409 olarak döner. Docker olmayan launcher'a dokunmaz.
func (s *Server) prepareDockerCommand(ctx context.Context, v *domain.CommandDefinition) error {
	if err := s.prepareDockerFields(ctx, v); err != nil {
		return err
	}
	if v.Driver != domain.DriverDocker {
		return nil
	}
	return s.checkDockerOverlap(ctx, *v)
}

// prepareDockerFields prepareDockerCommand'ın çakışma denetimi dışındaki kısmıdır. Katalog uygulaması bunu kullanır:
// aynı katalog tekrar uygulandığında launcher kendi üyeleriyle çakışmış sayılmasın.
func (s *Server) prepareDockerFields(ctx context.Context, v *domain.CommandDefinition) error {
	if v.Driver != "" && v.Driver != domain.DriverDocker {
		return errors.New("driver must be empty or docker")
	}
	if v.Driver == "" {
		if v.Docker != nil {
			return errors.New("docker block requires driver docker")
		}
		return nil
	}
	if v.Docker != nil {
		domain.NormalizeDockerSpec(v.Docker)
	}
	if err := domain.ValidateDockerCommand(*v); err != nil {
		return err
	}
	v.LifecycleMode = "managed"
	if len(v.Docker.ComposeServices) > 0 {
		project, err := s.manager.DockerComposeConfig(ctx, v.Cwd, v.Docker.ComposeFiles, v.Docker.ComposeProfiles)
		if err != nil {
			return dockerConfigError(err)
		}
		for _, service := range v.Docker.ComposeServices {
			if _, ok := project.Services[service]; !ok {
				return fmt.Errorf("service %q is not defined in compose project %s", service, project.Name)
			}
		}
		v.Docker.ComposeProject = project.Name
	} else {
		v.Docker.ComposeProject = ""
	}
	v.Command = "docker: " + strings.Join(append(append([]string{}, v.Docker.ComposeServices...), v.Docker.Containers...), ", ")
	return nil
}

// checkDockerOverlap launcher'ın üyelerinden birini başka bir docker launcher'ı da yönetiyorsa 409 döner.
func (s *Server) checkDockerOverlap(ctx context.Context, c domain.CommandDefinition) error {
	others, err := s.store.Commands(ctx)
	if err != nil {
		return err
	}
	owned := map[string]bool{}
	for _, key := range c.Docker.MemberKeys() {
		owned[key] = true
	}
	for _, other := range others {
		if other.ID == c.ID || other.Driver != domain.DriverDocker || other.Docker == nil {
			continue
		}
		for _, key := range other.Docker.MemberKeys() {
			if owned[key] {
				return fmt.Errorf("%w: %s is already managed by launcher %q", store.ErrConflict, dockerMemberLabel(key), other.Name)
			}
		}
	}
	return nil
}

// dockerMemberLabel "service:proje/ad" ya da "container:ad" anahtarını okunur ada çevirir.
func dockerMemberLabel(key string) string {
	name := key[strings.IndexByte(key, ':')+1:]
	return name[strings.LastIndexByte(name, '/')+1:]
}

// writeCommandError doğrulama hatalarını 400, çakışmaları 409 olarak yazar.
func writeCommandError(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrConflict) {
		fail(w, err)
		return
	}
	writeError(w, http.StatusBadRequest, err.Error())
}

// recreateCommand POST /api/commands/{id}/recreate: compose yapılandırma değişikliğini bilerek uygular.
func (s *Server) recreateCommand(w http.ResponseWriter, r *http.Request, id string) {
	if !s.accepting(w) {
		return
	}
	run, err := s.manager.RecreateCommand(r.Context(), id)
	if err != nil && run == nil && !errors.Is(err, store.ErrNotFound) {
		// Uygulanamaz bir istek (compose olmayan launcher) ya da erişilemeyen Docker: hata metni olduğu gibi döner.
		if strings.HasPrefix(err.Error(), "recreate applies only") {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	respondAction(w, run, err)
}

type convertDockerInput struct {
	DryRun bool `json:"dry_run"`
}

type stackChange struct {
	StackID     string `json:"stack_id"`
	StackName   string `json:"stack_name"`
	CommandID   string `json:"command_id"`
	WaitForFrom string `json:"wait_for_from"`
	WaitForTo   string `json:"wait_for_to"`
}

type convertDockerResult struct {
	Command      domain.CommandDefinition `json:"command"`
	StackChanges []stackChange            `json:"stack_changes"`
}

// convertDocker POST /api/commands/{id}/convert-docker: external bir launcher'ı docker sürücüsüne çevirir.
// dry_run=true önizleme verir ve hiçbir şeyi değiştirmez. Docker üyelerinde "wait_for exit" anlamsız olduğundan
// o launcher'ı içeren stack üyeleri "ready"ye çevrilir.
func (s *Server) convertDocker(w http.ResponseWriter, r *http.Request, id string) {
	var input convertDockerInput
	if !decodeOptional(w, r, &input) {
		return
	}
	ctx := r.Context()
	c, err := s.store.Command(ctx, id)
	if err != nil {
		respond(w, nil, err)
		return
	}
	if c.Driver == domain.DriverDocker {
		writeError(w, http.StatusUnprocessableEntity, "launcher already uses the docker driver")
		return
	}
	spec, ok := domain.ParseDockerConversion(c)
	if !ok {
		writeError(w, http.StatusUnprocessableEntity, errNotConvertible)
		return
	}
	active, err := s.store.ActiveRunsForCommand(ctx, id)
	if err != nil {
		fail(w, err)
		return
	}
	if len(active) > 0 {
		writeError(w, http.StatusConflict, errStopBeforeConvert)
		return
	}
	c.Driver, c.Docker = domain.DriverDocker, &spec
	c.LifecycleMode, c.StopCommand, c.RestartCommand = "managed", "", ""
	if err = s.prepareDockerCommand(ctx, &c); err != nil {
		writeCommandError(w, err)
		return
	}
	if err = validateCommand(&c); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	c.UpdatedAt = time.Now().UTC()
	c.Fingerprint = domain.CommandFingerprint(c)
	stacks, err := s.store.Stacks(ctx)
	if err != nil {
		fail(w, err)
		return
	}
	var changes []stackChange
	var changed []domain.Stack
	for _, stack := range stacks {
		touched := false
		for i, member := range stack.Members {
			if member.CommandID == id && member.WaitFor == "exit" {
				changes = append(changes, stackChange{StackID: stack.ID, StackName: stack.Name, CommandID: id, WaitForFrom: "exit", WaitForTo: "ready"})
				stack.Members[i].WaitFor = "ready"
				touched = true
			}
		}
		if touched {
			stack.UpdatedAt = c.UpdatedAt
			changed = append(changed, stack)
		}
	}
	if changes == nil {
		changes = []stackChange{}
	}
	if input.DryRun {
		writeJSON(w, http.StatusOK, convertDockerResult{Command: c, StackChanges: changes})
		return
	}
	if existing, findErr := s.store.FindEquivalentCommand(ctx, c); findErr == nil && existing.ID != c.ID {
		fail(w, fmt.Errorf("%w: equivalent command already exists as %s", store.ErrConflict, existing.ID))
		return
	} else if findErr != nil && !errors.Is(findErr, store.ErrNotFound) {
		fail(w, findErr)
		return
	}
	if err = s.store.SaveCommand(ctx, &c); err != nil {
		fail(w, err)
		return
	}
	for i := range changed {
		if err = s.store.SaveStack(ctx, &changed[i]); err != nil {
			fail(w, err)
			return
		}
		s.catalog("stack.saved", changed[i])
	}
	s.catalog("command.saved", c)
	writeJSON(w, http.StatusOK, convertDockerResult{Command: c, StackChanges: changes})
}

// applyDockerView docker launcher'ının görünümünü etkin Run'dan ve Docker erişilebilirliğinden kurar; external
// dalları docker launcher'ı için hiç çalışmaz.
func makeDockerCommandView(v commandView, runs []domain.Run) commandView {
	v.Status, v.ObservedState, v.StateConfidence = "stopped", "stopped", "high"
	if len(runs) > 0 {
		last := runs[0]
		v.LastRun = &last
	}
	for _, run := range runs {
		if run.Shell != dockerRunShell || !(run.Active() || run.Status == domain.RunUnknown) {
			continue
		}
		v.ActiveRunID = run.ID
		v.Status = string(run.Status)
		v.Containers = run.Containers
		v.DockerNote = run.DockerNote
		if run.Active() {
			v.ObservedState, v.CanStop = "running", true
		} else {
			v.ObservedState = "unknown"
		}
		return v
	}
	return v
}

// decorateDockerView erişilebilirliği ekler; Docker'a ulaşılamıyorsa durum bilinmiyor demektir.
func (s *Server) decorateDockerView(v *commandView) {
	if v.Driver != domain.DriverDocker {
		return
	}
	reachable := s.manager.DockerStatus().Reachable
	v.DockerReachable = &reachable
	if !reachable {
		v.ObservedState, v.StateConfidence = "unknown", "unknown"
	}
}
