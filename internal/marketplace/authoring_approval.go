package marketplace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/store"
)

// Yazım araçlarının onayları (M4a): bir süreç başlatan ya da bir adrese bağlanan deneme çalıştırması ve geçici örnek kuran deneme kurulumu, paket ÖZETİ başına bir kez kullanıcının panelden onayını ister.
// Ajan-yazımı bir paket de ana makinede çalışan koddur: onay yoksa hiçbir süreç başlatılmaz. Onaylanan özet hatırlanır; paket değişirse (özet değişir) yeniden onay gerekir. Onay yalnız panelden verilir.

// AuthoringRepo yazım onaylarının deposudur (*store.Store uygular).
type AuthoringRepo interface {
	SaveAuthoringApproval(ctx context.Context, v *domain.AuthoringApproval) error
	AuthoringApproval(ctx context.Context, id string) (domain.AuthoringApproval, error)
	AuthoringApprovals(ctx context.Context, status string) ([]domain.AuthoringApproval, error)
}

// ErrUnknownApproval böyle bir onay isteği olmadığını söyler.
var ErrUnknownApproval = errors.New("onay isteği bulunamadı")

// AuthoringApprovalTTL bekleyen bir yazım isteğinin ömrüdür: süresi dolan istek "expired" olur ve onaylanamaz (ajan yeniden ister).
const AuthoringApprovalTTL = time.Hour

// expireStale süresi dolan bekleyen istekleri "expired" yapar (kayıt kalır) ve listeyi günceller.
func (s *Service) expireStale(ctx context.Context, items []domain.AuthoringApproval) {
	cutoff := s.cfg.Now().Add(-AuthoringApprovalTTL)
	for i := range items {
		if items[i].Status == domain.InstallPending && items[i].CreatedAt.Before(cutoff) {
			items[i].Status = domain.AuthoringExpired
			now := s.cfg.Now()
			items[i].DecidedAt = &now
			_ = s.cfg.Authoring.SaveAuthoringApproval(ctx, &items[i])
		}
	}
}

// paramsHash parametre değerlerinin kararlı özetidir (boşsa boş).
func paramsHash(params map[string]string) string {
	if len(params) == 0 {
		return ""
	}
	keys := make([]string, 0, len(params))
	for key := range params {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	sum := sha256.New()
	for _, key := range keys {
		fmt.Fprintf(sum, "%d:%s=%d:%s;", len(key), key, len(params[key]), params[key])
	}
	return hex.EncodeToString(sum.Sum(nil))[:24]
}

func approvalKey(kind, digest, hash string) string { return kind + "|" + digest + "|" + hash }

// approvalNeed bir onay isteğinin içeriğidir.
type approvalNeed struct {
	Kind        string
	Name        string
	Version     string
	Digest      string
	Params      map[string]string
	Summary     []string
	SecretNames []string
	RequestedBy string
}

// ensureApproval paket özeti için onay var mı bakar: onaylıysa (deneme kurulumunda gerekli gizli değerler de bellekteyse) true döner; değilse bekleyen kaydı (yoksa yenisini) döner.
func (s *Service) ensureApproval(ctx context.Context, need approvalNeed) (bool, domain.AuthoringApproval, error) {
	if s.cfg.Authoring == nil {
		return false, domain.AuthoringApproval{}, ErrAuthoringUnavailable
	}
	defer s.lock("authoring")()
	hash := paramsHash(need.Params)
	all, err := s.cfg.Authoring.AuthoringApprovals(ctx, "")
	if err != nil {
		return false, domain.AuthoringApproval{}, err
	}
	s.expireStale(ctx, all)
	var pending *domain.AuthoringApproval
	pendingCount := 0
	for i := range all {
		item := all[i]
		if item.Status == domain.InstallPending {
			pendingCount++
		}
		if item.Kind != need.Kind || item.Digest != need.Digest || item.ParamsHash != hash {
			continue
		}
		switch item.Status {
		case domain.InstallApproved:
			if len(need.SecretNames) == 0 || s.hasTestSecrets(approvalKey(need.Kind, need.Digest, hash), need.SecretNames) {
				return true, item, nil
			}
		case domain.InstallPending:
			if pending == nil {
				pending = &item
			}
		}
	}
	if pending != nil {
		return false, *pending, nil
	}
	if pendingCount >= MaxPendingInstalls {
		return false, domain.AuthoringApproval{}, ErrAuthoringPendingFull
	}
	created := domain.AuthoringApproval{
		ID: randomID("aa_", 8), Kind: need.Kind, Name: need.Name, Version: need.Version, Digest: need.Digest, ParamsHash: hash, Params: need.Params, Summary: need.Summary,
		SecretNames: need.SecretNames, RequestedBy: need.RequestedBy, Status: domain.InstallPending, CreatedAt: s.cfg.Now(),
	}
	if created.RequestedBy == "" {
		created.RequestedBy = "ajan"
	}
	if err = s.cfg.Authoring.SaveAuthoringApproval(ctx, &created); err != nil {
		return false, domain.AuthoringApproval{}, err
	}
	return false, created, nil
}

func (s *Service) hasTestSecrets(key string, names []string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	have := s.testSecrets[key]
	for _, name := range names {
		if have[name] == "" {
			return false
		}
	}
	return true
}

func (s *Service) testSecretsFor(key string) map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]string, len(s.testSecrets[key]))
	for k, v := range s.testSecrets[key] {
		out[k] = v
	}
	return out
}

// AuthoringApprovals yazım onaylarını döner (status doluysa yalnız o durumdakiler).
func (s *Service) AuthoringApprovals(ctx context.Context, status string) ([]domain.AuthoringApproval, error) {
	if s.cfg.Authoring == nil {
		return nil, ErrAuthoringUnavailable
	}
	items, err := s.cfg.Authoring.AuthoringApprovals(ctx, "")
	if err != nil {
		return nil, err
	}
	s.expireStale(ctx, items)
	if status == "" {
		return items, nil
	}
	out := items[:0:0]
	for _, item := range items {
		if item.Status == status {
			out = append(out, item)
		}
	}
	return out, nil
}

// AuthoringApproval bir onay isteğini döner.
func (s *Service) AuthoringApproval(ctx context.Context, id string) (domain.AuthoringApproval, error) {
	if s.cfg.Authoring == nil {
		return domain.AuthoringApproval{}, ErrAuthoringUnavailable
	}
	item, err := s.cfg.Authoring.AuthoringApproval(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return item, ErrUnknownApproval
	}
	if err == nil {
		one := []domain.AuthoringApproval{item}
		s.expireStale(ctx, one)
		item = one[0]
	}
	return item, err
}

// ApproveAuthoring bekleyen bir yazım isteğini onaylar. Deneme kurulumunda secrets, onay ekranının sorduğu gizli parametrelerdir: yalnız bellekte tutulur, deneme örneğinin .env dosyasına yazılır ve örnekle
// birlikte silinir. Yalnız panelden çağrılır.
func (s *Service) ApproveAuthoring(ctx context.Context, id string, secrets map[string]string) (domain.AuthoringApproval, error) {
	defer s.lock("authoring")()
	item, err := s.AuthoringApproval(ctx, id)
	if err != nil {
		return item, err
	}
	if item.Status != domain.InstallPending {
		return item, ErrNotPending
	}
	asked := map[string]bool{}
	for _, name := range item.SecretNames {
		asked[name] = true
	}
	for name := range secrets {
		if !asked[name] {
			return item, fmt.Errorf("%w: %q", ErrUnknownParameter, name)
		}
	}
	var missing []string
	for _, name := range item.SecretNames {
		if strings.TrimSpace(secrets[name]) == "" {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return item, &MissingParametersError{Names: missing}
	}
	now := s.cfg.Now()
	item.Status, item.DecidedAt = domain.InstallApproved, &now
	if err = s.cfg.Authoring.SaveAuthoringApproval(ctx, &item); err != nil {
		return item, err
	}
	if len(secrets) > 0 {
		s.mu.Lock()
		s.testSecrets[approvalKey(item.Kind, item.Digest, item.ParamsHash)] = copyMap(secrets)
		s.mu.Unlock()
		s.invalidateSecrets()
	}
	return item, nil
}

func copyMap(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// RejectAuthoring bekleyen bir yazım isteğini reddeder.
func (s *Service) RejectAuthoring(ctx context.Context, id string) (domain.AuthoringApproval, error) {
	defer s.lock("authoring")()
	item, err := s.AuthoringApproval(ctx, id)
	if err != nil {
		return item, err
	}
	if item.Status != domain.InstallPending {
		return item, ErrNotPending
	}
	now := s.cfg.Now()
	item.Status, item.DecidedAt = domain.InstallRejected, &now
	return item, s.cfg.Authoring.SaveAuthoringApproval(ctx, &item)
}

// AuthoringLink bir onay isteğinin panel alt yoludur (/marketplace/ sonrası).
func AuthoringLink(id string) string { return "authoring/" + id }
