package marketplace

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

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
		decoder := json.NewDecoder(bytes.NewReader(trimmed))
		if err := decoder.Decode(&doc); err != nil {
			return nil, fmt.Errorf("JSON okunamadı: %w", err)
		}
		return doc, nil
	}
	if err := yaml.Unmarshal(trimmed, &doc); err != nil {
		return nil, fmt.Errorf("YAML okunamadı: %w", err)
	}
	return doc, nil
}

// ParseManifest bildirim metnini (YAML ya da JSON) katı biçimde ayrıştırır: bilinmeyen alan, yanlış tür ve geçersiz değer alan yollu sorun olur. Sorun yoksa
// yazılı Package döner. Dosyaya bakan denetimler (referans verilen dosyalar, compose, parametre başvuruları) Validate'tedir.
func ParseManifest(data []byte) (*Package, []Problem) {
	doc, err := decodeGeneric(data)
	if err != nil {
		return nil, []Problem{{Message: err.Error()}}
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
	return &pkg, nil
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

// LoadManifest klasördeki bildirimi okur ve ParseManifest ile ayrıştırır.
func LoadManifest(dir string) (*Package, []Problem) {
	path, err := findManifest(dir)
	if err != nil {
		return nil, []Problem{{Path: filepath.Base(dir), Message: err.Error()}}
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, []Problem{{Message: err.Error()}}
	}
	if info.Size() > maxManifestBytes {
		return nil, []Problem{{Path: filepath.Base(path), Message: fmt.Sprintf("bildirim en çok %d KiB olabilir", maxManifestBytes>>10)}}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, []Problem{{Message: err.Error()}}
	}
	return ParseManifest(data)
}
