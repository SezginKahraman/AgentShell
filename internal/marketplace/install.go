package marketplace

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/store"
)

// Kurulum akışı (M1.3):
//
//	RequestInstall  → "pending" kayıt. Hiçbir şey indirilmez, kopyalanmaz, başlatılmaz; gizli değer kabul edilmez.
//	Approve (panel) → özeti diskten yeniden okur (değiştiyse "paket değişti, yeniden incele"), gereksinimleri denetler, örnek klasörünü açar, 0600 .env yazar,
//	                  launcher/stack/katalog nesnelerini oluşturur, başlatır, hazır olmayı bekler, yayınlanan portlardan bağlantı çıktılarını üretir.
//	Uninstall       → compose projesini indirir (birimler yalnız onaylanırsa silinir), örneğin oluşturduğu nesneleri ters sırayla siler, klasörü kaldırır.
//
// Gizli parametre değerleri yalnız örnek klasöründeki 0600 .env dosyasındadır (compose onu kendisi okur): argv'de, ortamda, veritabanında ve günlükte yoktur.

// ProbeFunc hazır olma denetiminin ağ yoklamalarıdır (testlerde sahtesi verilir).
type Probe interface {
	TCP(ctx context.Context, address string) error
	HTTP(ctx context.Context, url string) error
}

// ServiceConfig kurulum hizmetinin bağımlılıklarıdır.
type ServiceConfig struct {
	Repo     Repo
	Platform Platform
	Registry *Registry
	// InstancesDir örnek klasörlerinin kökü (mutlak): <veri klasörü>/marketplace/instances.
	InstancesDir string
	// Version AgentShell sürümüdür (requires.agentshell için); boşsa ya da semver değilse denetlenmez.
	Version  string
	LookPath func(string) (string, error)
	// HomeDir ev klasörünü verir (varsayılan os.UserHomeDir). Belirlenemezse kurulum reddedilir: ana makine yolu korumaları ev klasörüne dayanır.
	HomeDir func() (string, error)
	Probe   Probe
	// LookupHost bir ana makine adını IP adreslerine çözer (varsayılan sistem çözümleyicisi); doğrulanmamış uzak MCP adresinin genel olduğunu kurulumda bir kez doğrulamak içindir. Testlerde sahtesi verilir.
	LookupHost func(ctx context.Context, host string) ([]string, error)
	// Logf sunucu günlüğüne yazar (açılış süpürmesi sildiği yolları buraya yazar; ajanlara hiçbir zaman dönmez). Boşsa standart günlük kullanılır.
	Logf func(format string, args ...any)
	// PollInterval hazır olma yoklama aralığıdır (varsayılan 1 sn).
	PollInterval time.Duration
	Now          func() time.Time
	// Authoring yazım araçlarının (M4a) onay deposudur; nil ise deneme çalıştırması ve deneme kurulumu kullanılamaz (init, statik doğrulama ve pack çalışır).
	Authoring AuthoringRepo
	// Prober MCP deneme bağlantısıdır (deneme çalıştırması); nil ise MCP adımları atlanır.
	Prober MCPProber
	// FreePort deneme kurulumunda yayınlanan portları yeniden eşlemek için boş bir 127.0.0.1 portu verir (varsayılan işletim sistemi).
	FreePort func() (int, error)
}

// Service pazar yeri kurulumlarını yönetir. Onay hızlı kısmı (doğrulama, kopya, kayıtlar) hemen yapıp örneği "installing" döner; başlatma ve hazır olma bekleme arka planda,
// örnek başına iptal edilebilir bir işte sürer. Genel kilit yalnız kısa bölümleri (ad ayırma, iş tablosu) korur; asıl serileştirme istek ya da örnek başına anahtarlı kilitlerle yapılır.
type Service struct {
	cfg ServiceConfig
	mu  sync.Mutex // yalnız kısa bölümler: locks, jobs, secrets önbelleği
	// locks anahtarlı kilitlerdir ("install:<id>", "instance:<id>").
	locks map[string]*sync.Mutex
	// jobs örnek kimliğine göre çalışan arka plan işleridir.
	jobs map[string]*job
	wg   sync.WaitGroup
	// closed Shutdown sonrası yeni iş kabul edilmez.
	closed bool
	// authoringHook yalnız testlerde: yazım araçlarında onay ile çalıştırma arasında (nokta adı, özgün klasör ve özel kopya verilerek) araya girer: "approved" onaydan sonra özet doğrulamasından önce, "remapped" port eşlemesinden sonra yeniden doğrulamadan önce.
	authoringHook func(point, source, stage string)
	// testHook yalnız testlerde, Approve'un eşzamanlı kısmı ile işin başlaması arasında araya girmek için.
	testHook func(stage string)
	// secrets maskelenecek gizli değerlerin önbelleğidir; secretsGen değiştikçe geçersiz sayılır.
	secrets    []string
	secretsOK  bool
	secretsGen int
	// testSecrets deneme kurulumu onayında kullanıcının girdiği gizli değerlerdir (onay anahtarına göre, yalnız bellekte; deneme örneğinin .env dosyasına yazılır ve örnekle silinir).
	testSecrets   map[string]map[string]string
	testSecretsAt map[string]time.Time
	// testing şu an çalışan deneme örneklerinin kimlikleridir (açılış süpürmesi bunlara dokunmaz).
	testing map[string]bool
	// testSem deneme kurulumlarını sıraya koyar (aynı anda tek deneme: port ve kaynak çakışmaz); tests başlatılmış denemelerin durumudur (K5: eşzamansız).
	testSem chan struct{}
	tests   map[string]*testRun
}

// job bir örneğin arka plan başlatma/yeniden oluşturma işidir.
type job struct {
	cancel context.CancelFunc
	done   chan struct{}
}

// NewService bir kurulum hizmeti kurur.
func NewService(cfg ServiceConfig) *Service {
	if cfg.LookPath == nil {
		cfg.LookPath = exec.LookPath
	}
	if cfg.HomeDir == nil {
		cfg.HomeDir = os.UserHomeDir
	}
	if cfg.Probe == nil {
		cfg.Probe = netProbe{}
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = time.Second
	}
	if cfg.Now == nil {
		cfg.Now = func() time.Time { return time.Now().UTC() }
	}
	if cfg.Logf == nil {
		cfg.Logf = log.Printf
	}
	if cfg.LookupHost == nil {
		cfg.LookupHost = net.DefaultResolver.LookupHost
	}
	if cfg.FreePort == nil {
		cfg.FreePort = freeLoopbackPort
	}
	return &Service{cfg: cfg, locks: map[string]*sync.Mutex{}, jobs: map[string]*job{}, testSecrets: map[string]map[string]string{}, testSecretsAt: map[string]time.Time{}, testing: map[string]bool{}, testSem: make(chan struct{}, 1), tests: map[string]*testRun{}}
}

// objectDescription kurulumla oluşan başlatıcı ve yığının açıklamasıdır. Doğrulanmamış kaynakta (Docker Hub, MCP Registry) paket açıklaması üçüncü taraf metnidir ve ajanların okuduğu list_commands ile
// get_workspace_context'e girerdi: yerine yalnız doğrulanmış paket adından oluşan sabit bir metin konur (özgün metin yalnız panelde, paket görünümünde kalır).
func objectDescription(source string, pkg *Package) string {
	if IsExternalSource(source) {
		return "Doğrulanmamış paket: " + pkg.Name
	}
	return pkg.Description
}

func randomID(prefix string, bytes int) string {
	buf := make([]byte, bytes)
	_, _ = rand.Read(buf)
	return prefix + hex.EncodeToString(buf)
}

// MaxPendingInstalls aynı anda bekleyebilecek kurulum isteği sayısıdır (ajanların paneli isteklerle doldurmasını sınırlar).
const MaxPendingInstalls = 50

// InstallRequest bir kurulum isteğidir. Params yalnız gizli olmayan değerleri taşır.
type InstallRequest struct {
	Name        string
	Source      string
	Version     string
	Params      map[string]string
	RequestedBy string
}

// RequestInstall bekleyen bir kurulum isteği kaydeder. Paket geçerli ve kurulabilir olmalı, parametreler tanımlı ve gizli olmayan olmalıdır. Hiçbir şey indirilmez, kopyalanmaz ya
// da başlatılmaz: kurulumu yalnız kullanıcı panelden onaylar (doğrulanmamış kaynak da asla kendiliğinden onaylanmaz).
func (s *Service) RequestInstall(ctx context.Context, req InstallRequest) (domain.PackageInstall, error) {
	detail, err := s.cfg.Registry.DescribeWith(ctx, req.Name, req.Source, req.Version, req.Params)
	if err != nil {
		return domain.PackageInstall{}, err
	}
	if !detail.Valid {
		return domain.PackageInstall{}, &ProblemsError{Name: detail.Name, Problems: detail.Problems, Unverified: !detail.Verified}
	}
	if !detail.Installable {
		return domain.PackageInstall{}, fmt.Errorf("%w: %s", ErrNotInstallable, notInstallableNote(detail))
	}
	if _, err = resolveParams(detail.Manifest, req.Params, nil, nil); err != nil {
		var missing *MissingParametersError
		if !errors.As(err, &missing) { // eksik zorunlu parametre istekte hata değildir: onayda panelden girilir
			return domain.PackageInstall{}, err
		}
	}
	if pending, listErr := s.cfg.Repo.PackageInstalls(ctx, domain.InstallPending); listErr == nil && len(pending) >= MaxPendingInstalls {
		return domain.PackageInstall{}, ErrTooManyPending
	}
	install := domain.PackageInstall{
		ID: randomID("pi_", 8), Name: detail.Name, Version: detail.Version, Source: detail.Source, Digest: firstNonEmpty(detail.BaseDigest, detail.Digest),
		Params: req.Params, RequestedBy: req.RequestedBy, Status: domain.InstallPending, CreatedAt: s.cfg.Now(),
	}
	if install.RequestedBy == "" {
		install.RequestedBy = "user"
	}
	if err = s.cfg.Repo.SavePackageInstall(ctx, &install); err != nil {
		return domain.PackageInstall{}, err
	}
	// Kayıt defteri için kendiliğinden onay açıksa ve paket koşulları taşıyorsa onay hemen verilir (kayda decided_by "auto:<kayıt defteri kimliği>" (tr_<12 hex>) yazılır; adlar tekrar edebildiği için ad yazılmaz). Onay başarısız olursa istek
	// kayıtlı durumunda kalır (bekleyen ya da başarısız) ve kullanıcı panelden karar verir.
	if registry, ok := s.autoApprovable(ctx, detail, req.Params); ok {
		_, _ = s.Approve(ctx, install.ID, ApproveInput{DecidedBy: "auto:" + registry})
		if current, getErr := s.Install(ctx, install.ID); getErr == nil {
			install = current
		}
	}
	return install, nil
}

// autoApprovable bir isteğin kendiliğinden onaylanıp onaylanamayacağını söyler ve kayıt defteri adını verir. Kural bilinçli olarak dar: kendiliğinden onay yalnız YEREL SÜREÇ BAŞLATMAYAN ve İMAJ
// ÇEKMEYEN paketler içindir. Koşullar (hepsi gerekir):
//   - kaynak, kendiliğinden onayı AÇIK bir ekip kayıt defteridir (yerleşik ve yerel kaynaklarda kendiliğinden onay yoktur; doğrulanmamış kaynaklar asla);
//   - bildirimdeki her yetenek `catalog` ya da `transport: http` olan `mcp`'dir (app/compose ve stdio mcp her zaman panelden onay bekler);
//   - bildirim permissions.filesystem ve permissions.exec istemez;
//   - istek ajan tarafından verilmiş parametre taşımaz (yalnız bildirimdeki varsayılanlar kullanılır: ajan adrese, argümana ya da başlığa girecek değeri insan görmeden seçemez);
//   - girilmemiş zorunlu gizli ya da eksik zorunlu parametre yoktur (üretilen gizli değerler sayılmaz).
//
// Yazma onayı ayrı bir karardır ve kurulumla değişmez: yazan araçlar çağrı başına onay istemeye devam eder.
func (s *Service) autoApprovable(ctx context.Context, detail Detail, params map[string]string) (string, bool) {
	registry, on := s.cfg.Registry.AutoApproveFor(ctx, detail.Source)
	if !on || !detail.Verified || detail.Manifest == nil || len(params) > 0 {
		return "", false
	}
	manifest := detail.Manifest
	if len(manifest.Permissions.Filesystem) > 0 || len(manifest.Permissions.Exec) > 0 || len(manifest.Provides) == 0 {
		return "", false
	}
	for _, capability := range manifest.Provides {
		switch {
		case capability.Type == CapCatalog:
		case capability.Type == CapMCP && capability.MCP != nil && capability.MCP.Transport == "http":
		default:
			return "", false
		}
	}
	if _, err := resolveParams(manifest, nil, nil, nil); err != nil {
		return "", false
	}
	return registry, true
}

func notInstallableNote(d Detail) string {
	for _, c := range d.Capabilities {
		if !c.Installable {
			return c.Type + " " + c.ID + ": " + c.Note
		}
	}
	return "kurulabilir yetenek yok"
}

// Installs kurulum isteklerini döner (status doluysa yalnız o durumdakiler).
func (s *Service) Installs(ctx context.Context, status string) ([]domain.PackageInstall, error) {
	return s.cfg.Repo.PackageInstalls(ctx, status)
}

// Install bir kurulum isteğini döner.
func (s *Service) Install(ctx context.Context, id string) (domain.PackageInstall, error) {
	install, err := s.cfg.Repo.PackageInstall(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return install, ErrUnknownInstall
	}
	return install, err
}

// Reject bekleyen bir isteği reddeder; hiçbir şey oluşturulmamıştı.
func (s *Service) Reject(ctx context.Context, id, reason string) (domain.PackageInstall, error) {
	defer s.lock("install:" + id)()
	install, err := s.Install(ctx, id)
	if err != nil {
		return install, err
	}
	if install.Status != domain.InstallPending {
		return install, ErrNotPending
	}
	now := s.cfg.Now()
	install.Status, install.Reason, install.DecidedAt, install.DecidedBy = domain.InstallRejected, reason, &now, "panel"
	return install, s.cfg.Repo.SavePackageInstall(ctx, &install)
}

// ApproveInput onay anındaki değerlerdir: Secrets gizli parametreler (yalnız panelden), Params istekteki gizli olmayan değerlerin üzerine yazılır.
type ApproveInput struct {
	Secrets map[string]string
	Params  map[string]string
	// DecidedBy kararı veren taraftır (boşsa "panel": onay yalnız panelden gelir).
	DecidedBy string
}

// Approve bekleyen bir isteği onaylar: doğrular, özeti diskten yeniden okur, örnek klasörünü ve kayıtları oluşturur ve örneği "installing" olarak HEMEN döner. İmaj çekme, başlatma,
// port okuma ve hazır olma bekleme arka planda sürer (sonuç örneğin durumundan okunur: ready, not_ready ya da failed). Kurulumdan önceki her hata (özet değişti, gereksinim, parametre)
// hiçbir nesne oluşturmadan döner.
func (s *Service) Approve(ctx context.Context, id string, in ApproveInput) (domain.PackageInstance, error) {
	// Eşzamanlı kısım istemci bağlantısı kopsa bile yarım kalmaz (kayıtlar ve geri alma iptal edilmiş bağlamla yazılamazdı).
	ctx = context.WithoutCancel(ctx)
	defer s.lock("install:" + id)()
	install, err := s.Install(ctx, id)
	if err != nil {
		return domain.PackageInstance{}, err
	}
	if install.Status != domain.InstallPending {
		return domain.PackageInstance{}, ErrNotPending
	}
	merged := map[string]string{}
	for k, v := range install.Params {
		merged[k] = v
	}
	for k, v := range in.Params {
		merged[k] = v
	}
	// Gizli görünen ENV anahtarlarının değerleri panelden onayda gelir: genel parametreden ayrılıp gizli parametre değeri olur (ENV'de yalnız `ANAHTAR=` işaretçisi kalır).
	if install.Source == SourceDockerHub {
		public, envSecrets, splitErr := splitSecretEnv(merged)
		if splitErr != nil {
			return domain.PackageInstance{}, splitErr
		}
		if len(envSecrets) > 0 {
			merged = public
			moved := map[string]string{}
			for k, v := range in.Secrets {
				moved[k] = v
			}
			for k, v := range envSecrets {
				moved[k] = v
			}
			in.Secrets = moved
		}
	}
	detail, err := s.cfg.Registry.DescribeWith(ctx, install.Name, install.Source, install.Version, merged)
	if errors.Is(err, ErrBadParameter) {
		return domain.PackageInstance{}, err // geçersiz parametre isteği düşürmez: kullanıcı panelde düzeltip yeniden onaylar
	}
	if errors.Is(err, ErrSourceDisabled) {
		// Kaynak istekle onay arasında kapatıldı: istek bekler (kalıcı başarısız olmaz); neden görünür kalır, kullanıcı kaynağı açıp aynı isteği onaylayabilir.
		install.Reason = SourceDisabledReason
		_ = s.cfg.Repo.SavePackageInstall(ctx, &install)
		return domain.PackageInstance{}, err
	}
	if err != nil {
		return domain.PackageInstance{}, s.failInstall(ctx, &install, err)
	}
	if !detail.Valid {
		return domain.PackageInstance{}, s.failInstall(ctx, &install, &ProblemsError{Name: detail.Name, Problems: detail.Problems, Unverified: !detail.Verified})
	}
	if !detail.Installable {
		return domain.PackageInstance{}, s.failInstall(ctx, &install, fmt.Errorf("%w: %s", ErrNotInstallable, notInstallableNote(detail)))
	}
	// Doğrulanmamış uzak MCP adresi kurulumda bir kez çözülür: iç, yerel ya da özel bir adrese çözülüyorsa kurulmaz. Çözülemezse istek bekler (kullanıcı yeniden dener).
	if err = s.checkRemoteHosts(ctx, detail); errors.Is(err, ErrUnsupportedRemote) {
		return domain.PackageInstance{}, s.failInstall(ctx, &install, err)
	} else if err != nil {
		return domain.PackageInstance{}, err
	}
	// Özet önbellekten değil diskten okunur: istekten sonra değişen paket kurulamaz. İçeriği parametrelere bağlı paketlerde (ham imaj) bekleyen isteğin bağlandığı özet BaseDigest'tir
	// (imaj etiketi ve özeti); diskteki klasör yine üretilen içeriğin özetine eşit olmalıdır.
	digest, err := Digest(detail.Dir)
	if err != nil {
		return domain.PackageInstance{}, s.failInstall(ctx, &install, err)
	}
	if digest != detail.Digest || firstNonEmpty(detail.BaseDigest, detail.Digest) != install.Digest {
		return domain.PackageInstance{}, s.failInstall(ctx, &install, ErrPackageChanged)
	}
	params, err := resolveParams(detail.Manifest, merged, in.Secrets, nil)
	if err != nil {
		return domain.PackageInstance{}, err // parametre hatası isteği düşürmez: kullanıcı panelde düzeltip yeniden onaylar
	}
	if err = s.checkRequirements(ctx, detail.Manifest); err != nil {
		return domain.PackageInstance{}, err
	}
	// Örnek kimliği önce ayrılır ve örnek kilidi, kayıttan işin başlamasına kadar tutulur: aynı anda gelen kaldırma yarım kurulumun ortasına giremez (kilidi bekler, sonra iptal edip temizler).
	instanceID := randomID("pk_", 8)
	defer s.lock("instance:" + instanceID)()
	prepared, err := s.materialise(ctx, instanceID, detail, digest, params, false)
	if err != nil {
		return prepared.instance, s.failInstall(ctx, &install, err)
	}
	if s.testHook != nil {
		s.testHook("materialised")
	}
	now := s.cfg.Now()
	decidedBy := in.DecidedBy
	if decidedBy == "" {
		decidedBy = "panel"
	}
	install.Status, install.InstanceID, install.DecidedAt, install.DecidedBy, install.Reason = domain.InstallApproved, prepared.instance.ID, &now, decidedBy, ""
	if saveErr := s.cfg.Repo.SavePackageInstall(ctx, &install); saveErr != nil {
		// Nesneler oluşturuldu ama istek kaydı yazılamadı: örnek "failed" işaretlenir (kullanıcı kaldırabilir), iş başlatılmaz.
		prepared.instance.Status, prepared.instance.StatusReason = domain.PackageFailed, s.Scrub("kurulum kaydı yazılamadı: "+saveErr.Error())
		_ = s.cfg.Repo.SavePackageInstance(ctx, &prepared.instance)
		s.invalidateSecrets()
		return prepared.instance, saveErr
	}
	s.invalidateSecrets()
	if !s.startJob(prepared.instance.ID, func(jobCtx context.Context) {
		s.run(jobCtx, prepared.instance, prepared.pkg, &prepared.params, prepared.targets, prepared.launchers, prepared.connectors, false)
	}) {
		prepared.instance.Status, prepared.instance.StatusReason = domain.PackageFailed, "sunucu kapanıyor"
		_ = s.cfg.Repo.SavePackageInstance(ctx, &prepared.instance)
	}
	return prepared.instance, nil
}

// prepared başlatılmaya hazır örnektir (nesneler ve klasör oluşturuldu).
type prepared struct {
	instance  domain.PackageInstance
	pkg       *Package
	params    ResolvedParams
	targets   []appTarget
	launchers map[string][]string
	// connectors mcp yeteneği kimliğine göre bağlayıcı kayıt kimlikleridir.
	connectors map[string]string
}

func (s *Service) failInstall(ctx context.Context, install *domain.PackageInstall, cause error) error {
	now := s.cfg.Now()
	install.Status, install.Reason, install.DecidedAt = domain.InstallFailed, s.Scrub(cause.Error()), &now
	_ = s.cfg.Repo.SavePackageInstall(ctx, install)
	return cause
}

// checkRequirements kurulumdan önce gereksinimleri denetler ve karşılanmayanları birlikte bildirir.
func (s *Service) checkRequirements(ctx context.Context, pkg *Package) error {
	var unmet []string
	if home, err := s.cfg.HomeDir(); err != nil || home == "" {
		unmet = append(unmet, "ev klasörü ($HOME) belirlenemedi: ana makine yolu korumaları ona dayanır, bu yüzden kurulum yapılamaz")
	}
	if pkg.Requires.Docker {
		if err := s.cfg.Platform.DockerAvailable(ctx); err != nil {
			unmet = append(unmet, "Docker kullanılamıyor: "+err.Error())
		}
	}
	if text := pkg.Requires.AgentShell; text != "" && s.cfg.Version != "" {
		if rng, err := ParseRange(text); err == nil {
			if current, perr := ParseVersion(s.cfg.Version); perr == nil && !rng.Satisfies(current) {
				unmet = append(unmet, fmt.Sprintf("AgentShell %s gerekli (kurulu: %s)", text, s.cfg.Version))
			}
		}
	}
	for _, binary := range pkg.Requires.Binaries {
		if _, err := s.cfg.LookPath(binary); err != nil {
			unmet = append(unmet, fmt.Sprintf("%s bulunamadı (PATH)", binary))
		}
	}
	if len(pkg.Requires.Packages) > 0 {
		instances, err := s.cfg.Repo.PackageInstances(ctx)
		if err != nil {
			return err
		}
		instances = withoutTests(instances)
		for _, req := range pkg.Requires.Packages {
			if !hasInstalled(instances, req) {
				text := req.Name
				if req.Version != "" {
					text += " " + req.Version
				}
				unmet = append(unmet, "kurulu paket gerekli: "+text)
			}
		}
	}
	if len(unmet) > 0 {
		return &RequirementError{Unmet: unmet}
	}
	return nil
}

func hasInstalled(instances []domain.PackageInstance, req PackageReq) bool {
	for _, inst := range instances {
		if inst.Name != req.Name || inst.Status != domain.PackageReady {
			continue
		}
		if req.Version == "" {
			return true
		}
		rng, err := ParseRange(req.Version)
		version, verr := ParseVersion(inst.Version)
		if err == nil && verr == nil && rng.Satisfies(version) {
			return true
		}
	}
	return false
}

// instanceDir örneğin klasörüdür.
// InstanceDir bir örneğin klasörüdür (<örnekler kökü>/<kısa kimlik>).
func (s *Service) InstanceDir(shortID string) string { return s.instanceDir(shortID) }

func (s *Service) instanceDir(shortID string) string {
	return filepath.Join(s.cfg.InstancesDir, shortID)
}

// newShortID çakışmayan 6 karakterlik bir kısa kimlik üretir (compose projesi as-<kısa kimlik>).
func (s *Service) newShortID(ctx context.Context) (string, error) {
	for i := 0; i < 20; i++ {
		id := randomID("", 3)
		if _, err := s.cfg.Repo.PackageInstance(ctx, id); errors.Is(err, store.ErrNotFound) {
			if _, statErr := os.Lstat(s.instanceDir(id)); errors.Is(statErr, fs.ErrNotExist) {
				return id, nil
			}
		} else if err != nil {
			return "", err
		}
	}
	return "", errors.New("kısa kimlik üretilemedi")
}

// copyPackage özetin kapsadığı dosyaları (ve yalnız onları) örnek klasörüne kopyalar; sembolik bağ ya da .git gibi atlanan adlar taşınmaz.
func copyPackage(src, dst string) ([]string, error) {
	tree, real, err := scanDir(src)
	if err != nil {
		return nil, err
	}
	if len(tree.Symlinks) > 0 {
		return nil, fmt.Errorf("sembolik bağ kabul edilmez: %s", tree.Symlinks[0])
	}
	var rels []string
	for _, file := range tree.Files {
		target := filepath.Join(dst, filepath.FromSlash(file.Rel))
		if err = os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return nil, err
		}
		data, readErr := os.ReadFile(filepath.Join(real, filepath.FromSlash(file.Rel)))
		if readErr != nil {
			return nil, fmt.Errorf("%s okunamadı: %v", file.Rel, causeOf(readErr))
		}
		if err = os.WriteFile(target, data, 0o644); err != nil {
			return nil, err
		}
		rels = append(rels, file.Rel)
	}
	return rels, nil
}

// writeEnvFile örneğin compose klasörüne 0600 .env yazar: bütün parametre değerleri ve COMPOSE_PROJECT_NAME. Gizli değerler yalnız bu dosyadadır.
func writeEnvFile(dir, project string, params *ResolvedParams) error {
	vars := map[string]string{"COMPOSE_PROJECT_NAME": project}
	for k, v := range params.Values {
		vars[k] = v
	}
	text, err := FormatEnvFile(vars)
	if err != nil {
		return err
	}
	path := filepath.Join(dir, ".env")
	if err = os.WriteFile(path, []byte(text), 0o600); err != nil {
		return err
	}
	return os.Chmod(path, 0o600)
}

// appDirs paketin app yeteneklerinin compose klasörlerini ve dosya adlarını örnek klasörüne göre çözer.
type appTarget struct {
	capability Capability
	dir        string
	file       string
}

func (s *Service) appTargets(instanceDir string, pkg *Package) []appTarget {
	var out []appTarget
	for _, capability := range pkg.Provides {
		if capability.Type != CapApp {
			continue
		}
		full := filepath.Join(instanceDir, filepath.FromSlash(capability.App.Compose))
		out = append(out, appTarget{capability: capability, dir: filepath.Dir(full), file: filepath.Base(full)})
	}
	return out
}

// materialise örneği kurar: klasör, .env, nesneler, başlatma, hazır olma, çıktılar. Başlatmadan önceki hata her şeyi geri alır; sonrası durumda nesneler kalır.
func (s *Service) materialise(ctx context.Context, instanceID string, detail Detail, digest string, params ResolvedParams, test bool) (prepared, error) {
	s.mu.Lock() // kısa ad ayırma bölümü: iki eşzamanlı onay aynı kısa kimliği almasın
	short, err := s.newShortID(ctx)
	if err == nil {
		err = os.MkdirAll(s.cfg.InstancesDir, 0o700)
	}
	if err == nil {
		err = os.Mkdir(s.instanceDir(short), 0o700) // ayırma: klasörün kendisi rezervasyondur
	}
	s.mu.Unlock()
	if err != nil {
		return prepared{}, err
	}
	pkg := detail.Manifest
	instance := domain.PackageInstance{
		ID: instanceID, ShortID: short, Name: pkg.Name, Version: pkg.Version, Source: detail.Source, Digest: digest,
		Params: params.Public, SecretNames: params.SecretNames, Status: domain.PackageInstalling, CreatedAt: s.cfg.Now(), Test: test,
	}
	project := projectName(instance)
	dir := s.instanceDir(short)
	files, err := copyPackage(detail.Dir, dir)
	if err != nil {
		_ = os.RemoveAll(dir)
		return prepared{instance: instance}, err
	}
	instance.Files = files
	// Kopyalanan içerik onaylanan özetle aynı olmalı (onay ile kopyalama arasında paket değişmiş olabilir).
	if copied, derr := Digest(dir); derr != nil || copied != digest {
		_ = os.RemoveAll(dir)
		return prepared{instance: instance}, ErrPackageChanged
	}
	targets := s.appTargets(dir, pkg)
	for _, envDir := range envDirs(dir, pkg, targets) {
		if err = writeEnvFile(envDir, project, &params); err != nil {
			_ = os.RemoveAll(dir)
			return prepared{instance: instance}, fmt.Errorf(".env yazılamadı: %v", causeOf(err))
		}
	}
	if err = s.cfg.Repo.SavePackageInstance(ctx, &instance); err != nil {
		_ = os.RemoveAll(dir)
		return prepared{instance: instance}, err
	}
	position := 0
	record := func(kind, id string) error {
		position++
		return s.cfg.Repo.AddPackageObject(ctx, domain.PackageObject{InstanceID: instance.ID, Kind: kind, ObjectID: id, Position: position})
	}
	rollback := func(cause error) (prepared, error) {
		_ = s.removeObjects(ctx, instance.ID)
		_ = s.cfg.Repo.DeletePackageInstance(ctx, instance.ID)
		_ = os.RemoveAll(dir)
		s.invalidateSecrets()
		return prepared{instance: instance}, cause
	}
	launchersByApp := map[string][]string{}
	for _, target := range targets {
		app := target.capability.App
		var ids []string
		for _, service := range app.Services {
			name := fmt.Sprintf("%s · %s", pkg.Title, short)
			if len(app.Services) > 1 {
				name = fmt.Sprintf("%s · %s · %s", pkg.Title, service, short)
			}
			id, createErr := s.cfg.Platform.CreateLauncher(ctx, LauncherSpec{
				Name: name, Description: objectDescription(instance.Source, pkg), Dir: target.dir, ComposeFile: target.file, Project: project, Service: service,
				StopPolicy: app.StopPolicy, Tags: launcherTags(short, test),
			})
			if createErr != nil {
				return rollback(fmt.Errorf("launcher oluşturulamadı: %v", createErr))
			}
			if err = record(ObjectLauncher, id); err != nil {
				return rollback(err)
			}
			ids = append(ids, id)
		}
		launchersByApp[target.capability.ID] = ids
		if len(ids) > 1 {
			stackID, stackErr := s.cfg.Platform.CreateStack(ctx, fmt.Sprintf("%s · %s", pkg.Title, short), objectDescription(instance.Source, pkg), ids)
			if stackErr != nil {
				return rollback(fmt.Errorf("yığın oluşturulamadı: %v", stackErr))
			}
			if err = record(ObjectStack, stackID); err != nil {
				return rollback(err)
			}
		}
	}
	for _, capability := range pkg.Provides {
		if capability.Type != CapCatalog {
			continue
		}
		bundle, readErr := readInside(dir, capability.Catalog.Bundle)
		if readErr != nil {
			return rollback(readErr)
		}
		created, applyErr := s.cfg.Platform.ApplyCatalog(ctx, CatalogRequest{InstanceID: instance.ID, ShortID: short, Name: fmt.Sprintf("%s · %s", pkg.Title, short), Bundle: bundle})
		for _, object := range created {
			if err = record(object.Kind, object.ID); err != nil {
				return rollback(err)
			}
		}
		if applyErr != nil {
			return rollback(fmt.Errorf("katalog uygulanamadı: %w", applyErr))
		}
	}
	// MCP bağlayıcıları: kayıt onayda parametrelerden üretilir (gizli değer yazılmaz); bağlanma başlatma işinde yapılır.
	connectorIDs := map[string]string{}
	for _, capability := range pkg.Provides {
		if capability.Type != CapMCP {
			continue
		}
		rec, renderErr := renderConnector(instance, dir, capability, &params)
		if renderErr != nil {
			return rollback(fmt.Errorf("bağlayıcı yapılandırması üretilemedi: %v", renderErr))
		}
		id, createErr := s.cfg.Platform.CreateConnector(ctx, rec, short)
		if createErr != nil {
			return rollback(fmt.Errorf("bağlayıcı oluşturulamadı: %v", createErr))
		}
		if err = record(ObjectConnector, id); err != nil {
			_ = s.cfg.Platform.DeleteConnector(ctx, id)
			return rollback(err)
		}
		connectorIDs[capability.ID] = id
	}
	// Buradan sonra nesneler kalır: başlatma ya da hazır olma hatası örneği "failed"/"not_ready" yapar, kullanıcı inceleyip kaldırır.
	return prepared{instance: instance, pkg: pkg, params: params, targets: targets, launchers: launchersByApp, connectors: connectorIDs}, nil
}

// run başlatır, hazır olmayı bekler ve çıktıları üretir; örneği kaydeder. İptal edilebilir bir arka plan işidir: ctx iptal edilirse (kaldırma, parametre güncelleme, kapanış) örnek durumu
// yazılmaz (iptal eden taraf temizliği yapar). recreate doluysa launcher'lar yeniden oluşturulur. Başlatmadan önce örnek klasörünün özeti onaylanan özetle karşılaştırılır.
func (s *Service) run(ctx context.Context, instance domain.PackageInstance, pkg *Package, params *ResolvedParams, targets []appTarget, launchers map[string][]string, connectors map[string]string, recreate bool) domain.PackageInstance {
	return s.runWith(ctx, instance, pkg, params, targets, launchers, connectors, recreate, nil)
}

// runWith run'dır; final doluysa son durum yazılmadan önce ona sorulur (status, yolsuz ve gizli değersiz neden ve yazılacak örnek): true dönerse durum YAZILMAZ (güncelleme akışı başarısız sonucu
// geri almak için araya girer); false dönerse örnek (final'in değiştirdiği hâliyle) yazılır, böylece başarı ve geçmiş satırı tek yazımda kalıcı olur.
func (s *Service) runWith(ctx context.Context, instance domain.PackageInstance, pkg *Package, params *ResolvedParams, targets []appTarget, launchers map[string][]string, connectors map[string]string, recreate bool, final func(status, reason string, instance *domain.PackageInstance) bool) domain.PackageInstance {
	redact := redactor(params)
	finish := func(status, reason string) domain.PackageInstance {
		if ctx.Err() != nil {
			return instance
		}
		instance.Status, instance.StatusReason = status, s.Scrub(redact(reason))
		if final != nil && final(status, instance.StatusReason, &instance) {
			return instance
		}
		_ = s.cfg.Repo.SavePackageInstance(context.Background(), &instance)
		return instance
	}
	instance.Status, instance.StatusReason = domain.PackageInstalling, ""
	_ = s.cfg.Repo.SavePackageInstance(context.Background(), &instance)
	// Kurulum klasörü onaydan sonra değişmiş olabilir (aynı kullanıcının başka bir süreci): özet tutmuyorsa hiçbir şey başlatılmaz.
	if err := s.verifyInstanceDir(instance); err != nil {
		return finish(domain.PackageFailed, err.Error())
	}
	project := projectName(instance)
	ports := map[string]int{}
	outputs, secretOutputs := map[string]string{}, []string(nil)
	for _, target := range targets {
		app := target.capability.App
		for _, id := range launchers[target.capability.ID] {
			if err := s.cfg.Platform.StartLauncher(ctx, id, recreate); err != nil {
				return finish(domain.PackageFailed, "başlatılamadı: "+err.Error())
			}
		}
		appPorts, reason := s.waitReady(ctx, project, app)
		for k, v := range appPorts {
			ports[k] = v
		}
		if reason != "" {
			instance.Ports = ports
			return finish(domain.PackageNotReady, reason)
		}
		rendered, secrets, err := renderOutputs(app, params, ports, true)
		if err != nil {
			instance.Ports = ports
			return finish(domain.PackageNotReady, err.Error())
		}
		for k, v := range rendered {
			outputs[k] = v
		}
		secretOutputs = append(secretOutputs, secrets...)
	}
	instance.Ports, instance.Outputs, instance.SecretOutputs = ports, outputs, secretOutputs
	// MCP bağlayıcıları: hepsi bağlanır; en kötü sonuç örnek durumudur (failed > not_ready > ready). Bağlantı, tools/list ve bildirimdeki denetimler sonucu belirler.
	worst, worstReason := domain.PackageReady, ""
	for _, capability := range pkg.Provides {
		if capability.Type != CapMCP {
			continue
		}
		result := s.cfg.Platform.ConnectConnector(ctx, connectors[capability.ID])
		if ctx.Err() != nil {
			return instance
		}
		if rank(result.Status) > rank(worst) {
			worst, worstReason = result.Status, result.Reason
		}
	}
	result := finish(worst, worstReason)
	// Son sonucu yazarken bağlayıcı bu arada devre dışı kaldıysa (hızlı art arda çökme) durum olayı "installing" yüzünden atılmıştı: örnek bağlayıcının durumuna eşlenir.
	if ctx.Err() == nil && worst != domain.PackageFailed {
		for _, capability := range pkg.Provides {
			if capability.Type != CapMCP {
				continue
			}
			if state, reason := s.cfg.Platform.ConnectorState(ctx, connectors[capability.ID]); state == domain.PackageDisabled {
				return finish(domain.PackageDisabled, reason)
			}
		}
	}
	return result
}

// redactor gizli değerleri bir metinden siler (günlük, hata ve durum nedeni gizli değer taşımasın).
func redactor(params *ResolvedParams) func(string) string {
	var secrets []string
	for _, name := range params.SecretNames {
		if v := params.Values[name]; len(v) >= 4 {
			secrets = append(secrets, v)
		}
	}
	return func(text string) string {
		for _, secret := range secrets {
			text = strings.ReplaceAll(text, secret, MaskedValue)
		}
		return text
	}
}

// rank örnek durumlarının kötülük sırasıdır (bağlayıcı sonuçlarını birleştirmek için).
func rank(status string) int {
	switch status {
	case domain.PackageFailed:
		return 2
	case domain.PackageNotReady:
		return 1
	}
	return 0
}

// checkRemoteHosts MCP Registry'den gelen uzak (http) bağlayıcıların ana makinesini kurulumda bir kez çözer ve hepsinin genel adreslere çözüldüğünü doğrular (ErrUnsupportedRemote: "Desteklenmeyen uzak adres").
// Eşleme sırasında zaten yalnız https ve genel görünen adlar kabul edilir; bu denetim DNS'in iç bir adrese işaret etmesini yakalar. Kurulumdan sonraki DNS değişiklikleri (rebinding) bu denetimin dışındadır.
func (s *Service) checkRemoteHosts(ctx context.Context, detail Detail) error {
	if detail.Source != SourceMCPRegistry || detail.Manifest == nil {
		return nil
	}
	for _, capability := range detail.Manifest.Provides {
		if capability.Type != CapMCP || capability.MCP == nil || capability.MCP.Transport != "http" {
			continue
		}
		host := authorityHost(capability.MCP.URL)
		if ip, err := netip.ParseAddr(host); err == nil {
			if !publicAddr(ip) {
				return ErrUnsupportedRemote
			}
			continue
		}
		lookupCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		addrs, err := s.cfg.LookupHost(lookupCtx, host)
		cancel()
		if err != nil || len(addrs) == 0 {
			return ErrRemoteUnresolved
		}
		for _, addr := range addrs {
			ip, parseErr := netip.ParseAddr(strings.TrimSpace(addr))
			if parseErr != nil || !publicAddr(ip) {
				return ErrUnsupportedRemote
			}
		}
	}
	return nil
}

// launcherTags örneğin launcher'larının etiketleridir; deneme kurulumlarında ayrıca deneme etiketi vardır (launcher Run'ları Test işaretiyle oluşur).
func launcherTags(short string, test bool) []string {
	tags := []string{"marketplace", short}
	if test {
		tags = append(tags, domain.TestLauncherTag)
	}
	return tags
}
