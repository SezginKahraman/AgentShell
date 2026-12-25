package domain

import (
	"testing"
	"time"
)

func TestCronBetween(t *testing.T) {
	friday := time.Date(2026, 12, 25, 0, 0, 0, 0, time.Local)
	for _, tc := range []struct {
		expr        string
		count       int
		first, last string
	}{
		{"7 9-18 * * 1-5", 10, "09:07", "18:07"},
		{"*/5 8-22 * * *", 180, "08:00", "22:55"},
		{"2-57/5 * * * *", 288, "00:02", "23:57"},
		{"23 9 25 12 *", 1, "09:23", "09:23"},
		{"0 9 * * 0", 0, "", ""},
		{"0 9 1 * 5", 1, "09:00", "09:00"}, // iki gün alanı da sınırlı: biri yeter
		{"0 9,14 * * *", 2, "09:00", "14:00"},
	} {
		schedule, ok := ParseCron(tc.expr)
		if !ok {
			t.Fatalf("%s çözülemedi", tc.expr)
		}
		got := schedule.Between(friday, friday.AddDate(0, 0, 1), 0)
		if len(got) != tc.count || tc.count > 0 && (got[0].Format("15:04") != tc.first || got[len(got)-1].Format("15:04") != tc.last) {
			t.Errorf("%s: %d kez, %v", tc.expr, len(got), got)
		}
	}
	if sunday, _ := ParseCron("0 9 * * 7"); len(sunday.Between(friday, friday.AddDate(0, 0, 7), 0)) != 1 {
		t.Error("7 pazar sayılmadı")
	}
	if every, _ := ParseCron("*/5 * * * *"); len(every.Between(friday, friday.AddDate(1, 0, 0), 2)) != 2 {
		t.Error("sınır tutulmadı")
	}
	for _, bad := range []string{"", "* * * *", "61 * * * *", "a * * * *", "*/0 * * * *", "9-5 * * * *"} {
		if _, ok := ParseCron(bad); ok {
			t.Errorf("%q kabul edildi", bad)
		}
	}
}
