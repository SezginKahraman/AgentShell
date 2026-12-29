package httpapi

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
	runtimepkg "github.com/agentshell/agentshell/internal/runtime"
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

func TestNoticeDoesNotGuessTheWorkItem(t *testing.T) {
	srv, manager, _ := chatServer(t)
	trackOverHTTP(t, srv.URL, "cli-1")
	eventually(t, "takip kaydı", func() bool { // arka planda yazılır; önce tohumlanan maddeyi ezerdi
		_, err := manager.Store().AgentSession(context.Background(), "cli-1")
		return err == nil
	})
	seedAgent(t, manager, domain.AgentSession{ID: "cli-1", WorkItem: "HOT-1"})
	for _, body := range []string{`{"text":"a","session_id":"cli-1"}`, `{"text":"b","session_id":"cli-1","notify":"b"}`, `{"text":"c","session_id":"cli-1","notify":"c","work_item":"HOT-2"}`} {
		if code := postRaw(t, srv.URL+"/api/lounge/messages", body); code != http.StatusCreated {
			t.Fatalf("post = %d", code)
		}
	}
	_, body := panelDo(t, srv, http.MethodGet, "/api/lounge", nil, nil)
	var got loungeResponse
	if err := json.Unmarshal(body, &got); err != nil || len(got.Messages) != 3 {
		t.Fatalf("%+v %v", got.Messages, err)
	}
	for i, want := range []string{"HOT-1", "", "HOT-2"} {
		if m := got.Messages[i]; m.WorkItem != want || m.SessionID != "cli-1" {
			t.Errorf("%d: madde %q, beklenen %q (sohbet %q)", i, m.WorkItem, want, m.SessionID)
		}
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

func TestLoungeSendsTheItemRecordOnlyToTheDashboard(t *testing.T) {
	srv, _ := testServer(t)
	postFixture(t, srv.URL, "user_prompt_submit_track.json")
	// Kanca hemen yanıt alır, oturum arkada kaydedilir.
	var got loungeResponse
	eventually(t, "sohbet listeye girer", func() bool {
		_, list := panelDo(t, srv, http.MethodGet, "/api/lounge", nil, nil)
		return json.Unmarshal(list, &got) == nil && len(got.Members) == 1
	})
	if code, body := panelDo(t, srv, http.MethodPut, "/api/agents/"+got.Members[0].SessionID+"/work-item", map[string]any{"key": "HOT-1"}, nil); code >= 300 {
		t.Fatalf("bağ = %d %s", code, body)
	}
	if code, body := panelDo(t, srv, http.MethodPut, "/api/work-items/HOT-1", map[string]any{"status_note": "stage testinde", "next_step": "prod tag"}, nil); code >= 300 {
		t.Fatalf("madde = %d %s", code, body)
	}
	_, panel := panelDo(t, srv, http.MethodGet, "/api/lounge", nil, nil)
	if !strings.Contains(string(panel), `"status_note":"stage testinde"`) || !strings.Contains(string(panel), `"next_step":"prod tag"`) {
		t.Fatalf("panel = %s", panel)
	}
	resp, err := http.Get(srv.URL + "/api/lounge")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if agent, _ := io.ReadAll(resp.Body); strings.Contains(string(agent), "stage testinde") {
		t.Fatalf("ajan yanıtı madde kaydını taşımamalı: %s", agent)
	}
}

func TestLoungePagesAPI(t *testing.T) {
	srv, _, _ := chatServer(t)
	post := func(body string) (int, map[string]any) {
		resp, err := http.Post(srv.URL+"/api/lounge/messages", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		out := map[string]any{}
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}
	const page = "\"page\":{\"title\":\"Akış\",\"content\":\"```mermaid\\nflowchart LR\\n```\"}"
	status, made := post(`{"text":"bak","work_item":"HOT-1",` + page + `}`)
	if status != http.StatusCreated || made["page_id"] != float64(1) || made["page_version"] != float64(1) {
		t.Fatalf("sayfa = %d %v", status, made)
	}
	if status, _ = post(`{"text":"bak","page":{"id":1,"version":4,"content":"x"}}`); status != http.StatusConflict {
		t.Fatalf("çakışma = %d", status)
	}
	if status, _ = post(`{"text":"bak","page":{"title":"","content":"x"}}`); status != http.StatusBadRequest {
		t.Fatalf("başlıksız = %d", status)
	}
	agentGet := func(path string) (int, string) {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(raw)
	}
	if _, body := agentGet("/api/lounge"); !strings.Contains(body, `"title":"Akış"`) || strings.Contains(body, "flowchart") || strings.Contains(body, "page_count") {
		t.Fatalf("ajan listede şema kaynağını görmemeli: %s", body)
	}
	if _, body := panelDo(t, srv, http.MethodGet, "/api/lounge", nil, nil); !strings.Contains(string(body), `"preview":"flowchart LR"`) || !strings.Contains(string(body), `"page_count":1`) {
		t.Fatalf("panel = %s", body)
	}
	if code, body := agentGet("/api/lounge/pages/1"); code != http.StatusOK || !strings.Contains(body, "flowchart LR") {
		t.Fatalf("ajan okur: %d %s", code, body)
	}
	if code, _ := agentGet("/api/lounge/pages/1?version=9"); code != http.StatusNotFound {
		t.Fatalf("olmayan sürüm = %d", code)
	}
	if _, body := agentGet("/api/work-items/HOT-1"); strings.Contains(body, `"pages":[]`) {
		t.Fatalf("madde sayfayı taşımalı: %s", body)
	}
	// Panelden gelen mesaj sayfa açamaz; ajan sayfa silemez.
	_, _ = panelDo(t, srv, http.MethodPost, "/api/lounge/messages", map[string]any{"text": "selam", "page": map[string]any{"title": "a", "content": "b"}}, nil)
	req, _ := http.NewRequest(http.MethodDelete, srv.URL+"/api/lounge/pages/1", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if _, body := agentGet("/api/lounge/pages"); resp.StatusCode < 400 || strings.Count(body, `"title"`) != 1 {
		t.Fatalf("ajan silmemeli, panel sayfa açmamalı: %d %s", resp.StatusCode, body)
	}
	if code, _ := panelDo(t, srv, http.MethodDelete, "/api/lounge/pages/1", nil, nil); code != http.StatusNoContent {
		t.Fatalf("panel siler: %d", code)
	}
	if code, _ := agentGet("/api/lounge/pages/1"); code != http.StatusNotFound {
		t.Fatalf("silinen sayfa = %d", code)
	}
}

func TestSeenIsMergedAcrossWindows(t *testing.T) {
	srv, m, _ := chatServer(t)
	for range 12 {
		if _, err := m.PostLounge(context.Background(), domain.LoungeMessage{Kind: domain.LoungeKindUser, Text: "mesaj"}); err != nil {
			t.Fatal(err)
		}
	}
	seen := func() string {
		_, body := panelDo(t, srv, http.MethodGet, "/api/lounge", nil, nil)
		var out struct {
			Seen json.RawMessage `json:"seen"`
		}
		if err := json.Unmarshal(body, &out); err != nil {
			t.Fatal(err)
		}
		return string(out.Seen)
	}
	if got := seen(); got != "" {
		t.Fatalf("ilk kayıt = %s", got)
	}
	for _, step := range []struct{ body, want string }{
		{`{"up_to":10,"missed":[4,7]}`, `{"up_to":10,"missed":[4,7]}`},
		{`{"up_to":12,"missed":[4,11]}`, `{"up_to":12,"missed":[4,11]}`}, // 7 ikinci pencerede görüldü
		{`{"up_to":9,"missed":[7]}`, `{"up_to":12,"missed":[11]}`},       // geride kalan pencere 4'ü gördü, kimseyi geri almaz
		{`{"up_to":12,"missed":[2,4,7,11]}`, `{"up_to":12,"missed":[11]}`},
		{`{"up_to":900,"missed":[]}`, `{"up_to":12,"missed":[11]}`}, // başka veritabanından kalma kayıt
		{`{"up_to":12,"missed":[]}`, `{"up_to":12,"missed":[]}`},
	} {
		if code, body := panelDo(t, srv, http.MethodPut, "/api/lounge/seen", json.RawMessage(step.body), nil); code != http.StatusNoContent {
			t.Fatalf("%s: %d %s", step.body, code, body)
		}
		if got := seen(); got != step.want {
			t.Fatalf("%s sonrası %s, beklenen %s", step.body, got, step.want)
		}
	}
	if code, _ := panelDo(t, srv, http.MethodPut, "/api/lounge/seen", map[string]any{"up_to": 0}, nil); code != http.StatusBadRequest {
		t.Fatalf("boş kayıt = %d", code)
	}
	req, _ := http.NewRequest(http.MethodPut, srv.URL+"/api/lounge/seen", strings.NewReader(`{"up_to":12,"missed":[]}`))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden || seen() != `{"up_to":12,"missed":[]}` {
		t.Fatalf("panel dışı istek = %d, kayıt %s", resp.StatusCode, seen())
	}
}

func TestNoticeStreamIsOnlyForThePanel(t *testing.T) {
	srv, _, _ := chatServer(t)
	if code, _ := panelDo(t, srv, http.MethodPut, "/api/lounge/settings", map[string]any{"mac_notifications": true}, nil); code != http.StatusOK {
		t.Fatalf("ayar = %d", code)
	}
	listen := func(panel bool) <-chan string {
		req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/events?notify=web", nil)
		if panel {
			req.Header.Set("Origin", srv.URL)
		}
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		resp, err := http.DefaultClient.Do(req.WithContext(ctx))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { resp.Body.Close() })
		lines, ready := make(chan string, 100), make(chan struct{})
		go func() {
			scanner := bufio.NewScanner(resp.Body)
			for scanner.Scan() {
				if scanner.Text() == ": connected" {
					close(ready)
				}
				lines <- scanner.Text()
			}
		}()
		<-ready
		return lines
	}
	agent, panel := listen(false), listen(true)
	// Ajanın bildirimli mesajı: panele düşer, adresi mesajın kendisidir.
	resp, err := http.Post(srv.URL+"/api/lounge/messages", "application/json", strings.NewReader(`{"text":"hot-review\nonay tamam","notify":"hot-review"}`))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(raw), `"shown_by":"web"`) {
		t.Fatalf("bildirimli mesaj = %s", raw)
	}
	card := `{"channel_id":"C1","message_ts":"1.1","message":"ne zaman?","person":"Ekip","draft":"gizli taslak"}`
	if code := postRaw(t, srv.URL+"/api/lounge/replies", card); code != http.StatusOK {
		t.Fatalf("kart = %d", code)
	}
	deadline := time.After(5 * time.Second)
	for {
		select {
		case line := <-panel:
			if strings.Contains(line, `"title":"hot-review"`) && !strings.Contains(line, `"text":"onay tamam"`) {
				t.Fatalf("başlık metinde yinelendi: %s", line)
			}
			if strings.Contains(line, "gizli taslak") {
				if !strings.Contains(line, `"url":"/lounge?reply=1"`) {
					t.Fatalf("adres yok: %s", line)
				}
				for len(agent) > 0 {
					if got := <-agent; strings.Contains(got, "gizli") {
						t.Fatalf("taslak panel dışına gitti: %s", got)
					}
				}
				return
			}
		case <-deadline:
			t.Fatal("bildirim panele gelmedi")
		}
	}
}

func TestEventStreamEndsWhenTheRuntimeCloses(t *testing.T) {
	srv, manager, _ := chatServer(t)
	resp, err := http.Get(srv.URL + "/api/events")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	ended := make(chan struct{})
	go func() { _, _ = io.Copy(io.Discard, resp.Body); close(ended) }()
	manager.Close()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("açık akış kapanışı bekletiyor")
	}
}

func TestOnlyTheDashboardAnswersQuestions(t *testing.T) {
	srv, _, _ := chatServer(t)
	if code := postRaw(t, srv.URL+"/api/lounge/messages", `{"text":"soru","options":["a","b","c","d","e"]}`); code != http.StatusBadRequest {
		t.Fatalf("beş seçenek = %d", code)
	}
	if code := postRaw(t, srv.URL+"/api/lounge/messages", `{"text":"Merge edeyim mi?","options":["Evet","Hayır"]}`); code != http.StatusCreated {
		t.Fatalf("soru = %d", code)
	}
	if code := postRaw(t, srv.URL+"/api/lounge/questions/1/answer", `{"text":"Evet"}`); code != http.StatusForbidden {
		t.Fatalf("ajan cevapladı: %d", code)
	}
	// Hangi sohbetin sorduğu bilinmiyor: cevap kimseye ulaşmaz, kabul edilmez.
	if code, body := panelDo(t, srv, http.MethodPost, "/api/lounge/questions/1/answer", map[string]any{"text": "Evet"}, nil); code != http.StatusBadRequest {
		t.Fatalf("sahipsiz soru = %d %s", code, body)
	}
}

func TestOnlyTheDashboardSeesAndAddsOpenChats(t *testing.T) {
	srv, m := testServer(t)
	m.SetChatSources(runtimepkg.ChatSources{
		Open: func() []domain.OpenChat {
			return []domain.OpenChat{{ID: "acik", Name: "Açık sohbet", StartedAt: time.Now()}}
		},
		Past: func() []domain.OpenChat {
			return []domain.OpenChat{{ID: "eski", Name: "Eski sohbet", Closed: true, LastAt: time.Now()}}
		},
	})
	if resp, err := http.Get(srv.URL + "/api/lounge/chats"); err != nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("ajan sohbet adlarını okudu: %v %v", resp, err)
	}
	if _, body := panelDo(t, srv, http.MethodGet, "/api/lounge/chats", nil, nil); !strings.Contains(string(body), "Açık sohbet") || !strings.Contains(string(body), "Eski sohbet") {
		t.Fatalf("%s", body)
	}
	if _, body := panelDo(t, srv, http.MethodPost, "/api/lounge/members/eski", nil, nil); !strings.Contains(string(body), `"opened":false`) {
		t.Fatalf("%s", body)
	}
	resp, err := http.Get(srv.URL + "/api/lounge")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	_, panel := panelDo(t, srv, http.MethodGet, "/api/lounge", nil, nil)
	if strings.Contains(string(raw), "Açık sohbet") || !strings.Contains(string(panel), `"open_chats":[{"id":"acik"`) {
		t.Fatalf("ajan: %s\npanel: %s", raw, panel)
	}
	if code := postRaw(t, srv.URL+"/api/lounge/members/acik", ""); code != http.StatusForbidden {
		t.Fatalf("ajan ekledi: %d", code)
	}
	if code, body := panelDo(t, srv, http.MethodPost, "/api/lounge/members/acik", nil, nil); code != http.StatusOK || !strings.Contains(string(body), `"opened":true`) {
		t.Fatalf("%d %s", code, body)
	}
	if _, panel = panelDo(t, srv, http.MethodGet, "/api/lounge", nil, nil); !strings.Contains(string(panel), `"open_chats":[]`) || !strings.Contains(string(panel), `"session_id":"acik"`) {
		t.Fatalf("%s", panel)
	}
}

func TestLoungePageDownloadsAsPDF(t *testing.T) {
	srv, _, _ := chatServer(t)
	if code := postRaw(t, srv.URL+"/api/lounge/messages", `{"text":"bak","page":{"title":"Ödeme akışı","content":"b"}}`); code != http.StatusCreated {
		t.Fatalf("sayfa: %d", code)
	}
	if code := postRaw(t, srv.URL+"/api/lounge/pages/1/pdf", "<h1>x</h1>"); code != http.StatusForbidden {
		t.Fatalf("panel dışından: %d", code)
	}
	if code, _ := panelDo(t, srv, http.MethodPost, "/api/lounge/pages/99/pdf", "x", nil); code != http.StatusNotFound {
		t.Fatalf("olmayan sayfa: %d", code)
	}
	code, body := panelDo(t, srv, http.MethodPost, "/api/lounge/pages/1/pdf", "<h1>x</h1>", nil)
	if code == http.StatusUnprocessableEntity && strings.Contains(string(body), "kurulu olmalı") {
		t.Skip("bu makinede Chrome yok")
	}
	var made struct{ Path string }
	if err := json.Unmarshal(body, &made); code != http.StatusCreated || err != nil || filepath.Base(made.Path) != "odeme-akisi.pdf" {
		t.Fatalf("%d %s", code, body)
	}
	folder := filepath.Base(filepath.Dir(made.Path))
	if code, file := panelDo(t, srv, http.MethodGet, "/api/files/"+folder+"/odeme-akisi.pdf", nil, nil); code != http.StatusOK || !strings.HasPrefix(string(file), "%PDF-") {
		t.Fatalf("indirme: %d, %d bayt", code, len(file))
	}
}
