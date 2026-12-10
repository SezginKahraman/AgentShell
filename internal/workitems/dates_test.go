package workitems

import (
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

var dNow = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

func day(d int, hour int) time.Time { return time.Date(2026, 12, d, hour, 0, 0, 0, time.UTC) }
func tr(d int, to string) domain.WorkItemTransition {
	return domain.WorkItemTransition{At: day(d, 9), ToStatus: to, Source: domain.TransitionSourceObserved}
}
func upd(d int, changes ...domain.WorkItemFieldChange) domain.WorkItemUpdate {
	return domain.WorkItemUpdate{At: day(d, 10), Source: "agent", Changes: changes}
}
func change(field, before, after string) domain.WorkItemFieldChange {
	return domain.WorkItemFieldChange{Field: field, Before: before, After: after}
}

func TestDatesFromTransitionsAndPhaseUpdates(t *testing.T) {
	m := DefaultPhaseMap()
	item := domain.WorkItem{Key: "HOT-1", Status: "Testing", UpdatedAt: day(9, 9)}
	facts := Facts{
		Transitions: []domain.WorkItemTransition{tr(2, "To Do"), tr(4, "In Development"), tr(6, "Code Review"), tr(8, "Testing"), tr(8, "Garip Durum")},
		// AgentShell fazı Jira'dan önce geliyor: kod 3 Aralık'ta başladı ama Jira 4'ünde taşındı.
		Updates: []domain.WorkItemUpdate{upd(3, change("phase", "", "development"))},
	}
	d := m.Dates(item, facts, dNow)
	if d.StartedAt == nil || !d.StartedAt.Equal(day(3, 10)) || d.StartedExplicit {
		t.Errorf("started_at AgentShell faz güncellemesinden gelmeli: %v", d.StartedAt)
	}
	if d.DoneAt != nil {
		t.Errorf("henüz bitmedi: %v", d.DoneAt)
	}
	var phases []Phase
	for _, step := range d.History {
		phases = append(phases, step.Phase)
	}
	// todo (2) -> development (3, agentshell) -> [development 4 aynı faz atlanır] -> review (6) -> testing (8); eşlemede olmayan durum geçmişe girmez.
	want := []Phase{PhaseTodo, PhaseDevelopment, PhaseReview, PhaseTesting}
	if len(phases) != len(want) {
		t.Fatalf("faz geçmişi = %+v", d.History)
	}
	for i := range want {
		if phases[i] != want[i] {
			t.Errorf("geçmiş[%d] = %s", i, phases[i])
		}
	}
	if d.History[1].Source != "agentshell" || d.History[2].Source != "jira" || d.History[2].Status != "Code Review" {
		t.Errorf("kaynaklar: %+v", d.History)
	}
}

func TestDatesDoneStartedFallbacksAndExplicitOverride(t *testing.T) {
	m := DefaultPhaseMap()
	facts := Facts{Transitions: []domain.WorkItemTransition{tr(2, "In Progress"), tr(5, "Done"), tr(7, "Reopened"), tr(8, "Done")}}
	item := domain.WorkItem{Key: "HOT-2", Status: "Done", UpdatedAt: day(9, 9)}
	d := m.Dates(item, facts, dNow)
	// İlk bitiş sayılır (yeniden açılsa da).
	if d.DoneAt == nil || !d.DoneAt.Equal(day(5, 9)) || d.StartedAt == nil || !d.StartedAt.Equal(day(2, 9)) {
		t.Errorf("started/done: %v %v", d.StartedAt, d.DoneAt)
	}
	// Geçmişi olmayan ama şu an live olan madde: bitiş durumun değiştiği andır.
	live := domain.WorkItem{Key: "HOT-3", Status: "Done", StatusChangedAt: day(4, 15), UpdatedAt: day(9, 9)}
	if d := m.Dates(live, Facts{}, dNow); d.DoneAt == nil || !d.DoneAt.Equal(day(4, 15)) || d.StartedAt != nil {
		t.Errorf("yedek: %v %v", d.StartedAt, d.DoneAt)
	}
	// Açık değer türetilenin yerine geçer.
	item.StartedAtExplicit = day(1, 8).Format(time.RFC3339)
	item.DoneAtExplicit = day(6, 8).Format(time.RFC3339)
	d = m.Dates(item, facts, dNow)
	if d.StartedAt == nil || !d.StartedAt.Equal(day(1, 8)) || !d.StartedExplicit || d.DoneAt == nil || !d.DoneAt.Equal(day(6, 8)) || !d.DoneExplicit {
		t.Errorf("açık değer kazanmalı: %+v", d)
	}
	// Geçmiş hiç yokken açık değerler tek başına yeter; bozuk açık değer yok sayılır.
	bare := domain.WorkItem{Key: "HOT-4", StartedAtExplicit: "bozuk", DoneAtExplicit: day(3, 8).Format(time.RFC3339)}
	if d := m.Dates(bare, Facts{}, dNow); d.StartedAt != nil || d.DoneAt == nil || !d.DoneAt.Equal(day(3, 8)) {
		t.Errorf("bare: %+v", d)
	}
}

func TestBlockedPeriodsFromUpdatesAndBlockerRefs(t *testing.T) {
	m := DefaultPhaseMap()
	// İki kez bloklandı: 3-5 Aralık, sonra 8 Aralık'tan beri.
	facts := Facts{Updates: []domain.WorkItemUpdate{
		upd(8, change("blocked", "hayır", "evet")), upd(3, change("blocked", "hayır", "evet")), upd(5, change("blocked", "evet", "hayır")),
	}}
	item := domain.WorkItem{Key: "HOT-5", Blocked: true, UpdatedAt: day(9, 9)}
	d := m.Dates(item, facts, dNow)
	if len(d.Blocked) != 2 || !d.Blocked[0].Start.Equal(day(3, 10)) || d.Blocked[0].End == nil || !d.Blocked[0].End.Equal(day(5, 10)) || !d.Blocked[1].Start.Equal(day(8, 10)) || d.Blocked[1].End != nil {
		t.Fatalf("dönemler: %+v", d.Blocked)
	}
	if got := d.BlockedTotalDays(dNow); got < 4.0 || got > 4.2 { // 2 gün + 8 Aralık 10:00 -> 10 Aralık 12:00 (2,08 gün)
		t.Errorf("toplam gün = %v", got)
	}
	// Açık dönem, etkin blocked_by linkinin "since" tarihine çekilir.
	facts.Refs = []domain.WorkItemRef{{Relation: domain.RelationBlockedBy, Since: "2026-12-06"}}
	if d := m.Dates(item, facts, dNow); !d.Blocked[1].Start.Before(day(8, 10)) || d.Blocked[1].Start.Day() != 6 {
		t.Errorf("since açık dönemi öne çekmeli: %+v", d.Blocked[1])
	}
	// Madde bloklu ama güncelleme satırı yok: dönem linkin since tarihinden (yoksa eklendiği andan) başlar.
	only := m.Dates(domain.WorkItem{Key: "HOT-6", Blocked: true, UpdatedAt: day(9, 9)}, Facts{Refs: []domain.WorkItemRef{{Relation: domain.RelationBlockedBy, Since: "2026-12-02"}}}, dNow)
	if len(only.Blocked) != 1 || only.Blocked[0].Start.Day() != 2 || only.Blocked[0].End != nil {
		t.Errorf("link: %+v", only.Blocked)
	}
	added := m.Dates(domain.WorkItem{Key: "HOT-7", Blocked: true, UpdatedAt: day(9, 9)}, Facts{Refs: []domain.WorkItemRef{{Relation: domain.RelationBlockedBy, AddedAt: day(4, 9)}}}, dNow)
	if len(added.Blocked) != 1 || !added.Blocked[0].Start.Equal(day(4, 9)) {
		t.Errorf("eklenme anı: %+v", added.Blocked)
	}
	// Artık bloklu olmayan maddede açık kalmış dönem kapanır; hiç bloklanmamışta dönem yok.
	if closed := m.Dates(domain.WorkItem{Key: "HOT-8", UpdatedAt: day(9, 9)}, Facts{Updates: []domain.WorkItemUpdate{upd(3, change("blocked", "hayır", "evet"))}}, dNow); len(closed.Blocked) != 1 || closed.Blocked[0].End == nil {
		t.Errorf("kapanmalı: %+v", closed.Blocked)
	}
	if never := m.Dates(domain.WorkItem{Key: "HOT-9"}, Facts{}, dNow); len(never.Blocked) != 0 || never.Blocked == nil {
		t.Errorf("hiç bloklanmadı: %+v", never.Blocked)
	}
}

func TestInSprintMembershipRule(t *testing.T) {
	m := DefaultPhaseMap()
	december := [2]time.Time{time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)}
	november := [2]time.Time{time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), december[0]}
	at := func(month time.Month, d, hour int) time.Time {
		return time.Date(2026, month, d, hour, 0, 0, 0, time.UTC)
	}
	check := func(name string, month [2]time.Time, item domain.WorkItem, f Facts, want bool) {
		t.Helper()
		if got := InSprint(month[0], month[1], item, m.Dates(item, f, dNow), f); got != want {
			t.Errorf("%s: %v, beklenen %v", name, got, want)
		}
	}
	nov := at(time.November, 10, 9)

	// Kayıt düzenlemeleri ve bugünkü jira_status gözlemi sayılmaz: 23 Kasım'da Jira'da Done olan, 10 Aralık'ta içe aktarılıp kaydı düzenlenen madde yalnız Kasım'dadır.
	imported := domain.WorkItem{Key: "IMP-1", Status: "Done", StatusChangedAt: at(time.November, 23, 15), UpdatedAt: day(10, 9)}
	importedFacts := Facts{Updates: []domain.WorkItemUpdate{upd(10, change("status_note", "", "içe aktarıldı")), upd(10, change("refs", "0 link", "2 link"))}}
	check("içe aktarılan bitmiş madde Aralık'ta", december, imported, importedFacts, false)
	check("içe aktarılan bitmiş madde Kasım'da", november, imported, importedFacts, true)
	// Gerçek tarihi bilinmeyen (bugün gözlenen) Jira geçişi tek başına üyelik vermez: kapanış bilinen ay dışındaki aya sızmaz.
	withObserved := Facts{Updates: importedFacts.Updates, FirstEventAt: time.Time{}}
	check("kayıt satırları + açık olmayan madde", december, imported, withObserved, false)

	// Açık madde başladığı aydan itibaren her ayda sayılır.
	openNov := domain.WorkItem{Key: "OPEN-1", Status: "In Progress", UpdatedAt: day(10, 9)}
	openFacts := Facts{Transitions: []domain.WorkItemTransition{{At: nov, ToStatus: "In Progress"}}}
	check("Kasım'da başlayan açık madde Aralık'ta", december, openNov, openFacts, true)
	check("Kasım'da başlayan açık madde Kasım'da", november, openNov, openFacts, true)
	check("açık madde başlamadan önceki ayda yok", [2]time.Time{time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), november[0]}, openNov, openFacts, false)

	// Bitmiş maddede o ay içinde bağlı bir konuşma gerçekten çalıştıysa (agent_events) madde o ayda da sayılır.
	closedWithChat := domain.WorkItem{Key: "CHAT-1", Status: "Done", StatusChangedAt: at(time.November, 23, 15), UpdatedAt: day(10, 9)}
	check("bitmiş madde + Aralık'ta konuşma", december, closedWithChat, Facts{EventInRange: true, FirstEventAt: day(5, 9)}, true)
	check("aynı madde konuşma olmadan", december, closedWithChat, Facts{FirstEventAt: day(5, 9)}, false)

	// 28 Kasım'da başlayıp 3 Aralık'ta canlıya çıkan madde iki ayda da sayılır.
	spans := domain.WorkItem{Key: "SPAN-1", Status: "Testing", UpdatedAt: day(10, 9), LiveAtExplicit: day(3, 9).Format(time.RFC3339)}
	spanFacts := Facts{Transitions: []domain.WorkItemTransition{{At: at(time.November, 28, 9), ToStatus: "In Development"}}}
	check("28.11 - 03.12 Kasım'da", november, spans, spanFacts, true)
	check("28.11 - 03.12 Aralık'ta", december, spans, spanFacts, true)
	check("28.11 - 03.12 Ocak'ta değil", [2]time.Time{december[1], time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)}, spans, spanFacts, false)

	// Kasım'da bitti, Aralık'ta hiçbir şey olmadı: Aralık üyesi değil. Ocak'ta ilk görülen madde Aralık'ta yoktu. Hiçbir geçmişi olmayan taze madde o ayın sprintindedir.
	doneNov := domain.WorkItem{Key: "C", Status: "Done", UpdatedAt: nov}
	check("önceki sprintte bitti", december, doneNov, Facts{Transitions: []domain.WorkItemTransition{{At: at(time.November, 5, 9), ToStatus: "In Progress"}, {At: nov, ToStatus: "Done"}}}, false)
	check("sonradan doğdu", december, domain.WorkItem{Key: "D", UpdatedAt: time.Date(2027, 1, 5, 9, 0, 0, 0, time.UTC)}, Facts{}, false)
	check("taze", december, domain.WorkItem{Key: "E", UpdatedAt: day(9, 9)}, Facts{}, true)
	// Aralık'ta bitmiş ve o sırada açıktaydı.
	check("aralıkta bitti", december, domain.WorkItem{Key: "F", Status: "Done", UpdatedAt: day(6, 9)}, Facts{Transitions: []domain.WorkItemTransition{{At: nov, ToStatus: "In Progress"}, {At: day(6, 9), ToStatus: "Done"}}}, true)
	// Jira kapanmadan Kasım'da canlıya çıktı, Aralık'ta hiçbir şey olmadı: canlı gününde kapanmış sayılır.
	liveNov := domain.WorkItem{Key: "G", Status: "Backlog", UpdatedAt: nov, LiveAtExplicit: nov.Format(time.RFC3339)}
	check("Jira kapanmadan canlıya çıktı", december, liveNov, Facts{FirstEventAt: nov}, false)
	// Jira Done Kasım'da, canlıya çıkış Aralık'ta: canlıya çıkış gerçek bir olaydır, Aralık'ta da sayılır.
	liveLater := domain.WorkItem{Key: "H", Status: "Done", UpdatedAt: day(10, 9), StatusChangedAt: nov, LiveAtExplicit: day(8, 9).Format(time.RFC3339)}
	check("Jira Done Kasım, canlı Aralık", december, liveLater, Facts{}, true)
}

func TestSprintEventsChips(t *testing.T) {
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	started, done, blocked, before := day(3, 9), day(9, 9), day(5, 9), time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	got := SprintEvents(from, to, ItemDates{StartedAt: &started, DoneAt: &done, Blocked: []BlockedPeriod{{Start: blocked}}})
	if len(got) != 3 || got[0] != "started" || got[1] != "done" || got[2] != "blocked" {
		t.Errorf("hepsi: %v", got)
	}
	if got := SprintEvents(from, to, ItemDates{StartedAt: &before, Blocked: []BlockedPeriod{{Start: before, End: &blocked}}}); len(got) != 0 {
		t.Errorf("önceki sprintte başlayan çip almaz: %v", got)
	}
}

// Canlıya çıkış (live_at) etkin fazın live olduğu ilk andır (AgentShell fazı dahil); Jira Done (done_at) yalnız Jira'nın live fazına eşlenen duruma geçişidir. İkisi birbirine karışmaz.
func TestLiveAtAndDoneAtAreDerivedSeparately(t *testing.T) {
	m := DefaultPhaseMap()
	item := domain.WorkItem{Key: "HOT-1", Status: "Done", UpdatedAt: day(11, 9)}
	// Prod'a 6'sında (AgentShell fazı) çıkıldı, Jira Done 9'unda.
	facts := Facts{
		Transitions: []domain.WorkItemTransition{tr(2, "In Development"), tr(9, "Done")},
		Updates:     []domain.WorkItemUpdate{upd(6, change("phase", "", "live"))},
	}
	d := m.Dates(item, facts, dNow)
	if d.LiveAt == nil || !d.LiveAt.Equal(day(6, 10)) || d.DoneAt == nil || !d.DoneAt.Equal(day(9, 9)) || d.LiveExplicit || d.DoneExplicit {
		t.Fatalf("ayrı tarihler: live=%v done=%v", d.LiveAt, d.DoneAt)
	}
	// Yalnız AgentShell fazı live ise Jira Done yoktur (Jira hâlâ Testing): canlıya çıkış var, Jira Done boş.
	item = domain.WorkItem{Key: "HOT-2", Status: "Testing", UpdatedAt: day(11, 9)}
	d = m.Dates(item, Facts{Transitions: []domain.WorkItemTransition{tr(2, "Testing")}, Updates: []domain.WorkItemUpdate{upd(6, change("phase", "", "live"))}}, dNow)
	if d.LiveAt == nil || !d.LiveAt.Equal(day(6, 10)) || d.DoneAt != nil {
		t.Fatalf("yalnız AgentShell live: live=%v done=%v", d.LiveAt, d.DoneAt)
	}
	// Yalnız Jira Done varsa canlıya çıkış faz geçmişindeki ilk live girişidir (Jira Done geçişi) ve türetme budur; açık değer yoksa tahmin edilmez.
	d = m.Dates(domain.WorkItem{Key: "HOT-3", Status: "Done"}, Facts{Transitions: []domain.WorkItemTransition{tr(8, "Done")}}, dNow)
	if d.LiveAt == nil || !d.LiveAt.Equal(day(8, 9)) || d.DoneAt == nil || !d.DoneAt.Equal(day(8, 9)) {
		t.Fatalf("Jira Done geçişi: live=%v done=%v", d.LiveAt, d.DoneAt)
	}
	// Geçmişi olmayan, Jira'da Done olan madde: Jira Done durumun değiştiği an; canlıya çıkış bilinmez (kimse yazmadıkça boş).
	d = m.Dates(domain.WorkItem{Key: "HOT-4", Status: "Done", StatusChangedAt: day(4, 15), UpdatedAt: day(9, 9)}, Facts{}, dNow)
	if d.DoneAt == nil || !d.DoneAt.Equal(day(4, 15)) || d.LiveAt != nil {
		t.Fatalf("geçmişsiz: live=%v done=%v", d.LiveAt, d.DoneAt)
	}
	// Açık değerler ayrı ayrı kazanır ve birbirine dokunmaz.
	item = domain.WorkItem{Key: "HOT-5", Status: "Done", LiveAtExplicit: day(3, 8).Format(time.RFC3339), UpdatedAt: day(11, 9)}
	d = m.Dates(item, facts, dNow)
	if d.LiveAt == nil || !d.LiveAt.Equal(day(3, 8)) || !d.LiveExplicit || d.DoneExplicit || !d.DoneAt.Equal(day(9, 9)) {
		t.Fatalf("açık live: %+v", d)
	}
	item = domain.WorkItem{Key: "HOT-6", Status: "Done", DoneAtExplicit: day(10, 8).Format(time.RFC3339), UpdatedAt: day(11, 9)}
	d = m.Dates(item, facts, dNow)
	if !d.DoneAt.Equal(day(10, 8)) || !d.DoneExplicit || d.LiveExplicit || !d.LiveAt.Equal(day(6, 10)) {
		t.Fatalf("açık Jira Done: %+v", d)
	}
}

// Aralıkta canlıya çıkış başlı başına bir olaydır: üyelik verir, kartta "live" çipi ve live_from/live_to süzgeci vardır.
func TestLiveAtCountsAsSprintEventAndFiltersByRange(t *testing.T) {
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	nov := time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC)
	live := day(8, 9)
	// Kasım'da bitmiş (Jira Done) ama canlıya Aralık'ta çıkmış: aralıkta başka olay yok, yine de Aralık üyesidir.
	doneNov := nov
	item := domain.WorkItem{Key: "HOT-9", UpdatedAt: nov}
	d := ItemDates{LiveAt: &live, DoneAt: &doneNov}
	if !InSprint(from, to, item, d, Facts{FirstEventAt: nov}) {
		t.Error("aralıktaki canlıya çıkış üyelik vermeli")
	}
	if InSprint(from, to, item, ItemDates{DoneAt: &doneNov}, Facts{FirstEventAt: nov}) {
		t.Error("canlıya çıkışı olmayan, Kasım'da biten madde üye olmamalı")
	}
	started := day(2, 9)
	got := SprintEvents(from, to, ItemDates{StartedAt: &started, LiveAt: &live, DoneAt: &doneNov})
	if len(got) != 2 || got[0] != "started" || got[1] != "live" {
		t.Errorf("çipler (done Kasım'da): %v", got)
	}
	f, err := ParseFilter(map[string][]string{"live_from": {"2026-12-05"}, "live_to": {"2026-12-09"}}, dNow, nil, time.UTC)
	if err != nil || !f.Active() {
		t.Fatalf("süzgeç: %v %v", f, err)
	}
	match := func(l *time.Time, doneAt *time.Time) bool {
		return f.Match(PhaseLive, domain.WorkItem{}, ItemDates{LiveAt: l, DoneAt: doneAt}, Facts{}, dNow)
	}
	other := day(7, 9)
	if !match(&live, nil) || !match(&live, &other) {
		t.Error("8 Aralık canlıya çıkış 5-9 aralığında")
	}
	if match(nil, &live) {
		t.Error("yalnız Jira Done canlıya çıkış süzgecini geçmemeli")
	}
	outside := day(20, 9)
	if match(&outside, &live) {
		t.Error("aralık dışı canlıya çıkış")
	}
	if _, err := ParseFilter(map[string][]string{"live_to": {"bozuk"}}, dNow, nil, time.UTC); err == nil {
		t.Error("geçersiz live_to reddedilmeli")
	}
}
