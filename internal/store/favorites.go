package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/agentshell/agentshell/internal/domain"
)

const favoritesKey = "favorites"

// Favorites yıldızlı kayıtlardır, son yıldızlanan önce.
func (s *Store) Favorites(ctx context.Context) []domain.Favorite {
	list := []domain.Favorite{}
	_ = json.Unmarshal([]byte(s.setting(ctx, favoritesKey)), &list)
	return list
}

// SetFavorite kaydı yıldızlar ya da yıldızını kaldırır. Zaten yıldızlı kayıt yerinde kalır.
func (s *Store) SetFavorite(ctx context.Context, fav domain.Favorite, on bool) error {
	tx, err := s.db.BeginTx(ctx, nil) // iki pencere aynı anda yazınca biri diğerini ezmesin
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var raw string
	if err = tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=?`, favoritesKey).Scan(&raw); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	list := []domain.Favorite{}
	if raw != "" {
		if err = json.Unmarshal([]byte(raw), &list); err != nil {
			return err
		}
	}
	same := func(f domain.Favorite) bool { return f.Kind == fav.Kind && f.ID == fav.ID }
	switch at := slices.IndexFunc(list, same); {
	case !on:
		list = slices.DeleteFunc(list, same)
	case at >= 0:
		list[at] = fav
	case len(list) >= domain.FavoritesMax:
		return fmt.Errorf("%w: en çok %d favori olabilir", domain.ErrFavorite, domain.FavoritesMax)
	default:
		list = slices.Insert(list, 0, fav)
	}
	next, err := json.Marshal(list)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, favoritesKey, string(next)); err != nil {
		return err
	}
	return tx.Commit()
}
