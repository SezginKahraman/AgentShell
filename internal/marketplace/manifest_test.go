package marketplace

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParseManifestAcceptsAFullManifestAndTheJSONForm(t *testing.T) {
	pkg, problems := ParseManifest([]byte(validManifest))
	if len(problems) != 0 {
		t.Fatalf("sorun: %v", problems)
	}
	if pkg.Name != "acme/postgres" || pkg.Version != "1.0.0" || len(pkg.Parameters) != 2 || pkg.Parameters[0].Type != ParamSecret || !pkg.Parameters[0].IsRequired() || pkg.Parameters[1].IsRequired() {
		t.Fatalf("paket: %+v", pkg)
	}
	app := pkg.Provides[0]
	if app.Type != CapApp || app.ID != "postgres" || app.App == nil || app.App.Compose != "compose.yaml" || app.App.Ready[0].Kind != ReadyDockerHealth || app.App.StopPolicy != "stop" || app.MCP != nil || app.Catalog != nil {
		t.Fatalf("yetenek: %+v", app)
	}
	// JSON biçimi (sekmeli girinti dahil) aynı sonucu verir.
	encoded, _ := json.MarshalIndent(pkg, "", "\t")
	again, problems := ParseManifest(encoded)
	if len(problems) != 0 || again.Name != pkg.Name || again.Provides[0].App.Connection["DATABASE_URL"] != app.App.Connection["DATABASE_URL"] {
		t.Fatalf("JSON gidiş-dönüş: %v %+v", problems, again)
	}
}

func TestParseManifestReportsEveryProblemWithItsFieldPath(t *testing.T) {
	base := func(provides string) string {
		return "apiVersion: agentshell.dev/v1\nkind: Package\nname: acme/x\nversion: 1.0.0\ntitle: X\nprovides:\n" + provides
	}
	for name, tc := range map[string]struct {
		manifest string
		path     string
		message  string
	}{
		"örnek hata (ready kind yazım hatası)": {base("  - type: app\n    id: a\n    compose: c.yaml\n    services: [db]\n  - type: app\n    id: b\n    compose: c.yaml\n    services: [db]\n    ready:\n      - service: db\n        kind: htttp\n"),
			"provides[1].ready[0].kind", `bilinmeyen tür "htttp" (docker_health, tcp, http, log)`},
		"bilinmeyen üst alan":      {base("  - type: catalog\n    id: c\n    bundle: b.json\n") + "extra: 1\n", "extra", "bilinmeyen alan"},
		"bilinmeyen yetenek alanı": {base("  - type: catalog\n    id: c\n    bundle: b.json\n    nope: 1\n"), "provides[0].nope", "bilinmeyen alan (izinli: bundle, id, type)"},
		"bilinmeyen yetenek türü":  {base("  - type: grpc\n    id: c\n"), "provides[0].type", `bilinmeyen tür "grpc" (app, catalog, mcp)`},
		"yetenek türü eksik":       {base("  - id: c\n"), "provides[0].type", "zorunlu alan eksik"},
		"yetenek nesne değil":      {base("  - 5\n"), "provides[0]", "nesne olmalı (şu an: tam sayı)"},
		"zorunlu alan":             {"apiVersion: agentshell.dev/v1\nkind: Package\nversion: 1.0.0\ntitle: X\nprovides:\n  - type: catalog\n    id: c\n    bundle: b.json\n", "name", "zorunlu alan eksik"},
		"ad biçimi":                {strings.Replace(base("  - type: catalog\n    id: c\n    bundle: b.json\n"), "acme/x", "Acme/X", 1), "name", "<yayıncı>/<ad> biçiminde olmalı"},
		"semver":                   {strings.Replace(base("  - type: catalog\n    id: c\n    bundle: b.json\n"), "1.0.0", "1.0.x", 1), "version", "semver olmalı"},
		"yanlış tür":               {strings.Replace(base("  - type: catalog\n    id: c\n    bundle: b.json\n"), "title: X", "title: [a]", 1), "title", "metin olmalı (şu an: liste)"},
		"api sürümü":               {strings.Replace(base("  - type: catalog\n    id: c\n    bundle: b.json\n"), "agentshell.dev/v1", "agentshell.dev/v2", 1), "apiVersion", `değer "agentshell.dev/v1" olmalı`},
		"boş provides":             {"apiVersion: agentshell.dev/v1\nkind: Package\nname: acme/x\nversion: 1.0.0\ntitle: X\nprovides: []\n", "provides", "en az 1 öğe gerekli"},
		"parametre türü":           {base("  - type: catalog\n    id: c\n    bundle: b.json\n") + "parameters:\n  - name: A\n    type: pasword\n", "parameters[0].type", `bilinmeyen tür "pasword" (string, secret, int, bool, choice, path)`},
		"parametre adı":            {base("  - type: catalog\n    id: c\n    bundle: b.json\n") + "parameters:\n  - name: db_pass\n    type: string\n", "parameters[0].name", "BÜYÜK_HARF"},
		"yetenek kimliği":          {base("  - type: catalog\n    id: Bad_ID\n    bundle: b.json\n"), "provides[0].id", "küçük harfle başlamalı"},
		"mcp taşıma":               {base("  - type: mcp\n    id: m\n    transport: websocket\n"), "provides[0].transport", `bilinmeyen taşıma "websocket" (stdio, http)`},
		"mcp adresi":               {base("  - type: mcp\n    id: m\n    transport: http\n    url: ftp://x\n"), "provides[0].url", "http:// ya da https:// ile başlamalı"},
		"stop politikası":          {base("  - type: app\n    id: a\n    compose: c.yaml\n    services: [db]\n    stop_policy: kill\n"), "provides[0].stop_policy", `bilinmeyen politika "kill" (stop, keep)`},
		"port aralığı":             {base("  - type: app\n    id: a\n    compose: c.yaml\n    services: [db]\n    ready:\n      - service: db\n        kind: tcp\n        port: 70000\n"), "provides[0].ready[0].port", "en çok 65535"},
		"bağlantı değeri":          {base("  - type: app\n    id: a\n    compose: c.yaml\n    services: [db]\n    connection:\n      URL: 5\n"), "provides[0].connection.URL", "metin olmalı (şu an: tam sayı)"},
		"etiket":                   {base("  - type: catalog\n    id: c\n    bundle: b.json\n") + "tags: [Güzel]\n", "tags[0]", "küçük harf, rakam ve tire olmalı"},
		"beklenen sonuç":           {base("  - type: mcp\n    id: m\n    transport: stdio\n    command: x\n    checks:\n      - tool: t\n        expect: maybe\n"), "provides[0].checks[0].expect", `bilinmeyen beklenen sonuç "maybe" (ok, error)`},
		"servis listesi boş":       {base("  - type: app\n    id: a\n    compose: c.yaml\n    services: []\n"), "provides[0].services", "en az 1 öğe gerekli"},
	} {
		_, problems := ParseManifest([]byte(tc.manifest))
		if !has(problems, tc.path, tc.message) {
			t.Errorf("%s: beklenen %q: %q, gelen %v", name, tc.path, tc.message, problems)
		}
	}
}

func TestParseManifestRejectsBrokenDocuments(t *testing.T) {
	for name, data := range map[string]string{
		"boş":               "",
		"yalnız boşluk":     "  \n\t",
		"liste":             "- a\n- b\n",
		"yinelenen anahtar": "name: a/b\nname: c/d\n",
		"bozuk YAML":        "name: [",
		"bozuk JSON":        `{"name":`,
	} {
		pkg, problems := ParseManifest([]byte(data))
		if pkg != nil || len(problems) == 0 {
			t.Errorf("%s reddedilmeli: %v", name, problems)
		}
	}
	// Liste belgesi kök yolu için "nesne olmalı" der.
	if _, problems := ParseManifest([]byte("- a\n")); !has(problems, "", "nesne olmalı (şu an: liste)") {
		t.Errorf("kök tür: %v", problems)
	}
}

func TestProblemErrorStartsWithThePath(t *testing.T) {
	if got := (Problem{Path: "a.b[0]", Message: "kötü"}).Error(); got != "a.b[0]: kötü" {
		t.Fatal(got)
	}
	if got := (Problem{Message: "kötü"}).Error(); got != "kötü" {
		t.Fatal(got)
	}
}

func TestCapabilityRoundTripsAsAFlatObject(t *testing.T) {
	data := []byte(`{"type":"mcp","id":"m","transport":"stdio","command":"npx","args":["-y","x"],"tools":{"allow":["a_*"],"writes":["a_set"]}}`)
	var c Capability
	if err := json.Unmarshal(data, &c); err != nil {
		t.Fatal(err)
	}
	if c.MCP == nil || c.MCP.Command != "npx" || c.MCP.Tools.Writes[0] != "a_set" || c.App != nil {
		t.Fatalf("%+v", c)
	}
	out, _ := json.Marshal(c)
	var flat map[string]any
	_ = json.Unmarshal(out, &flat)
	if flat["type"] != "mcp" || flat["id"] != "m" || flat["command"] != "npx" {
		t.Fatalf("düz nesne: %s", out)
	}
	if err := json.Unmarshal([]byte(`{"type":"mcp","id":"m","transport":"stdio","bogus":1}`), &c); err == nil {
		t.Fatal("bilinmeyen alan hata olmalı")
	}
	if err := json.Unmarshal([]byte(`{"type":"zzz","id":"m"}`), &c); err == nil {
		t.Fatal("bilinmeyen tür hata olmalı")
	}
}

func TestEmbeddedSchemaIsValidJSONWithTheDocumentedShape(t *testing.T) {
	var schema map[string]any
	if err := json.Unmarshal(SchemaJSON(), &schema); err != nil {
		t.Fatal(err)
	}
	if schema["$id"] != "agentshell-package-v1" || schema["additionalProperties"] != false {
		t.Fatalf("şema: %v", schema)
	}
	props := schema["properties"].(map[string]any)
	for _, name := range []string{"apiVersion", "kind", "name", "version", "title", "provides", "parameters", "requires", "permissions"} {
		if _, ok := props[name]; !ok {
			t.Errorf("şemada %s yok", name)
		}
	}
	// Dönen kopya değiştirilse gömülü şema bozulmaz.
	copyOf := SchemaJSON()
	copyOf[0] = 'X'
	if SchemaJSON()[0] != '{' {
		t.Fatal("gömülü şema dışarıdan değişmemeli")
	}
}

func TestParseRejectsDuplicateKeysAndExtraDocuments(t *testing.T) {
	jsonBase := `{"apiVersion":"agentshell.dev/v1","kind":"Package","name":"a/b","version":"1.0.0","title":"B","provides":[{"type":"catalog","id":"c","bundle":"c.json"}]`
	for name, tc := range map[string]struct{ text, message string }{
		"json yinelenen kök": {jsonBase + `,"title":"X"}`, "yinelenen anahtar: title"},
		"json yinelenen iç":  {strings.Replace(jsonBase, `"bundle":"c.json"`, `"bundle":"c.json","bundle":"d.json"`, 1) + `}`, "yinelenen anahtar: provides[0].bundle"},
		"json fazladan veri": {jsonBase + `} {"x":1}`, "fazladan içerik"},
		"yaml yinelenen":     {validManifest + "title: Başka\n", "YAML okunamadı"},
		"yaml ikinci belge":  {validManifest + "---\nname: acme/other\n", "tek bir belge olmalı"},
	} {
		_, problems := ParseManifest([]byte(tc.text))
		if len(problems) != 1 || !strings.Contains(problems[0].Message, tc.message) {
			t.Errorf("%s: %v", name, problems)
		}
	}
	if _, problems := ParseManifest([]byte(jsonBase + `}`)); len(problems) != 0 {
		t.Errorf("geçerli json: %v", problems)
	}
}
