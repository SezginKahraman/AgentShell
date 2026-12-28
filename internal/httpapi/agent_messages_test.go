package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/agentshell/agentshell/internal/domain"
)

type messagesResponse struct {
	Messages []struct {
		UUID string `json:"uuid"`
		Role string `json:"role"`
		Text string `json:"text"`
		Tool *struct {
			Name string `json:"name"`
		} `json:"tool"`
		Result *struct {
			Preview string `json:"preview"`
		} `json:"result"`
	} `json:"messages"`
	NextCursor string `json:"next_cursor"`
}

// transcriptFile sentetik bir konuşma dosyası yazar: n çift (kullanıcı + assistant) mesaj ve bir araç çağrısı.
func transcriptFile(t *testing.T, pairs int) string {
	t.Helper()
	var lines []string
	for i := 0; i < pairs; i++ {
		lines = append(lines,
			fmt.Sprintf(`{"type":"user","uuid":"u%03d","isSidechain":false,"timestamp":"2026-12-09T10:00:00Z","message":{"role":"user","content":"soru %d"}}`, i, i),
			fmt.Sprintf(`{"type":"assistant","uuid":"a%03d","isSidechain":false,"timestamp":"2026-12-09T10:00:01Z","message":{"role":"assistant","content":[{"type":"text","text":"cevap %d"}]}}`, i, i))
	}
	lines = append(lines,
		`{"type":"assistant","uuid":"tool1","isSidechain":false,"timestamp":"2026-12-09T10:01:00Z","message":{"role":"assistant","content":[{"type":"tool_use","id":"toolu_1","name":"Bash","input":{"command":"ls"}}]}}`,
		`{"type":"user","uuid":"res1","isSidechain":false,"timestamp":"2026-12-09T10:01:01Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","content":"a.go\nb.go"}]}}`)
	return writeTranscript(t, strings.Join(lines, "\n")+"\n")
}

// writeTranscript konuşma dosyasını izinli kökün altına ($CLAUDE_CONFIG_DIR/projects/<slug>/) yazar; kök test başına geçici bir klasördür.
func writeTranscript(t *testing.T, content string) string {
	t.Helper()
	root := claudeConfigDir(t)
	dir := filepath.Join(root, "projects", "-work-proj")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, fmt.Sprintf("session-%d.jsonl", time.Now().UnixNano()))
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

var configDirs = map[*testing.T]string{}

// claudeConfigDir testin CLAUDE_CONFIG_DIR'ini (bir kez) geçici bir klasöre ayarlar ve döner.
func claudeConfigDir(t *testing.T) string {
	t.Helper()
	if dir, ok := configDirs[t]; ok {
		return dir
	}
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	configDirs[t] = dir
	return dir
}

func getWith(t *testing.T, url string, headers map[string]string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var body strings.Builder
	buf := make([]byte, 4096)
	for {
		n, readErr := resp.Body.Read(buf)
		body.Write(buf[:n])
		if readErr != nil {
			break
		}
	}
	return resp.StatusCode, body.String()
}

func TestMessagesEndpointGuards(t *testing.T) {
	srv, m := testServer(t)
	ctx := context.Background()
	base := strings.TrimPrefix(srv.URL, "http://") // 127.0.0.1:<port>
	path := transcriptFile(t, 3)
	seedAgent(t, m, domain.AgentSession{ID: "tracked", Client: "claude-code", Title: "Takipte", TranscriptPath: path})
	seedAgent(t, m, domain.AgentSession{ID: "untracked", Client: "claude-code", Title: "Takipsiz", TranscriptPath: path})
	if err := m.Store().SetAgentTracking(ctx, "untracked", false, time.Now()); err != nil {
		t.Fatal(err)
	}
	url := srv.URL + "/api/agents/tracked/messages"
	same := map[string]string{"Origin": srv.URL}

	// Panel istekleri: Origin eşleşir ya da (tarayıcının aynı kaynak GET'inde) Origin yok ve Sec-Fetch-Site same-origin.
	for name, headers := range map[string]map[string]string{
		"origin":           same,
		"origin localhost": {"Origin": "http://localhost:" + strings.Split(base, ":")[1]},
		"sec-fetch-site":   {"Sec-Fetch-Site": "same-origin"},
		"origin and fetch": {"Origin": srv.URL, "Sec-Fetch-Site": "same-origin"},
	} {
		if status, body := getWith(t, url, headers); status != http.StatusOK {
			t.Errorf("%s: %d %s", name, status, body)
		}
	}
	// Reddedilenler: başka kaynak, başka port, başka şema, MCP köprü başlığı, başlıksız istek, cross-site, yeniden bağlama (başka Host).
	for name, headers := range map[string]map[string]string{
		"cross origin":     {"Origin": "https://evil.example.com"},
		"other port":       {"Origin": "http://127.0.0.1:1"},
		"https origin":     {"Origin": "https://" + base},
		"origin with path": {"Origin": srv.URL + "/x"},
		"mcp header":       {"Origin": srv.URL, "X-AgentShell-MCP-Client": "Claude Code"},
		"mcp header only":  {"X-AgentShell-MCP-Client": "Cursor"},
		"no headers":       {},
		"cross-site fetch": {"Sec-Fetch-Site": "cross-site"},
		"same-site fetch":  {"Sec-Fetch-Site": "same-site"},
		"origin null":      {"Origin": "null"},
	} {
		if status, _ := getWith(t, url, headers); status != http.StatusForbidden {
			t.Errorf("%s: %d, 403 beklenirdi", name, status)
		}
	}
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	req.Host = "evil.example.com:" + strings.Split(base, ":")[1]
	req.Header.Set("Origin", srv.URL)
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != http.StatusForbidden {
		t.Errorf("yeniden bağlama (Host): %v %v", resp, err)
	}

	// Takipsiz ve bilinmeyen oturum 404; koruma 404'ten önce çalışır (başka site oturum var mı diye yoklayamaz).
	if status, _ := getWith(t, srv.URL+"/api/agents/untracked/messages", same); status != http.StatusNotFound {
		t.Errorf("takipsiz: %d", status)
	}
	if status, _ := getWith(t, srv.URL+"/api/agents/ghost/messages", same); status != http.StatusNotFound {
		t.Errorf("bilinmeyen: %d", status)
	}
	if status, _ := getWith(t, srv.URL+"/api/agents/ghost/messages", map[string]string{"Origin": "https://evil.example.com"}); status != http.StatusForbidden {
		t.Errorf("koruma önce: %d", status)
	}
	// POST kabul edilmez.
	post, _ := http.NewRequest(http.MethodPost, url, nil)
	post.Header.Set("Origin", srv.URL)
	if resp, err := http.DefaultClient.Do(post); err != nil || resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("POST: %v %v", resp, err)
	}
}

func TestMessagesEndpointPagesAndReportsMissingTranscripts(t *testing.T) {
	srv, m := testServer(t)
	same := map[string]string{"Origin": srv.URL}
	seedAgent(t, m, domain.AgentSession{ID: "s1", Client: "claude-code", Title: "Bir", TranscriptPath: transcriptFile(t, 40)})
	seedAgent(t, m, domain.AgentSession{ID: "nofile", Client: "claude-code", Title: "Dosyasız", TranscriptPath: filepath.Join(claudeConfigDir(t), "projects", "-work-proj", "yok.jsonl")})
	seedAgent(t, m, domain.AgentSession{ID: "nopath", Client: "claude-code", Title: "Yolsuz"})

	var first messagesResponse
	status, body := getWith(t, srv.URL+"/api/agents/s1/messages?limit=10", same)
	if status != http.StatusOK || json.Unmarshal([]byte(body), &first) != nil || len(first.Messages) != 9 || first.NextCursor == "" {
		t.Fatalf("ilk sayfa: %d %s", status, body)
	}
	// En yeni sayfa (limit 10 satır, eşleşen sonuç çağrısıyla tek mesaj olduğu için 9 mesaj): son çift mesajlar ve çağrısıyla eşli sonucu tek araç mesajı olarak.
	last := first.Messages[len(first.Messages)-1]
	if last.Tool == nil || last.Tool.Name != "Bash" || last.Result == nil || last.Result.Preview != "a.go\nb.go" || first.Messages[0].UUID == "" {
		t.Errorf("son mesaj: %+v", last)
	}
	var older messagesResponse
	if status, body = getWith(t, srv.URL+"/api/agents/s1/messages?limit=10&before="+first.NextCursor, same); status != http.StatusOK || json.Unmarshal([]byte(body), &older) != nil || len(older.Messages) != 10 {
		t.Fatalf("eski sayfa: %d %s", status, body)
	}
	if older.Messages[9].UUID == first.Messages[0].UUID {
		t.Error("sayfalar çakışmamalı")
	}
	// limit en çok 200'e kırpılır; 0 ya da geçersiz varsayılana döner.
	var clamped messagesResponse
	_, body = getWith(t, srv.URL+"/api/agents/s1/messages?limit=100000", same)
	if json.Unmarshal([]byte(body), &clamped) != nil || len(clamped.Messages) != 81 { // 80 çift mesaj + 1 araç mesajı
		t.Errorf("tüm dosya tek sayfada: %d", len(clamped.Messages))
	}
	if status, _ = getWith(t, srv.URL+"/api/agents/s1/messages?before=bozuk", same); status != http.StatusBadRequest {
		t.Errorf("bozuk imleç: %d", status)
	}
	for _, id := range []string{"nofile", "nopath"} {
		if status, _ = getWith(t, srv.URL+"/api/agents/"+id+"/messages", same); status != http.StatusConflict {
			t.Errorf("%s: %d, 409 beklenirdi", id, status)
		}
	}
	// Konuşma dosyası .jsonl değilse ya da izinli kökün (~/.claude/projects, $CLAUDE_CONFIG_DIR/projects) dışındaysa okunmaz: sembolik bağlar çözüldükten sonra
	// denetlenir, kökün içindeki bir bağ dışarıya işaret ediyorsa da reddedilir.
	outside := t.TempDir()
	secret := filepath.Join(outside, "passwd")
	_ = os.WriteFile(secret, []byte("root:x:0:0\n"), 0o600)
	asJSONL := filepath.Join(outside, "outside.jsonl")
	_ = os.WriteFile(asJSONL, []byte(`{"type":"user","uuid":"o1","message":{"role":"user","content":"kök dışı"}}`+"\n"), 0o600)
	link := filepath.Join(claudeConfigDir(t), "projects", "-work-proj", "link.jsonl")
	if err := os.Symlink(asJSONL, link); err != nil {
		t.Fatal(err)
	}
	dotdot := filepath.Join(claudeConfigDir(t), "projects", "..", "..", filepath.Base(outside), "outside.jsonl")
	for id, path := range map[string]string{"evilpath": secret, "outsidejsonl": asJSONL, "symlink": link, "dotdot": dotdot} {
		seedAgent(t, m, domain.AgentSession{ID: id, Client: "claude-code", Title: id, TranscriptPath: path})
		status, body = getWith(t, srv.URL+"/api/agents/"+id+"/messages", same)
		if status != http.StatusConflict || strings.Contains(body, "root:x") || strings.Contains(body, "kök dışı") || !strings.Contains(body, "Sohbet kaydı okunamadı") {
			t.Errorf("%s: %d %s", id, status, body)
		}
	}
	// Panelden çalıştırılan (takipsiz ama web_run) oturum da okunur.
	seedAgent(t, m, domain.AgentSession{ID: "webrun", Client: "claude-code", Title: "Web", TranscriptPath: transcriptFile(t, 2)})
	if err := m.Store().SetAgentTracking(context.Background(), "webrun", false, time.Now()); err != nil {
		t.Fatal(err)
	}
	if status, _ = getWith(t, srv.URL+"/api/agents/webrun/messages", same); status != http.StatusNotFound {
		t.Errorf("web_run olmayan takipsiz oturum 404: %d", status)
	}
	if err := m.Store().SetAgentWebRun(context.Background(), "webrun", true); err != nil {
		t.Fatal(err)
	}
	if status, _ = getWith(t, srv.URL+"/api/agents/webrun/messages", same); status != http.StatusOK {
		t.Errorf("web_run oturum okunur: %d", status)
	}
}

// last-message: son asistan metninin düz metin özeti; sidechain ve araç satırları atlanır, uzun metin kesilir, dosya yoksa text boş; yetki /messages ile aynı.
func TestLastMessageEndpointReturnsAPlainTextExcerpt(t *testing.T) {
	srv, m := testServer(t)
	ctx := context.Background()
	long := strings.Repeat("uzun cümle ", 60)
	lines := []string{
		`{"type":"user","uuid":"u1","isSidechain":false,"timestamp":"2026-12-09T10:00:00Z","message":{"role":"user","content":"soru"}}`,
		`{"type":"assistant","uuid":"a1","isSidechain":false,"timestamp":"2026-12-09T10:00:01Z","message":{"role":"assistant","content":[{"type":"text","text":"eski cevap"}]}}`,
		fmt.Sprintf(`{"type":"assistant","uuid":"a2","isSidechain":false,"timestamp":"2026-12-09T10:00:02Z","message":{"role":"assistant","content":[{"type":"text","text":"## Özet\n\n**Tamam**, [HOT-1](https://jira/HOT-1) hazır. %s"}]}}`, long),
		`{"type":"assistant","uuid":"a3","isSidechain":true,"timestamp":"2026-12-09T10:00:03Z","message":{"role":"assistant","content":[{"type":"text","text":"alt ajan metni"}]}}`,
		`{"type":"assistant","uuid":"t1","isSidechain":false,"timestamp":"2026-12-09T10:00:04Z","message":{"role":"assistant","content":[{"type":"tool_use","id":"toolu_1","name":"Bash","input":{"command":"ls"}}]}}`,
	}
	path := writeTranscript(t, strings.Join(lines, "\n")+"\n")
	seedAgent(t, m, domain.AgentSession{ID: "tracked", Client: "claude-code", Title: "Takipte", TranscriptPath: path})
	seedAgent(t, m, domain.AgentSession{ID: "empty", Client: "claude-code", Title: "Dosyasız"})
	seedAgent(t, m, domain.AgentSession{ID: "untracked", Client: "claude-code", Title: "Takipsiz", TranscriptPath: path})
	if err := m.Store().SetAgentTracking(ctx, "untracked", false, time.Now()); err != nil {
		t.Fatal(err)
	}
	same := map[string]string{"Origin": srv.URL}
	status, body := getWith(t, srv.URL+"/api/agents/tracked/last-message", same)
	var out struct {
		Text string `json:"text"`
	}
	_ = json.Unmarshal([]byte(body), &out)
	if status != http.StatusOK || !strings.HasPrefix(out.Text, "Özet Tamam, HOT-1 hazır. uzun cümle") || strings.ContainsAny(out.Text, "#*[]") || utf8.RuneCountInString(out.Text) > 221 || !strings.HasSuffix(out.Text, "…") {
		t.Fatalf("özet: %d %q", status, body)
	}
	if strings.Contains(out.Text, "alt ajan") {
		t.Fatalf("sidechain atlanmalı: %q", out.Text)
	}
	// Dosyası olmayan oturum: 200 ve boş metin (balon gizlenir).
	if status, body = getWith(t, srv.URL+"/api/agents/empty/last-message", same); status != http.StatusOK || !strings.Contains(body, `"text":""`) {
		t.Errorf("dosyasız: %d %s", status, body)
	}
	// Panel dışı 403, takipsiz 404, bilinmeyen 404.
	if status, _ = getWith(t, srv.URL+"/api/agents/tracked/last-message", map[string]string{"Origin": "https://evil.example.com"}); status != http.StatusForbidden {
		t.Errorf("cross origin: %d", status)
	}
	if status, _ = getWith(t, srv.URL+"/api/agents/tracked/last-message", map[string]string{"Origin": srv.URL, "X-AgentShell-MCP-Client": "Claude Code"}); status != http.StatusForbidden {
		t.Errorf("mcp: %d", status)
	}
	for _, id := range []string{"untracked", "ghost"} {
		if status, _ = getWith(t, srv.URL+"/api/agents/"+id+"/last-message", same); status != http.StatusNotFound {
			t.Errorf("%s: %d", id, status)
		}
	}
}

func TestTurnsEndpointExplainsOneBlock(t *testing.T) {
	srv, m := testServer(t)
	ctx := context.Background()
	path := writeTranscript(t, `{"type":"user","timestamp":"2026-12-09T10:00:00Z","origin":{"kind":"human"},"message":{"content":"Testi düzelt"}}`+"\n"+
		`{"type":"assistant","timestamp":"2026-12-09T10:05:00Z","message":{"content":[{"type":"text","text":"Düzelttim"}]}}`+"\n")
	outside := filepath.Join(t.TempDir(), "s.jsonl") // izinli kökün dışı
	if err := os.WriteFile(outside, []byte(`{"type":"assistant","timestamp":"2026-12-09T10:05:00Z","message":{"content":[{"type":"text","text":"görünmemeli"}]}}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	seedAgent(t, m, domain.AgentSession{ID: "tracked", Client: "claude-code", TranscriptPath: path})
	seedAgent(t, m, domain.AgentSession{ID: "outside", Client: "claude-code", TranscriptPath: outside})
	seedAgent(t, m, domain.AgentSession{ID: "untracked", Client: "claude-code", TranscriptPath: path})
	if err := m.Store().SetAgentTracking(ctx, "untracked", false, time.Now()); err != nil {
		t.Fatal(err)
	}
	same, span := map[string]string{"Origin": srv.URL}, "/turns?from=2026-12-09T13:01:00.5%2B03:00&to=2026-12-09T10:04:00Z"
	if status, body := getWith(t, srv.URL+"/api/agents/tracked"+span, same); status != http.StatusOK || !strings.Contains(body, `"turns":[{"at":"2026-12-09T10:00:00Z","from":"user","ask":"Testi düzelt","said":"Düzelttim"}],"facts":[]`) {
		t.Errorf("parça: %d %s", status, body)
	}
	if status, body := getWith(t, srv.URL+"/api/agents/outside"+span, same); status != http.StatusOK || !strings.Contains(body, `"turns":[]`) {
		t.Errorf("izinsiz yol: %d %s", status, body)
	}
	if status, _ := getWith(t, srv.URL+"/api/agents/untracked"+span, same); status != http.StatusNotFound {
		t.Errorf("takipsiz: %d", status)
	}
	if status, _ := getWith(t, srv.URL+"/api/agents/tracked"+span, map[string]string{"Origin": "https://evil.example.com"}); status != http.StatusForbidden {
		t.Errorf("başka site: %d", status)
	}
	for _, query := range []string{"", "?from=dün&to=bugün", "?from=2026-12-09T10:00:00Z&to=2026-12-09T09:00:00Z", "?from=2026-12-01T10:00:00Z&to=2026-12-09T09:00:00Z"} {
		if status, _ := getWith(t, srv.URL+"/api/agents/tracked/turns"+query, same); status != http.StatusBadRequest {
			t.Errorf("%q: %d", query, status)
		}
	}
}
