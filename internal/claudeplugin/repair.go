package claudeplugin

import (
	"context"
	"os"
	"sync"
	"time"
)

const (
	defaultRepairPoll     = 2 * time.Second
	defaultRepairDebounce = 2 * time.Second
	defaultRepairMinGap   = time.Minute
	maxRepairResults      = 20
	maxRepairsPerHour     = 5
)

// RepairResult tek bir onarım denemesinin sonucudur.
type RepairResult struct {
	At      time.Time `json:"at"`
	OK      bool      `json:"ok"`
	Message string    `json:"message"`
}

// Repair settings.json başka bir süreç tarafından yeniden yazılıp eklentinin enabledPlugins girdisi silinince eklentiyi
// yeniden etkinleştirir. Dosyanın değişim zamanını (mtime) yoklar, bildirim bağımlılığı yoktur. Girdi mevcut ve false ise
// kullanıcı eklentiyi bilerek kapatmıştır ve asla onarılmaz. Onarım kapalıyken (varsayılan) hiçbir şey yapılmaz.
type Repair struct {
	Service *Service
	// Enabled onarım ayarının açık olup olmadığını söyler; nil ise kapalıdır.
	Enabled func() bool
	// Poll, Debounce ve MinGap sıfırsa varsayılanlar (2 sn, 2 sn, 1 dk) kullanılır.
	Poll, Debounce, MinGap time.Duration

	mu         sync.Mutex
	started    bool
	signature  string
	dirtyAt    time.Time
	pending    bool
	lastRepair time.Time
	busy       bool
	attempts   []time.Time
	results    []RepairResult
}

func (r *Repair) debounce() time.Duration {
	if r.Debounce > 0 {
		return r.Debounce
	}
	return defaultRepairDebounce
}

func (r *Repair) minGap() time.Duration {
	if r.MinGap > 0 {
		return r.MinGap
	}
	return defaultRepairMinGap
}

// Run bağlam iptal edilene kadar settings.json'u yoklar.
func (r *Repair) Run(ctx context.Context) {
	poll := r.Poll
	if poll <= 0 {
		poll = defaultRepairPoll
	}
	ticker := time.NewTicker(poll)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			r.Tick(ctx, now)
		}
	}
}

func (r *Repair) fileSignature() string {
	info, err := os.Stat(r.Service.settingsPath())
	if err != nil {
		return ""
	}
	return info.ModTime().UTC().Format(time.RFC3339Nano) + "/" + time.Duration(info.Size()).String()
}

// Tick tek bir yoklama adımıdır (testler zamanı kendisi verir). İlk yoklama temel değişim zamanını kaydeder ve bir değerlendirme planlar.
// Değişiklik görülünce sessizlik süresi (Debounce) beklenir; sonra onarım gerekiyorsa ve son onarımdan en az MinGap geçmiş,
// son bir saatte de en çok 5 onarım yapılmışsa Enable çalışır; olmadıysa onarım beklemeye alınır ve sonraki adımlarda yeniden denenir.
// Karar kilit altında verilir, Enable (dakikalarca sürebilir) kilidin dışında çalışır ve sonuç yeniden kilit altında yazılır.
func (r *Repair) Tick(ctx context.Context, now time.Time) {
	if !r.decide(ctx, now) {
		return
	}
	result := RepairResult{At: now, OK: true, Message: "Eklenti yeniden etkinleştirildi"}
	if err := r.Service.Enable(ctx); err != nil {
		result.OK, result.Message = false, "Eklenti etkinleştirilemedi: "+err.Error()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.busy = false
	r.results = append(r.results, result)
	if len(r.results) > maxRepairResults {
		r.results = r.results[len(r.results)-maxRepairResults:]
	}
}

// decide yoklama durumunu günceller ve şimdi Enable çalıştırılması gerekiyorsa true döner (busy işaretlenir).
func (r *Repair) decide(ctx context.Context, now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.busy {
		return false
	}
	signature := r.fileSignature()
	if !r.started {
		// İlk yoklama temel değişim zamanını kaydeder ve değerlendirmeyi de başlatır: AgentShell kapalıyken
		// settings.json yeniden yazıldıysa sessizlik süresinden sonra onarım gerekip gerekmediğine bakılır.
		r.started, r.signature, r.dirtyAt = true, signature, now
		return false
	}
	if signature != r.signature {
		r.signature = signature
		r.dirtyAt = now
	}
	if r.dirtyAt.IsZero() && !r.pending {
		return false
	}
	if !r.dirtyAt.IsZero() && now.Sub(r.dirtyAt) < r.debounce() {
		return false
	}
	r.dirtyAt = time.Time{}
	if !r.needsRepair(ctx) {
		r.pending = false
		return false
	}
	if !r.lastRepair.IsZero() && now.Sub(r.lastRepair) < r.minGap() {
		r.pending = true
		return false
	}
	// Saatte en çok maxRepairsPerHour onarım: ayar dosyası sürekli bozuluyorsa (ya da çökme döngüsünde) komut yağmuru olmasın.
	recent := r.attempts[:0]
	for _, at := range r.attempts {
		if now.Sub(at) < time.Hour {
			recent = append(recent, at)
		}
	}
	r.attempts = recent
	if len(r.attempts) >= maxRepairsPerHour {
		r.pending = true
		return false
	}
	r.attempts = append(r.attempts, now)
	r.pending, r.busy, r.lastRepair = false, true, now
	return true
}

// needsRepair onarım açıkken, eklenti kuruluysa ve enabledPlugins girdisi hiç yoksa true döner.
func (r *Repair) needsRepair(ctx context.Context) bool {
	if r.Enabled == nil || !r.Enabled() {
		return false
	}
	// Yoklama kabuk açmasın diye yalnız dosyalar okunur (Status'taki gibi CLI sorgulanmaz). Onarım yalnız dosya geçerli bir
	// JSON nesnesi olarak çözülüyor ve girdi hiç yoksa yapılır: eksik, boş, kesik ya da beklenmeyen değerli dosyaya dokunulmaz,
	// çünkü başka bir yazar dosyayı o anda yazıyor olabilir.
	_, installed := readInstalledVersion(r.Service.installedPath())
	state, parsed := readEnabled(r.Service.settingsPath())
	return installed && parsed && state == EnabledMissing
}

// Results son onarım sonuçlarını en yeni başta olmak üzere döner (en çok 20).
func (r *Repair) Results() []RepairResult {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]RepairResult, len(r.results))
	for i, result := range r.results {
		out[len(r.results)-1-i] = result
	}
	return out
}
