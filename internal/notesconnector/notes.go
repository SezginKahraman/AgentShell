// Package notesconnector yerleşik "agentshell/notes" paketinin MCP sunucusudur: agentshell ikilisinin gizli `connector-notes` alt komutu olarak stdio üzerinden çalışır, ek kurulum
// gerektirmez. Notlar çalışma klasöründeki (kurulu örneğin klasörü) notes.json dosyasında durur. Bu paket başkalarının kendi stdio bağlayıcısını yazarken kopyalayabileceği
// en küçük örnektir: araçlar tek yerde tanımlı, yazan araçlar (notes_add, notes_delete) paket bildiriminde tools.writes olarak işaretli.
package notesconnector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Sınırlar: en çok 1000 not, gövde en çok 16 KiB (bayt), başlık en çok 200 karakter.
const (
	MaxNotes      = 1000
	MaxBodyBytes  = 16 << 10
	MaxTitleRunes = 200
	// FileName notların saklandığı dosyadır (çalışma klasöründe).
	FileName = "notes.json"
)

// Note tek bir nottur.
type Note struct {
	ID        int       `json:"id"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}

type document struct {
	NextID int    `json:"next_id"`
	Notes  []Note `json:"notes"`
}

// store notları dosyada tutar; her işlem dosyayı okur ve (değiştiyse) atomik olarak yazar, böylece süreç düşse de dosya bozulmaz.
type store struct {
	mu   sync.Mutex
	path string
}

func (s *store) load() (document, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return document{NextID: 1}, nil
	}
	if err != nil {
		return document{}, fmt.Errorf("not dosyası okunamadı: %v", err)
	}
	var doc document
	if err := json.Unmarshal(data, &doc); err != nil {
		return document{}, fmt.Errorf("not dosyası bozuk: %v", err)
	}
	if doc.NextID < 1 {
		doc.NextID = 1
	}
	return doc, nil
}

func (s *store) save(doc document) error {
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.path)
	tmp, err := os.CreateTemp(dir, tempPrefix+"*"+tempSuffix)
	if err != nil {
		return fmt.Errorf("not dosyası yazılamadı: %v", err)
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.Write(data); err == nil {
		err = tmp.Chmod(0o600)
	}
	// Geçici dosyanın içeriği diske inmeden yeniden adlandırılmaz: çökme, yeni adla boş ya da yarım dosya bırakmasın.
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("not dosyası yazılamadı: %v", err)
	}
	// Klasör kaydı rename'den önce ve sonra diske iner (geçici dosya girdisi ve yeni ad kalıcı olsun).
	if err = syncDir(dir); err != nil {
		return fmt.Errorf("not klasörü eşitlenemedi: %v", err)
	}
	if err = os.Rename(tmp.Name(), s.path); err != nil {
		return fmt.Errorf("not dosyası yazılamadı: %v", err)
	}
	if err = syncDir(dir); err != nil {
		return fmt.Errorf("not klasörü eşitlenemedi: %v", err)
	}
	return nil
}

// Geçici dosya adı: .notes-<rastgele>.tmp (yarım kalan yazımların artıkları açılışta silinir).
const (
	tempPrefix = ".notes-"
	tempSuffix = ".tmp"
)

// syncDir bir klasörün girdilerini diske indirir.
func syncDir(dir string) error {
	handle, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer handle.Close()
	return handle.Sync()
}

// staleTempAge açılışta silinecek geçici dosyanın en küçük yaşıdır: başka bir sürecin (örtüşen yeniden başlatma) sürmekte olan yazımının geçici dosyası silinmez.
const staleTempAge = 10 * time.Minute

// removeStaleTemps açılışta önceki bir çökmeden kalan ESKİ geçici dosyaları siler (yalnız düz dosyalar ve en az staleTempAge yaşında olanlar; not dosyasına dokunulmaz).
func removeStaleTemps(dir string) {
	matches, _ := filepath.Glob(filepath.Join(dir, tempPrefix+"*"+tempSuffix))
	for _, path := range matches {
		if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() && time.Since(info.ModTime()) >= staleTempAge {
			_ = os.Remove(path)
		}
	}
}

type none struct{}

type getInput struct {
	ID int `json:"id" jsonschema:"notun kimliği (notes_list verir)"`
}

type addInput struct {
	Title string `json:"title" jsonschema:"not başlığı (en çok 200 karakter)"`
	Body  string `json:"body" jsonschema:"not metni (en çok 16 KiB)"`
}

func text(value any) *mcp.CallToolResult {
	encoded, _ := json.Marshal(value)
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(encoded)}}}
}

// NewServer dir klasöründe not tutan MCP sunucusunu kurur. Araçlar: notes_list, notes_get (okur), notes_add, notes_delete (yazar).
func NewServer(dir string) *mcp.Server {
	removeStaleTemps(dir)
	st := &store{path: filepath.Join(dir, FileName)}
	server := mcp.NewServer(&mcp.Implementation{Name: "agentshell-notes", Version: "1"}, nil)
	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true}
	mcp.AddTool(server, &mcp.Tool{Name: "notes_list", Description: "Notların kimlik, başlık ve oluşturulma zamanını listeler (metin yok; notes_get verir).", Annotations: readOnly},
		func(ctx context.Context, req *mcp.CallToolRequest, in none) (*mcp.CallToolResult, none, error) {
			st.mu.Lock()
			defer st.mu.Unlock()
			doc, err := st.load()
			if err != nil {
				return nil, none{}, err
			}
			type row struct {
				ID        int       `json:"id"`
				Title     string    `json:"title"`
				CreatedAt time.Time `json:"created_at"`
			}
			rows := make([]row, 0, len(doc.Notes))
			for _, note := range doc.Notes {
				rows = append(rows, row{note.ID, note.Title, note.CreatedAt})
			}
			return text(rows), none{}, nil
		})
	mcp.AddTool(server, &mcp.Tool{Name: "notes_get", Description: "Bir notun tam metnini verir.", Annotations: readOnly},
		func(ctx context.Context, req *mcp.CallToolRequest, in getInput) (*mcp.CallToolResult, none, error) {
			st.mu.Lock()
			defer st.mu.Unlock()
			doc, err := st.load()
			if err != nil {
				return nil, none{}, err
			}
			for _, note := range doc.Notes {
				if note.ID == in.ID {
					return text(note), none{}, nil
				}
			}
			return nil, none{}, fmt.Errorf("not bulunamadı: %d", in.ID)
		})
	mcp.AddTool(server, &mcp.Tool{Name: "notes_add", Description: "Yeni bir not ekler (en çok 1000 not, gövde en çok 16 KiB). Yazan araç: kullanıcı onayı gerekebilir."},
		func(ctx context.Context, req *mcp.CallToolRequest, in addInput) (*mcp.CallToolResult, none, error) {
			if in.Title == "" || utf8.RuneCountInString(in.Title) > MaxTitleRunes {
				return nil, none{}, fmt.Errorf("başlık boş olamaz ve en çok %d karakter olabilir", MaxTitleRunes)
			}
			if len(in.Body) > MaxBodyBytes {
				return nil, none{}, fmt.Errorf("not metni en çok %d bayt olabilir (şu an %d)", MaxBodyBytes, len(in.Body))
			}
			st.mu.Lock()
			defer st.mu.Unlock()
			doc, err := st.load()
			if err != nil {
				return nil, none{}, err
			}
			if len(doc.Notes) >= MaxNotes {
				return nil, none{}, fmt.Errorf("en çok %d not tutulur; önce biri silinmeli", MaxNotes)
			}
			note := Note{ID: doc.NextID, Title: in.Title, Body: in.Body, CreatedAt: time.Now().UTC()}
			doc.NextID++
			doc.Notes = append(doc.Notes, note)
			if err = st.save(doc); err != nil {
				return nil, none{}, err
			}
			return text(map[string]any{"id": note.ID}), none{}, nil
		})
	mcp.AddTool(server, &mcp.Tool{Name: "notes_delete", Description: "Bir notu siler. Yazan araç: kullanıcı onayı gerekebilir."},
		func(ctx context.Context, req *mcp.CallToolRequest, in getInput) (*mcp.CallToolResult, none, error) {
			st.mu.Lock()
			defer st.mu.Unlock()
			doc, err := st.load()
			if err != nil {
				return nil, none{}, err
			}
			for i, note := range doc.Notes {
				if note.ID != in.ID {
					continue
				}
				doc.Notes = append(doc.Notes[:i], doc.Notes[i+1:]...)
				if err = st.save(doc); err != nil {
					return nil, none{}, err
				}
				return text(map[string]any{"deleted": in.ID}), none{}, nil
			}
			return nil, none{}, fmt.Errorf("not bulunamadı: %d", in.ID)
		})
	return server
}

// Run çalışma klasöründe notları tutan sunucuyu stdin/stdout üzerinden istemci bağlantıyı kapatana ya da ctx bitene dek çalıştırır (`agentshell connector-notes`).
func Run(ctx context.Context) error {
	dir, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("çalışma klasörü bulunamadı: %v", err)
	}
	return NewServer(dir).Run(ctx, &mcp.StdioTransport{})
}
