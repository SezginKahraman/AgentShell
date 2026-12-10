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

// defaultPhaseMap spec'teki varsayılan durum adı -> faz eşlemesidir (HOT iş akışı); anahtarlar küçük harfli.
// Phase 3 bunu Ayarlar'da düzenlenebilir yapar.
var defaultPhaseMap = map[string]Phase{
	"backlog": PhaseTodo, "to do": PhaseTodo, "todo": PhaseTodo, "open": PhaseTodo, "new": PhaseTodo, "reopened": PhaseTodo,
	"selected for development": PhaseTodo, "ready for development": PhaseTodo,
	"development": PhaseDevelopment, "in development": PhaseDevelopment, "in progress": PhaseDevelopment,
	"code review": PhaseReview,
	"testing":     PhaseTesting,
	"uat":         PhaseUAT, "ready for deployment": PhaseUAT, "control": PhaseUAT, "w4d": PhaseUAT,
	"done": PhaseLive, "closed": PhaseLive, "resolved": PhaseLive,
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

// EffectivePhase maddenin tahtada ve faz çubuğunda kullanılan fazıdır: AgentShell fazı (kullanıcının ya da bir sohbetin onaylı kararı) doluysa o,
// değilse Jira durumundan türeyen faz.
func EffectivePhase(item domain.WorkItem) Phase {
	if phase, ok := ParsePhase(item.Phase); ok && phase != "" {
		return phase
	}
	return PhaseOf(item.Status, item.StatusCategory)
}

// PhaseOf durum adını (büyük küçük harf ve kenar boşlukları önemsiz) varsayılan haritayla faza çevirir. Tanınmayan ad
// kategoriye düşer: todo (ya da new) -> todo, in_progress -> development, done -> live. Kategori de bilinmiyorsa (boş ya da tanınmayan) faz
// unknown'dır: durumu hiç öğrenilmemiş madde "Yapılacak" gibi görünmez.
func PhaseOf(status, category string) Phase {
	if phase, ok := defaultPhaseMap[strings.ToLower(strings.TrimSpace(status))]; ok {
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
