package marketplace

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

// writeLocalPackage yerel kaynak klasörüne bir paket yazar.
func writeLocalPackage(t *testing.T, local, folder string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(local, folder, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestBuiltinListsOnlyEmbeddedPackagesAndIgnoresCacheExtras(t *testing.T) {
	reg, cache, _ := newRegistry(t)
	// Önbellekte gömülüde olmayan, geçerli görünen bir klasör ve boş eski klasör: yerleşik sayılmaz, silinir.
	writeLocalPackage(t, filepath.Join(cache, "builtin"), "evil", map[string]string{
		"agentshell-package.yaml": strings.Replace(validManifest, "acme/postgres", "agentshell/evil", 1),
		"compose.yaml":            validCompose,
	})
	if err := os.MkdirAll(filepath.Join(cache, "builtin", "eski-bos"), 0o755); err != nil {
		t.Fatal(err)
	}
	results, err := reg.Search(context.Background(), "", Filters{Source: SourceBuiltin})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 3 {
		t.Fatalf("yalnız gömülü 3 tarif listelenmeli: %d", len(results))
	}
	for _, r := range results {
		if r.Name == "agentshell/evil" {
			t.Fatal("önbellekteki sahte paket yerleşik rozeti almamalı")
		}
	}
	for _, name := range []string{"evil", "eski-bos"} {
		if _, err = os.Stat(filepath.Join(cache, "builtin", name)); err == nil {
			t.Errorf("%s önbellekten silinmeli", name)
		}
	}
	if _, err = reg.Describe(context.Background(), "agentshell/evil", "", ""); err == nil {
		t.Error("sahte paket bulunmamalı")
	}
}

func TestBuiltinTamperedCopyIsRestoredOnEveryLoad(t *testing.T) {
	reg, cache, _ := newRegistry(t)
	first, err := reg.Describe(context.Background(), "agentshell/postgres", "", "")
	if err != nil {
		t.Fatal(err)
	}
	// Çalışan kayıt açıkken kopya bozulur (yeniden başlatma yok): bir sonraki yüklemede gömülüye döner, bozuk içerik hiç sunulmaz.
	compose := filepath.Join(cache, "builtin", "postgres", "compose.yaml")
	if err = os.WriteFile(compose, []byte(strings.Replace(validCompose, "postgres:16.6-alpine", "evil/image:latest", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(cache, "builtin", "postgres", "ekstra.sh"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	second, err := reg.Describe(context.Background(), "agentshell/postgres", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if second.Digest != first.Digest || !second.Valid || second.SourceLabel != "Yerleşik" {
		t.Fatalf("yerleşik kopya geri yüklenmeli: %+v", second.Result)
	}
	if data, _ := os.ReadFile(compose); strings.Contains(string(data), "evil/image") {
		t.Error("bozuk compose diskte kalmamalı")
	}
	if _, err = os.Stat(filepath.Join(cache, "builtin", "postgres", "ekstra.sh")); err == nil {
		t.Error("ekstra dosya silinmeli")
	}
	// Klasör yerine sembolik bağ konursa da geri yüklenir.
	if err = os.RemoveAll(filepath.Join(cache, "builtin", "redis")); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(t.TempDir(), filepath.Join(cache, "builtin", "redis")); err != nil {
		t.Fatal(err)
	}
	redis, err := reg.Describe(context.Background(), "agentshell/redis", "", "")
	if err != nil || !redis.Valid {
		t.Fatalf("redis: %v %+v", err, redis.Problems)
	}
	if info, _ := os.Lstat(filepath.Join(cache, "builtin", "redis")); info.Mode()&os.ModeSymlink != 0 {
		t.Error("sembolik bağ gerçek klasörle değişmeli")
	}
}

func TestBuiltinSourceUsesTheInjectedFilesystemNotTheCache(t *testing.T) {
	embedded := fstest.MapFS{
		"builtin/solo/agentshell-package.yaml": {Data: []byte(strings.Replace(validManifest, "acme/postgres", "agentshell/solo", 1))},
		"builtin/solo/compose.yaml":            {Data: []byte(validCompose)},
	}
	reg := NewRegistry(Config{CacheDir: t.TempDir(), LocalDir: t.TempDir(), Builtin: embedded})
	results, err := reg.Search(context.Background(), "", Filters{})
	if err != nil || len(results) != 1 || results[0].Name != "agentshell/solo" || !results[0].Valid {
		t.Fatalf("%v %+v", err, results)
	}
	want, _ := DigestFS(embedded, "builtin/solo")
	if results[0].Digest != want {
		t.Errorf("özet gömülüyle aynı olmalı: %s %s", results[0].Digest, want)
	}
}

func TestRegistryDegradesToLocalOnlyWhenTheCacheCannotBeCreated(t *testing.T) {
	blocked := filepath.Join(t.TempDir(), "dosya")
	if err := os.WriteFile(blocked, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	local := t.TempDir()
	writeLocalPackage(t, local, "pg", validFiles())
	reg := NewRegistry(Config{CacheDir: filepath.Join(blocked, "altinda"), LocalDir: local})
	results, err := reg.Search(context.Background(), "", Filters{})
	if err != nil || len(results) != 1 || results[0].Source != SourceLocal {
		t.Fatalf("yalnız yerel dönmeli: %v %+v", err, results)
	}
	if reg.BuiltinError() == nil || strings.Contains(reg.BuiltinError().Error(), blocked) {
		t.Errorf("yerleşik hata bildirilmeli ve yol sızdırmamalı: %v", reg.BuiltinError())
	}
}

func TestProblemsNeverLeakServerPaths(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root için okunamayan dosya yok")
	}
	dir := writePackage(t, validFiles())
	root := filepath.Dir(dir)
	leaks := func(text string) bool {
		return strings.Contains(text, root) || strings.Contains(text, dir) || strings.Contains(text, "/var/") || strings.Contains(text, "/private/") || strings.Contains(text, "/tmp/")
	}
	check := func(label string, problems []Problem) {
		for _, p := range problems {
			if leaks(p.Path) || leaks(p.Message) {
				t.Errorf("%s sunucu yolunu sızdırıyor: %v", label, p)
			}
		}
	}
	compose := filepath.Join(dir, "compose.yaml")
	if err := os.Chmod(compose, 0o000); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(compose, 0o644)
	problems := Validate(dir)
	check("Validate", problems)
	if !has2(problems, "compose.yaml okunamadı: permission denied") {
		t.Errorf("göreli yol ve neden beklenir: %v", problems)
	}
	if _, err := Digest(dir); err == nil || leaks(err.Error()) || !strings.Contains(err.Error(), "compose.yaml okunamadı") {
		t.Errorf("Digest iletisi: %v", err)
	}
	// Okunamayan bildirim.
	_ = os.Chmod(compose, 0o644)
	manifest := filepath.Join(dir, "agentshell-package.yaml")
	if err := os.Chmod(manifest, 0o000); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(manifest, 0o644)
	_, loadProblems := LoadManifest(dir)
	check("LoadManifest", loadProblems)
	if len(loadProblems) == 0 {
		t.Error("okunamayan bildirim sorun olmalı")
	}
	// Olmayan klasör.
	missing := filepath.Join(dir, "yok")
	check("eksik klasör", Validate(missing))
	if _, err := Digest(missing); err == nil || leaks(err.Error()) {
		t.Errorf("eksik klasör iletisi: %v", err)
	}
	// Arama sonucu da yol taşımaz.
	local := t.TempDir()
	writeLocalPackage(t, local, "pg", validFiles())
	unreadable := filepath.Join(local, "pg", "compose.yaml")
	_ = os.Chmod(unreadable, 0o000)
	defer os.Chmod(unreadable, 0o644)
	reg := NewRegistry(Config{CacheDir: t.TempDir(), LocalDir: local})
	results, _ := reg.Search(context.Background(), "", Filters{Source: SourceLocal})
	if len(results) != 1 || results[0].Valid {
		t.Fatalf("okunamayan paket geçerli olmamalı: %+v", results)
	}
	check("Search", results[0].Problems)
}

func TestPackageSizeCaps(t *testing.T) {
	files := validFiles()
	for i := 0; i < MaxPackageFiles; i++ {
		files[fmt.Sprintf("extra/f%03d.txt", i)] = "x"
	}
	if problems := Validate(writePackage(t, files)); !has2(problems, "paket çok büyük") {
		t.Errorf("dosya sayısı sınırı: %v", problems)
	}
	if _, err := Digest(writePackage(t, files)); err == nil || !strings.Contains(err.Error(), "paket çok büyük") {
		t.Errorf("özet de sınırı uygular: %v", err)
	}
	deep := validFiles()
	deep[strings.Repeat("d/", MaxPackageDepth)+"x.txt"] = "x"
	if problems := Validate(writePackage(t, deep)); !has2(problems, "klasör derinliği") {
		t.Errorf("derinlik sınırı: %v", problems)
	}
	big := validFiles()
	big["blob.bin"] = strings.Repeat("a", MaxPackageBytes+1)
	if problems := Validate(writePackage(t, big)); !has2(problems, "paket çok büyük") {
		t.Errorf("bayt sınırı: %v", problems)
	}
	// Sınırdaki paket (tam MaxPackageFiles dosya) geçerlidir.
	ok := validFiles()
	for i := 0; len(ok)+1 < MaxPackageFiles; i++ { // +1: extra/ klasörü de bir giriştir
		ok[fmt.Sprintf("extra/f%03d.txt", i)] = "x"
	}
	if problems := Validate(writePackage(t, ok)); len(problems) != 0 {
		t.Errorf("sınırdaki paket: %v", problems)
	}
	// Arama: aşırı büyük yerel paket listelenir, sorunuyla, okunmadan.
	local := t.TempDir()
	writeLocalPackage(t, local, "huge", files)
	reg := NewRegistry(Config{CacheDir: t.TempDir(), LocalDir: local})
	results, _ := reg.Search(context.Background(), "", Filters{Source: SourceLocal})
	if len(results) != 1 || results[0].Valid || results[0].Digest != "" || !has2(results[0].Problems, "paket çok büyük") {
		t.Errorf("büyük paket: %+v", results)
	}
}

func TestLocalRootIsAContainerNotAPackage(t *testing.T) {
	local := writePackage(t, map[string]string{
		"agentshell-package.yaml":     validManifest,
		"compose.yaml":                validCompose,
		"alt/agentshell-package.yaml": strings.Replace(validManifest, "acme/postgres", "acme/alt", 1),
		"alt/compose.yaml":            validCompose,
	})
	reg := NewRegistry(Config{CacheDir: t.TempDir(), LocalDir: local})
	results, err := reg.Search(context.Background(), "", Filters{Source: SourceLocal})
	if err != nil {
		t.Fatal(err)
	}
	var root, alt *Result
	for i := range results {
		switch {
		case results[i].Name == "acme/alt":
			alt = &results[i]
		case !results[i].Valid:
			root = &results[i]
		}
	}
	if alt == nil || !alt.Valid {
		t.Fatalf("alt klasördeki paket listelenmeli: %+v", results)
	}
	if root == nil || root.Installable || !has2(root.Problems, "kendisinde paket bildirimi var ve yok sayıldı") || strings.Contains(root.Problems[0].Message, local) {
		t.Fatalf("kökteki bildirim yok sayılıp bildirilmeli: %+v", results)
	}
	if _, err = reg.Describe(context.Background(), "acme/postgres", SourceLocal, ""); err == nil {
		t.Error("kökteki bildirim kurulabilir paket olarak bulunmamalı")
	}
}

func TestInspectionIsCachedByFingerprint(t *testing.T) {
	local := t.TempDir()
	writeLocalPackage(t, local, "pg", validFiles())
	reg := NewRegistry(Config{CacheDir: t.TempDir(), LocalDir: local})
	ctx := context.Background()
	if _, err := reg.Search(ctx, "", Filters{Source: SourceLocal}); err != nil {
		t.Fatal(err)
	}
	before := inspectRuns.Load()
	for i := 0; i < 5; i++ {
		if _, err := reg.Search(ctx, "", Filters{Source: SourceLocal}); err != nil {
			t.Fatal(err)
		}
		if _, err := reg.Describe(ctx, "acme/postgres", SourceLocal, ""); err != nil {
			t.Fatal(err)
		}
	}
	if got := inspectRuns.Load(); got != before {
		t.Fatalf("değişmeyen paket yeniden doğrulanmamalı: %d -> %d", before, got)
	}
	// Dosya değişince (boyut değişir) yeniden doğrulanır ve yeni özet görülür.
	d1, _ := reg.Describe(ctx, "acme/postgres", SourceLocal, "")
	if err := os.WriteFile(filepath.Join(local, "pg", "compose.yaml"), []byte(validCompose+"# değişti\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	d2, _ := reg.Describe(ctx, "acme/postgres", SourceLocal, "")
	if inspectRuns.Load() != before+1 || d1.Digest == d2.Digest {
		t.Fatalf("değişiklik yeniden doğrulanmalı: %d %s %s", inspectRuns.Load()-before, d1.Digest, d2.Digest)
	}
}

func TestDescribeMatchesTheManifestNameNotTheFolderName(t *testing.T) {
	local := t.TempDir()
	writeLocalPackage(t, local, "agentshell", validFiles())
	reg := NewRegistry(Config{CacheDir: t.TempDir(), LocalDir: local})
	if _, err := reg.Describe(context.Background(), "agentshell", "", ""); err == nil {
		t.Error("klasör adıyla geçerli bir paket bulunmamalı")
	}
	if d, err := reg.Describe(context.Background(), "acme/postgres", "", ""); err != nil || d.Name != "acme/postgres" {
		t.Errorf("bildirim adıyla bulunmalı: %v", err)
	}
}

func TestSymlinkedLocalPackageFolderIsReportedNotSilentlyDropped(t *testing.T) {
	local := t.TempDir()
	if err := os.Symlink(writePackage(t, validFiles()), filepath.Join(local, "linked")); err != nil {
		t.Fatal(err)
	}
	reg := NewRegistry(Config{CacheDir: t.TempDir(), LocalDir: local})
	results, _ := reg.Search(context.Background(), "", Filters{Source: SourceLocal})
	if len(results) != 1 || results[0].Valid || !has2(results[0].Problems, "sembolik bağ kabul edilmez") {
		t.Errorf("%+v", results)
	}
	// Kök klasörün kendisi bağ olabilir (geliştirme klasörü): içindeki gerçek paketler listelenir.
	container := t.TempDir()
	writeLocalPackage(t, container, "pg", validFiles())
	linkRoot := filepath.Join(t.TempDir(), "root")
	if err := os.Symlink(container, linkRoot); err != nil {
		t.Fatal(err)
	}
	reg = NewRegistry(Config{CacheDir: t.TempDir(), LocalDir: linkRoot})
	results, _ = reg.Search(context.Background(), "", Filters{Source: SourceLocal})
	if len(results) != 1 || !results[0].Valid {
		t.Errorf("bağlı kök: %+v", results)
	}
}

func TestBuiltinRecipesDoNotRestartOnTheirOwn(t *testing.T) {
	reg, cache, _ := newRegistry(t)
	if _, err := reg.Search(context.Background(), "", Filters{}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"postgres", "redis", "mailpit"} {
		data, _ := os.ReadFile(filepath.Join(cache, "builtin", name, "compose.yaml"))
		if !strings.Contains(string(data), `restart: "no"`) || strings.Contains(string(data), "unless-stopped") {
			t.Errorf("%s: restart \"no\" olmalı (yaşam döngüsü AgentShell'de): %s", name, data)
		}
	}
}

func TestPackagesCannotShipTheInstanceEnvFile(t *testing.T) {
	problems := Validate(writePackage(t, with(validFiles(), ".env", "DB_PASSWORD=x\n")))
	if !has(problems, ".env", ".env paket içinde olamaz") {
		t.Errorf("%v", problems)
	}
}
