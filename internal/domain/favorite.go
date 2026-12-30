package domain

import (
	"errors"
	"fmt"
	"slices"
)

const (
	// FavoritesMax yıldızlı kayıtların üst sınırıdır.
	FavoritesMax     = 200
	favoriteMaxTitle = 160
	favoriteMaxID    = 200
)

// ErrFavorite geçersiz bir yıldız isteğidir.
var ErrFavorite = errors.New("geçersiz favori")

// FavoriteKinds yıldızlanabilen türlerdir: madde, sohbet, HTTP isteği, Meydan mesajı ve Meydan sayfası. Servis ve yığınların yıldızı kendi kaydındadır.
var FavoriteKinds = []string{"item", "chat", "http", "message", "page"}

// Favorite kullanıcının yıldızladığı bir kayıttır. Title yıldızlandığı andaki addır; kaydın güncel adı bilinmiyorsa gösterilir.
type Favorite struct {
	Kind  string `json:"kind"`
	ID    string `json:"id"`
	Title string `json:"title"`
}

// NormalizeFavorite kaydı denetler ve adını tek satıra indirir.
func NormalizeFavorite(f Favorite) (Favorite, error) {
	if !slices.Contains(FavoriteKinds, f.Kind) {
		return f, fmt.Errorf("%w: tür bilinmiyor", ErrFavorite)
	}
	if f.ID == "" || len(f.ID) > favoriteMaxID {
		return f, fmt.Errorf("%w: id gerekli", ErrFavorite)
	}
	if f.Title = shorten(f.Title, favoriteMaxTitle); f.Title == "" {
		f.Title = f.ID
	}
	return f, nil
}
