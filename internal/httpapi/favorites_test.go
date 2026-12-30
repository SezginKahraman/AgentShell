package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/agentshell/agentshell/internal/domain"
)

func TestFavoritesAreKeptUntilTheUserRemovesThem(t *testing.T) {
	srv, _ := testServer(t)
	star := func(kind, id, title string, on bool) (int, []domain.Favorite) {
		t.Helper()
		code, body := panelDo(t, srv, http.MethodPut, "/api/favorites", map[string]any{"kind": kind, "id": id, "title": title, "on": on}, nil)
		var list []domain.Favorite
		if code == http.StatusOK {
			if err := json.Unmarshal(body, &list); err != nil {
				t.Fatal(err)
			}
		}
		return code, list
	}
	if code, body := panelDo(t, srv, http.MethodGet, "/api/favorites", nil, nil); code != http.StatusOK || string(body) != "[]\n" {
		t.Fatalf("boş liste = %d %q", code, body)
	}
	star("item", "HOT-1", "Bir iş", true)
	star("chat", "s1", "Freya", true)
	// Yeniden yıldızlamak yerini değiştirmez, adını yeniler; aynı kimlik başka türde ayrı kayıttır.
	star("item", "HOT-1", "Yeni ad", true)
	if _, list := star("http", "HOT-1", "İstek", true); fmt.Sprint(list) != "[{http HOT-1 İstek} {chat s1 Freya} {item HOT-1 Yeni ad}]" {
		t.Fatalf("liste = %v", list)
	}
	if _, list := star("http", "HOT-1", "", false); fmt.Sprint(list) != "[{chat s1 Freya} {item HOT-1 Yeni ad}]" {
		t.Fatalf("kaldırınca = %v", list)
	}
	if code, _ := star("uydurma", "1", "x", true); code != http.StatusBadRequest {
		t.Fatalf("bilinmeyen tür = %d", code)
	}
	if code, _ := star("item", "", "x", true); code != http.StatusBadRequest {
		t.Fatalf("kimliksiz = %d", code)
	}
	if code, _ := panelDo(t, srv, http.MethodPut, "/api/favorites", map[string]any{"kind": "item", "id": "HOT-2", "title": "x", "on": true}, map[string]string{}); code != http.StatusForbidden {
		t.Fatalf("panel dışı = %d", code)
	}
}
