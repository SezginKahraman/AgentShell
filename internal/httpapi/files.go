package httpapi

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"

	"github.com/agentshell/agentshell/internal/domain"
)

// fileMaxBytes panelden eklenen bir dosyanın en büyük boyudur.
const fileMaxBytes = 25 << 20

// filesAPI /api/files?name=... (POST, gövde dosyanın kendisi) ve /api/files/{kimlik}/{ad} (GET). Dosya yalnız bu makinede durur; yalnız panel yükler ve okur.
func (s *Server) filesAPI(w http.ResponseWriter, r *http.Request, rest []string) {
	if !s.dashboardOnly(w, r) {
		return
	}
	switch {
	case len(rest) == 0 && r.Method == http.MethodPost:
		s.saveFile(w, r)
	case len(rest) == 2 && r.Method == http.MethodGet && domain.ValidFileRef(rest[0], rest[1]):
		s.serveFile(w, r, rest[0], rest[1])
	case len(rest) == 0:
		method(w)
	default:
		writeError(w, http.StatusNotFound, "not found")
	}
}

func (s *Server) saveFile(w http.ResponseWriter, r *http.Request) {
	path, err := s.newFilePath(r.URL.Query().Get("name"))
	if err != nil {
		fail(w, err)
		return
	}
	size, err := writeUpload(path, http.MaxBytesReader(w, r.Body, fileMaxBytes))
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &tooBig):
		writeError(w, http.StatusRequestEntityTooLarge, "Dosya 25 MB'tan büyük olamaz")
	case err != nil:
		fail(w, err)
	case size == 0:
		writeError(w, http.StatusBadRequest, "Dosya boş")
	default:
		writeJSON(w, http.StatusCreated, map[string]any{"path": path})
		return
	}
	_ = os.RemoveAll(filepath.Dir(path))
}

// newFilePath name için kendi klasöründe yeni bir yol açar; dosyayı çağıran yazar.
func (s *Server) newFilePath(name string) (string, error) {
	random := make([]byte, 4)
	_, _ = rand.Read(random)
	dir := filepath.Join(s.manager.FilesDir(), hex.EncodeToString(random))
	return filepath.Join(dir, domain.CleanFileName(name)), os.MkdirAll(dir, 0o700)
}

func writeUpload(path string, body io.Reader) (int64, error) {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return 0, err
	}
	size, err := io.Copy(file, body)
	return size, errors.Join(err, file.Close())
}

// serveFile görseli olduğu gibi, diğer her türü yalnız indirme olarak verir: HTML ya da SVG panelin adresinde açılsaydı panel adına istek atabilirdi.
func (s *Server) serveFile(w http.ResponseWriter, r *http.Request, id, name string) {
	contentType, ok := imageTypes[filepath.Ext(name)]
	if !ok {
		contentType = "application/octet-stream"
		w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	}
	serveRegularFile(w, r, filepath.Join(s.manager.FilesDir(), id, name), contentType)
}
