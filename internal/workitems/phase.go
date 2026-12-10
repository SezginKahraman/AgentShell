// Package workitems iş maddelerinin pano üyeliğini, fazlarını, bekleme nedenlerini ve Jira yanıtlarının ayrıştırılmasını yönetir.
package workitems

import (
	"strings"

	"github.com/agentshell/agentshell/internal/domain"
)

// Phase tahtadaki bir grubu (maddenin iş akışındaki aşamasını) adlandırır.
type Phase string

const (
	// PhaseUnknown durumu hiç öğrenilmemiş maddedir (ne durum adı ne kategori var); "Yapılacak" ile karıştırılmaz.
	PhaseUnknown     Phase = "unknown"
	PhaseTodo        Phase = "todo"
	PhaseDevelopment Phase = "development"
	PhaseReview      Phase = "review"
	PhaseTesting     Phase = "testing"
	PhaseUAT         Phase = "uat"
	PhaseLive        Phase = "live"
)

// Phases tahtadaki fazların sırasıdır (soldan sağa faz çubuğu bunu izler).
var Phases = []Phase{PhaseTodo, PhaseDevelopment, PhaseReview, PhaseTesting, PhaseUAT, PhaseLive}

var phaseLabels = map[Phase]string{
	PhaseUnknown: "Durum bilinmiyor", PhaseTodo: "Yapılacak", PhaseDevelopment: "Geliştirme", PhaseReview: "Code Review", PhaseTesting: "Testing", PhaseUAT: "UAT", PhaseLive: "Canlı",
}

// Label fazın panoda gösterilen Türkçe adıdır.
func (p Phase) Label() string { return phaseLabels[p] }

// PhaseEntry bir Jira durum adının hangi faza eşlendiğidir (Ayarlar'daki eşleme tablosunun bir satırı).
type PhaseEntry struct {
	Name  string `json:"name"`
	Phase Phase  `json:"phase"`
}

// DefaultPhaseEntries yerleşik durum adı -> faz eşlemesidir (HOT iş akışı); Ayarlar'daki düzenlenebilir tablonun ilk (tohum) değeridir.
var DefaultPhaseEntries = []PhaseEntry{
	{"Backlog", PhaseTodo}, {"To Do", PhaseTodo}, {"Open", PhaseTodo}, {"New", PhaseTodo}, {"Reopened", PhaseTodo},
	{"Selected for Development", PhaseTodo}, {"Ready for Development", PhaseTodo},
	{"Development", PhaseDevelopment}, {"In Development", PhaseDevelopment}, {"In Progress", PhaseDevelopment},
	{"Code Review", PhaseReview},
	{"Testing", PhaseTesting},
	{"UAT", PhaseUAT}, {"Ready for Deployment", PhaseUAT}, {"Control", PhaseUAT}, {"W4D", PhaseUAT}, {"Doğrulamaya Hazır", PhaseUAT},
	{"Done", PhaseLive}, {"Closed", PhaseLive}, {"Resolved", PhaseLive},
}

// PhaseMap durum adı (küçük harfli, kenar boşluksuz) -> faz eşlemesidir; kullanıcı Ayarlar'dan düzenler (work_item_phase_map).
type PhaseMap map[string]Phase

func phaseKey(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

// NewPhaseMap girdilerden eşleme kurar; boş ad ya da faz olmayan faz atlanır.
func NewPhaseMap(entries []PhaseEntry) PhaseMap {
	out := PhaseMap{}
	for _, entry := range entries {
		if key := phaseKey(entry.Name); key != "" {
			out[key] = entry.Phase
		}
	}
	return out
}

// DefaultPhaseMap yerleşik eşlemedir.
func DefaultPhaseMap() PhaseMap { return NewPhaseMap(DefaultPhaseEntries) }

var defaultPhaseMap = DefaultPhaseMap()

// Known durum adının eşlemede olup olmadığıdır (büyük küçük harf ve kenar boşlukları önemsiz).
func (m PhaseMap) Known(status string) bool {
	_, ok := m[phaseKey(status)]
	return ok
}

// PhaseOf durum adını eşlemeyle faza çevirir. Eşlemede olmayan ad kategoriye düşer: todo (ya da new) -> todo, in_progress -> development,
// done -> live. Kategori de bilinmiyorsa (boş ya da tanınmayan) faz unknown'dır: durumu hiç öğrenilmemiş madde "Yapılacak" gibi görünmez.
func (m PhaseMap) PhaseOf(status, category string) Phase {
	if phase, ok := m[phaseKey(status)]; ok {
		return phase
	}
	switch category {
	case "todo", "new":
		return PhaseTodo
	case "in_progress":
		return PhaseDevelopment
	case "done":
		return PhaseLive
	}
	return PhaseUnknown
}

// EffectivePhase maddenin tahtada ve faz çubuğunda kullanılan fazıdır: AgentShell fazı (kullanıcının ya da bir sohbetin onaylı kararı) doluysa o,
// değilse Jira durumundan türeyen faz.
func (m PhaseMap) EffectivePhase(item domain.WorkItem) Phase {
	if phase, ok := ParsePhase(item.Phase); ok && phase != "" {
		return phase
	}
	return m.PhaseOf(item.Status, item.StatusCategory)
}

// ParsePhase kullanıcının ya da bir sohbetin verdiği AgentShell fazını doğrular: todo, development, review, testing, uat, live ya da boş (Jira'dan türet).
// Boşluklar ve büyük harf önemsizdir; geçersiz değerde false döner. unknown bir AgentShell fazı değildir.
func ParsePhase(value string) (Phase, bool) {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		return "", true
	}
	for _, phase := range Phases {
		if string(phase) == value {
			return phase, true
		}
	}
	return "", false
}

// PhaseOf durum adını yerleşik eşlemeyle faza çevirir (bkz. PhaseMap.PhaseOf).
func PhaseOf(status, category string) Phase { return defaultPhaseMap.PhaseOf(status, category) }

// EffectivePhase yerleşik eşlemeyle etkin fazı verir (bkz. PhaseMap.EffectivePhase).
func EffectivePhase(item domain.WorkItem) Phase { return defaultPhaseMap.EffectivePhase(item) }
