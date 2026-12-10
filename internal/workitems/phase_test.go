package workitems

import (
	"testing"

	"github.com/agentshell/agentshell/internal/domain"
)

func TestPhaseOfDefaultMap(t *testing.T) {
	cases := []struct {
		status, category string
		want             Phase
	}{
		{"Development", "", PhaseDevelopment},
		{"In Development", "", PhaseDevelopment},
		{"In Progress", "", PhaseDevelopment},
		{"Code Review", "", PhaseReview},
		{"Testing", "", PhaseTesting},
		{"UAT", "", PhaseUAT},
		{"Ready for Deployment", "", PhaseUAT},
		{"Control", "", PhaseUAT},
		{"W4D", "", PhaseUAT},
		{"Done", "", PhaseLive},
		{"Closed", "", PhaseLive},
		// weg-jira statüyü kategorisiz düz metin döner: yapılacak adları da haritada olmalı.
		{"Backlog", "", PhaseTodo},
		{"To Do", "", PhaseTodo},
		{"Selected for Development", "", PhaseTodo},
		{"Resolved", "", PhaseLive},
		// Büyük küçük harf ve baştaki/sondaki boşluk önemsiz; durum adı kategoriden önce gelir.
		{"  code review ", "todo", PhaseReview},
		{"TESTING", "done", PhaseTesting},
		// Bilinmeyen ad kategoriye düşer.
		{"Beklemede", "todo", PhaseTodo},
		{"Analiz", "in_progress", PhaseDevelopment},
		{"Bitti", "done", PhaseLive},
		{"Beklemede", "new", PhaseTodo},
		{"", "todo", PhaseTodo},
		{"", "in_progress", PhaseDevelopment},
		// Durum da kategori de bilinmiyorsa faz unknown'dır; todo yalnız kategori gerçekten todo/new ise.
		{"", "", PhaseUnknown},
		{"  ", "", PhaseUnknown},
		{"Bilinmeyen", "", PhaseUnknown},
		{"Garip", "garip", PhaseUnknown},
	}
	for _, c := range cases {
		if got := PhaseOf(c.status, c.category); got != c.want {
			t.Errorf("PhaseOf(%q, %q) = %q, want %q", c.status, c.category, got, c.want)
		}
	}
}

func TestPhaseOrderAndLabels(t *testing.T) {
	order := []Phase{PhaseTodo, PhaseDevelopment, PhaseReview, PhaseTesting, PhaseUAT, PhaseLive}
	if len(Phases) != len(order) {
		t.Fatalf("Phases = %v", Phases)
	}
	for i, p := range order {
		if Phases[i] != p || p.Label() == "" {
			t.Errorf("sıra %d: %q etiket %q", i, Phases[i], p.Label())
		}
	}
	if PhaseUnknown.Label() != "Durum bilinmiyor" || PhaseTodo.Label() != "Yapılacak" {
		t.Errorf("etiketler: %q %q", PhaseUnknown.Label(), PhaseTodo.Label())
	}
	if PhaseLive.Label() != "Canlı" || PhaseDevelopment.Label() != "Geliştirme" || PhaseReview.Label() != "Code Review" {
		t.Errorf("etiketler: %q %q %q", PhaseLive.Label(), PhaseDevelopment.Label(), PhaseReview.Label())
	}
}

func TestParsePhaseAndEffectivePhase(t *testing.T) {
	for value, want := range map[string]Phase{"": "", " Development ": PhaseDevelopment, "live": PhaseLive, "todo": PhaseTodo} {
		if got, ok := ParsePhase(value); !ok || got != want {
			t.Errorf("ParsePhase(%q) = %q, %v", value, got, ok)
		}
	}
	for _, value := range []string{"unknown", "done", "In Development", "backlog"} {
		if _, ok := ParsePhase(value); ok {
			t.Errorf("ParsePhase(%q) geçerli sayılmamalı", value)
		}
	}
	// AgentShell fazı kazanır, boşsa Jira durumu (ve kategorisi) kullanılır.
	item := domain.WorkItem{Status: "Backlog"}
	if got := EffectivePhase(item); got != PhaseTodo {
		t.Errorf("boş faz Jira'dan türemeli: %q", got)
	}
	item.Phase = "development"
	if got := EffectivePhase(item); got != PhaseDevelopment {
		t.Errorf("override kazanmalı: %q", got)
	}
	if got := EffectivePhase(domain.WorkItem{}); got != PhaseUnknown {
		t.Errorf("hiçbiri yoksa unknown: %q", got)
	}
}

func TestPhaseMapMapsDoğrulamayaHazırToUATAndFollowsEdits(t *testing.T) {
	if got := PhaseOf("Doğrulamaya Hazır", ""); got != PhaseUAT {
		t.Errorf("Doğrulamaya Hazır = %q", got)
	}
	custom := NewPhaseMap([]PhaseEntry{{"Kontrol Bekliyor", PhaseTesting}, {" ", PhaseLive}})
	if got := custom.PhaseOf("kontrol bekliyor ", ""); got != PhaseTesting {
		t.Errorf("özel ad büyük küçük harf önemsiz: %q", got)
	}
	if custom.Known("Backlog") || !custom.Known("KONTROL BEKLIYOR") && !custom.Known("kontrol bekliyor") {
		t.Errorf("Known: Backlog=%v", custom.Known("Backlog"))
	}
	// Eşlemede olmayan ad kategoriye düşer.
	if got := custom.PhaseOf("Backlog", "in_progress"); got != PhaseDevelopment {
		t.Errorf("kategoriye düşmeli: %q", got)
	}
}
