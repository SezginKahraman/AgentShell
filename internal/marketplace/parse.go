package marketplace

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// maxManifestBytes bildirim dosyasının üst sınırıdır.
const maxManifestBytes = 1 << 20

// manifestNames bir paket klasöründe aranan bildirim dosyası adlarıdır (YAML öncelikli; JSON da kabul edilir).
var manifestNames = []string{ManifestFileName, "agentshell-package.yml", "agentshell-package.json"}

// decodeGeneric YAML ya da JSON metnini genel bir değere çevirir. Yinelenen anahtar YAML'da hatadır; boş belge hatadır.
func decodeGeneric(data []byte) (any, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, errors.New("bildirim boş")
	}
	var doc any
	if trimmed[0] == '{' {
		if err := checkJSONDuplicates(trimmed); err != nil {
			return nil, fmt.Errorf("JSON okunamadı: %w", err)
		}
		decoder := json.NewDecoder(bytes.NewReader(trimmed))
		if err := decoder.Decode(&doc); err != nil {
			return nil, fmt.Errorf("JSON okunamadı: %w", err)
		}
		if decoder.More() {
			return nil, errors.New("JSON okunamadı: nesneden sonra fazladan içerik var")
		}
		return doc, nil
	}
	decoder := yaml.NewDecoder(bytes.NewReader(trimmed))
	if err := decoder.Decode(&doc); err != nil {
		return nil, fmt.Errorf("YAML okunamadı: %w", err)
	}
	// İkinci bir belge (---) sessizce yok sayılmaz: bildirimin ne olduğu belirsizleşir.
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, errors.New("YAML okunamadı: bildirimde tek bir belge olmalı (--- ile ayrılmış ikinci belge var)")
	}
	return doc, nil
}

// checkJSONDuplicates JSON'da aynı nesnede yinelenen anahtarı hata sayar (encoding/json sonuncuyu sessizce kullanır; YAML tarafı zaten reddeder).
func checkJSONDuplicates(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	var walk func(path string) error
	walk = func(path string) error {
		token, err := decoder.Token()
		if err != nil {
			return err
		}
		delim, ok := token.(json.Delim)
		if !ok {
			return nil
		}
		switch delim {
		case '{':
			seen := map[string]bool{}
			for decoder.More() {
				keyToken, err := decoder.Token()
				if err != nil {
					return err
				}
				key, _ := keyToken.(string)
				child := key
				if path != "" {
					child = path + "." + key
				}
				if seen[key] {
					return fmt.Errorf("yinelenen anahtar: %s", child)
				}
				seen[key] = true
				if err = walk(child); err != nil {
					return err
				}
			}
			_, err = decoder.Token()
			return err
		case '[':
			for i := 0; decoder.More(); i++ {
				if err := walk(fmt.Sprintf("%s[%d]", path, i)); err != nil {
					return err
				}
			}
			_, err = decoder.Token()
			return err
		}
		return nil
	}
	return walk("")
}

// ParseManifest bildirim metnini (YAML ya da JSON) katı biçimde ayrıştırır: bilinmeyen alan, yanlış tür ve geçersiz değer alan yollu sorun olur. Sorun yoksa
// yazılı Package döner. Dosyaya bakan denetimler (referans verilen dosyalar, compose, parametre başvuruları) Validate'tedir.
func ParseManifest(data []byte) (*Package, []Problem) {
	doc, err := decodeGeneric(data)
	if err != nil {
		return nil, []Problem{{Message: err.Error()}}
	}
	// Doğrulanmamış dış kaynakların (Docker Hub, MCP Registry) adları ve sürümleri kendi biçimindedir (dockerhub/<ad alanı>/<imaj>, etiket); şema denetimi için yer tutucuyla değiştirilir ve gerçek değerler
	// kendi kurallarıyla denetlenip sonda geri konur.
	externalName, externalVersion, externalProblems := externalizeIdentity(doc)
	if len(externalProblems) > 0 {
		return nil, externalProblems
	}
	if problems := validateSchema(doc); len(problems) > 0 {
		return nil, problems
	}
	encoded, err := json.Marshal(doc)
	if err != nil {
		return nil, []Problem{{Message: err.Error()}}
	}
	var pkg Package
	if err = strictDecode(encoded, &pkg); err != nil {
		return nil, []Problem{{Message: "bildirim okunamadı: " + err.Error()}}
	}
	if externalName != "" {
		pkg.Name, pkg.Version = externalName, externalVersion
	}
	return &pkg, nil
}

var (
	externalNamePattern    = regexp.MustCompile(`^(?:dockerhub|mcpregistry)/[A-Za-z0-9][A-Za-z0-9._-]*/[A-Za-z0-9][A-Za-z0-9._-]*$`)
	externalVersionPattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._+-]*$`)
)

const maxExternalNameLen, maxExternalVersionLen = 200, 128

// isExternalName adın doğrulanmamış dış kaynaklara ayrılmış bir yayıncıyla (dockerhub/, mcpregistry/) başlayıp başlamadığını söyler.
func isExternalName(name string) bool {
	return strings.HasPrefix(name, SourceDockerHub+"/") || strings.HasPrefix(name, SourceMCPRegistry+"/")
}

// externalizeIdentity belgenin adı dockerhub/ ya da mcpregistry/ ile başlıyorsa gerçek ad ve sürümü denetler, belgede şema yer tutucularıyla değiştirir ve gerçek değerleri döner; başka adlarda dokunmaz.
func externalizeIdentity(doc any) (name, version string, problems []Problem) {
	root, ok := doc.(map[string]any)
	if !ok {
		return "", "", nil
	}
	raw, _ := root["name"].(string)
	if !isExternalName(raw) {
		return "", "", nil
	}
	if len(raw) > maxExternalNameLen || !externalNamePattern.MatchString(raw) {
		problems = append(problems, Problem{Path: "name", Message: "<kaynak>/<ad alanı>/<ad> biçiminde olmalı (harf, rakam, nokta, alt çizgi ve tire)"})
	}
	version, versionOK := root["version"].(string)
	if !versionOK || version == "" || len(version) > maxExternalVersionLen || !externalVersionPattern.MatchString(version) {
		problems = append(problems, Problem{Path: "version", Message: "etiket ya da sürüm olmalı (harf, rakam, nokta, alt çizgi, artı ve tire; en çok 128 karakter)"})
	}
	if len(problems) > 0 {
		return "", "", problems
	}
	root["name"], root["version"] = "dockerhub/x", "0.0.0"
	return raw, version, nil
}

// findManifest bir paket klasöründeki bildirim dosyasının yolunu bulur.
func findManifest(dir string) (string, error) {
	for _, name := range manifestNames {
		path := filepath.Join(dir, name)
		if info, err := os.Lstat(path); err == nil {
			if !info.Mode().IsRegular() {
				return "", fmt.Errorf("%s düz bir dosya olmalı", name)
			}
			return path, nil
		}
	}
	return "", fmt.Errorf("%s bulunamadı", ManifestFileName)
}

// LoadManifest klasördeki bildirimi okur ve ParseManifest ile ayrıştırır. Sorun iletileri sunucu yolu taşımaz.
func LoadManifest(dir string) (*Package, []Problem) {
	path, err := findManifest(dir)
	if err != nil {
		return nil, []Problem{{Message: err.Error()}}
	}
	name := filepath.Base(path)
	info, err := os.Stat(path)
	if err != nil {
		return nil, []Problem{{Path: name, Message: "okunamadı: " + causeOf(err).Error()}}
	}
	if info.Size() > maxManifestBytes {
		return nil, []Problem{{Path: name, Message: fmt.Sprintf("bildirim en çok %d KiB olabilir", maxManifestBytes>>10)}}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, []Problem{{Path: name, Message: "okunamadı: " + causeOf(err).Error()}}
	}
	return ParseManifest(data)
}
