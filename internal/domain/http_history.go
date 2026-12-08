package domain

import (
	"errors"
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
}
