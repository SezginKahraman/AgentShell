package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

func TestAuthoringApprovalsRoundTripAndNeverStoreSecrets(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	ctx := context.Background()
	if _, err = s.AuthoringApproval(ctx, "aa_yok"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("%v", err)
	}
	first := domain.AuthoringApproval{ID: "aa_1", Kind: domain.AuthoringDryRun, Name: "acme/x", Version: "1.0.0", Digest: "sha256:aa", Summary: []string{"Süreç başlatılır: npx x"}, RequestedBy: "ajan:Claude Code", Status: domain.InstallPending, CreatedAt: time.Now().UTC().Add(-time.Minute)}
	second := domain.AuthoringApproval{ID: "aa_2", Kind: domain.AuthoringTestInstall, Name: "acme/x", Version: "1.0.0", Digest: "sha256:aa", ParamsHash: "h", Params: map[string]string{"A": "1"}, SecretNames: []string{"API_KEY"}, RequestedBy: "ajan", Status: domain.InstallPending}
	for _, item := range []*domain.AuthoringApproval{&first, &second} {
		if err = s.SaveAuthoringApproval(ctx, item); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.AuthoringApproval(ctx, "aa_2")
	if err != nil || got.Kind != domain.AuthoringTestInstall || got.Params["A"] != "1" || len(got.SecretNames) != 1 || got.SecretNames[0] != "API_KEY" || got.ParamsHash != "h" || got.DecidedAt != nil {
		t.Fatalf("%v %+v", err, got)
	}
	now := time.Now().UTC()
	first.Status, first.DecidedAt = domain.InstallApproved, &now
	if err = s.SaveAuthoringApproval(ctx, &first); err != nil {
		t.Fatal(err)
	}
	approved, _ := s.AuthoringApprovals(ctx, domain.InstallApproved)
	pending, _ := s.AuthoringApprovals(ctx, domain.InstallPending)
	all, _ := s.AuthoringApprovals(ctx, "")
	if len(approved) != 1 || approved[0].ID != "aa_1" || approved[0].DecidedAt == nil || len(pending) != 1 || len(all) != 2 || all[0].ID != "aa_2" {
		t.Fatalf("%+v %+v %+v", approved, pending, all)
	}
	// Karar yalnız durumu ve zamanı değiştirir (özet, parametre, gizli adlar yeniden yazılmaz).
	changed := domain.AuthoringApproval{ID: "aa_2", Status: domain.InstallRejected, Summary: []string{"başka"}}
	if err = s.SaveAuthoringApproval(ctx, &changed); err != nil {
		t.Fatal(err)
	}
	if again, _ := s.AuthoringApproval(ctx, "aa_2"); again.Status != domain.InstallRejected || again.Kind != domain.AuthoringTestInstall || len(again.Summary) != 0 {
		t.Errorf("%+v", again)
	}
}

func TestPackageInstanceTestFlagPersists(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "i.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	ctx := context.Background()
	test := domain.PackageInstance{ID: "pk_t", ShortID: "aaaaaa", Name: "acme/x", Version: "1.0.0", Source: "local", Digest: "sha256:x", Status: domain.PackageReady, Test: true}
	real := domain.PackageInstance{ID: "pk_r", ShortID: "bbbbbb", Name: "acme/x", Version: "1.0.0", Source: "local", Digest: "sha256:x", Status: domain.PackageReady}
	for _, item := range []*domain.PackageInstance{&test, &real} {
		if err = s.SavePackageInstance(ctx, item); err != nil {
			t.Fatal(err)
		}
	}
	gotTest, _ := s.PackageInstance(ctx, "pk_t")
	gotReal, _ := s.PackageInstance(ctx, "pk_r")
	if !gotTest.Test || gotReal.Test {
		t.Errorf("%+v %+v", gotTest, gotReal)
	}
	// Güncelleme yazımı bayrağı korur.
	gotTest.Status = domain.PackageNotReady
	if err = s.SavePackageInstance(ctx, &gotTest); err != nil {
		t.Fatal(err)
	}
	if again, _ := s.PackageInstance(ctx, "pk_t"); !again.Test || again.Status != domain.PackageNotReady {
		t.Errorf("%+v", again)
	}
}

func TestTestInstanceObjectsReturnsOnlyTestInstancesObjects(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "o.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	ctx := context.Background()
	for _, item := range []domain.PackageInstance{
		{ID: "pk_t", ShortID: "aaaaaa", Name: "acme/x", Version: "1.0.0", Source: "local", Digest: "sha256:x", Status: domain.PackageReady, Test: true},
		{ID: "pk_r", ShortID: "bbbbbb", Name: "acme/x", Version: "1.0.0", Source: "local", Digest: "sha256:x", Status: domain.PackageReady},
		{ID: "pk_t2", ShortID: "cccccc", Name: "acme/y", Version: "1.0.0", Source: "local", Digest: "sha256:y", Status: domain.PackageInstalling, Test: true},
	} {
		item := item
		if err = s.SavePackageInstance(ctx, &item); err != nil {
			t.Fatal(err)
		}
	}
	for instance, object := range map[string]string{"pk_t": "cmd_t", "pk_r": "cmd_r"} {
		if err = s.AddPackageObject(ctx, domain.PackageObject{InstanceID: instance, Kind: "launcher", ObjectID: object, Position: 1}); err != nil {
			t.Fatal(err)
		}
	}
	objects, instances, err := s.TestInstanceObjects(ctx)
	if err != nil || len(objects) != 1 || !objects["cmd_t"] || len(instances) != 2 || !instances["pk_t"] || !instances["pk_t2"] || instances["pk_r"] {
		t.Fatalf("%v %v %v", err, objects, instances)
	}
}
