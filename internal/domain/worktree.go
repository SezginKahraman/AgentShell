package domain

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// WorktreeSpec bir launcher'ın başka bir git worktree'den, kaydırılmış portlarla ikinci kopya olarak başlatılma ayarıdır.
type WorktreeSpec struct {
	// Ports taşınan beklenen portlardır; her biri env ile taşınır.
	Ports []WorktreePort `json:"ports"`
	// HeldPorts worktree çalışması başlamadan önce zaten dinleniyor olması gereken sabit portlardır.
	HeldPorts []int `json:"held_ports,omitempty"`
	// Separate her worktree çalışmasında farklı olması gereken env'lerdir.
	Separate []WorktreeSeparate `json:"separate,omitempty"`
	// Precheck başlatmadan önce worktree içinde koşan komuttur; sıfır dışı çıkış başlatmayı reddeder.
	Precheck  string             `json:"precheck,omitempty"`
	Upstreams []WorktreeUpstream `json:"upstreams,omitempty"`
}

type WorktreePort struct {
	Port int    `json:"port"`
	Env  string `json:"env"`
}

type WorktreeSeparate struct {
	Env    string   `json:"env"`
	Values []string `json:"values"`
}

// WorktreeUpstream hangi env'in başka bir launcher'ın servisini gösterdiğini söyler; Format içindeki {port} o servisin portuyla değişir.
type WorktreeUpstream struct {
	CommandID string `json:"command_id"`
	Port      int    `json:"port"`
	Env       string `json:"env"`
	Format    string `json:"format"`
}

// WorktreeRun bir Run'ın worktree çalışması olduğunu ve neyle başladığını kaydeder; ana çalışmalarda yoktur.
type WorktreeRun struct {
	Path      string                `json:"path"`
	Branch    string                `json:"branch"`
	Ports     []WorktreeMovedPort   `json:"ports"`
	Separate  map[string]string     `json:"separate,omitempty"`
	Upstreams []WorktreeRunUpstream `json:"upstreams,omitempty"`
}

type WorktreeMovedPort struct {
	Base int `json:"base"`
	Port int `json:"port"`
}

type WorktreeRunUpstream struct {
	CommandID string `json:"command_id"`
	Shared    bool   `json:"shared"`
	RunID     string `json:"run_id,omitempty"`
	Port      int    `json:"port"`
}

// ValidateWorktreeSpec launcher'ın worktree bloğunu denetler; blok yoksa geçerlidir.
func ValidateWorktreeSpec(c CommandDefinition) error {
	spec := c.Worktree
	if spec == nil {
		return nil
	}
	if c.Driver != "" || c.LifecycleMode == "external" {
		return errors.New("worktree yalnız sürücüsüz (driver boş) ve lifecycle_mode=managed launcher'larda kullanılabilir")
	}
	if len(spec.Ports) == 0 {
		return errors.New("worktree.ports en az bir port içermeli")
	}
	for i, p := range spec.Ports {
		if !slices.ContainsFunc(c.ExpectedPorts, func(e ExpectedPort) bool { return e.Port == p.Port }) {
			return fmt.Errorf("worktree.ports[%d]: %d portu expected_ports içinde yok", i, p.Port)
		}
		if slices.Contains(spec.HeldPorts, p.Port) {
			return fmt.Errorf("worktree.ports[%d]: %d portu hem ports hem held_ports içinde olamaz", i, p.Port)
		}
		if !envVarPattern.MatchString(p.Env) {
			return fmt.Errorf("worktree.ports[%d].env geçerli bir ortam değişkeni adı olmalı", i)
		}
	}
	for i, port := range spec.HeldPorts {
		if port < 1 || port > 65535 {
			return fmt.Errorf("worktree.held_ports[%d] geçersiz port", i)
		}
	}
	for i, separate := range spec.Separate {
		if !envVarPattern.MatchString(separate.Env) {
			return fmt.Errorf("worktree.separate[%d].env geçerli bir ortam değişkeni adı olmalı", i)
		}
		if len(separate.Values) == 0 {
			return fmt.Errorf("worktree.separate[%d].values boş olamaz", i)
		}
		for j, value := range separate.Values {
			if value == "" || slices.Contains(separate.Values[:j], value) {
				return fmt.Errorf("worktree.separate[%d].values boş ya da yinelenen değer içeremez", i)
			}
		}
	}
	for i, upstream := range spec.Upstreams {
		if upstream.CommandID == "" || upstream.CommandID == c.ID {
			return fmt.Errorf("worktree.upstreams[%d].command_id başka bir launcher'ı göstermeli", i)
		}
		if upstream.Port < 1 || upstream.Port > 65535 {
			return fmt.Errorf("worktree.upstreams[%d].port geçersiz port", i)
		}
		if !envVarPattern.MatchString(upstream.Env) {
			return fmt.Errorf("worktree.upstreams[%d].env geçerli bir ortam değişkeni adı olmalı", i)
		}
		if !strings.Contains(upstream.Format, "{port}") {
			return fmt.Errorf("worktree.upstreams[%d].format {port} içermeli", i)
		}
	}
	return nil
}
