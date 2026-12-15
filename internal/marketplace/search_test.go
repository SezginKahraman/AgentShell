package marketplace

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func localPackage(t *testing.T, root, dir, name, version, title string, extra string) string {
	t.Helper()
	manifest := "apiVersion: agentshell.dev/v1\nkind: Package\nname: " + name + "\nversion: " + version + "\ntitle: " + title + "\n" + extra + "provides:\n  - type: catalog\n    id: bundle\n    bundle: catalog.json\n"
	path := filepath.Join(root, dir)
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "agentshell-package.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "catalog.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func names(results []Result) []string {
	out := make([]string, len(results))
	for i, r := range results {
		out[i] = r.Source + ":" + r.Name
	}
	return out
}

func TestSearchRanksVerifiedThenExactNameOrTitleThenTags(t *testing.T) {
	reg, _, local := newRegistry(t)
	localPackage(t, local, "a", "acme/redis-tools", "1.0.0", "Redis araçları", "tags: [cache]\n")
	localPackage(t, local, "b", "acme/other", "1.0.0", "Başka", "tags: [redis]\ndescription: Redis ile çalışır.\n")
	localPackage(t, local, "c", "acme/third", "1.0.0", "Üçüncü", "description: redis geçer.\n")
	results, err := reg.Search(context.Background(), "redis", Filters{})
	if err != nil {
		t.Fatal(err)
	}
	// Ad tam eşleşme (agentshell/redis: ad "redis" slug'ı) > adda/başlıkta geçen (redis-tools) > etiket (other) > açıklama (third).
	want := []string{"builtin:agentshell/redis", "local:acme/redis-tools", "local:acme/other", "local:acme/third"}
	if got := names(results); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("sıra: %v", got)
	}
	// Başlık tam eşleşmesi de en üstte.
	exact, _ := reg.Search(context.Background(), "Redis araçları", Filters{})
	if len(exact) == 0 || exact[0].Name != "acme/redis-tools" {
		t.Fatalf("başlık eşleşmesi: %v", names(exact))
	}
	// Etiket sorgusu: etiketi olan yerel paketler, adı/başlığı geçenden sonra.
	tagged, _ := reg.Search(context.Background(), "cache", Filters{})
	if got := names(tagged); got[0] != "builtin:agentshell/redis" && got[0] != "local:acme/redis-tools" {
		t.Fatalf("etiket: %v", got)
	}
}

func TestSearchEmptyQueryListsVerifiedSourcesFirstThenByName(t *testing.T) {
	reg, _, local := newRegistry(t)
	localPackage(t, local, "z", "acme/aaa", "1.0.0", "A", "")
	results, _ := reg.Search(context.Background(), "", Filters{})
	got := names(results)
	want := []string{"builtin:agentshell/http-mcp", "builtin:agentshell/mailpit", "builtin:agentshell/notes", "builtin:agentshell/postgres", "builtin:agentshell/redis", "local:acme/aaa"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("%v", got)
	}
	if no, _ := reg.Search(context.Background(), "yokböyle", Filters{}); len(no) != 0 {
		t.Fatalf("eşleşme olmamalı: %v", no)
	}
	// Çok sözcüklü sorguda her sözcük bir yerde geçmeli.
	multi, _ := reg.Search(context.Background(), "yerel redis", Filters{})
	if len(multi) != 1 || multi[0].Name != "agentshell/redis" {
		t.Fatalf("çok sözcük: %v", names(multi))
	}
	if none, _ := reg.Search(context.Background(), "redis kafka", Filters{}); len(none) != 0 {
		t.Fatalf("her sözcük geçmeli: %v", names(none))
	}
}

func TestSearchSameNameFromTwoSourcesKeepsBothAndDescribeFollowsSourceOrder(t *testing.T) {
	reg, _, local := newRegistry(t)
	localPackage(t, local, "pg", "agentshell/postgres", "2.0.0", "Postgres (yerel)", "")
	results, _ := reg.Search(context.Background(), "agentshell/postgres", Filters{})
	if got := names(results); len(got) != 2 || got[0] != "builtin:agentshell/postgres" || got[1] != "local:agentshell/postgres" {
		t.Fatalf("iki kaynak: %v", got)
	}
	if results[0].Version != "1.0.0" || results[1].Version != "2.0.0" || results[0].Digest == results[1].Digest {
		t.Fatalf("her sonuç kendi kaynağını ve özetini taşır: %+v %+v", results[0], results[1])
	}
	// source verilmezse kaynak sırası (yerleşik önce); verilirse o kaynak; sürüm verilirse o sürüm.
	d, _ := reg.Describe(context.Background(), "agentshell/postgres", "", "")
	if d.Source != SourceBuiltin {
		t.Fatalf("varsayılan kaynak: %s", d.Source)
	}
	d, _ = reg.Describe(context.Background(), "agentshell/postgres", SourceLocal, "")
	if d.Source != SourceLocal || d.Version != "2.0.0" {
		t.Fatalf("yerel: %+v", d.Result)
	}
	d, err := reg.Describe(context.Background(), "agentshell/postgres", "", "2.0.0")
	if err != nil || d.Source != SourceLocal {
		t.Fatalf("sürüm: %v %+v", err, d.Result)
	}
	if _, err = reg.Describe(context.Background(), "agentshell/postgres", "", "9.9.9"); err == nil || !strings.Contains(err.Error(), "sürüm: 9.9.9") {
		t.Fatalf("olmayan sürüm: %v", err)
	}
	var nf ErrNotFound
	if _, err = reg.Describe(context.Background(), "yok/paket", "", ""); err == nil || !asNotFound(err, &nf) || nf.Name != "yok/paket" {
		t.Fatalf("olmayan paket: %v", err)
	}
}

func asNotFound(err error, target *ErrNotFound) bool {
	nf, ok := err.(ErrNotFound)
	if ok {
		*target = nf
	}
	return ok
}

func TestDescribePicksTheHighestVersionInASource(t *testing.T) {
	reg, _, local := newRegistry(t)
	localPackage(t, local, "v1", "acme/tool", "1.9.0", "Tool", "")
	localPackage(t, local, "v2", "acme/tool", "1.10.0", "Tool", "")
	localPackage(t, local, "v3", "acme/tool", "1.10.0-rc.1", "Tool", "")
	d, err := reg.Describe(context.Background(), "acme/tool", "", "")
	if err != nil || d.Version != "1.10.0" {
		t.Fatalf("%v %+v", err, d.Result)
	}
}

func TestSearchListsAnInvalidLocalPackageWithItsProblems(t *testing.T) {
	reg, _, local := newRegistry(t)
	bad := filepath.Join(local, "kirik")
	if err := os.MkdirAll(bad, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := "apiVersion: agentshell.dev/v1\nkind: Package\nname: acme/kirik\nversion: 1.0.0\ntitle: Kırık\nprovides:\n  - type: app\n    id: a\n    compose: yok.yaml\n    services: [db]\n    ready:\n      - service: db\n        kind: htttp\n"
	if err := os.WriteFile(filepath.Join(bad, "agentshell-package.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	// Bildirimi hiç okunamayan paket de adıyla listelenir.
	broken := filepath.Join(local, "bozuk")
	_ = os.MkdirAll(broken, 0o755)
	_ = os.WriteFile(filepath.Join(broken, "agentshell-package.yaml"), []byte("name: ["), 0o644)
	// Bildirimi olmayan klasör ve gizli klasör paket sayılmaz.
	_ = os.MkdirAll(filepath.Join(local, "notlar"), 0o755)
	localPackage(t, local, ".gizli", "acme/gizli", "1.0.0", "Gizli", "")

	results, err := reg.Search(context.Background(), "", Filters{Source: SourceLocal})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 {
		t.Fatalf("yalnız iki geçersiz yerel paket listelenmeli: %v", names(results))
	}
	byName := map[string]Result{}
	for _, r := range results {
		byName[r.Name] = r
	}
	invalid := byName["bozuk"]
	if invalid.Valid || invalid.Installable || len(invalid.Problems) == 0 || invalid.Title != "bozuk" || !strings.Contains(invalid.Problems[0].Message, "YAML okunamadı") {
		t.Fatalf("bozuk: %+v", invalid)
	}
	// Geçerli yapıda ama hatalı paket: ad bildirimden gelir, sorunlar yol yollu ve hepsi listelenir.
	d, err := reg.Describe(context.Background(), "acme/kirik", SourceLocal, "")
	if err == nil {
		t.Fatalf("şema hatası paketi okunamaz olduğundan adı klasör adıdır, ad ile bulunmamalı: %+v", d.Result)
	}
	d, err = reg.Describe(context.Background(), "kirik", SourceLocal, "")
	if err != nil || d.Valid || !has(d.Problems, "provides[0].ready[0].kind", `bilinmeyen tür "htttp"`) || d.Manifest != nil {
		t.Fatalf("kırık: %v %+v", err, d.Result)
	}
}

func TestSearchFiltersByTypeAndSource(t *testing.T) {
	reg, _, local := newRegistry(t)
	localPackage(t, local, "c", "acme/bundle", "1.0.0", "Demet", "")
	mcp := "apiVersion: agentshell.dev/v1\nkind: Package\nname: acme/conn\nversion: 1.0.0\ntitle: Bağlayıcı\npermissions:\n  exec: [npx]\nprovides:\n  - type: mcp\n    id: c\n    transport: stdio\n    command: npx\n"
	_ = os.MkdirAll(filepath.Join(local, "conn"), 0o755)
	_ = os.WriteFile(filepath.Join(local, "conn", "agentshell-package.yaml"), []byte(mcp), 0o644)

	apps, _ := reg.Search(context.Background(), "", Filters{Type: CapApp})
	if len(apps) != 3 {
		t.Fatalf("app: %v", names(apps))
	}
	cats, _ := reg.Search(context.Background(), "", Filters{Type: CapCatalog})
	if got := names(cats); len(got) != 1 || got[0] != "local:acme/bundle" {
		t.Fatalf("catalog: %v", got)
	}
	conns, _ := reg.Search(context.Background(), "", Filters{Type: CapMCP})
	if len(conns) != 3 || conns[2].Name != "acme/conn" {
		t.Fatalf("mcp: %v", names(conns))
	}
	conns = conns[2:]
	// mcp ayrıştırılır, doğrulanır ve (M2) kurulabilir.
	if !conns[0].Installable || !conns[0].Valid {
		t.Fatalf("mcp: %+v", conns[0])
	}
	d, _ := reg.Describe(context.Background(), "acme/conn", "", "")
	if len(d.Capabilities) != 1 || !d.Capabilities[0].Installable || d.Capabilities[0].Note != "" || d.Manifest == nil {
		t.Fatalf("yetenek: %+v", d.Capabilities)
	}
	builtinOnly, _ := reg.Search(context.Background(), "", Filters{Source: SourceBuiltin})
	if len(builtinOnly) != 5 {
		t.Fatalf("builtin: %v", names(builtinOnly))
	}
	localOnly, _ := reg.Search(context.Background(), "", Filters{Source: SourceLocal})
	if len(localOnly) != 2 {
		t.Fatalf("local: %v", names(localOnly))
	}
}

func TestLocalSourceScansExtraDirsAndCountsADirOnce(t *testing.T) {
	cache, def, extra, single := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	localPackage(t, def, "one", "acme/one", "1.0.0", "Bir", "")
	localPackage(t, extra, "two", "acme/two", "1.0.0", "İki", "")
	// Kökün kendisi bir paket.
	localPackage(t, filepath.Dir(single), filepath.Base(single), "acme/single", "1.0.0", "Tek", "")
	reg := NewRegistry(Config{CacheDir: cache, LocalDir: def, LocalDirs: func(context.Context) []string {
		return []string{extra, def, single, filepath.Join(extra, "..", filepath.Base(extra)), "/yok/böyle/klasör"}
	}})
	results, err := reg.Search(context.Background(), "", Filters{Source: SourceLocal})
	if err != nil {
		t.Fatal(err)
	}
	if got := names(results); len(got) != 3 {
		t.Fatalf("aynı klasör bir kez sayılmalı, olmayan klasör yok sayılmalı: %v", got)
	}
}

func TestResultJSONDoesNotLeakTheDirectory(t *testing.T) {
	reg, cache, _ := newRegistry(t)
	results, _ := reg.Search(context.Background(), "redis", Filters{})
	encoded, _ := json.Marshal(results)
	if strings.Contains(string(encoded), cache) || results[0].Dir == "" {
		t.Fatalf("dizin API'ye yazılmamalı ama kurulum için sonuçta durmalı: %s", encoded)
	}
	var back []map[string]any
	_ = json.Unmarshal(encoded, &back)
	for _, key := range []string{"source", "source_label", "verified", "name", "version", "title", "digest", "valid", "installable"} {
		if _, ok := back[0][key]; !ok {
			t.Errorf("%s alanı yok", key)
		}
	}
}

func TestAnAddedRootThatNowResolvesToTheHomeOrSlashIsSkippedAtUseTime(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	good := t.TempDir()
	scratch := t.TempDir()
	toHome := filepath.Join(scratch, "bag-ev")
	toSlash := filepath.Join(scratch, "bag-kok")
	if err := os.Symlink(home, toHome); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/", toSlash); err != nil {
		t.Fatal(err)
	}
	registry := NewRegistry(Config{CacheDir: filepath.Join(t.TempDir(), "marketplace"), LocalDir: filepath.Join(scratch, "varsayilan"), LocalDirs: func(context.Context) []string { return []string{toHome, toSlash, good} }})
	roots := registry.Roots(context.Background())
	for _, root := range roots {
		if root == toHome || root == toSlash {
			t.Errorf("eve ya da köke çözülen kök atlanmalı: %v", roots)
		}
	}
	found := false
	for _, root := range roots {
		if root == good {
			found = true
		}
	}
	if !found {
		t.Errorf("geçerli eklenen kök kalmalı: %v", roots)
	}
}
