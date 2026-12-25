package workitems

import (
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

// Maddenin sırası kimde: kullanıcı, ajan, review, test, ürün (doğrulama), canlıya çıkış ya da başka bir ekip.
const (
	SideUser    = "user"
	SideAgent   = "agent"
	SideReview  = "review"
	SideTest    = "test"
	SideProduct = "product"
	SideRelease = "release"
	SideTeam    = "team"
)

// Holder açık bir maddenin kimde beklediğidir. Who ekran adı, Since beklemenin başladığı an (bilinmiyorsa sıfır), Why kısa sebeptir.
// Explicit değerin kayda açıkça yazıldığını söyler; değilse faz, blokaj ve MR'lardan türemiştir.
type Holder struct {
	Side     string    `json:"side"`
	Who      string    `json:"who"`
	Since    time.Time `json:"since,omitzero"`
	Why      string    `json:"why,omitempty"`
	Explicit bool      `json:"explicit,omitempty"`
}

var sideNames = map[string]string{SideUser: "Sende", SideAgent: "Ajanda", SideReview: "Review", SideTest: "Test ekibi", SideProduct: "Ürün", SideRelease: "Canlıya çıkış", SideTeam: "Başka ekip"}

// sideWords waiting_on alanına yazılan bilinen adlardır; başka her ad bir ekiptir.
var sideWords = map[string]string{
	"sen": SideUser, "kullanıcı": SideUser, "user": SideUser, "ajan": SideAgent, "agent": SideAgent, "review": SideReview, "code review": SideReview, "onay": SideReview,
	"test": SideTest, "test ekibi": SideTest, "qa": SideTest, "ürün": SideProduct, "ürün ekibi": SideProduct, "pm": SideProduct, "canlıya çıkış": SideRelease, "release": SideRelease,
}

func sideHolder(side string, since time.Time, why string) Holder {
	return Holder{Side: side, Who: sideNames[side], Since: since, Why: why}
}

// HolderOf maddenin kimde beklediğini söyler: önce kayda yazılan (waiting_on; Jira durumu ondan sonra değiştiyse eskimiştir ve sayılmaz), sonra blokaj, sonra faz ve açık MR. phase etkin fazdır.
func HolderOf(item domain.WorkItem, phase Phase, refs []domain.WorkItemRef) Holder {
	if on := strings.TrimSpace(item.WaitingOn); on != "" && !item.StatusChangedAt.After(item.WaitingSince) {
		holder := Holder{Side: SideTeam, Who: on, Since: item.WaitingSince, Explicit: true}
		if side, ok := sideWords[strings.ToLower(on)]; ok {
			holder.Side, holder.Who = side, sideNames[side]
		}
		return holder
	}
	changed := item.StatusChangedAt
	if item.Blocked || item.BlockedBy != "" {
		holder := sideHolder(SideTeam, changed, firstText(item.BlockedReason, item.BlockedBy))
		for _, ref := range refs {
			if ref.Relation == domain.RelationBlockedBy && ref.Owner != "" {
				holder.Who = ref.Owner
				if since, ok := ParseExplicitDate(ref.Since, time.Local); ok {
					holder.Since = since
				}
				break
			}
		}
		return holder
	}
	if strings.EqualFold(item.Status, "Waiting 4 Dependency") {
		return sideHolder(SideTeam, changed, item.Status)
	}
	switch phase {
	case PhaseTesting:
		return sideHolder(SideTest, changed, item.Status)
	case PhaseUAT:
		if strings.EqualFold(item.Status, "Ready for Deployment") {
			return sideHolder(SideRelease, changed, item.Status)
		}
		return sideHolder(SideProduct, changed, item.Status)
	case PhaseLive:
		return sideHolder(SideProduct, changed, "Canlıda, kapanış bekliyor")
	case PhaseReview:
		return sideHolder(SideReview, changed, item.Status)
	}
	for _, ref := range refs {
		if ref.Kind == domain.RefKindMR && MRStateOf(ref.Status) == MROpen {
			return sideHolder(SideReview, ref.AddedAt, refName(ref)+" açık")
		}
	}
	return sideHolder(SideAgent, changed, "")
}

func firstText(values ...string) string {
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

func refName(ref domain.WorkItemRef) string {
	return cutRunes(firstText(ref.Label, ref.Title, "MR"), 40)
}

func cutRunes(text string, limit int) string {
	if runes := []rune(text); len(runes) > limit {
		return string(runes[:limit-1]) + "…"
	}
	return text
}

// MRState bir MR linkinin serbest metin durumundan okunan hâlidir; anlaşılmıyorsa boştur.
type MRState string

const (
	MROpen   MRState = "open"
	MRMerged MRState = "merged"
	MRClosed MRState = "closed"
)

func MRStateOf(status string) MRState {
	s := strings.ToLower(strings.TrimSpace(status))
	switch {
	case strings.HasPrefix(s, "open"), strings.HasPrefix(s, "açık"):
		return MROpen
	case strings.HasPrefix(s, "merged"), strings.HasPrefix(s, "merge edildi"), strings.HasPrefix(s, "birleşti"):
		return MRMerged
	case strings.HasPrefix(s, "closed"), strings.HasPrefix(s, "kapa"):
		return MRClosed
	}
	return ""
}

// JiraGap maddenin gerçeği ile Jira durumunun nerede ayrıldığını tek cümleyle söyler; ayrılmıyorsa ya da durum bilinmiyorsa boştur. Yalnız kesin bilinenle
// konuşur: durumu yazılmamış bir MR varken "hepsi birleşti" demez, epikte MR'a bakmaz (kalan iş altındaki maddelerdedir).
func JiraGap(item domain.WorkItem, jira Phase, refs []domain.WorkItemRef) string {
	if item.Status == "" || jira == PhaseUnknown {
		return ""
	}
	merged, unknown := 0, 0
	open := ""
	for _, ref := range refs {
		if ref.Kind != domain.RefKindMR {
			continue
		}
		switch MRStateOf(ref.Status) {
		case MROpen:
			if open == "" {
				open = refName(ref)
			}
		case MRMerged:
			merged++
		case "":
			unknown++
		}
	}
	early := jira == PhaseTodo || jira == PhaseDevelopment || jira == PhaseReview
	switch {
	case jira == PhaseLive && open != "":
		return "Jira " + item.Status + " ama " + open + " hâlâ açık"
	case early && (item.LiveAtExplicit != "" || item.Phase == string(PhaseLive)):
		return "Canlıda ama Jira hâlâ " + item.Status
	case early && merged > 0 && open == "" && unknown == 0 && !strings.EqualFold(item.IssueType, "Epic"):
		return "MR'lar birleşmiş ama Jira hâlâ " + item.Status
	}
	return ""
}
