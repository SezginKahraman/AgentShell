package store

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

func TestPackageInstanceRoundTripKeepsNoSecretValues(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	ctx := context.Background()
	a := &domain.PackageInstance{ID: "pi_a", ShortID: "a1b2c3", Name: "agentshell/postgres", Version: "1.0.0", Source: "builtin", Digest: "sha256:x", Params: map[string]string{"DB_NAME": "app"}, SecretNames: []string{"DB_PASSWORD"},
		Status: domain.PackageInstalling, Outputs: map[string]string{"DATABASE_URL": "postgres://app:***@127.0.0.1:49153/app"}, Ports: map[string]int{"db:5432": 49153}}
	if err = s.SavePackageInstance(ctx, a); err != nil {
		t.Fatal(err)
	}
	b := &domain.PackageInstance{ID: "pi_b", ShortID: "d4e5f6", Name: "agentshell/postgres", Version: "1.0.0", Source: "builtin", Digest: "sha256:x", Status: domain.PackageReady}
	if err = s.SavePackageInstance(ctx, b); err != nil {
		t.Fatal(err)
	}
	got, err := s.PackageInstance(ctx, "a1b2c3") // kısa kimlikle de okunur
	if err != nil || got.ID != "pi_a" || got.Params["DB_NAME"] != "app" || got.SecretNames[0] != "DB_PASSWORD" || got.Ports["db:5432"] != 49153 || !strings.Contains(got.Outputs["DATABASE_URL"], "***") {
		t.Fatalf("%+v %v", got, err)
	}
	// Durum güncellenir; kimlik, kısa kimlik ve oluşturulma korunur.
	a.Status, a.StatusReason = domain.PackageNotReady, "db sağlıklı değil"
	if err = s.SavePackageInstance(ctx, a); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.PackageInstance(ctx, "pi_a"); got.Status != domain.PackageNotReady || got.StatusReason != "db sağlıklı değil" || got.ShortID != "a1b2c3" {
		t.Fatalf("%+v", got)
	}
	// İki örnek aynı kısa kimliği paylaşamaz.
	if err = s.SavePackageInstance(ctx, &domain.PackageInstance{ID: "pi_c", ShortID: "a1b2c3", Name: "x/y", Version: "1.0.0", Source: "builtin", Status: domain.PackageReady}); err == nil {
		t.Fatal("kısa kimlik tekil olmalı")
	}
	list, _ := s.PackageInstances(ctx)
	if len(list) != 2 {
		t.Fatalf("liste: %d", len(list))
	}
	if _, err = s.PackageInstance(ctx, "yok"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("%v", err)
	}
}

func TestPackageObjectsKeepOrderAndDeleteWithTheInstance(t *testing.T) {
	s, _ := Open(filepath.Join(t.TempDir(), "p.db"))
	t.Cleanup(func() { s.Close() })
	ctx := context.Background()
	_ = s.SavePackageInstance(ctx, &domain.PackageInstance{ID: "i1", ShortID: "aaaaaa", Name: "a/b", Version: "1.0.0", Source: "builtin", Status: domain.PackageReady})
	_ = s.SavePackageInstance(ctx, &domain.PackageInstance{ID: "i2", ShortID: "bbbbbb", Name: "a/b", Version: "1.0.0", Source: "builtin", Status: domain.PackageReady})
	for i, o := range []domain.PackageObject{{InstanceID: "i1", Kind: "launcher", ObjectID: "c1", Position: 0}, {InstanceID: "i1", Kind: "launcher", ObjectID: "c2", Position: 1}, {InstanceID: "i1", Kind: "stack", ObjectID: "s1", Position: 2}, {InstanceID: "i2", Kind: "launcher", ObjectID: "c9", Position: 0}} {
		if err := s.AddPackageObject(ctx, o); err != nil {
			t.Fatal(i, err)
		}
	}
	_ = s.AddPackageObject(ctx, domain.PackageObject{InstanceID: "i1", Kind: "launcher", ObjectID: "c1", Position: 5}) // aynı nesne iki kez yazılmaz
	objects, _ := s.PackageObjects(ctx, "i1")
	if len(objects) != 3 || objects[0].ObjectID != "c1" || objects[2].Kind != "stack" {
		t.Fatalf("%+v", objects)
	}
	if err := s.RemovePackageObject(ctx, "i1", "launcher", "c2"); err != nil {
		t.Fatal(err)
	}
	if objects, _ = s.PackageObjects(ctx, "i1"); len(objects) != 2 {
		t.Fatalf("%+v", objects)
	}
	// i1 silinince nesneleri gider, i2 etkilenmez.
	if err := s.DeletePackageInstance(ctx, "i1"); err != nil {
		t.Fatal(err)
	}
	if objects, _ = s.PackageObjects(ctx, "i1"); len(objects) != 0 {
		t.Fatalf("%+v", objects)
	}
	if objects, _ = s.PackageObjects(ctx, "i2"); len(objects) != 1 {
		t.Fatalf("i2 etkilenmemeli: %+v", objects)
	}
	if err := s.DeletePackageInstance(ctx, "i1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("%v", err)
	}
}

func TestPackageInstallsLifecycle(t *testing.T) {
	s, _ := Open(filepath.Join(t.TempDir(), "p.db"))
	t.Cleanup(func() { s.Close() })
	ctx := context.Background()
	for _, v := range []*domain.PackageInstall{
		{ID: "in1", Name: "a/b", Version: "1.0.0", Source: "builtin", Digest: "sha256:1", Params: map[string]string{"X": "1"}, RequestedBy: "user", Status: domain.InstallPending},
		{ID: "in2", Name: "a/c", Version: "1.0.0", Source: "local", Digest: "sha256:2", RequestedBy: "sess-1", Status: domain.InstallPending},
	} {
		if err := s.SavePackageInstall(ctx, v); err != nil {
			t.Fatal(err)
		}
	}
	pending, _ := s.PackageInstalls(ctx, domain.InstallPending)
	if len(pending) != 2 {
		t.Fatalf("%d", len(pending))
	}
	got, _ := s.PackageInstall(ctx, "in1")
	if got.Params["X"] != "1" || got.RequestedBy != "user" || got.DecidedAt != nil {
		t.Fatalf("%+v", got)
	}
	now := got.CreatedAt
	got.Status, got.InstanceID, got.DecidedAt = domain.InstallApproved, "i1", &now
	if err := s.SavePackageInstall(ctx, &got); err != nil {
		t.Fatal(err)
	}
	if after, _ := s.PackageInstall(ctx, "in1"); after.Status != domain.InstallApproved || after.InstanceID != "i1" || after.DecidedAt == nil {
		t.Fatalf("%+v", after)
	}
	if pending, _ = s.PackageInstalls(ctx, domain.InstallPending); len(pending) != 1 || pending[0].ID != "in2" {
		t.Fatalf("%+v", pending)
	}
	if _, err := s.PackageInstall(ctx, "yok"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("%v", err)
	}
}

func TestCommandPackageEnvRoundTripsAndAnEmptyListLoadsAsNil(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	ctx := context.Background()
	plain := &domain.CommandDefinition{ID: "c1", Name: "a", Command: "true", Cwd: t.TempDir(), Kind: "task", ConcurrencyPolicy: "allow"}
	withEnv := &domain.CommandDefinition{ID: "c2", Name: "b", Command: "true", Cwd: t.TempDir(), Kind: "task", ConcurrencyPolicy: "allow", PackageEnv: []string{"pk_1", "pk_2"}}
	for _, c := range []*domain.CommandDefinition{plain, withEnv} {
		if err = s.SaveCommand(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	got1, _ := s.Command(ctx, "c1")
	got2, _ := s.Command(ctx, "c2")
	// Boş liste nil yüklenir: katalog "değişti mi" karşılaştırması (DeepEqual) boş listeyi fark saymaz.
	if got1.PackageEnv != nil || len(got2.PackageEnv) != 2 || got2.PackageEnv[1] != "pk_2" {
		t.Fatalf("%v %v", got1.PackageEnv, got2.PackageEnv)
	}
}

func TestPackageEnvIsPartOfTheFingerprintAndSurvivesACatalogReapply(t *testing.T) {
	plain := domain.CommandDefinition{Name: "a", Command: "go test ./...", Cwd: "/x", Kind: "task"}
	withEnv := plain
	withEnv.PackageEnv = []string{"pk_2", "pk_1"}
	sameEnv := plain
	sameEnv.PackageEnv = []string{"pk_1", "pk_2"}
	if domain.CommandFingerprint(plain) == domain.CommandFingerprint(withEnv) {
		t.Error("package_env parmak izine girmeli")
	}
	if domain.CommandFingerprint(withEnv) != domain.CommandFingerprint(sameEnv) {
		t.Error("sıra parmak izini değiştirmemeli")
	}
	s, err := Open(filepath.Join(t.TempDir(), "k.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	ctx := context.Background()
	root := t.TempDir()
	bundle := CatalogBundle{Project: domain.Project{Name: "p", RootPath: root}, Commands: []CatalogCommand{{Key: "api", Definition: domain.CommandDefinition{Name: "api", Command: "go run .", Cwd: root, Kind: "service", ConcurrencyPolicy: "forbid", LifecycleMode: "managed"}}}}
	if _, err = s.ApplyCatalog(ctx, bundle, false); err != nil {
		t.Fatal(err)
	}
	commands, _ := s.Commands(ctx)
	if len(commands) != 1 {
		t.Fatalf("%d", len(commands))
	}
	// Kullanıcı komuta package_env ekler.
	saved := commands[0]
	saved.PackageEnv = []string{"pk_1"}
	saved.Fingerprint = domain.CommandFingerprint(saved)
	if err = s.SaveCommand(ctx, &saved); err != nil {
		t.Fatal(err)
	}
	// Katalog yeniden uygulanınca liste korunur ve komut "değişti" sayılmaz.
	result, err := s.ApplyCatalog(ctx, bundle, false)
	if err != nil {
		t.Fatal(err)
	}
	after, _ := s.Command(ctx, saved.ID)
	if len(after.PackageEnv) != 1 || after.PackageEnv[0] != "pk_1" || after.Fingerprint != domain.CommandFingerprint(after) {
		t.Errorf("package_env korunmalı: %+v", after)
	}
	for _, item := range result.Updated {
		if item.Type == "command" {
			t.Errorf("komut güncellenmiş sayılmamalı: %+v", result)
		}
	}
}

func TestHTTPRequestPackageEnvRoundTripsAndEmptyLoadsAsNil(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "h.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	ctx := context.Background()
	collection := &domain.HTTPCollection{ID: "col", Name: "c"}
	if err = s.SaveHTTPCollection(ctx, collection); err != nil {
		t.Fatal(err)
	}
	plain := &domain.HTTPRequest{ID: "r1", CollectionID: "col", Name: "a", Method: "GET", URL: "http://x/"}
	withEnv := &domain.HTTPRequest{ID: "r2", CollectionID: "col", Name: "b", Method: "GET", URL: "http://x/{{API_TOKEN}}", PackageEnv: []string{"pk_1"}}
	for _, r := range []*domain.HTTPRequest{plain, withEnv} {
		if err = s.SaveHTTPRequest(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	got1, _ := s.HTTPRequest(ctx, "r1")
	got2, _ := s.HTTPRequest(ctx, "r2")
	if got1.PackageEnv != nil || len(got2.PackageEnv) != 1 || got2.PackageEnv[0] != "pk_1" {
		t.Errorf("%v %v", got1.PackageEnv, got2.PackageEnv)
	}
}

func TestUpgradingAnOldSchemaAddsTheNewColumnsAndKeepsRows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	command := &domain.CommandDefinition{ID: "c1", Name: "eski", Command: "true", Cwd: t.TempDir(), Kind: "task", ConcurrencyPolicy: "allow"}
	if err = s.SaveCommand(ctx, command); err != nil {
		t.Fatal(err)
	}
	if err = s.SaveHTTPCollection(ctx, &domain.HTTPCollection{ID: "col", Name: "c"}); err != nil {
		t.Fatal(err)
	}
	if err = s.SaveHTTPRequest(ctx, &domain.HTTPRequest{ID: "r1", CollectionID: "col", Name: "eski", Method: "GET", URL: "http://x/"}); err != nil {
		t.Fatal(err)
	}
	instance := &domain.PackageInstance{ID: "pk_1", ShortID: "abcdef", Name: "a/b", Version: "1.0.0", Source: "local", Digest: "sha256:x", Status: domain.PackageReady}
	if err = s.SavePackageInstance(ctx, instance); err != nil {
		t.Fatal(err)
	}
	if err = s.SavePackageInstall(ctx, &domain.PackageInstall{ID: "pi_1", Name: "a/b", Version: "1.0.0", Source: "local", Digest: "sha256:x", RequestedBy: "panel", Status: domain.InstallPending}); err != nil {
		t.Fatal(err)
	}
	// Eski şema: sonradan eklenen kolonlar yok.
	for _, statement := range []string{
		`ALTER TABLE commands DROP COLUMN package_env`,
		`ALTER TABLE http_requests DROP COLUMN package_env`,
		`ALTER TABLE package_instances DROP COLUMN files`,
		`ALTER TABLE package_instances DROP COLUMN secret_outputs`,
		`ALTER TABLE package_installs DROP COLUMN decided_by`,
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
		t.Fatalf("yükseltme: %v", err)
	}
	t.Cleanup(func() { upgraded.Close() })
	gotCommand, err := upgraded.Command(ctx, "c1")
	if err != nil || gotCommand.Name != "eski" || gotCommand.PackageEnv != nil {
		t.Fatalf("eski komut okunmalı: %+v %v", gotCommand, err)
	}
	gotRequest, err := upgraded.HTTPRequest(ctx, "r1")
	if err != nil || gotRequest.Name != "eski" || gotRequest.PackageEnv != nil {
		t.Fatalf("eski istek okunmalı: %+v %v", gotRequest, err)
	}
	if got, err := upgraded.PackageInstance(ctx, "pk_1"); err != nil || len(got.Files) != 0 || len(got.SecretOutputs) != 0 {
		t.Fatalf("eski örnek: %+v %v", got, err)
	}
	// Yeni kolonlar yazılabilir ve okunur.
	gotCommand.PackageEnv = []string{"pk_1"}
	gotRequest.PackageEnv = []string{"pk_1"}
	if err = upgraded.SaveCommand(ctx, &gotCommand); err != nil {
		t.Fatal(err)
	}
	if err = upgraded.SaveHTTPRequest(ctx, &gotRequest); err != nil {
		t.Fatal(err)
	}
	if c, _ := upgraded.Command(ctx, "c1"); len(c.PackageEnv) != 1 {
		t.Errorf("%+v", c.PackageEnv)
	}
	if r, _ := upgraded.HTTPRequest(ctx, "r1"); len(r.PackageEnv) != 1 {
		t.Errorf("%+v", r.PackageEnv)
	}
	install, _ := upgraded.PackageInstall(ctx, "pi_1")
	install.DecidedBy = "panel"
	if err = upgraded.SavePackageInstall(ctx, &install); err != nil {
		t.Fatal(err)
	}
}

func TestUpdatePackageInstanceStatusTouchesOnlyStatusAndNeverResurrectsOrOverwritesInstalling(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "u.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	ctx := context.Background()
	a := &domain.PackageInstance{ID: "pi_u", ShortID: "aa11bb", Name: "acme/x", Version: "1", Source: "local", Digest: "sha256:x", Params: map[string]string{"A": "1"}, SecretNames: []string{"S"}, Status: domain.PackageReady}
	if err = s.SavePackageInstance(ctx, a); err != nil {
		t.Fatal(err)
	}
	// Eşzamanlı bir parametre güncellemesi satırı değiştirmiş olsun: durum güncellemesi onu ezmemeli.
	a.Params = map[string]string{"A": "2"}
	if err = s.SavePackageInstance(ctx, a); err != nil {
		t.Fatal(err)
	}
	if ok, updateErr := s.UpdatePackageInstanceStatus(ctx, "pi_u", domain.PackageDisabled, "art arda çöktü: x"); !ok || updateErr != nil {
		t.Fatalf("%v %v", ok, updateErr)
	}
	got, _ := s.PackageInstance(ctx, "pi_u")
	if got.Status != domain.PackageDisabled || got.StatusReason != "art arda çöktü: x" || got.Params["A"] != "2" || got.SecretNames[0] != "S" {
		t.Fatalf("yalnız durum ve neden değişmeli: %+v", got)
	}
	// Kurulum işi sürerken yazılmaz.
	a.Status = domain.PackageInstalling
	_ = s.SavePackageInstance(ctx, a)
	if ok, _ := s.UpdatePackageInstanceStatus(ctx, "pi_u", domain.PackageReady, ""); ok {
		t.Error("installing örnek ezilmemeli")
	}
	// Kaldırılmış örnek geri gelmez.
	if err = s.DeletePackageInstance(ctx, "pi_u"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.UpdatePackageInstanceStatus(ctx, "pi_u", domain.PackageReady, ""); ok {
		t.Error("silinen örnek geri gelmemeli")
	}
	if _, err = s.PackageInstance(ctx, "pi_u"); !errors.Is(err, ErrNotFound) {
		t.Errorf("%v", err)
	}
}

// Güncelleme geçmişi ve son güncelleme hatası kalıcıdır; durum güncellemesi (UpdatePackageInstanceStatus) onlara dokunmaz.
func TestPackageInstanceKeepsUpdateHistoryAndErrorAcrossStatusUpdates(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	ctx := context.Background()
	at := time.Date(2026, 12, 14, 10, 30, 0, 0, time.UTC)
	v := &domain.PackageInstance{ID: "pi_h", ShortID: "aabbcc", Name: "acme/x", Version: "1.3.0", Source: "local", Digest: "sha256:y", Status: domain.PackageReady,
		History: []domain.InstanceEvent{{At: at, Text: "1.2.0 → 1.3.0 güncellendi"}}, UpdateError: "güncelleme başarısız"}
	if err = s.SavePackageInstance(ctx, v); err != nil {
		t.Fatal(err)
	}
	if _, err = s.UpdatePackageInstanceStatus(ctx, "pi_h", domain.PackageNotReady, "neden"); err != nil {
		t.Fatal(err)
	}
	got, err := s.PackageInstance(ctx, "pi_h")
	if err != nil || len(got.History) != 1 || got.History[0].Text != "1.2.0 → 1.3.0 güncellendi" || !got.History[0].At.Equal(at) || got.UpdateError != "güncelleme başarısız" || got.Status != domain.PackageNotReady {
		t.Fatalf("%+v %v", got, err)
	}
	// Boş geçmiş ve hata boş okunur.
	empty := &domain.PackageInstance{ID: "pi_e", ShortID: "ddeeff", Name: "acme/y", Version: "1.0.0", Source: "local", Digest: "sha256:z", Status: domain.PackageReady}
	if err = s.SavePackageInstance(ctx, empty); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.PackageInstance(ctx, "pi_e"); len(got.History) != 0 || got.UpdateError != "" {
		t.Errorf("%+v", got)
	}
}

func TestPackageInstanceUpdateMarkerRoundTripsSurvivesStatusUpdatesAndClears(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	ctx := context.Background()
	marker := &domain.UpdateMarker{FromVersion: "1.0.0", FromDigest: "sha256:old", ToVersion: "1.1.0", ToDigest: "sha256:new", ToFiles: []string{"agentshell-package.yaml", "compose.yaml"}}
	v := &domain.PackageInstance{ID: "pi_m", ShortID: "112233", Name: "acme/x", Version: "1.0.0", Source: "local", Digest: "sha256:old", Status: domain.PackageInstalling, UpdateMarker: marker}
	if err = s.SavePackageInstance(ctx, v); err != nil {
		t.Fatal(err)
	}
	got, err := s.PackageInstance(ctx, "pi_m")
	if err != nil || got.UpdateMarker == nil || got.UpdateMarker.FromDigest != "sha256:old" || got.UpdateMarker.ToDigest != "sha256:new" || got.UpdateMarker.ToVersion != "1.1.0" || len(got.UpdateMarker.ToFiles) != 2 {
		t.Fatalf("%+v %v", got, err)
	}
	// İşaret listede de görünür (açılışta tarama buradan yapılır).
	list, err := s.PackageInstances(ctx)
	if err != nil || len(list) != 1 || list[0].UpdateMarker == nil {
		t.Fatalf("%+v %v", list, err)
	}
	// Salt durum güncellemesi işareti silmez.
	if _, err = s.UpdatePackageInstanceStatus(ctx, "pi_m", domain.PackageNotReady, "neden"); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.PackageInstance(ctx, "pi_m"); got.UpdateMarker == nil || got.UpdateMarker.ToVersion != "1.1.0" {
		t.Fatalf("durum güncellemesi işareti silmemeli: %+v", got)
	}
	// İşaretsiz kayıt kaydedilince işaret temizlenir.
	v.UpdateMarker = nil
	if err = s.SavePackageInstance(ctx, v); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.PackageInstance(ctx, "pi_m"); got.UpdateMarker != nil {
		t.Fatalf("işaret temizlenmeli: %+v", got.UpdateMarker)
	}
}
