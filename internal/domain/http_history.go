package domain

import (
	"errors"
	"strings"
	"time"
)

const (
	DefaultHTTPHistoryLimit = 5
	MinHTTPHistoryLimit     = 1
	MaxHTTPHistoryLimit     = 50
)

// ErrHTTPHistoryLimit http_history_limit ayarı 1..50 dışında olduğunda döner.
var ErrHTTPHistoryLimit = errors.New("http_history_limit must be between 1 and 50")

// ValidateHTTPHistoryLimit yanıt geçmişi sınırının izinli aralıkta olduğunu denetler.
func ValidateHTTPHistoryLimit(limit int) error {
	if limit < MinHTTPHistoryLimit || limit > MaxHTTPHistoryLimit {
		return ErrHTTPHistoryLimit
	}
	return nil
}

// HTTPHistoryEntry kayıtlı bir isteğin gönderilmiş bir yanıtıdır. URL, başlıklar, gövde ve hata
// last_result gibi secret anahtarlarından temizlenmiş saklanır. Liste yanıtlarında Headers ve Body boş gelir.
type HTTPHistoryEntry struct {
	ID          string            `json:"id"`
	RequestID   string            `json:"request_id"`
	CreatedAt   time.Time         `json:"created_at"`
	Environment string            `json:"environment,omitempty"`
	Method      string            `json:"method,omitempty"`
	URL         string            `json:"url,omitempty"`
	Status      int               `json:"status,omitempty"`
	DurationMS  int               `json:"duration_ms,omitempty"`
	Headers     map[string]string `json:"headers,omitempty"`
	Body        string            `json:"body,omitempty"`
	Truncated   bool              `json:"truncated,omitempty"`
	Error       string            `json:"error,omitempty"`
}

// Settings çalışma alanı ayarlarıdır; ayar tablosunun anahtarlarını tipli alanlara çevirir.
type Settings struct {
	HTTPHistoryLimit int `json:"http_history_limit"`
	// RunRetentionDays biten çalıştırma kayıtlarının kaç gün saklanacağıdır; 0 hiç silmez.
	RunRetentionDays int `json:"run_retention_days"`
	// WorkItemURLTemplate iş maddesi bağlantı şablonudur (ör. https://jira.example.com/browse/{key}); boşsa maddeler bağlantısızdır.
	WorkItemURLTemplate string `json:"work_item_url_template"`
	// ClaudeCLIPath web sohbetlerinin kullandığı claude ikilisinin yoludur; boşsa VS Code eklentisinden, PATH'ten ya da Claude Desktop'tan çözülür.
	ClaudeCLIPath string `json:"claude_cli_path"`
	// ClaudeApp kapalı sohbetlerin açılacağı uygulamadır (vscode, desktop); boşsa her sohbet son açıldığı uygulamada açılır.
	ClaudeApp string `json:"claude_app"`
	// WorkItemPhaseMap Jira durum adı -> faz eşlemesidir (todo, development, review, testing, uat, live); yazılmamışsa yerleşik adlarla tohumlanmış hâli gelir.
	WorkItemPhaseMap map[string]string `json:"work_item_phase_map"`
	// WorkSprints sprint değişiklikleridir (kimlik 2026-12 -> ad, başlangıç, bitiş); yazılmamış ay varsayılan takvim ayıdır.
	WorkSprints map[string]SprintOverride `json:"work_sprints"`
}

// SprintOverride bir sprintin kullanıcı değişikliğidir; boş alan varsayılanı korur. Tarihler yerel gündür (2026-12-01), ikisi de dahildir.
type SprintOverride struct {
	Name  string `json:"name,omitempty"`
	Start string `json:"start,omitempty"`
	End   string `json:"end,omitempty"`
}

// ErrWorkSprints work_sprints ayarı geçersizse döner.
var ErrWorkSprints = errors.New("geçersiz sprint ayarı")

// ErrWorkItemPhaseMap work_item_phase_map ayarı geçersizse döner (boş ya da çok uzun ad, geçersiz faz, aynı ad iki kez).
var ErrWorkItemPhaseMap = errors.New("geçersiz durum eşlemesi")

// ErrClaudeCLIPath claude_cli_path ayarı mutlak bir yol değilse döner.
var ErrClaudeCLIPath = errors.New("claude_cli_path must be an absolute path to an executable file")

// ErrWorkItemURLTemplate work_item_url_template ayarı http(s) ile başlamıyor ya da {key} içermiyorsa döner.
var ErrWorkItemURLTemplate = errors.New("work_item_url_template must start with http:// or https:// and contain {key}")

// ValidateWorkItemURLTemplate boş şablonu (kapalı) ya da {key} içeren bir http(s) adresini kabul eder; panoda bağlantı olarak
// gösterileceği için başka şemalar (ör. javascript:) reddedilir.
func ValidateWorkItemURLTemplate(template string) error {
	template = strings.TrimSpace(template)
	if template == "" {
		return nil
	}
	lower := strings.ToLower(template)
	if !(strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")) || !strings.Contains(template, "{key}") {
		return ErrWorkItemURLTemplate
	}
	return nil
}
