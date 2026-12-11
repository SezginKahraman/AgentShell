package marketplace

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func newRegistry(t *testing.T) (*Registry, string, string) {
	t.Helper()
	cache, local := t.TempDir(), t.TempDir()
	return NewRegistry(Config{CacheDir: cache, LocalDir: local}), cache, local
}

func TestBuiltinRecipesAreValidPinnedAndHealthChecked(t *testing.T) {
	reg, cache, _ := newRegistry(t)
	results, err := reg.Search(context.Background(), "", Filters{Source: SourceBuiltin})
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]Result{}
	for _, r := range results {
		names[r.Name] = r
	}
	for _, name := range []string{"agentshell/postgres", "agentshell/redis", "agentshell/mailpit"} {
		r, ok := names[name]
		if !ok {
			t.Fatalf("%s yerleşik listede yok: %v", name, results)
		}
		if !r.Valid || len(r.Problems) != 0 || !r.Installable || r.Source != SourceBuiltin || !r.Verified || r.SourceLabel != "Yerleşik" || !strings.HasPrefix(r.Digest, "sha256:") || r.Types[0] != CapApp {
			t.Errorf("%s: %+v", name, r)
		}
		// Compose: her servisin sabit sürüm etiketi (latest değil) ve bir Docker sağlık denetimi var.
		compose, _ := os.ReadFile(filepath.Join(cache, "builtin", filepath.Base(name), "compose.yaml"))
		var doc struct {
			Services map[string]struct {
				Image       string         `yaml:"image"`
				Healthcheck map[string]any `yaml:"healthcheck"`
				Ports       []string       `yaml:"ports"`
			} `yaml:"services"`
		}
		if err := yaml.Unmarshal(compose, &doc); err != nil || len(doc.Services) == 0 {
			t.Fatalf("%s compose: %v", name, err)
		}
		for service, spec := range doc.Services {
			if !regexp.MustCompile(`:v?[0-9][A-Za-z0-9._-]*$`).MatchString(spec.Image) || strings.HasSuffix(spec.Image, ":latest") {
				t.Errorf("%s/%s: imaj sürümü sabitlenmeli: %q", name, service, spec.Image)
			}
			if spec.Healthcheck["test"] == nil {
				t.Errorf("%s/%s: Docker sağlık denetimi yok", name, service)
			}
			for _, port := range spec.Ports {
				if !strings.HasPrefix(port, "127.0.0.1::") {
					t.Errorf("%s/%s: port yalnız yerel makineye ve rastgele ana makine portuyla yayınlanmalı: %q", name, service, port)
				}
			}
		}
	}
}

func TestBuiltinConnectionOutputs(t *testing.T) {
	reg, _, _ := newRegistry(t)
	want := map[string][]string{
		"agentshell/postgres": {"DATABASE_URL", "PGHOST", "PGPORT"},
		"agentshell/redis":    {"REDIS_URL", "REDIS_HOST", "REDIS_PORT"},
		"agentshell/mailpit":  {"SMTP_HOST", "SMTP_PORT", "MAILPIT_URL"},
	}
	for name, keys := range want {
		detail, err := reg.Describe(context.Background(), name, SourceBuiltin, "")
		if err != nil {
			t.Fatal(err)
		}
		app := detail.Manifest.Provides[0].App
		for _, key := range keys {
			if app.Connection[key] == "" {
				t.Errorf("%s: %s bağlantı çıktısı yok", name, key)
			}
		}
		if len(app.Ready) == 0 || app.Ready[0].Kind != ReadyDockerHealth {
			t.Errorf("%s: hazır olma docker_health olmalı", name)
		}
	}
	// Mailpit: SMTP ve web arayüzü adresi iki ayrı yayınlanan porttur.
	mail, _ := reg.Describe(context.Background(), "agentshell/mailpit", "", "")
	conn := mail.Manifest.Provides[0].App.Connection
	if !strings.Contains(conn["SMTP_PORT"], "${port:mail:1025}") || !strings.Contains(conn["MAILPIT_URL"], "${port:mail:8025}") {
		t.Errorf("mailpit bağlantısı: %v", conn)
	}
}

func TestPostgresPasswordIsASecretDeliveredThroughEnvOnly(t *testing.T) {
	reg, cache, _ := newRegistry(t)
	detail, err := reg.Describe(context.Background(), "agentshell/postgres", "", "")
	if err != nil {
		t.Fatal(err)
	}
	var password *Parameter
	for i := range detail.Manifest.Parameters {
		if detail.Manifest.Parameters[i].Name == "DB_PASSWORD" {
			password = &detail.Manifest.Parameters[i]
		}
	}
	if password == nil || password.Type != ParamSecret || password.Default != nil || password.IsRequired() || !password.Generate || password.SecretLength() != 24 {
		t.Fatalf("DB_PASSWORD gizli, varsayılansız ve AgentShell tarafından üretilmeli: %+v", password)
	}
	// Compose'ta parola yalnız environment altında bir değişken olarak geçer; command/entrypoint/healthcheck komut satırında yoktur.
	compose, _ := os.ReadFile(filepath.Join(cache, "builtin", "postgres", "compose.yaml"))
	var doc struct {
		Services map[string]map[string]any `yaml:"services"`
	}
	_ = yaml.Unmarshal(compose, &doc)
	db := doc.Services["db"]
	env, _ := db["environment"].(map[string]any)
	if env["POSTGRES_PASSWORD"] != "${DB_PASSWORD}" {
		t.Errorf("parola environment ile verilmeli: %v", env)
	}
	for _, field := range []string{"command", "entrypoint", "healthcheck"} {
		if encoded, _ := yaml.Marshal(db[field]); strings.Contains(string(encoded), "DB_PASSWORD") || strings.Contains(string(encoded), "POSTGRES_PASSWORD") {
			t.Errorf("%s alanında parola olmamalı: %s", field, encoded)
		}
	}
	// Doğrulayıcı gizli parametrenin komut satırına girmesini engeller: aynı tarif argv'ye taşınırsa hata olurdu (mcp kuralı); burada paket temiz doğrulanır.
	if problems := Validate(filepath.Join(cache, "builtin", "postgres")); len(problems) != 0 {
		t.Errorf("%v", problems)
	}
}

func TestBuiltinExtractionIsRepeatableAndRemovesStaleFiles(t *testing.T) {
	reg, cache, _ := newRegistry(t)
	first, err := reg.Describe(context.Background(), "agentshell/redis", "", "")
	if err != nil {
		t.Fatal(err)
	}
	// Elle bozulan ve fazladan dosya içeren açılmış klasör, yeni bir kayıt (yeni süreç) açılışında gömülüye döner.
	dir := filepath.Join(cache, "builtin", "redis")
	if err = os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte("bozuk"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "fazla.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	again := NewRegistry(Config{CacheDir: cache, LocalDir: t.TempDir()})
	second, err := again.Describe(context.Background(), "agentshell/redis", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if second.Digest != first.Digest || !second.Valid {
		t.Fatalf("özet aynı olmalı: %s %s %v", first.Digest, second.Digest, second.Problems)
	}
	if _, err = os.Stat(filepath.Join(dir, "fazla.txt")); err == nil {
		t.Error("fazladan dosya kaldırılmalı")
	}
}

func TestRegistryNeedsAnAbsoluteCacheDir(t *testing.T) {
	reg := NewRegistry(Config{CacheDir: "goreli", LocalDir: t.TempDir()})
	if _, err := reg.Search(context.Background(), "", Filters{}); err == nil || !strings.Contains(err.Error(), "mutlak") {
		t.Fatalf("%v", err)
	}
}

// İki yerleşik bağlayıcı paketi başkalarının kopyalayacağı örneklerdir: sıfır sorunla doğrulanmalı, ayrılmış komut yalnız notes'ta kullanılmalı.
func TestBuiltinReferenceConnectorsValidateWithZeroProblems(t *testing.T) {
	reg, _, _ := newRegistry(t)
	for name, wantID := range map[string]string{"agentshell/http-mcp": "remote", "agentshell/notes": "notes"} {
		detail, err := reg.Describe(context.Background(), name, SourceBuiltin, "")
		if err != nil {
			t.Fatal(err)
		}
		if !detail.Valid || len(detail.Problems) != 0 || !detail.Installable || detail.Manifest == nil {
			t.Fatalf("%s: %+v", name, detail.Problems)
		}
		if problems := Validate(detail.Dir); len(problems) != 0 {
			t.Errorf("%s: %v", name, problems)
		}
		if got := detail.Manifest.Provides[0]; got.Type != CapMCP || got.ID != wantID {
			t.Errorf("%s: %+v", name, got)
		}
	}
	notes, _ := reg.Describe(context.Background(), "agentshell/notes", SourceBuiltin, "")
	mcp := notes.Manifest.Provides[0].MCP
	if mcp.Transport != "stdio" || mcp.Command != SelfCommand || strings.Join(mcp.Args, " ") != "connector-notes" || mcp.Expose != "direct" || strings.Join(mcp.Tools.Writes, ",") != "notes_add,notes_delete" || len(mcp.Checks) != 1 || mcp.Checks[0].Tool != "notes_list" {
		t.Errorf("%+v", mcp)
	}
	remote, _ := reg.Describe(context.Background(), "agentshell/http-mcp", SourceBuiltin, "")
	mcp = remote.Manifest.Provides[0].MCP
	if mcp.Transport != "http" || mcp.URL != "${MCP_URL}" || mcp.Headers["Authorization"] != "${AUTH_SCHEME} ${TOKEN}" || mcp.Expose != "on_demand" || len(mcp.Tools.Allow) != 1 || mcp.Tools.Allow[0] != "*" || len(mcp.Tools.Writes) != 0 {
		t.Errorf("%+v", mcp)
	}
}
