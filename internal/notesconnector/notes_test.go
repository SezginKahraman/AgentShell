package notesconnector

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func connect(t *testing.T, dir string) *mcp.ClientSession {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	go func() { _ = NewServer(dir).Run(ctx, serverTransport) }()
	session, err := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "1"}, nil).Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func call(t *testing.T, s *mcp.ClientSession, tool string, args map[string]any) (string, bool) {
	t.Helper()
	result, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, content := range result.Content {
		if tc, ok := content.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String(), result.IsError
}

func TestNotesAddListGetDeleteAndPersistence(t *testing.T) {
	dir := t.TempDir()
	s := connect(t, dir)
	list, err := s.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range list.Tools {
		names = append(names, tool.Name)
	}
	if strings.Join(names, ",") != "notes_add,notes_delete,notes_get,notes_list" {
		t.Fatalf("%v", names)
	}
	if out, isErr := call(t, s, "notes_list", nil); isErr || out != "[]" {
		t.Fatalf("boş liste: %q %v", out, isErr)
	}
	out, isErr := call(t, s, "notes_add", map[string]any{"title": "Alışveriş", "body": "süt, ekmek"})
	if isErr || out != `{"id":1}` {
		t.Fatalf("%q %v", out, isErr)
	}
	call(t, s, "notes_add", map[string]any{"title": "İkinci", "body": ""})
	out, _ = call(t, s, "notes_get", map[string]any{"id": 1})
	var note Note
	if err := json.Unmarshal([]byte(out), &note); err != nil || note.Title != "Alışveriş" || note.Body != "süt, ekmek" || note.CreatedAt.IsZero() {
		t.Fatalf("%q %v", out, err)
	}
	out, _ = call(t, s, "notes_list", nil)
	if strings.Contains(out, "süt") || !strings.Contains(out, "İkinci") {
		t.Errorf("liste gövde taşımamalı: %s", out)
	}
	// Dosya çalışma klasöründedir ve yeni bir sunucu aynı notları görür.
	if _, err := os.Stat(filepath.Join(dir, FileName)); err != nil {
		t.Fatal(err)
	}
	again := connect(t, dir)
	if out, _ = call(t, again, "notes_get", map[string]any{"id": 2}); !strings.Contains(out, "İkinci") {
		t.Errorf("%s", out)
	}
	// Silinen kimlik yeniden kullanılmaz.
	if out, isErr = call(t, s, "notes_delete", map[string]any{"id": 1}); isErr || out != `{"deleted":1}` {
		t.Fatalf("%q %v", out, isErr)
	}
	if out, isErr = call(t, s, "notes_add", map[string]any{"title": "Üçüncü", "body": "x"}); isErr || out != `{"id":3}` {
		t.Fatalf("%q %v", out, isErr)
	}
	if out, isErr = call(t, s, "notes_get", map[string]any{"id": 1}); !isErr || !strings.Contains(out, "bulunamadı") {
		t.Errorf("%q %v", out, isErr)
	}
	if out, isErr = call(t, s, "notes_delete", map[string]any{"id": 99}); !isErr || !strings.Contains(out, "bulunamadı") {
		t.Errorf("%q %v", out, isErr)
	}
}

func TestNotesEnforceTheLimitsAndReportACorruptFile(t *testing.T) {
	dir := t.TempDir()
	s := connect(t, dir)
	if out, isErr := call(t, s, "notes_add", map[string]any{"title": "", "body": "x"}); !isErr || !strings.Contains(out, "başlık") {
		t.Errorf("%q", out)
	}
	if out, isErr := call(t, s, "notes_add", map[string]any{"title": strings.Repeat("ş", MaxTitleRunes+1), "body": "x"}); !isErr || !strings.Contains(out, "başlık") {
		t.Errorf("%q", out)
	}
	if out, isErr := call(t, s, "notes_add", map[string]any{"title": "t", "body": strings.Repeat("a", MaxBodyBytes+1)}); !isErr || !strings.Contains(out, "bayt") {
		t.Errorf("%q", out)
	}
	if _, isErr := call(t, s, "notes_add", map[string]any{"title": "sınır", "body": strings.Repeat("a", MaxBodyBytes)}); isErr {
		t.Error("tam 16 KiB kabul edilmeli")
	}
	// 1000 not sınırı: dosya doğrudan doldurulur (1000 araç çağrısı beklemeden).
	doc := document{NextID: MaxNotes + 1}
	for i := 1; i <= MaxNotes; i++ {
		doc.Notes = append(doc.Notes, Note{ID: i, Title: "n"})
	}
	encoded, _ := json.Marshal(doc)
	if err := os.WriteFile(filepath.Join(dir, FileName), encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	if out, isErr := call(t, s, "notes_add", map[string]any{"title": "fazla", "body": "x"}); !isErr || !strings.Contains(out, "1000") {
		t.Errorf("%q", out)
	}
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte("{bozuk"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, isErr := call(t, s, "notes_list", nil); !isErr || !strings.Contains(out, "bozuk") {
		t.Errorf("%q", out)
	}
}

// Açılışta önceki bir çökmeden kalan geçici dosyalar silinir; not dosyasına ve başka dosyalara dokunulmaz. Yazımdan sonra klasörde geçici dosya kalmaz.
func TestStaleTempFilesAreRemovedOnStartAndNoneRemainAfterWrites(t *testing.T) {
	dir := t.TempDir()
	stale := []string{".notes-123.tmp", ".notes-abc.tmp"}
	keep := []string{"notes.json", "baska.tmp", ".notes-x.txt"}
	for _, name := range append(append([]string{}, stale...), keep...) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Yalnız 10 dakikadan eski olanlar silinir: taze geçici dosya başka bir sürecin sürmekte olan yazımı olabilir.
	old := time.Now().Add(-time.Hour)
	for _, name := range stale {
		if err := os.Chtimes(filepath.Join(dir, name), old, old); err != nil {
			t.Fatal(err)
		}
	}
	fresh := filepath.Join(dir, ".notes-taze.tmp")
	if err := os.WriteFile(fresh, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := connect(t, dir)
	if _, err := os.Stat(fresh); err != nil {
		t.Errorf("taze geçici dosya silinmemeli: %v", err)
	}
	_ = os.Remove(fresh)
	for _, name := range stale {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Errorf("%s silinmeliydi: %v", name, err)
		}
	}
	for _, name := range keep {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("%s kalmalıydı: %v", name, err)
		}
	}
	for i := 0; i < 3; i++ {
		if _, isErr := call(t, s, "notes_add", map[string]any{"title": "t", "body": "b"}); isErr {
			t.Fatal("ekleme başarısız")
		}
	}
	leftovers, _ := filepath.Glob(filepath.Join(dir, ".notes-*.tmp"))
	if len(leftovers) != 0 {
		t.Errorf("yazımdan sonra geçici dosya kalmamalı: %v", leftovers)
	}
	info, err := os.Stat(filepath.Join(dir, FileName))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("not dosyası 0600 olmalı: %v %v", info, err)
	}
}
