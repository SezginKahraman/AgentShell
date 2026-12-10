package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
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
