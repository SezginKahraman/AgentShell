package marketplace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/store"
)

// Instances kurulu örnekleri döner (çıktılar maskelidir; ajanlara açık). Deneme kurulumları (package_test) Kurulu'da görünmez.
func (s *Service) Instances(ctx context.Context) ([]domain.PackageInstance, error) {
	all, err := s.cfg.Repo.PackageInstances(ctx)
	if err != nil {
		return nil, err
	}
	return withoutTests(all), nil
}

// withoutTests deneme kurulumlarını listeden çıkarır.
func withoutTests(instances []domain.PackageInstance) []domain.PackageInstance {
	out := instances[:0:0]
	for _, instance := range instances {
		if !instance.Test {
			out = append(out, instance)
		}
	}
	return out
}

// Instance bir örneği kimliği ya da kısa kimliğiyle döner.
func (s *Service) Instance(ctx context.Context, id string) (domain.PackageInstance, error) {
	instance, err := s.cfg.Repo.PackageInstance(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return instance, ErrUnknownInstance
	}
	return instance, err
}

// InstanceManifest bir örneğin KENDİ klasöründeki (kurulumda kopyalanan) bildirimidir. Parametre formu gibi örnek ekranları canlı kaynaktan değil bundan kurulur: doğrulanmamış bir kaynak kapalıyken de çalışır ve
// üçüncü tarafa hiçbir istek atmaz.
func (s *Service) InstanceManifest(ctx context.Context, id string) (*Package, error) {
	instance, err := s.Instance(ctx, id)
	if err != nil {
		return nil, err
	}
	pkg, _, err := s.loadPackage(instance)
	return pkg, err
}

// Outputs örneğin bağlantı çıktılarını sıralı döner; gizli parametre içerenler maskelidir ve Secret işaretlidir (ajanlara dönen biçim).
func Outputs(instance domain.PackageInstance) []Output {
	secret := map[string]bool{}
	for _, name := range instance.SecretOutputs {
		secret[name] = true
	}
	names := make([]string, 0, len(instance.Outputs))
	for name := range instance.Outputs {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]Output, len(names))
	for i, name := range names {
		out[i] = Output{Name: name, Value: instance.Outputs[name], Secret: secret[name]}
	}
	return out
}

// loadPackage örnek klasöründeki (kurulumda kopyalanan) bildirimi okur.
func (s *Service) loadPackage(instance domain.PackageInstance) (*Package, string, error) {
	dir := s.instanceDir(instance.ShortID)
	pkg, problems := LoadManifest(dir)
	if pkg == nil {
		return nil, dir, fmt.Errorf("örnek klasörü okunamadı (%s): %v", instance.ShortID, problems)
	}
	return pkg, dir, nil
}

// storedValues örneğin .env dosyasındaki parametre değerleridir (gizliler dahil; yalnız panel ve package_env içindir).
func (s *Service) storedValues(instance domain.PackageInstance, pkg *Package, targets []appTarget) (ResolvedParams, error) {
	params := ResolvedParams{Values: map[string]string{}, Public: map[string]string{}, SecretNames: instance.SecretNames}
	dirs := envDirs(s.instanceDir(instance.ShortID), pkg, targets)
	if len(dirs) == 0 {
		return params, nil
	}
	data, err := os.ReadFile(filepath.Join(dirs[0], ".env"))
	if err != nil {
		return params, fmt.Errorf(".env okunamadı (%s)", instance.ShortID)
	}
	vars, err := ParseEnvFile(string(data))
	if err != nil {
		return params, err
	}
	for _, p := range pkg.Parameters {
		params.Values[p.Name] = vars[p.Name]
		if p.Type != ParamSecret {
			params.Public[p.Name] = vars[p.Name]
		}
	}
	return params, nil
}

// connectionOutputs örneğin gerçek (maskesiz) bağlantı çıktılarını üretir.
func (s *Service) connectionOutputs(instance domain.PackageInstance) ([]Output, error) {
	pkg, dir, err := s.loadPackage(instance)
	if err != nil {
		return nil, err
	}
	targets := s.appTargets(dir, pkg)
	params, err := s.storedValues(instance, pkg, targets)
	if err != nil {
		return nil, err
	}
	var all []Output
	for _, target := range targets {
		rendered, secrets, renderErr := renderOutputs(target.capability.App, &params, instance.Ports, false)
		if renderErr != nil {
			return nil, renderErr
		}
		isSecret := map[string]bool{}
		for _, name := range secrets {
			isSecret[name] = true
		}
		for _, name := range sortedStringKeys(rendered) {
			all = append(all, Output{Name: name, Value: rendered[name], Secret: isSecret[name]})
		}
	}
	return all, nil
}

// RevealOutputs örneğin gizli parçalar dahil gerçek çıktılarını döner. YALNIZ panel için (göster / kopyala); ajan uçlarına bağlanmaz.
func (s *Service) RevealOutputs(ctx context.Context, id string) ([]Output, error) {
	instance, err := s.Instance(ctx, id)
	if err != nil {
		return nil, err
	}
	if instance.Status != domain.PackageReady {
		return nil, fmt.Errorf("örnek hazır değil: %s", instance.Status)
	}
	return s.connectionOutputs(instance)
}

// Env örneklerin bağlantı çıktılarını (gizliler dahil) bir sürecin ortamına verilecek harita olarak üretir: run / save_command / HTTP istekleri `package_env` ile bunu kullanır.
// Ajan değeri hiçbir yanıtta görmez; AgentShell süreç ortamına yazar. Hazır olmayan örnek ya da çakışan çıktı adı hata.
func (s *Service) Env(ctx context.Context, ids []string) (map[string]string, error) {
	env := map[string]string{}
	owner := map[string]string{}
	for _, id := range ids {
		instance, err := s.Instance(ctx, id)
		if err != nil {
			return nil, err
		}
		if instance.Status != domain.PackageReady {
			return nil, fmt.Errorf("%w: %s (%s): bağlantı bilgisi verilemez", ErrInstanceNotReady, instance.ShortID, instance.Status)
		}
		outputs, err := s.connectionOutputs(instance)
		if err != nil {
			return nil, err
		}
		for _, output := range outputs {
			if previous, taken := owner[output.Name]; taken && previous != instance.ShortID {
				return nil, fmt.Errorf("çıktı adı %s hem %s hem %s örneğinde var: package_env'de birini seç", output.Name, previous, instance.ShortID)
			}
			owner[output.Name] = instance.ShortID
			env[output.Name] = output.Value
		}
	}
	return env, nil
}

// removeObjects örneğin kayıtlı nesnelerini ters sırada siler ve kayıtlarını kaldırır; ilk hatada durur.
func (s *Service) removeObjects(ctx context.Context, instanceID string) error {
	objects, err := s.cfg.Repo.PackageObjects(ctx, instanceID)
	if err != nil {
		return err
	}
	for i := len(objects) - 1; i >= 0; i-- {
		object := objects[i]
		switch object.Kind {
		case ObjectStack:
			err = s.cfg.Platform.DeleteStack(ctx, object.ObjectID)
		case ObjectLauncher:
			err = s.cfg.Platform.DeleteLauncher(ctx, object.ObjectID)
		case ObjectConnector:
			err = s.cfg.Platform.DeleteConnector(ctx, object.ObjectID)
		default:
			err = s.cfg.Platform.DeleteCatalogObject(ctx, object.Kind, object.ObjectID)
		}
		if err != nil {
			return fmt.Errorf("%s %s silinemedi: %v", object.Kind, object.ObjectID, err)
		}
		if err = s.cfg.Repo.RemovePackageObject(ctx, instanceID, object.Kind, object.ObjectID); err != nil {
			return err
		}
	}
	return nil
}

// UninstallResult kaldırmanın sonucudur: KeptVolumes silinmeyen birimlerdir ("verileri de sil" onaylanmadıysa).
type UninstallResult struct {
	KeptVolumes []string `json:"kept_volumes,omitempty"`
	// Warning kayıt silindiği halde örnek klasörünün silinemediğini söyler (klasör .env ve gizli değerleri taşır; açılışta süpürme siler).
	Warning string `json:"warning,omitempty"`
}

// leftoverDirWarning kaldırma sonucunda klasör silinemediğinde dönen sabit uyarıdır.
const leftoverDirWarning = "Paket kaldırıldı ancak klasörü silinemedi; sunucu yeniden başlayınca temizlenecek"

// Uninstall bir örneği kaldırır: varsa arka plan işini iptal eder, compose projesini indirir (birimler yalnız removeVolumes ile silinir), örneğin oluşturduğu nesneleri ters sırayla
// siler ve klasörünü kaldırır. Yalnız örneğin KENDİ kayıtlı as-<kısa kimlik> projesine ve kendi nesnelerine dokunulur. Paket bildirimi kaybolmuşsa kayıtlı nesneler ve proje adıyla
// dosyasız `compose -p <proje> down` yapılır. Yarıda kalırsa örnek durur ve yeniden denenebilir.
func (s *Service) Uninstall(ctx context.Context, id string, removeVolumes bool) (UninstallResult, error) {
	ctx = context.WithoutCancel(ctx) // kaldırma istemci bağlantısı kopsa da yarım kalmaz
	var result UninstallResult
	instance, err := s.Instance(ctx, id)
	if err != nil {
		return result, err
	}
	key := "instance:" + instance.ID
	unlock := s.lock(key)
	defer unlock()
	// Kilidi beklerken başka bir kaldırma işi bitirmiş olabilir: kaydı yeniden oku; artık yoksa sonuç aynıdır (idempotent), hata değildir.
	instance, err = s.Instance(ctx, instance.ID)
	if errors.Is(err, ErrUnknownInstance) {
		s.dropLock(key)
		return result, nil
	}
	if err != nil {
		return result, err
	}
	s.cancelJob(instance.ID) // yarım kalmış kurulum önce durdurulur, sonra temizlenir
	project, err := instanceProject(instance)
	if err != nil {
		return result, err
	}
	dir := s.instanceDir(instance.ShortID)
	pkg, _, loadErr := s.loadPackage(instance)
	var targets []appTarget
	if loadErr == nil {
		targets = s.appTargets(dir, pkg)
	}
	hasLauncher := hasAppObjects(ctx, s.cfg.Repo, instance.ID)
	// Önce launcher Run'ları kapatılır (kayıtlar "çalışıyor" kalmasın); hata önemsizdir, compose down asıl işi yapar.
	if objects, listErr := s.cfg.Repo.PackageObjects(ctx, instance.ID); listErr == nil {
		for _, object := range objects {
			if object.Kind == ObjectLauncher {
				_ = s.cfg.Platform.StopLauncher(ctx, object.ObjectID)
			}
		}
	}
	// Birimler konteynerler silinmeden önce listelenir (anonim birimler yalnız konteynerden bulunur); "verileri de sil" onaylanmadıysa kullanıcıya kalanlar bildirilir.
	var volumes []string
	if len(targets) > 0 || hasLauncher {
		volumes, _ = s.cfg.Platform.Volumes(ctx, project)
	}
	if len(targets) > 0 {
		for _, target := range targets {
			if err = s.cfg.Platform.ComposeDown(ctx, target.dir, []string{target.file}, project, removeVolumes); err != nil {
				return result, s.markUninstall(ctx, instance, fmt.Errorf("compose down başarısız: %v", err))
			}
		}
	} else if hasLauncher {
		// Bildirim ya da klasör kayıp: proje adıyla dosyasız indir (Compose etiketlerden çalışır).
		if mkErr := os.MkdirAll(s.cfg.InstancesDir, 0o700); mkErr != nil {
			return result, s.markUninstall(ctx, instance, fmt.Errorf("compose down başarısız: %v", causeOf(mkErr)))
		}
		if err = s.cfg.Platform.ComposeDown(ctx, s.cfg.InstancesDir, nil, project, removeVolumes); err != nil {
			return result, s.markUninstall(ctx, instance, fmt.Errorf("compose down başarısız: %v", err))
		}
	}
	if !removeVolumes {
		result.KeptVolumes = volumes
	}
	if err = s.removeObjects(ctx, instance.ID); err != nil {
		return result, s.markUninstall(ctx, instance, err)
	}
	// Önce kayıt silinir; klasör ve yedek ancak kayıt silindikten sonra gider. Kayıt silinemezse hiçbir dosya silinmemiştir (işaretli örneğin tek sağlam kopyası yedektir). Kayıt silindikten sonra klasör ya da yedek
	// silinemezse kayıt yeniden yazılmaz (diriltir); kalan yedeği açılışta süpürme siler, kalan klasörün adı yeni kurulumlarca kullanılmaz.
	if err = s.cfg.Repo.DeletePackageInstance(ctx, instance.ID); err != nil {
		return result, err
	}
	s.invalidateSecrets()
	if removeInstanceDir(s.cfg.InstancesDir, instance.ShortID) != nil {
		result.Warning = leftoverDirWarning
	}
	s.dropLock(key) // tablo her kullanılmış kimlikle büyümesin
	return result, nil
}

func hasAppObjects(ctx context.Context, repo Repo, instanceID string) bool {
	objects, err := repo.PackageObjects(ctx, instanceID)
	if err != nil {
		return true
	}
	for _, o := range objects {
		if o.Kind == ObjectLauncher {
			return true
		}
	}
	return false
}

func (s *Service) markUninstall(ctx context.Context, instance domain.PackageInstance, cause error) error {
	instance.StatusReason = s.Scrub("kaldırma yarım kaldı: " + cause.Error())
	_ = s.cfg.Repo.SavePackageInstance(ctx, &instance)
	return cause
}

// removeInstanceDir yalnız örnek köküne ait <kısa kimlik> klasörünü ve yedeğini siler (yol kaçışına karşı kontrollü). Klasör önce <kısa kimlik>.rm adına atomik yeniden adlandırılır, sonra silinir: silme
// yarıda kalırsa (ör. konteynerin farklı kullanıcıyla yazdığı veri) kalan, açılışta süpürmenin sildiği ".rm" adını taşır ve kısa kimlik yeni kurulumlara serbest kalır. Hata dönerse kalan dosyalar vardır.
func removeInstanceDir(root, shortID string) error {
	if shortID == "" || strings.ContainsAny(shortID, `/\.`) {
		return fmt.Errorf("geçersiz kısa kimlik %q", shortID)
	}
	// Yarım ya da bitmiş bir güncellemenin yedeği (eski .env ve gizli değerleri taşır) de kaldırılır; yedek silinemese de klasöre yine de dokunulur.
	bakErr := os.RemoveAll(filepath.Join(root, shortID+".bak"))
	dir, trash := filepath.Join(root, shortID), filepath.Join(root, shortID+".rm")
	if _, err := os.Lstat(dir); err != nil {
		if os.IsNotExist(err) {
			return bakErr
		}
		return err
	}
	_ = os.RemoveAll(trash) // önceki yarım silmeden kalan
	if err := os.Rename(dir, trash); err != nil {
		return err
	}
	if err := os.RemoveAll(trash); err != nil {
		return err
	}
	return bakErr
}

// SetParameters bir örneğin parametrelerini günceller: .env yeniden yazılır ve örnek "installing" olarak HEMEN döner; launcher'ların yeniden oluşturulması, hazır olma ve çıktıların
// yeniden üretilmesi arka planda sürer (sonuç örneğin durumundan okunur). Verilmeyen parametreler olduğu gibi kalır (gizliler dahil). Gizli değer yalnız panelden gelir.
func (s *Service) SetParameters(ctx context.Context, id string, params, secrets map[string]string) (domain.PackageInstance, error) {
	ctx = context.WithoutCancel(ctx)
	instance, err := s.Instance(ctx, id)
	if err != nil {
		return instance, err
	}
	defer s.lock("instance:" + instance.ID)()
	if err = restoreFailedError(instance); err != nil {
		return instance, err
	}
	if instance.UpdateMarker != nil {
		return instance, fmt.Errorf("%w: güncelleme sürüyor", ErrBusy)
	}
	// Ham imajın PORTS, ENV ve VOLUME_PATH değerleri compose dosyasına yazılıdır: kurulumdan sonra değiştirmek hiçbir şeyi değiştirmez, bu yüzden reddedilir. Ret, çalışan işi İPTAL ETMEDEN önce yapılır
	// (sürmekte olan kurulum ya da güncelleme yarıda kesilip örnek "installing"de bırakılmasın).
	if instance.Source == SourceDockerHub {
		return instance, fmt.Errorf("%w: ham imajın parametreleri kurulumdan sonra değiştirilemez; paketi kaldırıp yeniden kur ya da tarife çevir", ErrBadParameter)
	}
	s.cancelJob(instance.ID)
	instance, err = s.Instance(ctx, id)
	if err != nil {
		return instance, err
	}
	pkg, dir, err := s.loadPackage(instance)
	if err != nil {
		return instance, err
	}
	targets := s.appTargets(dir, pkg)
	existing, err := s.storedValues(instance, pkg, targets)
	if err != nil {
		return instance, err
	}
	resolved, err := resolveParams(pkg, params, secrets, existing.Values)
	if err != nil {
		return instance, err
	}
	project, err := instanceProject(instance)
	if err != nil {
		return instance, err
	}
	for _, envDir := range envDirs(dir, pkg, targets) {
		if err = writeEnvFile(envDir, project, &resolved); err != nil {
			return instance, fmt.Errorf(".env yazılamadı: %v", causeOf(err))
		}
	}
	s.invalidateSecrets()
	instance.Params, instance.SecretNames = resolved.Public, resolved.SecretNames
	instance.Status, instance.StatusReason = domain.PackageInstalling, ""
	if err = s.cfg.Repo.SavePackageInstance(ctx, &instance); err != nil {
		return instance, err
	}
	objects, err := s.cfg.Repo.PackageObjects(ctx, instance.ID)
	if err != nil {
		return instance, err
	}
	launchers := s.launchersByApp(pkg, objects)
	// Bağlayıcı kayıtları yeni parametre değerleriyle yeniden üretilir; bağlantı iş içinde yenilenir (parametre güncellemesi yeniden bağlar).
	connectors := s.connectorsByCap(ctx, pkg, objects)
	for _, capability := range pkg.Provides {
		if capability.Type != CapMCP {
			continue
		}
		rec, renderErr := renderConnector(instance, dir, capability, &resolved)
		if renderErr == nil {
			renderErr = s.cfg.Platform.UpdateConnector(ctx, connectors[capability.ID], rec)
		}
		if renderErr != nil {
			instance.Status, instance.StatusReason = domain.PackageFailed, s.Scrub("bağlayıcı yapılandırması güncellenemedi: "+renderErr.Error())
			_ = s.cfg.Repo.SavePackageInstance(ctx, &instance)
			return instance, renderErr
		}
	}
	s.startJob(instance.ID, func(jobCtx context.Context) {
		s.run(jobCtx, instance, pkg, &resolved, targets, launchers, connectors, true)
	})
	return instance, nil
}

// launchersByApp kayıtlı launcher nesnelerini app yeteneklerine sırayla dağıtır (oluşturma sırası: her app için servis sayısı kadar launcher).
func (s *Service) launchersByApp(pkg *Package, objects []domain.PackageObject) map[string][]string {
	var ids []string
	for _, o := range objects {
		if o.Kind == ObjectLauncher {
			ids = append(ids, o.ObjectID)
		}
	}
	out := map[string][]string{}
	next := 0
	for _, capability := range pkg.Provides {
		if capability.Type != CapApp {
			continue
		}
		for range capability.App.Services {
			if next < len(ids) {
				out[capability.ID] = append(out[capability.ID], ids[next])
				next++
			}
		}
	}
	return out
}

// instanceSecrets bir örneğin gizli parametre değerlerini .env'den okur.
func (s *Service) instanceSecrets(instance domain.PackageInstance) []string {
	if len(instance.SecretNames) == 0 {
		return nil
	}
	pkg, dir, err := s.loadPackage(instance)
	if err != nil {
		return nil
	}
	params, err := s.storedValues(instance, pkg, s.appTargets(dir, pkg))
	if err != nil {
		return nil
	}
	var values []string
	for _, name := range instance.SecretNames {
		values = appendSecret(values, params.Values[name])
	}
	return values
}

// appendSecret gizli değeri ve (farklıysa) baştaki/sondaki boşlukları atılmış biçimini maskelenecek değerlere ekler: başlık değerleri bağlantıda kırpıldığı için yanıtta ve
// günlükte kırpılmış biçim görünebilir.
func appendSecret(values []string, value string) []string {
	if value == "" {
		return values
	}
	values = append(values, value)
	if trimmed := strings.TrimSpace(value); trimmed != "" && trimmed != value {
		values = append(values, trimmed)
	}
	return values
}

// SecretValuesFor verilen örneklerin gizli parametre değerlerini döner (bir HTTP gönderiminde yalnız o gönderime enjekte edilen örneklerin değerleri maskelensin diye).
func (s *Service) SecretValuesFor(ctx context.Context, ids []string) ([]string, error) {
	var values []string
	for _, id := range ids {
		instance, err := s.Instance(ctx, id)
		if err != nil {
			return nil, err
		}
		values = append(values, s.instanceSecrets(instance)...)
	}
	return values, nil
}

// VerifyInstance örnek klasöründeki ONAYLANAN dosyaların özetini onaylanan özetle karşılaştırır (bağlayıcı yöneticisi her bağlanmadan önce çağırır: stdio sürecini çalıştıran dosyalar
// onaydan sonra değiştiyse hiçbir şey çalıştırılmaz). Uyuşmazlıkta "kurulum klasörü değişti" hatası döner.
func (s *Service) VerifyInstance(ctx context.Context, instanceID string) error {
	instance, err := s.Instance(ctx, instanceID)
	if err != nil {
		return err
	}
	return s.verifyInstanceDir(instance)
}

// ConnectorValues bir örneğin parametre değerlerini (gizliler dahil) .env'den okur ve gizli olanların değerlerini ayrıca verir. YALNIZ bağlayıcı yöneticisi içindir: değerler bir sürece ya da
// isteğe bağlantı anında verilir, hiçbir yanıta ya da kayda yazılmaz.
func (s *Service) ConnectorValues(ctx context.Context, instanceID string) (map[string]string, []string, error) {
	instance, err := s.Instance(ctx, instanceID)
	if err != nil {
		return nil, nil, err
	}
	pkg, dir, err := s.loadPackage(instance)
	if err != nil {
		return nil, nil, err
	}
	params, err := s.storedValues(instance, pkg, s.appTargets(dir, pkg))
	if err != nil {
		return nil, nil, err
	}
	var secrets []string
	for _, name := range instance.SecretNames {
		secrets = appendSecret(secrets, params.Values[name])
	}
	return params.Values, secrets, nil
}
