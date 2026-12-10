package marketplace

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/agentshell/agentshell/packages"
)

// Kaynak kimlikleri ve güven rozetleri. Yerleşik ve yerel kaynaklar doğrulanmış sayılır (arama sonuçlarında önce gelir); ham imaj ve topluluk kaynakları (M3) doğrulanmamıştır.
const (
	SourceBuiltin = "builtin"
	SourceLocal   = "local"
)

type sourceInfo struct {
	ID       string
	Label    string
	Verified bool
	// Rank doğrulanmış kaynaklar arasındaki sırayı verir (küçük önce).
	Rank int
}

var (
	builtinSource = sourceInfo{SourceBuiltin, "Yerleşik", true, 0}
	localSource   = sourceInfo{SourceLocal, "Yerel", true, 1}
)

// Config kaynak kaydının ayarlarıdır.
type Config struct {
	// CacheDir yerleşik tariflerin diske açıldığı klasördür (zorunlu, mutlak yol); kurulum ve doğrulama dosya sistemi üzerinde çalıştığı için gömülü tarifler buraya açılır.
	CacheDir string
	// LocalDir varsayılan yerel kaynaktır (boşsa ~/.agentshell/packages). LocalDirs kullanıcının eklediği ek klasörleri döner (marketplace_local_dirs ayarı).
	LocalDir  string
	LocalDirs func(ctx context.Context) []string
	// Builtin yerleşik tarif dosya sistemidir (kökü "builtin" klasörünü içerir); boşsa ikiliye gömülü olan kullanılır (testler içindir).
	Builtin fs.FS
}

// Registry kaynakları birleştirir: arama ve ayrıntı bunun üzerinden yapılır.
type Registry struct {
	cfg  Config
	once sync.Once
	err  error
}

// NewRegistry bir kayıt kurar. Dosya sistemine dokunmaz; yerleşik tarifler ilk kullanımda CacheDir'e açılır.
func NewRegistry(cfg Config) *Registry {
	if cfg.LocalDir == "" {
		if home, err := os.UserHomeDir(); err == nil {
			cfg.LocalDir = filepath.Join(home, ".agentshell", "packages")
		}
	}
	if cfg.Builtin == nil {
		cfg.Builtin = packages.Builtin
	}
	return &Registry{cfg: cfg}
}

// entry bir kaynaktaki tek bir paket klasörüdür.
type entry struct {
	source sourceInfo
	dir    string
	// name klasör adıdır (bildirim okunamazsa listelemede ad olarak kullanılır).
	name string
}

// extractBuiltin gömülü tarifleri CacheDir/builtin/<ad> altına açar: dosyalar gömülü içerikle aynı olur, fazlalık dosyalar kaldırılır (özet gömülü içerikle eşleşir).
func (r *Registry) extractBuiltin() error {
	r.once.Do(func() {
		if r.cfg.CacheDir == "" || !filepath.IsAbs(r.cfg.CacheDir) {
			r.err = fmt.Errorf("pazar yeri önbellek klasörü mutlak bir yol olmalı: %q", r.cfg.CacheDir)
			return
		}
		root := filepath.Join(r.cfg.CacheDir, "builtin")
		if r.err = os.MkdirAll(root, 0o755); r.err != nil {
			return
		}
		entries, err := fs.ReadDir(r.cfg.Builtin, "builtin")
		if err != nil {
			r.err = err
			return
		}
		for _, item := range entries {
			if !item.IsDir() {
				continue
			}
			if r.err = syncDir(r.cfg.Builtin, "builtin/"+item.Name(), filepath.Join(root, item.Name())); r.err != nil {
				return
			}
		}
	})
	return r.err
}

// syncDir bir gömülü klasörü hedefe yazar ve hedefte gömülüde olmayan dosyaları siler.
func syncDir(source fs.FS, from, to string) error {
	want := map[string]bool{}
	err := fs.WalkDir(source, from, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(path, from), "/")
		target := filepath.Join(to, filepath.FromSlash(rel))
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := fs.ReadFile(source, path)
		if err != nil {
			return err
		}
		want[target] = true
		if current, readErr := os.ReadFile(target); readErr == nil && string(current) == string(data) {
			return nil
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		return err
	}
	return filepath.WalkDir(to, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || want[path] {
			return nil
		}
		return os.Remove(path)
	})
}

// hasManifest klasörde bir paket bildirimi dosyası olup olmadığını söyler.
func hasManifest(dir string) bool {
	_, err := findManifest(dir)
	return err == nil
}

// scanRoot bir yerel kök klasörü tarar: klasörün kendisi bir paketse o, ayrıca bildirimi olan her alt klasör bir pakettir. Gizli klasörler atlanır.
func scanRoot(source sourceInfo, root string) []entry {
	var out []entry
	if hasManifest(root) {
		out = append(out, entry{source: source, dir: root, name: filepath.Base(root)})
	}
	children, err := os.ReadDir(root)
	if err != nil {
		return out
	}
	sort.Slice(children, func(i, j int) bool { return children[i].Name() < children[j].Name() })
	for _, child := range children {
		if !child.IsDir() || strings.HasPrefix(child.Name(), ".") {
			continue
		}
		dir := filepath.Join(root, child.Name())
		if hasManifest(dir) {
			out = append(out, entry{source: source, dir: dir, name: child.Name()})
		}
	}
	return out
}

// entries tüm kaynaklardaki paket klasörlerini döner (yerleşik, varsayılan yerel klasör, kullanıcının eklediği klasörler; aynı klasör iki kez sayılmaz).
func (r *Registry) entries(ctx context.Context) ([]entry, error) {
	var out []entry
	if err := r.extractBuiltin(); err != nil {
		return nil, err
	}
	builtinRoot := filepath.Join(r.cfg.CacheDir, "builtin")
	children, err := os.ReadDir(builtinRoot)
	if err != nil {
		return nil, err
	}
	for _, child := range children {
		if child.IsDir() {
			out = append(out, entry{source: builtinSource, dir: filepath.Join(builtinRoot, child.Name()), name: child.Name()})
		}
	}
	roots := []string{}
	if r.cfg.LocalDir != "" {
		roots = append(roots, r.cfg.LocalDir)
	}
	if r.cfg.LocalDirs != nil {
		roots = append(roots, r.cfg.LocalDirs(ctx)...)
	}
	seen := map[string]bool{}
	for _, root := range roots {
		clean := filepath.Clean(root)
		for _, e := range scanRoot(localSource, clean) {
			if seen[e.dir] {
				continue
			}
			seen[e.dir] = true
			out = append(out, e)
		}
	}
	return out, nil
}
