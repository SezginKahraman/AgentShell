package httpapi

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"io"
	"math/big"
	"net/http"

	"github.com/agentshell/agentshell/internal/agents"
	runtimepkg "github.com/agentshell/agentshell/internal/runtime"
)

const (
	browserKeyHeader       = "X-AgentShell-Browser"
	browserSignatureHeader = "X-AgentShell-Signature"
)

// awaitPermission kancayı kullanıcı panelden cevaplayana kadar bekletir. Cevap gelmezse boş nesne döner ve karar sohbetin penceresinde kalır.
func (s *Server) awaitPermission(w http.ResponseWriter, r *http.Request, h agents.HookInput) {
	allow, answered := s.manager.AwaitPermission(r.Context(), h)
	if !answered {
		writeJSON(w, http.StatusOK, map[string]any{})
		return
	}
	decision := map[string]string{"behavior": "allow"}
	if !allow {
		decision = map[string]string{"behavior": "deny", "message": "Kullanıcı AgentShell panelinden reddetti."}
	}
	writeHookOutput(w, h, map[string]any{"decision": decision})
}

// permissionsAPI kullanıcının izin cevaplarıdır: POST /api/permissions/browser {key} tarayıcıyı tanıtır, POST /api/permissions/{id} {allow} isteği cevaplar,
// POST /api/permissions/{id}/text maskesiz metni verir.
func (s *Server) permissionsAPI(w http.ResponseWriter, r *http.Request, rest []string) {
	showText := len(rest) == 2 && rest[1] == "text"
	if len(rest) != 1 && !showText {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if r.Method != http.MethodPost {
		method(w)
		return
	}
	if !s.dashboardOnly(w, r) {
		return
	}
	var err error
	if showText {
		// Metinde sır olabilir: panel başlığını taklit eden bir program değil, yalnız tanınan tarayıcı okur.
		if !s.signedByBrowser(w, r) {
			return
		}
		var text string
		if text, err = s.manager.PermissionText(rest[0]); err == nil {
			w.Header().Set("Cache-Control", "no-store")
			writeJSON(w, http.StatusOK, map[string]string{"text": text})
			return
		}
	} else if rest[0] == "browser" {
		var in struct {
			Key string `json:"key"`
		}
		if !decode(w, r, &in) {
			return
		}
		if parseBrowserKey(in.Key) == nil {
			writeError(w, http.StatusBadRequest, "geçersiz tarayıcı anahtarı")
			return
		}
		err = s.manager.TrustBrowser(r.Context(), in.Key)
	} else {
		if !s.signedByBrowser(w, r) {
			return
		}
		var in struct {
			Allow *bool `json:"allow"`
		}
		if !decode(w, r, &in) {
			return
		}
		if in.Allow == nil {
			writeError(w, http.StatusBadRequest, "allow gerekli")
			return
		}
		err = s.manager.DecidePermission(r.Context(), rest[0], *in.Allow)
	}
	switch {
	case errors.Is(err, runtimepkg.ErrPermissionGone):
		writeError(w, http.StatusGone, err.Error())
	case errors.Is(err, runtimepkg.ErrBrowserRefused):
		writeError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, runtimepkg.ErrBrowserAsking):
		writeError(w, http.StatusConflict, err.Error())
	case err != nil:
		fail(w, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// signedByBrowser isteğin, kullanıcının tanıttığı bir tarayıcının anahtarıyla imzalandığını denetler; değilse 401 yazar. İmza yolu ve gövdeyi kapsar.
// Panel başlıkları taklit edilebilir, bu anahtar tarayıcının dışına çıkmaz.
func (s *Server) signedByBrowser(w http.ResponseWriter, r *http.Request) bool {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return false
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	key := r.Header.Get(browserKeyHeader)
	public := parseBrowserKey(key)
	signature, sigErr := base64.StdEncoding.DecodeString(r.Header.Get(browserSignatureHeader))
	if public == nil || sigErr != nil || len(signature) != 64 || !s.store.BrowserTrusted(r.Context(), key) {
		writeError(w, http.StatusUnauthorized, "bu tarayıcı henüz tanıtılmadı")
		return false
	}
	sum := sha256.Sum256(append([]byte(r.URL.Path+"\n"), body...))
	if !ecdsa.Verify(public, sum[:], new(big.Int).SetBytes(signature[:32]), new(big.Int).SetBytes(signature[32:])) {
		writeError(w, http.StatusUnauthorized, "imza geçersiz")
		return false
	}
	return true
}

// parseBrowserKey tarayıcının base64 SPKI biçimindeki P-256 anahtarını çözer; başka türde nil döner.
func parseBrowserKey(text string) *ecdsa.PublicKey {
	raw, err := base64.StdEncoding.DecodeString(text)
	if err != nil {
		return nil
	}
	parsed, err := x509.ParsePKIXPublicKey(raw)
	if err != nil {
		return nil
	}
	if key, ok := parsed.(*ecdsa.PublicKey); ok && key.Curve.Params().BitSize == 256 {
		return key
	}
	return nil
}
