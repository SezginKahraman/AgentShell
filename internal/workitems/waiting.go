package workitems

import (
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

// QuietAfter açık bir maddenin bütün konuşmalarının bu kadar sessiz kalınca "sessiz" sayıldığı süredir.
const QuietAfter = 48 * time.Hour

// Bekleme nedenlerinin panoda görünen metinleri (v1: genel nedenler).
const (
	ReasonApproval     = "Onay bekleyen chat"
	ReasonTestFailed   = "Son test düştü"
	ReasonDeployFailed = "Son deploy düştü"
	ReasonBlocked      = "Bloklu"
	ReasonQuiet        = "2 gündür sessiz"
)

// ConversationFact bekleme nedeni hesabı için bir konuşmanın etkin durumunu ve son olay zamanını taşır.
type ConversationFact struct {
	State       string
	LastEventAt time.Time
}

// WaitInput bir maddenin bekleme nedenini hesaplamak için gereken olgulardır. LastDeployOK ve LastTestOK maddenin (ve çocuklarının)
// o türdeki en son olayının sonucudur; hiç olay yoksa nildir.
type WaitInput struct {
	Now           time.Time
	Completed     bool
	Blocked       bool
	BlockedReason string
	Conversations []ConversationFact
	LastDeployOK  *bool
	LastTestOK    *bool
}

// Waiting "kullanıcıdan bekleyen" bir maddenin nedenidir; Reason boşsa madde beklemiyor demektir. QuietSince yalnız sessizlik
// nedeninde dolar ve maddenin konuşmalarının en son olay zamanıdır.
type Waiting struct {
	Reason     string
	QuietSince time.Time
}

// WaitingFor v1'in genel bekleme kurallarını sırayla uygular: onay bekleyen konuşma, düşen son deploy, düşen son test, bloklu madde,
// bütün konuşmaları 2 gündür sessiz olan açık madde. Biten (Tamamlananlar) madde hiç beklemez. Yalnız needs_approval rozeti kaldırır;
// sırası kullanıcıda (your_turn) olan konuşma bekleme sayılmaz.
func WaitingFor(in WaitInput) Waiting {
	if in.Completed {
		return Waiting{}
	}
	for _, c := range in.Conversations {
		if c.State == domain.AgentNeedsApproval {
			return Waiting{Reason: ReasonApproval}
		}
	}
	if in.LastDeployOK != nil && !*in.LastDeployOK {
		return Waiting{Reason: ReasonDeployFailed}
	}
	if in.LastTestOK != nil && !*in.LastTestOK {
		return Waiting{Reason: ReasonTestFailed}
	}
	if in.Blocked {
		if reason := strings.TrimSpace(in.BlockedReason); reason != "" {
			return Waiting{Reason: reason}
		}
		return Waiting{Reason: ReasonBlocked}
	}
	if len(in.Conversations) == 0 {
		return Waiting{}
	}
	var latest time.Time
	for _, c := range in.Conversations {
		if c.LastEventAt.After(latest) {
			latest = c.LastEventAt
		}
	}
	if in.Now.Sub(latest) >= QuietAfter {
		return Waiting{Reason: ReasonQuiet, QuietSince: latest}
	}
	return Waiting{}
}

// Group tahtadaki bir grubun kimliği ve Türkçe başlığıdır.
type Group struct {
	ID    string
	Label string
}

// Groups tahtadaki grupların sırasıdır; "done" arayüzde varsayılan olarak kapalıdır.
var Groups = []Group{
	{"blocked", "Bloklu"},
	{"development", "Geliştirme · Code Review"},
	{"testing", "Testing"},
	{"uat", "UAT · Canlıda"},
	{"unknown", "Durum bilinmiyor"},
	{"todo", "Yapılacak"},
	{"done", "Tamamlananlar"},
}

// GroupOf bir tahta girdisinin grubunu söyler: biten madde bloklu olsa da Tamamlananlar'da kalır; diğerlerinde bloklu bayrağı faz grubunu ezer.
func GroupOf(e BoardEntry) string {
	switch {
	case e.Completed:
		return "done"
	case e.Blocked:
		return "blocked"
	}
	switch e.Phase {
	case PhaseDevelopment, PhaseReview:
		return "development"
	case PhaseTesting:
		return "testing"
	case PhaseUAT:
		return "uat"
	case PhaseUnknown:
		return "unknown"
	case PhaseLive:
		return "done"
	}
	return "todo"
}

// maxRollUpDepth üst zincirinin en çok kaç basamak yürüneceğidir (döngü ve aşırı derinlik koruması).
const maxRollUpDepth = 8

// RollUp tahta girdilerini üst maddenin altına toplar: üstü de tahtada olan ve kendisi kayıt maddesi (manual) olmayan madde kendi kartını açmaz,
// en üstteki tahta ataşının kartına çocuk olarak girer. top kart olacak girdilerdir (girdi sırası korunur); children kart anahtarı ->
// altına giren anahtarlar; target her girdinin anahtarı -> kart anahtarı (kart kendine eşlenir). Döngüler ve kendi üstü olan madde kendi kartında kalır.
func RollUp(entries []BoardEntry) (top []BoardEntry, children map[string][]string, target map[string]string) {
	byKey := make(map[string]BoardEntry, len(entries))
	for _, e := range entries {
		byKey[e.Item.Key] = e
	}
	target = make(map[string]string, len(entries))
	children = map[string][]string{}
	for _, e := range entries {
		cur := e.Item.Key
		seen := map[string]bool{cur: true}
		for depth := 0; depth < maxRollUpDepth; depth++ {
			entry := byKey[cur]
			parent := entry.Item.ParentKey
			if IsRecordItem(entry.Item) || parent == "" {
				break
			}
			if _, onBoard := byKey[parent]; !onBoard {
				break
			}
			if seen[parent] {
				cur = e.Item.Key // döngü: kendi kartında kal
				break
			}
			seen[parent] = true
			cur = parent
		}
		target[e.Item.Key] = cur
		if cur == e.Item.Key {
			top = append(top, e)
		} else {
			children[cur] = append(children[cur], e.Item.Key)
		}
	}
	return top, children, target
}

// PhaseSpan bir fazda geçirilen toplam süredir; Current şu an içinde bulunulan fazı işaretler.
type PhaseSpan struct {
	Phase   Phase
	Seconds int64
	Current bool
}

// PhaseDurations geçişlerden (eskiden yeniye) fazlarda geçen süreyi hesaplar: her geçiş hedef durumunun fazını başlatır ve sonraki geçişe
// ya da şimdiye kadar sürer; bir faza birden çok kez dönülürse süreler toplanır. İlk geçişten önceki süre bilinmediği için sayılmaz; hedefi
// bilinmeyen (boş) geçiş önceki fazı sürdürür. Sonuç faz sırasındadır ve yalnız geçilen fazları içerir. Maddenin güncel durumuyla aynı adı taşıyan
// son hedef için kategori ipucu kullanılır.
func PhaseDurations(status, category string, transitions []domain.WorkItemTransition, now time.Time) []PhaseSpan {
	return PhaseDurationsWith(defaultPhaseMap, status, category, transitions, now)
}

// PhaseDurationsWith PhaseDurations ile aynıdır; durum adlarını verilen eşlemeyle fazlara çevirir.
func PhaseDurationsWith(phases PhaseMap, status, category string, transitions []domain.WorkItemTransition, now time.Time) []PhaseSpan {
	totals := map[Phase]int64{}
	visited := map[Phase]bool{}
	var current Phase
	var phaseStart time.Time
	flush := func(end time.Time) {
		if current != "" && end.After(phaseStart) {
			totals[current] += int64(end.Sub(phaseStart).Seconds())
		}
	}
	for _, t := range transitions {
		if strings.TrimSpace(t.ToStatus) == "" {
			continue
		}
		hint := ""
		if strings.EqualFold(strings.TrimSpace(t.ToStatus), strings.TrimSpace(status)) {
			hint = category
		}
		next := phases.PhaseOf(t.ToStatus, hint)
		if next == PhaseUnknown || next == current { // tanınmayan hedef yeni faz başlatmaz
			continue
		}
		flush(t.At)
		current, phaseStart = next, t.At
		visited[next] = true
	}
	flush(now)
	var out []PhaseSpan
	for _, p := range Phases {
		if visited[p] {
			out = append(out, PhaseSpan{Phase: p, Seconds: totals[p], Current: p == current})
		}
	}
	return out
}
