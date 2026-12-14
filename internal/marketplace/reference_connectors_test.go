package marketplace

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/agentshell/agentshell/internal/domain"
)

func mcpPackage(t *testing.T, params, mcp string) []Problem {
	t.Helper()
	manifest := "apiVersion: agentshell.dev/v1\nkind: Package\nname: acme/x\nversion: 1.0.0\ntitle: X\n" + params + "permissions:\n  exec: [agentshell, npx]\nprovides:\n  - type: mcp\n    id: x\n" + mcp
	return Validate(writePackage(t, map[string]string{"agentshell-package.yaml": manifest}))
}

// "agentshell" ayrılmış bir komuttur: yalnız stdio'da ve tek izinli gizli alt komutla; başka hiçbir şey bu yolla çalıştırılamaz.
func TestSelfCommandOnlyRunsTheHiddenSubcommands(t *testing.T) {
	if problems := mcpPackage(t, "", "    transport: stdio\n    command: agentshell\n    args: [connector-notes]\n"); len(problems) != 0 {
		t.Fatalf("izinli kullanım sorunsuz olmalı: %v", problems)
	}
	for name, mcp := range map[string]string{
		"başka alt komut":     "    transport: stdio\n    command: agentshell\n    args: [server]\n",
		"argümansız":          "    transport: stdio\n    command: agentshell\n",
		"ek argüman":          "    transport: stdio\n    command: agentshell\n    args: [connector-notes, --x]\n",
		"alt komut ilk değil": "    transport: stdio\n    command: agentshell\n    args: [-c, connector-notes]\n",
	} {
		if problems := mcpPackage(t, "", mcp); !has(problems, "provides[0].command", "ayrılmış bir değerdir") {
			t.Errorf("%s reddedilmeli: %v", name, problems)
		}
	}
	// İzinlerde listelenmemişse yine reddedilir (kullanıcı çalışacak komutu görmeli).
	manifest := "apiVersion: agentshell.dev/v1\nkind: Package\nname: acme/x\nversion: 1.0.0\ntitle: X\npermissions:\n  exec: [npx]\nprovides:\n  - type: mcp\n    id: x\n    transport: stdio\n    command: agentshell\n    args: [connector-notes]\n"
	if problems := Validate(writePackage(t, map[string]string{"agentshell-package.yaml": manifest})); !has(problems, "provides[0].command", "permissions.exec") {
		t.Errorf("%v", problems)
	}
	// Çözüm anında da aynı koruma: izinsiz argümanla üretilen kayıt hata verir, izinliyle ikilinin mutlak yolu yazılır.
	instance := domain.PackageInstance{ID: "pk_1"}
	bad := Capability{Type: CapMCP, ID: "x", MCP: &MCPCapability{Transport: "stdio", Command: SelfCommand, Args: []string{"server"}}}
	if _, err := renderConnector(instance, t.TempDir(), bad, &ResolvedParams{Values: map[string]string{}}); err == nil || !strings.Contains(err.Error(), "alt komutlarıyla") {
		t.Fatalf("%v", err)
	}
	good := Capability{Type: CapMCP, ID: "x", MCP: &MCPCapability{Transport: "stdio", Command: SelfCommand, Args: []string{"connector-notes"}}}
	rec, err := renderConnector(instance, t.TempDir(), good, &ResolvedParams{Values: map[string]string{}})
	self, _ := os.Executable()
	// Kayıtta ayrılmış değer KALIR (her bağlantıda çözülür; ikili taşınırsa kayıt eskimez).
	if err != nil || rec.Command != SelfCommand || len(rec.Args) != 1 || rec.Args[0] != "connector-notes" {
		t.Fatalf("%+v %v", rec, err)
	}
	// Ayrılmış komut ortam değişkeni alamaz (doğrulayıcıda ve çözümde).
	withEnv := Capability{Type: CapMCP, ID: "x", MCP: &MCPCapability{Transport: "stdio", Command: SelfCommand, Args: []string{"connector-notes"}, Env: map[string]string{"X": "1"}}}
	if _, err = renderConnector(instance, t.TempDir(), withEnv, &ResolvedParams{Values: map[string]string{}}); err == nil || !strings.Contains(err.Error(), "ortam değişkeni") {
		t.Fatalf("%v", err)
	}
	if problems := mcpPackage(t, "", "    transport: stdio\n    command: agentshell\n    args: [connector-notes]\n    env:\n      X: \"1\"\n"); !has(problems, "provides[0].env", "ortam değişkeni") {
		t.Errorf("env reddedilmeli: %v", problems)
	}
	// Onay ekranı da çalışacak mutlak yolu gösterir.
	pkg := &Package{Provides: []Capability{good}}
	if sheet := connectorSummary(pkg, good, nil); sheet.Command != self || strings.Join(sheet.Args, " ") != "connector-notes" {
		t.Errorf("%+v", sheet)
	}
}

func TestParameterPatternIsValidatedAtManifestAndInstallTime(t *testing.T) {
	const stdio = "    transport: stdio\n    command: npx\n"
	for name, tc := range map[string]struct{ params, path, message string }{
		"geçersiz ifade":     {"parameters:\n  - name: A\n    type: string\n    pattern: '('\n", "parameters[0].pattern", "geçersiz düzenli ifade"},
		"yanlış tür":         {"parameters:\n  - name: A\n    type: int\n    pattern: '[0-9]+'\n", "parameters[0].pattern", "yalnız string ve path"},
		"varsayılan uymuyor": {"parameters:\n  - name: A\n    type: string\n    default: abc\n    pattern: '[0-9]+'\n", "parameters[0].default", "desene uymuyor"},
	} {
		if problems := mcpPackage(t, tc.params, stdio); !has(problems, tc.path, tc.message) {
			t.Errorf("%s: %v", name, problems)
		}
	}
	if problems := mcpPackage(t, "parameters:\n  - name: A\n    type: string\n    default: '42'\n    pattern: '[0-9]+'\n", stdio); len(problems) != 0 {
		t.Errorf("uyan varsayılan sorunsuz olmalı: %v", problems)
	}
	// Kurulum anında: desen tüm değere uygulanır (kısmi eşleşme kabul edilmez).
	pkg := &Package{Parameters: []Parameter{{Name: "A", Type: ParamString, Pattern: "[0-9]+"}}}
	if _, err := resolveParams(pkg, map[string]string{"A": "12"}, nil, nil); err != nil {
		t.Errorf("%v", err)
	}
	for _, bad := range []string{"12a", "a12", "x"} {
		if _, err := resolveParams(pkg, map[string]string{"A": bad}, nil, nil); !errors.Is(err, ErrBadParameter) || !strings.Contains(err.Error(), "biçime uymuyor") {
			t.Errorf("%q reddedilmeli: %v", bad, err)
		}
	}
}

// http-mcp paketinin MCP_URL deseni: https her adrese, düz http yalnız bu makineye açıktır; ana makine adını taklit eden adresler geçmez.
func TestHTTPMCPURLPattern(t *testing.T) {
	reg, _, _ := newRegistry(t)
	detail, err := reg.Describe(t.Context(), "agentshell/http-mcp", SourceBuiltin, "")
	if err != nil {
		t.Fatal(err)
	}
	pkg := detail.Manifest
	secrets := map[string]string{"TOKEN": "s3cret-token-value"}
	for _, ok := range []string{"https://mcp.example.com", "https://mcp.example.com/v1/mcp?x=1", "https://mcp.example.com/p@th", "https://mcp.example.com:8443/x?e=a@b", "http://127.0.0.1:8080/mcp", "http://127.0.0.1/mcp", "http://localhost:3000", "http://localhost/a/b"} {
		if _, err := resolveParams(pkg, map[string]string{"MCP_URL": ok}, secrets, nil); err != nil {
			t.Errorf("%q kabul edilmeli: %v", ok, err)
		}
	}
	for _, bad := range []string{"http://example.com/mcp", "http://localhost.evil.com/mcp", "http://127.0.0.1.evil.com/mcp", "http://127.0.0.1@evil.com/mcp", "ftp://x.test/mcp", "javascript:alert(1)", "https://", "http://localhost:abc/x", "//evil.com", "https://a b", "https://user:pass@mcp.example.com/mcp", "https://user@mcp.example.com", "https://@mcp.example.com", "http://user:pass@127.0.0.1:8080/mcp", "http://user@localhost/x"} {
		if _, err := resolveParams(pkg, map[string]string{"MCP_URL": bad}, secrets, nil); !errors.Is(err, ErrBadParameter) {
			t.Errorf("%q reddedilmeli: %v", bad, err)
		}
	}
	// Çözülen kayıt: adres olduğu gibi, başlıkta gizli başvuru ${TOKEN} olarak KALIR (değer yok), şema boşken şablon baştaki boşlukla gelir ve bağlantıda kırpılır.
	capability := pkg.Provides[0]
	for scheme, want := range map[string]string{"Bearer": "Bearer ${TOKEN}", "": " ${TOKEN}", "Token": "Token ${TOKEN}"} {
		params, err := resolveParams(pkg, map[string]string{"MCP_URL": "https://mcp.example.com/mcp", "AUTH_SCHEME": scheme}, secrets, nil)
		if err != nil {
			t.Fatal(err)
		}
		rec, err := renderConnector(domain.PackageInstance{ID: "pk_1"}, t.TempDir(), capability, &params)
		if err != nil {
			t.Fatal(err)
		}
		if rec.URL != "https://mcp.example.com/mcp" || rec.Headers["Authorization"] != want || strings.Contains(rec.Headers["Authorization"], "s3cret") || rec.Expose != "on_demand" || len(rec.Writes) != 0 {
			t.Errorf("%q: %+v", scheme, rec)
		}
	}
	// Çözülen adres http(s) değilse (manifest deseni unutulsa bile) kayıt üretilmez.
	loose := Capability{Type: CapMCP, ID: "x", MCP: &MCPCapability{Transport: "http", URL: "${U}"}}
	if _, err := renderConnector(domain.PackageInstance{}, t.TempDir(), loose, &ResolvedParams{Values: map[string]string{"U": "ftp://x"}}); err == nil || !strings.Contains(err.Error(), "http://") {
		t.Errorf("%v", err)
	}
	// Kullanıcı bilgisi çözümde de reddedilir (desen unutulsa bile); ana makine adı zorunlu.
	for _, bad := range []string{"https://u:p@host/mcp", "https://u@host/mcp", "https:///mcp", "http://"} {
		if _, err := renderConnector(domain.PackageInstance{}, t.TempDir(), loose, &ResolvedParams{Values: map[string]string{"U": bad}}); err == nil {
			t.Errorf("%q reddedilmeli", bad)
		}
	}
}
