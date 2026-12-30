package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/agentshell/agentshell/internal/domain"
	runtimepkg "github.com/agentshell/agentshell/internal/runtime"
)

func TestReviewsWaitUntilTheUserHasLookedAtTheLatestCommit(t *testing.T) {
	srv, m := testServer(t)
	agent := map[string]string{} // Origin yok: istek panelden değil
	mr := func(iid int, sha string, approvals int, conflict bool) map[string]any {
		return map[string]any{"url": fmt.Sprintf("https://git.example.com/a/hotel/-/merge_requests/%d", iid), "ref": fmt.Sprintf("hotel!%d", iid), "title": "Bir iş", "sha": sha, "approvals": approvals, "conflict": conflict}
	}
	save := func(list ...map[string]any) {
		t.Helper()
		if code, body := panelDo(t, srv, http.MethodPut, "/api/reviews", map[string]any{"reviews": append([]map[string]any{}, list...)}, agent); code != http.StatusNoContent {
			t.Fatalf("liste = %d %s", code, body)
		}
	}
	waiting := func() string {
		t.Helper()
		_, raw := panelDo(t, srv, http.MethodGet, "/api/lounge?only=waiting", nil, nil)
		var got struct{ Asks []runtimepkg.UserAsk }
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatal(err)
		}
		var refs []string
		for _, ask := range got.Asks {
			for _, r := range ask.Reviews {
				refs = append(refs, r.Ref+"@"+r.SHA)
			}
		}
		return strings.Join(refs, " ")
	}
	save(mr(1, "a", 0, false), mr(2, "a", 1, false), mr(3, "a", 1, true))
	if got := waiting(); got != "hotel!2@a hotel!1@a hotel!3@a" {
		t.Fatalf("sıra = %q", got)
	}
	seen := func(iid int, sha string) (int, string) {
		code, body := panelDo(t, srv, http.MethodPost, "/api/reviews/seen", map[string]any{"url": mr(iid, "", 0, false)["url"], "sha": sha}, nil)
		return code, string(body)
	}
	if code, body := seen(2, "a"); code != http.StatusNoContent {
		t.Fatalf("baktım = %d %s", code, body)
	}
	save(mr(1, "a", 0, false), mr(2, "a", 1, false))
	if got := waiting(); got != "hotel!1@a" {
		t.Fatalf("bakılan ve listeden düşen = %q", got)
	}
	save(mr(1, "a", 0, false), mr(2, "b", 0, false))
	if got := waiting(); got != "hotel!1@a hotel!2@b" {
		t.Fatalf("yeni commit gelince = %q", got)
	}
	// Taslağa çekilip geri açılan MR'da "Baktım" işareti kalır.
	if code, body := seen(2, "b"); code != http.StatusNoContent {
		t.Fatalf("baktım = %d %s", code, body)
	}
	save(mr(1, "a", 0, false))
	save(mr(1, "a", 0, false), mr(2, "b", 0, false))
	if got := waiting(); got != "hotel!1@a" {
		t.Fatalf("geri açılan = %q", got)
	}
	save(mr(1, "a", 0, false), mr(2, "c", 0, false))
	if code, _ := seen(2, "a"); code != http.StatusNotFound {
		t.Fatalf("eski commit'e baktım = %d", code)
	}
	if asks, err := m.UserAsks(context.Background()); err != nil || len(asks) != 1 || asks[0].Text != "2 MR onayını bekliyor" {
		t.Fatalf("MR'lar tek iş sayılır: %v %+v", err, asks)
	}
	// Ajan listeyi yazar ama kullanıcı yerine "baktım" diyemez; tehlikeli adres listeye girmez.
	if code, _ := panelDo(t, srv, http.MethodPost, "/api/reviews/seen", map[string]any{"url": "x", "sha": "b"}, agent); code != http.StatusForbidden {
		t.Fatalf("ajan baktım dedi: %d", code)
	}
	bad := mr(9, "a", 0, false)
	bad["url"] = "http://git.example.com/9"
	for _, body := range []map[string]any{{"reviews": []any{bad}}, {}} {
		if code, _ := panelDo(t, srv, http.MethodPut, "/api/reviews", body, agent); code != http.StatusBadRequest {
			t.Fatalf("%v = %d", body, code)
		}
	}
	// Onaylanabilir olan üstte, çakışması olan "onaylanabilir" sayılmaz; bakılan ayrı listede durur.
	ready, broken := mr(4, "a", 0, false), mr(5, "a", 2, true)
	ready["ready"], broken["ready"] = true, true
	save(mr(6, "a", 1, false), broken, ready, mr(1, "a", 0, false))
	if got := waiting(); got != "hotel!4@a hotel!6@a hotel!1@a hotel!5@a" {
		t.Fatalf("onaylanabilir üstte = %q", got)
	}
	seen(4, "a")
	_, raw := panelDo(t, srv, http.MethodGet, "/api/lounge", nil, nil)
	var page struct {
		Reviews []domain.Review `json:"reviews"`
		Seen    []domain.Review `json:"reviews_seen"`
	}
	if err := json.Unmarshal(raw, &page); err != nil || len(page.Reviews) != 3 || len(page.Seen) != 1 || page.Seen[0].Ref != "hotel!4" || !page.Seen[0].Ready || page.Reviews[2].Ready {
		t.Fatalf("listeler = %+v %v", page, err)
	}
	save()
	if got := waiting(); got != "" {
		t.Fatalf("boş liste = %q", got)
	}
}
