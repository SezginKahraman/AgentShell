package marketplace

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// docs/connectors.md çürümesin diye: örnek bildirimler (yaml fence'leri) gerçekten statik denetimden geçer ve şemadaki her alan 2. bölümde anılır.

const connectorsDoc = "../../docs/connectors.md"

// schemaPaths şemadaki her alanın yolunu verir: üst düzeyde "name", dizi öğelerinde "parameters[].pattern", yeteneklerde "provides[mcp].tools.writes".
func schemaPaths(t *testing.T) []string {
	t.Helper()
	var root map[string]any
	if err := json.Unmarshal(SchemaJSON(), &root); err != nil {
		t.Fatal(err)
	}
	defs, _ := root["$defs"].(map[string]any)
	var paths []string
	var walk func(node map[string]any, prefix string)
	walk = func(node map[string]any, prefix string) {
		if ref, ok := node["$ref"].(string); ok {
			target, _ := defs[ref[strings.LastIndex(ref, "/")+1:]].(map[string]any)
			walk(target, prefix)
			return
		}
		if disc, ok := node["x-discriminator"].(map[string]any); ok {
			variants, _ := disc["variants"].(map[string]any)
			// Yetenek türüne göre ayrılan alanlar "provides[app].compose" biçiminde; ortak "type" alanı "provides[].type".
			paths = append(paths, strings.TrimSuffix(prefix, "[]")+"[]."+"type")
			for name, variant := range variants {
				child, _ := variant.(map[string]any)
				walk(child, strings.TrimSuffix(prefix, "[]")+"["+name+"]")
			}
			return
		}
		props, _ := node["properties"].(map[string]any)
		for name, raw := range props {
			child, _ := raw.(map[string]any)
			if _, isConst := child["const"]; isConst && name == "type" {
				continue // yetenek türü sabiti (type): ortak alan olarak ayrıca eklenir
			}
			path := name
			if prefix != "" {
				path = prefix + "." + name
			}
			paths = append(paths, path)
			walk(child, path)
		}
		if items, ok := node["items"].(map[string]any); ok {
			walk(items, prefix+"[]")
		}
	}
	walk(root, "")
	sort.Strings(paths)
	return paths
}

// docExample bir örnek paketin dosyalarıdır (fence bilgi satırından: "yaml example-manifest <anahtar>" ve "<tür> example-file <anahtar> <dosya>").
type docExample struct {
	files map[string]string
}

// parseDocExamples belgedeki işaretli kod bloklarını örnek paketlere toplar.
func parseDocExamples(t *testing.T, text string) map[string]*docExample {
	t.Helper()
	examples := map[string]*docExample{}
	lines := strings.Split(text, "\n")
	for i := 0; i < len(lines); i++ {
		if !strings.HasPrefix(lines[i], "```") {
			continue
		}
		info := strings.Fields(strings.TrimPrefix(lines[i], "```"))
		var body []string
		j := i + 1
		for ; j < len(lines) && !strings.HasPrefix(lines[j], "```"); j++ {
			body = append(body, lines[j])
		}
		i = j
		if len(info) < 3 {
			continue
		}
		var key, file string
		switch info[1] {
		case "example-manifest":
			key, file = info[2], ManifestFileName
		case "example-file":
			if len(info) < 4 {
				t.Fatalf("example-file <anahtar> <dosya> biçiminde olmalı: %v", info)
			}
			key, file = info[2], info[3]
		default:
			continue
		}
		if examples[key] == nil {
			examples[key] = &docExample{files: map[string]string{}}
		}
		if _, dup := examples[key].files[file]; dup {
			t.Fatalf("%s/%s iki kez tanımlı", key, file)
		}
		examples[key].files[file] = strings.Join(body, "\n") + "\n"
	}
	return examples
}

func TestConnectorsDocExamplesPassStaticValidationWithZeroProblems(t *testing.T) {
	data, err := os.ReadFile(connectorsDoc)
	if err != nil {
		t.Fatal(err)
	}
	examples := parseDocExamples(t, string(data))
	for _, key := range []string{"postgres-ornek", "http-mcp-ornek", "ekip-demeti"} {
		if examples[key] == nil {
			t.Fatalf("belgede %q örneği yok", key)
		}
	}
	if len(examples) != 3 {
		t.Errorf("belgede tam üç örnek paket beklenir: %d", len(examples))
	}
	for key, example := range examples {
		dir := filepath.Join(t.TempDir(), key)
		for file, content := range example.files {
			if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, file)), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		pkg, problems := staticValidate(dir)
		if pkg == nil || len(problems) != 0 {
			t.Errorf("%s: örnek statik denetimden sorunsuz geçmeli: %+v", key, problems)
		}
	}
	// Üçüncü örnek üç yetenek türünü de taşır ve katalog demeti geçerli JSON'dur (proje, komut ve yığın içerir).
	bundle := examples["ekip-demeti"].files["catalog.json"]
	var decoded struct {
		Project  map[string]any   `json:"project"`
		Commands []map[string]any `json:"commands"`
		Stacks   []map[string]any `json:"stacks"`
	}
	if err := json.Unmarshal([]byte(bundle), &decoded); err != nil || decoded.Project == nil || len(decoded.Commands) < 2 || len(decoded.Stacks) != 1 {
		t.Errorf("katalog demeti proje, komutlar ve yığın içermeli: %v %+v", err, decoded)
	}
	pkg, _ := staticValidate(func() string {
		dir := filepath.Join(t.TempDir(), "ekip")
		for file, content := range examples["ekip-demeti"].files {
			_ = os.MkdirAll(filepath.Dir(filepath.Join(dir, file)), 0o755)
			_ = os.WriteFile(filepath.Join(dir, file), []byte(content), 0o644)
		}
		return dir
	}())
	types := map[string]bool{}
	checks := 0
	for _, capability := range pkg.Provides {
		types[capability.Type] = true
		if capability.MCP != nil {
			checks += len(capability.MCP.Checks)
		}
	}
	if !types[CapApp] || !types[CapMCP] || !types[CapCatalog] || checks == 0 {
		t.Errorf("ekip demeti app, mcp (denetimli) ve catalog içermeli: %v checks=%d", types, checks)
	}
}

// section2 belgenin "## 2." başlığından "## 3." başlığına kadar olan metnidir.
func section2(t *testing.T, text string) string {
	t.Helper()
	start := strings.Index(text, "\n## 2.")
	end := strings.Index(text, "\n## 3.")
	if start < 0 || end < start {
		t.Fatal("belgede 2. ve 3. bölüm başlıkları bulunamadı")
	}
	return text[start:end]
}

func TestConnectorsDocSectionTwoMentionsEverySchemaField(t *testing.T) {
	data, err := os.ReadFile(connectorsDoc)
	if err != nil {
		t.Fatal(err)
	}
	section := section2(t, string(data))
	paths := schemaPaths(t)
	if len(paths) < 60 {
		t.Fatalf("şema yolları eksik çıktı: %d", len(paths))
	}
	for _, path := range paths {
		if !regexp.MustCompile("`" + regexp.QuoteMeta(path) + "`").MatchString(section) {
			t.Errorf("2. bölüm şema alanını anmıyor: %s", path)
		}
	}
	// Belgenin başlıca iddiaları kodla tutarlı kalsın: ayrılmış komut ve izinli alt komutlar.
	if !strings.Contains(string(data), "`connector-notes`") || SelfCommand != "agentshell" || len(selfSubcommands) != 1 || selfSubcommands[0] != "connector-notes" {
		t.Error("belge `command: agentshell` davranışını kodla aynı anlatmalı (yalnız connector-notes)")
	}
	for _, icon := range Icons {
		if !strings.Contains(section, "`"+icon+"`") {
			t.Errorf("simge kümesi belgede eksik: %s", icon)
		}
	}
}

// paramFlagPattern "agentshell pkg test <ad> ... --param K=V" satırlarındaki ad ve anahtarları yakalar.
var paramFlagPattern = regexp.MustCompile(`--param[ =]([A-Za-z_][A-Za-z0-9_]*)=`)

// TestConnectorsDocPkgParamsBelongToTheNamedExamplePackage belgedeki her `agentshell pkg ... --param K=V` ve
// package_test `parameters` anahtarının, adı geçen ÖRNEK paketin bildirdiği gizli olmayan bir parametre olmasını ister.
func TestConnectorsDocPkgParamsBelongToTheNamedExamplePackage(t *testing.T) {
	data, err := os.ReadFile(connectorsDoc)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	examples := parseDocExamples(t, text)
	declared := map[string]map[string]bool{}
	for key, example := range examples {
		dir := filepath.Join(t.TempDir(), key)
		for file, content := range example.files {
			_ = os.MkdirAll(filepath.Dir(filepath.Join(dir, file)), 0o755)
			_ = os.WriteFile(filepath.Join(dir, file), []byte(content), 0o644)
		}
		pkg, _ := staticValidate(dir)
		if pkg == nil {
			t.Fatalf("%s okunamadı", key)
		}
		names := map[string]bool{}
		for _, param := range pkg.Parameters {
			if param.Type != "secret" {
				names[param.Name] = true
			}
		}
		// Belgede paket adı "acme/<anahtar>" olarak yazılır.
		declared["acme/"+key] = names
	}
	checked := 0
	for _, line := range strings.Split(text, "\n") {
		var name string
		keys := []string{}
		switch {
		case strings.HasPrefix(line, "agentshell pkg test ") && strings.Contains(line, "--param"):
			fields := strings.Fields(strings.TrimPrefix(line, "agentshell pkg test "))
			name = fields[0]
			for _, match := range paramFlagPattern.FindAllStringSubmatch(line, -1) {
				keys = append(keys, match[1])
			}
		case strings.HasPrefix(line, `{ "tool": "package_test"`) && strings.Contains(line, `"parameters"`):
			var call struct {
				Arguments struct {
					Path       string            `json:"path"`
					Parameters map[string]string `json:"parameters"`
				} `json:"arguments"`
			}
			if err := json.Unmarshal([]byte(line), &call); err != nil {
				t.Fatalf("package_test örneği geçerli JSON olmalı: %v: %s", err, line)
			}
			name = call.Arguments.Path
			for key := range call.Arguments.Parameters {
				keys = append(keys, key)
			}
		default:
			continue
		}
		names, known := declared[name]
		if !known {
			t.Errorf("parametre veren örnek %q, belgedeki üç örnek paketten biri olmalı: %s", name, line)
			continue
		}
		for _, key := range keys {
			checked++
			if !names[key] {
				t.Errorf("%s paketi %q adlı gizli olmayan bir parametre bildirmiyor: %s", name, key, line)
			}
		}
	}
	if checked == 0 {
		t.Error("belgede parametreli pkg test örneği bulunamadı")
	}
}
