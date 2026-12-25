package domain

import (
	"strconv"
	"strings"
	"time"
)

// CronSchedule beş alanlı cron ifadesidir (dakika saat gün ay haftanın-günü), yerel saatle okunur.
type CronSchedule struct {
	minute, hour, day, month, weekday uint64
	anyDay, anyWeekday                bool
}

// ParseCron ifadeyi çözer; *, sayı, aralık (9-18), adım (*/5, 2-57/5) ve virgüllü liste tanınır.
func ParseCron(expr string) (CronSchedule, bool) {
	fields := strings.Fields(expr)
	if len(fields) != 5 {
		return CronSchedule{}, false
	}
	var c CronSchedule
	for i, part := range []struct {
		into     *uint64
		low, top int
	}{{&c.minute, 0, 59}, {&c.hour, 0, 23}, {&c.day, 1, 31}, {&c.month, 1, 12}, {&c.weekday, 0, 7}} {
		bits, ok := cronField(fields[i], part.low, part.top)
		if !ok {
			return CronSchedule{}, false
		}
		*part.into = bits
	}
	c.weekday |= c.weekday >> 7 & 1 // 7 de pazardır
	c.anyDay, c.anyWeekday = strings.HasPrefix(fields[2], "*"), strings.HasPrefix(fields[4], "*")
	return c, true
}

func cronField(field string, low, top int) (bits uint64, ok bool) {
	for _, part := range strings.Split(field, ",") {
		span, stepText, stepped := strings.Cut(part, "/")
		from, to, step := low, top, 1
		var err error
		if stepped {
			if step, err = strconv.Atoi(stepText); err != nil || step < 1 {
				return 0, false
			}
		}
		if span != "*" {
			first, last, ranged := strings.Cut(span, "-")
			if from, err = strconv.Atoi(first); err != nil {
				return 0, false
			}
			switch {
			case ranged:
				if to, err = strconv.Atoi(last); err != nil {
					return 0, false
				}
			case !stepped:
				to = from
			}
		}
		if from < low || to > top || from > to {
			return 0, false
		}
		for v := from; v <= to; v += step {
			bits |= 1 << v
		}
	}
	return bits, true
}

func (c CronSchedule) onDay(day time.Time) bool {
	if c.month>>int(day.Month())&1 == 0 {
		return false
	}
	inMonth, inWeek := c.day>>day.Day()&1 == 1, c.weekday>>int(day.Weekday())&1 == 1
	// İki gün alanı da sınırlıysa cron ikisinden birine uyan günü kabul eder.
	if !c.anyDay && !c.anyWeekday {
		return inMonth || inWeek
	}
	return inMonth && inWeek
}

// Between from (dahil) ile to (hariç) arasındaki ilk limit çalma zamanıdır; limit 0 hepsi demektir.
func (c CronSchedule) Between(from, to time.Time, limit int) []time.Time {
	var out []time.Time
	from = from.Local()
	for day := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, time.Local); day.Before(to); day = day.AddDate(0, 0, 1) {
		if !c.onDay(day) {
			continue
		}
		for hour := range 24 {
			if c.hour>>hour&1 == 0 {
				continue
			}
			for minute := range 60 {
				if c.minute>>minute&1 == 0 {
					continue
				}
				if at := time.Date(day.Year(), day.Month(), day.Day(), hour, minute, 0, 0, time.Local); !at.Before(from) && at.Before(to) {
					if out = append(out, at); len(out) == limit {
						return out
					}
				}
			}
		}
	}
	return out
}
