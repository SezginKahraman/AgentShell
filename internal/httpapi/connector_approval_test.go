package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/connectors"
	"github.com/agentshell/agentshell/internal/domain"
)

func approvalManifest(binary string) string {
	return fmt.Sprintf(`apiVersion: agentshell.dev/v1
kind: Package
name: acme/writer
version: 1.0.0
title: Yazar
parameters:
  - name: TOKEN
    type: secret
permissions:
  exec: [%q]
provides:
  - type: mcp
    id: writer
    transport: stdio
    command: %q
    env:
      AGENTSHELL_FAKE_MCP: stdio
      FAKE_TOKEN: "${TOKEN}"
      AGENTSHELL_FAKE_EXPECT: "FAKE_TOKEN=%s"
    tools:
      allow: ["echo", "add", "add_calls", "any", "peek"]
      writes: [add]
    checks:
      - tool: peek
        expect: ok
`, binary, binary, sha256hex(connectorSecret))
}

type approvalEnv struct {
	*connectorEnv
	agent map[string]string
}

func newApprovalEnv(t *testing.T) *approvalEnv {
	t.Helper()
	e := newConnectorEnv(t)
	binary, _ := os.Executable()
	e.writePackage("writer", approvalManifest(binary))
	if _, status, reason := e.install("acme/writer", map[string]string{"TOKEN": connectorSecret}); status != "ready" {
		t.Fatalf("%s %s", status, reason)
	}
	e.waitConnector("writer", "ready")
	return &approvalEnv{connectorEnv: e, agent: map[string]string{"X-AgentShell-MCP-Client": "Claude Code", "X-AgentShell-Bridge": "bridge-1"}}
}

type toolResult struct {
	Content []struct {
		Text string `json:"text"`
	} `json:"content"`
	IsError bool `json:"isError"`
}

func (r toolResult) text() string {
	if len(r.Content) == 0 {
		return ""
	}
	return r.Content[0].Text
}

// asyncCall bir çağrıyı arka planda başlatır (onay beklerken engellenir) ve sonucu bir kanaldan verir.
func (e *approvalEnv) asyncCall(headers map[string]string, tool string, args map[string]any) <-chan toolResult {
	out := make(chan toolResult, 1)
	go func() {
		payload, _ := json.Marshal(map[string]any{"tool": tool, "arguments": args})
		code, body := sendReq(e.t, http.MethodPost, e.srv.URL+"/api/connectors/call", string(payload), headers)
		var result toolResult
		_ = json.Unmarshal([]byte(body), &result)
		if code != http.StatusOK {
			result = toolResult{IsError: true, Content: []struct {
				Text string `json:"text"`
			}{{Text: fmt.Sprintf("HTTP %d %s", code, body)}}}
		}
		out <- result
	}()
	return out
}

func (e *approvalEnv) pending(headers map[string]string) []connectors.Approval {
	_, body := e.call(http.MethodGet, "/api/connector-approvals?status=pending", "", headers)
	var resp struct {
		Approvals []connectors.Approval `json:"approvals"`
	}
	_ = json.Unmarshal([]byte(body), &resp)
	return resp.Approvals
}

func (e *approvalEnv) waitPending(n int) []connectors.Approval {
	e.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if got := e.pending(e.dashboard()); len(got) == n {
			return got
		}
		time.Sleep(20 * time.Millisecond)
	}
	e.t.Fatalf("%d bekleyen onay beklendi", n)
	return nil
}

func (e *approvalEnv) addCalls() string {
	payload, _ := json.Marshal(map[string]any{"tool": "writer__add_calls"})
	_, body := e.call(http.MethodPost, "/api/connectors/call", string(payload), e.agent)
	var result toolResult
	_ = json.Unmarshal([]byte(body), &result)
	return result.text()
}

func (e *approvalEnv) connectorID() string {
	rec, ok := e.server.connectorRecord(context.Background(), "writer")
	if !ok {
		e.t.Fatal("bağlayıcı kaydı yok")
	}
	return rec.ID
}

func (e *approvalEnv) calls() []domain.ConnectorCall {
	rows, _ := e.st.ConnectorCalls(context.Background(), e.connectorID(), 200, 0)
	return rows
}

// approve bekleyen onayı panel olarak, onaydaki gerçek argüman özetiyle onaylar.
func (e *approvalEnv) approve(ap connectors.Approval) (int, string) {
	return e.call(http.MethodPost, "/api/connector-approvals/"+ap.ID+"/approve", fmt.Sprintf(`{"args_digest":%q}`, ap.ArgsDigest), e.dashboard())
}

func (e *approvalEnv) lastCall() domain.ConnectorCall {
	rows := e.calls()
	if len(rows) == 0 {
		e.t.Fatal("çağrı kaydı yok")
	}
	return rows[0]
}

func TestApprovedWriteRunsOnceAndShowsScrubbedArgumentsToTheUser(t *testing.T) {
	e := newApprovalEnv(t)
	result := e.asyncCall(e.agent, "writer__add", map[string]any{"a": 2, "b": 3})
	pending := e.waitPending(1)
	if pending[0].Alias != "writer" || pending[0].Tool != "writer__add" || pending[0].Caller != "ajan:Claude Code" || !strings.Contains(pending[0].Args, `"a":2`) {
		t.Fatalf("%+v", pending[0])
	}
	// Ajan yalnız kendi bekleyen onayını görür; başka bir istemci görmez.
	if own := e.pending(e.agent); len(own) != 1 {
		t.Errorf("ajan kendi onayını görmeli: %d", len(own))
	}
	// "Kendi" = kendi köprüsü: aynı istemci adı bile başka köprünün onayını görmez; köprü kimliği olmayan hiçbirini görmez.
	if other := e.pending(map[string]string{"X-AgentShell-MCP-Client": "Claude Code", "X-AgentShell-Bridge": "bridge-2"}); len(other) != 0 {
		t.Errorf("aynı istemci adlı başka köprü görmemeli: %d", len(other))
	}
	if anon := e.pending(map[string]string{"X-AgentShell-MCP-Client": "Claude Code"}); len(anon) != 0 {
		t.Errorf("köprü kimliksiz çağıran hiçbirini görmemeli: %d", len(anon))
	}
	if got := e.addCalls(); got != "0" {
		t.Fatalf("onaydan önce çağrı bağlayıcıya ulaşmamalı: %s", got)
	}
	// Ajan onaylayamaz; panel onaylar.
	if code, _ := e.call(http.MethodPost, "/api/connector-approvals/"+pending[0].ID+"/approve", fmt.Sprintf(`{"args_digest":%q}`, pending[0].ArgsDigest), e.agent); code != http.StatusForbidden {
		t.Errorf("ajan onaylayamaz: %d", code)
	}
	if code, body := e.approve(pending[0]); code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	select {
	case got := <-result:
		if got.IsError || got.text() != "5" {
			t.Fatalf("%+v", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("onaydan sonra çağrı tamamlanmalı")
	}
	if got := e.addCalls(); got != "1" {
		t.Errorf("onaylı yazma tam bir kez çalışmalı: %s", got)
	}
	if row := e.calls()[1]; row.Status != "ok" || row.Tool != "writer__add" || row.RealTool != "add" || row.Caller != "ajan:Claude Code" || row.IsError || row.ResultBytes == 0 {
		t.Errorf("%+v", row)
	}
	if code, _ := e.approve(pending[0]); code != http.StatusNotFound {
		t.Errorf("çözülmüş onay yeniden çözülemez: %d", code)
	}
}

func TestDeniedWriteNeverReachesTheConnectorAndNonWritesNeverAsk(t *testing.T) {
	e := newApprovalEnv(t)
	result := e.asyncCall(e.agent, "writer__add", map[string]any{"a": 1, "b": 1})
	pending := e.waitPending(1)
	if code, _ := e.call(http.MethodPost, "/api/connector-approvals/"+pending[0].ID+"/deny", "", e.agent); code != http.StatusForbidden {
		t.Errorf("ajan reddedemez: %d", code)
	}
	if code, _ := e.call(http.MethodPost, "/api/connector-approvals/"+pending[0].ID+"/deny", "", e.dashboard()); code != http.StatusOK {
		t.Fatalf("%d", code)
	}
	got := <-result
	if !got.IsError || got.text() != "Kullanıcı bu çağrıyı reddetti" {
		t.Fatalf("%+v", got)
	}
	if e.addCalls() != "0" {
		t.Error("reddedilen çağrı bağlayıcıya ulaşmamalı")
	}
	if row := e.calls()[1]; row.Status != "denied" {
		t.Errorf("%+v", row)
	}
	// Yazmayan araç hiç onay istemez.
	payload, _ := json.Marshal(map[string]any{"tool": "writer__echo", "arguments": map[string]any{"text": "serbest"}})
	code, body := e.call(http.MethodPost, "/api/connectors/call", string(payload), e.agent)
	if code != http.StatusOK || !strings.Contains(body, "serbest") || len(e.pending(e.dashboard())) != 0 {
		t.Errorf("%d %s", code, body)
	}
}

func TestExpiredApprovalNeverReachesTheConnector(t *testing.T) {
	e := newApprovalEnv(t)
	e.server.approvals = connectors.NewApprovals(300*time.Millisecond, nil)
	got := <-e.asyncCall(e.agent, "writer__add", map[string]any{"a": 1, "b": 1})
	if !got.IsError || got.text() != "Onay zaman aşımına uğradı (120 sn); kullanıcı panelden onaylamadı" {
		t.Fatalf("%+v", got)
	}
	if e.addCalls() != "0" {
		t.Error("süresi dolan çağrı bağlayıcıya ulaşmamalı")
	}
	if row := e.calls()[1]; row.Status != "approval_timeout" {
		t.Errorf("%+v", row)
	}
	if len(e.pending(e.dashboard())) != 0 {
		t.Error("süresi dolan onay bekleyenlerden düşmeli")
	}
}

func TestWriteApprovalSettingIsDashboardOnlyAndOffMeansNoQuestions(t *testing.T) {
	e := newApprovalEnv(t)
	_, body := e.call(http.MethodGet, "/api/connectors", "", e.agent)
	if !strings.Contains(body, `"write_approval":true`) || !strings.Contains(body, `"has_writes":true`) {
		t.Fatalf("manifest writes bildirdiği için varsayılan açık olmalı: %s", body)
	}
	if code, _ := e.call(http.MethodPut, "/api/connectors/writer/settings", `{"write_approval":false}`, e.agent); code != http.StatusForbidden {
		t.Errorf("ajan ayarı değiştiremez: %d", code)
	}
	if code, body := e.call(http.MethodPut, "/api/connectors/writer/settings", `{"write_approval":false}`, e.dashboard()); code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	if code, _ := e.call(http.MethodPut, "/api/connectors/yok/settings", `{"write_approval":false}`, e.dashboard()); code != http.StatusNotFound {
		t.Errorf("%d", code)
	}
	got := <-e.asyncCall(e.agent, "writer__add", map[string]any{"a": 4, "b": 4})
	if got.IsError || got.text() != "8" {
		t.Fatalf("onay kapalıyken yazma sormadan çalışmalı: %+v", got)
	}
	if len(e.pending(e.dashboard())) != 0 {
		t.Error("onay açılmamalı")
	}
	_, body = e.call(http.MethodGet, "/api/connectors", "", e.agent)
	if !strings.Contains(body, `"write_approval":false`) {
		t.Errorf("%s", body)
	}
	// Ayar yeniden açılınca tekrar sorar.
	e.call(http.MethodPut, "/api/connectors/writer/settings", `{"write_approval":true}`, e.dashboard())
	again := e.asyncCall(e.agent, "writer__add", map[string]any{"a": 1, "b": 2})
	ap := e.waitPending(1)
	e.call(http.MethodPost, "/api/connector-approvals/"+ap[0].ID+"/deny", "", e.dashboard())
	<-again
}

func TestArgumentSummaryIsScrubbedInTheRowAndTheAPIButTheConnectorGetsTheRealArguments(t *testing.T) {
	e := newApprovalEnv(t)
	deep := any("dip-değer")
	for i := 0; i < 20; i++ {
		deep = map[string]any{"k": deep}
	}
	args := map[string]any{
		"note":          "önek-" + connectorSecret + "-sonek",
		"nested":        map[string]any{"list": []any{connectorSecret, "temiz"}},
		"Authorization": "Bearer kullanici-tokeni",
		"api_key":       "anahtar-123456",
		"big":           strings.Repeat("x", 10<<10),
		"deep":          deep,
		"pin":           12345,
	}
	got := <-e.asyncCall(e.agent, "writer__any", args)
	if got.IsError {
		t.Fatalf("%+v", got)
	}
	real, _ := json.Marshal(args)
	roundTrip := map[string]any{}
	_ = json.Unmarshal(real, &roundTrip)
	canonical, _ := json.Marshal(roundTrip)
	sum := sha256.Sum256(canonical)
	if got.text() != hex.EncodeToString(sum[:]) {
		t.Fatalf("bağlayıcı GERÇEK argümanları almalı (özet uyuşmuyor): %s", got.text())
	}
	row := e.lastCall()
	for _, forbidden := range []string{connectorSecret, "kullanici-tokeni", "anahtar-123456", strings.Repeat("x", 300)} {
		if strings.Contains(row.Args, forbidden) {
			t.Errorf("kayıtlı özette %.20q olmamalı: %s", forbidden, row.Args)
		}
	}
	if !strings.Contains(row.Args, `"Authorization":"••• (hassas alan)"`) || !strings.Contains(row.Args, `"api_key":"••• (hassas alan)"`) || !strings.Contains(row.Args, "[derinlik sınırı]") || !strings.Contains(row.Args, "(kesildi)") {
		t.Errorf("%s", row.Args)
	}
	if len(row.Args) > 2<<10 {
		t.Errorf("özet 2 KiB'ı aşmamalı: %d", len(row.Args))
	}
	_, body := e.call(http.MethodGet, "/api/connectors/writer/calls", "", e.agent)
	if strings.Contains(body, connectorSecret) || strings.Contains(body, "kullanici-tokeni") || !strings.Contains(body, "•••") {
		t.Errorf("API yanıtı da maskeli olmalı: %.400s", body)
	}
}

func TestScrubSummaryRules(t *testing.T) {
	secret := "sir-deger-1234"
	b64 := base64.StdEncoding.EncodeToString([]byte(secret))
	got := scrubSummary(map[string]any{
		"a": "x " + secret + " y", "Cookie": "id=1", "passwd": "p", "ok": "temiz", "api-key": "k", "user_token": "t", "MY_SECRET": "s",
		"b64": "veri:" + b64, "hexed": hex.EncodeToString([]byte(secret)), secret: "anahtar-olarak", "pin": json.Number("98765432"),
		// Hassas görünse de işlev belirleyen alanlar okunur kalır:
		"session_id": "s-77", "max_tokens": 50, "secret_name": "prod-db", "cookie_policy": "strict", "tokenizer": "bpe",
	}, []string{secret, "98765432"}, 4321)
	for _, forbidden := range []string{secret, "id=1", "98765432", b64, hex.EncodeToString([]byte(secret)), `"k"`, `"t"`} {
		if strings.Contains(got, forbidden) {
			t.Errorf("%q özette kalmamalı: %s", forbidden, got)
		}
	}
	for _, visible := range []string{`"ok":"temiz"`, `"a":"x ••• y"`, `"session_id":"s-77"`, `"max_tokens":50`, `"secret_name":"prod-db"`, `"cookie_policy":"strict"`, `"tokenizer":"bpe"`, `"api-key":"••• (hassas alan)"`, `"user_token":"••• (hassas alan)"`, `"MY_SECRET":"••• (hassas alan)"`, `"Cookie":"••• (hassas alan)"`, `"arg_bytes":4321`, `"hidden_fields":`, `"truncated_strings":0`} {
		if !strings.Contains(got, visible) {
			t.Errorf("özette %q olmalı: %s", visible, got)
		}
	}
	// Genişletilmiş anahtar kuralı özet düzeyinde de işler: rakamlı, çoğul, sarmalayıcılı ve bitişik adlar gizlenir; sayaç ve ad alanları okunur kalır.
	extended := scrubSummary(map[string]any{
		"XAPIKey": "v1", "token2": "v2", "apiKeys": "v3", "passwordHash": "v4", "authorizationHeader": "v5", "accesstoken": "v6", "jwt": "v7", "pwd": "v8",
		"maxtokens": 10, "tokencount": 3, "secretname": "db", "issue_key": "A-1", "publicKey": "pub",
	}, nil, 100)
	for _, forbidden := range []string{`"v1"`, `"v2"`, `"v3"`, `"v4"`, `"v5"`, `"v6"`, `"v7"`, `"v8"`} {
		if strings.Contains(extended, forbidden) {
			t.Errorf("%s özette kalmamalı: %s", forbidden, extended)
		}
	}
	for _, visible := range []string{`"maxtokens":10`, `"tokencount":3`, `"secretname":"db"`, `"issue_key":"A-1"`, `"publicKey":"pub"`, `"hidden_fields":8`} {
		if !strings.Contains(extended, visible) {
			t.Errorf("özette %q olmalı: %s", visible, extended)
		}
	}
	// 4 bayttan kısa gizli değer maskelenmez (ve biçimleri de üretilmez).
	if out := scrubSummary(map[string]any{"v": "abc ve ayrıca YWJj"}, []string{"abc"}, 1); !strings.Contains(out, "abc ve ayrıca YWJj") {
		t.Errorf("kısa gizli maskelenmemeli: %s", out)
	}
	// 2 KiB sınırı: çok sayıda anahtar özeti keser ve işaretler.
	many := map[string]any{}
	for i := 0; i < 200; i++ {
		many[fmt.Sprintf("alan%03d", i)] = strings.Repeat("v", 50)
	}
	if out := scrubSummary(many, nil, 99999); len(out) > 2<<10 || !strings.Contains(out, `"truncated":true`) || !strings.Contains(out, `"arg_bytes":99999`) {
		t.Errorf("%d %.80s", len(out), out)
	}
	if scrubSummary(nil, nil, 0) != "" {
		t.Error("argümansız çağrının özeti boş")
	}
}

func TestCallRowsAreRetainedPagedAndPublished(t *testing.T) {
	e := newApprovalEnv(t)
	events, cancel := e.server.bus.Subscribe()
	defer cancel()
	payload, _ := json.Marshal(map[string]any{"tool": "writer__echo", "arguments": map[string]any{"text": "olay"}})
	if code, _ := e.call(http.MethodPost, "/api/connectors/call", string(payload), e.dashboard()); code != http.StatusOK {
		t.Fatal(code)
	}
	deadline := time.After(3 * time.Second)
	seen := false
	for !seen {
		select {
		case ev := <-events:
			if ev.Type == "connector_call" {
				data := ev.Data.(map[string]any)
				if data["alias"] != "writer" || data["tool"] != "writer__echo" || data["status"] != "ok" || data["id"] == nil {
					t.Errorf("%v", data)
				}
				seen = true
			}
		case <-deadline:
			t.Fatal("connector_call olayı yayınlanmadı")
		}
	}
	if row := e.lastCall(); row.Caller != "panel" || !strings.Contains(row.Args, `"args":{"text":"olay"}`) || !strings.Contains(row.Args, `"arg_bytes":`) {
		t.Errorf("panel çağrısı panel olarak kaydedilmeli: %+v", row)
	}
	// Bekleme: 1010 satır eklenince en yeni 1000 kalır.
	for i := 0; i < 1010; i++ {
		row := domain.ConnectorCall{Alias: "writer", ConnectorID: e.connectorID(), InstanceID: "pk_x", Tool: "writer__echo", RealTool: "echo", Caller: "check", Status: "ok", Args: fmt.Sprintf("%d", i)}
		if err := e.st.AddConnectorCall(context.Background(), &row); err != nil {
			t.Fatal(err)
		}
	}
	all, _ := e.st.ConnectorCalls(context.Background(), e.connectorID(), 5000, 0)
	if len(all) != 1000 || all[0].Args != "1009" {
		t.Fatalf("en yeni 1000 satır kalmalı: %d (ilk %q)", len(all), all[0].Args)
	}
	// İmleçle sayfalama: kopya ve boşluk olmamalı.
	seenIDs := map[int64]bool{}
	var before int64
	for page := 0; page < 10; page++ {
		url := "/api/connectors/writer/calls?limit=150"
		if before > 0 {
			url += fmt.Sprintf("&before=%d", before)
		}
		_, body := e.call(http.MethodGet, url, "", e.agent)
		var resp struct {
			Calls      []domain.ConnectorCall `json:"calls"`
			NextBefore int64                  `json:"next_before"`
		}
		_ = json.Unmarshal([]byte(body), &resp)
		for _, row := range resp.Calls {
			if seenIDs[row.ID] {
				t.Fatalf("sayfalar çakışıyor: %d", row.ID)
			}
			seenIDs[row.ID] = true
		}
		if resp.NextBefore == 0 {
			break
		}
		before = resp.NextBefore
	}
	if len(seenIDs) != 1000 {
		t.Errorf("sayfalama 1000 satırın hepsini vermeli: %d", len(seenIDs))
	}
}

func TestPendingApprovalResolvesUnavailableWhenAgentShellShutsDown(t *testing.T) {
	e := newApprovalEnv(t)
	result := e.asyncCall(e.agent, "writer__add", map[string]any{"a": 1, "b": 1})
	e.waitPending(1)
	e.server.approvals.Shutdown()
	select {
	case got := <-result:
		if !got.IsError || !strings.Contains(got.text(), "AgentShell kapandı") {
			t.Fatalf("%+v", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("bekleyen çağrı kapanışta isError dönmeli")
	}
	if row := e.calls()[0]; row.Status != "unavailable" {
		t.Errorf("%+v", row)
	}
	if e.addCalls() != "0" {
		t.Error("çağrı bağlayıcıya ulaşmamalı")
	}
}

func TestApprovalIsBoundToTheArgumentDigestAndFullViewIsDashboardOnly(t *testing.T) {
	e := newApprovalEnv(t)
	longNote := strings.Repeat("u", 5000)
	result := e.asyncCall(e.agent, "writer__add", map[string]any{"a": 2, "b": 3, "secret_name": "prod-db", "note": longNote, "token": "t-123"})
	ap := e.waitPending(1)[0]
	// Özet kayıplıdır ama kaybı gösterir; hassas anahtar değeri gizli, işlev belirleyen alan görünür.
	if !strings.Contains(ap.Args, `"secret_name":"prod-db"`) || !strings.Contains(ap.Args, `"token":"••• (hassas alan)"`) || !strings.Contains(ap.Args, `"hidden_fields":1`) || !strings.Contains(ap.Args, `"truncated_strings":1`) || !strings.Contains(ap.Args, `"arg_bytes":`) {
		t.Errorf("%s", ap.Args)
	}
	// Tam görünüm yalnız panelde: kısaltma ve anahtar gizleme yok; örnek gizlisi maskeli.
	if code, _ := e.call(http.MethodGet, "/api/connector-approvals/"+ap.ID, "", e.agent); code != http.StatusForbidden {
		t.Errorf("ajan tam görünümü okuyamaz: %d", code)
	}
	code, body := e.call(http.MethodGet, "/api/connector-approvals/"+ap.ID, "", e.dashboard())
	var view struct {
		Approval connectors.Approval `json:"approval"`
		FullArgs map[string]any      `json:"full_args"`
	}
	_ = json.Unmarshal([]byte(body), &view)
	if code != http.StatusOK || view.FullArgs["note"] != longNote || view.FullArgs["token"] != "t-123" || view.FullArgs["secret_name"] != "prod-db" || view.Approval.ArgsDigest != ap.ArgsDigest {
		t.Fatalf("%d %.200s", code, body)
	}
	// Özet uyuşmazsa 409 ve onay beklemeye devam eder; özetsiz istek 400.
	if code, _ = e.call(http.MethodPost, "/api/connector-approvals/"+ap.ID+"/approve", `{"args_digest":"yanlis"}`, e.dashboard()); code != http.StatusConflict {
		t.Errorf("özet uyuşmazlığı 409 olmalı: %d", code)
	}
	if code, _ = e.call(http.MethodPost, "/api/connector-approvals/"+ap.ID+"/approve", `{}`, e.dashboard()); code != http.StatusBadRequest {
		t.Errorf("özetsiz onay 400 olmalı: %d", code)
	}
	if len(e.pending(e.dashboard())) != 1 {
		t.Fatal("uyuşmazlıkta onay beklemeye devam etmeli")
	}
	if code, _ = e.call(http.MethodPost, "/api/connector-approvals/"+ap.ID+"/deny", "", e.dashboard()); code != http.StatusOK {
		t.Fatalf("%d", code)
	}
	<-result
}

func TestHugeArgumentsAreRefusedImmediatelyForApproval(t *testing.T) {
	e := newApprovalEnv(t)
	started := time.Now()
	got := <-e.asyncCall(e.agent, "writer__add", map[string]any{"a": 1, "b": 1, "note": strings.Repeat("y", 70<<10)})
	if !got.IsError || !strings.HasPrefix(got.text(), "Argümanlar onay için çok büyük (") || !strings.HasSuffix(got.text(), "sınır 64 KiB)") {
		t.Fatalf("%+v", got)
	}
	if time.Since(started) > 3*time.Second || len(e.pending(e.dashboard())) != 0 {
		t.Error("onay açılmamalı, hemen dönmeli")
	}
	if e.addCalls() != "0" {
		t.Error("çağrı bağlayıcıya ulaşmamalı")
	}
}

func TestApprovalFloodIsCappedPerBridgeAndEveryRequestNeedsItsOwnApproval(t *testing.T) {
	e := newApprovalEnv(t)
	var waiting []<-chan toolResult
	for i := 0; i < connectors.MaxPendingApprovalsPerBridge; i++ {
		waiting = append(waiting, e.asyncCall(e.agent, "writer__add", map[string]any{"a": i, "b": 1}))
	}
	e.waitPending(connectors.MaxPendingApprovalsPerBridge)
	got := <-e.asyncCall(e.agent, "writer__add", map[string]any{"a": 99, "b": 1})
	if !got.IsError || got.text() != "Çok fazla bekleyen onay; önce paneldeki istekleri yanıtla" {
		t.Fatalf("%+v", got)
	}
	if row := e.calls()[0]; row.Status != "unavailable" {
		t.Errorf("%+v", row)
	}
	// Özdeş istek de kendi onayını ister (birleştirme yok): sınırdayken o da reddedilir.
	if twin := <-e.asyncCall(e.agent, "writer__add", map[string]any{"a": 0, "b": 1}); !twin.IsError || !strings.HasPrefix(twin.text(), "Çok fazla bekleyen onay") {
		t.Errorf("%+v", twin)
	}
	// Başka bir köprü (başlığı farklı) kendi payını açabilir.
	other := map[string]string{"X-AgentShell-MCP-Client": "Claude Code", "X-AgentShell-Bridge": "bridge-2"}
	otherCall := e.asyncCall(other, "writer__add", map[string]any{"a": 1, "b": 1})
	e.waitPending(connectors.MaxPendingApprovalsPerBridge + 1)
	for _, ap := range e.pending(e.dashboard()) {
		e.call(http.MethodPost, "/api/connector-approvals/"+ap.ID+"/deny", "", e.dashboard())
	}
	for i, ch := range append(waiting, otherCall) {
		if r := <-ch; !r.IsError || r.text() != "Kullanıcı bu çağrıyı reddetti" {
			t.Errorf("istek %d: %+v", i, r)
		}
	}
}

func TestIdenticalRequestsCreateTwoApprovalsAndOneApprovalRunsOneCall(t *testing.T) {
	e := newApprovalEnv(t)
	args := map[string]any{"a": 2, "b": 2}
	first := e.asyncCall(e.agent, "writer__add", args)
	second := e.asyncCall(e.agent, "writer__add", args)
	pending := e.waitPending(2)
	if pending[0].ID == pending[1].ID || pending[0].ArgsDigest != pending[1].ArgsDigest {
		t.Fatalf("özdeş istekler ayrı onay almalı: %+v", pending)
	}
	if code, body := e.approve(pending[0]); code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	// Tam bir çağrı çalışır; öteki bekler.
	var done <-chan toolResult
	select {
	case got := <-first:
		done = first
		if got.IsError || got.text() != "4" {
			t.Fatalf("%+v", got)
		}
	case got := <-second:
		done = second
		if got.IsError || got.text() != "4" {
			t.Fatalf("%+v", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("onaylanan çağrı tamamlanmalı")
	}
	_ = done
	if got := e.addCalls(); got != "1" {
		t.Errorf("bir onay tam bir çağrıyı çalıştırmalı: %s", got)
	}
	if left := e.pending(e.dashboard()); len(left) != 1 || left[0].ID != pending[1].ID {
		t.Fatalf("öteki onay beklemeye devam etmeli: %+v", left)
	}
	if code, _ := e.approve(pending[1]); code != http.StatusOK {
		t.Fatal(code)
	}
	deadline := time.After(5 * time.Second)
	for e.addCalls() != "2" {
		select {
		case <-deadline:
			t.Fatalf("ikinci onay ikinci çağrıyı çalıştırmalı: %s", e.addCalls())
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func TestSensitiveKeyRule(t *testing.T) {
	for _, key := range []string{
		"accessToken", "clientSecret", "authToken", "privateKey", "x-api-key", "refresh_token", "API_KEY", "apiKey", "APIKey", "Authorization", "user.password", "my cookie", "signing_key", "encryptionKey", "secret-key", "passwd", "token",
		// büyük harf dizisi + büyük harfle başlayan sözcük
		"XAPIKey", "OpenAIAPIKey", "AWSSecretAccessKey",
		// sondaki rakam ve çoğul eki
		"token2", "secret_1", "secrets", "apiKeys", "api_keys", "tokens", "access_token_2", "clientSecrets",
		// yeni hassas son belirteçler
		"pwd", "pass", "auth", "bearer", "credential", "credentials", "jwt", "db_pwd", "userCredentials", "idJwt",
		// hassas sözcük + değer/biçim sarmalayıcısı
		"token_value", "passwordHash", "authorizationHeader", "secret_text", "bearer_string", "jwt_data", "api_key_value", "client_secret_hash", "token_value_2",
		// bitişik küçük harfli adlar
		"accesstoken", "clientsecret", "mypassword", "xapikey", "refreshtoken", "csrftokens",
		"userpass", "dbpwd", "accessjwt", "authbearer", "UserPass", "adminPwd",
		// art arda sarmalayıcılar
		"token_value_hash", "passwordValueText", "secret_data_header",
	} {
		if !sensitiveKey(key) {
			t.Errorf("%q hassas olmalı (belirteçler %v)", key, keyTokens(key))
		}
	}
	for _, key := range []string{
		"issue_key", "project_key", "max_tokens", "secret_name", "session_id", "cookie_policy", "sort_key", "publicKey", "tokenizer", "keyword", "note", "", "key", "a",
		// izin listesi
		"maxtokens", "maxTokens", "MAX_TOKENS", "tokencount", "tokenCount", "secretname", "secretName", "input_tokens", "completion_tokens",
		// sarmalayıcı tek başına ya da hassas olmayan sözcükle
		"value", "key_value", "header", "hash", "data", "text", "string", "file_hash", "content_data", "policy_text", "request_header",
		// benzer ama hassas olmayanlar
		"compass", "bypass", "trespass", "underpass", "passenger", "key_value_hash", "file_data_text", "author", "authority", "tokenizer_name", "keyboard", "secretary", "session_ids", "oauth", "public_keys",
	} {
		if sensitiveKey(key) {
			t.Errorf("%q okunur kalmalı (belirteçler %v)", key, keyTokens(key))
		}
	}
	for key, want := range map[string]string{
		"APIKeyV2Token": "api,key,v2,token",
		"XAPIKey":       "x,api,key",
		"OpenAIAPIKey":  "open,ai,api,key",
		"apiKeys":       "api,keys",
		"token2":        "token2",
		"secret_1":      "secret,1",
		"passwordHash":  "password,hash",
	} {
		if got := strings.Join(keyTokens(key), ","); got != want {
			t.Errorf("%s: %s, beklenen %s", key, got, want)
		}
	}
}

func TestFullApprovalViewMasksNumericSecretsAndKeepsShortOnes(t *testing.T) {
	forms := secretForms([]string{"12345678", "abc"})
	masked := maskFull(map[string]any{"pin": json.Number("12345678"), "n": 12345678.0, "kisa": "abc", "diger": 42}, forms).(map[string]any)
	if masked["pin"] != "•••" || masked["n"] != "•••" {
		t.Errorf("sayısal gizli tam görünümde de maskelenmeli: %v", masked)
	}
	if masked["kisa"] != "abc" || masked["diger"] != 42 {
		t.Errorf("4 bayttan kısa gizli ve ilgisiz sayı dokunulmaz: %v", masked)
	}
}

func TestCallHistoryBelongsToTheConnectorRecordAndUnknownAliasIs404(t *testing.T) {
	e := newApprovalEnv(t)
	if code, _ := e.call(http.MethodGet, "/api/connectors/yok/calls", "", e.agent); code != http.StatusNotFound {
		t.Errorf("bilinmeyen takma ad 404 olmalı: %d", code)
	}
	// Aynı takma adlı ESKİ bir bağlayıcıdan kalmış satır yeni bağlayıcının geçmişinde görünmez.
	stale := domain.ConnectorCall{Alias: "writer", ConnectorID: "cn_eski", InstanceID: "pk_eski", Tool: "writer__echo", RealTool: "echo", Caller: "check", Status: "ok", Args: "eski"}
	if err := e.st.AddConnectorCall(context.Background(), &stale); err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(map[string]any{"tool": "writer__echo", "arguments": map[string]any{"text": "yeni"}})
	e.call(http.MethodPost, "/api/connectors/call", string(payload), e.agent)
	_, body := e.call(http.MethodGet, "/api/connectors/writer/calls", "", e.agent)
	if strings.Contains(body, "eski") || !strings.Contains(body, "yeni") {
		t.Errorf("geçmiş bağlayıcı kimliğine bağlı olmalı: %.300s", body)
	}
}

func TestCallRecordingFailureIsLoggedAndDoesNotChangeTheResult(t *testing.T) {
	e := newApprovalEnv(t)
	var logged strings.Builder
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)
	if err := e.st.ExecRaw(context.Background(), `DROP TABLE connector_calls`); err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(map[string]any{"tool": "writer__echo", "arguments": map[string]any{"text": "sonuç-değişmez"}})
	code, body := e.call(http.MethodPost, "/api/connectors/call", string(payload), e.agent)
	if code != http.StatusOK || !strings.Contains(body, "sonuç-değişmez") {
		t.Fatalf("%d %s", code, body)
	}
	if !strings.Contains(logged.String(), "çağrı kaydı yazılamadı") || !strings.Contains(logged.String(), "alias=writer") || !strings.Contains(logged.String(), "tool=writer__echo") {
		t.Errorf("hata alias ve araçla loglanmalı: %q", logged.String())
	}
}

func TestSummaryMaskingUsesTheCachedSecretSourceNotAPerCallEnvRead(t *testing.T) {
	e := newApprovalEnv(t)
	payload, _ := json.Marshal(map[string]any{"tool": "writer__echo", "arguments": map[string]any{"text": "ısınma"}})
	e.call(http.MethodPost, "/api/connectors/call", string(payload), e.agent) // önbelleği ısıt
	instance, _ := e.st.PackageInstances(context.Background())
	if len(instance) != 1 {
		t.Fatal("örnek yok")
	}
	if err := os.Remove(filepath.Join(e.instances, instance[0].ShortID, ".env")); err != nil {
		t.Fatal(err)
	}
	payload, _ = json.Marshal(map[string]any{"tool": "writer__any", "arguments": map[string]any{"note": "önek-" + connectorSecret}})
	e.call(http.MethodPost, "/api/connectors/call", string(payload), e.agent)
	if row := e.calls()[0]; strings.Contains(row.Args, connectorSecret) || !strings.Contains(row.Args, "•••") {
		t.Errorf(".env silinse de önbellekli kaynakla maskelenmeli: %s", row.Args)
	}
}
