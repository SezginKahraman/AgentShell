package marketplace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func with(files map[string]string, name, content string) map[string]string {
	out := map[string]string{}
	for k, v := range files {
		out[k] = v
	}
	out[name] = content
	return out
}

func TestValidateAcceptsAValidPackage(t *testing.T) {
	if problems := Validate(writePackage(t, validFiles())); len(problems) != 0 {
		t.Fatalf("sorun: %v", problems)
	}
}

func TestValidateReferencedFilesStayInsideThePackage(t *testing.T) {
	manifest := func(compose string) string {
		return strings.Replace(validManifest, "compose: compose.yaml", "compose: "+compose, 1)
	}
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "evil.yaml"), []byte(validCompose), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct {
		files   map[string]string
		message string
	}{
		"eksik dosya": {map[string]string{"agentshell-package.yaml": manifest("missing.yaml")}, "dosya bulunamadı: missing.yaml"},
		"üst klasör":  {map[string]string{"agentshell-package.yaml": manifest("../x.yaml")}, "paket klasörünün dışına çıkıyor"},
		"iç içe üst":  {map[string]string{"agentshell-package.yaml": manifest("a/../../x.yaml")}, "paket klasörünün dışına çıkıyor"},
		"mutlak yol":  {map[string]string{"agentshell-package.yaml": manifest("/etc/passwd")}, "göreli bir yol olmalı"},
		"klasör":      {map[string]string{"agentshell-package.yaml": manifest("sub"), "sub/x": "y"}, "düz bir dosya olmalı"},
	}
	for name, tc := range cases {
		problems := Validate(writePackage(t, tc.files))
		if !has(problems, "provides[0].compose", tc.message) {
			t.Errorf("%s: %v", name, problems)
		}
	}
	// Dışarı işaret eden sembolik bağ: hem yol çözümlemesinde hem paket taramasında reddedilir.
	dir := writePackage(t, map[string]string{"agentshell-package.yaml": manifest("link.yaml")})
	if err := os.Symlink(filepath.Join(outside, "evil.yaml"), filepath.Join(dir, "link.yaml")); err != nil {
		t.Fatal(err)
	}
	problems := Validate(dir)
	if !has(problems, "provides[0].compose", "dışına çıkıyor") || !has(problems, "link.yaml", "sembolik bağ kabul edilmez") {
		t.Errorf("sembolik bağ: %v", problems)
	}
	// Paket içine işaret eden bağ da kabul edilmez.
	inner := writePackage(t, validFiles())
	if err := os.Symlink(filepath.Join(inner, "compose.yaml"), filepath.Join(inner, "alias.yaml")); err != nil {
		t.Fatal(err)
	}
	if !has(Validate(inner), "alias.yaml", "sembolik bağ kabul edilmez") {
		t.Error("iç bağ reddedilmeli")
	}
}

func TestValidateComposeFile(t *testing.T) {
	for name, tc := range map[string]struct {
		compose string
		path    string
		message string
	}{
		"servis yok":         {"services:\n  cache:\n    image: redis:7\n", "provides[0].services[0]", `compose dosyasında böyle bir servis yok: "db" (var olanlar: cache)`},
		"services boş":       {"version: '3'\n", "provides[0].compose", "compose dosyasında services yok"},
		"bozuk":              {"services: [", "provides[0].compose", "ayrıştırılamadı"},
		"bilinmeyen başvuru": {"services:\n  db:\n    image: x\n    environment:\n      A: ${NOPE}\n", "compose.yaml: services.db.environment.A", "bir parametreye çözülmüyor"},
		"port başvurusu":     {"services:\n  db:\n    image: x\n    ports: [\"${port:db:5432}:5432\"]\n", "compose.yaml: services.db.ports[0]", "burada kullanılamaz"},
		"geçersiz biçim":     {"services:\n  db:\n    image: x\n    command: ${A b}\n", "compose.yaml: services.db.command", "geçersiz"},
	} {
		problems := Validate(writePackage(t, with(validFiles(), "compose.yaml", tc.compose)))
		if !has(problems, tc.path, tc.message) {
			t.Errorf("%s: %v", name, problems)
		}
	}
}

func TestValidateTemplateReferences(t *testing.T) {
	edit := func(old, new string) []Problem {
		return Validate(writePackage(t, with(validFiles(), "agentshell-package.yaml", strings.Replace(validManifest, old, new, 1))))
	}
	for name, tc := range map[string]struct {
		old, new string
		path     string
		message  string
	}{
		"bilinmeyen parametre": {"${DB_NAME}", "${NOPE}", "provides[0].connection.DATABASE_URL", `${NOPE} bir parametreye çözülmüyor: "NOPE" tanımlı değil`},
		"bilinmeyen servis":    {"${port:db:5432}", "${port:web:5432}", "provides[0].connection.DATABASE_URL", `"web" servisi bu yeteneğin services listesinde yok`},
		"eksik port":           {"${port:db:5432}", "${port:db}", "provides[0].connection.DATABASE_URL", "${port:<servis>:<port>} biçiminde olmalı"},
		"yasak sıfır port":     {"${port:db:5432}", "${port:db:0}", "provides[0].connection.DATABASE_URL", "port 1-65535"},
		"bilinmeyen biçim":     {"${DB_NAME}", "${DB NAME}", "provides[0].connection.DATABASE_URL", "yalnız ${AD}, ${AD:-varsayılan} ve ${port:<servis>:<port>} biçimleri vardır"},
		"varsayılanlı geçerli": {"${DB_NAME}", "${DB_NAME:-app}", "", ""},
		"hazır servisi yok":    {"- service: db\n        kind: docker_health", "- service: web\n        kind: docker_health", "provides[0].ready[0].service", `"web" servisi bu yeteneğin services listesinde yok`},
		"tcp portu":            {"kind: docker_health", "kind: tcp", "provides[0].ready[0].port", "tcp denetimi için konteyner portu zorunlu"},
		"log metni":            {"kind: docker_health", "kind: log", "provides[0].ready[0].contains", "log denetimi için aranan metin zorunlu"},
		"yol yalnız http":      {"kind: docker_health", "kind: docker_health\n        path: /x", "provides[0].ready[0].path", "yol yalnız http denetiminde olur"},
	} {
		problems := edit(tc.old, tc.new)
		if tc.path == "" {
			if len(problems) != 0 {
				t.Errorf("%s: sorun beklenmiyordu: %v", name, problems)
			}
			continue
		}
		if !has(problems, tc.path, tc.message) {
			t.Errorf("%s: %v", name, problems)
		}
	}
}

func TestValidateParametersRequiresAndMeta(t *testing.T) {
	edit := func(old, new string) []Problem {
		return Validate(writePackage(t, with(validFiles(), "agentshell-package.yaml", strings.Replace(validManifest, old, new, 1))))
	}
	for name, tc := range map[string]struct {
		old, new string
		path     string
		message  string
	}{
		"gizli varsayılan":    {"    type: secret\n    description: Veritabanı parolası", "    type: secret\n    default: hunter2\n    description: x", "parameters[0].default", "gizli parametrenin varsayılanı olamaz"},
		"choice seçeneksiz":   {"  - name: DB_NAME\n    type: string\n    default: app", "  - name: DB_NAME\n    type: choice\n    default: app", "parameters[1].choices", "choice türünde seçenek listesi gerekli"},
		"seçenek dışı":        {"  - name: DB_NAME\n    type: string\n    default: app", "  - name: DB_NAME\n    type: choice\n    choices: [a, b]\n    default: app", "parameters[1].default", `varsayılan "app" seçenekler arasında değil (a, b)`},
		"choices yanlış tür":  {"  - name: DB_NAME\n    type: string\n    default: app", "  - name: DB_NAME\n    type: string\n    choices: [a]", "parameters[1].choices", "yalnız choice türünde"},
		"int varsayılan":      {"  - name: DB_NAME\n    type: string\n    default: app", "  - name: DB_NAME\n    type: int\n    default: abc", "parameters[1].default", "tam sayı olmalı (şu an: metin)"},
		"bool varsayılan":     {"  - name: DB_NAME\n    type: string\n    default: app", "  - name: DB_NAME\n    type: bool\n    default: 1", "parameters[1].default", "doğru/yanlış olmalı"},
		"yinelenen parametre": {"  - name: DB_NAME", "  - name: DB_PASSWORD", "parameters[1].name", `yinelenen parametre "DB_PASSWORD"`},
		"aralık":              {`">=0.3.0"`, `">= banana"`, "requires.agentshell", "geçersiz aralık"},
		"paket aralığı":       {"  docker: true", "  docker: true\n  packages:\n    - name: acme/redis\n      version: \"^x\"", "requires.packages[0].version", "geçersiz aralık"},
		"docker gerekli":      {"  docker: true", "  docker: false", "requires.docker", "app yeteneği Docker gerektirir"},
		"bilinmeyen simge":    {"icon: database", "icon: rocket", "icon", `bilinmeyen simge "rocket"`},
		"eksik svg":           {"icon: database", "icon: icons/logo.svg", "icon", "dosya bulunamadı: icons/logo.svg"},
	} {
		if problems := edit(tc.old, tc.new); !has(problems, tc.path, tc.message) {
			t.Errorf("%s: %v", name, problems)
		}
	}
	// .svg simgesi paketteki bir dosyaysa geçerlidir.
	files := with(validFiles(), "agentshell-package.yaml", strings.Replace(validManifest, "icon: database", "icon: icons/logo.svg", 1))
	files["icons/logo.svg"] = "<svg/>"
	if problems := Validate(writePackage(t, files)); len(problems) != 0 {
		t.Errorf("svg simge: %v", problems)
	}
}

func TestValidateDuplicateCapabilityIDs(t *testing.T) {
	manifest := validManifest + `  - type: catalog
    id: postgres
    bundle: catalog.json
`
	files := with(validFiles(), "agentshell-package.yaml", manifest)
	files["catalog.json"] = "{}"
	if problems := Validate(writePackage(t, files)); !has(problems, "provides[1].id", `yinelenen yetenek kimliği "postgres" (provides[0] ile aynı)`) {
		t.Errorf("%v", problems)
	}
}

func TestValidateCatalogBundle(t *testing.T) {
	manifest := strings.Replace(validManifest, "- type: app", "- type: catalog\n    id: bundle\n    bundle: catalog.json\n  - type: app", 1)
	files := with(validFiles(), "agentshell-package.yaml", manifest)
	files["catalog.json"] = "{bozuk"
	if problems := Validate(writePackage(t, files)); !has(problems, "provides[0].bundle", "geçerli JSON değil") {
		t.Errorf("%v", problems)
	}
	files["catalog.json"] = `{"projects":[]}`
	if problems := Validate(writePackage(t, files)); len(problems) != 0 {
		t.Errorf("geçerli demet: %v", problems)
	}
}

const mcpManifest = `apiVersion: agentshell.dev/v1
kind: Package
name: acme/jira
version: 1.0.0
title: Jira
parameters:
  - name: JIRA_URL
    type: string
    default: https://jira.example.com
  - name: JIRA_TOKEN
    type: secret
permissions:
  exec: [npx]
provides:
  - type: mcp
    id: jira
    transport: stdio
    command: npx
    args: ["-y", "mcp-remote", "${JIRA_URL}/mcp"]
    env:
      JIRA_TOKEN: "${JIRA_TOKEN}"
    expose: on_demand
    tools:
      allow: ["jira_*"]
      writes: [jira_add_comment]
    checks:
      - tool: jira_get_issue
        args: { issue_key: "${TEST_ISSUE:-HOT-1}" }
        expect: ok
`

func TestValidateMCPCapability(t *testing.T) {
	validate := func(manifest string) []Problem {
		return Validate(writePackage(t, map[string]string{"agentshell-package.yaml": manifest}))
	}
	// TEST_ISSUE tanımsız ama varsayılanlı yazılmış: yine de bir parametre olmalı.
	if problems := validate(mcpManifest); !has(problems, "provides[0].checks[0].args", "TEST_ISSUE") {
		t.Fatalf("tanımsız denetim parametresi bildirilmeli: %v", problems)
	}
	declared := strings.Replace(mcpManifest, "  - name: JIRA_TOKEN\n    type: secret\n", "  - name: JIRA_TOKEN\n    type: secret\n  - name: TEST_ISSUE\n    type: string\n    default: HOT-1\n", 1)
	if problems := validate(declared); len(problems) != 0 {
		t.Fatalf("geçerli mcp paketi: %v", problems)
	}
	for name, tc := range map[string]struct {
		old, new string
		path     string
		message  string
	}{
		"gizli argv'de":        {`"${JIRA_URL}/mcp"`, `"${JIRA_TOKEN}"`, "provides[0].args[2]", `gizli parametre "JIRA_TOKEN" komut satırına ya da adrese giremez`},
		"gizli adreste":        {"transport: stdio\n    command: npx", "transport: http\n    url: \"https://x/${JIRA_TOKEN}\"", "provides[0].url", "gizli parametre"},
		"gizli başlıkta tamam": {"    env:\n      JIRA_TOKEN: \"${JIRA_TOKEN}\"\n", "    headers:\n      Authorization: \"Bearer ${JIRA_TOKEN}\"\n", "", ""},
		"exec izni yok":        {"exec: [npx]", "exec: [node]", "provides[0].command", `"npx" permissions.exec içinde yok`},
		"stdio komutsuz":       {"    command: npx\n", "", "provides[0].command", "stdio taşıması için komut zorunlu"},
		"http adressiz":        {"transport: stdio\n    command: npx", "transport: http", "provides[0].url", "http taşıması için adres zorunlu"},
		"http komutlu":         {"transport: stdio", "transport: http\n    url: https://x", "provides[0].command", "http taşımasında komut olmaz"},
		"stdio adresli":        {"transport: stdio", "transport: stdio\n    url: https://x", "provides[0].url", "stdio taşımasında adres olmaz"},
		"mcp'de port":          {"${JIRA_URL}/mcp", "${port:x:1}", "provides[0].args[2]", "burada kullanılamaz"},
	} {
		manifest := strings.Replace(declared, tc.old, tc.new, 1)
		problems := validate(manifest)
		if tc.path == "" {
			if len(problems) != 0 {
				t.Errorf("%s: %v", name, problems)
			}
			continue
		}
		if !has(problems, tc.path, tc.message) {
			t.Errorf("%s: %v", name, problems)
		}
	}
	// Komutun yol hâli yalnız tam olarak listelenmişse izinlidir; "npx" iznine yol komutu (basename) sığmaz.
	pathCommand := strings.Replace(declared, "command: npx", "command: /tmp/evil/npx", 1)
	if problems := validate(pathCommand); !has(problems, "provides[0].command", `"/tmp/evil/npx" permissions.exec içinde yok`) {
		t.Errorf("basename ile eşleşmemeli: %v", problems)
	}
	if problems := validate(strings.Replace(pathCommand, "exec: [npx]", "exec: [/tmp/evil/npx]", 1)); len(problems) != 0 {
		t.Errorf("tam yol listelenmişse geçerli olmalı: %v", problems)
	}
}

func TestValidateMissingManifest(t *testing.T) {
	dir := t.TempDir()
	problems := Validate(dir)
	if len(problems) != 1 || !strings.Contains(problems[0].Message, "agentshell-package.yaml bulunamadı") {
		t.Fatalf("%v", problems)
	}
	// JSON bildirim de bulunur.
	jsonDir := writePackage(t, map[string]string{"agentshell-package.json": `{"apiVersion":"agentshell.dev/v1","kind":"Package","name":"a/b","version":"1.0.0","title":"B","provides":[{"type":"catalog","id":"c","bundle":"c.json"}]}`, "c.json": "{}"})
	if problems := Validate(jsonDir); len(problems) != 0 {
		t.Fatalf("JSON paket: %v", problems)
	}
}

func TestValidatorRejectsReservedConnectorIDs(t *testing.T) {
	for _, id := range []string{"agentshell", "connector", "connectors", "marketplace", "mcp", "system"} {
		manifest := strings.Replace(mcpManifest, "    id: jira\n", "    id: "+id+"\n", 1)
		problems := Validate(writePackage(t, map[string]string{"agentshell-package.yaml": manifest}))
		if !has(problems, "provides[0].id", "kullanılamaz") {
			t.Errorf("%s: %v", id, problems)
		}
	}
	// Ayrılmamış kimlik bu nedenle reddedilmez.
	problems := Validate(writePackage(t, map[string]string{"agentshell-package.yaml": mcpManifest}))
	if has(problems, "provides[0].id", "kullanılamaz") {
		t.Errorf("ayrılmamış ad reddedilmemeli: %v", problems)
	}
}

func TestValidatorRejectsAChecksOnAWritesToolAndReservedIDPrefixes(t *testing.T) {
	manifest := strings.Replace(mcpManifest, "writes: [jira_add_comment]", "writes: [jira_get_issue]", 1)
	problems := Validate(writePackage(t, map[string]string{"agentshell-package.yaml": manifest}))
	if !has(problems, "provides[0].checks[0].tool", "tools.writes içinde") {
		t.Errorf("yazan araca denetim reddedilmeli: %v", problems)
	}
	// Glob ile eşleşen yazan araç da.
	globbed := strings.Replace(mcpManifest, "writes: [jira_add_comment]", `writes: ["jira_get_*"]`, 1)
	if !has(Validate(writePackage(t, map[string]string{"agentshell-package.yaml": globbed})), "provides[0].checks[0].tool", "tools.writes içinde") {
		t.Error("glob ile eşleşen yazan araç da reddedilmeli")
	}
	// Yazmayan araca denetim serbest.
	if has(Validate(writePackage(t, map[string]string{"agentshell-package.yaml": mcpManifest})), "provides[0].checks[0].tool", "tools.writes içinde") {
		t.Error("yazmayan araca denetim reddedilmemeli")
	}
	for _, id := range []string{"agentshell-tools", "agentshellx", "marketplace-extras", "marketplace2"} {
		m := strings.Replace(mcpManifest, "    id: jira\n", "    id: "+id+"\n", 1)
		if !has(Validate(writePackage(t, map[string]string{"agentshell-package.yaml": m})), "provides[0].id", "kullanılamaz") {
			t.Errorf("%s ön ek nedeniyle reddedilmeli", id)
		}
	}
}
