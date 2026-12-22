package httpapi

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/agentshell/agentshell/internal/domain"
)

type loungeResponse struct {
	Messages []domain.LoungeMessage `json:"messages"`
	Members  []struct {
		SessionID string `json:"session_id"`
		Nickname  string `json:"nickname"`
	} `json:"members"`
}

func TestLoungeAPI(t *testing.T) {
	srv, _, _ := chatServer(t)
	agentPost := func(body string) (int, int64) {
		resp, err := http.Post(srv.URL+"/api/lounge/messages", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out struct {
			ID int64 `json:"message_id"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out.ID
	}
	status, id := agentPost(`{"text":"merhaba","nickname":"Kirpi_1"}`)
	if status != http.StatusCreated || id == 0 {
		t.Fatalf("post = %d %d", status, id)
	}
	if status, _ = agentPost(`{"text":""}`); status != http.StatusBadRequest {
		t.Fatalf("boş mesaj = %d", status)
	}
	// Takipte olmayan sohbetin kancası: mesaj sahibine bağlanır.
	hook := fmt.Sprintf(`{"session_id":"u1","hook_event_name":"PostToolUse","tool_name":"mcp__agentshell__post_to_lounge","tool_input":{"text":"merhaba","nickname":"Kirpi_1"},"tool_response":[{"type":"text","text":"{\"message_id\":%d}"}]}`, id)
	if code := postRaw(t, srv.URL+"/api/agent-events/claude-code", hook); code != http.StatusNoContent {
		t.Fatalf("kanca = %d", code)
	}
	if code, body := panelDo(t, srv, http.MethodPost, "/api/lounge/messages", map[string]any{"text": "selam"}, nil); code != http.StatusCreated {
		t.Fatalf("panel = %d %s", code, body)
	}
	_, body := panelDo(t, srv, http.MethodGet, "/api/lounge", nil, nil)
	var got loungeResponse
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Messages) != 2 || got.Messages[0].SessionID != "u1" || got.Messages[0].Nickname != "Kirpi_1" || got.Messages[1].Kind != domain.LoungeKindUser {
		t.Fatalf("mesajlar = %+v", got.Messages)
	}
	_, body = panelDo(t, srv, http.MethodGet, fmt.Sprintf("/api/lounge?before=%d", got.Messages[1].ID), nil, nil)
	got = loungeResponse{}
	_ = json.Unmarshal(body, &got)
	if len(got.Messages) != 1 || got.Members == nil {
		t.Fatalf("sayfalama = %+v", got)
	}
}

func TestLoungeCommandLinePostIsBoundToItsConversation(t *testing.T) {
	srv, _, _ := chatServer(t)
	trackOverHTTP(t, srv.URL, "cli-1")
	for _, session := range []string{"cli-1", "bilinmeyen"} {
		if code := postRaw(t, srv.URL+"/api/lounge/messages", fmt.Sprintf(`{"text":"selam %s","session_id":%q}`, session, session)); code != http.StatusCreated {
			t.Fatalf("post = %d", code)
		}
	}
	_, body := panelDo(t, srv, http.MethodGet, "/api/lounge", nil, nil)
	var got loungeResponse
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Messages) != 2 || got.Messages[0].SessionID != "cli-1" || !got.Messages[0].Verified || got.Messages[1].SessionID != "" || got.Messages[1].Verified {
		t.Fatalf("%+v", got.Messages)
	}
}

func TestMCPRequestCannotNameAnotherConversation(t *testing.T) {
	srv, _, _ := chatServer(t)
	trackOverHTTP(t, srv.URL, "baskasi")
	code, body := panelDo(t, srv, http.MethodPost, "/api/lounge/messages", map[string]any{"text": "ben oyum", "session_id": "baskasi"}, map[string]string{"X-AgentShell-MCP-Client": "http-request"})
	if code != http.StatusCreated {
		t.Fatalf("%d %s", code, body)
	}
	_, body = panelDo(t, srv, http.MethodGet, "/api/lounge", nil, nil)
	var got loungeResponse
	if err := json.Unmarshal(body, &got); err != nil || len(got.Messages) != 1 || got.Messages[0].Verified {
		t.Fatalf("%+v %v", got.Messages, err)
	}
}

func TestSlackMessagesAreShownOnlyToTheDashboard(t *testing.T) {
	srv, _, _ := chatServer(t)
	if code := postRaw(t, srv.URL+"/api/lounge/replies", `{"channel_id":"C1","message_ts":"1.1","message":"gizli mesaj","draft":"taslak"}`); code != http.StatusOK {
		t.Fatalf("kart = %d", code)
	}
	resp, err := http.Get(srv.URL + "/api/lounge")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	_, panel := panelDo(t, srv, http.MethodGet, "/api/lounge", nil, nil)
	if strings.Contains(string(raw), "gizli mesaj") || !strings.Contains(string(panel), "gizli mesaj") {
		t.Fatalf("ajan: %s\npanel: %s", raw, panel)
	}
	if code := postRaw(t, srv.URL+"/api/lounge/replies/1/decide", `{"action":"approve","text":"x"}`); code != http.StatusForbidden {
		t.Fatalf("ajan onayladı: %d", code)
	}
}
