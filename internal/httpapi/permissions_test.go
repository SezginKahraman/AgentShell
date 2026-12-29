package httpapi

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/events"
	runtimepkg "github.com/agentshell/agentshell/internal/runtime"
	"github.com/agentshell/agentshell/internal/store"
)

// testBrowser panelin tarayıcıdaki imzasını taklit eder.
type testBrowser struct {
	key *ecdsa.PrivateKey
	pub string
}

func newTestBrowser(t *testing.T) testBrowser {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	return testBrowser{key, base64.StdEncoding.EncodeToString(raw)}
}

func (b testBrowser) headers(t *testing.T, srv *httptest.Server, path, body string) map[string]string {
	sum := sha256.Sum256([]byte(path + "\n" + body))
	r, s, err := ecdsa.Sign(rand.Reader, b.key, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return map[string]string{"Origin": srv.URL, browserKeyHeader: b.pub, browserSignatureHeader: base64.StdEncoding.EncodeToString(sig)}
}

func TestPermissionIsGivenFromThePanelOnlyByATrustedBrowser(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	var yes atomic.Bool
	m := runtimepkg.NewManager(st, events.New(), runtimepkg.Config{DataDir: dir, StopGrace: 100 * time.Millisecond, PollInterval: time.Hour, Confirm: func(context.Context, string) bool { return yes.Load() }})
	srv := httptest.NewServer(New(m, nil))
	t.Cleanup(func() { srv.Close(); m.Close(); st.Close() })
	hook := func(body string) string {
		resp, hookErr := http.Post(srv.URL+"/api/agent-events/claude-code", "application/json", strings.NewReader(body))
		if hookErr != nil {
			t.Error(hookErr)
			return ""
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return string(raw)
	}
	hook(`{"session_id":"s1","hook_event_name":"UserPromptSubmit","prompt":"/agentshell:track","cwd":"/p"}`)
	waiting := func(n int) []runtimepkg.PermissionAsk {
		for range 200 {
			members, listErr := m.LoungeMembers(context.Background())
			if listErr != nil {
				t.Fatal(listErr)
			}
			if len(members) == 1 && members[0].Approval != nil && len(members[0].Approval.Requests) == n {
				return members[0].Approval.Requests
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("%d izin isteği gelmedi", n)
		return nil
	}
	ask := func(command string) <-chan string {
		out := make(chan string, 1)
		go func() {
			out <- hook(fmt.Sprintf(`{"session_id":"s1","hook_event_name":"PermissionRequest","tool_name":"Bash","tool_input":{"command":%q,"description":"dener"}}`, command))
		}()
		return out
	}
	waitState := func() {
		hook(`{"session_id":"s1","hook_event_name":"Notification","notification_type":"permission_prompt","message":"izin"}`)
	}
	first := ask("touch a")
	waitState()
	got := waiting(1)[0]
	if got.Text != "touch a" || got.Note != "dener" || got.Tool != "Bash" {
		t.Fatalf("istek = %+v", got)
	}
	// Mac uygulamasının izin adası yalnız bekleyenleri okur; panel olmayan komut metnini burada da görmez.
	if _, body := panelDo(t, srv, http.MethodGet, "/api/lounge?only=approvals", nil, nil); !strings.Contains(string(body), got.ID) || strings.Contains(string(body), "messages") {
		t.Fatalf("bekleyen izinler = %s", body)
	}
	if resp, getErr := http.Get(srv.URL + "/api/lounge?only=approvals"); getErr != nil {
		t.Fatal(getErr)
	} else if raw, _ := io.ReadAll(resp.Body); resp.Body.Close() != nil || strings.Contains(string(raw), "touch a") {
		t.Fatalf("izin metni panel dışına çıktı: %s", raw)
	}
	path, body := "/api/permissions/"+got.ID, `{"allow":true}`
	do := func(path, body string, headers map[string]string) int {
		code, _ := panelDo(t, srv, http.MethodPost, path, json.RawMessage(body), headers)
		return code
	}
	// panelDo gövdeye satır sonu ekler; imza da onu kapsar.
	browser := newTestBrowser(t)
	signed := func(path, body string) map[string]string { return browser.headers(t, srv, path, body+"\n") }
	if code := do(path, body, nil); code != http.StatusUnauthorized {
		t.Fatalf("imzasız panel isteği = %d", code)
	}
	if code := do(path, body, signed(path, body)); code != http.StatusUnauthorized {
		t.Fatalf("tanıtılmamış tarayıcı = %d", code)
	}
	trust := fmt.Sprintf(`{"key":%q}`, browser.pub)
	if code := do("/api/permissions/browser", trust, nil); code != http.StatusForbidden {
		t.Fatalf("Hayır denince = %d", code)
	}
	yes.Store(true)
	if code := do("/api/permissions/browser", trust, nil); code != http.StatusNoContent {
		t.Fatalf("Evet denince = %d", code)
	}
	if code := do(path, body, signed(path, `{"allow":false}`)); code != http.StatusUnauthorized {
		t.Fatalf("başka gövdenin imzası = %d", code)
	}
	if code := do(path, body, signed(path, body)); code != http.StatusNoContent {
		t.Fatalf("izin = %d", code)
	}
	if out := <-first; !strings.Contains(out, `"behavior":"allow"`) || !strings.Contains(out, `"hookEventName":"PermissionRequest"`) {
		t.Fatalf("kanca yanıtı = %s", out)
	}
	if code := do(path, body, signed(path, body)); code != http.StatusGone {
		t.Fatalf("aynı izin ikinci kez = %d", code)
	}
	// İki istek birlikte bekler: biri pencerede cevaplanınca öteki kalır, panelden reddedilir.
	second, third := ask("touch b"), ask("touch c")
	waitState()
	waiting(2)
	hook(`{"session_id":"s1","hook_event_name":"PostToolUse","tool_name":"Bash","tool_use_id":"t1","tool_input":{"description":"dener","command":"touch b"},"tool_response":{}}`)
	if out := strings.TrimSpace(<-second); out != "{}" {
		t.Fatalf("pencerede cevaplanan isteğin kancası = %q", out)
	}
	left := waiting(1)[0]
	if left.Text != "touch c" {
		t.Fatalf("kalan = %+v", left)
	}
	path, body = "/api/permissions/"+left.ID, `{"allow":false}`
	if code := do(path, body, signed(path, body)); code != http.StatusNoContent {
		t.Fatalf("red = %d", code)
	}
	if out := <-third; !strings.Contains(out, `"behavior":"deny"`) {
		t.Fatalf("red yanıtı = %s", out)
	}
	// Maskelenen isteğin tam metnini yalnız tanınan tarayıcı okur; izni de panelden verilir.
	masked := ask("echo authorization:; rm -rf build")
	waitState()
	secret := waiting(1)[0]
	if secret.Hidden == "" || strings.Contains(secret.Text, "rm -rf") {
		t.Fatalf("maskelenen istek = %+v", secret)
	}
	textPath := "/api/permissions/" + secret.ID + "/text"
	if code := do(textPath, `{}`, nil); code != http.StatusUnauthorized {
		t.Fatalf("imzasız tam metin = %d", code)
	}
	if code, raw := panelDo(t, srv, http.MethodPost, textPath, json.RawMessage(`{}`), signed(textPath, `{}`)); code != http.StatusOK || !strings.Contains(string(raw), "echo authorization:; rm -rf build") {
		t.Fatalf("tam metin = %d %s", code, raw)
	}
	path, body = "/api/permissions/"+secret.ID, `{"allow":true}`
	if code := do(path, body, signed(path, body)); code != http.StatusNoContent {
		t.Fatalf("maskelenen isteğe izin = %d", code)
	}
	if out := <-masked; !strings.Contains(out, `"behavior":"allow"`) {
		t.Fatalf("maskelenen isteğin kancası = %s", out)
	}
	if code := do(textPath, `{}`, signed(textPath, `{}`)); code != http.StatusGone {
		t.Fatalf("kapanan isteğin metni = %d", code)
	}
	// Tur biterse bekleyen kanca da biter.
	fourth := ask("touch d")
	waitState()
	waiting(1)
	hook(`{"session_id":"s1","hook_event_name":"Stop"}`)
	if out := strings.TrimSpace(<-fourth); out != "{}" {
		t.Fatalf("tur bitince = %q", out)
	}
}

// deniedServer takipteki s1 sohbetiyle bir sunucu ve ona kanca yollayan işlevi döner.
func deniedServer(t *testing.T) (*runtimepkg.Manager, func(string) string) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	m := runtimepkg.NewManager(st, events.New(), runtimepkg.Config{DataDir: dir, StopGrace: 100 * time.Millisecond, PollInterval: time.Hour})
	srv := httptest.NewServer(New(m, nil))
	t.Cleanup(func() { srv.Close(); m.Close(); st.Close() })
	hook := func(body string) string {
		resp, hookErr := http.Post(srv.URL+"/api/agent-events/claude-code", "application/json", strings.NewReader(body))
		if hookErr != nil {
			t.Error(hookErr)
			return ""
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return string(raw)
	}
	hook(`{"session_id":"s1","hook_event_name":"UserPromptSubmit","prompt":"/agentshell:track","cwd":"/p"}`)
	return m, hook
}

func toolHook(event, command, extra string) string {
	return fmt.Sprintf(`{"session_id":"s1","hook_event_name":%q,"cwd":"/p","permission_mode":"auto","tool_name":"Bash","tool_input":{"command":%q,"description":"d%d"}%s}`, event, command, time.Now().UnixNano(), extra)
}

func TestACallStoppedByTheAutomaticCheckIsAskedOnce(t *testing.T) {
	m, hook := deniedServer(t)
	const push = "git push origin stage"
	denied := func(command, reason string) string {
		return hook(toolHook("PermissionDenied", command, fmt.Sprintf(`,"reason":%q`, reason)))
	}
	if out := hook(toolHook("PreToolUse", push, "")); out != "" {
		t.Fatalf("durdurulmamış çağrı = %s", out)
	}
	// Denetimin kendisini ilgilendiren ret panelden açılmaz.
	for _, reason := range []string{"[Undermining Oversight]", "[Unauthorized Access]", "[Data Exfiltration]", "Classifier unavailable", ""} {
		if out := denied(push, reason); out != "" {
			t.Fatalf("%q = %s", reason, out)
		}
	}
	if out := hook(toolHook("PreToolUse", push, "")); out != "" {
		t.Fatalf("açılamayan ret soruldu: %s", out)
	}
	if out := denied(push, "[Destructive or Unwanted Actions]"); !strings.Contains(out, `"retry":true`) || !strings.Contains(out, `"hookEventName":"PermissionDenied"`) {
		t.Fatalf("ret yanıtı = %s", out)
	}
	if out := hook(toolHook("PreToolUse", push+" --force", "")); out != "" {
		t.Fatalf("başka komut soruldu: %s", out)
	}
	if out := hook(strings.Replace(toolHook("PreToolUse", push, ""), `"auto"`, `"default"`, 1)); out != "" {
		t.Fatalf("otomatik kipin dışında soruldu: %s", out)
	}
	// Açıklaması değişse de çalışacak komut aynıdır.
	if out := hook(toolHook("PreToolUse", push, "")); !strings.Contains(out, `"permissionDecision":"ask"`) {
		t.Fatalf("yeniden deneme = %s", out)
	}
	if out := hook(toolHook("PreToolUse", push, "")); out != "" {
		t.Fatalf("aynı ret ikinci kez soruldu: %s", out)
	}
	done := make(chan string, 1)
	request := toolHook("PermissionRequest", push, "")
	go func() { done <- hook(request) }()
	if got := waitForAsk(t, m); !got.Stopped || got.Text != push || got.Dir != "/p" || got.Helper {
		t.Fatalf("istek = %+v", got)
	}
	// Cevaplanan çağrı aynı turda yeniden sorulmaz; izinle çalışan çağrı unutulur, sonraki reddi yine sorulur.
	if out := denied(push, "[Destructive or Unwanted Actions]"); out != "" {
		t.Fatalf("cevaplanan çağrı yeniden denetildi: %s", out)
	}
	hook(strings.Replace(request, "PermissionRequest", "PostToolUse", 1))
	<-done
	if out := denied(push, "[Destructive or Unwanted Actions]"); !strings.Contains(out, "retry") {
		t.Fatalf("çalışmış çağrının yeni reddi = %s", out)
	}
	if out := hook(strings.Replace(toolHook("PreToolUse", push, ""), `"cwd":"/p"`, `"cwd":"/baska"`, 1)); out != "" {
		t.Fatalf("başka klasörde soruldu: %s", out)
	}
	hook(`{"session_id":"s1","hook_event_name":"Stop"}`)
	// Tur bitince ret unutulur.
	denied(push, "[Destructive or Unwanted Actions]")
	hook(`{"session_id":"s1","hook_event_name":"Stop"}`)
	if out := hook(toolHook("PreToolUse", push, "")); out != "" {
		t.Fatalf("eski turun reddi soruldu: %s", out)
	}
}

func waitForAsk(t *testing.T, m *runtimepkg.Manager) runtimepkg.PermissionAsk {
	t.Helper()
	for range 200 {
		members, err := m.LoungeMembers(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if len(members) == 1 && members[0].Approval != nil && len(members[0].Approval.Requests) == 1 {
			if members[0].State != "needs_approval" {
				t.Fatalf("durum = %s", members[0].State)
			}
			return members[0].Approval.Requests[0]
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("izin isteği gelmedi")
	return runtimepkg.PermissionAsk{}
}

func TestTheQuestionOfABackgroundSubagentOutlivesTheMainTurn(t *testing.T) {
	m, hook := deniedServer(t)
	done := make(chan string, 1)
	go func() { done <- hook(toolHook("PermissionRequest", "go test ./...", `,"agent_id":"a1"`)) }()
	if got := waitForAsk(t, m); got.Stopped || !got.Helper {
		t.Fatalf("istek = %+v", got)
	}
	hook(`{"session_id":"s1","hook_event_name":"Stop"}`)
	hook(`{"session_id":"s1","hook_event_name":"UserPromptSubmit","prompt":"devam"}`)
	hook(`{"session_id":"s1","hook_event_name":"SessionStart","source":"compact"}`)
	hook(`{"session_id":"s1","hook_event_name":"Stop"}`)
	waitForAsk(t, m)
	hook(`{"session_id":"s1","hook_event_name":"SessionEnd"}`)
	if out := strings.TrimSpace(<-done); out != "{}" {
		t.Fatalf("sohbet kapanınca = %s", out)
	}
}
