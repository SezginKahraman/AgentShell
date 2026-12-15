package marketplace

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/agentshell/agentshell/internal/domain"
)

// "Ham imajı tarife çevir" (M3.3): çalışan (hazır) bir Docker Hub ham imaj örneğinden yerel bir tarif yazar. Yalnız yerel paket klasörüne yazar; hiçbir şey kurmaz, yayınlamaz, itmez. Var olan bir adı
// asla ezmez. Örneğin ENV değerleri parametre varsayılanı olur; gizli görünen anahtarlar (M2.3 anahtar kuralı) varsayılansız gizli parametre olur ve değerleri HİÇBİR yere yazılmaz.

// Hatalar.
var (
	// ErrRecipeNotAllowed yalnız hazır bir ham imaj (Docker Hub) örneğinin tarife çevrilebildiğini söyler.
	ErrRecipeNotAllowed = errors.New("yalnız hazır durumdaki bir ham imaj (Docker Hub) örneği tarife çevrilebilir")
	// ErrRecipeExists aynı adlı bir paketin zaten var olduğunu söyler (üzerine yazılmaz).
	ErrRecipeExists = errors.New("bu adla bir paket zaten var: başka bir ad seç (var olan tarifin üzerine yazılmaz)")
)

// RecipeMessage ajana ve panele dönen sabit sonuç metnidir.
const RecipeMessage = "Tarif Yerel kaynağa yazıldı; kurmak için kullanıcı onayı gerekir."

// RecipeResult çevirmenin sonucudur (sunucu yolu içermez).
type RecipeResult struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Source  string `json:"source"`
	Message string `json:"message"`
}

var recipeNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*/[a-z0-9][a-z0-9-]*$`)

// RecipeFromInstance bir ham imaj örneğinden yerel bir tarif yazar. name <yayıncı>/<ad> biçimindedir.
func (s *Service) RecipeFromInstance(ctx context.Context, instanceID, name string) (RecipeResult, error) {
	instance, err := s.Instance(ctx, instanceID)
	if err != nil {
		return RecipeResult{}, err
	}
	if instance.Source != SourceDockerHub || instance.Status != domain.PackageReady {
		return RecipeResult{}, ErrRecipeNotAllowed
	}
	if len(name) > 100 || !recipeNamePattern.MatchString(name) || strings.HasPrefix(name, "agentshell/") || isExternalName(name) {
		return RecipeResult{}, fmt.Errorf("%w: ad <yayıncı>/<ad> biçiminde olmalı (küçük harf, rakam ve tire; agentshell/, dockerhub/ ve mcpregistry/ ayrılmıştır)", ErrBadParameter)
	}
	root := s.cfg.Registry.LocalDir()
	if root == "" {
		return RecipeResult{}, errors.New("yerel paket klasörü belirlenemedi")
	}
	if _, describeErr := s.cfg.Registry.Describe(ctx, name, "", ""); describeErr == nil {
		return RecipeResult{}, ErrRecipeExists
	}
	folder := strings.ReplaceAll(name, "/", "-")
	final := filepath.Join(root, folder)
	if _, statErr := os.Lstat(final); statErr == nil {
		return RecipeResult{}, ErrRecipeExists
	}
	image, err := s.instanceImage(instance)
	if err != nil {
		return RecipeResult{}, err
	}
	pkg, compose, err := recipePackage(name, image, instance.Params)
	if err != nil {
		return RecipeResult{}, err
	}
	manifest, err := yamlOf(pkg)
	if err != nil {
		return RecipeResult{}, err
	}
	readme := recipeReadme(name, image)
	if err = os.MkdirAll(root, 0o755); err != nil {
		return RecipeResult{}, fmt.Errorf("yerel paket klasörü oluşturulamadı: %v", causeOf(err))
	}
	// Önce gizli bir geçici klasöre yazılıp doğrulanır (yerel kaynak gizli klasörleri taramaz), sonra yerine taşınır.
	tmp, err := os.MkdirTemp(root, ".tarif-")
	if err != nil {
		return RecipeResult{}, fmt.Errorf("tarif yazılamadı: %v", causeOf(err))
	}
	defer os.RemoveAll(tmp)
	for file, data := range map[string][]byte{ManifestFileName: manifest, "compose.yaml": compose, "README.md": []byte(readme)} {
		if err = os.WriteFile(filepath.Join(tmp, file), data, 0o644); err != nil {
			return RecipeResult{}, fmt.Errorf("tarif yazılamadı: %v", causeOf(err))
		}
	}
	if problems := Validate(tmp); len(problems) > 0 {
		return RecipeResult{}, &ProblemsError{Name: name, Problems: problems}
	}
	if _, statErr := os.Lstat(final); statErr == nil {
		return RecipeResult{}, ErrRecipeExists
	}
	if err = os.Rename(tmp, final); err != nil {
		return RecipeResult{}, fmt.Errorf("tarif yazılamadı: %v", causeOf(err))
	}
	return RecipeResult{Name: name, Version: pkg.Version, Source: SourceLocal, Message: RecipeMessage}, nil
}

// instanceImage örnek klasöründeki compose dosyasından app servisinin sabitlenmiş imajını okur.
func (s *Service) instanceImage(instance domain.PackageInstance) (string, error) {
	data, err := readInside(s.instanceDir(instance.ShortID), "compose.yaml")
	if err != nil {
		return "", fmt.Errorf("örnek compose dosyası okunamadı: %v", err)
	}
	var doc struct {
		Services map[string]struct {
			Image string `yaml:"image"`
		} `yaml:"services"`
	}
	if err = yaml.NewDecoder(bytes.NewReader(data)).Decode(&doc); err != nil || doc.Services[dockerService].Image == "" {
		return "", errors.New("örnek compose dosyasında imaj bulunamadı")
	}
	return doc.Services[dockerService].Image, nil
}

// recipeParamName bir ortam değişkeni anahtarından parametre adı üretir: geçerli ve ayrılmış değilse anahtarın kendisi, değilse ENV_ öneki.
func recipeParamName(key string, taken map[string]bool) string {
	name := key
	if !regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`).MatchString(name) || reserved(name) || name == paramPorts || name == paramEnv || name == paramVolumePath {
		name = "ENV_" + strings.TrimLeft(key, "_")
		if len(name) > 64 {
			name = name[:64]
		}
	}
	base := name
	for i := 2; taken[name]; i++ {
		name = fmt.Sprintf("%s_%d", base, i)
	}
	taken[name] = true
	return name
}

// recipePackage örnek ayarlarından tarif bildirimini ve compose dosyasını üretir. Gizli görünen anahtarların değerleri hiçbir yere yazılmaz.
func recipePackage(name, image string, params map[string]string) (*Package, []byte, error) {
	spec, err := parseDockerParams(params)
	if err != nil {
		return nil, nil, err
	}
	publisher := name[:strings.Index(name, "/")]
	short := name[strings.Index(name, "/")+1:]
	pkg := &Package{
		APIVersion: APIVersion, Kind: KindPackage, Name: name, Version: "1.0.0", Title: short, Description: "Ham imajdan türetilmiş tarif: " + image, Publisher: publisher,
		Tags: []string{"docker-hub", "tarif"}, Icon: "package", Requires: Requires{Docker: true},
		Permissions: Permissions{Network: []string{"127.0.0.1 (yayınlanan portlar)", "konteyner internete erişebilir"}},
	}
	service := map[string]any{"image": image, "restart": "no"}
	taken := map[string]bool{}
	if len(spec.env) > 0 {
		env := map[string]string{}
		for _, pair := range spec.env {
			if len(pkg.Parameters) >= 50 {
				break // şema parametre sayısını sınırlar; kalan anahtarlar tarife yazılmaz
			}
			param := recipeParamName(pair.key, taken)
			if pair.secret {
				// Gizli parametre adı kurulumdaki gibi ENV_<ANAHTAR> olur (ayrılmış adlarla çakışmaz).
				taken[param] = false
				param = recipeParamName(secretEnvParam(pair.key), taken)
				pkg.Parameters = append(pkg.Parameters, Parameter{Name: param, Type: ParamSecret, Description: "Kaynak örnekte " + pair.key + " ortam değişkeni için bir değer girilmişti; gizli göründüğü için değer tarife yazılmadı."})
			} else {
				required := false
				pkg.Parameters = append(pkg.Parameters, Parameter{Name: param, Type: ParamString, Default: pair.value, Required: &required, Description: pair.key + " ortam değişkeni (kaynak örnekteki değer varsayılandır)."})
			}
			env[pair.key] = "${" + param + "}"
		}
		if len(env) > 0 {
			service["environment"] = env
		}
	}
	app := &AppCapability{Compose: "compose.yaml", Services: []string{dockerService}, StopPolicy: "stop"}
	if len(spec.ports) > 0 {
		ports := make([]string, len(spec.ports))
		connection := map[string]string{}
		for i, port := range spec.ports {
			ports[i] = port.compose()
			if port.proto == "tcp" {
				if len(app.Ready) == 0 {
					app.Ready = []Ready{{Service: dockerService, Kind: ReadyTCP, Port: port.container, TimeoutSeconds: 60}}
				}
				connection[fmt.Sprintf("PORT_%d", port.container)] = fmt.Sprintf("${port:%s:%d}", dockerService, port.container)
			}
		}
		service["ports"] = ports
		if len(connection) > 0 {
			app.Connection = connection
		}
	}
	doc := map[string]any{"services": map[string]any{dockerService: service}}
	if spec.volumePath != "" {
		service["volumes"] = []string{dockerVolume + ":" + spec.volumePath}
		doc["volumes"] = map[string]any{dockerVolume: map[string]any{}}
	}
	compose, err := yaml.Marshal(doc)
	if err != nil {
		return nil, nil, err
	}
	pkg.Provides = []Capability{{Type: CapApp, ID: "app", App: app}}
	return pkg, compose, nil
}

func recipeReadme(name, image string) string {
	return "# " + name + "\n\nBu tarif AgentShell'de çalışan bir Docker Hub ham imajından türetildi.\n\n- İmaj (özete sabitlenmiş): `" + image + "`\n- Portlar yalnız 127.0.0.1 üzerinden yayınlanır.\n" +
		"- Gizli görünen ortam değişkenleri gizli parametredir; değerleri bu tarife yazılmadı, kurarken panelde girilir.\n\nKurulum her zaman kullanıcı onayı ister.\n"
}

// LocalDir varsayılan yerel kaynak klasörüdür (tarif buraya yazılır).
func (r *Registry) LocalDir() string { return r.cfg.LocalDir }
