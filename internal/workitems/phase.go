// Package workitems iş maddelerinin tahta üyeliğini, fazlarını ve not klasöründen gelen maddeleri yönetir.
package workitems

import "strings"

// Phase tahtadaki bir grubu (maddenin iş akışındaki aşamasını) adlandırır.
type Phase string

const (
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
	PhaseTodo: "Yapılacak", PhaseDevelopment: "Geliştirme", PhaseReview: "Code Review", PhaseTesting: "Testing", PhaseUAT: "UAT", PhaseLive: "Canlı",
}

// Label fazın panoda gösterilen Türkçe adıdır.
func (p Phase) Label() string { return phaseLabels[p] }

// defaultPhaseMap spec'teki varsayılan durum adı -> faz eşlemesidir (HOT iş akışı); anahtarlar küçük harfli.
// Phase 3 bunu Ayarlar'da düzenlenebilir yapar.
var defaultPhaseMap = map[string]Phase{
	"development": PhaseDevelopment, "in development": PhaseDevelopment, "in progress": PhaseDevelopment,
	"code review": PhaseReview,
	"testing":     PhaseTesting,
	"uat":         PhaseUAT, "ready for deployment": PhaseUAT, "control": PhaseUAT, "w4d": PhaseUAT,
	"done": PhaseLive, "closed": PhaseLive,
}

// PhaseOf durum adını (büyük küçük harf ve kenar boşlukları önemsiz) varsayılan haritayla faza çevirir. Tanınmayan ad
// kategoriye düşer: todo -> todo, in_progress -> development, done -> live; kategori de yoksa todo.
func PhaseOf(status, category string) Phase {
	if phase, ok := defaultPhaseMap[strings.ToLower(strings.TrimSpace(status))]; ok {
		return phase
	}
	switch category {
	case "in_progress":
		return PhaseDevelopment
	case "done":
		return PhaseLive
	}
	return PhaseTodo
}
