package connectors

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

// Yazma onayı: bildirimde `tools.writes` ile işaretli bir araç çağrılınca (ve bağlayıcının write_approval ayarı açıkken) çağrı bekleyen bir onay olur; kullanıcı panelden onaylar ya da reddeder.
// Onaylar yalnız bellektedir: AgentShell kapanınca bekleyenler "unavailable" çözülür (kapanışa dek ayakta kalan bir onay yoktur).
//
// Durum makinesi tek kilit altındadır: her onayın sonucu (outcome) bir kez ve kilit altında belirlenir. Resolve (onay/ret) 200 döndüğünde sonuç belirlenmiştir; süre dolumu ya da iptal onu
// artık geri alamaz. Zamanlayıcı da aynı kilit altında "hâlâ bekliyorsa" kuralıyla çalışır.

// ApprovalWait kullanıcının onay vermesi için beklenen süredir.
const ApprovalWait = 120 * time.Second

// Bekleyen onay sınırları: toplam ve köprü başına (ajan paneli onay isteğiyle dolduramasın). Köprü kimliği göndermeyen çağıranlar ortak "bilinmeyen" kovasını paylaşır (o da 10).
const (
	MaxPendingApprovals          = 50
	MaxPendingApprovalsPerBridge = 10
	// MaxApprovalArgBytes onaya konabilecek gerçek argüman JSON boyutudur; fazlası hemen reddedilir.
	MaxApprovalArgBytes = 64 << 10
)

// Onay durumları.
const (
	ApprovalPending     = "pending"
	ApprovalApproved    = "approved"
	ApprovalDenied      = "denied"
	ApprovalExpired     = "expired"
	ApprovalUnavailable = "unavailable"
	ApprovalCancelled   = "cancelled"
)

// Hatalar.
var (
	// ErrNoApproval olmayan ya da artık beklemeyen onay.
	ErrNoApproval = errors.New("onay bulunamadı ya da artık beklemiyor")
	// ErrDigestMismatch onaydaki argüman özeti bekleyen onayınkiyle uyuşmuyor: kullanıcının gördüğü argümanlar değişmiş olabilir.
	ErrDigestMismatch = errors.New("onaylanan argümanların özeti bekleyen çağrınınkiyle uyuşmuyor")
	// ErrTooManyApprovals bekleyen onay sınırı aşıldı.
	ErrTooManyApprovals = errors.New("Çok fazla bekleyen onay; önce paneldeki istekleri yanıtla")
)

// ArgsTooLargeError gerçek argümanların onay için çok büyük olduğunu söyler.
type ArgsTooLargeError struct{ Bytes int }

func (e *ArgsTooLargeError) Error() string {
	return fmt.Sprintf("Argümanlar onay için çok büyük (%d KiB, sınır %d KiB)", (e.Bytes+1023)/1024, MaxApprovalArgBytes>>10)
}

// IsUserFacing hatanın kullanıcıya/ajana Türkçe iletiyle isError SONUCU olarak gösterileceğini söyler (HTTP hatası değil).
func IsUserFacing(err error) bool {
	var tooLarge *ArgsTooLargeError
	return errors.Is(err, ErrDenied) || errors.Is(err, ErrApprovalTimeout) || errors.Is(err, ErrApprovalUnavailable) || errors.Is(err, ErrTooManyApprovals) || errors.As(err, &tooLarge)
}

// Approval bekleyen (ya da yeni çözülmüş) bir onaydır. Args maskelenmiş ÖZETTİR (kayıplıdır: anahtar adı hassas alanlar gizli, uzun metinler kısa); gerçek argümanların (yalnız örnek gizlileri
// maskeli) tam görünümü yalnız panelin tek-onay ucundadır. ArgsDigest gerçek argümanların özetidir: onay bu özete bağlıdır.
type Approval struct {
	ID         string    `json:"id"`
	Alias      string    `json:"alias"`
	Tool       string    `json:"tool"`
	Caller     string    `json:"caller"`
	Args       string    `json:"args"`
	ArgsDigest string    `json:"args_digest"`
	Status     string    `json:"status"`
	CreatedAt  time.Time `json:"created_at"`
	ExpiresAt  time.Time `json:"expires_at"`
	// Bridge isteği açan köprünün örnek kimliğidir (ajanın "kendi" bekleyenlerini süzmek için); API'ye yazılmaz.
	Bridge string `json:"-"`
}

// ApprovalRequest yeni bir onay isteğidir. Full, gerçek argümanların (örnek gizlileri maskelenmiş) tam görünümüdür; yalnız panelin tek-onay ucunda gösterilir.
type ApprovalRequest struct {
	Alias, Tool, Caller, Bridge string
	Summary, Digest             string
	Full                        any
}

type pendingApproval struct {
	Approval
	full    any
	timer   *time.Timer
	done    chan struct{}
	outcome string // "" iken bekliyor; kilit altında bir kez belirlenir
}

// Approvals bekleyen onayları tutar.
type Approvals struct {
	mu       sync.Mutex
	items    map[string]*pendingApproval
	wait     time.Duration
	now      func() time.Time
	onChange func(Approval)
	closed   bool
}

// NewApprovals bir onay yöneticisi kurur. wait sıfırsa 120 sn; onChange bekleyen onay oluştuğunda ve çözüldüğünde (olay yayını için) çağrılır.
func NewApprovals(wait time.Duration, onChange func(Approval)) *Approvals {
	if wait <= 0 {
		wait = ApprovalWait
	}
	return &Approvals{items: map[string]*pendingApproval{}, wait: wait, now: time.Now, onChange: onChange}
}

func (a *Approvals) emit(item Approval) {
	if a.onChange != nil {
		a.onChange(item)
	}
}

// unknownBridge köprü kimliği göndermeyen çağıranların ortak kovasıdır.
const unknownBridge = "?"

func bridgeBucket(bridge string) string {
	if bridge == "" {
		return unknownBridge
	}
	return bridge
}

// Request HER çağrı için kendi onayını açar ve çözülene dek bekler (bir onay tam bir çağrıyı yetkilendirir; özdeş istekler ayrı onay alır). Onaylanırsa nil; reddedilirse ErrDenied; süre
// dolarsa ErrApprovalTimeout; kapanışta ErrApprovalUnavailable; sınır aşılırsa (toplam 50, köprü başına 10) ErrTooManyApprovals; bağlam (istemci koptu) biterse bağlam hatası döner ve onay
// iptal edilir.
func (a *Approvals) Request(ctx context.Context, req ApprovalRequest) error {
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return ErrApprovalUnavailable
	}
	bucket, perBridge := bridgeBucket(req.Bridge), 0
	for _, other := range a.items {
		if bridgeBucket(other.Bridge) == bucket {
			perBridge++
		}
	}
	if len(a.items) >= MaxPendingApprovals || perBridge >= MaxPendingApprovalsPerBridge {
		a.mu.Unlock()
		return ErrTooManyApprovals
	}
	buf := make([]byte, 8)
	_, _ = rand.Read(buf)
	now := a.now()
	item := &pendingApproval{
		Approval: Approval{ID: "ap_" + hex.EncodeToString(buf), Alias: req.Alias, Tool: req.Tool, Caller: req.Caller, Args: req.Summary, ArgsDigest: req.Digest, Status: ApprovalPending, CreatedAt: now, ExpiresAt: now.Add(a.wait), Bridge: req.Bridge},
		full:     req.Full, done: make(chan struct{}),
	}
	a.items[item.ID] = item
	item.timer = time.AfterFunc(a.wait, func() { a.finish(item, ApprovalExpired) })
	snapshot := item.Approval
	a.mu.Unlock()
	a.emit(snapshot)
	select {
	case <-item.done:
	case <-ctx.Done():
		a.mu.Lock()
		resolved := item.outcome != ""
		a.mu.Unlock()
		if !resolved {
			a.finish(item, ApprovalCancelled)
			return ctx.Err()
		}
	}
	switch item.outcome {
	case ApprovalApproved:
		return nil
	case ApprovalDenied:
		return ErrDenied
	case ApprovalExpired:
		return ErrApprovalTimeout
	case ApprovalCancelled:
		return context.Canceled
	}
	return ErrApprovalUnavailable
}

// settle sonucu kilit altında (çağıran kilidi tutar) bir kez belirler ve bekleyenleri uyandırır; zaten belirlenmişse false döner.
func (a *Approvals) settle(item *pendingApproval, outcome string) bool {
	if item.outcome != "" {
		return false
	}
	item.outcome = outcome
	item.Status = outcome
	delete(a.items, item.ID)
	if item.timer != nil {
		item.timer.Stop()
	}
	close(item.done)
	return true
}

// finish bekleyen bir onayı verilen sonuçla (yalnız hâlâ bekliyorsa) kapatır.
func (a *Approvals) finish(item *pendingApproval, outcome string) {
	a.mu.Lock()
	ok := a.settle(item, outcome)
	snapshot := item.Approval
	a.mu.Unlock()
	if ok {
		a.emit(snapshot)
	}
}

// Resolve bekleyen bir onayı onaylar ya da reddeder (yalnız panel çağırır). Onay için digest, bekleyen onayın argüman özetiyle aynı olmalıdır (kullanıcının gördüğü argümanlara bağlar);
// uyuşmazlıkta ErrDigestMismatch döner ve onay beklemeye devam eder. Resolve nil dönünce sonuç kesindir: süre dolumu ya da iptal onu artık geri alamaz.
func (a *Approvals) Resolve(id string, approve bool, digest string) (Approval, error) {
	a.mu.Lock()
	item, ok := a.items[id]
	if !ok || item.outcome != "" {
		a.mu.Unlock()
		return Approval{}, ErrNoApproval
	}
	if approve && digest != item.ArgsDigest {
		a.mu.Unlock()
		return Approval{}, ErrDigestMismatch
	}
	outcome := ApprovalDenied
	if approve {
		outcome = ApprovalApproved
	}
	a.settle(item, outcome)
	snapshot := item.Approval
	a.mu.Unlock()
	a.emit(snapshot)
	return snapshot, nil
}

// Get bekleyen bir onayı ve tam (örnek gizlileri maskeli) argüman görünümünü verir (yalnız panel).
func (a *Approvals) Get(id string) (Approval, any, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	item, ok := a.items[id]
	if !ok {
		return Approval{}, nil, false
	}
	return item.Approval, item.full, true
}

// Pending bekleyen onayları eskiden yeniye verir. all doluysa hepsi (panel); değilse yalnız bridge kimliği eşleşenler (ajan kendi köprüsününkileri görür; boş kimlik hiçbirini görmez).
func (a *Approvals) Pending(bridge string, all bool) []Approval {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]Approval, 0, len(a.items))
	for _, item := range a.items {
		if all || (bridge != "" && item.Bridge == bridge) {
			out = append(out, item.Approval)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}

// Shutdown bekleyen bütün onayları "unavailable" çözer ve yenisini kabul etmez (AgentShell kapanışı).
func (a *Approvals) Shutdown() {
	a.mu.Lock()
	a.closed = true
	items := make([]*pendingApproval, 0, len(a.items))
	for _, item := range a.items {
		items = append(items, item)
	}
	a.mu.Unlock()
	for _, item := range items {
		a.finish(item, ApprovalUnavailable)
	}
}
