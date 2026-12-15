package marketplace

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/agentshell/agentshell/internal/domain"
)

// Kurulum sayfasının (panel) gösterdiği özet: paketin ne çalıştıracağı (servisler, imajlar, portlar), katalog komutları ve gereksinimlerin ŞU ANKİ durumu. Yalnız okur; hiçbir şey
// indirmez ya da başlatmaz.

// SheetService bir app yeteneğinin tek servisidir.
type SheetService struct {
	Capability string   `json:"capability"`
	Name       string   `json:"name"`
	Image      string   `json:"image,omitempty"`
	Ports      []string `json:"ports,omitempty"`
	Volumes    []string `json:"volumes,omitempty"`
}

// SheetCommand katalog demetinin oluşturacağı bir komuttur (keyfi kabuk komutu olduğu için kurulumdan önce gösterilir).
type SheetCommand struct {
	Capability string `json:"capability"`
	Name       string `json:"name"`
	Command    string `json:"command"`
}

// RequirementState bir gereksinimin durumudur.
type RequirementState struct {
	Label  string `json:"label"`
	Met    bool   `json:"met"`
	Detail string `json:"detail,omitempty"`
}

// SheetConnector bir MCP bağlayıcısının çalıştıracağı şeydir: stdio için komut ve argümanlar, http için adres; başlık ve ortam yalnız ADLARIYLA (değerler asla). Gizli parametre başvurusu
// "<gizli: AD>" olarak gösterilir; gizli olmayan parametreler verilen (ya da varsayılan) değerle çözülür, değeri olmayan "<AD>" kalır.
type SheetConnector struct {
	Capability  string   `json:"capability"`
	Transport   string   `json:"transport"`
	Command     string   `json:"command,omitempty"`
	Args        []string `json:"args,omitempty"`
	URL         string   `json:"url,omitempty"`
	HeaderNames []string `json:"header_names,omitempty"`
	EnvNames    []string `json:"env_names,omitempty"`
	Allow       []string `json:"allow,omitempty"`
	Writes      []string `json:"writes,omitempty"`
	Expose      string   `json:"expose"`
}

// Sheet paketin kurulum sayfası özetidir.
type Sheet struct {
	Requirements []RequirementState `json:"requirements"`
	Services     []SheetService     `json:"services"`
	Commands     []SheetCommand     `json:"commands"`
	Connectors   []SheetConnector   `json:"connectors"`
	// Unverified kaynağın doğrulanmamış olduğunu söyler; Warnings kurulum sayfasında belirgin gösterilen sabit uyarılardır (doğrulanmamış kaynak, latest etiketi, parametre sorunu).
	Unverified bool     `json:"unverified"`
	Warnings   []string `json:"warnings"`
	// Versions seçilebilir sürümlerdir (Docker Hub etiketleri), Version şu an seçili olandır.
	Versions []string `json:"versions"`
	Version  string   `json:"version,omitempty"`
}

// Sheet verilen paketin kurulum özetini varsayılan parametrelerle üretir (bkz. SheetWith).
func (s *Service) Sheet(ctx context.Context, source, name, version string) (Sheet, error) {
	return s.SheetWith(ctx, source, name, version, nil)
}

// SheetWith kurulum özetini üretir; params gizli olmayan parametre değerleridir (bekleyen isteğin ya da formun değerleri): komut satırı ve adres onayda neye çözüleceğiyle gösterilir.
// Paket geçersizse yine döner (servisler okunabildiği kadar).
func (s *Service) SheetWith(ctx context.Context, source, name, version string, params map[string]string) (Sheet, error) {
	// Gizli görünen ENV anahtarlarının değerleri özete hiç girmez (ayrılır ve atılır): özet yalnız anahtar adlarını bilir.
	if public, _, splitErr := splitSecretEnv(params); splitErr == nil {
		params = public
	}
	detail, err := s.cfg.Registry.DescribeWith(ctx, name, source, version, params)
	sheet := Sheet{Requirements: []RequirementState{}, Services: []SheetService{}, Commands: []SheetCommand{}, Connectors: []SheetConnector{}, Warnings: []string{}, Versions: []string{}}
	if errors.Is(err, ErrBadParameter) {
		// Girilen değerler geçersiz: özet varsayılanlarla gösterilir ve sorun uyarı olur (kullanıcı formu düzeltebilir).
		sheet.Warnings = append(sheet.Warnings, s.Scrub(err.Error()))
		detail, err = s.cfg.Registry.DescribeWith(ctx, name, source, version, nil)
	}
	if err != nil {
		return Sheet{}, err
	}
	sheet.Unverified, sheet.Warnings, sheet.Version = !detail.Verified, append(sheet.Warnings, detail.Warnings...), detail.Version
	if len(detail.Versions) > 0 {
		sheet.Versions = detail.Versions
	}
	if keys := sensitiveEnvKeys(params); len(keys) > 0 && source == SourceDockerHub {
		sheet.Warnings = append(sheet.Warnings, "ENV içinde gizli görünen anahtar var ("+strings.Join(keys, ", ")+"): değeri gizli saklanır (yalnız örneğin .env dosyasında), ajanlara ve compose dosyasına yazılmaz.")
	}
	if detail.Manifest == nil {
		return sheet, nil
	}
	sheet.Requirements = s.requirementStates(ctx, detail.Manifest)
	for _, capability := range detail.Manifest.Provides {
		switch capability.Type {
		case CapApp:
			sheet.Services = append(sheet.Services, appServices(detail.Dir, capability)...)
		case CapCatalog:
			sheet.Commands = append(sheet.Commands, catalogCommands(detail.Dir, capability)...)
		case CapMCP:
			sheet.Connectors = append(sheet.Connectors, connectorSummary(detail.Manifest, capability, params))
		}
	}
	return sheet, nil
}

// requirementStates gereksinimleri tek tek değerlendirir (checkRequirements'in toplu hatası yerine panelde gösterilecek durum listesi).
func (s *Service) requirementStates(ctx context.Context, pkg *Package) []RequirementState {
	states := []RequirementState{}
	if pkg.Requires.Docker {
		state := RequirementState{Label: "Docker", Met: true}
		if err := s.cfg.Platform.DockerAvailable(ctx); err != nil {
			state.Met, state.Detail = false, s.Scrub(err.Error())
		}
		states = append(states, state)
	}
	if text := pkg.Requires.AgentShell; text != "" {
		state := RequirementState{Label: "AgentShell " + text, Met: true}
		if rng, err := ParseRange(text); err == nil && s.cfg.Version != "" {
			if current, perr := ParseVersion(s.cfg.Version); perr == nil && !rng.Satisfies(current) {
				state.Met, state.Detail = false, fmt.Sprintf("kurulu sürüm %s", s.cfg.Version)
			}
		}
		states = append(states, state)
	}
	for _, binary := range pkg.Requires.Binaries {
		state := RequirementState{Label: binary + " (komut)", Met: true}
		if _, err := s.cfg.LookPath(binary); err != nil {
			state.Met, state.Detail = false, "PATH'te bulunamadı"
		}
		states = append(states, state)
	}
	if len(pkg.Requires.Packages) > 0 {
		instances, _ := s.cfg.Repo.PackageInstances(ctx)
		instances = withoutTests(instances)
		for _, req := range pkg.Requires.Packages {
			label := "Kurulu paket: " + req.Name
			if req.Version != "" {
				label += " " + req.Version
			}
			state := RequirementState{Label: label, Met: hasInstalled(instances, req)}
			if !state.Met {
				state.Detail = "kurulu değil ya da hazır değil"
			}
			states = append(states, state)
		}
	}
	return states
}

// appServices bir app yeteneğinin listelenen servislerini compose dosyasından okur (imaj, yayınlanan portlar, birimler). Okunamazsa yalnız servis adları döner.
func appServices(dir string, capability Capability) []SheetService {
	app := capability.App
	out := make([]SheetService, 0, len(app.Services))
	var doc struct {
		Services map[string]struct {
			Image   string `yaml:"image"`
			Ports   []any  `yaml:"ports"`
			Volumes []any  `yaml:"volumes"`
		} `yaml:"services"`
	}
	if data, err := readInside(dir, app.Compose); err == nil {
		_ = yaml.NewDecoder(bytes.NewReader(data)).Decode(&doc)
	}
	for _, name := range app.Services {
		service := SheetService{Capability: capability.ID, Name: name}
		if spec, ok := doc.Services[name]; ok {
			service.Image = spec.Image
			for _, port := range spec.Ports {
				service.Ports = append(service.Ports, describePort(port))
			}
			for _, volume := range spec.Volumes {
				service.Volumes = append(service.Volumes, describeVolume(volume))
			}
		}
		out = append(out, service)
	}
	return out
}

// describePort bir compose port girdisini panelde okunur yazar. Yalnız loopback'e bağlı port "Yalnız bu makineden" diye anılır; host_ip yok ya da 0.0.0.0 ise ağdaki herkese açıktır ve
// bu açıkça yazılır (onay ekranındaki en önemli bilgi). Ana makine portu sabit değilse "port kurulumda atanır" denir; sabitse o numara yazılır.
func describePort(value any) string {
	var hostIP, published, target string
	switch port := value.(type) {
	case string:
		hostIP, published, target = splitShortPort(port)
	case map[string]any:
		hostIP, published, target = field(port["host_ip"]), field(port["published"]), field(port["target"])
	default:
		return strings.TrimSpace(fmt.Sprint(value))
	}
	if target == "" {
		return "tanımsız port"
	}
	scope := "Ağdaki herkese açık"
	if hostIP == "127.0.0.1" || hostIP == "::1" || hostIP == "localhost" {
		scope = "Yalnız bu makineden"
	}
	if published == "" {
		return fmt.Sprintf("%s · port kurulumda atanır → %s", scope, target)
	}
	return fmt.Sprintf("%s · %s → %s", scope, published, target)
}

// field uzun söz diziminde eksik (nil) alanı boş yazıya çevirir; böylece "<nil>" hiçbir zaman görünmez.
func field(value any) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(value))
}

// splitShortPort kısa söz dizimini ("127.0.0.1:8080:80/tcp", "8080:80", "5432", "127.0.0.1::5432") parçalar.
func splitShortPort(port string) (hostIP, published, target string) {
	port = strings.TrimSpace(port)
	if slash := strings.Index(port, "/"); slash >= 0 {
		port = port[:slash]
	}
	parts := strings.Split(port, ":")
	switch len(parts) {
	case 1:
		return "", "", parts[0]
	case 2:
		return "", parts[0], parts[1]
	default:
		return strings.Join(parts[:len(parts)-2], ":"), parts[len(parts)-2], parts[len(parts)-1]
	}
}

// describeVolume bir compose birim girdisini okunur yazar: adlandırılmış birim "Veri birimi ad → hedef", ana makine klasörü "Klasör yol → hedef".
func describeVolume(value any) string {
	var source, target, kind string
	switch volume := value.(type) {
	case string:
		parts := strings.Split(strings.TrimSpace(volume), ":")
		if len(parts) == 1 {
			return fmt.Sprintf("Veri birimi (adsız) → %s", parts[0])
		}
		source, target = parts[0], parts[1]
	case map[string]any:
		source, target, kind = field(volume["source"]), field(volume["target"]), field(volume["type"])
	default:
		return strings.TrimSpace(fmt.Sprint(value))
	}
	if target == "" {
		return "tanımsız birim"
	}
	if source == "" {
		return fmt.Sprintf("Veri birimi (adsız) → %s", target)
	}
	if kind == "bind" || strings.HasPrefix(source, "/") || strings.HasPrefix(source, "~") || strings.HasPrefix(source, ".") {
		return fmt.Sprintf("Klasör %s → %s", source, target)
	}
	return fmt.Sprintf("Veri birimi %s → %s", source, target)
}

// catalogCommands katalog demetinin komutlarını okur (ad ve kabuk komutu).
func catalogCommands(dir string, capability Capability) []SheetCommand {
	data, err := readInside(dir, capability.Catalog.Bundle)
	if err != nil {
		return nil
	}
	var bundle struct {
		Commands []struct {
			Name    string `json:"name"`
			Command string `json:"command"`
		} `json:"commands"`
	}
	if json.Unmarshal(data, &bundle) != nil {
		return nil
	}
	out := make([]SheetCommand, 0, len(bundle.Commands))
	for _, command := range bundle.Commands {
		out = append(out, SheetCommand{Capability: capability.ID, Name: strings.TrimSpace(command.Name), Command: command.Command})
	}
	return out
}

// Objects bir örneğin oluşturduğu nesnelerin kayıtlarını verir (panelde bağlantılı liste için).
func (s *Service) Objects(ctx context.Context, id string) ([]domain.PackageObject, error) {
	instance, err := s.Instance(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.cfg.Repo.PackageObjects(ctx, instance.ID)
}
