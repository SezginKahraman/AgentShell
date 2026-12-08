package runtime

import (
	"context"
	"log"
	"net/url"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

// recordHTTPHistory gönderilmiş bir yanıtı isteğin geçmişine yazar ve geçmişi sınıra budar. result zaten
// secret anahtarlarından temizlenmiştir. Yazma başarısız olursa Send sonucu etkilenmez; hata yalnız loglanır.
func (m *Manager) recordHTTPHistory(ctx context.Context, requestID string, result domain.HTTPResult) {
	limit, err := m.store.HTTPHistoryLimit(ctx)
	if err == nil {
		createdAt := result.SentAt
		if createdAt.IsZero() {
			createdAt = time.Now().UTC()
		}
		err = m.store.AddHTTPHistory(ctx, domain.HTTPHistoryEntry{
			ID: NewID("httphist"), RequestID: requestID, CreatedAt: createdAt, Environment: result.Environment,
			Method: result.Method, URL: result.URL, Status: result.Status, DurationMS: result.DurationMS,
			Headers: result.Headers, Body: result.Body, Truncated: result.Truncated, Error: result.Error,
		}, limit)
	}
	if err != nil {
		log.Printf("agentshell: http history write for request %s failed: %v", requestID, err)
	}
}

// CompareHTTPHistory isteğin iki geçmiş girişini karşılaştırır. Hiçbir istek gönderilmez: taraflar saklanan
// yanıtlardan kurulur, yol farkı ortam karşılaştırmasıyla aynı kuralları kullanır. Giriş başka bir isteğe
// aitse ya da yoksa store.ErrNotFound döner.
func (m *Manager) CompareHTTPHistory(ctx context.Context, requestID, leftID, rightID string) (domain.HTTPCompareResult, error) {
	left, err := m.store.HTTPHistoryEntry(ctx, requestID, leftID)
	if err != nil {
		return domain.HTTPCompareResult{}, err
	}
	right, err := m.store.HTTPHistoryEntry(ctx, requestID, rightID)
	if err != nil {
		return domain.HTTPCompareResult{}, err
	}
	result := domain.HTTPCompareResult{RequestID: requestID, Method: left.Method, Left: historySide(left), Right: historySide(right)}
	result.Diff, result.DiffNote = compareBodies(result.Left, result.Right)
	return result, nil
}

func historySide(entry domain.HTTPHistoryEntry) domain.HTTPCompareSide {
	host := ""
	if parsed, err := url.Parse(entry.URL); err == nil {
		host = parsed.Host
	}
	sentAt := entry.CreatedAt
	return domain.HTTPCompareSide{
		Environment: entry.Environment, Host: host, URL: entry.URL, Status: entry.Status, DurationMS: entry.DurationMS,
		Headers: entry.Headers, Body: entry.Body, Truncated: entry.Truncated, Error: entry.Error, SentAt: &sentAt,
	}
}
