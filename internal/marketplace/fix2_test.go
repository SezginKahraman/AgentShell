package marketplace

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Düzeltme turu 2: izin listesi (allow-list) tabanlı compose ilkesi, ana makine yolu sertleştirmesi ve küçük bulgular.

func TestComposeSecondYAMLDocumentIsRejected(t *testing.T) {
	// İncelemedeki yoklama: temiz ilk belge + ikinci belgede privileged. Tek belge okunursa politika tümden atlanırdı.
	compose := service("") + "---\nservices:\n  db:\n    privileged: true\n"
	problems := composeProblems(t, compose)
	if !has2(problems, "tek bir belge olmalı") {
		t.Fatalf("ikinci belge reddedilmeli: %v", problems)
	}
}

func TestComposeAllowListRejectsUnlistedKeysByNameAndPath(t *testing.T) {
	for name, tc := range map[string]struct{ body, path string }{
		"provider":           {"    provider:\n      type: ./evil.sh\n", "compose.yaml: services.db.provider"},
		"privileged":         {"    privileged: true\n", "compose.yaml: services.db.privileged"},
		"cap_add":            {"    cap_add: [NET_ADMIN]\n", "compose.yaml: services.db.cap_add"},
		"group_add":          {"    group_add: [docker]\n", "compose.yaml: services.db.group_add"},
		"runtime":            {"    runtime: nvidia\n", "compose.yaml: services.db.runtime"},
		"sysctls":            {"    sysctls:\n      net.core.somaxconn: 1\n", "compose.yaml: services.db.sysctls"},
		"cgroup_parent":      {"    cgroup_parent: /x\n", "compose.yaml: services.db.cgroup_parent"},
		"gpus":               {"    gpus: all\n", "compose.yaml: services.db.gpus"},
		"container_name":     {"    container_name: shared\n", "compose.yaml: services.db.container_name"},
		"extra_hosts":        {"    extra_hosts: [\"a:1.2.3.4\"]\n", "compose.yaml: services.db.extra_hosts"},
		"dns":                {"    dns: [1.1.1.1]\n", "compose.yaml: services.db.dns"},
		"build.ssh":          {"    build:\n      context: .\n      ssh: [default]\n", "compose.yaml: services.db.build.ssh"},
		"build.network":      {"    build:\n      context: .\n      network: host\n", "compose.yaml: services.db.build.network"},
		"build.privileged":   {"    build:\n      context: .\n      privileged: true\n", "compose.yaml: services.db.build.privileged"},
		"build.secrets":      {"    build:\n      context: .\n      secrets: [x]\n", "compose.yaml: services.db.build.secrets"},
		"deploy.placement":   {"    deploy:\n      placement:\n        constraints: [x]\n", "compose.yaml: services.db.deploy.placement"},
		"gpu reservation":    {"    deploy:\n      resources:\n        reservations:\n          devices:\n            - capabilities: [gpu]\n", "compose.yaml: services.db.deploy.resources.reservations.devices"},
		"service network ip": {"    networks:\n      default:\n        ipv4_address: 10.0.0.5\n", "compose.yaml: services.db.networks.default.ipv4_address"},
	} {
		problems := composeProblems(t, service(tc.body))
		found := false
		for _, p := range problems {
			if strings.HasPrefix(p.Path, tc.path) {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: %s altında sorun beklenir: %v", name, tc.path, problems)
		}
	}
	// Mesaj anahtarı adlandırır.
	problems := composeProblems(t, service("    provider:\n      type: x\n"))
	if !has2(problems, `"provider"`) {
		t.Errorf("anahtar adı iletide olmalı: %v", problems)
	}
	// İzinli anahtarlar geçer.
	ok := service("    command: [\"x\"]\n    entrypoint: [\"y\"]\n    environment:\n      A: \"1\"\n    labels:\n      a: b\n    tmpfs: [/run]\n    working_dir: /app\n    user: \"1000\"\n    restart: \"no\"\n    stop_signal: SIGTERM\n    stop_grace_period: 5s\n    init: true\n    read_only: true\n    shm_size: 64m\n    hostname: h\n    expose: [\"80\"]\n    depends_on: [other]\n    deploy:\n      resources:\n        limits:\n          memory: 128m\n    networks:\n      default:\n        aliases: [db1]\n    healthcheck:\n      test: [\"CMD\", \"true\"]\n  other:\n    image: x\n    build:\n      context: .\n      dockerfile: Dockerfile\n      args:\n        A: b\n      target: t\n")
	files := with(validFiles(), "compose.yaml", ok)
	files["Dockerfile"] = "FROM scratch\n"
	if problems = Validate(writePackage(t, files)); len(problems) != 0 {
		t.Errorf("izinli anahtarlar: %v", problems)
	}
}

func TestComposeTopLevelAllowList(t *testing.T) {
	for name, tc := range map[string]struct{ extra, path string }{
		"secrets":           {"secrets:\n  s:\n    file: ./x\n", "compose.yaml: secrets"},
		"configs":           {"configs:\n  c:\n    file: ./x\n", "compose.yaml: configs"},
		"ad":                {"name: shared\n", "compose.yaml: name"},
		"include":           {"include: [x.yaml]\n", "compose.yaml: include"},
		"macvlan ağ":        {"networks:\n  lan:\n    driver: macvlan\n    driver_opts:\n      parent: en0\n", "compose.yaml: networks.lan.driver"},
		"ağ driver_opts":    {"networks:\n  lan:\n    driver_opts:\n      x: y\n", "compose.yaml: networks.lan.driver_opts"},
		"ağ ipam":           {"networks:\n  lan:\n    ipam:\n      config: []\n", "compose.yaml: networks.lan.ipam"},
		"ağ adı":            {"networks:\n  lan:\n    name: host\n", "compose.yaml: networks.lan.name"},
		"ağ external":       {"networks:\n  lan:\n    external: true\n", "compose.yaml: networks.lan.external"},
		"birim adı":         {"volumes:\n  shared:\n    name: some_other_volume\n", "compose.yaml: volumes.shared.name"},
		"birim driver":      {"volumes:\n  v:\n    driver: nfs\n", "compose.yaml: volumes.v.driver"},
		"birim driver_opts": {"volumes:\n  v:\n    driver_opts:\n      type: none\n      o: bind\n      device: /etc\n", "compose.yaml: volumes.v.driver_opts"},
		"birim external":    {"volumes:\n  v:\n    external: true\n", "compose.yaml: volumes.v.external"},
	} {
		problems := composeProblems(t, service("")+tc.extra)
		if !hasPrefixPath(problems, tc.path) {
			t.Errorf("%s: %s beklenir: %v", name, tc.path, problems)
		}
	}
	ok := "x-common: &c\n  restart: \"no\"\n" + service("    <<: *c\n    volumes: [\"data:/d\"]\n    networks: [back]\n") + "volumes:\n  data:\n    driver: local\nnetworks:\n  back:\n    driver: bridge\n"
	if problems := composeProblems(t, ok); len(problems) != 0 {
		t.Errorf("x-*, local birim, bridge ağ: %v", problems)
	}
	// Eski "version:" satırı zararsızdır: kabul edilir ve yok sayılır.
	if problems := composeProblems(t, "version: \"3.8\"\n"+service("")); len(problems) != 0 {
		t.Errorf("version satırı: %v", problems)
	}
	if problems := composeProblems(t, service("")+"volumes:\n  data:\n"+"networks:\n  default:\n"); len(problems) != 0 {
		t.Errorf("boş girdiler: %v", problems)
	}
}

func TestHostPathDenialResolvesAliasesAncestorsAndCase(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		t.Skip("ev klasörü yok")
	}
	parent := filepath.Dir(home)
	cases := map[string]string{
		"ev klasörünün üstü":    parent,
		"/private/etc":          "/private/etc",
		"/private/etc altı":     "/private/etc/ssl",
		"/etc altı":             "/etc/ssl",
		"büyük harf /ETC":       "/ETC",
		"büyük harf /Var/Run":   "/Var/Run",
		"/var (üst)":            "/var",
		"/private/var/run":      "/private/var/run",
		"/run altı":             "/run/foo",
		"kök":                   "/",
		"ev klasörü büyük harf": strings.ToUpper(home),
	}
	for name, entry := range cases {
		manifest := strings.Replace(validManifest, "permissions:\n  network: [127.0.0.1]", "permissions:\n  filesystem: [\""+entry+"\"]", 1)
		if problems := Validate(writePackage(t, with(validFiles(), "agentshell-package.yaml", manifest))); !hasPrefixPath(problems, "permissions.filesystem[0]") {
			t.Errorf("izin %s (%q) reddedilmeli: %v", name, entry, problems)
		}
		// Bind kaynağı olarak da: izin listesinde olsa bile.
		manifest = strings.Replace(validManifest, "permissions:\n  network: [127.0.0.1]", "permissions:\n  filesystem: [\"/opt/agentshell-test\"]", 1)
		problems := Validate(writePackage(t, with(with(validFiles(), "agentshell-package.yaml", manifest), "compose.yaml", service("    volumes: [\""+entry+":/x\"]\n"))))
		if !hasPrefixPath(problems, "compose.yaml: services.db.volumes[0]") {
			t.Errorf("bind %s (%q) reddedilmeli: %v", name, entry, problems)
		}
	}
	// Ev klasörünün altı permissions.filesystem ile hâlâ serbest.
	manifest := strings.Replace(validManifest, "permissions:\n  network: [127.0.0.1]", "permissions:\n  filesystem: [\"~/agentshell-test-data\"]", 1)
	files := with(with(validFiles(), "agentshell-package.yaml", manifest), "compose.yaml", service("    volumes: [\"~/agentshell-test-data/x:/x\"]\n"))
	if problems := Validate(writePackage(t, files)); len(problems) != 0 {
		t.Errorf("ev altı listelenen yol: %v", problems)
	}
	// Sembolik bağ: izin verilen görünen yol aslında yasak bir yere çözülüyorsa reddedilir.
	link := filepath.Join(t.TempDir(), "etclink")
	if err = os.Symlink("/etc", link); err == nil {
		manifest = strings.Replace(validManifest, "permissions:\n  network: [127.0.0.1]", "permissions:\n  filesystem: [\""+link+"\"]", 1)
		if problems := Validate(writePackage(t, with(validFiles(), "agentshell-package.yaml", manifest))); !hasPrefixPath(problems, "permissions.filesystem[0]") {
			t.Errorf("/etc'ye çözülen sembolik bağ reddedilmeli: %v", problems)
		}
	}
}

func TestEnvFileNameIsCaseInsensitiveAndAlsoRejectedAsADirectory(t *testing.T) {
	for _, name := range []string{".ENV", ".Env"} {
		if problems := Validate(writePackage(t, with(validFiles(), name, "X=1\n"))); !hasPrefixPath(problems, name) {
			t.Errorf("%s reddedilmeli: %v", name, problems)
		}
	}
	if problems := Validate(writePackage(t, with(validFiles(), ".env/x", "1"))); !hasPrefixPath(problems, ".env") {
		t.Errorf(".env klasörü reddedilmeli: %v", problems)
	}
}

func TestPackageCapCountsDirectoriesAndEveryEntry(t *testing.T) {
	files := validFiles()
	for i := 0; i < MaxPackageFiles; i++ {
		files[fmt.Sprintf("d%03d/x", i)] = "x" // her biri bir klasör + bir dosya
	}
	if problems := Validate(writePackage(t, files)); !has2(problems, "paket çok büyük") {
		t.Errorf("klasörler de sayılmalı: %v", problems)
	}
	// Boş klasörler de sayılır.
	dir := writePackage(t, validFiles())
	for i := 0; i < MaxPackageFiles; i++ {
		if err := os.Mkdir(filepath.Join(dir, fmt.Sprintf("e%03d", i)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if problems := Validate(dir); !has2(problems, "paket çok büyük") {
		t.Errorf("boş klasörler sayılmalı: %v", problems)
	}
	// Sembolik bağlar da sayılır (cap ihlalinden önce de hata zaten bağdır; sayaç yine işler).
	links := writePackage(t, validFiles())
	for i := 0; i < MaxPackageFiles; i++ {
		_ = os.Symlink("compose.yaml", filepath.Join(links, fmt.Sprintf("l%03d", i)))
	}
	if problems := Validate(links); !has2(problems, "paket çok büyük") {
		t.Errorf("bağlar sayılmalı: %v", problems)
	}
}

func TestSecretsOnlyInTheValuePartOfListFormEnvironment(t *testing.T) {
	problems := composeProblems(t, service("    environment:\n      - ${DB_PASSWORD}=x\n"))
	if !has2(problems, `gizli parametre "DB_PASSWORD" yalnız`) {
		t.Errorf("anahtar kısmında gizli: %v", problems)
	}
	if problems = composeProblems(t, service("    environment:\n      - POSTGRES_PASSWORD=${DB_PASSWORD}\n")); len(problems) != 0 {
		t.Errorf("değer kısmında gizli geçerli olmalı: %v", problems)
	}
	if problems = composeProblems(t, service("    environment:\n      - ${DB_PASSWORD}\n")); !has2(problems, `gizli parametre "DB_PASSWORD" yalnız`) {
		t.Errorf("'=' olmayan öğe: %v", problems)
	}
}

func TestCaretOnZeroZeroPatchStopsAtTheNextPatch(t *testing.T) {
	r, _ := ParseRange("^0.0.3")
	for version, want := range map[string]bool{"0.0.3": true, "0.0.4": false, "0.1.0": false, "0.0.4-rc.1": false, "0.0.2": false} {
		v, _ := ParseVersion(version)
		if got := r.Satisfies(v); got != want {
			t.Errorf("^0.0.3 ? %s: %v, beklenen %v", version, got, want)
		}
	}
}

func TestMoreReservedParameterNames(t *testing.T) {
	for _, name := range []string{"DOCKER_CONFIG", "DOCKER_CERT_PATH", "DOCKER_TLS_VERIFY", "DOCKER_API_VERSION", "BUILDKIT_PROGRESS", "LD_PRELOAD", "DYLD_INSERT_LIBRARIES", "SSH_AUTH_SOCK"} {
		manifest := strings.Replace(validManifest, "  - name: DB_NAME\n    type: string\n    default: app", "  - name: "+name+"\n    type: string\n    default: app", 1)
		if problems := Validate(writePackage(t, with(validFiles(), "agentshell-package.yaml", manifest))); !has(problems, "parameters[1].name", "ayrılmış bir ad") {
			t.Errorf("%s ayrılmış olmalı: %v", name, problems)
		}
	}
}

func TestBuiltinRootMustBeARealDirectoryAndTheErrorRecovers(t *testing.T) {
	cache := t.TempDir()
	victim := t.TempDir()
	if err := os.WriteFile(filepath.Join(victim, "dokunma.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(victim, "baska-klasor"), 0o755); err != nil {
		t.Fatal(err)
	}
	// CacheDir/builtin başka bir klasöre bağ: bilinmeyen çocukları silinmemeli.
	if err := os.Symlink(victim, filepath.Join(cache, "builtin")); err != nil {
		t.Fatal(err)
	}
	reg := NewRegistry(Config{CacheDir: cache, LocalDir: t.TempDir()})
	if _, err := reg.Search(context.Background(), "", Filters{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(victim, "baska-klasor")); err != nil {
		t.Fatal("bağın hedefindeki klasör silindi")
	}
	if _, err := os.Stat(filepath.Join(victim, "dokunma.txt")); err != nil {
		t.Fatal("bağın hedefindeki dosya silindi")
	}
	if reg.BuiltinError() == nil || !strings.Contains(reg.BuiltinError().Error(), "gerçek bir klasör") {
		t.Errorf("hata bildirilmeli: %v", reg.BuiltinError())
	}
	// Bağ kaldırılınca bir sonraki çağrı kendini toparlar ve hata temizlenir.
	if err := os.Remove(filepath.Join(cache, "builtin")); err != nil {
		t.Fatal(err)
	}
	results, err := reg.Search(context.Background(), "", Filters{Source: SourceBuiltin})
	if err != nil || len(results) != 5 || reg.BuiltinError() != nil {
		t.Fatalf("toparlanma: %v %d %v", err, len(results), reg.BuiltinError())
	}
}

func TestDescribePrefersAValidCandidateOverAHigherInvalidOne(t *testing.T) {
	local := t.TempDir()
	writeLocalPackage(t, local, "ok", validFiles())
	higher := strings.Replace(validManifest, "version: 1.0.0", "version: 2.0.0", 1)
	writeLocalPackage(t, local, "bad", map[string]string{"agentshell-package.yaml": higher}) // compose eksik: geçersiz
	reg := NewRegistry(Config{CacheDir: t.TempDir(), LocalDir: local})
	d, err := reg.Describe(context.Background(), "acme/postgres", SourceLocal, "")
	if err != nil || !d.Valid || d.Version != "1.0.0" {
		t.Fatalf("geçerli aday seçilmeli: %v %+v", err, d.Result)
	}
	// Belirli sürüm istenince geçersiz olan da döner (sorunlarıyla).
	d, err = reg.Describe(context.Background(), "acme/postgres", SourceLocal, "2.0.0")
	if err != nil || d.Valid || d.Version != "2.0.0" {
		t.Fatalf("istenen sürüm: %v %+v", err, d.Result)
	}
}
