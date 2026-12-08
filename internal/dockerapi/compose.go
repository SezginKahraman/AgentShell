package dockerapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// maxPublishedRange bir "9000-9100" gibi port aralığının açılacağı en büyük genişliktir.
const maxPublishedRange = 32

// FindBinary docker ikilisini önce PATH'te (lookPath), bulunamazsa ~/.orbstack/bin/docker'da arar.
func FindBinary(lookPath func(string) (string, error), home string) (string, error) {
	if path, err := lookPath("docker"); err == nil && path != "" {
		return path, nil
	}
	fallback := filepath.Join(home, ".orbstack", "bin", "docker")
	if info, err := os.Stat(fallback); err == nil && info.Mode().IsRegular() && info.Mode()&0o111 != 0 {
		return fallback, nil
	}
	return "", fmt.Errorf("docker binary not found (looked in PATH and %s)", fallback)
}

// Compose docker compose CLI'ını sarar. Socket doluysa çağrılara DOCKER_HOST=unix://<socket> verilir.
type Compose struct {
	Binary string
	Socket string
}

// ComposeProject `docker compose config` çıktısının AgentShell'in kullandığı özetidir.
type ComposeProject struct {
	Name     string
	Services map[string]ComposeService
}

type ComposeService struct {
	Image         string
	ContainerName string
	Ports         []int
	Healthcheck   bool
}

type composeConfig struct {
	Name     string                    `json:"name"`
	Services map[string]*composeSource `json:"services"`
}

type composeSource struct {
	Image         string `json:"image"`
	ContainerName string `json:"container_name"`
	Ports         []struct {
		Published json.RawMessage `json:"published"`
	} `json:"ports"`
	Healthcheck *struct {
		Disable bool     `json:"disable"`
		Test    []string `json:"test"`
	} `json:"healthcheck"`
}

// ParseComposeConfig `docker compose config --format json` çıktısını çözer. Yayımlanan port compose'un
// sürümüne göre metin ya da sayı gelebilir, ikisi de kabul edilir; "9000-9002" aralıkları açılır.
// Devre dışı bırakılmış (disable ya da test=["NONE"]) healthcheck sayılmaz.
func ParseComposeConfig(data []byte) (ComposeProject, error) {
	var config composeConfig
	if err := json.Unmarshal(data, &config); err != nil {
		return ComposeProject{}, fmt.Errorf("parse compose config: %w", err)
	}
	if strings.TrimSpace(config.Name) == "" {
		return ComposeProject{}, errors.New("compose config has no project name")
	}
	project := ComposeProject{Name: config.Name, Services: make(map[string]ComposeService, len(config.Services))}
	for name, source := range config.Services {
		if source == nil {
			source = &composeSource{}
		}
		service := ComposeService{Image: source.Image, ContainerName: source.ContainerName}
		if hc := source.Healthcheck; hc != nil && !hc.Disable && !(len(hc.Test) == 1 && strings.EqualFold(hc.Test[0], "NONE")) {
			service.Healthcheck = true
		}
		seen := map[int]bool{}
		for _, port := range source.Ports {
			for _, value := range publishedPorts(port.Published) {
				if !seen[value] {
					seen[value] = true
					service.Ports = append(service.Ports, value)
				}
			}
		}
		sort.Ints(service.Ports)
		project.Services[name] = service
	}
	return project, nil
}

var publishedRange = regexp.MustCompile(`^(\d+)-(\d+)$`)

func publishedPorts(raw json.RawMessage) []int {
	text := strings.Trim(strings.TrimSpace(string(raw)), `"`)
	if text == "" || text == "null" {
		return nil
	}
	if port, err := strconv.Atoi(text); err == nil {
		if port > 0 {
			return []int{port}
		}
		return nil
	}
	if match := publishedRange.FindStringSubmatch(text); match != nil {
		low, _ := strconv.Atoi(match[1])
		high, _ := strconv.Atoi(match[2])
		if low > 0 && high >= low && high-low < maxPublishedRange {
			out := make([]int, 0, high-low+1)
			for port := low; port <= high; port++ {
				out = append(out, port)
			}
			return out
		}
	}
	return nil
}

func (c Compose) flags(files, profiles []string) []string {
	args := []string{"compose"}
	for _, file := range files {
		args = append(args, "-f", file)
	}
	for _, profile := range profiles {
		args = append(args, "--profile", profile)
	}
	return args
}

func (c Compose) environment() []string {
	env := os.Environ()
	if c.Socket == "" {
		return env
	}
	out := make([]string, 0, len(env)+1)
	for _, item := range env {
		if !strings.HasPrefix(item, "DOCKER_HOST=") {
			out = append(out, item)
		}
	}
	return append(out, "DOCKER_HOST=unix://"+c.Socket)
}

// Config cwd içinde `docker compose [-f f]... [--profile p]... config --format json` çalıştırır; include ve
// env çözümlenmiş projeyi döner. Komut başarısız olursa hata, kırpılmış stderr metnini taşır.
func (c Compose) Config(ctx context.Context, cwd string, files, profiles []string) (ComposeProject, error) {
	args := append(c.flags(files, profiles), "config", "--format", "json")
	cmd := exec.CommandContext(ctx, c.Binary, args...)
	cmd.Dir = cwd
	cmd.Env = c.environment()
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if message := strings.TrimSpace(stderr.String()); message != "" {
			return ComposeProject{}, errors.New(message)
		}
		return ComposeProject{}, fmt.Errorf("docker compose config: %w", err)
	}
	return ParseComposeConfig(stdout.Bytes())
}

var shellSafe = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)

// shellQuote yalnız gerektiğinde tek tırnakla sarar; içteki tek tırnak '\” olur. /bin/sh -c için güvenlidir.
func shellQuote(value string) string {
	if shellSafe.MatchString(value) {
		return value
	}
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

// UpCommand `<binary> compose [-f]... [--profile]... up -d --no-deps [--force-recreate] <services...>` komut
// satırını döner (Manager.Start için). Hizmet sırası korunur. DOCKER_HOST komuta gömülmez; çağıran ortamı verir.
func (c Compose) UpCommand(files, profiles, services []string, forceRecreate bool) string {
	parts := []string{shellQuote(c.Binary)}
	for _, arg := range c.flags(files, profiles) {
		parts = append(parts, shellQuote(arg))
	}
	parts = append(parts, "up", "-d", "--no-deps")
	if forceRecreate {
		parts = append(parts, "--force-recreate")
	}
	for _, service := range services {
		parts = append(parts, shellQuote(service))
	}
	return strings.Join(parts, " ")
}
