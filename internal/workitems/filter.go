package workitems

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

// Filter tahtanın ve list_work_items'ın süzgeçleridir. Sorgu parametreleri: sprint ("2026-12", "current" ya da "all"), phase (todo, development, review, testing,
// uat, live, unknown; etkin faz), started_from / started_to, done_from / done_to (Jira Done), live_from / live_to (canlıya çıkış) (2026-12-03; uçlar dahil, yerel gün), blocked_in ("2026-12": o ay içinde bloklu
// dönemi olan). Süzgeçler birlikte uygulanır (ve).
type Filter struct {
	Sprint                                   *Sprint
	Phase                                    Phase
	StartedFrom, StartedTo                   time.Time
	DoneFrom, DoneTo                         time.Time
	LiveFrom, LiveTo                         time.Time
	BlockedFrom, BlockedTo                   time.Time
	from, to                                 time.Time // sprint aralığı
	hasStarted, hasDone, hasLive, hasBlocked bool
}

// Active herhangi bir süzgeç verilip verilmediğidir ("all" süzgeç sayılmaz).
func (f Filter) Active() bool {
	return f.Sprint != nil || f.Phase != "" || f.hasStarted || f.hasDone || f.hasLive || f.hasBlocked
}

// SprintRange sprint süzgecinin yarı açık aralığıdır; sprint yoksa sıfır değerler.
func (f Filter) SprintRange() (time.Time, time.Time) { return f.from, f.to }

func parseDayBound(value string, loc *time.Location, endOfDay bool) (time.Time, error) {
	day, err := time.ParseInLocation(dateLayout, strings.TrimSpace(value), loc)
	if err != nil {
		return time.Time{}, fmt.Errorf("tarih 2026-12-03 biçiminde olmalı: %q", value)
	}
	if endOfDay {
		return day.AddDate(0, 0, 1), nil
	}
	return day, nil
}

// ParseFilter sorgu parametrelerinden süzgeci kurar; geçersiz değer hata verir (HTTP katmanı 400 yazar).
func ParseFilter(values url.Values, now time.Time, overrides map[string]domain.SprintOverride, loc *time.Location) (Filter, error) {
	var f Filter
	if ref := strings.TrimSpace(values.Get("sprint")); ref != "" && ref != "all" {
		sprint, err := ResolveSprint(ref, now, overrides, loc)
		if err != nil {
			return f, err
		}
		if f.from, f.to, err = sprint.Range(loc); err != nil {
			return f, err
		}
		f.Sprint = &sprint
	}
	if phase := strings.ToLower(strings.TrimSpace(values.Get("phase"))); phase != "" {
		if _, ok := ParsePhase(phase); !ok && phase != string(PhaseUnknown) {
			return f, fmt.Errorf("faz todo, development, review, testing, uat, live ya da unknown olmalı: %q", phase)
		}
		f.Phase = Phase(phase)
	}
	bounds := func(prefix string) (from, to time.Time, has bool, err error) {
		if v := values.Get(prefix + "_from"); strings.TrimSpace(v) != "" {
			if from, err = parseDayBound(v, loc, false); err != nil {
				return
			}
			has = true
		}
		if v := values.Get(prefix + "_to"); strings.TrimSpace(v) != "" {
			if to, err = parseDayBound(v, loc, true); err != nil {
				return
			}
			has = true
		}
		return
	}
	var err error
	if f.StartedFrom, f.StartedTo, f.hasStarted, err = bounds("started"); err != nil {
		return f, err
	}
	if f.DoneFrom, f.DoneTo, f.hasDone, err = bounds("done"); err != nil {
		return f, err
	}
	if f.LiveFrom, f.LiveTo, f.hasLive, err = bounds("live"); err != nil {
		return f, err
	}
	if month := strings.TrimSpace(values.Get("blocked_in")); month != "" {
		base, err := DefaultSprint(month, loc)
		if err != nil {
			return f, err
		}
		if f.BlockedFrom, f.BlockedTo, err = base.Range(loc); err != nil {
			return f, err
		}
		f.hasBlocked = true
	}
	return f, nil
}

// Match maddenin (etkin fazı, tarihleri ve geçmişiyle) süzgeci geçip geçmediğidir.
func (f Filter) Match(phase Phase, item domain.WorkItem, d ItemDates, facts Facts, now time.Time) bool {
	if f.Sprint != nil && !InSprint(f.from, f.to, item, d, facts) {
		return false
	}
	if f.Phase != "" && phase != f.Phase {
		return false
	}
	within := func(t *time.Time, from, to time.Time) bool {
		if t == nil {
			return false
		}
		return (from.IsZero() || !t.Before(from)) && (to.IsZero() || t.Before(to))
	}
	if f.hasStarted && !within(d.StartedAt, f.StartedFrom, f.StartedTo) {
		return false
	}
	if f.hasDone && !within(d.DoneAt, f.DoneFrom, f.DoneTo) {
		return false
	}
	if f.hasLive && !within(d.LiveAt, f.LiveFrom, f.LiveTo) {
		return false
	}
	if f.hasBlocked {
		hit := false
		for _, p := range d.Blocked {
			if p.Overlaps(f.BlockedFrom, f.BlockedTo, now) {
				hit = true
				break
			}
		}
		if !hit {
			return false
		}
	}
	return true
}
