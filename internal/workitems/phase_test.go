package workitems

import "testing"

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
		// Büyük küçük harf ve baştaki/sondaki boşluk önemsiz; durum adı kategoriden önce gelir.
		{"  code review ", "todo", PhaseReview},
		{"TESTING", "done", PhaseTesting},
		// Bilinmeyen ad kategoriye düşer.
		{"Beklemede", "todo", PhaseTodo},
		{"Analiz", "in_progress", PhaseDevelopment},
		{"Bitti", "done", PhaseLive},
		{"Bilinmeyen", "", PhaseTodo},
		{"", "", PhaseTodo},
		{"", "in_progress", PhaseDevelopment},
		{"Garip", "garip", PhaseTodo},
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
	if PhaseLive.Label() != "Canlı" || PhaseDevelopment.Label() != "Geliştirme" || PhaseReview.Label() != "Code Review" {
		t.Errorf("etiketler: %q %q %q", PhaseLive.Label(), PhaseDevelopment.Label(), PhaseReview.Label())
	}
}
