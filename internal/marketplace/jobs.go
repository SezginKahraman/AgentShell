package marketplace

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

// lock anahtarlı bir kilit alır ve bırakıcıyı döner. Kilitler yalnız kısa, birbirinden bağımsız bölümleri serileştirir (aynı isteğin iki onayı, aynı örneğin kaldırma/güncelleme sırası);
// uzun süren bekleme (hazır olma) hiçbir kilidin altında yapılmaz.
func (s *Service) lock(key string) func() {
	l := s.lockFor(key)
	l.Lock()
	return l.Unlock
}

func (s *Service) lockFor(key string) *sync.Mutex {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.locks[key]
	if l == nil {
		l = &sync.Mutex{}
		s.locks[key] = l
	}
	return l
}

// lockCtx lock gibidir ama beklerken bağlam iptal edilirse vazgeçer (false döner). Arka plan işleri kilidi bu yolla alır: kilidi tutan Kaldır/SetParameters işi iptal edip bitmesini beklediği için
// kilide takılı bir iş onu sonsuza dek bekletirdi.
func (s *Service) lockCtx(ctx context.Context, key string) (func(), bool) {
	l := s.lockFor(key)
	for !l.TryLock() {
		select {
		case <-ctx.Done():
			return nil, false
		case <-time.After(10 * time.Millisecond):
		}
	}
	return l.Unlock, true
}

// startJob bir örnek için iptal edilebilir arka plan işi başlatır; Shutdown sonrasında false döner (iş başlamaz). Aynı örneğin önceki işi önce iptal edilip beklenir.
func (s *Service) startJob(instanceID string, work func(ctx context.Context)) bool {
	s.cancelJob(instanceID)
	ctx, cancel := context.WithCancel(context.Background())
	j := &job{cancel: cancel, done: make(chan struct{})}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		cancel()
		return false
	}
	s.jobs[instanceID] = j
	s.wg.Add(1)
	s.mu.Unlock()
	go func() {
		defer s.wg.Done()
		defer close(j.done)
		defer cancel()
		defer func() {
			s.mu.Lock()
			if s.jobs[instanceID] == j {
				delete(s.jobs, instanceID)
			}
			s.mu.Unlock()
		}()
		work(ctx)
	}()
	return true
}

// cancelJob örneğin çalışan işini iptal eder ve bitmesini bekler (iş iptale hızla uyar: hazır olma beklemesi ve Docker çağrıları bağlamı izler).
func (s *Service) cancelJob(instanceID string) {
	s.mu.Lock()
	j := s.jobs[instanceID]
	s.mu.Unlock()
	if j != nil {
		j.cancel()
		<-j.done
	}
}

// shutdownWait kapanışta işlerin bitmesi için en çok beklenen süredir (bağlamı yok sayan bir çağrıya takılan iş kapanışı sonsuza dek tutmasın).
var shutdownWait = 10 * time.Second

// Shutdown yeni işleri reddeder, çalışan işleri iptal eder ve en çok 10 sn bitmelerini bekler (sunucu kapanışı). Yarım kalan örnekler bir sonraki açılışta Reconcile ile "failed" olur.
func (s *Service) Shutdown() {
	s.mu.Lock()
	s.closed = true
	jobs := make([]*job, 0, len(s.jobs))
	for _, j := range s.jobs {
		jobs = append(jobs, j)
	}
	s.mu.Unlock()
	for _, j := range jobs {
		j.cancel()
	}
	done := make(chan struct{})
	go func() { s.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(shutdownWait):
	}
}

func (s *Service) hasJob(instanceID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.jobs[instanceID]
	return ok
}

// dropLock anahtarlı kilit tablosundan bir girdiyi siler (örnek kaldırıldıktan sonra tablo büyümesin).
func (s *Service) dropLock(key string) {
	s.mu.Lock()
	delete(s.locks, key)
	s.mu.Unlock()
}

// Reconcile sunucu açılışında "installing" kalmış örnekleri (süreç yarıda kesildi) "failed" yapar; nesneleri ve klasörü yerinde bırakır, kullanıcı kaldırabilir.
func (s *Service) Reconcile(ctx context.Context) error {
	instances, err := s.cfg.Repo.PackageInstances(ctx)
	if err != nil {
		return err
	}
	for i := range instances {
		// Güncelleme işareti olan örnek yarım kalmış bir GÜNCELLEMEDİR: ResumeUpdates önceki sürümü geri yükler (burada "failed" yapılmaz).
		if instances[i].UpdateMarker != nil || instances[i].Status != domain.PackageInstalling || s.hasJob(instances[i].ID) {
			continue // canlı bir işi olan örnek yarım kalmış değildir
		}
		instances[i].Status, instances[i].StatusReason = domain.PackageFailed, "sunucu yeniden başladı"
		if err = s.cfg.Repo.SavePackageInstance(ctx, &instances[i]); err != nil {
			return err
		}
	}
	s.sweepOrphanBackups(instances)
	return nil
}

// sweepOrphanBackups açılışta sahipsiz artıkları siler: (1) güncelleme işareti taşımayan örneklerin (ya da artık olmayan örneklerin) <kısa kimlik>.bak yedekleri (eski gizli değerleri taşır),
// (2) yarım kalmış kaldırmadan <kısa kimlik>.rm klasörleri, (3) kaydı olmayan ve adı 6 onaltılık hane olan örnek klasörlerindeki .env dosyaları (kayıt silinmiş, klasör silinememiş; .env gizli değerleri
// taşır). Üçüncüde klasörün TAMAMI silinmez (içinde kullanıcı verisi olabilir), yalnız .env dosyaları. Bu güvenlidir çünkü Reconcile httpapi.New içinde, dinleyici Serve başlamadan ve hiçbir onay
// (Approve) mümkün değilken çalışır: o süreçte kurulum için ayrılmış (kayıttan önce oluşturulan) bir klasör uçuşta olamaz; kaydı olmayan her kısa kimlikli klasör sahipsizdir. İşaretli örneğin
// yedeğine ve kayıtlı örneklerin klasörüne dokunulmaz. Silinen her yol sunucu günlüğüne yazılır (ajanlara dönmez).
func (s *Service) sweepOrphanBackups(instances []domain.PackageInstance) {
	entries, err := os.ReadDir(s.cfg.InstancesDir)
	if err != nil {
		return
	}
	inProgress, known := map[string]bool{}, map[string]bool{}
	for _, instance := range instances {
		known[instance.ShortID] = true
		if instance.UpdateMarker != nil {
			inProgress[instance.ShortID] = true
		}
	}
	for _, entry := range entries {
		name := entry.Name()
		full := filepath.Join(s.cfg.InstancesDir, name)
		if short, ok := strings.CutSuffix(name, ".bak"); ok && short != "" {
			if !inProgress[short] {
				s.sweepRemove(full)
			}
		} else if short, ok = strings.CutSuffix(name, ".rm"); ok && shortIDPattern.MatchString(short) {
			s.sweepRemove(full)
		} else if entry.IsDir() && shortIDPattern.MatchString(name) && !known[name] {
			s.sweepEnvFiles(full)
		}
	}
}

// sweepRemove bir yolu (klasörse tamamını) siler ve günlüğe yazar.
func (s *Service) sweepRemove(path string) {
	if err := os.RemoveAll(path); err != nil {
		s.cfg.Logf("pazar yeri: açılış temizliği %s silinemedi: %v", path, err)
		return
	}
	s.cfg.Logf("pazar yeri: açılış temizliği sahipsiz yolu sildi: %s", path)
}

// sweepEnvFiles kaydı olmayan bir örnek klasöründeki .env dosyalarını siler (klasörün geri kalanına dokunmaz); sembolik bağlar izlenmez.
func (s *Service) sweepEnvFiles(root string) {
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.Type().IsRegular() && entry.Name() == ".env" {
			s.sweepRemove(path)
		}
		return nil
	})
}

var socketPath = regexp.MustCompile(`(?:unix://)?(?:~|/)[^\s"'<>]*\.sock\b`)

// Scrub bir metinden sunucu yollarını siler. Sıra: kurulum klasörü, ev klasörü (boşluk içerse de dizge olarak değiştirilir), en son Docker soketi (artık "~/..." ya da "/..." ile başlar).
// Ajanlara dönen durum nedenleri ve hatalar bundan geçer. Ev klasörü ve kurulum klasörü dışındaki yollar (ör. başka bir veri klasörü) süzülmez.
func (s *Service) Scrub(text string) string {
	if dir := s.cfg.InstancesDir; dir != "" {
		for _, candidate := range uniqueStrings(dir, resolvedPath(dir)) {
			text = strings.ReplaceAll(text, candidate, "<kurulum klasörü>")
		}
	}
	if home, err := s.cfg.HomeDir(); err == nil && home != "" && home != "/" {
		for _, candidate := range uniqueStrings(home, resolvedPath(home)) {
			text = strings.ReplaceAll(text, candidate, "~")
		}
	}
	return socketPath.ReplaceAllString(text, "<docker soketi>")
}

func resolvedPath(p string) string {
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return real
	}
	return p
}

func uniqueStrings(values ...string) []string {
	seen := map[string]bool{}
	var out []string
	for _, v := range values {
		if v != "" && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	// uzun olan önce: iç içe yollar doğru değişsin
	sort.Slice(out, func(i, j int) bool { return len(out[i]) > len(out[j]) })
	return out
}

// projectName örneğin compose proje adıdır: as-<kısa kimlik>; deneme kurulumlarında as-test-<kısa kimlik> (gerçek örneklerin projeleriyle ve birimleriyle asla çakışmaz).
func projectName(instance domain.PackageInstance) string {
	if instance.Test {
		return "as-test-" + instance.ShortID
	}
	return "as-" + instance.ShortID
}

var shortIDPattern = regexp.MustCompile(`^[0-9a-f]{6}$`)

// instanceProject örneğin compose proje adını kısa kimlikten türetir; kayıt bozuksa (kısa kimlik 6 onaltılık hane değilse) hata döner. Compose yalnız bu ada dokunur.
func instanceProject(instance domain.PackageInstance) (string, error) {
	if !shortIDPattern.MatchString(instance.ShortID) {
		return "", fmt.Errorf("örnek kaydı bozuk: kısa kimlik %q geçersiz", instance.ShortID)
	}
	return projectName(instance), nil
}

// verifyInstanceDir örnek klasöründeki ONAYLANAN dosyaların özetini onaylanan özetle karşılaştırır. Yalnız kayıtlı dosya kümesine bakılır: konteynerin yazdığı veri, ek dosyalar
// ve .env özeti etkilemez (yanlış alarm yok). Dosya kümesi kayıtlı değilse (eski kayıt) klasörün .env hariç tamamı karşılaştırılır.
func (s *Service) verifyInstanceDir(instance domain.PackageInstance) error {
	err := s.verifyFiles(instance.ShortID, instance.Files, instance.Digest)
	if err == nil || instance.UpdateMarker == nil || !errors.Is(err, ErrInstanceChanged) {
		return err
	}
	// Güncelleme sürerken dosyalar eski sürümden yeniye (ya da geri) geçer: ikisinden birine uyan klasör geçerlidir. İkisine de uymuyorsa dosyalar o an yarım değişiyordur: bu KALICI bir değişiklik
	// DEĞİL, geçici bir durumdur (ErrInstanceChanged olmaz; bağlayıcı yöneticisi kalıcı durdurmaz, yeniden dener).
	marker := instance.UpdateMarker
	if s.verifyFiles(instance.ShortID, marker.ToFiles, marker.ToDigest) == nil {
		return nil
	}
	return errors.New("güncelleme sürüyor: dosyalar değişiyor, kısa süre sonra yeniden denenecek")
}

// verifyFiles örnek klasöründeki dosyaların verilen özetle uyuştuğunu denetler (files boşsa .env dışı bütün klasör).
func (s *Service) verifyFiles(shortID string, files []string, want string) error {
	dir := s.instanceDir(shortID)
	var digest string
	var err error
	if len(files) > 0 {
		// Yalnız DEĞİŞİKLİK kalıcıdır (dosya yok, düz dosya değil, özet farklı); geçici bir okuma hatası ErrInstanceChanged olmaz ve normal geri çekilmeye girebilir.
		for _, rel := range files {
			info, statErr := os.Lstat(filepath.Join(dir, filepath.FromSlash(rel)))
			switch {
			case statErr == nil && info.Mode().IsRegular():
			case statErr == nil || errors.Is(statErr, fs.ErrNotExist):
				return ErrInstanceChanged
			default:
				return fmt.Errorf("kurulum klasörü okunamadı: %v", causeOf(statErr))
			}
		}
		digest, err = DigestFiles(dir, files)
	} else {
		digest, err = DigestExcluding(dir, ".env")
	}
	if err != nil {
		return fmt.Errorf("kurulum klasörü okunamadı: %v", err)
	}
	if digest != want {
		return ErrInstanceChanged
	}
	return nil
}

// invalidateSecrets maskelenecek gizli değer önbelleğini geçersiz kılar (kurulum, kaldırma, parametre güncelleme).
func (s *Service) invalidateSecrets() {
	s.mu.Lock()
	s.secretsOK = false
	s.secretsGen++
	s.mu.Unlock()
}

// SecretValues bütün örneklerin gizli parametre değerlerini döner (süreç çıktısı maskeleme için). Sonuç önbellektendir; .env dosyaları yalnız değişiklikte yeniden okunur.
func (s *Service) SecretValues() []string {
	s.mu.Lock()
	if s.secretsOK {
		values := s.secrets
		s.mu.Unlock()
		return values
	}
	gen := s.secretsGen
	s.mu.Unlock()
	var values []string
	if instances, err := s.cfg.Repo.PackageInstances(context.Background()); err == nil {
		for _, instance := range instances {
			values = append(values, s.instanceSecrets(instance)...)
		}
	}
	s.mu.Lock()
	if s.secretsGen == gen {
		s.secrets, s.secretsOK = values, true
	}
	s.mu.Unlock()
	return values
}
