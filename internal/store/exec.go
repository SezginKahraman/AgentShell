package store

import "context"

// ExecRaw ham bir SQL çalıştırır. Yalnız testler (arıza enjeksiyonu) ve bakım içindir; uygulama kodu tipli yöntemleri kullanır.
func (s *Store) ExecRaw(ctx context.Context, query string, args ...any) error {
	_, err := s.db.ExecContext(ctx, query, args...)
	return err
}
