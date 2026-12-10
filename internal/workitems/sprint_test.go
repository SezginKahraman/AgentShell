package workitems

import (
	"testing"
	"time"
	_ "time/tzdata"

	"github.com/agentshell/agentshell/internal/domain"
)

func istanbul(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Istanbul")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func TestDefaultSprintIsTheCalendarMonthInLocalTime(t *testing.T) {
	loc := istanbul(t)
	december, err := DefaultSprint("2026-12", loc)
	if err != nil || december.Name != "Aralık 2026" || december.Start != "2026-12-01" || december.End != "2026-12-31" {
		t.Fatalf("aralık = %+v %v", december, err)
	}
	// Şubat artık yıl: ay sınırları takvimden gelir.
	if feb, _ := DefaultSprint("2028-02", loc); feb.End != "2028-02-29" || feb.Name != "Şubat 2028" {
		t.Errorf("şubat = %+v", feb)
	}
	for _, bad := range []string{"", "2026-13", "2026-00", "26-12", "current", "2026-1"} {
		if _, err := DefaultSprint(bad, loc); err == nil {
			t.Errorf("%q geçersiz olmalı", bad)
		}
	}
	// Aralık yarı açık: 1 Aralık 00:00 (+03) dahil, 1 Ocak 00:00 hariç.
	from, to, err := december.Range(loc)
	if err != nil {
		t.Fatal(err)
	}
	if !from.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, loc)) || !to.Equal(time.Date(2027, 1, 1, 0, 0, 0, 0, loc)) {
		t.Errorf("aralık = %v - %v", from, to)
	}
	// Saat dilimi sınırı: 30 Kasım 23:30 UTC, İstanbul'da 1 Aralık 02:30'dur ve Aralık sprintine düşer; UTC'de Kasım'dır.
	edge := time.Date(2026, 11, 30, 23, 30, 0, 0, time.UTC)
	if edge.Before(from) {
		t.Errorf("30 Kasım 23:30 UTC İstanbul'da Aralık'a girer")
	}
	if got := MonthID(edge.In(loc)); got != "2026-12" {
		t.Errorf("MonthID = %s", got)
	}
	if got := MonthID(edge); got != "2026-11" {
		t.Errorf("UTC MonthID = %s", got)
	}
}

func TestSprintsListPastCurrentAndUpcomingWithOverrides(t *testing.T) {
	loc := istanbul(t)
	now := time.Date(2026, 1, 15, 12, 0, 0, 0, loc)
	overrides := map[string]SprintOverride{"2026-01": {Name: "Ocak odak", End: "2026-02-02"}, "2025-12": {Start: "2025-12-03"}}
	got := Sprints(now, overrides, loc, 2, 1)
	if len(got) != 4 || got[0].ID != "2025-11" || got[1].ID != "2025-12" || got[2].ID != "2026-01" || got[3].ID != "2026-02" {
		t.Fatalf("liste: %+v", got)
	}
	if got[0].Overridden || got[0].Current || got[0].Name != "Kasım 2025" {
		t.Errorf("varsayılan: %+v", got[0])
	}
	if !got[1].Overridden || got[1].Start != "2025-12-03" || got[1].End != "2025-12-31" || got[1].Name != "Aralık 2025" {
		t.Errorf("tarih değişikliği: %+v", got[1])
	}
	if !got[2].Current || !got[2].Overridden || got[2].Name != "Ocak odak" || got[2].Start != "2026-01-01" || got[2].End != "2026-02-02" {
		t.Errorf("ad ve bitiş değişikliği: %+v", got[2])
	}
	// "current" bugünün ayını çözer (değişiklik uygulanmış), kimlik de çözülür.
	current, err := ResolveSprint("current", now, overrides, loc)
	if err != nil || current.ID != "2026-01" || current.Name != "Ocak odak" || !current.Current {
		t.Errorf("current = %+v %v", current, err)
	}
	if past, _ := ResolveSprint("2025-11", now, overrides, loc); past.Current || past.Name != "Kasım 2025" {
		t.Errorf("geçmiş = %+v", past)
	}
	if _, err := ResolveSprint("nisan", now, overrides, loc); err == nil {
		t.Error("geçersiz başvuru reddedilmeli")
	}
	// Yıl sınırında ay kayması: Aralık'tan sonraki ay Ocak'tır.
	dec := time.Date(2026, 12, 31, 23, 0, 0, 0, loc)
	if list := Sprints(dec, nil, loc, 0, 1); list[1].ID != "2027-01" || list[1].Name != "Ocak 2027" {
		t.Errorf("yıl sınırı: %+v", list)
	}
}

func TestValidateSprintOverrides(t *testing.T) {
	loc := istanbul(t)
	if err := ValidateSprintOverrides(map[string]SprintOverride{"2026-12": {Name: "Son sprint", Start: "2026-12-05", End: "2027-01-03"}}, loc); err != nil {
		t.Errorf("geçerli: %v", err)
	}
	for name, bad := range map[string]map[string]SprintOverride{
		"kimlik":  {"aralık": {}},
		"tarih":   {"2026-12": {Start: "05.12.2026"}},
		"ters":    {"2026-12": {Start: "2026-12-20", End: "2026-12-10"}},
		"uzun ad": {"2026-12": {Name: "xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"}},
		"ay dışı": {"2026-12": {End: "2026-11-30"}},
	} {
		if err := ValidateSprintOverrides(bad, loc); err == nil {
			t.Errorf("%s reddedilmeli", name)
		}
	}
}

func TestParseExplicitDateKeepsTheDayInLocalTime(t *testing.T) {
	loc := istanbul(t)
	got, ok := ParseExplicitDate("2026-12-03", loc)
	if !ok || got.In(loc).Format(dateLayout) != "2026-12-03" || got.In(loc).Hour() != 12 {
		t.Errorf("gün öğlen 12:00 yerel olmalı: %v %v", got, ok)
	}
	if rfc, ok := ParseExplicitDate("2026-12-03T08:00:00Z", loc); !ok || !rfc.Equal(time.Date(2026, 12, 3, 8, 0, 0, 0, time.UTC)) {
		t.Errorf("rfc3339: %v", rfc)
	}
	if _, ok := ParseExplicitDate("dün", loc); ok {
		t.Error("geçersiz tarih")
	}
	_ = domain.WorkItem{}
}
