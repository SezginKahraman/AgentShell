package store

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/agentshell/agentshell/internal/domain"
)

func TestConnectorCallsTableFromAnEarlierBuildWithoutConnectorIDOpensCleanly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "eski.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	// Önceki (commit edilmemiş) sürüm: connector_id kolonu ve dizini yok.
	for _, statement := range []string{
		`DROP INDEX connector_calls_connector`,
		`ALTER TABLE connector_calls DROP COLUMN connector_id`,
	} {
		if _, err = s.db.Exec(statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	upgraded, err := Open(path)
	if err != nil {
		t.Fatalf("eski veritabanı açılmalı: %v", err)
	}
	t.Cleanup(func() { upgraded.Close() })
	ctx := context.Background()
	row := domain.ConnectorCall{Alias: "jira", ConnectorID: "cn_1", InstanceID: "pk_1", Tool: "jira__x", RealTool: "x", Caller: "panel", Status: "ok"}
	if err = upgraded.AddConnectorCall(ctx, &row); err != nil {
		t.Fatal(err)
	}
	got, err := upgraded.ConnectorCalls(ctx, "cn_1", 10, 0)
	if err != nil || len(got) != 1 || got[0].ConnectorID != "cn_1" {
		t.Fatalf("%+v %v", got, err)
	}
	// Dizin yeniden kurulmuş olmalı (ikinci açılış da temiz).
	if err = upgraded.Close(); err != nil {
		t.Fatal(err)
	}
	again, err := Open(path)
	if err != nil {
		t.Fatalf("ikinci açılış: %v", err)
	}
	again.Close()
}
