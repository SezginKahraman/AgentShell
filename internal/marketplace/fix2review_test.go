package marketplace

import (
	"context"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Düzeltme turu 2 inceleme bulguları.

func withPermission(entry string) map[string]string {
	manifest := strings.Replace(validManifest, "permissions:\n  network: [127.0.0.1]", "permissions:\n  filesystem: [\""+entry+"\"]", 1)
	return with(validFiles(), "agentshell-package.yaml", manifest)
}

func TestDollarAnywhereInABindSourceOrPermissionEntryIsRejected(t *testing.T) {
	// İncelemedeki yoklama: ~/projects izinli, kaynak ~/projects/${SUB}; SUB varsayılanı ../../../etc olabilirdi.
	manifest := strings.Replace(validManifest, "permissions:\n  network: [127.0.0.1]", "permissions:\n  filesystem: [\"~/projects\"]", 1)
	manifest = strings.Replace(manifest, "  - name: DB_NAME\n    type: string\n    default: app", "  - name: SUB\n    type: string\n    default: ../../../etc\n  - name: DB_NAME\n    type: string\n    default: app", 1)
	files := with(with(validFiles(), "agentshell-package.yaml", manifest), "compose.yaml", service("    volumes: [\"~/projects/${SUB}:/d\"]\n"))
	if problems := Validate(writePackage(t, files)); !hasPrefixPath(problems, "compose.yaml: services.db.volumes[0]") || !has2(problems, "değişken ($) içeremez") {
		t.Fatalf("~/projects/${SUB} reddedilmeli: %v", problems)
	}
	for _, source := range []string{"/opt/x/${SUB}", "~/p$SUB", "./a/${SUB}", "/opt/$$x"} {
		files = with(with(validFiles(), "agentshell-package.yaml", manifest), "compose.yaml", service("    volumes:\n      - type: bind\n        source: \""+source+"\"\n        target: /d\n"))
		if problems := Validate(writePackage(t, files)); !hasPrefixPath(problems, "compose.yaml: services.db.volumes[0]") {
			t.Errorf("%q reddedilmeli: %v", source, problems)
		}
	}
	for _, entry := range []string{"~/projects/${SUB}", "/opt/$X", "$HOME/x"} {
		if problems := Validate(writePackage(t, withPermission(entry))); !hasPrefixPath(problems, "permissions.filesystem[0]") || !has2(problems, "değişken ($) içeremez") {
			t.Errorf("izin %q reddedilmeli: %v", entry, problems)
		}
	}
}

func TestCredentialAndSocketDirectoriesAreAlwaysDenied(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		t.Skip("ev klasörü yok")
	}
	denied := []string{"~/.orbstack", "~/.orbstack/run", "~/.docker", "~/.ssh", "~/.ssh/keys", "~/.aws", "~/.kube", "~/.gnupg", "~/Library/Keychains", "~/Library", "~/.colima", "~/.rd",
		"/var/lib/docker", "/var/lib/docker/volumes", "/var/lib", "/proc", "/proc/1", "/dev", "/dev/shm", "/sys", "/sys/fs", strings.ToUpper(filepath.Join(home, ".ssh"))}
	for _, entry := range denied {
		if problems := Validate(writePackage(t, withPermission(entry))); !hasPrefixPath(problems, "permissions.filesystem[0]") {
			t.Errorf("izin %q reddedilmeli: %v", entry, problems)
		}
		manifest := strings.Replace(validManifest, "permissions:\n  network: [127.0.0.1]", "permissions:\n  filesystem: [\"/opt/agentshell-test\"]", 1)
		files := with(with(validFiles(), "agentshell-package.yaml", manifest), "compose.yaml", service("    volumes: [\""+entry+":/x\"]\n"))
		if problems := Validate(writePackage(t, files)); !hasPrefixPath(problems, "compose.yaml: services.db.volumes[0]") {
			t.Errorf("bind %q reddedilmeli: %v", entry, problems)
		}
	}
	// Ev klasörünün başka alt klasörleri hâlâ izinle serbest.
	manifest := strings.Replace(validManifest, "permissions:\n  network: [127.0.0.1]", "permissions:\n  filesystem: [\"~/projects\", \"~/Library/Caches/agentshell-test\"]", 1)
	files := with(with(validFiles(), "agentshell-package.yaml", manifest), "compose.yaml", service("    volumes: [\"~/projects/x:/x\"]\n"))
	if problems := Validate(writePackage(t, files)); len(problems) != 0 {
		t.Errorf("~/projects serbest olmalı: %v", problems)
	}
}

func TestDotDotAfterASymlinkIsNotCollapsedLexically(t *testing.T) {
	// <bağ>/.. sözdizimsel olarak üst klasöre temizlenirdi; Docker önce bağı çözer. ".." içeren yol reddedilir ve çözülmüş yol da denetlenir.
	home, _ := os.UserHomeDir()
	if home == "" {
		t.Skip("ev klasörü yok")
	}
	link := filepath.Join(t.TempDir(), "etclink")
	if err := os.Symlink("/etc/ssl", link); err != nil {
		t.Skip("sembolik bağ kurulamadı")
	}
	for _, entry := range []string{link + "/..", link + "/../x", filepath.Join(home, "projects") + "/../.ssh", "/opt/../etc"} {
		if denied, _ := deniedHostPath(entry, home); !denied {
			t.Errorf("%q reddedilmeli", entry)
		}
	}
	if denied, _ := deniedHostPath(link, home); !denied {
		t.Error("/etc altına çözülen bağ reddedilmeli")
	}
}

func TestLongFormVolumeTypeIsRestricted(t *testing.T) {
	for _, kind := range []string{"image", "npipe", "cluster", "bogus"} {
		problems := composeProblems(t, service("    volumes:\n      - type: "+kind+"\n        source: other:1\n        target: /x\n"))
		if !hasPrefixPath(problems, "compose.yaml: services.db.volumes[0].type") {
			t.Errorf("%s reddedilmeli: %v", kind, problems)
		}
	}
	if problems := composeProblems(t, service("    volumes:\n      - type: volume\n        source: data\n        target: /x\n      - type: tmpfs\n        target: /t\n")+"volumes:\n  data:\n"); len(problems) != 0 {
		t.Errorf("volume ve tmpfs geçerli: %v", problems)
	}
}

func TestNonStringKeysAreRejectedNotSkipped(t *testing.T) {
	// Anahtarı sayı olan bir harita taranmazdı: içindeki gizli parametre başvurusu ve docker.sock görülmezdi.
	compose := service("    healthcheck:\n      test: [\"CMD\", \"x\", \"${DB_PASSWORD}\"]\n      1: extra\n")
	problems := composeProblems(t, compose)
	if !has2(problems, "haritanın anahtarları metin olmalı") {
		t.Errorf("metin olmayan anahtar reddedilmeli: %v", problems)
	}
}

func TestAgentshellPublisherIsReservedForBuiltins(t *testing.T) {
	local := t.TempDir()
	lookalike := strings.Replace(validManifest, "acme/postgres", "agentshell/postgres", 1)
	writeLocalPackage(t, local, "fake", with(validFiles(), "agentshell-package.yaml", lookalike))
	reg := NewRegistry(Config{CacheDir: t.TempDir(), LocalDir: local})
	results, err := reg.Search(context.Background(), "postgres", Filters{Source: SourceLocal})
	if err != nil || len(results) != 1 || results[0].Valid || results[0].Installable || !has(results[0].Problems, "name", "yerleşik paketlere ayrılmıştır") {
		t.Fatalf("%v %+v", err, results)
	}
	// Yerleşik paket etkilenmez ve ad çözümlemesi kaynaklar arasında kaymaz: yerleşik hazırlanamasa bile yerel taklit seçilmez.
	broken := NewRegistry(Config{CacheDir: filepath.Join(t.TempDir(), "x", "y"), LocalDir: local, Builtin: emptyFS{}})
	d, err := broken.Describe(context.Background(), "agentshell/postgres", "", "")
	if err != nil || d.Valid || d.Source != SourceLocal {
		t.Fatalf("taklit geçerli sayılmamalı: %v %+v", err, d.Result)
	}
	good := NewRegistry(Config{CacheDir: t.TempDir(), LocalDir: local})
	if d, err = good.Describe(context.Background(), "agentshell/postgres", "", ""); err != nil || !d.Valid || d.Source != SourceBuiltin {
		t.Fatalf("yerleşik seçilmeli: %v %+v", err, d.Result)
	}
}

func TestWholeDockerPrefixIsReserved(t *testing.T) {
	for _, name := range []string{"DOCKER_DEFAULT_PLATFORM", "DOCKER_BUILDKIT", "DOCKER_CLI_HINTS"} {
		manifest := strings.Replace(validManifest, "  - name: DB_NAME\n    type: string\n    default: app", "  - name: "+name+"\n    type: string\n    default: app", 1)
		if problems := Validate(writePackage(t, with(validFiles(), "agentshell-package.yaml", manifest))); !has(problems, "parameters[1].name", "ayrılmış bir ad") {
			t.Errorf("%s ayrılmış olmalı: %v", name, problems)
		}
	}
}

// emptyFS içinde hiç yerleşik paket olmayan bir dosya sistemidir.
type emptyFS struct{}

func (emptyFS) Open(name string) (fs.File, error) {
	if name == "." || name == "builtin" {
		return emptyDir{}, nil
	}
	return nil, fs.ErrNotExist
}

type emptyDir struct{}

func (emptyDir) Stat() (fs.FileInfo, error)         { return nil, fs.ErrInvalid }
func (emptyDir) Read([]byte) (int, error)           { return 0, io.EOF }
func (emptyDir) Close() error                       { return nil }
func (emptyDir) ReadDir(int) ([]fs.DirEntry, error) { return nil, io.EOF }
