package marketplace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// composeProblems verilen compose metniyle geçerli paketi doğrular.
func composeProblems(t *testing.T, compose string) []Problem {
	t.Helper()
	return Validate(writePackage(t, with(validFiles(), "compose.yaml", compose)))
}

// service db servisine ek alanlar koyan bir compose üretir.
func service(extra string) string {
	return "services:\n  db:\n    image: postgres:16.6-alpine\n" + extra
}

func TestComposePolicyPorts(t *testing.T) {
	bad := map[string]string{
		"yalnız ana makine": "    ports: [\"5432:5432\"]\n",
		"tüm arayüzler":     "    ports: [\"0.0.0.0:5432:5432\"]\n",
		"yalnız konteyner":  "    ports: [\"5432\"]\n",
		"sayı":              "    ports: [5432]\n",
		"ipv6":              "    ports: [\"[::1]:5432:5432\"]\n",
		"boş ana makine ip": "    ports: [\":5432:5432\"]\n",
		"uzun biçim ip'siz": "    ports:\n      - target: 5432\n        published: 5432\n",
		"uzun biçim yanlış": "    ports:\n      - target: 5432\n        host_ip: 0.0.0.0\n",
		"parametreli adres": "    ports: [\"${DB_NAME}:5432:5432\"]\n",
		"yalnız önek":       "    ports: [\"127.0.0.1:\"]\n",
	}
	for name, body := range bad {
		problems := composeProblems(t, service(body))
		found := false
		for _, p := range problems {
			if strings.HasPrefix(p.Path, "compose.yaml: services.db.ports[0]") {
				found = true
			}
		}
		if !found {
			t.Errorf("%s reddedilmeli: %v", name, problems)
		}
	}
	for name, body := range map[string]string{
		"rastgele ana makine portu": "    ports: [\"127.0.0.1::5432\"]\n",
		"sabit ana makine portu":    "    ports: [\"127.0.0.1:6000:5432\"]\n",
		"udp":                       "    ports: [\"127.0.0.1::5432/udp\"]\n",
		"uzun biçim":                "    ports:\n      - target: 5432\n        host_ip: 127.0.0.1\n",
		"expose":                    "    expose: [\"5432\"]\n",
	} {
		if problems := composeProblems(t, service(body)); len(problems) != 0 {
			t.Errorf("%s geçerli olmalı: %v", name, problems)
		}
	}
}

func TestComposePolicyForbiddenServiceKeys(t *testing.T) {
	for key, body := range map[string]string{
		"privileged":       "    privileged: true\n",
		"network_mode":     "    network_mode: host\n",
		"network_mode kap": "    network_mode: \"container:other\"\n",
		"pid":              "    pid: host\n",
		"ipc":              "    ipc: host\n",
		"cap_add":          "    cap_add: [NET_ADMIN]\n",
		"devices":          "    devices: [\"/dev/kvm:/dev/kvm\"]\n",
		"security_opt":     "    security_opt: [\"seccomp:unconfined\"]\n",
		"userns_mode":      "    userns_mode: host\n",
		"extends":          "    extends:\n      file: other.yaml\n      service: x\n",
		"container_name":   "    container_name: shared-db\n",
		"volumes_from":     "    volumes_from: [other]\n",
	} {
		field := strings.Fields(strings.ReplaceAll(key, " kap", ""))[0]
		problems := composeProblems(t, service(body))
		if !has(problems, "compose.yaml: services.db."+field, "") && !hasPrefixPath(problems, "compose.yaml: services.db."+field) {
			t.Errorf("%s reddedilmeli: %v", key, problems)
		}
	}
	// İzin listesi: privileged: false bile listede olmadığı için reddedilir.
	if problems := composeProblems(t, service("    privileged: false\n")); !hasPrefixPath(problems, "compose.yaml: services.db.privileged") {
		t.Errorf("privileged: false: %v", problems)
	}
	// include üst düzeyde reddedilir.
	problems := composeProblems(t, "include:\n  - other.yaml\n"+service(""))
	if !hasPrefixPath(problems, "compose.yaml: include") {
		t.Errorf("include: %v", problems)
	}
}

func hasPrefixPath(problems []Problem, prefix string) bool {
	for _, p := range problems {
		if strings.HasPrefix(p.Path, prefix) {
			return true
		}
	}
	return false
}

func TestComposePolicyDockerSocketIsNeverMountable(t *testing.T) {
	for name, body := range map[string]string{
		"kısa":         "    volumes: [\"/var/run/docker.sock:/var/run/docker.sock\"]\n",
		"run":          "    volumes: [\"/run/docker.sock:/var/run/docker.sock:ro\"]\n",
		"uzun":         "    volumes:\n      - type: bind\n        source: /var/run/docker.sock\n        target: /s\n",
		"orbstack":     "    volumes: [\"~/.orbstack/run/docker.sock:/s\"]\n",
		"ortam değeri": "    environment:\n      DOCKER: unix:///var/run/docker.sock\n",
		"komut":        "    command: [\"x\", \"/var/run/docker.sock\"]\n",
	} {
		problems := composeProblems(t, service(body))
		if !hasPrefixPath(problems, "compose.yaml: services.db.") {
			t.Errorf("%s reddedilmeli: %v", name, problems)
		}
	}
	// permissions.filesystem ile listelense bile docker.sock reddedilir.
	manifest := strings.Replace(validManifest, "permissions:\n  network: [127.0.0.1]", "permissions:\n  network: [127.0.0.1]\n  filesystem: [/var/run/docker.sock]", 1)
	files := with(with(validFiles(), "agentshell-package.yaml", manifest), "compose.yaml", service("    volumes: [\"/var/run/docker.sock:/s\"]\n"))
	if problems := Validate(writePackage(t, files)); !hasPrefixPath(problems, "compose.yaml: services.db.volumes[0]") {
		t.Errorf("listelense de reddedilmeli: %v", problems)
	}
}

func TestComposePolicyBindMounts(t *testing.T) {
	home, _ := os.UserHomeDir()
	ok := []string{"./data:/data", "data:/data", "pgdata:/var/lib/postgresql/data", "/data", "./a/b:/x:ro"}
	for _, source := range ok {
		compose := service("    volumes: [\"" + source + "\"]\n")
		if !strings.HasPrefix(source, ".") {
			compose += "volumes:\n  " + strings.SplitN(source, ":", 2)[0] + ":\n"
		}
		if strings.HasPrefix(source, "/") || strings.HasPrefix(source, "data") && !strings.Contains(source, "./") {
			compose = service("    volumes: [\"" + source + "\"]\n")
		}
		if problems := composeProblems(t, compose); len(problems) != 0 {
			t.Errorf("%s geçerli olmalı: %v", source, problems)
		}
	}
	denied := map[string]string{
		"kök":              "/:/host",
		"etc":              "/etc:/etc",
		"var run":          "/var/run:/x",
		"var run altı":     "/var/run/foo:/x",
		"ev klasörü":       "~:/home",
		"izinsiz mutlak":   "/Users/someone/code:/code",
		"izinsiz ev":       "~/code:/code",
		"paket dışı":       "../outside:/x",
		"derin paket dışı": "./a/../../outside:/x",
		"özet dışı .git":   "./.git:/x",
		"parametreli":      "${DB_NAME}:/x",
	}
	for name, mount := range denied {
		problems := composeProblems(t, service("    volumes: [\""+mount+"\"]\n"))
		if !hasPrefixPath(problems, "compose.yaml: services.db.volumes[0]") {
			t.Errorf("%s (%s) reddedilmeli: %v", name, mount, problems)
		}
	}
	// Listelenen ev altı yol serbest; ama listelense bile ev klasörünün kendisi ve kök listelenemez.
	if home != "" {
		manifest := strings.Replace(validManifest, "permissions:\n  network: [127.0.0.1]", "permissions:\n  network: [127.0.0.1]\n  filesystem: [\"~/agentshell-test-data\"]", 1)
		files := with(with(validFiles(), "agentshell-package.yaml", manifest), "compose.yaml", service("    volumes: [\"~/agentshell-test-data/x:/x\"]\n"))
		if problems := Validate(writePackage(t, files)); len(problems) != 0 {
			t.Errorf("listelenen yol: %v", problems)
		}
		for _, entry := range []string{"/", "/etc", "~", home, "relative/path"} {
			manifest = strings.Replace(validManifest, "permissions:\n  network: [127.0.0.1]", "permissions:\n  filesystem: [\""+entry+"\"]", 1)
			if problems := Validate(writePackage(t, with(validFiles(), "agentshell-package.yaml", manifest))); !hasPrefixPath(problems, "permissions.filesystem[0]") {
				t.Errorf("izin %q reddedilmeli: %v", entry, problems)
			}
		}
	}
	// Uzun biçimde de aynı kural.
	problems := composeProblems(t, service("    volumes:\n      - type: bind\n        source: /etc\n        target: /e\n"))
	if !hasPrefixPath(problems, "compose.yaml: services.db.volumes[0].source") {
		t.Errorf("uzun biçim: %v", problems)
	}
	// Adlandırılmış birim üst düzeyde external ise ve driver_opts ile ana makine yoluna bağlanıyorsa reddedilir.
	problems = composeProblems(t, service("    volumes: [\"v:/x\"]\n")+"volumes:\n  v:\n    external: true\n")
	if !hasPrefixPath(problems, "compose.yaml: volumes.v.external") {
		t.Errorf("external birim: %v", problems)
	}
	problems = composeProblems(t, service("    volumes: [\"v:/x\"]\n")+"volumes:\n  v:\n    driver_opts:\n      type: none\n      o: bind\n      device: /etc\n")
	if !hasPrefixPath(problems, "compose.yaml: volumes.v.driver_opts") {
		t.Errorf("driver_opts device: %v", problems)
	}
}

func TestComposePolicyBuildAndEnvFilesStayInsidePackage(t *testing.T) {
	for name, body := range map[string]string{
		"build kısa dışı":    "    build: ../x\n",
		"build mutlak":       "    build: /tmp/x\n",
		"build uzak":         "    build: https://github.com/a/b.git\n",
		"build uzun dışı":    "    build:\n      context: ../x\n",
		"dockerfile dışı":    "    build:\n      context: .\n      dockerfile: ../Dockerfile\n",
		"ek bağlam":          "    build:\n      context: .\n      additional_contexts:\n        x: ../y\n",
		"env_file dışı":      "    env_file: ../x.env\n",
		"env_file mutlak":    "    env_file: [/etc/passwd]\n",
		"env_file eksik":     "    env_file: db.env\n",
		"env_file uzun dışı": "    env_file:\n      - path: ../x.env\n",
	} {
		problems := composeProblems(t, service(body))
		if !hasPrefixPath(problems, "compose.yaml: services.db.") {
			t.Errorf("%s reddedilmeli: %v", name, problems)
		}
	}
	files := with(with(validFiles(), "compose.yaml", service("    build: ./app\n    env_file: [db.env]\n")), "db.env", "A=1\n")
	files["app/Dockerfile"] = "FROM scratch\n"
	if problems := Validate(writePackage(t, files)); len(problems) != 0 {
		t.Errorf("paket içi build ve env_file: %v", problems)
	}
	// İsteğe bağlı env_file eksik olabilir.
	if problems := composeProblems(t, service("    env_file:\n      - path: opt.env\n        required: false\n")); len(problems) != 0 {
		t.Errorf("isteğe bağlı env_file: %v", problems)
	}
}

func TestComposeInterpolationRules(t *testing.T) {
	for name, tc := range map[string]struct{ body, message string }{
		"süslüsüz":          {"    environment:\n      A: $DB_NAME\n", "$DB_NAME yerine ${DB_NAME} yaz"},
		"süslüsüz sonda":    {"    command: echo $\n", "geçersiz '$'"},
		"iç içe varsayılan": {"    environment:\n      A: ${DB_NAME:-${DB_PASSWORD}}\n", "iç içe"},
		"kapanmayan":        {"    environment:\n      A: ${DB_NAME\n", "kapanmayan"},
		"tanımsız":          {"    environment:\n      A: ${NOPE:-x}\n", `"NOPE" tanımlı değil`},
		"compose işleci":    {"    environment:\n      A: ${DB_NAME:?hata}\n", "geçersiz"},
		"anahtarda":         {"    environment:\n      ${NOPE}: x\n", "tanımlı değil"},
	} {
		problems := composeProblems(t, service(tc.body))
		if !hasPrefixPath(problems, "compose.yaml: services.db.") || !has2(problems, tc.message) {
			t.Errorf("%s: %v", name, problems)
		}
	}
	// $$ kabuğa bırakılan literal, ${AD} ve ${AD:-varsayılan} geçerli.
	valid := service("    environment:\n      A: ${DB_NAME}\n      B: ${DB_NAME:-app}\n      C: price is $$5\n    healthcheck:\n      test: [\"CMD-SHELL\", \"pg_isready -U $${POSTGRES_USER}\"]\n")
	if problems := composeProblems(t, valid); len(problems) != 0 {
		t.Errorf("geçerli başvurular: %v", problems)
	}
	// Yorumlardaki $ başvuru sayılmaz.
	if problems := composeProblems(t, "# ${NOPE} $X\n"+service("")); len(problems) != 0 {
		t.Errorf("yorum: %v", problems)
	}
}

func has2(problems []Problem, contains string) bool {
	for _, p := range problems {
		if strings.Contains(p.Message, contains) {
			return true
		}
	}
	return false
}

func TestSecretParameterOnlyInComposeEnvironmentValues(t *testing.T) {
	for name, body := range map[string]string{
		"command":        "    command: [\"run\", \"${DB_PASSWORD}\"]\n",
		"entrypoint":     "    entrypoint: sh -c ${DB_PASSWORD}\n",
		"healthcheck":    "    healthcheck:\n      test: [\"CMD\", \"x\", \"${DB_PASSWORD}\"]\n",
		"label":          "    labels:\n      pw: ${DB_PASSWORD}\n",
		"image":          "",
		"ortam anahtarı": "    environment:\n      ${DB_PASSWORD}: x\n",
		"ports":          "    ports: [\"127.0.0.1:${DB_PASSWORD}:5432\"]\n",
	} {
		compose := service(body)
		if name == "image" {
			compose = "services:\n  db:\n    image: postgres:${DB_PASSWORD}\n"
		}
		problems := composeProblems(t, compose)
		if !has2(problems, `gizli parametre "DB_PASSWORD" yalnız services.<servis>.environment değerlerinde kullanılabilir`) {
			t.Errorf("%s: %v", name, problems)
		}
	}
	for name, body := range map[string]string{
		"harita": "    environment:\n      POSTGRES_PASSWORD: ${DB_PASSWORD}\n",
		"liste":  "    environment:\n      - POSTGRES_PASSWORD=${DB_PASSWORD}\n",
		"gömülü": "    environment:\n      URL: postgres://app:${DB_PASSWORD}@x/db\n",
	} {
		if problems := composeProblems(t, service(body)); len(problems) != 0 {
			t.Errorf("%s geçerli olmalı: %v", name, problems)
		}
	}
}

func TestReferencesIntoDigestIgnoredPathsAreRejected(t *testing.T) {
	// Özet .git ve .DS_Store'u atlar; bildirim bunlara değinirse özet o dosyayı kapsamaz (kurulum sonrası değişebilir): doğrulama hatası.
	manifest := strings.Replace(validManifest, "compose: compose.yaml", "compose: .git/compose.yaml", 1)
	problems := Validate(writePackage(t, map[string]string{"agentshell-package.yaml": manifest, ".git/compose.yaml": validCompose}))
	if !has(problems, "provides[0].compose", `".git" altına değiniyor`) {
		t.Errorf("compose .git altında: %v", problems)
	}
	problems = Validate(writePackage(t, with(map[string]string{"agentshell-package.yaml": strings.Replace(validManifest, "icon: database", "icon: sub/.DS_Store.svg", 1), "compose.yaml": validCompose}, "sub/.DS_Store.svg", "<svg/>")))
	if len(problems) != 0 {
		t.Errorf(".DS_Store.svg adı bileşen değildir, geçerli olmalı: %v", problems)
	}
	manifest = strings.Replace(validManifest, "icon: database", "icon: .DS_Store/x.svg", 1)
	problems = Validate(writePackage(t, map[string]string{"agentshell-package.yaml": manifest, "compose.yaml": validCompose, ".DS_Store/x.svg": "<svg/>"}))
	if !has(problems, "icon", `".DS_Store" altına değiniyor`) {
		t.Errorf("simge .DS_Store altında: %v", problems)
	}
	// Özet, başvurulan her (geçerli) dosyayı kapsar: referans verilen dosyanın değişmesi özeti değiştirir.
	files := validFiles()
	dir := writePackage(t, files)
	before, _ := Digest(dir)
	if err := os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte(validCompose+"# x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if after, _ := Digest(dir); after == before {
		t.Error("compose değişince özet değişmeli")
	}
}

func TestReservedParameterNamesAndGenerateRules(t *testing.T) {
	edit := func(old, new string) []Problem {
		return Validate(writePackage(t, with(validFiles(), "agentshell-package.yaml", strings.Replace(validManifest, old, new, 1))))
	}
	for _, name := range []string{"DOCKER_HOST", "DOCKER_CONTEXT", "COMPOSE_PROJECT_NAME", "COMPOSE_FILE", "PATH", "HOME"} {
		problems := edit("  - name: DB_NAME\n    type: string\n    default: app", "  - name: "+name+"\n    type: string\n    default: app")
		if !has(problems, "parameters[1].name", "ayrılmış bir ad") {
			t.Errorf("%s ayrılmış olmalı: %v", name, problems)
		}
	}
	generated := "  - name: DB_PASSWORD\n    type: secret\n    generate: true\n    length: 32\n"
	if problems := edit("  - name: DB_PASSWORD\n    type: secret\n    description: Veritabanı parolası\n", generated); len(problems) != 0 {
		t.Errorf("üretilen gizli değer geçerli olmalı: %v", problems)
	}
	if problems := edit("  - name: DB_NAME\n    type: string\n    default: app", "  - name: DB_NAME\n    type: string\n    default: app\n    generate: true"); !has(problems, "parameters[1].generate", "yalnız secret türünde") {
		t.Errorf("generate yalnız secret: %v", problems)
	}
	if problems := edit("  - name: DB_PASSWORD\n    type: secret\n    description: Veritabanı parolası\n", "  - name: DB_PASSWORD\n    type: secret\n    length: 20\n"); !has(problems, "parameters[0].length", "generate: true ile birlikte") {
		t.Errorf("length yalnız generate ile: %v", problems)
	}
	if problems := edit("  - name: DB_PASSWORD\n    type: secret\n    description: Veritabanı parolası\n", "  - name: DB_PASSWORD\n    type: secret\n    generate: true\n    length: 4\n"); len(problems) == 0 {
		t.Error("çok kısa length reddedilmeli")
	}
	p := Parameter{Name: "X", Type: ParamSecret, Generate: true}
	if p.IsRequired() || p.SecretLength() != DefaultSecretLength {
		t.Errorf("üretilen gizli değer zorunlu değildir: %+v", p)
	}
}
