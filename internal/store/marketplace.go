package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

const marketplaceLocalDirsKey = "marketplace_local_dirs"

// maxMarketplaceLocalDirs kullanıcının ekleyebileceği yerel paket klasörü sayısının üst sınırıdır.
const maxMarketplaceLocalDirs = 20

// ErrMarketplaceLocalDirs geçersiz yerel klasör listesidir (mutlak olmayan yol, fazla klasör).
var ErrMarketplaceLocalDirs = errors.New("geçersiz yerel paket klasörü")

// MarketplaceLocalDirs kullanıcının eklediği yerel paket klasörlerini döner (marketplace_local_dirs ayarı, JSON dizi); yazılmamışsa ya da okunamıyorsa boştur.
func (s *Store) MarketplaceLocalDirs(ctx context.Context) []string {
	var raw string
	if err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=?`, marketplaceLocalDirsKey).Scan(&raw); err != nil {
		return nil
	}
	var dirs []string
	if json.Unmarshal([]byte(raw), &dirs) != nil {
		return nil
	}
	return dirs
}

// SetMarketplaceLocalDirs yerel paket klasörlerini yazar: yollar mutlak olmalı, temizlenir ve tekrarsızdır; boş liste ayarı kaldırır.
func (s *Store) SetMarketplaceLocalDirs(ctx context.Context, dirs []string) error {
	clean := []string{}
	seen := map[string]bool{}
	for _, dir := range dirs {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			continue
		}
		if !filepath.IsAbs(dir) {
			return fmt.Errorf("%w: mutlak yol olmalı: %q", ErrMarketplaceLocalDirs, dir)
		}
		dir = filepath.Clean(dir)
		if !seen[dir] {
			seen[dir] = true
			clean = append(clean, dir)
		}
	}
	if len(clean) > maxMarketplaceLocalDirs {
		return fmt.Errorf("%w: en çok %d klasör eklenebilir", ErrMarketplaceLocalDirs, maxMarketplaceLocalDirs)
	}
	if len(clean) == 0 {
		_, err := s.db.ExecContext(ctx, `DELETE FROM settings WHERE key=?`, marketplaceLocalDirsKey)
		return err
	}
	raw, err := json.Marshal(clean)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, marketplaceLocalDirsKey, string(raw))
	return err
}
