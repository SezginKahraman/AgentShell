package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

func TestRemindersAPI(t *testing.T) {
	srv, _, _ := chatServer(t)
	at := time.Now().Add(time.Hour).Format(time.RFC3339)
	send := func(path string, body any) (int, []byte) {
		return panelDo(t, srv, http.MethodPost, "/api/reminders"+path, body, nil)
	}
	resp, err := http.Post(srv.URL+"/api/reminders", "application/json", strings.NewReader(`{"text":"ajan","at":"`+at+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("panel dışı istek = %d", resp.StatusCode)
	}
	if code, body := send("", map[string]any{"text": " ", "at": at}); code != http.StatusBadRequest {
		t.Fatalf("boş metin = %d %s", code, body)
	}
	code, body := send("", map[string]any{"text": "HOT-1 test sonucunu yaz", "at": at})
	var made domain.Reminder
	if code != http.StatusCreated || json.Unmarshal(body, &made) != nil || made.WorkItem != "HOT-1" {
		t.Fatalf("kurma = %d %s", code, body)
	}
	path := fmt.Sprintf("/%d", made.ID)
	if code, body = send(path+"/snooze", map[string]any{"at": time.Now().Add(-time.Hour)}); code != http.StatusBadRequest {
		t.Fatalf("geçmişe erteleme = %d %s", code, body)
	}
	if code, body = send(path+"/done", nil); code != http.StatusNoContent {
		t.Fatalf("kapatma = %d %s", code, body)
	}
	if code, body = send(path+"/done", nil); code != http.StatusNotFound {
		t.Fatalf("kapalıyı kapatma = %d %s", code, body)
	}
}
