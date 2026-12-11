package marketplace

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Paket sınırları: bir paket en çok bu kadar dosya, bayt ve klasör derinliği taşır. Aşan paket "paket çok büyük" sorunuyla listelenir ve hiç okunmaz.
const (
	MaxPackageFiles = 500
	MaxPackageBytes = 20 << 20
	MaxPackageDepth = 12
)

// digestSkip özetten (ve ağaç taramasından) çıkarılan adlardır: sürüm kontrolü ve işletim sistemi artıkları. Bildirim bu adlara başvuramaz (ResolveInside reddeder);
// böylece özet, başvurulan her dosyayı kapsar.
var digestSkip = map[string]bool{".git": true, ".DS_Store": true}

// pkgFile taranan bir paket dosyasıdır.
type pkgFile struct {
	Rel   string // "/" ayraçlı, paket köküne göre
	Size  int64
	ModNs int64
}

// pkgTree bir paket klasörünün taranmış hâlidir: düz dosyalar (sıralı), klasörler ve sembolik bağlar.
type pkgTree struct {
	Files    []pkgFile
	Dirs     []string
	Symlinks []string
}

func (t pkgTree) filePaths() []string {
	out := make([]string, len(t.Files))
	for i, f := range t.Files {
		out[i] = f.Rel
	}
	return out
}

func (t pkgTree) dirPaths() []string { return t.Dirs }

// TooBigError paketin sınırları aştığını söyler.
type TooBigError struct{ Reason string }

func (e *TooBigError) Error() string { return "paket çok büyük: " + e.Reason }

// readDirChunk bir klasörü parçalar hâlinde okur: sınır aşılınca devasa bir klasörün tamamı belleğe alınmaz.
const readDirChunk = 64

// walkFS bir dosya sistemi kökünü (os.DirFS ya da gömülü) tarar: sınırları uygular (her giriş sayılır: dosya, klasör, bağ), digestSkip adlarını atlar, sembolik bağları ve düz
// olmayan dosyaları ayrı toplar. Klasörler parça parça okunur.
func walkFS(fsys fs.FS, root string) (pkgTree, error) {
	var tree pkgTree
	var total int64
	entries := 0
	var visit func(dir, rel string, depth int) error
	visit = func(dir, rel string, depth int) error {
		handle, err := fsys.Open(dir)
		if err != nil {
			return err
		}
		defer handle.Close()
		reader, ok := handle.(fs.ReadDirFile)
		if !ok {
			return fmt.Errorf("%s klasör okunamıyor", rel)
		}
		for {
			chunk, readErr := reader.ReadDir(readDirChunk)
			for _, entry := range chunk {
				if digestSkip[entry.Name()] {
					continue
				}
				childRel := entry.Name()
				if rel != "" {
					childRel = rel + "/" + entry.Name()
				}
				if depth+1 > MaxPackageDepth {
					return &TooBigError{Reason: fmt.Sprintf("en çok %d klasör derinliği (%s)", MaxPackageDepth, childRel)}
				}
				entries++
				if entries > MaxPackageFiles {
					return &TooBigError{Reason: fmt.Sprintf("en çok %d giriş (dosya, klasör ve bağ dahil)", MaxPackageFiles)}
				}
				switch {
				case entry.Type()&fs.ModeSymlink != 0:
					tree.Symlinks = append(tree.Symlinks, childRel)
				case entry.IsDir():
					tree.Dirs = append(tree.Dirs, childRel)
					if err = visit(path.Join(dir, entry.Name()), childRel, depth+1); err != nil {
						return err
					}
				case !entry.Type().IsRegular():
					tree.Symlinks = append(tree.Symlinks, childRel) // aygıt, soket vb.: sembolik bağ gibi reddedilir
				default:
					info, infoErr := entry.Info()
					if infoErr != nil {
						return infoErr
					}
					total += info.Size()
					if total > MaxPackageBytes {
						return &TooBigError{Reason: fmt.Sprintf("en çok %d MiB", MaxPackageBytes>>20)}
					}
					tree.Files = append(tree.Files, pkgFile{Rel: childRel, Size: info.Size(), ModNs: info.ModTime().UnixNano()})
				}
			}
			if errors.Is(readErr, io.EOF) {
				return nil
			}
			if readErr != nil {
				return readErr
			}
		}
	}
	err := visit(root, "", 0)
	sort.Slice(tree.Files, func(i, j int) bool { return tree.Files[i].Rel < tree.Files[j].Rel })
	sort.Strings(tree.Dirs)
	sort.Strings(tree.Symlinks)
	return tree, err
}

// realDir paket klasörünü sembolik bağlardan arındırır (kendisi bir bağ olabilir: geliştirme klasörü).
func realDir(dir string) (string, error) {
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	return real, nil
}

// scanDir bir paket klasörünü taranır; sorunlar göreli yollarla bildirilir (sunucu yolu sızmaz).
func scanDir(dir string) (pkgTree, string, error) {
	real, err := realDir(dir)
	if err != nil {
		return pkgTree{}, "", errors.New("paket klasörü okunamadı")
	}
	tree, err := walkFS(os.DirFS(real), ".")
	return tree, real, scrubError(err, real)
}

// fingerprint taranmış ağacın ucuz parmak izidir (sıralı yol, boyut ve değişiklik zamanı): içerik okunmadan değişikliği anlatır.
func (t pkgTree) fingerprint() string {
	h := sha256.New()
	for _, f := range t.Files {
		fmt.Fprintf(h, "%s\x00%d\x00%d\n", f.Rel, f.Size, f.ModNs)
	}
	for _, d := range t.Dirs {
		fmt.Fprintf(h, "D%s\n", d)
	}
	for _, s := range t.Symlinks {
		fmt.Fprintf(h, "L%s\n", s)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// digestTree dosyaların içerik özetini üretir: sıralı göreli yol, boyut ve içerik üzerinde sha256 ("sha256:<hex>").
func digestTree(fsys fs.FS, root string, tree pkgTree) (string, error) {
	if len(tree.Symlinks) > 0 {
		return "", fmt.Errorf("sembolik bağ kabul edilmez: %s", tree.Symlinks[0])
	}
	hash := sha256.New()
	for _, f := range tree.Files {
		fmt.Fprintf(hash, "%s\n%s\n", f.Rel, strconv.FormatInt(f.Size, 10))
		file, err := fsys.Open(path.Join(root, f.Rel))
		if err != nil {
			return "", fmt.Errorf("%s okunamadı: %v", f.Rel, causeOf(err))
		}
		_, copyErr := io.Copy(hash, file)
		file.Close()
		if copyErr != nil {
			return "", fmt.Errorf("%s okunamadı: %v", f.Rel, causeOf(copyErr))
		}
	}
	return "sha256:" + hex.EncodeToString(hash.Sum(nil)), nil
}

// Digest paket klasörünün içerik özetidir. Sembolik bağ hatadır; hata iletileri göreli yol taşır.
func Digest(dir string) (string, error) {
	tree, real, err := scanDir(dir)
	if err != nil {
		return "", err
	}
	digest, err := digestTree(os.DirFS(real), ".", tree)
	return digest, scrubError(err, real)
}

// DigestFS gömülü ya da başka bir dosya sisteminin kökünün özetidir (yerleşik tariflerin güvenilir özeti).
func DigestFS(fsys fs.FS, root string) (string, error) {
	tree, err := walkFS(fsys, root)
	if err != nil {
		return "", err
	}
	return digestTree(fsys, root, tree)
}

// causeOf bir G/Ç hatasının yolsuz nedenini döner (*fs.PathError ise iç hata): iletiye sunucu yolu girmez.
func causeOf(err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	var le *os.LinkError
	if errors.As(err, &le) {
		return le.Err
	}
	return err
}

// scrubError iletideki paket kökünü "." ile değiştirir ve yolsuz neden bırakır.
func scrubError(err error, root string) error {
	if err == nil {
		return nil
	}
	var big *TooBigError
	if errors.As(err, &big) {
		return big
	}
	return errors.New(scrubPath(causeOf(err).Error(), root))
}

// scrubPath bir metindeki paket kökünün mutlak yolunu (ve bağlardan arındırılmış karşılığını) "." ile değiştirir.
func scrubPath(text, root string) string {
	if root == "" {
		return text
	}
	for _, candidate := range []string{root, resolvedOrSelf(root)} {
		if candidate != "" && candidate != "." && candidate != "/" {
			text = strings.ReplaceAll(text, candidate+string(filepath.Separator), "")
			text = strings.ReplaceAll(text, candidate, ".")
		}
	}
	return text
}

func resolvedOrSelf(p string) string {
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return real
	}
	return p
}

// DigestFiles yalnız verilen göreli dosyaların özetini alır (Digest ile aynı biçim: sıralı yol, boyut, içerik). Onaylanan dosya kümesi sabittir; örnek klasöründeki başka girdiler
// (konteynerin yazdığı veri, kullanıcının bıraktığı dosyalar, .env) özeti etkilemez. Eksik ya da düz olmayan dosya hatadır.
func DigestFiles(dir string, rels []string) (string, error) {
	real, err := realDir(dir)
	if err != nil {
		return "", errors.New("paket klasörü okunamadı")
	}
	sorted := append([]string(nil), rels...)
	sort.Strings(sorted)
	tree := pkgTree{}
	for _, rel := range sorted {
		info, statErr := os.Lstat(filepath.Join(real, filepath.FromSlash(rel)))
		if statErr != nil || !info.Mode().IsRegular() {
			return "", fmt.Errorf("%s bulunamadı ya da düz dosya değil", rel)
		}
		tree.Files = append(tree.Files, pkgFile{Rel: rel, Size: info.Size()})
	}
	digest, err := digestTree(os.DirFS(real), ".", tree)
	return digest, scrubError(err, real)
}

// DigestExcluding Digest gibi bir klasörün özetini alır ama verilen adlarda (herhangi bir derinlikte, büyük/küçük harfe duyarsız) dosyaları katmaz; yalnız dosya kümesi kaydı olmayan eski örnekler içindir.
func DigestExcluding(dir string, excluded ...string) (string, error) {
	tree, real, err := scanDir(dir)
	if err != nil {
		return "", err
	}
	kept := tree.Files[:0:0]
	for _, f := range tree.Files {
		skip := false
		for _, name := range excluded {
			if strings.EqualFold(filepath.Base(f.Rel), name) {
				skip = true
			}
		}
		if !skip {
			kept = append(kept, f)
		}
	}
	tree.Files = kept
	digest, err := digestTree(os.DirFS(real), ".", tree)
	return digest, scrubError(err, real)
}
