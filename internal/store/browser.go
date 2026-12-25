package store

import (
	"context"
	"time"
)

// TrustBrowser izin verebilen tarayıcının açık anahtarını kaydeder.
func (s *Store) TrustBrowser(ctx context.Context, key string) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO trusted_browsers(key,at) VALUES(?,?)`, key, agentTS(time.Now()))
	return err
}

// BrowserTrusted anahtarın kullanıcı tarafından tanıtılmış bir tarayıcıya ait olup olmadığını söyler.
func (s *Store) BrowserTrusted(ctx context.Context, key string) bool {
	var n int
	return s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM trusted_browsers WHERE key=?`, key).Scan(&n) == nil && n > 0
}
