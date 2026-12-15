package pkgcli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeDaemon /api/marketplace/authoring uçlarının sahtesidir: istekleri kaydeder, yanıtları testler belirler.
type fakeDaemon struct {
	srv      *httptest.Server
	mu       sync.Mutex
	requests []recorded
	// handler (yol, gövde) -> (durum, yanıt); nil ise 404.
	handler func(r recorded) (int, string)
}

type recorded struct {
	Method string
	Path   string
	Query  string
	Body   map[string]any
	Header http.Header
	Raw    string
}

func newFakeDaemon(t *testing.T, handler func(r recorded) (int, string)) *fakeDaemon {
	t.Helper()
	d := &fakeDaemon{handler: handler}
	d.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		rec := recorded{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Body: body, Header: r.Header.Clone(), Raw: string(raw)}
		d.mu.Lock()
		d.requests = append(d.requests, rec)
		d.mu.Unlock()
		status, response := d.handler(rec)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, response)
	}))
	t.Cleanup(d.srv.Close)
	return d
}

func (d *fakeDaemon) calls() []recorded {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]recorded(nil), d.requests...)
}

type outcome struct {
	code           int
	stdout, stderr string
}

func (d *fakeDaemon) run(t *testing.T, args ...string) outcome {
	t.Helper()
	return runWith(t, func() (string, error) { return d.srv.URL, nil }, args...)
}

func runWith(t *testing.T, base func() (string, error), args ...string) outcome {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := Run(context.Background(), args, Options{BaseURL: base, Stdout: &stdout, Stderr: &stderr, PollInterval: 5 * time.Millisecond})
	return outcome{code, stdout.String(), stderr.String()}
}

const validJSON = `{"name":"acme/x","version":"0.1.0","digest":"sha256:abc","valid":true,"problems":[],"warnings":["provides \"x\": checks yok"]}`

// ----- argüman ayrıştırma -----

func TestArgumentParsingAcceptsFlagsBeforeAndAfterThePositionalAndRepeatableParams(t *testing.T) {
	d := newFakeDaemon(t, func(r recorded) (int, string) {
		return 200, `{"status":"passed","test_id":"pt_1","checks":[],"readiness":"ready"}`
	})
	for _, args := range [][]string{
		{"test", "acme/x", "--param", "A=1", "--param", "B=iki=eşit"},
		{"test", "--param", "A=1", "acme/x", "--param", "B=iki=eşit"},
		{"test", "--param=A=1", "--param=B=iki=eşit", "acme/x"},
	} {
		if out := d.run(t, args...); out.code != ExitOK {
			t.Fatalf("%v: %+v", args, out)
		}
		last := d.calls()[len(d.calls())-1]
		params, _ := last.Body["parameters"].(map[string]any)
		if last.Body["path"] != "acme/x" || params["A"] != "1" || params["B"] != "iki=eşit" || len(params) != 2 {
			t.Errorf("%v: %+v", args, last.Body)
		}
	}
	// init bayrakları sunucuya aynen gider.
	d2 := newFakeDaemon(t, func(r recorded) (int, string) {
		return 201, `{"path":"/p/acme-y","files":["README.md","agentshell-package.yaml"],"schema_url":"/api/marketplace/schema","next":"package_validate"}`
	})
	if out := d2.run(t, "init", "acme/y", "--kind", "mcp", "--from", "npx -y foo", "--description", "Deneme"); out.code != ExitOK {
		t.Fatalf("%+v", out)
	}
	body := d2.calls()[0].Body
	if body["name"] != "acme/y" || body["kind"] != "mcp" || body["from"] != "npx -y foo" || body["description"] != "Deneme" {
		t.Errorf("%+v", body)
	}
}

func TestUsageErrorsExitWithTwoAndSendNothing(t *testing.T) {
	d := newFakeDaemon(t, func(recorded) (int, string) { return 200, "{}" })
	cases := map[string][]string{
		"komut yok":              {},
		"bilinmeyen komut":       {"yok"},
		"init ad yok":            {"init", "--kind", "app"},
		"init tür yok":           {"init", "acme/x"},
		"init yanlış tür":        {"init", "acme/x", "--kind", "nope"},
		"init fazla argüman":     {"init", "acme/x", "acme/y", "--kind", "app"},
		"validate yol yok":       {"validate"},
		"validate wait negatif":  {"validate", "acme/x", "--wait", "-1"},
		"validate wait büyük":    {"validate", "acme/x", "--wait", "99999"},
		"test yol yok":           {"test"},
		"test param biçimi":      {"test", "acme/x", "--param", "BICIMSIZ"},
		"test bilinmeyen bayrak": {"test", "acme/x", "--yok"},
		"pack yol yok":           {"pack"},
		"test-status kimlik yok": {"test-status"},
		"test-status wait büyük": {"test-status", "pt_1", "--wait", "500"},
	}
	for label, args := range cases {
		if out := d.run(t, args...); out.code != ExitUsage {
			t.Errorf("%s: çıkış kodu 2 beklenir: %+v", label, out)
		}
	}
	if len(d.calls()) != 0 {
		t.Errorf("kullanım hatasında sunucuya istek gitmemeli: %+v", d.calls())
	}
	if out := d.run(t, "help"); out.code != ExitOK || !strings.Contains(out.stderr, "Çıkış kodları") {
		t.Errorf("%+v", out)
	}
}

// ----- her fiil için sahte daemon -----

func TestInitPrintsThePathAndTheNextStepAndPackageProblemsExitOne(t *testing.T) {
	d := newFakeDaemon(t, func(r recorded) (int, string) {
		if r.Body["name"] == "acme/sorunlu" {
			return 201, `{"path":"/p/s","files":["agentshell-package.yaml"],"schema_url":"/api/marketplace/schema","next":"package_validate","problems":[{"path":"compose.yaml: services.a.privileged","message":"privileged kullanılamaz","fix":"anahtarı sil"}]}`
		}
		if r.Body["name"] == "acme/var" {
			return 409, `{"error":"Bu adda yerel paket zaten var"}`
		}
		return 201, `{"path":"/p/acme-y","files":["README.md","agentshell-package.yaml"],"schema_url":"/api/marketplace/schema","next":"package_validate"}`
	})
	out := d.run(t, "init", "acme/y", "--kind", "catalog")
	if out.code != ExitOK || !strings.Contains(out.stdout, "Paket oluşturuldu: /p/acme-y") || !strings.Contains(out.stdout, "agentshell pkg validate acme/y") || !strings.Contains(out.stdout, d.srv.URL+"/api/marketplace/schema") {
		t.Errorf("%+v", out)
	}
	if call := d.calls()[0]; call.Method != http.MethodPost || call.Path != "/api/marketplace/authoring/init" {
		t.Errorf("%+v", call)
	}
	if out = d.run(t, "init", "acme/sorunlu", "--kind", "app"); out.code != ExitProblems || !strings.Contains(out.stdout, "privileged kullanılamaz") || !strings.Contains(out.stdout, "Düzeltme: anahtarı sil") {
		t.Errorf("%+v", out)
	}
	if out = d.run(t, "init", "acme/var", "--kind", "app"); out.code != ExitProblems || !strings.Contains(out.stderr, "Bu adda yerel paket zaten var") {
		t.Errorf("%+v", out)
	}
}

func TestValidatePrintsProblemsWithFixHintsAndDryRunStepsAndMapsExitCodes(t *testing.T) {
	d := newFakeDaemon(t, func(r recorded) (int, string) {
		switch r.Body["path"] {
		case "acme/gecerli":
			if r.Body["dry_run"] == true {
				return 200, `{"name":"acme/x","version":"0.1.0","digest":"sha256:abc","valid":true,"problems":[],"dry_run":{"status":"passed","steps":[{"kind":"mcp_stdio","capability":"x","status":"ok","message":"initialize ve tools/list tamam: 2 araç"}],"tools":[{"name":"list_items"},{"name":"create_item","writes":true}],"warnings":["create_item aracı yazan bir araca benziyor ama tools.writes içinde yok"]}}`
			}
			return 200, validJSON
		case "acme/sorunlu":
			return 200, `{"name":"acme/s","version":"1.0.0","valid":false,"problems":[{"path":"provides[0].command","message":"npx permissions.exec içinde yok","fix":"permissions.exec listesine ekle"}]}`
		case "acme/basarisiz":
			return 200, `{"name":"acme/b","version":"1.0.0","valid":true,"problems":[],"dry_run":{"status":"failed","steps":[{"kind":"compose_config","capability":"a","status":"failed","message":"docker compose config başarısız"}]}}`
		}
		return 403, `{"error":"Yol yerel paket klasörlerinin dışında"}`
	})
	out := d.run(t, "validate", "acme/gecerli")
	if out.code != ExitOK || !strings.Contains(out.stdout, "Statik denetim: sorun yok") || !strings.Contains(out.stdout, "Uyarı: provides") || strings.Contains(out.stdout, "Deneme çalıştırması") {
		t.Errorf("%+v", out)
	}
	out = d.run(t, "validate", "acme/gecerli", "--dry-run")
	if out.code != ExitOK || !strings.Contains(out.stdout, "[ok] mcp_stdio x") || !strings.Contains(out.stdout, "Araçlar: list_items, create_item") || !strings.Contains(out.stdout, "Uyarı: create_item") {
		t.Errorf("%+v", out)
	}
	if last := d.calls()[len(d.calls())-1]; last.Body["dry_run"] != true || last.Path != "/api/marketplace/authoring/validate" {
		t.Errorf("%+v", last)
	}
	if out = d.run(t, "validate", "acme/sorunlu"); out.code != ExitProblems || !strings.Contains(out.stdout, "1 sorun") || !strings.Contains(out.stdout, "Düzeltme: permissions.exec listesine ekle") {
		t.Errorf("%+v", out)
	}
	if out = d.run(t, "validate", "acme/basarisiz", "--dry-run"); out.code != ExitProblems {
		t.Errorf("%+v", out)
	}
	if out = d.run(t, "validate", "/etc/passwd"); out.code != ExitProblems || !strings.Contains(out.stderr, "Yol yerel paket klasörlerinin dışında") {
		t.Errorf("%+v", out)
	}
}

func TestDryRunAndTestWaitingForApprovalExitFourWithTheDashboardLinkAndWaitPollsUntilDecided(t *testing.T) {
	var polls int
	d := newFakeDaemon(t, func(r recorded) (int, string) {
		switch r.Path {
		case "/api/marketplace/authoring/validate":
			if r.Body["path"] == "acme/bekle" {
				polls++
				if polls < 3 {
					return 200, `{"name":"acme/x","version":"0.1.0","valid":true,"problems":[],"dry_run":{"status":"pending_approval","approval_id":"aa_1","link":"/marketplace/authoring/aa_1","steps":[{"kind":"mcp_stdio","capability":"x","status":"pending_approval","message":"Kullanıcı onayı bekleniyor"}]}}`
				}
				return 200, `{"name":"acme/x","version":"0.1.0","valid":true,"problems":[],"dry_run":{"status":"passed","steps":[{"kind":"mcp_stdio","capability":"x","status":"ok","message":"tamam"}]}}`
			}
			return 200, `{"name":"acme/x","version":"0.1.0","valid":true,"problems":[],"dry_run":{"status":"pending_approval","approval_id":"aa_2","link":"/marketplace/authoring/aa_2","steps":[]}}`
		case "/api/marketplace/authoring/test":
			return 200, `{"status":"pending_approval","approval_id":"aa_3","link":"/marketplace/authoring/aa_3","checks":[]}`
		}
		return 404, `{}`
	})
	out := d.run(t, "validate", "acme/x", "--dry-run")
	if out.code != ExitWaitingApproval || !strings.Contains(out.stdout, d.srv.URL+"/marketplace/authoring/aa_2") || !strings.Contains(out.stdout, "hiçbir şey çalışmaz") {
		t.Errorf("--wait yokken çıkış 4 ve bağlantı beklenir: %+v", out)
	}
	before := len(d.calls())
	out = d.run(t, "validate", "acme/bekle", "--dry-run", "--wait", "30")
	if out.code != ExitOK || !strings.Contains(out.stdout, "Deneme çalıştırması: passed") || len(d.calls())-before != 3 {
		t.Errorf("--wait onayı bekleyip yoklamalı: %+v çağrı=%d", out, len(d.calls())-before)
	}
	out = d.run(t, "test", "acme/x")
	if out.code != ExitWaitingApproval || !strings.Contains(out.stdout, d.srv.URL+"/marketplace/authoring/aa_3") {
		t.Errorf("%+v", out)
	}
	// Süre dolarsa (onay hiç gelmedi) yine 4.
	start := time.Now()
	out = d.run(t, "test", "acme/x", "--wait", "1")
	if out.code != ExitWaitingApproval || time.Since(start) < 500*time.Millisecond {
		t.Errorf("süre dolunca çıkış 4: %+v", out)
	}
}

func TestTestFollowsARunningTestToItsResultAndMapsPassedAndFailedExitCodes(t *testing.T) {
	var statusCalls int
	d := newFakeDaemon(t, func(r recorded) (int, string) {
		switch {
		case r.Path == "/api/marketplace/authoring/test" && r.Body["path"] == "acme/gecer":
			return 200, `{"status":"running","test_id":"pt_1","checks":[]}`
		case r.Path == "/api/marketplace/authoring/test" && r.Body["path"] == "acme/surer":
			return 200, `{"status":"running","test_id":"pt_9","checks":[]}`
		case r.Path == "/api/marketplace/authoring/tests/pt_9":
			return 200, `{"status":"running","test_id":"pt_9","checks":[]}`
		case r.Path == "/api/marketplace/authoring/test" && r.Body["path"] == "acme/biter":
			return 200, `{"status":"passed","test_id":"pt_2","readiness":"ready","checks":[{"name":"ready:a","ok":true}]}`
		case r.Path == "/api/marketplace/authoring/test" && r.Body["path"] == "acme/kalir":
			return 200, `{"status":"failed","test_id":"pt_3","readiness":"not_ready","reason":"hazır olma denetimi geçmedi","checks":[{"name":"ready:a","ok":false,"message":"zaman aşımı"}],"logs_tail":"redis: bağlanamadı"}`
		case r.Path == "/api/marketplace/authoring/test" && r.Body["path"] == "acme/gecersiz":
			return 200, `{"status":"invalid","checks":[],"problems":[{"path":"icon","message":"bilinmeyen simge","fix":"simge seç"}]}`
		case r.Path == "/api/marketplace/authoring/tests/pt_1":
			statusCalls++
			if statusCalls < 2 {
				return 200, `{"status":"running","test_id":"pt_1","checks":[]}`
			}
			return 200, `{"status":"passed","test_id":"pt_1","readiness":"ready","project":"as-test-abc123","checks":[{"name":"ready:a","ok":true}]}`
		}
		return 404, `{"error":"deneme kurulumu bulunamadı"}`
	})
	// --wait yokken running: kimlik ve durum komutu yazılır ve çıkış 5 olur (0 yalnız ok ya da geçti demektir).
	if out := d.run(t, "test", "acme/gecer"); out.code != ExitRunning || !strings.Contains(out.stdout, "Deneme sürüyor; sonuç için `agentshell pkg test-status pt_1`") {
		t.Errorf("%+v", out)
	}
	// --wait ile sonuç beklenir.
	out := d.run(t, "test", "acme/gecer", "--wait", "30")
	if out.code != ExitOK || !strings.Contains(out.stdout, "Deneme: GEÇTİ") || !strings.Contains(out.stdout, "[ok] ready:a") {
		t.Errorf("%+v", out)
	}
	if call := d.calls()[len(d.calls())-1]; call.Method != http.MethodGet || !strings.HasPrefix(call.Query, "wait=") {
		t.Errorf("durum ucu wait ile çağrılmalı: %+v", call)
	}
	// --wait süresi dolup deneme hâlâ sürüyorsa da 5 (yalancı yeşil yok); test-status de sürerken 5 verir.
	if out = d.run(t, "test", "acme/surer", "--wait", "1"); out.code != ExitRunning || !strings.Contains(out.stdout, "test-status pt_9") {
		t.Errorf("%+v", out)
	}
	if out = d.run(t, "test-status", "pt_9"); out.code != ExitRunning {
		t.Errorf("%+v", out)
	}
	if out = d.run(t, "test", "acme/biter"); out.code != ExitOK || !strings.Contains(out.stdout, "GEÇTİ") {
		t.Errorf("%+v", out)
	}
	out = d.run(t, "test", "acme/kalir")
	if out.code != ExitProblems || !strings.Contains(out.stdout, "BAŞARISIZ") || !strings.Contains(out.stdout, "Neden: hazır olma denetimi geçmedi") || !strings.Contains(out.stdout, "[BAŞARISIZ] ready:a: zaman aşımı") || !strings.Contains(out.stdout, "redis: bağlanamadı") {
		t.Errorf("%+v", out)
	}
	if out = d.run(t, "test", "acme/gecersiz"); out.code != ExitProblems || !strings.Contains(out.stdout, "statik denetimden geçmedi") || !strings.Contains(out.stdout, "Düzeltme: simge seç") {
		t.Errorf("%+v", out)
	}
	// test-status.
	if out = d.run(t, "test-status", "pt_1", "--wait", "20"); out.code != ExitOK || !strings.Contains(out.stdout, "GEÇTİ") {
		t.Errorf("%+v", out)
	}
	if out = d.run(t, "test-status", "pt_yok"); out.code != ExitProblems || !strings.Contains(out.stderr, "deneme kurulumu bulunamadı") {
		t.Errorf("%+v", out)
	}
}

func TestPackPrintsTheEntryAndExitsOneWhenTheDaemonReportsProblems(t *testing.T) {
	d := newFakeDaemon(t, func(r recorded) (int, string) {
		if r.Body["path"] == "acme/bozuk" {
			return 422, `{"error":"paket geçersiz: önce package_validate sorunlarını düzelt","problems":[{"path":"version","message":"semver olmalı","fix":"version alanını 1.2.0 gibi semver yaz."}]}`
		}
		return 200, `{"name":"acme/x","version":"0.1.0","entry":"- name: acme/x\n  version: 0.1.0\n  path: packages/x\n  digest: sha256:aa\n","folder":"/p/acme-x","digest":"sha256:aa","note":"Ekip deposuna eklemek için ... hiçbir zaman kendisi göndermez."}`
	})
	out := d.run(t, "pack", "acme/x")
	if out.code != ExitOK || !strings.Contains(out.stdout, "- name: acme/x\n  version: 0.1.0\n  path: packages/x") || !strings.Contains(out.stdout, "Kopyalanacak klasör: /p/acme-x") || !strings.Contains(out.stdout, "hiçbir zaman kendisi göndermez") {
		t.Errorf("%+v", out)
	}
	if out = d.run(t, "pack", "acme/bozuk"); out.code != ExitProblems || !strings.Contains(out.stderr, "paket geçersiz") || !strings.Contains(out.stderr, "Düzeltme: version alanını") {
		t.Errorf("%+v", out)
	}
}

// ----- çıkış kodu 3 -----

func TestAnUnreachableDaemonExitsThreeWithTheFixedMessageForEveryVerb(t *testing.T) {
	closed := httptest.NewServer(http.NotFoundHandler())
	address := closed.URL
	closed.Close()
	for _, base := range []func() (string, error){
		func() (string, error) { return address, nil },
		func() (string, error) { return "", errors.New("sunucu bulunamadı") },
	} {
		for _, args := range [][]string{{"init", "acme/x", "--kind", "app"}, {"validate", "acme/x"}, {"test", "acme/x"}, {"pack", "acme/x"}, {"test-status", "pt_1"}} {
			out := runWith(t, base, args...)
			if out.code != ExitUnreachable || strings.TrimSpace(out.stderr) != "AgentShell sunucusu çalışmıyor; `agentshell server` ile başlatın" || out.stdout != "" {
				t.Errorf("%v: %+v", args, out)
			}
		}
	}
}

// ----- --json -----

func TestJSONFlagPrintsTheExactHTTPResponseForEveryVerbAndKeepsExitCodes(t *testing.T) {
	responses := map[string]string{
		"/api/marketplace/authoring/init":     `{"path":"/p/x","files":["a"],"schema_url":"/api/marketplace/schema","next":"package_validate"}`,
		"/api/marketplace/authoring/validate": `{"valid":false,"problems":[{"path":"x","message":"m","fix":"f"}],"ek_alan":1}`,
		"/api/marketplace/authoring/test":     `{"status":"failed","reason":"r","checks":[],"bilinmeyen":{"a":[1,2]}}`,
		"/api/marketplace/authoring/pack":     `{"name":"acme/x","entry":"e","folder":"/f","digest":"sha256:a","note":"n"}`,
		"/api/marketplace/authoring/tests/pt": `{"status":"passed","test_id":"pt","checks":[]}`,
	}
	d := newFakeDaemon(t, func(r recorded) (int, string) {
		if body, ok := responses[r.Path]; ok {
			return 200, body
		}
		return 404, `{}`
	})
	for args, want := range map[string]struct {
		argv []string
		path string
		code int
	}{
		"init":        {[]string{"init", "acme/x", "--kind", "app", "--json"}, "/api/marketplace/authoring/init", ExitOK},
		"validate":    {[]string{"validate", "acme/x", "--json"}, "/api/marketplace/authoring/validate", ExitProblems},
		"test":        {[]string{"test", "acme/x", "--json"}, "/api/marketplace/authoring/test", ExitProblems},
		"pack":        {[]string{"pack", "acme/x", "--json"}, "/api/marketplace/authoring/pack", ExitOK},
		"test-status": {[]string{"test-status", "pt", "--json"}, "/api/marketplace/authoring/tests/pt", ExitOK},
	} {
		out := d.run(t, want.argv...)
		if strings.TrimSpace(out.stdout) != responses[want.path] || out.code != want.code {
			t.Errorf("%s: yanıt olduğu gibi yazılmalı: %+v", args, out)
		}
	}
	// Hata gövdeleri de olduğu gibi yazılır.
	errDaemon := newFakeDaemon(t, func(recorded) (int, string) { return 403, `{"error":"Yol yerel paket klasörlerinin dışında"}` })
	if out := errDaemon.run(t, "validate", "/etc", "--json"); out.code != ExitProblems || strings.TrimSpace(out.stdout) != `{"error":"Yol yerel paket klasörlerinin dışında"}` {
		t.Errorf("%+v", out)
	}
}

// ----- gizli değer reddi -----

func TestSecretParametersAreRefusedOnTheCommandLineBeforeAnythingIsSent(t *testing.T) {
	d := newFakeDaemon(t, func(recorded) (int, string) { return 200, `{"status":"passed","checks":[]}` })
	for _, key := range []string{"DB_PASSWORD", "API_TOKEN", "CLIENT_SECRET", "OPENAI_API_KEY"} {
		out := d.run(t, "test", "acme/x", "--param", key+"=sizdirma-degeri-123")
		if out.code != ExitUsage || !strings.Contains(out.stderr, "Gizli değerler panelden girilir") || strings.Contains(out.stderr+out.stdout, "sizdirma-degeri-123") {
			t.Errorf("%s: %+v", key, out)
		}
	}
	if len(d.calls()) != 0 {
		t.Errorf("gizli değer sunucuya gönderilmemeli: %+v", d.calls())
	}
	// Adı masum ama sunucunun gizli bildirdiği parametre: sunucu reddi de aynı iletiyle çıkış 2.
	server := newFakeDaemon(t, func(recorded) (int, string) {
		return 400, `{"error":"Gizli değerler panelden girilir (ANAHTAR): onay ekranında kullanıcı girer"}`
	})
	if out := server.run(t, "test", "acme/x", "--param", "ANAHTAR=deger"); out.code != ExitUsage || !strings.Contains(out.stderr, "Gizli değerler panelden girilir") {
		t.Errorf("%+v", out)
	}
}

// ----- ajan istemcisi: onay uçları hiç çağrılmaz -----

func TestTheCLIActsAsAnAgentAndNeverCallsAnApproveOrRejectEndpoint(t *testing.T) {
	d := newFakeDaemon(t, func(r recorded) (int, string) {
		switch r.Path {
		case "/api/marketplace/authoring/validate":
			return 200, `{"valid":true,"problems":[],"dry_run":{"status":"pending_approval","approval_id":"aa_1","link":"/marketplace/authoring/aa_1","steps":[]}}`
		case "/api/marketplace/authoring/test":
			return 200, `{"status":"pending_approval","approval_id":"aa_2","link":"/marketplace/authoring/aa_2","checks":[]}`
		}
		return 200, `{"path":"/p","files":[],"schema_url":"/s","next":"n","name":"a","entry":"e","folder":"/f","digest":"d","note":"n","status":"passed","checks":[]}`
	})
	for _, args := range [][]string{
		{"init", "acme/x", "--kind", "app"}, {"validate", "acme/x", "--dry-run", "--wait", "1"}, {"test", "acme/x", "--wait", "1"}, {"pack", "acme/x"}, {"test-status", "pt_1"},
	} {
		d.run(t, args...)
	}
	if len(d.calls()) == 0 {
		t.Fatal("istek beklenir")
	}
	for _, call := range d.calls() {
		if strings.Contains(call.Path, "/approve") || strings.Contains(call.Path, "/reject") || strings.Contains(call.Path, "/approvals") || !strings.HasPrefix(call.Path, "/api/marketplace/authoring/") {
			t.Errorf("beklenmeyen uç: %s %s", call.Method, call.Path)
		}
		if call.Header.Get("X-AgentShell-MCP-Client") != "agentshell pkg" || call.Header.Get("Origin") != "" {
			t.Errorf("ajan istemcisi başlığı beklenir, Origin olmaz: %+v", call.Header)
		}
	}
}

// ----- I1: --wait bağlantıyı hemen yazar -----

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestWaitPrintsTheDashboardLinkImmediatelyAndBeforeTheWaitEnds(t *testing.T) {
	for _, asJSON := range []bool{false, true} {
		release := make(chan struct{})
		var once sync.Once
		d := newFakeDaemon(t, func(r recorded) (int, string) {
			select {
			case <-release:
				return 200, `{"name":"acme/x","version":"0.1.0","valid":true,"problems":[],"dry_run":{"status":"passed","steps":[]}}`
			default:
				return 200, `{"name":"acme/x","version":"0.1.0","valid":true,"problems":[],"dry_run":{"status":"pending_approval","approval_id":"aa_1","link":"/marketplace/authoring/aa_1","steps":[]}}`
			}
		})
		var stdout, stderr lockedBuffer
		args := []string{"validate", "acme/x", "--dry-run", "--wait", "60"}
		if asJSON {
			args = append(args, "--json")
		}
		done := make(chan int, 1)
		go func() {
			done <- Run(context.Background(), args, Options{BaseURL: func() (string, error) { return d.srv.URL, nil }, Stdout: &stdout, Stderr: &stderr, PollInterval: 10 * time.Millisecond})
		}()
		deadline := time.Now().Add(5 * time.Second)
		for !strings.Contains(stdout.String(), "aa_1") && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		select {
		case code := <-done:
			t.Fatalf("bağlantı bekleme bitmeden yazılmalıydı (çıkış %d)", code)
		default:
		}
		first := stdout.String()
		if asJSON {
			if lines := strings.Split(strings.TrimSpace(first), "\n"); len(lines) != 1 || !strings.Contains(lines[0], `"status":"pending_approval"`) || !strings.Contains(lines[0], "/marketplace/authoring/aa_1") {
				t.Errorf("--json: bekleyen yanıt tek satır JSON olarak hemen yazılmalı: %q", first)
			}
		} else if !strings.Contains(first, d.srv.URL+"/marketplace/authoring/aa_1") {
			t.Errorf("bağlantı hemen yazılmalı: %q", first)
		}
		once.Do(func() { close(release) })
		select {
		case code := <-done:
			if code != ExitOK {
				t.Errorf("karar gelince çıkış 0 beklenir: %d %s", code, stderr.String())
			}
		case <-time.After(5 * time.Second):
			t.Fatal("karar sonrası bitmeli")
		}
		final := stdout.String()
		if strings.Count(final, "aa_1") != strings.Count(first, "aa_1") {
			t.Errorf("bağlantı yinelenmemeli: %q", final)
		}
	}
}

func TestWaitExpiryAfterTheLinkWasPrintedExitsFourWithANote(t *testing.T) {
	d := newFakeDaemon(t, func(recorded) (int, string) {
		return 200, `{"status":"pending_approval","approval_id":"aa_3","link":"/marketplace/authoring/aa_3","checks":[]}`
	})
	out := d.run(t, "test", "acme/x", "--wait", "1")
	if out.code != ExitWaitingApproval || strings.Count(out.stdout, "aa_3") != 1 || !strings.Contains(out.stderr, "süre doldu") {
		t.Errorf("%+v", out)
	}
}

// ----- zaman aşımı ve Ctrl-C -----

func TestClientTimeoutExitsThreeWithItsOwnMessageAndInterruptExits130(t *testing.T) {
	slow := newFakeDaemon(t, func(recorded) (int, string) {
		time.Sleep(600 * time.Millisecond)
		return 200, `{}`
	})
	var stdout, stderr bytes.Buffer
	code := Run(context.Background(), []string{"pack", "acme/x"}, Options{BaseURL: func() (string, error) { return slow.srv.URL, nil }, Stdout: &stdout, Stderr: &stderr, Client: &http.Client{Timeout: 150 * time.Millisecond}})
	if code != ExitUnreachable || strings.TrimSpace(stderr.String()) != "Sunucu yanıt vermedi (zaman aşımı)" || strings.Contains(stderr.String(), "çalışmıyor") {
		t.Errorf("zaman aşımı kendi iletisiyle 3: %d %q", code, stderr.String())
	}
	// Ctrl-C: bağlam iptal edilir -> 130 (sunucu çalışmıyor iletisi yok).
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(100 * time.Millisecond)
		cancel()
	}()
	stderr.Reset()
	code = Run(ctx, []string{"pack", "acme/x"}, Options{BaseURL: func() (string, error) { return slow.srv.URL, nil }, Stdout: &stdout, Stderr: &stderr})
	if code != ExitInterrupted || strings.Contains(stderr.String(), "çalışmıyor") {
		t.Errorf("Ctrl-C 130: %d %q", code, stderr.String())
	}
	// Onay beklerken (yoklama uykusunda) Ctrl-C de 130.
	waiting := newFakeDaemon(t, func(recorded) (int, string) {
		return 200, `{"status":"pending_approval","link":"/marketplace/authoring/aa_1","checks":[]}`
	})
	ctx2, cancel2 := context.WithCancel(context.Background())
	go func() {
		time.Sleep(100 * time.Millisecond)
		cancel2()
	}()
	code = Run(ctx2, []string{"test", "acme/x", "--wait", "60"}, Options{BaseURL: func() (string, error) { return waiting.srv.URL, nil }, Stdout: &stdout, Stderr: &stderr, PollInterval: 20 * time.Millisecond})
	if code != ExitInterrupted {
		t.Errorf("%d", code)
	}
}
