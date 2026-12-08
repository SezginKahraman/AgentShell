package runtime

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/store"
)

// historyFixture compare fixture'ının stack ortamını local'e çevirir ki Send local profille çözülsün.
func historyFixture(t *testing.T, serverURL string) *compareFixture {
	t.Helper()
	f := newCompareFixture(t, serverURL, serverURL)
	ctx := context.Background()
	stack, err := f.st.Stack(ctx, "stack")
	if err != nil {
		t.Fatal(err)
	}
	stack.Environment = "local"
	if err = f.st.SaveStack(ctx, &stack); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestSendHTTPRequestRecordsRedactedHistoryAndPrunesToTheLimit(t *testing.T) {
	var counter atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"call":`+string(rune('0'+counter.Add(1)))+`,"token":"`+r.URL.Query().Get("t")+`"}`)
	}))
	defer upstream.Close()
	f := historyFixture(t, upstream.URL)
	ctx := context.Background()
	if err := f.st.SetHTTPHistoryLimit(ctx, 2); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if _, err := f.m.SendHTTPRequest(ctx, f.request); err != nil {
			t.Fatal(err)
		}
	}
	history, err := f.st.HTTPHistory(ctx, f.request.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 2 {
		t.Fatalf("history has %d entries, want the limit of 2", len(history))
	}
	newest, err := f.st.HTTPHistoryEntry(ctx, f.request.ID, history[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if newest.Status != 200 || newest.Environment != "local" || newest.Method != "GET" || !strings.Contains(newest.Body, `"call":3`) {
		t.Fatalf("newest entry = %+v", newest)
	}
	if strings.Contains(newest.URL, "tok-local-123") || strings.Contains(newest.Body, "tok-local-123") {
		t.Fatalf("secret leaked into history: url=%q body=%q", newest.URL, newest.Body)
	}
	if newest.DurationMS <= 0 || newest.CreatedAt.IsZero() {
		t.Fatalf("duration or time missing: %+v", newest)
	}
}

func TestSendHTTPRequestRecordsFailedSendsToo(t *testing.T) {
	upstream := httptest.NewServer(http.NotFoundHandler())
	f := historyFixture(t, upstream.URL)
	upstream.Close()
	if _, err := f.m.SendHTTPRequest(context.Background(), f.request); err != nil {
		t.Fatal(err)
	}
	history, err := f.st.HTTPHistory(context.Background(), f.request.ID)
	if err != nil || len(history) != 1 || history[0].Error == "" || history[0].Status != 0 {
		t.Fatalf("history=%+v err=%v", history, err)
	}
}

func TestCompareHTTPHistoryDiffsStoredEntriesWithoutSendingAnything(t *testing.T) {
	var body atomic.Value
	body.Store(`{"rate":100,"state":"ok"}`)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, body.Load().(string))
	}))
	f := historyFixture(t, upstream.URL)
	ctx := context.Background()
	if _, err := f.m.SendHTTPRequest(ctx, f.request); err != nil {
		t.Fatal(err)
	}
	body.Store(`{"rate":120,"state":"ok","extra":true}`)
	if _, err := f.m.SendHTTPRequest(ctx, f.request); err != nil {
		t.Fatal(err)
	}
	upstream.Close()
	history, _ := f.st.HTTPHistory(ctx, f.request.ID)
	if len(history) != 2 {
		t.Fatalf("history = %+v", history)
	}

	result, err := f.m.CompareHTTPHistory(ctx, f.request.ID, history[1].ID, history[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if result.RequestID != f.request.ID || result.Method != "GET" || result.Left.Environment != "local" || result.Left.Status != 200 {
		t.Fatalf("result = %+v", result)
	}
	if result.Left.SentAt == nil || result.Right.SentAt == nil || !result.Right.SentAt.After(*result.Left.SentAt) && !result.Right.SentAt.Equal(*result.Left.SentAt) {
		t.Fatalf("sides must carry their entry times: %+v %+v", result.Left.SentAt, result.Right.SentAt)
	}
	if result.Diff == nil {
		t.Fatalf("no diff, note=%q", result.DiffNote)
	}
	kinds := map[string]string{}
	for _, entry := range result.Diff.Entries {
		kinds[entry.Path] = entry.Kind
	}
	if kinds["rate"] != domain.HTTPDiffChanged || kinds["extra"] != domain.HTTPDiffAdded || len(kinds) != 2 {
		t.Fatalf("diff = %+v", result.Diff.Entries)
	}
}

func TestCompareHTTPHistoryRejectsEntriesOfAnotherRequestAndMissingOnes(t *testing.T) {
	upstream := jsonServer(t, `{"ok":true}`)
	f := historyFixture(t, upstream.URL)
	ctx := context.Background()
	if _, err := f.m.SendHTTPRequest(ctx, f.request); err != nil {
		t.Fatal(err)
	}
	history, _ := f.st.HTTPHistory(ctx, f.request.ID)
	if _, err := f.m.CompareHTTPHistory(ctx, f.request.ID, history[0].ID, "missing"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing entry err = %v", err)
	}
	if _, err := f.m.CompareHTTPHistory(ctx, "another-request", history[0].ID, history[0].ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("an entry of another request must be not found, got %v", err)
	}
}

func TestCompareHTTPHistoryExplainsWhyThereIsNoFieldDiff(t *testing.T) {
	var body atomic.Value
	body.Store(`<html>plain</html>`)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, body.Load().(string))
	}))
	defer upstream.Close()
	f := historyFixture(t, upstream.URL)
	ctx := context.Background()
	if _, err := f.m.SendHTTPRequest(ctx, f.request); err != nil {
		t.Fatal(err)
	}
	body.Store(`{"ok":true}`)
	if _, err := f.m.SendHTTPRequest(ctx, f.request); err != nil {
		t.Fatal(err)
	}
	history, _ := f.st.HTTPHistory(ctx, f.request.ID)
	result, err := f.m.CompareHTTPHistory(ctx, f.request.ID, history[1].ID, history[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if result.Diff != nil || result.DiffNote != "left body is not JSON" {
		t.Fatalf("diff=%+v note=%q", result.Diff, result.DiffNote)
	}
}
