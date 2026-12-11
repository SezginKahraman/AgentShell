package runtime

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/agentshell/agentshell/internal/domain"
)

const pkgToken = "tok-pkg-secret-9999"

// echoServer Authorization/X-Token başlığını ve sorguyu gövdede ve yanıt başlığında geri verir.
func echoServer(t *testing.T, received *string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := r.Header.Get("X-Token")
		if token == "" {
			token = r.URL.Query().Get("t")
		}
		if received != nil {
			*received = token
		}
		w.Header().Set("X-Echo", token)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"echo": token, "path": r.URL.Path, "state": "ok"})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func wirePackageEnv(m *Manager, outputs map[string]string, secrets ...string) {
	m.SetPackageEnvResolver(func(_ context.Context, ids []string) (map[string]string, error) {
		return outputs, nil
	})
	m.SetPackageSecretsResolver(func(_ context.Context, ids []string) ([]string, error) { return secrets, nil })
}

func TestCompareWithPackageEnvInjectsAndMasksBothSidesAndTheHost(t *testing.T) {
	var received string
	server := echoServer(t, &received)
	f := newCompareFixture(t, server.URL, server.URL)
	wirePackageEnv(f.m, map[string]string{"PKG_TOKEN": pkgToken}, pkgToken, "127.0.0.1")
	f.request.Headers = map[string]string{"X-Token": "{{PKG_TOKEN}}"}
	f.request.URL = "{{API_URL}}/echo"
	f.request.PackageEnv = []string{"pk_1"}
	result, err := f.m.CompareHTTPRequest(context.Background(), f.request, []string{"local", "prod"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if received != pkgToken {
		t.Fatalf("hedef gerçek değeri almalı: %q", received)
	}
	encoded, _ := json.Marshal(result)
	if strings.Contains(string(encoded), pkgToken) || !strings.Contains(string(encoded), "•••") {
		t.Fatalf("karşılaştırma sonucu maskeli olmalı: %s", encoded)
	}
	// side.Host da süzülür: "127.0.0.1" gizli değerler arasındayken host maskelenir.
	if strings.Contains(result.Left.Host, "127.0.0.1") || !strings.Contains(result.Left.Host, "•••") {
		t.Errorf("Host maskelenmeli: %q", result.Left.Host)
	}
}

func TestSendMasksOnlyTheValuesInjectedThroughItsOwnPackageEnv(t *testing.T) {
	var received string
	server := echoServer(t, &received)
	f := newCompareFixture(t, server.URL, server.URL)
	wirePackageEnv(f.m, map[string]string{"PKG_TOKEN": pkgToken}, pkgToken)
	// package_env'siz gönderim: sunucu bilinen bir gizli değere benzer metin yankılasa da maskelenmez (global maske yalnız Run günlükleri içindir).
	plain := f.request
	plain.URL = "{{API_URL}}/echo?t=" + pkgToken
	sent, err := f.m.SendHTTPRequest(context.Background(), plain)
	if err != nil {
		t.Fatal(err)
	}
	if sent.LastResult == nil || !strings.Contains(sent.LastResult.Body, pkgToken) {
		t.Fatalf("package_env'siz gönderim maskelenmemeli: %+v", sent.LastResult)
	}
	// package_env'li gönderim: aynı değer maskelenir, ama yalnız o gönderim için.
	injected := f.request
	injected.URL = "{{API_URL}}/echo"
	injected.Headers = map[string]string{"X-Token": "{{PKG_TOKEN}}"}
	injected.PackageEnv = []string{"pk_1"}
	sent, err = f.m.SendHTTPRequest(context.Background(), injected)
	if err != nil {
		t.Fatal(err)
	}
	if received != pkgToken || strings.Contains(sent.LastResult.Body, pkgToken) || !strings.Contains(sent.LastResult.Body, "•••") || strings.Contains(sent.LastResult.Headers["X-Echo"], pkgToken) {
		t.Fatalf("enjekte edilen değer maskelenmeli: %+v", sent.LastResult)
	}
}

func TestLinkedCheckWithPackageEnvResolvesAndMasksTheRunRecords(t *testing.T) {
	upstream := searchUpstream(t, `{"state":"ok"}`)
	f := newLinkedCheckFixture(t, upstream.URL, nil)
	wirePackageEnv(f.m, map[string]string{"PKG_TOKEN": pkgToken}, pkgToken)
	f.request.URL = "{{API_URL}}/search?t={{PKG_TOKEN}}"
	f.request.PackageEnv = []string{"pk_1"}
	f.request.PreScript = ""
	if err := f.st.SaveHTTPRequest(context.Background(), &f.request); err != nil {
		t.Fatal(err)
	}
	run, logs := f.run(t)
	if run.Status != domain.RunCompleted {
		t.Fatalf("package_env çözümlenip check geçmeli: %+v\n%s", run, logs)
	}
	if strings.Contains(logs, pkgToken) || !strings.Contains(logs, "t=•••") {
		t.Fatalf("check günlüğü maskeli olmalı: %s", logs)
	}
	if run.Command != "" && strings.Contains(run.Command, pkgToken) {
		t.Errorf("Run komutu değer taşımamalı: %s", run.Command)
	}
	// Çözümleyici yoksa check anlamlı bir hatayla düşer, değer sızmaz.
	f.m.SetPackageEnvResolver(nil)
	failed, failedLogs := f.run(t)
	if failed.Status == domain.RunCompleted || strings.Contains(failedLogs, pkgToken) {
		t.Errorf("çözümleyicisiz check düşmeli: %+v %s", failed, failedLogs)
	}
}

func TestPackageEnvCollisionNamesTheInstance(t *testing.T) {
	server := echoServer(t, nil)
	f := newCompareFixture(t, server.URL, server.URL)
	f.m.SetPackageEnvResolver(func(_ context.Context, ids []string) (map[string]string, error) {
		return map[string]string{"API_URL": "x" + pkgToken, "SHARED": "v-" + ids[0]}, nil // API_URL kütüphanede de var
	})
	f.request.PackageEnv = []string{"pk_77"}
	f.request.URL = "{{API_URL}}/echo"
	_, err := f.m.SendHTTPRequest(context.Background(), f.request)
	if err == nil || !strings.Contains(err.Error(), "API_URL") || !strings.Contains(err.Error(), "pk_77") || !strings.Contains(err.Error(), "çakışıyor") || strings.Contains(err.Error(), pkgToken) {
		t.Fatalf("çakışma örneği adlandırmalı: %v", err)
	}
	// İki örnek aynı adı verirse ikisi de anılır.
	f.m.SetPackageEnvResolver(func(_ context.Context, ids []string) (map[string]string, error) {
		return map[string]string{"SHARED": "v-" + ids[0]}, nil
	})
	f.request.PackageEnv = []string{"pk_1", "pk_2"}
	if _, err = f.m.SendHTTPRequest(context.Background(), f.request); err == nil || !strings.Contains(err.Error(), "pk_1") || !strings.Contains(err.Error(), "pk_2") {
		t.Fatalf("iki örnek de anılmalı: %v", err)
	}
}

func TestTruncatedBodyMasksAPartialSecretAtTheCut(t *testing.T) {
	secret := "tok-pkg-secret-9999-long-tail"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Sınırda biten gövde: tam sınırdan hemen önce değerin bir kısmı gelir.
		filler := strings.Repeat("a", domain.MaxHTTPRequestBody-len("tok-pkg-secret-9999"))
		_, _ = w.Write([]byte(filler + secret))
	}))
	t.Cleanup(server.Close)
	f := newCompareFixture(t, server.URL, server.URL)
	wirePackageEnv(f.m, map[string]string{"PKG_TOKEN": secret}, secret)
	f.request.URL = "{{API_URL}}/big"
	f.request.PackageEnv = []string{"pk_1"}
	sent, err := f.m.SendHTTPRequest(context.Background(), f.request)
	if err != nil {
		t.Fatal(err)
	}
	if !sent.LastResult.Truncated || strings.Contains(sent.LastResult.Body, "tok-pkg-secret") || !strings.HasSuffix(sent.LastResult.Body, "•••") {
		t.Errorf("kesik kuyruk maskelenmeli: truncated=%v tail=%q", sent.LastResult.Truncated, sent.LastResult.Body[len(sent.LastResult.Body)-30:])
	}
}

func TestLinkedCheckLogMasksAPartialSecretAtTheLogCut(t *testing.T) {
	secret := "tok-pkg-secret-9999-long-tail"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Günlük sınırı maxHTTPCheckBody: değer tam sınırda ortadan bölünür.
		filler := strings.Repeat("a", maxHTTPCheckBody-len("tok-pkg-secret"))
		_, _ = w.Write([]byte(filler + secret))
	}))
	t.Cleanup(server.Close)
	f := newLinkedCheckFixture(t, server.URL, nil)
	wirePackageEnv(f.m, map[string]string{"PKG_TOKEN": secret}, secret)
	f.request.Method = "GET"
	f.request.Body = ""
	f.request.Headers = nil
	f.request.URL = "{{API_URL}}/big?x={{PKG_TOKEN}}"
	f.request.PackageEnv = []string{"pk_1"}
	f.request.PreScript = ""
	if err := f.st.SaveHTTPRequest(context.Background(), &f.request); err != nil {
		t.Fatal(err)
	}
	_, logs := f.run(t)
	if strings.Contains(logs, "tok-pkg-secret") || strings.Contains(logs, secret) {
		t.Errorf("günlüğün kesim noktasındaki kısmi değer maskelenmeli: tail=%q", logs[len(logs)-80:])
	}
	if !strings.Contains(logs, "[response body truncated]") {
		t.Errorf("kesik gövde işaretlenmeli")
	}
}
