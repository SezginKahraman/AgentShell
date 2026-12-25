package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agentshell/agentshell/internal/domain"
	runtimepkg "github.com/agentshell/agentshell/internal/runtime"
)

func fileRequest(t *testing.T, method, address, origin string, body []byte) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequest(method, address, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return resp, out
}

func TestFilesAPI(t *testing.T) {
	srv, m, _ := chatServer(t)
	upload := func(name string, body []byte) (int, string) {
		resp, out := fileRequest(t, http.MethodPost, srv.URL+"/api/files?name="+url.QueryEscape(name), srv.URL, body)
		var saved struct {
			Path string `json:"path"`
		}
		_ = json.Unmarshal(out, &saved)
		return resp.StatusCode, saved.Path
	}
	address := func(path string) string {
		return srv.URL + "/api/files/" + filepath.Base(filepath.Dir(path)) + "/" + filepath.Base(path)
	}

	image := []byte("\x89PNG\r\n\x1a\n...")
	status, path := upload("Ekran Görüntüsü.png", image)
	if status != http.StatusCreated || filepath.Base(path) != "ekran-goruntusu.png" || !strings.HasPrefix(path, m.FilesDir()) {
		t.Fatalf("yükleme = %d %q", status, path)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("dosya izni: %v %v", info, err)
	}
	if text, files := domain.SplitFileLines(domain.FileLinePrefix+path, m.FilesDir()); text != "" || len(files) != 1 {
		t.Fatalf("yüklenen yol mesajda dosya sayılmadı: %q", path)
	}
	resp, out := fileRequest(t, http.MethodGet, address(path), srv.URL, nil)
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "image/png" || resp.Header.Get("Content-Disposition") != "" || !bytes.Equal(out, image) {
		t.Fatalf("görsel = %d %v", resp.StatusCode, resp.Header)
	}

	// Panelin adresinde çalışabilecek içerik asla sayfa olarak açılmaz.
	for _, name := range []string{"a.html", "a.svg", "a.pdf"} {
		_, path = upload(name, []byte("<script>1</script>"))
		resp, _ = fileRequest(t, http.MethodGet, address(path), srv.URL, nil)
		if resp.Header.Get("Content-Type") != "application/octet-stream" || !strings.HasPrefix(resp.Header.Get("Content-Disposition"), "attachment") {
			t.Errorf("%s: %v", name, resp.Header)
		}
	}

	for _, origin := range []string{"", "http://127.0.0.1:1"} {
		if resp, _ = fileRequest(t, http.MethodGet, address(path), origin, nil); resp.StatusCode != http.StatusForbidden {
			t.Errorf("panel dışından okuma (%q) = %d", origin, resp.StatusCode)
		}
		if resp, _ = fileRequest(t, http.MethodPost, srv.URL+"/api/files?name=a.png", origin, image); resp.StatusCode != http.StatusForbidden {
			t.Errorf("panel dışından yükleme (%q) = %d", origin, resp.StatusCode)
		}
	}
	for _, bad := range []string{"/api/files/0a1b2c3d/yok.png", "/api/files/0a1b2c3d/..%2F..%2Fagentshell.db", "/api/files/../agentshell.db"} {
		if resp, _ = fileRequest(t, http.MethodGet, srv.URL+bad, srv.URL, nil); resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s = %d", bad, resp.StatusCode)
		}
	}

	before, _ := os.ReadDir(m.FilesDir())
	if status, _ = upload("bos.txt", nil); status != http.StatusBadRequest {
		t.Errorf("boş dosya = %d", status)
	}
	if status, _ = upload("buyuk.bin", make([]byte, fileMaxBytes+1)); status != http.StatusRequestEntityTooLarge {
		t.Errorf("büyük dosya = %d", status)
	}
	if after, _ := os.ReadDir(m.FilesDir()); len(after) != len(before) {
		t.Errorf("reddedilen dosya diskte kaldı: %d -> %d", len(before), len(after))
	}
}

func TestLoungeSaysIfANoticeCanOpenThePanel(t *testing.T) {
	srv, m, _ := chatServer(t)
	has := func() bool {
		_, body := panelDo(t, srv, http.MethodGet, "/api/lounge", nil, nil)
		var out struct {
			HasNotifier *bool `json:"has_notifier"`
		}
		if json.Unmarshal(body, &out) != nil || out.HasNotifier == nil {
			t.Fatalf("has_notifier yok: %s", body)
		}
		return *out.HasNotifier
	}
	if has() {
		t.Fatal("kimse bağlı değil")
	}
	_, stop := m.SubscribeNotices(runtimepkg.NotifierWeb)
	if !has() {
		t.Fatal("sekme bağlı")
	}
	stop()
	if has() {
		t.Fatal("sekme kapandı")
	}
}
