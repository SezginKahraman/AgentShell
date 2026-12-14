package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

func TestMarketplaceLocalDirsSetting(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "m.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	ctx := context.Background()
	if got := s.MarketplaceLocalDirs(ctx); len(got) != 0 {
		t.Fatalf("varsayılan boş olmalı: %v", got)
	}
	if err = s.SetMarketplaceLocalDirs(ctx, []string{" /a/b/ ", "/a/b", "", "/c/../d"}); err != nil {
		t.Fatal(err)
	}
	if got := s.MarketplaceLocalDirs(ctx); len(got) != 2 || got[0] != "/a/b" || got[1] != "/d" {
		t.Fatalf("temizlenmiş ve tekrarsız olmalı: %v", got)
	}
	if err = s.SetMarketplaceLocalDirs(ctx, []string{"goreli/yol"}); !errors.Is(err, ErrMarketplaceLocalDirs) {
		t.Fatalf("mutlak olmayan yol: %v", err)
	}
	many := make([]string, 21)
	for i := range many {
		many[i] = "/p" + string(rune('a'+i))
	}
	if err = s.SetMarketplaceLocalDirs(ctx, many); !errors.Is(err, ErrMarketplaceLocalDirs) {
		t.Fatalf("fazla klasör: %v", err)
	}
	// Hatalı yazımlar mevcut ayarı bozmaz; boş liste ayarı kaldırır.
	if got := s.MarketplaceLocalDirs(ctx); len(got) != 2 {
		t.Fatalf("ayar korunmalı: %v", got)
	}
	if err = s.SetMarketplaceLocalDirs(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if got := s.MarketplaceLocalDirs(ctx); len(got) != 0 {
		t.Fatalf("kaldırılmalı: %v", got)
	}
}

func TestTeamRegistryRoundTrip(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)
	reg := domain.TeamRegistry{ID: "tr_1", URL: "https://git.example.test/team/reg.git", Ref: "main", Auth: "system", Status: domain.RegistryPending}
	if err = s.SaveTeamRegistry(ctx, &reg); err != nil {
		t.Fatal(err)
	}
	// Çekme sonucu yalnız çekme sütunlarını yazar; kendiliğinden onaya dokunmaz.
	if _, err = s.SetTeamRegistryAutoApprove(ctx, "tr_1", true); err != nil {
		t.Fatal(err)
	}
	reg.Name, reg.Status, reg.PackageCount, reg.AutoApprove, reg.LastFetchAt, reg.LastAttemptAt = "enuygun-hotel", domain.RegistryOK, 3, false, &now, &now
	if _, err = s.UpdateTeamRegistryFetch(ctx, reg); err != nil {
		t.Fatal(err)
	}
	got, err := s.TeamRegistry(ctx, "tr_1")
	if err != nil || got.Name != "enuygun-hotel" || !got.AutoApprove || got.PackageCount != 3 || got.LastFetchAt == nil || !got.LastFetchAt.Equal(now) || got.URL != reg.URL || got.Ref != "main" {
		t.Fatalf("%+v %v", got, err)
	}
	// URL ve ref sonradan değişmez.
	reg.URL, reg.Ref = "https://other.example.test/x.git", "other"
	if err = s.SaveTeamRegistry(ctx, &reg); err != nil {
		t.Fatal(err)
	}
	if again, _ := s.TeamRegistry(ctx, "tr_1"); again.URL != "https://git.example.test/team/reg.git" || again.Ref != "main" {
		t.Errorf("%+v", again)
	}
	// Save de (eski bir kopyayla çağrılsa bile) auto_approve'ı ezmez.
	stale := got
	stale.AutoApprove = false
	if err = s.SaveTeamRegistry(ctx, &stale); err != nil {
		t.Fatal(err)
	}
	if again, _ := s.TeamRegistry(ctx, "tr_1"); !again.AutoApprove {
		t.Errorf("Save auto_approve'ı ezmemeli: %+v", again)
	}
	if off, err := s.SetTeamRegistryAutoApprove(ctx, "tr_1", false); err != nil || off.AutoApprove {
		t.Errorf("%+v %v", off, err)
	}
	if _, err = s.SetTeamRegistryAutoApprove(ctx, "yok", true); !errors.Is(err, ErrNotFound) {
		t.Errorf("%v", err)
	}
	if _, err = s.UpdateTeamRegistryFetch(ctx, domain.TeamRegistry{ID: "yok"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("%v", err)
	}
	list, _ := s.TeamRegistries(ctx)
	if len(list) != 1 {
		t.Fatalf("%v", list)
	}
	if err = s.DeleteTeamRegistry(ctx, "tr_1"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.TeamRegistry(ctx, "tr_1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("%v", err)
	}
}
