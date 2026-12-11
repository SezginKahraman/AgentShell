package marketplace

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// .env biçimi gerçek `docker compose` ile aynı okunmalı (tuhaf karakterli gizli değerler dahil). Docker ikilisi yoksa atlanır; `config` komutu daemon istemez.
func TestEnvFileIsReadByRealComposeExactly(t *testing.T) {
	home, _ := os.UserHomeDir()
	binary, err := exec.LookPath("docker")
	if err != nil {
		binary = filepath.Join(home, ".orbstack", "bin", "docker")
		if _, statErr := os.Stat(binary); statErr != nil {
			t.Skip("docker ikilisi yok")
		}
	}
	values := map[string]string{"PLAIN": "abc123", "QUOTE": `a'b"c$d\e#f g`, "SINGLE": `it's`, "DOLLAR": `$HOME ${X} $$`, "HASH": `x # y`, "EMPTY": "", "BACKSLASH": `a\nb\\`, "UNICODE": "çğı•"}
	text, err := FormatEnvFile(values)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	compose := "services:\n  a:\n    image: busybox:1.36\n    environment:\n"
	for key := range values {
		compose += "      " + key + ": ${" + key + "}\n"
	}
	if err = os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte(compose), 0o644); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, ".env"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(binary, "compose", "-f", "compose.yaml", "config", "--format", "json")
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Skipf("docker compose çalışmadı: %v %s", err, out)
	}
	var parsed struct {
		Services map[string]struct {
			Environment map[string]string `json:"environment"`
		} `json:"services"`
	}
	if err = json.Unmarshal(out, &parsed); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	got := parsed.Services["a"].Environment
	for key, want := range values {
		// `compose config` çıktısı "$" işaretini "$$" diye kaçışlar (çıktı yeniden kullanılabilsin diye); gerçek değer kaçışı açılmış hâlidir.
		if actual := strings.ReplaceAll(got[key], "$$", "$"); actual != want {
			t.Errorf("%s: compose %q okudu, yazılan %q", key, actual, want)
		}
	}
}

// Compose dosyaları her zaman -f ile açıkça verilir: aynı klasördeki compose.override.yaml kendiliğinden yüklenmez (gerçek compose ile doğrulanır).
func TestExplicitComposeFileNeverLoadsAnOverrideFile(t *testing.T) {
	home, _ := os.UserHomeDir()
	binary, err := exec.LookPath("docker")
	if err != nil {
		binary = filepath.Join(home, ".orbstack", "bin", "docker")
		if _, statErr := os.Stat(binary); statErr != nil {
			t.Skip("docker ikilisi yok")
		}
	}
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte("services:\n  a:\n    image: busybox:1.36\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "compose.override.yaml"), []byte("services:\n  a:\n    privileged: true\n"), 0o644)
	run := func(args ...string) string {
		cmd := exec.Command(binary, args...)
		cmd.Dir = dir
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home}
		out, runErr := cmd.CombinedOutput()
		if runErr != nil {
			t.Skipf("docker compose çalışmadı: %v %s", runErr, out)
		}
		return string(out)
	}
	if out := run("compose", "-f", "compose.yaml", "config", "--format", "json"); strings.Contains(out, "privileged") {
		t.Errorf("-f ile verilen tek dosya override dosyasını yüklememeli: %s", out)
	}
	// Karşılaştırma: -f verilmezse override kendiliğinden yüklenir (bu yüzden launcher'lar -f ile oluşturulur).
	if out := run("compose", "config", "--format", "json"); !strings.Contains(out, "privileged") {
		t.Skipf("bu compose sürümü override'ı otomatik yüklemiyor: %s", out)
	}
}
