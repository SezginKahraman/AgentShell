package workitems

import (
	"sort"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

// Madde tarihleri: başlangıç, bitiş, bloklu dönemler ve faz geçmişi. Hepsi kayıtlı geçişlerden, faz güncellemelerinden ve blokaj güncellemelerinden türer;
// bir konuşma ya da kullanıcı başlangıç ve bitişi açıkça yazabilir (geçmiş eksik olduğunda) ve açık değer türetilenin yerine geçer.

// Facts bir maddenin tarih ve sprint hesabı için okunan geçmiştir (mağaza bunu bir seferde, madde başına sorgu olmadan toplar).
type Facts struct {
	Transitions []domain.WorkItemTransition
	Updates     []domain.WorkItemUpdate
	Refs        []domain.WorkItemRef
	// FirstEventAt maddeye ait en eski olayın anıdır (yoksa sıfır); EventInRange sorulan aralıkta maddeye ait bir olay olup olmadığıdır.
	FirstEventAt time.Time
	EventInRange bool
}

// BlockedPeriod bir bloklu dönemdir; End nil ise hâlâ bloklu.
type BlockedPeriod struct {
	Start time.Time  `json:"start"`
	End   *time.Time `json:"end,omitempty"`
}

// Days dönemin gün sayısıdır (devam ediyorsa now'a kadar).
func (p BlockedPeriod) Days(now time.Time) float64 {
	end := now
	if p.End != nil {
		end = *p.End
	}
	if end.Before(p.Start) {
		return 0
	}
	return end.Sub(p.Start).Hours() / 24
}

// Overlaps dönemin [from, to) aralığıyla kesişip kesişmediğidir.
func (p BlockedPeriod) Overlaps(from, to, now time.Time) bool {
	end := now
	if p.End != nil {
		end = *p.End
	}
	return p.Start.Before(to) && !end.Before(from)
}

// PhaseStep faz geçmişinin bir satırıdır: o anda madde bu faza girdi. Source "jira" (durum geçişi) ya da "agentshell" (faz güncellemesi).
type PhaseStep struct {
	At     time.Time `json:"at"`
	Phase  Phase     `json:"phase"`
	Source string    `json:"source"`
	// Status geçişin hedef Jira durum adıdır (yalnız jira kaynağında).
	Status string `json:"status,omitempty"`
}

// ItemDates bir maddenin türetilmiş (ya da açık) tarihleridir.
type ItemDates struct {
	StartedAt *time.Time `json:"started_at,omitempty"`
	// LiveAt canlıya (prod) çıkış tarihidir; DoneAt ise Jira Done tarihidir. İkisi ayrı tutulur, birbirinin yerine geçmez.
	LiveAt          *time.Time      `json:"live_at,omitempty"`
	DoneAt          *time.Time      `json:"done_at,omitempty"`
	StartedExplicit bool            `json:"started_explicit,omitempty"`
	LiveExplicit    bool            `json:"live_explicit,omitempty"`
	DoneExplicit    bool            `json:"done_explicit,omitempty"`
	Blocked         []BlockedPeriod `json:"blocked_periods"`
	History         []PhaseStep     `json:"phase_history"`
}

// BlockedTotalDays bloklu dönemlerin toplam günüdür.
func (d ItemDates) BlockedTotalDays(now time.Time) float64 {
	total := 0.0
	for _, period := range d.Blocked {
		total += period.Days(now)
	}
	return total
}

func phaseRank(p Phase) int {
	for i, phase := range Phases {
		if phase == p {
			return i
		}
	}
	return -1
}

func parseStored(value string) *time.Time {
	if value == "" {
		return nil
	}
	t, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return nil
	}
	return &t
}

// ParseExplicitDate açık tarihi okur: 2026-12-03 (o günün yerel öğlen 12:00'si, gün kaymasın diye) ya da RFC3339.
func ParseExplicitDate(value string, loc *time.Location) (time.Time, bool) {
	value = strings.TrimSpace(value)
	if t, err := time.Parse(time.RFC3339, value); err == nil {
		return t, true
	}
	if day, err := time.ParseInLocation(dateLayout, value, loc); err == nil {
		return day.Add(12 * time.Hour), true
	}
	return time.Time{}, false
}

// Dates maddenin tarihlerini türetir.
//   - Faz geçmişi: Jira geçişleri (hedef durumun fazı, eşlemede olmayan durum atlanır) ve AgentShell faz güncellemeleri; arka arkaya aynı faz tek satır olur.
//   - started_at: geçmişte development ve sonrası bir faza ilk giriş.
//   - live_at (Canlıya çıkış): etkin fazın live olduğu ilk an (Jira Done geçişi ya da AgentShell faz güncellemesi, hangisi önceyse).
//   - done_at (Jira Done): Jira'nın live fazına eşlenen bir duruma (Done, Closed...) ilk geçişi; geçmiş yoksa ve Jira durumu şu an live ise durumun değiştiği an.
//     AgentShell faz güncellemesi Jira Done sayılmaz.
//   - Açık değerler (StartedAtExplicit, LiveAtExplicit, DoneAtExplicit) türetilenin yerine geçer.
//   - Bloklu dönemler: güncelleme satırlarındaki "blocked" değişikliği (evet açar, hayır kapatır); açık dönem, hâlâ etkin blocked_by linklerinin en eski "since"
//     tarihine çekilir; madde bloklu ama güncelleme satırı yoksa dönem o tarihten (yoksa linkin eklendiği ya da maddenin güncellendiği andan) başlar.
func (m PhaseMap) Dates(item domain.WorkItem, f Facts, now time.Time) ItemDates {
	var d ItemDates
	var steps []PhaseStep
	for _, t := range f.Transitions {
		if strings.TrimSpace(t.ToStatus) == "" || !m.Known(t.ToStatus) {
			continue
		}
		steps = append(steps, PhaseStep{At: t.At, Phase: m.PhaseOf(t.ToStatus, ""), Source: "jira", Status: t.ToStatus})
	}
	updates := append([]domain.WorkItemUpdate(nil), f.Updates...)
	sort.SliceStable(updates, func(i, j int) bool { return updates[i].At.Before(updates[j].At) })
	for _, u := range updates {
		for _, c := range u.Changes {
			if c.Field != "phase" {
				continue
			}
			if phase, ok := ParsePhase(c.After); ok && phase != "" {
				steps = append(steps, PhaseStep{At: u.At, Phase: phase, Source: "agentshell"})
			}
		}
	}
	sort.SliceStable(steps, func(i, j int) bool { return steps[i].At.Before(steps[j].At) })
	for _, step := range steps {
		if n := len(d.History); n > 0 && d.History[n-1].Phase == step.Phase {
			continue
		}
		d.History = append(d.History, step)
	}
	if d.History == nil {
		d.History = []PhaseStep{}
	}
	for _, step := range d.History {
		at := step.At
		if d.StartedAt == nil && phaseRank(step.Phase) >= phaseRank(PhaseDevelopment) {
			d.StartedAt = &at
		}
		if d.LiveAt == nil && step.Phase == PhaseLive {
			d.LiveAt = &at
		}
	}
	for _, step := range steps {
		if step.Source == "jira" && step.Phase == PhaseLive {
			at := step.At
			d.DoneAt = &at
			break
		}
	}
	if d.DoneAt == nil && m.PhaseOf(item.Status, item.StatusCategory) == PhaseLive {
		fallback := item.StatusChangedAt
		if fallback.IsZero() {
			fallback = item.UpdatedAt
		}
		if !fallback.IsZero() {
			d.DoneAt = &fallback
		}
	}
	if explicit := parseStored(item.StartedAtExplicit); explicit != nil {
		d.StartedAt, d.StartedExplicit = explicit, true
	}
	if explicit := parseStored(item.LiveAtExplicit); explicit != nil {
		d.LiveAt, d.LiveExplicit = explicit, true
	}
	if explicit := parseStored(item.DoneAtExplicit); explicit != nil {
		d.DoneAt, d.DoneExplicit = explicit, true
	}

	// Bloklu dönemler.
	d.Blocked = []BlockedPeriod{}
	var open *time.Time
	for _, u := range updates {
		for _, c := range u.Changes {
			if c.Field != "blocked" {
				continue
			}
			at := u.At
			switch c.After {
			case "evet":
				if open == nil {
					open = &at
				}
			case "hayır":
				if open != nil {
					d.Blocked = append(d.Blocked, BlockedPeriod{Start: *open, End: &at})
					open = nil
				}
			}
		}
	}
	var earliestSince *time.Time
	for _, ref := range f.Refs {
		if ref.Relation != domain.RelationBlockedBy {
			continue
		}
		since, ok := ParseExplicitDate(ref.Since, time.UTC)
		if !ok {
			since = ref.AddedAt
		}
		if earliestSince == nil || since.Before(*earliestSince) {
			s := since
			earliestSince = &s
		}
	}
	switch {
	case item.Blocked && open == nil:
		start := item.UpdatedAt
		if earliestSince != nil {
			start = *earliestSince
		}
		open = &start
	case item.Blocked && open != nil && earliestSince != nil && earliestSince.Before(*open):
		open = earliestSince
	case !item.Blocked && open != nil:
		closed := item.UpdatedAt
		d.Blocked = append(d.Blocked, BlockedPeriod{Start: *open, End: &closed})
		open = nil
	}
	if open != nil {
		d.Blocked = append(d.Blocked, BlockedPeriod{Start: *open})
	}
	return d
}

// InSprint maddenin [from, to) aralığındaki sprinte ait olup olmadığıdır. Üyelik bir ÇALIŞMA ARALIĞINA bağlıdır, kayıt işlemlerine değil:
//   - Aralık [başlangıç, kapanış]: başlangıç started_at, yoksa en eski gerçek işaret (ilk Jira geçişi, ilk gerçek konuşma etkinliği, ilk görülme: ilk güncelleme satırı ya
//     da maddenin güncellenme anı); kapanış done_at (Jira Done), yoksa live_at, yoksa açık. Başlangıç kapanıştan sonra çıkarsa (bugün içe aktarılmış bitmiş madde)
//     başlangıç kapanışa çekilir: madde yalnız kapandığı ayda sayılır.
//   - Madde, aralık o ayla kesişiyorsa o sprinttedir; açık madde başladığı aydan itibaren her ayda sayılır.
//   - Kayıt düzenlemeleri, jira_status gözlemleri, link/adım düzenlemeleri ve diğer work_item_updates satırları tek başına sayılmaz; bugün gözlenen ve gerçek tarihi
//     bilinmeyen Jira geçişleri de. İstisnalar: bitmiş maddede o ay içinde bağlı bir konuşma gerçekten çalıştıysa (agent_events, kayıt yazımı ve Jira okuması hariç) ve
//     canlıya çıkış (live_at) o ay içindeyse madde yine sayılır.
func InSprint(from, to time.Time, item domain.WorkItem, d ItemDates, f Facts) bool {
	start := time.Time{}
	if d.StartedAt != nil {
		start = *d.StartedAt
	} else {
		earlier := func(t time.Time) {
			if !t.IsZero() && (start.IsZero() || t.Before(start)) {
				start = t
			}
		}
		earlier(f.FirstEventAt)
		for _, t := range f.Transitions {
			earlier(t.At)
		}
		for _, u := range f.Updates {
			earlier(u.At)
		}
		if start.IsZero() {
			earlier(item.UpdatedAt)
		}
	}
	// Kapanış Jira Done'dır; Jira kapanmadan canlıya çıkmış madde canlı gününde kapanmış sayılır, yoksa sonraki her sprintte açık görünür.
	closed := d.DoneAt
	if closed == nil {
		closed = d.LiveAt
	}
	if !start.IsZero() {
		if closed != nil && start.After(*closed) {
			start = *closed
		}
		if start.Before(to) && (closed == nil || !closed.Before(from)) {
			return true
		}
	}
	// Canlıya çıkış gerçek bir olaydır: Jira Done'dan sonra bile olsa, çıktığı ayda madde sayılır (kartta "bu sprintte canlıya çıktı" çipi de orada görünür).
	if d.LiveAt != nil && !d.LiveAt.Before(from) && d.LiveAt.Before(to) {
		return true
	}
	return f.EventInRange
}

// SprintEvents kartın "bu sprintte başladı / canlıya çıktı / bitti / bloklandı" çiplerinin anahtarlarıdır (started, live, done, blocked); done Jira Done'dır.
func SprintEvents(from, to time.Time, d ItemDates) []string {
	in := func(t *time.Time) bool { return t != nil && !t.Before(from) && t.Before(to) }
	var out []string
	if in(d.StartedAt) {
		out = append(out, "started")
	}
	if in(d.LiveAt) {
		out = append(out, "live")
	}
	if in(d.DoneAt) {
		out = append(out, "done")
	}
	for _, p := range d.Blocked {
		start := p.Start
		if in(&start) {
			out = append(out, "blocked")
			break
		}
	}
	return out
}
