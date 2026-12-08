package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

func historyFixture(t *testing.T) (*Store, string) {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "history.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	ctx := context.Background()
	now := time.Now().UTC()
	collection := domain.HTTPCollection{ID: "col", Name: "API", CreatedAt: now, UpdatedAt: now}
	if err = s.SaveHTTPCollection(ctx, &collection); err != nil {
		t.Fatal(err)
	}
	request := domain.HTTPRequest{ID: "req", CollectionID: "col", Name: "Health", Method: "GET", URL: "http://x/health", CreatedAt: now, UpdatedAt: now}
	if err = s.SaveHTTPRequest(ctx, &request); err != nil {
		t.Fatal(err)
	}
	return s, request.ID
}

func historyEntry(requestID string, n int) domain.HTTPHistoryEntry {
	return domain.HTTPHistoryEntry{
		ID: fmt.Sprintf("h%02d", n), RequestID: requestID, CreatedAt: time.Date(2026, 12, 8, 10, 0, n, 0, time.UTC),
		Environment: "local", Method: "GET", URL: "http://x/health", Status: 200, DurationMS: n,
		Headers: map[string]string{"Content-Type": "application/json"}, Body: fmt.Sprintf(`{"n":%d}`, n),
	}
}

func TestHTTPHistoryKeepsOnlyTheNewestEntriesPerRequest(t *testing.T) {
	s, requestID := historyFixture(t)
	ctx := context.Background()
	for n := 1; n <= 4; n++ {
		if err := s.AddHTTPHistory(ctx, historyEntry(requestID, n), 3); err != nil {
			t.Fatal(err)
		}
	}
	list, err := s.HTTPHistory(ctx, requestID)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 || list[0].ID != "h04" || list[1].ID != "h03" || list[2].ID != "h02" {
		t.Fatalf("list = %+v, want h04,h03,h02", list)
	}
	if list[0].Body != "" || list[0].Headers != nil {
		t.Fatalf("summaries must not carry the body or headers: %+v", list[0])
	}
	if list[0].Status != 200 || list[0].Environment != "local" || list[0].DurationMS != 4 {
		t.Fatalf("summary lost its columns: %+v", list[0])
	}
}

func TestHTTPHistoryPruningIsPerRequestAndLoweringTheLimitPrunesOnTheNextWrite(t *testing.T) {
	s, requestID := historyFixture(t)
	ctx := context.Background()
	now := time.Now().UTC()
	other := domain.HTTPRequest{ID: "other", CollectionID: "col", Name: "Other", Method: "GET", URL: "http://x/o", CreatedAt: now, UpdatedAt: now}
	if err := s.SaveHTTPRequest(ctx, &other); err != nil {
		t.Fatal(err)
	}
	for n := 1; n <= 5; n++ {
		if err := s.AddHTTPHistory(ctx, historyEntry(requestID, n), 5); err != nil {
			t.Fatal(err)
		}
	}
	entry := historyEntry("other", 6)
	if err := s.AddHTTPHistory(ctx, entry, 1); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.HTTPHistory(ctx, requestID); len(list) != 5 {
		t.Fatalf("another request's write pruned this one: %d entries", len(list))
	}
	if err := s.AddHTTPHistory(ctx, historyEntry(requestID, 7), 2); err != nil {
		t.Fatal(err)
	}
	list, _ := s.HTTPHistory(ctx, requestID)
	if len(list) != 2 || list[0].ID != "h07" || list[1].ID != "h05" {
		t.Fatalf("list = %+v, want h07,h05", list)
	}
}

func TestHTTPHistoryEntryReturnsTheFullRowOnlyForItsOwnRequest(t *testing.T) {
	s, requestID := historyFixture(t)
	ctx := context.Background()
	if err := s.AddHTTPHistory(ctx, historyEntry(requestID, 1), 5); err != nil {
		t.Fatal(err)
	}
	got, err := s.HTTPHistoryEntry(ctx, requestID, "h01")
	if err != nil {
		t.Fatal(err)
	}
	if got.Body != `{"n":1}` || got.Headers["Content-Type"] != "application/json" || !got.CreatedAt.Equal(time.Date(2026, 12, 8, 10, 0, 1, 0, time.UTC)) {
		t.Fatalf("entry = %+v", got)
	}
	if _, err = s.HTTPHistoryEntry(ctx, "other", "h01"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an entry of another request must be not found, got %v", err)
	}
	if _, err = s.HTTPHistoryEntry(ctx, requestID, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing entry err = %v", err)
	}
}

func TestDeletingARequestOrItsCollectionDeletesItsHistory(t *testing.T) {
	s, requestID := historyFixture(t)
	ctx := context.Background()
	if err := s.AddHTTPHistory(ctx, historyEntry(requestID, 1), 5); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteHTTPRequest(ctx, requestID); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM http_request_history`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("history rows after deleting the request = %d err=%v", count, err)
	}

	now := time.Now().UTC()
	request := domain.HTTPRequest{ID: "req2", CollectionID: "col", Name: "Again", Method: "GET", URL: "http://x/a", CreatedAt: now, UpdatedAt: now}
	if err := s.SaveHTTPRequest(ctx, &request); err != nil {
		t.Fatal(err)
	}
	if err := s.AddHTTPHistory(ctx, historyEntry("req2", 2), 5); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteHTTPCollection(ctx, "col"); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM http_request_history`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("history rows after deleting the collection = %d err=%v", count, err)
	}
}

func TestHTTPHistoryLimitDefaultsToFiveAndIsValidated(t *testing.T) {
	s, _ := historyFixture(t)
	ctx := context.Background()
	if limit, err := s.HTTPHistoryLimit(ctx); err != nil || limit != domain.DefaultHTTPHistoryLimit {
		t.Fatalf("default limit = %d err=%v", limit, err)
	}
	if err := s.SetHTTPHistoryLimit(ctx, 12); err != nil {
		t.Fatal(err)
	}
	if limit, _ := s.HTTPHistoryLimit(ctx); limit != 12 {
		t.Fatalf("limit = %d", limit)
	}
	for _, bad := range []int{0, -1, 51} {
		if err := s.SetHTTPHistoryLimit(ctx, bad); !errors.Is(err, domain.ErrHTTPHistoryLimit) {
			t.Fatalf("limit %d err = %v", bad, err)
		}
	}
	if limit, _ := s.HTTPHistoryLimit(ctx); limit != 12 {
		t.Fatalf("a rejected value changed the limit to %d", limit)
	}
}
