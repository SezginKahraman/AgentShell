package domain

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Madde adımları: maddenin Jira fazından bağımsız, sıralı kendi planı ("SQL Request 1, sonra deployment, sonra SQL Request 2; deployment'tayız").

const (
	StepTodo    = "todo"
	StepCurrent = "current"
	StepDone    = "done"
	StepSkipped = "skipped"
	StepBlocked = "blocked"

	StepTitleMax = 120
	StepNoteMax  = 500
	StepsMax     = 20
)

// WorkItemStepStatuses geçerli adım durumlarıdır.
var WorkItemStepStatuses = []string{StepTodo, StepCurrent, StepDone, StepSkipped, StepBlocked}

// WorkItemStep maddenin bir adımıdır; Position 1'den başlar.
type WorkItemStep struct {
	ID       string     `json:"id"`
	Position int        `json:"position"`
	Title    string     `json:"title"`
	Status   string     `json:"status"`
	URL      string     `json:"url,omitempty"`
	Note     string     `json:"note,omitempty"`
	DoneAt   *time.Time `json:"done_at,omitempty"`
}

// WorkItemStepInput adım listesini yazan girdidir; ID boşsa adım başlığa göre var olanla eşlenir, eşleşmezse yeni kimlik alır. Boş durum todo sayılır.
type WorkItemStepInput struct {
	ID     string
	Title  string
	Status string
	URL    string
	Note   string
}

// WorkItemStepMove tek bir adımın durumunu değiştirir; adım ID ya da başlıkla (büyük küçük harf önemsiz) seçilir.
type WorkItemStepMove struct {
	ID     string
	Title  string
	Status string
}

var stepURLPattern = regexp.MustCompile(`^https?://`)

// NormalizeStepInput bir adım girdisini doğrular ve temizler.
func NormalizeStepInput(in WorkItemStepInput) (WorkItemStepInput, error) {
	in.ID, in.Title, in.URL, in.Note = strings.TrimSpace(in.ID), strings.TrimSpace(in.Title), strings.TrimSpace(in.URL), strings.TrimSpace(in.Note)
	if in.Title == "" || len([]rune(in.Title)) > StepTitleMax {
		return in, fmt.Errorf("%w: başlık boş olamaz ve en çok %d karakter olabilir", ErrWorkItemStep, StepTitleMax)
	}
	if in.Status == "" {
		in.Status = StepTodo
	}
	if !slices.Contains(WorkItemStepStatuses, in.Status) {
		return in, fmt.Errorf("%w: durum todo, current, done, skipped ya da blocked olmalı: %q", ErrWorkItemStep, in.Status)
	}
	if in.URL != "" && (!stepURLPattern.MatchString(in.URL) || len(in.URL) > 2000) {
		return in, fmt.Errorf("%w: adres http(s) olmalı", ErrWorkItemStep)
	}
	if len([]rune(in.Note)) > StepNoteMax {
		return in, fmt.Errorf("%w: not en çok %d karakter olabilir", ErrWorkItemStep, StepNoteMax)
	}
	return in, nil
}

// ErrWorkItemRefParent bağlı olunan link geçersizse (bulunamadı, kendisi, döngü, çok derin) döner; ErrWorkItemRef'e sarılır.
var ErrWorkItemRefParent = errors.New("geçersiz üst link")

// RefTreeDepthMax linkin ağaçtaki en büyük derinliğidir: doğrudan maddeye bağlı link 1, onun altındaki 2, onun altındaki 3.
const RefTreeDepthMax = 3

var jiraKeyInText = regexp.MustCompile(`\b[A-Z][A-Z0-9]+-\d+\b`)

// ResolveRefParent bir isteğin ham "parent" değerini linkler arasındaki bir ref_id'ye çözer: önce ref_id, sonra etiket, adres ve başlık (büyük küçük harf önemsiz),
// sonra jira türündeki bir linkin etiketinde ya da adresinde geçen Jira anahtarı. Aynı değer birden çok linke uyarsa belirsizdir (hata). self kendi ref_id'sidir.
func ResolveRefParent(raw, self string, refs []WorkItemRef) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", nil
	}
	for _, ref := range refs {
		if ref.RefID == value {
			if ref.RefID == self {
				return "", fmt.Errorf("%w: link kendisine bağlanamaz", ErrWorkItemRefParent)
			}
			return ref.RefID, nil
		}
	}
	lower := strings.ToLower(value)
	candidates := func(match func(WorkItemRef) bool) []string {
		var ids []string
		for _, ref := range refs {
			if ref.RefID != self && match(ref) {
				ids = append(ids, ref.RefID)
			}
		}
		return ids
	}
	for _, match := range []func(WorkItemRef) bool{
		func(r WorkItemRef) bool { return strings.ToLower(r.Label) == lower },
		func(r WorkItemRef) bool { return r.URL != "" && strings.ToLower(r.URL) == lower },
		func(r WorkItemRef) bool { return strings.ToLower(r.Title) == lower },
		func(r WorkItemRef) bool {
			return r.Kind == RefKindJira && (slices.Contains(jiraKeyInText.FindAllString(r.Label, -1), value) || slices.Contains(jiraKeyInText.FindAllString(r.URL, -1), value))
		},
	} {
		switch ids := candidates(match); len(ids) {
		case 0:
		case 1:
			return ids[0], nil
		default:
			return "", fmt.Errorf("%w: %q birden çok linke uyuyor, ref_id yaz", ErrWorkItemRefParent, value)
		}
	}
	return "", fmt.Errorf("%w: %q bu maddenin linkleri arasında yok", ErrWorkItemRefParent, value)
}

// ValidateRefTree linklerin Parent bağlarını doğrular: üst link aynı maddenin linki olmalı, döngü olmamalı ve derinlik RefTreeDepthMax'ı aşmamalı.
func ValidateRefTree(refs []WorkItemRef) error {
	byID := make(map[string]WorkItemRef, len(refs))
	for _, ref := range refs {
		byID[ref.RefID] = ref
	}
	for _, ref := range refs {
		seen := map[string]bool{ref.RefID: true}
		depth := 1
		for cur := ref; cur.Parent != ""; depth++ {
			parent, ok := byID[cur.Parent]
			if !ok {
				return fmt.Errorf("%w: %s için üst link bu maddede yok", ErrWorkItemRefParent, ref.RefID)
			}
			if seen[parent.RefID] {
				return fmt.Errorf("%w: döngü (%s)", ErrWorkItemRefParent, ref.RefID)
			}
			seen[parent.RefID] = true
			cur = parent
		}
		if depth > RefTreeDepthMax {
			return fmt.Errorf("%w: en çok %d düzey iç içe olabilir (%s %d. düzeyde)", ErrWorkItemRefParent, RefTreeDepthMax, ref.RefID, depth)
		}
	}
	return nil
}
