package marketplace

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	neturl "net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/store"
)

// Ekip kayıt defterleri (M3.1): kullanıcının panelden eklediği git depoları. Kök dizinde index.yaml, her paket normal bir paket klasörüdür. AgentShell hiçbir zaman bir kayıt defterine
// yazmaz (push yok); yalnız sığ klonla çeker. Kimlik doğrulama kullanıcının kendi git kimlik bilgileridir ("system"); AgentShell kimlik bilgisi saklamaz.
//
// Önbellek: <Dir>/<kayıt kimliği>/ (klondan sonra .git silinir, kayıt defteri içeriği yalnız dosyalardır). Her çekme geçici bir klasöre yapılır, doğrulanır ve ancak başarılıysa eskisinin yerine
// geçer; başarısız çekme son iyi önbelleği korur.

// Kaynak kimliği öneki: "team:<kayıt defteri kimliği>". Kimlik veritabanı kimliğidir (tr_...), index.yaml'daki ad DEĞİL: kayıt defteri adını sonradan değiştirse de kurulu örneklerin kaynağı
// aynı kalır (ad yalnız görünen etikettir: "Ekip: <ad>").
const teamPrefix = "team:"

// TeamSourceID bir kayıt defteri kimliğinin kaynak kimliğidir.
func TeamSourceID(id string) string { return teamPrefix + id }

// IsTeamSource kaynak kimliğinin bir ekip kayıt defterine ait olup olmadığını söyler.
func IsTeamSource(source string) bool { return strings.HasPrefix(source, teamPrefix) }

// Hatalar.
var (
	ErrRegistryExists    = errors.New("bu adres ve ref ile bir ekip kayıt defteri zaten ekli")
	ErrTooManyRegistries = fmt.Errorf("en çok %d ekip kayıt defteri eklenebilir", maxRegistries)
	ErrUnknownRegistry   = errors.New("ekip kayıt defteri bulunamadı")
	ErrRegistryBusy      = errors.New("bu kayıt defteri şu an çekiliyor, biraz sonra yeniden dene")
)

// TeamRepo ekip kayıt defterlerinin kalıcı deposudur (store.Store uygular).
type TeamRepo interface {
	TeamRegistries(ctx context.Context) ([]domain.TeamRegistry, error)
	TeamRegistry(ctx context.Context, id string) (domain.TeamRegistry, error)
	SaveTeamRegistry(ctx context.Context, v *domain.TeamRegistry) error
	// UpdateTeamRegistryFetch yalnız çekme sütunlarını, SetTeamRegistryAutoApprove yalnız o ayarı yazar (biri öbürünü ezemez).
	UpdateTeamRegistryFetch(ctx context.Context, v domain.TeamRegistry) (domain.TeamRegistry, error)
	SetTeamRegistryAutoApprove(ctx context.Context, id string, on bool) (domain.TeamRegistry, error)
	DeleteTeamRegistry(ctx context.Context, id string) error
}

// TeamsConfig ekip kayıt defteri yöneticisinin ayarlarıdır.
type TeamsConfig struct {
	Repo TeamRepo
	// Dir önbellek kökü (mutlak): <veri klasörü>/registries.
	Dir string
	// GitPath git ikilisinin yoludur (boşsa PATH'teki git).
	GitPath string
	Now     func() time.Time
	// AllowLocalForTests yerel depolara (file:// ve mutlak yol) izin verir ve YALNIZ test ikilisinde etkilidir (bkz. localAllowed); üretim yapılandırması bu alanı hiç ayarlamaz.
	AllowLocalForTests bool
	// HomeDir hata iletilerindeki ev klasörünü gizlemek içindir (varsayılan os.UserHomeDir).
	HomeDir func() (string, error)
}

// Teams ekip kayıt defterlerini yönetir: ekleme, çekme, önbellek, durum ve arama için paket girdileri.
type Teams struct {
	cfg TeamsConfig

	mu       sync.Mutex
	fetching map[string]bool
	wg       sync.WaitGroup
	closed   bool
	// gitVerified sürüm denetimini geçmiş git yoludur (yalnız başarı saklanır).
	gitVerified string
	cancel      context.CancelFunc
	ctx         context.Context
}

// NewTeams bir yönetici kurar. Dosya sistemine dokunmaz.
func NewTeams(cfg TeamsConfig) *Teams {
	if cfg.Now == nil {
		cfg.Now = func() time.Time { return time.Now().UTC() }
	}
	if cfg.HomeDir == nil {
		cfg.HomeDir = os.UserHomeDir
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Teams{cfg: cfg, fetching: map[string]bool{}, ctx: ctx, cancel: cancel}
}

// Close arka plan çekmelerini iptal eder ve bitmelerini bekler.
func (t *Teams) Close() {
	t.mu.Lock()
	t.closed = true
	t.mu.Unlock()
	t.cancel()
	t.wg.Wait()
}

func (t *Teams) allowLocal() bool { return localAllowed(t.cfg.AllowLocalForTests) }

// gitBinary git ikilisinin yolunu verir ve sürümünü (en az 2.40) bir kez denetler; eski git'te kayıt defterleri kapalıdır.
func (t *Teams) gitBinary() (string, error) {
	path := t.cfg.GitPath
	if path == "" {
		found, err := exec.LookPath("git")
		if err != nil {
			return "", fmt.Errorf("%w: git bulunamadı (PATH)", ErrGitUnusable)
		}
		path = found
	}
	// Yalnız BAŞARILI denetim önbelleğe alınır (başarısızlık sonraki çağrıda yeniden denenir: git sonradan kurulmuş ya da güncellenmiş olabilir). Kilit exec boyunca tutulmaz.
	t.mu.Lock()
	verified := t.gitVerified == path
	t.mu.Unlock()
	if verified {
		return path, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	err := checkGitVersion(ctx, path)
	cancel()
	if err != nil {
		return "", err
	}
	t.mu.Lock()
	t.gitVerified = path
	t.mu.Unlock()
	return path, nil
}

// CheckGit git'in kullanılabilir (bulunuyor ve yeterince yeni) olup olmadığını söyler; açılışta uyarı yazmak içindir.
func (t *Teams) CheckGit() error {
	_, err := t.gitBinary()
	return err
}

// AddInput yeni bir kayıt defteri isteğidir. Auth v1'de yalnız "system"dir (boşsa system).
type AddInput struct {
	URL  string
	Ref  string
	Auth string
}

func (t *Teams) normalize(url, ref, auth string) (string, string, string, error) {
	cleanURL, err := validateGitURL(url, t.allowLocal())
	if err != nil {
		return "", "", "", err
	}
	cleanRef, err := ValidateGitRef(ref)
	if err != nil {
		return "", "", "", err
	}
	if auth != "" && auth != "system" {
		return "", "", "", fmt.Errorf("%w: kimlik doğrulama kipi yalnız \"system\" olabilir (v1'de token alanı yok)", ErrBadParameter)
	}
	return cleanURL, cleanRef, "system", nil
}

// Preview eklenecek kayıt defterinin çalıştıracağı git komutunu (gizli değer içermez) ve doğrulama sonucunu verir.
func (t *Teams) Preview(url, ref, auth string) (string, error) {
	cleanURL, cleanRef, _, err := t.normalize(url, ref, auth)
	if err != nil {
		return "", err
	}
	return CommandPreview(cleanURL, cleanRef), nil
}

// List kayıt defterlerini ekleme sırasıyla döner.
func (t *Teams) List(ctx context.Context) ([]domain.TeamRegistry, error) {
	return t.cfg.Repo.TeamRegistries(ctx)
}

// Add adresi ve ref'i doğrular, kaydı oluşturur ve hemen çeker (en çok 60 sn). Çekme başarısız olsa da kayıt kalır (durum "error"; kullanıcı Yenile'ye basabilir ya da Kaldır'a); dönen kayıt sonucu taşır.
func (t *Teams) Add(ctx context.Context, in AddInput) (domain.TeamRegistry, error) {
	url, ref, auth, err := t.normalize(in.URL, in.Ref, in.Auth)
	if err != nil {
		return domain.TeamRegistry{}, err
	}
	if _, err = t.gitBinary(); err != nil {
		return domain.TeamRegistry{}, err
	}
	existing, err := t.cfg.Repo.TeamRegistries(ctx)
	if err != nil {
		return domain.TeamRegistry{}, err
	}
	if len(existing) >= maxRegistries {
		return domain.TeamRegistry{}, ErrTooManyRegistries
	}
	key := normalizeGitURL(url)
	for _, other := range existing {
		if normalizeGitURL(other.URL) == key && other.Ref == ref {
			return domain.TeamRegistry{}, ErrRegistryExists
		}
	}
	reg := domain.TeamRegistry{ID: randomID("tr_", 6), URL: url, Ref: ref, Auth: auth, Status: domain.RegistryPending, CreatedAt: t.cfg.Now()}
	if err = t.cfg.Repo.SaveTeamRegistry(ctx, &reg); err != nil {
		return domain.TeamRegistry{}, err
	}
	return t.fetch(ctx, reg.ID)
}

// Refresh bir kayıt defterini hemen yeniden çeker (Yenile).
func (t *Teams) Refresh(ctx context.Context, id string) (domain.TeamRegistry, error) {
	return t.fetch(ctx, id)
}

// Remove kaydı ve önbelleğini siler. Kurulu örnekler etkilenmez (örnek klasörlerindeki kopyalarıyla çalışmaya devam eder).
func (t *Teams) Remove(ctx context.Context, id string) error {
	reg, err := t.cfg.Repo.TeamRegistry(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return ErrUnknownRegistry
	}
	if err != nil {
		return err
	}
	t.mu.Lock()
	if t.fetching[id] {
		t.mu.Unlock()
		return ErrRegistryBusy
	}
	t.fetching[id] = true // çekme başlamasın
	t.mu.Unlock()
	defer func() { t.mu.Lock(); delete(t.fetching, id); t.mu.Unlock() }()
	if err = t.cfg.Repo.DeleteTeamRegistry(ctx, reg.ID); err != nil {
		return err
	}
	t.removeCache(reg.ID)
	return nil
}

// SetAutoApprove kayıt defterinin kendiliğinden onay ayarını değiştirir (yalnız panelden çağrılır). Tek sütunluk güncelleme: sürmekte olan bir çekme bu ayarı ezemez.
func (t *Teams) SetAutoApprove(ctx context.Context, id string, on bool) (domain.TeamRegistry, error) {
	reg, err := t.cfg.Repo.SetTeamRegistryAutoApprove(ctx, id, on)
	if errors.Is(err, store.ErrNotFound) {
		return reg, ErrUnknownRegistry
	}
	return reg, err
}

func (t *Teams) cacheDir(id string) string { return filepath.Join(t.cfg.Dir, id) }

// scrub hata iletisinden sunucu yollarını (önbellek klasörü, ev klasörü) siler ve uzunluğu sınırlar.
func (t *Teams) scrub(text string) string {
	if t.cfg.Dir != "" {
		for _, candidate := range uniqueStrings(t.cfg.Dir, resolvedPath(t.cfg.Dir)) {
			text = strings.ReplaceAll(text, candidate, "<kayıt defteri önbelleği>")
		}
	}
	if home, err := t.cfg.HomeDir(); err == nil && home != "" && home != "/" {
		for _, candidate := range uniqueStrings(home, resolvedPath(home)) {
			text = strings.ReplaceAll(text, candidate, "~")
		}
	}
	text = strings.Join(strings.Fields(strings.ReplaceAll(strings.TrimSpace(text), "\n", " | ")), " ")
	if len(text) > 500 {
		text = text[:500] + "…"
	}
	return text
}

var fatalPrefix = regexp.MustCompile(`(?m)^(fatal|error): `)

// fetch bir kayıt defterini çeker: geçici klasöre sığ klon, boyut ve dizin doğrulaması, ardından önbelleğin yerine geçirme. Aynı kayıt defteri için tek çekme sürer.
func (t *Teams) fetch(ctx context.Context, id string) (domain.TeamRegistry, error) {
	reg, err := t.cfg.Repo.TeamRegistry(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return reg, ErrUnknownRegistry
	}
	if err != nil {
		return reg, err
	}
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return reg, errors.New("sunucu kapanıyor")
	}
	if t.fetching[id] {
		t.mu.Unlock()
		return reg, ErrRegistryBusy
	}
	t.fetching[id] = true
	t.wg.Add(1)
	t.mu.Unlock()
	defer func() { t.mu.Lock(); delete(t.fetching, id); t.mu.Unlock(); t.wg.Done() }()

	// Kayıt güncellemesi istemci bağlantısı kopsa bile yazılır.
	record := context.WithoutCancel(ctx)
	runCtx, cancel := context.WithTimeout(ctx, registryFetchTimeout)
	defer cancel()
	stop := context.AfterFunc(t.ctx, cancel) // kapanışta iptal
	defer stop()

	index, fetchErr := t.pull(runCtx, reg)
	now := t.cfg.Now()
	reg.LastAttemptAt = &now
	if fetchErr != nil {
		reg.Status, reg.Error = domain.RegistryError, t.scrub(fetchErr.Error())
		if runCtx.Err() == context.DeadlineExceeded {
			reg.Error = fmt.Sprintf("çekme %d sn içinde bitmedi", int(registryFetchTimeout.Seconds()))
		}
	} else {
		reg.Status, reg.Error, reg.Name, reg.PackageCount, reg.LastFetchAt = domain.RegistryOK, "", index.Registry, len(index.Packages), &now
	}
	// YALNIZ çekme sütunları yazılır (kendiliğinden onay ayarı çekme sürerken değişmiş olabilir).
	updated, saveErr := t.cfg.Repo.UpdateTeamRegistryFetch(record, reg)
	if errors.Is(saveErr, store.ErrNotFound) {
		return reg, ErrUnknownRegistry
	}
	return updated, saveErr
}

// pull klonu geçici klasöre alır, doğrular ve önbelleğin yerine geçirir; başarısızlıkta önbellek dokunulmaz.
func (t *Teams) pull(ctx context.Context, reg domain.TeamRegistry) (*Index, error) {
	gitPath, err := t.gitBinary()
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(t.cfg.Dir, 0o700); err != nil {
		return nil, fmt.Errorf("önbellek klasörü oluşturulamadı: %v", causeOf(err))
	}
	// Önceki bir çökmenin artıkları (geçici klasörler, yarım değişim, kullanılmayan nesiller).
	t.sweep(reg.ID, false)
	tmp := filepath.Join(t.cfg.Dir, reg.ID+".new-"+randomID("", 4))
	defer os.RemoveAll(tmp)
	// Kayıtlı adres ve ref yine de doğrulanır (veritabanı elle değiştirilmiş olabilir).
	url, ref, _, err := t.normalize(reg.URL, reg.Ref, reg.Auth)
	if err != nil {
		return nil, err
	}
	allowLocal := t.allowLocal()
	// https kimlik doğrulaması için kullanıcının credential.helper değerleri AÇIKÇA aktarılır; git'in kendi genel/sistem yapılandırması bu çağrıda okunmaz.
	helpers := userCredentialHelpers(ctx, gitPath, t.cfg.Dir)
	tooBig := func() error {
		size, entries := dirStats(tmp, registryCheckoutMaxFiles)
		switch {
		case size > registryCheckoutMax:
			return fmt.Errorf("depo %d MiB sınırını aşıyor", registryCheckoutMax>>20)
		case entries > registryCheckoutMaxFiles:
			return fmt.Errorf("depo en çok %d dosya ve klasör içerebilir", registryCheckoutMaxFiles)
		}
		return nil
	}
	output, err := runGit(ctx, gitPath, t.cfg.Dir, cloneArgs(allowLocal, helpers, url, ref, tmp), allowLocal, tooBig)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var limit limitError
		if errors.As(err, &limit) {
			return nil, err
		}
		detail := strings.TrimSpace(fatalPrefix.ReplaceAllString(output, ""))
		if detail == "" {
			detail = err.Error()
		}
		return nil, fmt.Errorf("git çekilemedi: %s", detail)
	}
	if err = tooBig(); err != nil {
		return nil, err
	}
	// İçerik düz dosyalardır: .git silinir (sonradan hiçbir git komutu burada çalışmaz).
	if err = os.RemoveAll(filepath.Join(tmp, ".git")); err != nil {
		return nil, fmt.Errorf("önbellek hazırlanamadı: %v", causeOf(err))
	}
	index, err := readIndex(tmp)
	if err != nil {
		return nil, err
	}
	if err = t.swap(reg.ID, tmp); err != nil {
		return nil, err
	}
	return index, nil
}

// limitError boyut ya da dosya sayısı sınırı aşıldığında runGit'in verdiği hatadır (iletisi olduğu gibi gösterilir).
type limitError struct{ message string }

func (e limitError) Error() string { return e.message }

// swap hazır klasörü önbelleğin yerine tek bir ATOMİK adımla geçirir: <kimlik> bir sembolik bağdır ve kendi nesil klasörüne (<kimlik>.gen-<rastgele>) işaret eder; yeni bağ geçici adla kurulup
// rename ile eskisinin üstüne yazılır. Böylece okuyucu hiçbir an boş kayıt defteri görmez. Eski nesil sonra silinir.
func (t *Teams) swap(id, built string) error {
	dest := t.cacheDir(id)
	gen := filepath.Join(t.cfg.Dir, id+".gen-"+randomID("", 4))
	if err := os.Rename(built, gen); err != nil {
		return fmt.Errorf("önbellek değiştirilemedi: %v", causeOf(err))
	}
	// Eski düzen (gerçek klasör): bir kereliğine kenara alınır.
	var legacy string
	if info, err := os.Lstat(dest); err == nil && info.Mode()&fs.ModeSymlink == 0 {
		legacy = dest + ".old"
		_ = os.RemoveAll(legacy)
		if err = os.Rename(dest, legacy); err != nil {
			_ = os.RemoveAll(gen)
			return fmt.Errorf("önbellek değiştirilemedi: %v", causeOf(err))
		}
	}
	previous, _ := os.Readlink(dest)
	link := filepath.Join(t.cfg.Dir, id+".lnk-"+randomID("", 4))
	if err := os.Symlink(filepath.Base(gen), link); err != nil {
		_ = os.RemoveAll(gen)
		t.restoreLegacy(dest, legacy)
		return fmt.Errorf("önbellek değiştirilemedi: %v", causeOf(err))
	}
	if err := os.Rename(link, dest); err != nil {
		_ = os.Remove(link)
		_ = os.RemoveAll(gen)
		t.restoreLegacy(dest, legacy)
		return fmt.Errorf("önbellek değiştirilemedi: %v", causeOf(err))
	}
	if legacy != "" {
		_ = os.RemoveAll(legacy)
	}
	// Yeni nesil ve az önce yerine geçilen nesil KALIR (bağı o anda çözmüş sürmekte olan bir okuma bitebilsin); daha eskiler silinir. Bir sonraki yenileme tamamlanınca yerine geçilen nesil de gider.
	keep := map[string]bool{filepath.Base(gen): true}
	if previous != "" {
		keep[filepath.Base(previous)] = true
	}
	t.removeGenerations(id, keep)
	return nil
}

// removeGenerations bir kayıt defterinin keep dışındaki nesil klasörlerini siler.
func (t *Teams) removeGenerations(id string, keep map[string]bool) {
	entries, err := os.ReadDir(t.cfg.Dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if name := entry.Name(); strings.HasPrefix(name, id+".gen-") && !keep[name] {
			_ = os.RemoveAll(filepath.Join(t.cfg.Dir, name))
		}
	}
}

func (t *Teams) restoreLegacy(dest, legacy string) {
	if legacy != "" {
		if _, err := os.Lstat(dest); err != nil {
			_ = os.Rename(legacy, dest)
		}
	}
}

// sweep bir kayıt defterinin çökme artıklarını temizler: yarım klonlar (.new-*), yarım bağlar (.lnk-*), eski düzenden kalan .old (<kimlik> yoksa geri konur, varsa silinir) ve artık hiçbir bağın
// işaret etmediği nesil klasörleri (.gen-*) YALNIZ generations true ise (açılışta, okuyucu yokken); çekme başındaki sweep nesillere dokunmaz: canlı ve az önce yerine geçilen nesil okuyucular için kalır,
// eskileri swap'tan sonra removeGenerations siler. Aynı kayıt defteri için çekme kilidi altında çağrılır.
func (t *Teams) sweep(id string, generations bool) {
	dest := t.cacheDir(id)
	if _, err := os.Lstat(dest); err != nil {
		if _, oldErr := os.Lstat(dest + ".old"); oldErr == nil {
			_ = os.Rename(dest+".old", dest)
		}
	}
	current, _ := os.Readlink(dest)
	entries, err := os.ReadDir(t.cfg.Dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		switch {
		case strings.HasPrefix(name, id+".new-"), strings.HasPrefix(name, id+".lnk-"), name == id+".old":
			_ = os.RemoveAll(filepath.Join(t.cfg.Dir, name))
		case generations && strings.HasPrefix(name, id+".gen-") && name != current:
			_ = os.RemoveAll(filepath.Join(t.cfg.Dir, name))
		}
	}
}

// SweepAll açılışta bütün kayıt defterlerinin artıklarını ve artık kaydı olmayan kayıt defteri klasörlerini temizler (çekme başlamadan önce çağrılır).
func (t *Teams) SweepAll(ctx context.Context) {
	regs, err := t.cfg.Repo.TeamRegistries(ctx)
	if err != nil {
		return
	}
	known := map[string]bool{}
	for _, reg := range regs {
		known[reg.ID] = true
		t.sweep(reg.ID, true)
	}
	entries, err := os.ReadDir(t.cfg.Dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		base := name
		if dot := strings.Index(name, "."); dot > 0 {
			base = name[:dot]
		}
		if strings.HasPrefix(base, "tr_") && !known[base] {
			_ = os.RemoveAll(filepath.Join(t.cfg.Dir, name))
		}
	}
}

// removeCache bir kayıt defterinin bütün önbellek izlerini siler (bağ, nesiller, artıklar).
func (t *Teams) removeCache(id string) {
	_ = os.RemoveAll(t.cacheDir(id))
	entries, err := os.ReadDir(t.cfg.Dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if name := entry.Name(); strings.HasPrefix(name, id+".") {
			_ = os.RemoveAll(filepath.Join(t.cfg.Dir, name))
		}
	}
}

// normalizeGitURL aynı depoya işaret eden adresleri tek anahtara indirger: ana makine küçük harf, sondaki ".git" ve "/" atılır, ssh:// ve kullanıcı@ana-makine:yol biçimleri eşitlenir.
func normalizeGitURL(raw string) string {
	text := strings.TrimSpace(raw)
	var scheme, user, host, port, path string
	if strings.Contains(text, "://") {
		parsed, err := neturl.Parse(text)
		if err != nil {
			return text
		}
		scheme, host, port, path = strings.ToLower(parsed.Scheme), strings.ToLower(parsed.Hostname()), parsed.Port(), parsed.Path
		if parsed.User != nil {
			user = parsed.User.Username()
		}
	} else if match := scpLike.FindStringSubmatch(text); match != nil {
		scheme, user, host, path = "ssh", match[1], strings.ToLower(match[2]), match[3]
	} else {
		return text // yerel yol (yalnız testler)
	}
	if port == "443" && scheme == "https" || port == "22" && scheme == "ssh" {
		port = ""
	}
	path = strings.TrimSuffix(strings.TrimRight(path, "/"), ".git")
	path = strings.TrimRight(strings.TrimPrefix(path, "/"), "/")
	return scheme + "|" + user + "|" + host + "|" + port + "|" + path
}

// readIndex bir checkout'un kökündeki index.yaml'ı okur ve ayrıştırır (düz dosya olmalı).
func readIndex(root string) (*Index, error) {
	path := filepath.Join(root, "index.yaml")
	info, err := os.Lstat(path)
	if err != nil {
		return nil, errors.New("depo kökünde index.yaml yok")
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("index.yaml düz bir dosya olmalı (sembolik bağ kabul edilmez)")
	}
	if info.Size() > maxIndexBytes {
		return nil, fmt.Errorf("index.yaml en çok %d KiB olabilir", maxIndexBytes>>10)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("index.yaml okunamadı: %v", causeOf(err))
	}
	index, problems := ParseIndex(data)
	if len(problems) > 0 {
		parts := make([]string, 0, len(problems))
		for _, problem := range problems {
			parts = append(parts, problem.Error())
			if len(parts) == 5 {
				break
			}
		}
		return nil, fmt.Errorf("index.yaml geçersiz: %s", strings.Join(parts, "; "))
	}
	return index, nil
}

// entries bütün kayıt defterlerinin paket girdilerini arama için döner. Çekilmemiş ya da önbelleği okunamayan kayıt defteri girdi vermez. Girdi klasörleri her seferinde sembolik bağ ve
// dışarı çıkma için yeniden denetlenir; bozuk girdiler sorunlarıyla (geçersiz olarak) listelenir.
func (t *Teams) entries(ctx context.Context) []entry {
	regs, err := t.cfg.Repo.TeamRegistries(ctx)
	if err != nil {
		return nil
	}
	var out []entry
	for _, reg := range regs {
		if reg.Name == "" {
			continue
		}
		// Bağ BİR KEZ çözülür ve okumanın geri kalanı (dizin ve paket klasörleri) somut nesil klasöründen yapılır: bağın üstünden yol çözmek, bağ yenilenirken (rename) macOS'ta anlık
		// ENOENT/EINVAL verebilir.
		root, ok := t.resolveCache(reg.ID)
		if !ok {
			continue
		}
		index, err := readIndex(root)
		if err != nil {
			continue
		}
		source := sourceInfo{ID: TeamSourceID(reg.ID), Label: "Ekip: " + reg.Name, Verified: true, Rank: 2}
		for _, item := range index.Packages {
			e := entry{source: source, name: item.Name, wantName: item.Name, wantVersion: item.Version, wantDigest: item.Digest, digestMessage: "içerik dizinle uyuşmuyor"}
			dir, problem := safeSubdir(root, item.Path)
			e.dir, e.problem = dir, problem
			out = append(out, e)
		}
	}
	return out
}

// resolveCache bir kayıt defterinin önbelleğinin şu anki somut klasörünü verir: <kimlik> bir bağsa işaret ettiği nesil klasörü (Readlink bağın kendisini okur, hedefi gezmez; yenileme sırasında
// anlık hata verirse birkaç kez yeniden denenir; dosya hiç yoksa hemen vazgeçilir), eski düzende gerçek klasörse kendisi.
func (t *Teams) resolveCache(id string) (string, bool) {
	dest := t.cacheDir(id)
	for attempt := 0; attempt < 5; attempt++ {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt) * time.Millisecond)
		}
		target, err := os.Readlink(dest)
		if err == nil {
			if filepath.IsAbs(target) {
				return target, true
			}
			return filepath.Join(t.cfg.Dir, target), true
		}
		// Yok: yeniden denemenin anlamı yok (anlık hatalar ENOENT değil EINVAL/başka olur); hemen vazgeçilir.
		if errors.Is(err, fs.ErrNotExist) {
			return "", false
		}
		if info, statErr := os.Lstat(dest); statErr == nil && info.IsDir() {
			return dest, true // eski düzen: gerçek klasör
		}
	}
	return "", false
}

// safeSubdir kök içindeki göreli bir klasörü çözer: her bileşen gerçek bir klasör olmalı (sembolik bağ izlenmez, dışarı çıkılamaz). Sorun varsa Türkçe nedeni döner.
func safeSubdir(root, rel string) (string, string) {
	if why := badIndexPath(rel); why != "" {
		return "", why
	}
	current := root
	for _, part := range strings.Split(rel, "/") {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return "", "paket klasörü bulunamadı: " + rel
		case err != nil:
			return "", "paket klasörü okunamadı: " + rel
		case info.Mode()&fs.ModeSymlink != 0:
			return "", "sembolik bağ kabul edilmez: " + rel
		case !info.IsDir():
			return "", "paket yolu bir klasör olmalı: " + rel
		}
	}
	return current, ""
}

// Warnings son çekmesi başarısız olan kayıt defterlerinin uyarılarıdır. detailed true ise (yalnız panel) git'in ve dizinin yolsuz hata iletisi eklenir; false ise (ajanların gördüğü arama
// yanıtı) SABİT bir ileti verilir: depo ya da sunucu kontrollü metin ajana (modele) gitmez.
func (t *Teams) Warnings(ctx context.Context, detailed bool) []string {
	regs, err := t.cfg.Repo.TeamRegistries(ctx)
	if err != nil {
		return nil
	}
	var out []string
	for _, reg := range regs {
		if reg.Status != domain.RegistryError {
			continue
		}
		label := reg.Name
		if label == "" {
			label = "(adı henüz bilinmiyor)"
		}
		if detailed {
			out = append(out, fmt.Sprintf("Ekip kayıt defteri %s çekilemedi (son iyi önbellek kullanılıyor): %s", label, reg.Error))
		} else {
			out = append(out, fmt.Sprintf("Ekip kayıt defteri %s güncellenemedi; ayrıntı panelde", label))
		}
	}
	return out
}

// RefreshStale denemesi bir saatten eski olan kayıt defterlerini ARKA PLANDA yeniler (arama önbellekle sürer). Aynı kayıt defteri için tek çekme sürer.
func (t *Teams) RefreshStale(ctx context.Context) {
	regs, err := t.cfg.Repo.TeamRegistries(ctx)
	if err != nil {
		return
	}
	now := t.cfg.Now()
	for _, reg := range regs {
		if reg.LastAttemptAt != nil && now.Sub(*reg.LastAttemptAt) < registryStaleAfter {
			continue
		}
		t.mu.Lock()
		busy := t.fetching[reg.ID] || t.closed
		t.mu.Unlock()
		if busy {
			continue
		}
		id := reg.ID
		go func() { _, _ = t.fetch(t.ctx, id) }()
	}
}

// SourceExists bir kaynak kimliğinin hâlâ yapılandırılmış olup olmadığını söyler (yerleşik ve yerel her zaman; ekip kaydı yalnız ekliyse).
func (t *Teams) SourceExists(ctx context.Context, source string) bool {
	if !IsTeamSource(source) {
		return true
	}
	regs, err := t.cfg.Repo.TeamRegistries(ctx)
	if err != nil {
		return true // belirlenemedi: yanlış "kaldırıldı" demeyiz
	}
	for _, reg := range regs {
		if reg.Name != "" && TeamSourceID(reg.ID) == source {
			return true
		}
	}
	return false
}

// AutoApprove kaynağın ekip kayıt defterinin kendiliğinden onayının açık olup olmadığını ve kayıt defteri kimliğini döner.
func (t *Teams) AutoApprove(ctx context.Context, source string) (string, bool) {
	if !IsTeamSource(source) {
		return "", false
	}
	regs, err := t.cfg.Repo.TeamRegistries(ctx)
	if err != nil {
		return "", false
	}
	for _, reg := range regs {
		if reg.Name != "" && TeamSourceID(reg.ID) == source {
			return reg.ID, reg.AutoApprove
		}
	}
	return "", false
}
