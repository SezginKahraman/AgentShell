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

func TestAuthoringApprovalsByDigestCountAndPrune(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	ctx := context.Background()
	now := time.Now().UTC()
	old, recent := now.Add(-8*24*time.Hour), now.Add(-time.Hour)
	for _, item := range []domain.AuthoringApproval{
		{ID: "aa_1", Kind: domain.AuthoringDryRun, Name: "a", Digest: "sha256:d1", RequestedBy: "x", Status: domain.InstallApproved, CreatedAt: old, DecidedAt: &old},
		{ID: "aa_2", Kind: domain.AuthoringTestInstall, Name: "a", Digest: "sha256:d1", RequestedBy: "x", Status: domain.InstallPending, CreatedAt: old},
		{ID: "aa_3", Kind: domain.AuthoringDryRun, Name: "b", Digest: "sha256:d2", RequestedBy: "x", Status: domain.InstallRejected, CreatedAt: recent, DecidedAt: &recent},
		{ID: "aa_4", Kind: domain.AuthoringDryRun, Name: "b", Digest: "sha256:d3", RequestedBy: "x", Status: domain.AuthoringExpired, CreatedAt: old},
	} {
		item := item
		if err = s.SaveAuthoringApproval(ctx, &item); err != nil {
			t.Fatal(err)
		}
	}
	byDigest, err := s.AuthoringApprovalsByDigest(ctx, "sha256:d1")
	if err != nil || len(byDigest) != 2 {
		t.Fatalf("%v %+v", err, byDigest)
	}
	if n, _ := s.CountAuthoringApprovals(ctx, domain.InstallPending); n != 1 {
		t.Errorf("%d", n)
	}
	removed, err := s.PruneAuthoringApprovals(ctx, now.Add(-7*24*time.Hour))
	if err != nil || removed != 2 {
		t.Fatalf("eski karar ve süresi dolan silinmeli: %v %d", err, removed)
	}
	left, _ := s.AuthoringApprovals(ctx, "")
	if len(left) != 2 || (left[0].ID != "aa_3" && left[1].ID != "aa_3") {
		t.Errorf("bekleyen (eski olsa da) ve yeni karar kalmalı: %+v", left)
	}
}

func TestRunTestFlagPersistsIsStickyAndFiltersTheListQuery(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "r.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	ctx := context.Background()
	now := time.Now().UTC()
	test := domain.Run{ID: "run_t", Label: "deneme", Command: "x", Cwd: "/tmp", Kind: "task", Status: domain.RunRunning, CreatedAt: now, Test: true}
	real := domain.Run{ID: "run_r", Label: "gercek", Command: "x", Cwd: "/tmp", Kind: "task", Status: domain.RunRunning, CreatedAt: now.Add(-time.Second)}
	for _, run := range []*domain.Run{&test, &real} {
		if err = s.SaveRun(ctx, run); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := s.Run(ctx, "run_t")
	if !got.Test {
		t.Fatal("test işareti kalıcı olmalı")
	}
	// Sonraki yazım (yönetici kopyası test işaretsiz) işareti silemez.
	update := *got
	update.Test, update.Status = false, domain.RunCompleted
	if err = s.SaveRun(ctx, &update); err != nil {
		t.Fatal(err)
	}
	if again, _ := s.Run(ctx, "run_t"); !again.Test || again.Status != domain.RunCompleted {
		t.Errorf("%+v", again)
	}
	visible, _ := s.RunsFiltered(ctx, 10, false)
	all, _ := s.RunsFiltered(ctx, 10, true)
	limited, _ := s.RunsFiltered(ctx, 1, false)
	if len(visible) != 1 || visible[0].ID != "run_r" || len(all) != 2 || len(limited) != 1 || limited[0].ID != "run_r" {
		t.Errorf("%+v %+v %+v", visible, all, limited)
	}
}
