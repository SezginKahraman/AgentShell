package workitems

import (
	"sort"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

// CompletedWindow biten maddelerin "Tamamlananlar" grubunda kaldığı süredir (status_changed_at'ten itibaren).
const CompletedWindow = 30 * 24 * time.Hour

// BoardEntry tahtadaki bir maddedir: fazı, bloklu olup olmadığı ve tamamlananlar grubunda olup olmadığıyla.
type BoardEntry struct {
	Item      domain.WorkItem
	Phase     Phase
	Blocked   bool
	Completed bool
}

// IsRecordItem maddenin AgentShell'in kendi kaydı olup olmadığını söyler: kullanıcının ya da bir sohbetin yazdığı (kaynak manual).
func IsRecordItem(item domain.WorkItem) bool { return item.Source == domain.WorkItemSourceManual }

// Board pano üyeliğini hesaplar. Üye: kaynağı manual olan (kullanıcının ya da bir sohbetin yazdığı) ve gizli olmayan maddeler ile takipte olan, uykuda
// olmayan bir konuşmanın açık bağını taşıyan (active) maddeler; gizlenmişler çıkar. Notlar üyelik vermez. Biten (live fazındaki) maddeler
// status_changed_at'ten (bilinmiyorsa updated_at'ten) sonra 30 gün "Tamamlananlar" grubunda kalır, sonra panodan çıkar. Sonuç anahtara göre sıralıdır.
// Pano, istek başına bir sorguyla okunan maddeler ve active kümesiyle hesaplanır; madde başına sorgu yoktur.
func Board(now time.Time, items []domain.WorkItem, active map[string]bool) []BoardEntry {
	return BoardWith(defaultPhaseMap, now, items, active)
}

// BoardWith Board ile aynıdır; fazları verilen durum eşlemesiyle türetir.
func BoardWith(phases PhaseMap, now time.Time, items []domain.WorkItem, active map[string]bool) []BoardEntry {
	return BoardWithin(phases, now, items, active, CompletedWindow)
}

// BoardWithin BoardWith ile aynıdır; biten maddelerin tahtada kalma süresini window verir (0 sınırsız: sprint ve tarih süzgeçleri eski bitenleri de görmek ister).
func BoardWithin(phases PhaseMap, now time.Time, items []domain.WorkItem, active map[string]bool, window time.Duration) []BoardEntry {
	out := make([]BoardEntry, 0, len(items))
	for _, item := range items {
		if item.Hidden || !(IsRecordItem(item) || active[item.Key]) {
			continue
		}
		phase := phases.EffectivePhase(item)
		entry := BoardEntry{Item: item, Phase: phase, Blocked: item.Blocked, Completed: phase == PhaseLive}
		if entry.Completed {
			changed := item.StatusChangedAt
			if changed.IsZero() {
				changed = item.UpdatedAt
			}
			if window > 0 && !changed.IsZero() && now.Sub(changed) > window {
				continue
			}
		}
		out = append(out, entry)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Item.Key < out[j].Item.Key })
	return out
}
