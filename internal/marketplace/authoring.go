package marketplace

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Yazım kiti (M4a): başka ekiplerin yapay zekâlarının paket yazması, denetlemesi, denemesi ve paketlemesi için araçların ortak uygulaması. Hem MCP araçları hem HTTP uçları hem de (M4b) `agentshell pkg`
// komutu bunu çağırır. Her araç YALNIZ yerel kaynak klasörlerindeki (varsayılan ~/.agentshell/packages ve kullanıcının Yerel'e eklediği klasörler) paketlere dokunur; başka yol hiçbir şey okunmadan
// reddedilir, böylece araçlar hata iletileri üzerinden rastgele dosya okumak için kullanılamaz.

// Yazım hataları.
var (
	// ErrOutsideLocalRoots yolun yerel paket klasörlerinin dışında kaldığını söyler (hiçbir şey okunmaz).
	ErrOutsideLocalRoots = errors.New("Yol yerel paket klasörlerinin dışında")
	// ErrAuthoringExists var olan bir yerel paketin üzerine yazılmadığını söyler.
	ErrAuthoringExists = errors.New("Bu adda yerel paket zaten var")
	// ErrAuthoringNotFound yerel kaynakta böyle bir paket klasörü olmadığını söyler.
	ErrAuthoringNotFound = errors.New("Yerel kaynakta böyle bir paket yok")
	// ErrAuthoringUnavailable yazım araçlarının yapılandırılmadığını söyler (onay deposu yok).
	ErrAuthoringUnavailable = errors.New("yazım araçları yapılandırılmadı")
	// ErrChangedAfterApproval onaylanan paket özeti ile çalıştırılacak kopyanın özeti arasında fark olduğunu söyler.
	ErrChangedAfterApproval = errors.New("Paket onaydan sonra değişti; yeniden onay gerekiyor")
	// ErrAuthoringPendingFull bekleyen yazım onayı sınırı dolduğunda ajana verilen sabit iletidir.
	ErrAuthoringPendingFull = errors.New("Çok fazla bekleyen yazım onayı var; kullanıcı panelden bazılarını onaylayıp reddedene dek yeni istek açılamaz")
	// ErrUnknownTest böyle bir deneme kurulumu olmadığını söyler.
	ErrUnknownTest = errors.New("deneme kurulumu bulunamadı")
	// ErrAuthoringSecret deneme kurulumunda ajanın gizli değer vermesini reddeder.
	ErrAuthoringSecret = errors.New("Gizli değerler panelden girilir")
)

// AuthoringProblem bir doğrulama sorunudur: alan yolu, Türkçe ileti ve (yaygın sorunlarda) yapay zekânın uygulayabileceği tek satırlık düzeltme ipucu.
type AuthoringProblem struct {
	Path    string `json:"path"`
	Message string `json:"message"`
	Fix     string `json:"fix,omitempty"`
}

// SchemaURL paket bildirimi şemasının yoludur (gömülü schema.json).
const SchemaURL = "/api/marketplace/schema"

// authoringPathPattern bir paket ADINI (yayıncı/ad ya da klasör adı) tanır.
var authoringNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*(?:/[a-z0-9][a-z0-9-]*)?$`)

// roots yerel kaynak klasörlerini döner (temiz, mutlak).
func (s *Service) localRoots(ctx context.Context) []string {
	return s.cfg.Registry.Roots(ctx)
}

// resolvedRoots köklerin hem yazıldığı hem sembolik bağları çözülmüş hâlini döner (macOS'ta /var ve /private/var aynı yerdir).
func resolvedRoots(roots []string) [][2]string {
	out := make([][2]string, 0, len(roots))
	for _, root := range roots {
		real := root
		if r, err := filepath.EvalSymlinks(root); err == nil {
			real = r
		}
		out = append(out, [2]string{root, real})
	}
	return out
}

// lexicallyUnder p yolunun (temizlenmiş) bir kökün altında olup olmadığını dosya sistemine bakmadan söyler; hem yazılı hem çözülmüş kök denenir.
func lexicallyUnder(p string, roots [][2]string) bool {
	for _, pair := range roots {
		for _, root := range pair {
			if p != root && strings.HasPrefix(p, root+string(filepath.Separator)) {
				return true
			}
		}
	}
	return false
}

// hasDotDot yolda ".." öğesi olup olmadığını söyler (sembolik bağdan sonraki ".." başka yere işaret eder: hiç kabul edilmez).
func hasDotDot(p string) bool {
	for _, part := range strings.FieldsFunc(p, func(r rune) bool { return r == '/' || r == '\\' }) {
		if part == ".." {
			return true
		}
	}
	return false
}

// resolveAuthoringDir bir `path` değerini yerel bir paket klasörüne çözer: paket adı (yayıncı/ad ya da klasör adı; varsayılan yerel klasörde, bulunamazsa yerel paketlerin adlarında aranır) ya da
// bir yerel kökün DOĞRUDAN altındaki mutlak klasör yolu. ".." ve kökün dışına çıkan yol ya da sembolik bağ ErrOutsideLocalRoots olur; dışarıdaki hiçbir şey okunmaz.
func (s *Service) resolveAuthoringDir(ctx context.Context, path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" || strings.ContainsAny(path, "\x00") || hasDotDot(path) {
		return "", ErrOutsideLocalRoots
	}
	roots := resolvedRoots(s.localRoots(ctx))
	if len(roots) == 0 {
		return "", ErrOutsideLocalRoots
	}
	var candidate string
	if filepath.IsAbs(path) {
		candidate = filepath.Clean(path)
		if !lexicallyUnder(candidate, roots) {
			return "", ErrOutsideLocalRoots
		}
	} else {
		if !authoringNamePattern.MatchString(path) {
			return "", ErrOutsideLocalRoots
		}
		folder := strings.ReplaceAll(path, "/", "-")
		candidate = filepath.Join(roots[0][0], folder)
		if _, err := os.Lstat(candidate); err != nil {
			if found := s.findLocalPackageByName(ctx, path); found != "" {
				candidate = found
			}
		}
	}
	info, err := os.Lstat(candidate)
	if err != nil {
		return "", ErrAuthoringNotFound
	}
	real, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", ErrAuthoringNotFound
	}
	// Sembolik bağ ya da kök dışına çözülen yol: reddedilir (içeriği okunmadı).
	inside := false
	for _, pair := range roots {
		if filepath.Dir(real) == pair[1] {
			inside = true
		}
	}
	if !inside || (info.Mode()&os.ModeSymlink != 0) {
		return "", ErrOutsideLocalRoots
	}
	if stat, statErr := os.Stat(real); statErr != nil || !stat.IsDir() {
		return "", ErrAuthoringNotFound
	}
	return real, nil
}

// findLocalPackageByName yerel kaynaklardaki bir paketi bildirim adıyla bulur (klasör adı farklı olabilir); bulunamazsa boş.
func (s *Service) findLocalPackageByName(ctx context.Context, name string) string {
	entries, err := s.cfg.Registry.entries(ctx)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if e.source.ID != SourceLocal || e.problem != "" {
			continue
		}
		if pkg, _ := LoadManifest(e.dir); pkg != nil && pkg.Name == name {
			return e.dir
		}
	}
	return ""
}

// maxAuthoringFile yazım araçlarının okuduğu tek dosyanın (compose, server.json) üst sınırıdır.
const maxAuthoringFile = 1 << 20

// readAuthoringFile mutlak bir dosya yolunu yerel kökler içinde çözer ve okur: kök dışı, ".." ve sembolik bağ kaçışı hiçbir şey okunmadan ErrOutsideLocalRoots olur.
func (s *Service) readAuthoringFile(ctx context.Context, path string) ([]byte, error) {
	if path == "" || strings.ContainsAny(path, "\x00") || hasDotDot(path) || !filepath.IsAbs(path) {
		return nil, ErrOutsideLocalRoots
	}
	roots := resolvedRoots(s.localRoots(ctx))
	clean := filepath.Clean(path)
	if !lexicallyUnder(clean, roots) {
		return nil, ErrOutsideLocalRoots
	}
	real, err := filepath.EvalSymlinks(clean)
	if err != nil {
		return nil, fmt.Errorf("dosya bulunamadı")
	}
	inside := false
	for _, pair := range roots {
		if strings.HasPrefix(real, pair[1]+string(filepath.Separator)) {
			inside = true
		}
	}
	if !inside {
		return nil, ErrOutsideLocalRoots
	}
	// Kurulu örneklerin klasörü (gizli .env dosyaları orada) bir kök bu klasörü kapsasa bile asla okunmaz.
	if instances := s.cfg.InstancesDir; instances != "" {
		if resolved, resolveErr := filepath.EvalSymlinks(instances); resolveErr == nil {
			instances = resolved
		}
		if real == instances || strings.HasPrefix(real, instances+string(filepath.Separator)) {
			return nil, ErrOutsideLocalRoots
		}
	}
	info, err := os.Stat(real)
	if err != nil || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("düz bir dosya olmalı")
	}
	if info.Size() > maxAuthoringFile {
		return nil, fmt.Errorf("dosya en çok %d KiB olabilir", maxAuthoringFile>>10)
	}
	data, err := os.ReadFile(real)
	if err != nil {
		return nil, fmt.Errorf("dosya okunamadı")
	}
	return data, nil
}

// ValidateResult package_validate sonucudur. Valid yalnız statik denetimin sonucudur; DryRun yalnız istenirse dolar.
type ValidateResult struct {
	Name     string             `json:"name,omitempty"`
	Version  string             `json:"version,omitempty"`
	Digest   string             `json:"digest,omitempty"`
	Valid    bool               `json:"valid"`
	Problems []AuthoringProblem `json:"problems"`
	Warnings []string           `json:"warnings,omitempty"`
	DryRun   *DryRunResult      `json:"dry_run,omitempty"`
}

// staticValidate paketin STATİK denetimidir: şema (alan yollu Türkçe iletiler), parametre başvuruları, izinler (stdio komutları permissions.exec'te) ve compose ilkesi. Dosyaları diskten taze okur
// (önbellek yok: yazar dosyaları sürekli değiştirir).
func staticValidate(dir string) (*Package, []AuthoringProblem) {
	pkg, problems := LoadManifest(dir)
	if pkg != nil {
		problems = ValidatePackage(dir, pkg)
	}
	out := withFixes(problems)
	// Ayrılmış yayıncılar (yerleşik ve dış kaynaklar) arama sırasında "geçersiz" sayılır: yazar bunu liste görünümünden değil, doğrulamadan öğrensin (yazım araçları yalnız yerel kaynakta çalışır).
	if pkg != nil && (strings.HasPrefix(pkg.Name, "agentshell/") || isExternalName(pkg.Name)) {
		out = append(out, AuthoringProblem{Path: "name", Message: "agentshell/, dockerhub/ ve mcpregistry/ yayıncıları ayrılmıştır; yerel paket bu adları kullanamaz", Fix: "name alanında <yayıncı>/<ad> biçiminde, bu üç yayıncı dışında bir ad yaz (ör. acme/notlar)."})
	}
	return pkg, out
}

// withFixes sorunlara yapay zekânın uygulayabileceği düzeltme ipuçları ekler.
func withFixes(problems []Problem) []AuthoringProblem {
	out := make([]AuthoringProblem, len(problems))
	for i, problem := range problems {
		out[i] = AuthoringProblem{Path: problem.Path, Message: problem.Message, Fix: fixFor(problem)}
	}
	return out
}

// fixHints en yaygın sorunların (iletide geçen parça -> ipucu) listesidir; ilk eşleşen kullanılır.
var fixHints = []struct{ contains, fix string }{
	{"permissions.exec içinde yok", "permissions.exec listesine bu komutu tam olarak aynı yazımla ekle."},
	{"bir parametreye çözülmüyor", "parameters altına bu adla bir parametre ekle ya da ${...} başvurusunu kaldır."},
	{"requires.docker: true olmalı", "requires: {docker: true} ekle."},
	{"compose dosyasında böyle bir servis yok", "provides[].services listesini compose dosyasındaki servis adlarıyla eşle."},
	{"servisi bu yeteneğin services listesinde yok", "ready ve connection içindeki servis adını provides[].services listesindeki bir adla değiştir."},
	{"port yalnız 127.0.0.1 üzerinden", `ports girdisini "127.0.0.1::<konteyner portu>" ya da "127.0.0.1:${PORT}:<konteyner portu>" yap.`},
	{"dosya bulunamadı", "dosyayı paket klasörüne ekle ya da yolu düzelt (yol pakete göre göreli olmalı)."},
	{"bilinmeyen simge", "icon için izin verilen simgelerden birini yaz ya da pakete göre göreli bir .svg yolu ver."},
	{"komut satırına ya da adrese giremez", "gizli değeri env ya da headers içinde ${AD} ile ver."},
	{"yinelenen", "yinelenen girdiyi sil ya da yeniden adlandır."},
	{"zorunlu alan eksik", "eksik alanı ekle (şema: " + SchemaURL + ")."},
	{"bilinmeyen alan", "alan adını şemadaki izinli adlardan biriyle değiştir ya da sil (şema: " + SchemaURL + ")."},
	{"semver olmalı", "version alanını 1.2.0 gibi semver yaz."},
	{"<yayıncı>/<ad> biçiminde olmalı", "name alanını <yayıncı>/<ad> yaz (küçük harf, rakam, tire)."},
	{"YAML okunamadı", "agentshell-package.yaml geçerli YAML olmalı: girintileri ve iki noktaları denetle."},
	{"bildirim boş", "agentshell-package.yaml dosyasına paket bildirimini yaz (şema: " + SchemaURL + ")."},
	{"bulunamadı", "agentshell-package.yaml dosyasını paket klasörünün köküne koy."},
	{"tools.writes içinde", "checks içinde yazmayan bir araç seç ya da aracı tools.writes listesinden çıkarma."},
	{"seçenekler arasında değil", "varsayılan değeri choices listesindeki bir değerle eşleştir."},
}

func fixFor(problem Problem) string {
	for _, hint := range fixHints {
		if strings.Contains(problem.Message, hint.contains) {
			return hint.fix
		}
	}
	return ""
}

// stagedPackage çağrının başında BİR KEZ özel bir klasöre kopyalanmış pakettir. Çağrının bundan sonraki bütün adımları (statik denetim, özet, onay özeti, çalıştırma) yalnız bu kopyaya bakar; özgün klasör
// bir daha okunmaz. Böylece onay ile çalıştırma arasında özgün klasör değişse de çalışan şey onaylanan şeydir (TOCTOU kapanır).
type stagedPackage struct {
	// source özgün klasördür (yalnız package_pack'in "kopyalanacak klasör" çıktısı içindir; okunmaz).
	source string
	// dir özel kopyadır; kopyalanamadıysa boş.
	dir      string
	pkg      *Package
	problems []AuthoringProblem
	digest   string
}

// release özel kopyayı siler (salt okunur yapılmış ağaç önce yazılabilir kılınır).
func (st *stagedPackage) release() {
	if st != nil && st.dir != "" {
		makeTreeWritable(st.dir)
		_ = os.RemoveAll(st.dir)
		st.dir = ""
	}
}

// makeTreeReadOnly bir ağaçtaki her dosyanın ve klasörün yazma bitlerini kaldırır (chmod -R a-w): onaylanan kopya, aynı kullanıcının başka bir süreci tarafından yanlışlıkla ya da kasten değiştirilemesin
// (kurcalama özet doğrulamasıyla da yakalanır; bu ek bir savunmadır, kimlik doğrulama değildir).
func makeTreeReadOnly(root string) {
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry == nil || !(entry.IsDir() || entry.Type().IsRegular()) {
			return nil
		}
		if info, infoErr := entry.Info(); infoErr == nil {
			_ = os.Chmod(path, info.Mode().Perm()&^0o222)
		}
		return nil
	})
}

// makeTreeWritable kaldırma öncesi klasörleri ve dosyaları sahibi için yazılabilir yapar.
func makeTreeWritable(root string) {
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if entry == nil {
			return nil
		}
		if entry.IsDir() || entry.Type().IsRegular() {
			if info, infoErr := entry.Info(); infoErr == nil {
				_ = os.Chmod(path, info.Mode().Perm()|0o700)
			}
		}
		return nil
	})
}

// stagePackage path'i çözer ve paketi özel bir klasöre kopyalar; kopya üzerinde statik denetimi ve özeti yapar. Kopyalanamayan paket (boyut sınırı, sembolik bağ) özgün klasörün denetimiyle (yalnız sorun
// bildirmek için) sorunlu döner. Çağıran release eder.
func (s *Service) stagePackage(ctx context.Context, path string) (*stagedPackage, error) {
	source, err := s.resolveAuthoringDir(ctx, path)
	if err != nil {
		return nil, err
	}
	stage, err := s.makeTemp("authoring-")
	if err != nil {
		return nil, errors.New("geçici klasör oluşturulamadı")
	}
	st := &stagedPackage{source: source, dir: stage}
	if _, err = copyPackage(source, stage); err != nil {
		st.release()
		_, problems := staticValidate(source)
		if len(problems) == 0 {
			return nil, fmt.Errorf("paket kopyalanamadı: %s", s.Scrub(err.Error()))
		}
		st.problems = problems
		return st, nil
	}
	st.pkg, st.problems = staticValidate(stage)
	if digest, digestErr := Digest(stage); digestErr == nil {
		st.digest = digest
	} else {
		st.release()
		return nil, fmt.Errorf("özet alınamadı: %s", s.Scrub(digestErr.Error()))
	}
	makeTreeReadOnly(stage)
	return st, nil
}

// verify kopyanın özetinin onaylanan özetle aynı olduğunu denetler (kopya özeldir ama çalıştırmadan hemen önce yine doğrulanır).
func (st *stagedPackage) verify(want string) error {
	if st.dir == "" {
		return ErrChangedAfterApproval
	}
	got, err := Digest(st.dir)
	if err != nil || got != want {
		return ErrChangedAfterApproval
	}
	return nil
}

// ValidatePath package_validate'in statik kısmıdır: path'i çözer, kopya üzerinde paketi denetler, uyarıları ekler. Deneme çalıştırması (dry_run) ayrıca ValidateWithDryRun ile istenir. Dönen klasör özgün
// paket klasörüdür.
func (s *Service) ValidatePath(ctx context.Context, path string) (ValidateResult, string, *Package, error) {
	st, err := s.stagePackage(ctx, path)
	if err != nil {
		return ValidateResult{}, "", nil, err
	}
	defer st.release()
	return staticResult(st), st.source, st.pkg, nil
}

// staticResult kopyanın statik denetim sonucunu ValidateResult'a çevirir.
func staticResult(st *stagedPackage) ValidateResult {
	result := ValidateResult{Problems: st.problems, Valid: len(st.problems) == 0, Digest: st.digest}
	if result.Problems == nil {
		result.Problems = []AuthoringProblem{}
	}
	if st.pkg != nil {
		result.Name, result.Version = st.pkg.Name, st.pkg.Version
		result.Warnings = authoringWarnings(st.pkg)
	}
	return result
}

// authoringWarnings sorun olmayan ama yazarın bilmesi gereken durumları söyler.
func authoringWarnings(pkg *Package) []string {
	var out []string
	for _, capability := range pkg.Provides {
		if capability.Type == CapMCP && capability.MCP != nil && len(capability.MCP.Checks) == 0 {
			out = append(out, fmt.Sprintf("provides %q: checks yok; package_test bağlayıcının hazır olduğunu yalnız bağlantıyla doğrular (yazmayan bir aracı çağıran bir denetim ekle)", capability.ID))
		}
		if capability.Type == CapMCP && capability.MCP != nil && capability.MCP.Expose != "on_demand" && capability.MCP.Expose != "" {
			out = append(out, fmt.Sprintf("provides %q: expose %q araç listesini büyütür; çok araçlı sunucularda on_demand tercih et", capability.ID, capability.MCP.Expose))
		}
	}
	return out
}

// PackResult package_pack sonucudur: ekip kayıt defteri dizinine eklenecek girdi (YAML metni), kopyalanacak klasör, özet ve Türkçe not.
type PackResult struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Entry   string `json:"entry"`
	Folder  string `json:"folder"`
	Digest  string `json:"digest"`
	Note    string `json:"note"`
}

// PackNote paketleme sonucundaki sabit Türkçe nottur.
const PackNote = "Ekip deposuna eklemek için klasörü depodaki packages/<ad>/ altına kopyalayın, girdiyi index.yaml'a ekleyin ve kullanıcının onayıyla commit edip gönderin. AgentShell hiçbir zaman kendisi göndermez."

// Pack önce statik denetimi (kopya üzerinde) çalıştırır (sorun varsa durur), özeti hesaplar ve dizin girdisini üretir. Paketin dışına hiçbir şey yazmaz, git çalıştırmaz.
func (s *Service) Pack(ctx context.Context, path string) (PackResult, []AuthoringProblem, error) {
	st, err := s.stagePackage(ctx, path)
	if err != nil {
		return PackResult{}, nil, err
	}
	defer st.release()
	if len(st.problems) > 0 || st.pkg == nil {
		return PackResult{}, st.problems, nil
	}
	pkg := st.pkg
	short := pkg.Name[strings.Index(pkg.Name, "/")+1:]
	entry := fmt.Sprintf("- name: %s\n  version: %s\n  path: packages/%s\n  digest: %s\n", pkg.Name, pkg.Version, short, st.digest)
	return PackResult{Name: pkg.Name, Version: pkg.Version, Entry: entry, Folder: st.source, Digest: st.digest, Note: PackNote}, nil, nil
}
