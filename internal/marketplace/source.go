package marketplace

import (
	"context"
	"errors"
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
	// Teams ekip kayıt defterleridir (git); nil ise yalnız yerleşik ve yerel kaynaklar vardır.
	Teams *Teams
	// External doğrulanmamış dış kaynakların (Docker Hub, MCP Registry) ayarlarıdır; sıfır değer: ikisi de kapalı.
	External ExternalConfig
	// Builtin yerleşik tarif dosya sistemidir (kökü "builtin" klasörünü içerir); boşsa ikiliye gömülü olan kullanılır (testler içindir).
	Builtin fs.FS
}

// Registry kaynakları birleştirir: arama ve ayrıntı bunun üzerinden yapılır.
type Registry struct {
	cfg       Config
	externals *externals

	mu sync.Mutex
	// Yerleşik tarifler: gömülü dosya sisteminden sayılır (önbellek klasöründen DEĞİL); her paketin gömülü özeti bir kez hesaplanır.
	builtinNames   []string
	builtinDigests map[string]string
	builtinReady   bool
	// builtinErr son hazırlık denemesinin hatasıdır; her çağrıda yeniden hesaplanır (geçici bir sorun kalıcı olmaz).
	builtinErr error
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
	return &Registry{cfg: cfg, externals: newExternals(cfg.External, cfg.CacheDir)}
}

// entry bir kaynaktaki tek bir paket klasörüdür.
type entry struct {
	source sourceInfo
	dir    string
	// name klasör adıdır (bildirim okunamazsa listelemede ad olarak kullanılır).
	name string
	// problem doluysa klasör okunmaz, bu sorunla geçersiz listelenir (ör. kök klasörde bildirim).
	problem string
	// wantDigest yerleşik paketin gömülü özetidir (ya da ekip dizinindeki özet); klasörün özeti buna eşit olmalıdır. digestMessage uyuşmazlıkta gösterilen sorundur (boşsa yerleşik iletisi).
	wantDigest    string
	digestMessage string
	// wantName ve wantVersion ekip dizinindeki girdinin adı ve sürümüdür; paket bildirimi bunlarla aynı olmalıdır.
	wantName    string
	wantVersion string
}

// BuiltinError yerleşik tariflerin hazırlanamadığını bildirir (ör. önbellek klasörü oluşturulamadı); nil ise sorun yok. Bu durumda kayıt yalnız yerel kaynaklarla çalışır.
func (r *Registry) BuiltinError() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.builtinErr
}

// prepareBuiltin gömülü tarifleri sayar ve CacheDir/builtin altındaki açılmış kopyaları gömülüyle doğrular: özet eşit değilse (elle değişmiş, eksik, fazladan dosya, bağ) kopya silinip yeniden
// açılır; gömülüde olmayan klasörler silinir. Yalnız gömülüde bulunan paketler döner. Önbellek klasörü kurulamazsa yerleşik liste boş kalır (yerel kaynaklar çalışmaya devam eder).
func (r *Registry) prepareBuiltin() ([]entry, error) {
	if r.cfg.CacheDir == "" || !filepath.IsAbs(r.cfg.CacheDir) {
		return nil, fmt.Errorf("pazar yeri önbellek klasörü mutlak bir yol olmalı: %q", r.cfg.CacheDir)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.builtinErr = nil
	if !r.builtinReady {
		digests := map[string]string{}
		var names []string
		items, err := fs.ReadDir(r.cfg.Builtin, "builtin")
		if err != nil {
			r.builtinErr = fmt.Errorf("gömülü yerleşik tarifler okunamadı: %w", err)
			return nil, nil
		}
		for _, item := range items {
			if !item.IsDir() {
				continue
			}
			digest, err := DigestFS(r.cfg.Builtin, "builtin/"+item.Name())
			if err != nil {
				r.builtinErr = fmt.Errorf("yerleşik %s özeti alınamadı: %w", item.Name(), err)
				return nil, nil // hepsi ya da hiçbiri: kısmi liste kalıcılaşmaz, sonraki çağrı yeniden dener
			}
			names = append(names, item.Name())
			digests[item.Name()] = digest
		}
		sort.Strings(names)
		r.builtinNames, r.builtinDigests, r.builtinReady = names, digests, true
	}
	root := filepath.Join(r.cfg.CacheDir, "builtin")
	if err := os.MkdirAll(root, 0o755); err != nil {
		r.builtinErr = fmt.Errorf("yerleşik tarif klasörü oluşturulamadı: %w", causeOf(err))
		return nil, nil
	}
	// Silme işlemlerinden önce kök gerçek bir klasör olmalı: sembolik bağ başka bir klasörün çocuklarını sildirirdi.
	if info, err := os.Lstat(root); err != nil || !info.IsDir() {
		r.builtinErr = errors.New("yerleşik tarif klasörü gerçek bir klasör olmalı (sembolik bağ ya da dosya olamaz)")
		return nil, nil
	}
	removeUnknown(root, r.builtinDigests)
	var out []entry
	for _, name := range r.builtinNames {
		dest := filepath.Join(root, name)
		if err := r.ensureExtracted(name, dest); err != nil {
			r.builtinErr = err
			continue
		}
		out = append(out, entry{source: builtinSource, dir: dest, name: name, wantDigest: r.builtinDigests[name]})
	}
	return out, nil
}

// removeUnknown önbellekte gömülüde olmayan her şeyi siler (eski sürümden kalan ya da elle eklenen klasörler yerleşik sayılmaz).
func removeUnknown(root string, known map[string]string) {
	children, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, child := range children {
		if _, ok := known[child.Name()]; !ok {
			_ = os.RemoveAll(filepath.Join(root, child.Name()))
		}
	}
}

// ensureExtracted açılmış kopyanın özetini gömülüyle karşılaştırır; eşit değilse kopyayı silip yeniden açar.
func (r *Registry) ensureExtracted(name, dest string) error {
	want := r.builtinDigests[name]
	if info, err := os.Lstat(dest); err == nil && info.IsDir() {
		if got, err := Digest(dest); err == nil && got == want {
			return nil
		}
	}
	if err := os.RemoveAll(dest); err != nil {
		return fmt.Errorf("yerleşik %s kopyası temizlenemedi: %w", name, causeOf(err))
	}
	if err := extractEmbedded(r.cfg.Builtin, "builtin/"+name, dest); err != nil {
		return fmt.Errorf("yerleşik %s açılamadı: %w", name, causeOf(err))
	}
	if got, err := Digest(dest); err != nil || got != want {
		return fmt.Errorf("yerleşik %s açıldıktan sonra özeti gömülüyle eşleşmiyor", name)
	}
	return nil
}

// extractEmbedded gömülü bir klasörü hedefe yazar.
func extractEmbedded(source fs.FS, from, to string) error {
	return fs.WalkDir(source, from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(p, from), "/")
		target := filepath.Join(to, filepath.FromSlash(rel))
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := fs.ReadFile(source, p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}

// hasManifest klasörde bir paket bildirimi dosyası olup olmadığını söyler.
func hasManifest(dir string) bool {
	_, err := findManifest(dir)
	return err == nil
}

// scanRoot bir yerel kök klasörü tarar. Kök bir paket DEĞİL, paketlerin kabıdır: her alt klasör bir paket adayıdır. Kökün kendisinde bildirim varsa o yok sayılır ve bunu söyleyen
// geçersiz bir satır listelenir (kullanıcı yanlış klasörü eklediğini görür). Gizli klasörler atlanır; sembolik bağ olan alt klasör "sembolik bağ kabul edilmez" sorunuyla listelenir.
func scanRoot(source sourceInfo, root string) []entry {
	var out []entry
	// Kök klasörün kendisi sembolik bağ olabilir (geliştirme klasörü): çözülür, içindeki bağlar yine reddedilir.
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	if hasManifest(root) {
		out = append(out, entry{source: source, dir: root, name: filepath.Base(root),
			problem: "yerel kaynak klasörünün kendisinde paket bildirimi var ve yok sayıldı: kaynak klasör paketlerin kabıdır, paketi bir alt klasöre koy"})
	}
	children, err := os.ReadDir(root)
	if err != nil {
		return out
	}
	sort.Slice(children, func(i, j int) bool { return children[i].Name() < children[j].Name() })
	for _, child := range children {
		if strings.HasPrefix(child.Name(), ".") {
			continue
		}
		dir := filepath.Join(root, child.Name())
		switch {
		case child.Type()&fs.ModeSymlink != 0:
			out = append(out, entry{source: source, dir: dir, name: child.Name(), problem: "sembolik bağ kabul edilmez: paket klasörü gerçek bir klasör olmalı"})
		case child.IsDir() && hasManifest(dir):
			out = append(out, entry{source: source, dir: dir, name: child.Name()})
		}
	}
	return out
}

// entries tüm kaynaklardaki paket klasörlerini döner (yerleşik, varsayılan yerel klasör, kullanıcının eklediği klasörler; aynı klasör iki kez sayılmaz).
func (r *Registry) entries(ctx context.Context) ([]entry, error) {
	out, err := r.prepareBuiltin()
	if err != nil {
		return nil, err
	}
	roots := []string{}
	if r.cfg.LocalDir != "" {
		roots = append(roots, r.cfg.LocalDir)
	}
	roots = append(roots, r.addedLocalDirs(ctx)...)
	seen := map[string]bool{}
	for _, root := range roots {
		for _, e := range scanRoot(localSource, filepath.Clean(root)) {
			if seen[e.dir] {
				continue
			}
			seen[e.dir] = true
			out = append(out, e)
		}
	}
	if r.cfg.Teams != nil {
		out = append(out, r.cfg.Teams.entries(ctx)...)
	}
	return out, nil
}

// Teams ekip kayıt defteri yöneticisidir (yapılandırılmadıysa nil).
func (r *Registry) Teams() *Teams { return r.cfg.Teams }

// TeamWarnings son çekmesi başarısız olan ekip kayıt defterlerinin uyarılarıdır; ajanların gördüğü arama yanıtı için SABİT iletilerdir (ayrıntı yalnız panelde: Teams.Warnings(ctx, true)).
func (r *Registry) TeamWarnings(ctx context.Context) []string {
	if r.cfg.Teams == nil {
		return nil
	}
	return r.cfg.Teams.Warnings(ctx, false)
}

// SourceExists bir kaynak kimliğinin hâlâ yapılandırılmış olup olmadığını söyler (kaldırılan ekip kayıt defterinin kurulu örnekleri "kaynak kaldırıldı" gösterir).
func (r *Registry) SourceExists(ctx context.Context, source string) bool {
	if r.cfg.Teams == nil {
		return !IsTeamSource(source)
	}
	return r.cfg.Teams.SourceExists(ctx, source)
}

// AutoApproveFor kaynağın ekip kayıt defterinde kendiliğinden onay açıksa kayıt defteri KİMLİĞİNİ (tr_<12 hex>) ve true döner.
func (r *Registry) AutoApproveFor(ctx context.Context, source string) (string, bool) {
	if r.cfg.Teams == nil {
		return "", false
	}
	return r.cfg.Teams.AutoApprove(ctx, source)
}

// addedLocalDirs kullanıcının eklediği yerel klasörleri KULLANIM ANINDA yeniden çözerek döner: sembolik bağı çözülünce kök dizine ("/") ya da ev klasörünün kendisine giden bir kök atlanır (ekleme anında
// reddedilen biçimler, sonradan bir bağla oraya çevrilemez).
func (r *Registry) addedLocalDirs(ctx context.Context) []string {
	if r.cfg.LocalDirs == nil {
		return nil
	}
	home, _ := os.UserHomeDir()
	if resolved, err := filepath.EvalSymlinks(home); err == nil {
		home = resolved
	}
	var out []string
	for _, root := range r.cfg.LocalDirs(ctx) {
		real := filepath.Clean(root)
		if resolved, err := filepath.EvalSymlinks(real); err == nil {
			real = resolved
		}
		if real == string(filepath.Separator) || (home != "" && real == filepath.Clean(home)) {
			continue
		}
		out = append(out, root)
	}
	return out
}

// DataDir AgentShell veri klasörüdür (önbellek klasörünün üstü); belirlenemezse boştur.
func (r *Registry) DataDir() string {
	if r.cfg.CacheDir == "" {
		return ""
	}
	return filepath.Dir(r.cfg.CacheDir)
}

// Roots yerel kaynak klasörlerini (varsayılan ve kullanıcının eklediği) temizlenmiş mutlak yollarıyla döner. Yollar yalnız panele verilir (ajan uçlarına değil).
func (r *Registry) Roots(ctx context.Context) []string {
	var roots []string
	if r.cfg.LocalDir != "" {
		roots = append(roots, filepath.Clean(r.cfg.LocalDir))
	}
	for _, root := range r.addedLocalDirs(ctx) {
		roots = append(roots, filepath.Clean(root))
	}
	seen := map[string]bool{}
	out := roots[:0]
	for _, root := range roots {
		if !seen[root] {
			seen[root] = true
			out = append(out, root)
		}
	}
	return out
}
