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

// Board tahta üyeliğini hesaplar (notlar üyeliği belirlerken; bkz. BoardFor). Üye: kayıt maddesi (manual/imported), notlarda olan ya da takipte olan, uykuda olmayan bir konuşmanın açık bağını
// taşıyan (active) maddeler; gizlenmişler çıkar. Biten (live fazındaki) maddeler status_changed_at'ten (bilinmiyorsa
// updated_at'ten) sonra 30 gün "Tamamlananlar" grubunda kalır, sonra tahtadan çıkar. Sonuç anahtara göre sıralıdır.
// Tahta, istek başına bir sorguyla okunan maddeler ve active kümesiyle hesaplanır; madde başına sorgu yoktur.
func Board(now time.Time, items []domain.WorkItem, active map[string]bool) []BoardEntry {
	return BoardFor(now, items, active, true)
}

// IsRecordItem maddenin AgentShell'in kendi kaydı olup olmadığını söyler: elle ya da notlardan içe aktarılarak oluşmuş (kaynak manual ya da imported).
func IsRecordItem(item domain.WorkItem) bool {
	return item.Source == domain.WorkItemSourceManual || item.Source == domain.WorkItemSourceImported
}

// BoardFor Board gibidir; notesMembership notlarda olmanın (in_notes) tahta üyeliği sayılıp sayılmadığıdır. Üyelik: gizli olmayan ve (kaynağı manual ya da
// imported olan, takipte olan uykuda olmayan bir konuşmanın açık bağını taşıyan ya da notesMembership açıkken notlarda olan) maddeler. Notlardan içe aktarma
// tamamlanınca (work_notes_import_done) notesMembership kapanır ve notlar tahtayı belirlemez.
func BoardFor(now time.Time, items []domain.WorkItem, active map[string]bool, notesMembership bool) []BoardEntry {
	out := make([]BoardEntry, 0, len(items))
	for _, item := range items {
		if item.Hidden || !(IsRecordItem(item) || active[item.Key] || (notesMembership && item.InNotes)) {
			continue
		}
		phase := PhaseOf(item.Status, item.StatusCategory)
		entry := BoardEntry{Item: item, Phase: phase, Blocked: item.Blocked, Completed: phase == PhaseLive}
		if entry.Completed {
			changed := item.StatusChangedAt
			if changed.IsZero() {
				changed = item.UpdatedAt
			}
			if !changed.IsZero() && now.Sub(changed) > CompletedWindow {
				continue
			}
		}
		out = append(out, entry)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Item.Key < out[j].Item.Key })
	return out
}
