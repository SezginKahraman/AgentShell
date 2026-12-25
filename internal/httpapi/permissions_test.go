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
	// Maskelenen metin görülmeden onaylanamaz.
	masked := ask("echo authorization:; rm -rf build")
	waitState()
	if secret := waiting(1)[0]; secret.Hidden == "" {
		t.Fatalf("maskelenen istek onaylanabilir: %+v", secret)
	} else {
		path, body = "/api/permissions/"+secret.ID, `{"allow":true}`
		if code := do(path, body, signed(path, body)); code != http.StatusGone {
			t.Fatalf("görülmeyene izin = %d", code)
		}
	}
	hook(`{"session_id":"s1","hook_event_name":"Stop"}`)
	<-masked
	// Tur biterse bekleyen kanca da biter.
	fourth := ask("touch d")
	waitState()
	waiting(1)
	hook(`{"session_id":"s1","hook_event_name":"Stop"}`)
	if out := strings.TrimSpace(<-fourth); out != "{}" {
		t.Fatalf("tur bitince = %q", out)
	}
}
