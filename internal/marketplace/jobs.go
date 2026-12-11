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
	s.mu.Lock()
	l := s.locks[key]
	if l == nil {
		l = &sync.Mutex{}
		s.locks[key] = l
	}
	s.mu.Unlock()
	l.Lock()
	return l.Unlock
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
		if instances[i].Status != domain.PackageInstalling || s.hasJob(instances[i].ID) {
			continue // canlı bir işi olan örnek yarım kalmış değildir
		}
		instances[i].Status, instances[i].StatusReason = domain.PackageFailed, "sunucu yeniden başladı"
		if err = s.cfg.Repo.SavePackageInstance(ctx, &instances[i]); err != nil {
			return err
		}
	}
	return nil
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

var shortIDPattern = regexp.MustCompile(`^[0-9a-f]{6}$`)

// instanceProject örneğin compose proje adını kısa kimlikten türetir; kayıt bozuksa (kısa kimlik 6 onaltılık hane değilse) hata döner. Compose yalnız bu ada dokunur.
func instanceProject(instance domain.PackageInstance) (string, error) {
	if !shortIDPattern.MatchString(instance.ShortID) {
		return "", fmt.Errorf("örnek kaydı bozuk: kısa kimlik %q geçersiz", instance.ShortID)
	}
	return "as-" + instance.ShortID, nil
}

// verifyInstanceDir örnek klasöründeki ONAYLANAN dosyaların özetini onaylanan özetle karşılaştırır. Yalnız kayıtlı dosya kümesine bakılır: konteynerin yazdığı veri, ek dosyalar
// ve .env özeti etkilemez (yanlış alarm yok). Dosya kümesi kayıtlı değilse (eski kayıt) klasörün .env hariç tamamı karşılaştırılır.
func (s *Service) verifyInstanceDir(instance domain.PackageInstance) error {
	dir := s.instanceDir(instance.ShortID)
	var digest string
	var err error
	if len(instance.Files) > 0 {
		// Yalnız DEĞİŞİKLİK kalıcıdır (dosya yok, düz dosya değil, özet farklı); geçici bir okuma hatası ErrInstanceChanged olmaz ve normal geri çekilmeye girebilir.
		for _, rel := range instance.Files {
			info, statErr := os.Lstat(filepath.Join(dir, filepath.FromSlash(rel)))
			switch {
			case statErr == nil && info.Mode().IsRegular():
			case statErr == nil || errors.Is(statErr, fs.ErrNotExist):
				return ErrInstanceChanged
			default:
				return fmt.Errorf("kurulum klasörü okunamadı: %v", causeOf(statErr))
			}
		}
		digest, err = DigestFiles(dir, instance.Files)
	} else {
		digest, err = DigestExcluding(dir, ".env")
	}
	if err != nil {
		return fmt.Errorf("kurulum klasörü okunamadı: %v", err)
	}
	if digest != instance.Digest {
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
