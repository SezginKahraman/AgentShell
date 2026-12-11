package runtime

import (
	"context"
	"errors"
	"fmt"

	"github.com/agentshell/agentshell/internal/dockerapi"
	"github.com/agentshell/agentshell/internal/domain"
)

// DockerEngine Docker Engine istemcisini döner (pazar yeri örneklerinin konteyner durumu ve günlükleri için).
func (m *Manager) DockerEngine(ctx context.Context) (*dockerapi.Client, error) {
	return m.dockerClient(ctx)
}

// DockerCompose docker compose sarmalayıcısını döner. cleanEnv doluysa çağrı ana makine ortamını miras almaz (pazar yeri örnekleri).
func (m *Manager) DockerCompose(ctx context.Context, cleanEnv bool) (dockerapi.Compose, error) {
	binary, err := m.dockerBinary()
	if err != nil {
		return dockerapi.Compose{}, err
	}
	client, err := m.dockerClient(ctx)
	if err != nil {
		return dockerapi.Compose{}, err
	}
	return dockerapi.Compose{Binary: binary, Socket: client.Socket(), CleanEnv: cleanEnv}, nil
}

// PackageEnvResolver pazar yeri örneklerinin bağlantı çıktılarını (gizliler dahil) süreç ortamı olarak çözer (kimlik listesi -> ENV haritası).
type PackageEnvResolver func(ctx context.Context, ids []string) (map[string]string, error)

// SetPackageEnvResolver `package_env` çözümleyicisini bağlar (başlangıçta bir kez). Bağlı değilse package_env kullanan komut başlatılamaz.
func (m *Manager) SetPackageEnvResolver(resolver PackageEnvResolver) {
	m.packageEnvMu.Lock()
	m.packageEnv = resolver
	m.packageEnvMu.Unlock()
}

// ResolvePackageEnv örnek kimliklerini ortam değişkenlerine çözer; boş liste boş haritadır.
func (m *Manager) ResolvePackageEnv(ctx context.Context, ids []string) (map[string]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	m.packageEnvMu.RLock()
	resolver := m.packageEnv
	m.packageEnvMu.RUnlock()
	if resolver == nil {
		return nil, errors.New("pazar yeri kurulumu yapılandırılmadı: package_env kullanılamaz")
	}
	return resolver(ctx, ids)
}

// resolveCommandEnv komutun parametrelerini ve package_env çıktılarını geçici ortama (TransientEnv: Run kaydına yazılmaz) çözer.
func (m *Manager) resolveCommandEnv(ctx context.Context, c domain.CommandDefinition, values map[string]string) (map[string]string, []byte, error) {
	transient, stdin, err := domain.ResolveCommandParameters(c.Parameters, values)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %v", domain.ErrInvalidCommandParameters, err)
	}
	if len(c.PackageEnv) == 0 {
		return transient, stdin, nil
	}
	packageEnv, err := m.ResolvePackageEnv(ctx, c.PackageEnv)
	if err != nil {
		return nil, nil, err
	}
	merged := make(map[string]string, len(transient)+len(packageEnv))
	for k, v := range packageEnv {
		merged[k] = v
	}
	for k, v := range transient { // açıkça verilen parametre, örnek çıktısını ezer
		merged[k] = v
	}
	return merged, stdin, nil
}

// SetSecretValuesProvider süreç çıktısında maskelenecek gizli değerlerin kaynağını bağlar (pazar yeri örneklerinin gizli parametreleri). Her yeni süreçte çağrılır; sonuç
// önbellekten gelmelidir.
func (m *Manager) SetSecretValuesProvider(provider func() []string) {
	m.packageEnvMu.Lock()
	m.secretsProvider = provider
	m.packageEnvMu.Unlock()
}

func (m *Manager) secretValues() []string {
	m.packageEnvMu.RLock()
	provider := m.secretsProvider
	m.packageEnvMu.RUnlock()
	if provider == nil {
		return nil
	}
	return provider()
}

// OnClose Manager kapanırken (süreçler durdurulmadan önce) çalışacak bir işlev ekler; pazar yeri arka plan kurulumlarını iptal etmek için kullanılır.
func (m *Manager) OnClose(hook func()) {
	m.packageEnvMu.Lock()
	m.closeHooks = append(m.closeHooks, hook)
	m.packageEnvMu.Unlock()
}

// PackageSecretsResolver verilen pazar yeri örneklerinin gizli parametre değerlerini verir (bir HTTP gönderimine enjekte edilen örneklerin değerleri o gönderimde maskelensin diye).
type PackageSecretsResolver func(ctx context.Context, ids []string) ([]string, error)

// SetPackageSecretsResolver gönderim maskesi için örnek gizli değerleri kaynağını bağlar.
func (m *Manager) SetPackageSecretsResolver(resolver PackageSecretsResolver) {
	m.packageEnvMu.Lock()
	m.packageSecrets = resolver
	m.packageEnvMu.Unlock()
}

// packageMaskPatterns bir HTTP isteğinin `package_env` örneklerinin gizli değerlerinden maske kalıpları üretir. Yalnız o istekle enjekte edilen örnekler maskelenir (package_env'siz bir istek
// maskelenmez); çözümlenemezse maske uygulanmaz (gönderim zaten aynı kimliklerle hata verir).
func (m *Manager) packageMaskPatterns(ctx context.Context, ids []string) [][]byte {
	if len(ids) == 0 {
		return nil
	}
	m.packageEnvMu.RLock()
	resolver := m.packageSecrets
	m.packageEnvMu.RUnlock()
	if resolver == nil {
		return nil
	}
	values, err := resolver(ctx, ids)
	if err != nil {
		return nil
	}
	return maskPatterns(values)
}
