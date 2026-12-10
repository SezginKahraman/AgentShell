package workitems

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

// Sprintler takvim aylarıdır (yerel saat, makinenin saat dilimi): AgentShell üretir, tablo gerekmez. "Aralık 2026" 1 Aralık'tan 31 Aralık'a kadardır.
// Kullanıcı bir sprintin adını ya da tarihlerini değiştirebilir; değişiklikler work_sprints ayarında (kimlik -> SprintOverride) saklanır.

var turkishMonths = [12]string{"Ocak", "Şubat", "Mart", "Nisan", "Mayıs", "Haziran", "Temmuz", "Ağustos", "Eylül", "Ekim", "Kasım", "Aralık"}

const dateLayout = "2006-01-02"

// Sprint bir sprinttir. Start ve End yerel takvim günleridir ve ikisi de dahildir ("2026-12-01", "2026-12-31").
type Sprint struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Start      string `json:"start"`
	End        string `json:"end"`
	Overridden bool   `json:"overridden"`
	Current    bool   `json:"current"`
}

// SprintOverride bir sprintin kullanıcı değişikliğidir (ayar tipi domain'dedir); boş alan varsayılanı korur.
type SprintOverride = domain.SprintOverride

var sprintIDPattern = regexp.MustCompile(`^(\d{4})-(0[1-9]|1[0-2])$`)

// MonthID bir anın sprint kimliğidir ("2026-12"), anın kendi saat diliminde.
func MonthID(t time.Time) string { return t.Format("2006-01") }

// DefaultSprint kimliği "2026-12" olan takvim ayının varsayılan sprintidir.
func DefaultSprint(id string, loc *time.Location) (Sprint, error) {
	match := sprintIDPattern.FindStringSubmatch(id)
	if match == nil {
		return Sprint{}, fmt.Errorf("sprint kimliği 2026-12 biçiminde olmalı: %q", id)
	}
	var year, month int
	fmt.Sscanf(match[1], "%d", &year)
	fmt.Sscanf(match[2], "%d", &month)
	first := time.Date(year, time.Month(month), 1, 0, 0, 0, 0, loc)
	last := first.AddDate(0, 1, -1)
	return Sprint{ID: id, Name: fmt.Sprintf("%s %d", turkishMonths[month-1], year), Start: first.Format(dateLayout), End: last.Format(dateLayout)}, nil
}

// Range sprintin yarı açık zaman aralığıdır: Start günü 00:00'dan End gününü izleyen günün 00:00'ına kadar.
func (s Sprint) Range(loc *time.Location) (from, to time.Time, err error) {
	if from, err = time.ParseInLocation(dateLayout, s.Start, loc); err != nil {
		return
	}
	var end time.Time
	if end, err = time.ParseInLocation(dateLayout, s.End, loc); err != nil {
		return
	}
	return from, end.AddDate(0, 0, 1), nil
}

func applyOverride(base Sprint, override SprintOverride, ok bool) Sprint {
	if !ok {
		return base
	}
	if name := strings.TrimSpace(override.Name); name != "" {
		base.Name = name
	}
	if override.Start != "" {
		base.Start = override.Start
	}
	if override.End != "" {
		base.End = override.End
	}
	base.Overridden = true
	return base
}

// ValidateSprintOverrides work_sprints ayarını doğrular: kimlik 2026-12 biçiminde, ad en çok 60 karakter, tarihler geçerli ve Start End'den sonra olamaz
// (verilmeyen uç ayın varsayılanıyla birlikte düşünülür).
func ValidateSprintOverrides(overrides map[string]SprintOverride, loc *time.Location) error {
	for id, override := range overrides {
		base, err := DefaultSprint(id, loc)
		if err != nil {
			return err
		}
		if len([]rune(strings.TrimSpace(override.Name))) > 60 {
			return fmt.Errorf("%s: ad en çok 60 karakter olabilir", id)
		}
		merged := applyOverride(base, override, true)
		from, to, err := merged.Range(loc)
		if err != nil {
			return fmt.Errorf("%s: tarih 2026-12-01 biçiminde olmalı", id)
		}
		if !to.After(from) {
			return fmt.Errorf("%s: başlangıç bitişten sonra olamaz", id)
		}
	}
	return nil
}

// Sprints now'ın ayından past ay öncesinden future ay sonrasına kadar sprintleri eskiden yeniye döner; değişiklikler uygulanır, bugünün ayı Current işaretlenir.
func Sprints(now time.Time, overrides map[string]SprintOverride, loc *time.Location, past, future int) []Sprint {
	local := now.In(loc)
	firstOfMonth := time.Date(local.Year(), local.Month(), 1, 0, 0, 0, 0, loc)
	out := make([]Sprint, 0, past+future+1)
	for offset := -past; offset <= future; offset++ {
		month := firstOfMonth.AddDate(0, offset, 0)
		id := MonthID(month)
		base, _ := DefaultSprint(id, loc)
		override, ok := overrides[id]
		sprint := applyOverride(base, override, ok)
		sprint.Current = offset == 0
		out = append(out, sprint)
	}
	return out
}

// ResolveSprint "current" (şimdiki ay) ya da "2026-12" biçimindeki bir başvuruyu sprinte çevirir; değişiklikler uygulanır.
func ResolveSprint(ref string, now time.Time, overrides map[string]SprintOverride, loc *time.Location) (Sprint, error) {
	id := strings.TrimSpace(ref)
	if id == "current" {
		id = MonthID(now.In(loc))
	}
	base, err := DefaultSprint(id, loc)
	if err != nil {
		return Sprint{}, err
	}
	override, ok := overrides[id]
	sprint := applyOverride(base, override, ok)
	sprint.Current = id == MonthID(now.In(loc))
	return sprint, nil
}

// SortedOverrideIDs testlerde ve çıktılarda sabit sıra için değişiklik kimliklerini sıralar.
func SortedOverrideIDs(overrides map[string]SprintOverride) []string {
	ids := make([]string, 0, len(overrides))
	for id := range overrides {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}
