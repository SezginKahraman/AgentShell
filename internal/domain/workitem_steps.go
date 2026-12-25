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
	// Ref adımın bağlı olduğu linkin ref_id'sidir (aynı madde): linkin düğümünde adımın durumu ve numarası görünür.
	Ref string `json:"ref,omitempty"`
}

// WorkItemStepInput adım listesini yazan girdidir; ID boşsa adım başlığa göre var olanla eşlenir, eşleşmezse yeni kimlik alır. Boş durum todo sayılır.
type WorkItemStepInput struct {
	ID     string
	Title  string
	Status string
	URL    string
	Note   string
	// Ref adımı bir linke bağlar (ref_id, etiket, adres ya da Jira anahtarı; sunucu çözer); "none" bağı kaldırır, boş değer mevcut bağı korur.
	Ref string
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
	in.ID, in.Title, in.URL, in.Note, in.Ref = strings.TrimSpace(in.ID), strings.TrimSpace(in.Title), strings.TrimSpace(in.URL), strings.TrimSpace(in.Note), strings.TrimSpace(in.Ref)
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
var jiraBrowseKeyPattern = regexp.MustCompile(`/browse/([A-Z][A-Z0-9]+-\d+)(?:[/?#]|$)`)

// WorkItemKeyIn metindeki ilk madde anahtarıdır, yoksa boş.
func WorkItemKeyIn(text string) string { return jiraKeyInText.FindString(text) }

// JiraBrowseKey bir Jira adresinden (…/browse/DEV-1) anahtarı çıkarır; Jira adresi değilse boş döner.
func JiraBrowseKey(url string) string {
	if m := jiraBrowseKeyPattern.FindStringSubmatch(url); m != nil {
		return m[1]
	}
	return ""
}

// ResolveRefParent bir isteğin ham "parent" değerini linkler arasındaki bir ref_id'ye çözer: önce ref_id, sonra etiket, adres ve başlık (büyük küçük harf önemsiz),
// sonra jira türündeki bir linkin etiketinde ya da adresinde geçen Jira anahtarı. Aynı değer birden çok linke uyarsa belirsizdir (hata). self kendi ref_id'sidir.
func ResolveRefParent(raw, self string, refs []WorkItemRef) (string, error) {
	return resolveRefTarget(raw, self, refs, ErrWorkItemRefParent, "üst link")
}

// ResolveRefDependency bir bağımlılığın ham değerini aynı kurallarla (ref_id, etiket, adres, başlık, Jira anahtarı) maddenin bir linkine çözer; hata ErrWorkItemRefDependency'dir.
func ResolveRefDependency(raw, self string, refs []WorkItemRef) (string, error) {
	return resolveRefTarget(raw, self, refs, ErrWorkItemRefDependency, "bağımlılık")
}

// ResolveStepRef bir adımın ham "ref" değerini aynı kurallarla maddenin bir linkine çözer; hata ErrWorkItemStep'tir.
func ResolveStepRef(raw string, refs []WorkItemRef) (string, error) {
	return resolveRefTarget(raw, "", refs, ErrWorkItemStep, "adımın linki")
}

func resolveRefTarget(raw, self string, refs []WorkItemRef, sentinel error, what string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", nil
	}
	for _, ref := range refs {
		if ref.RefID == value {
			if ref.RefID == self {
				return "", fmt.Errorf("%w: link kendisine bağlanamaz (%s)", sentinel, what)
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
		// Adresteki Jira anahtarı (/browse/DEV-1): link türü ne olursa olsun (türsüz yazılmış linkte de) bulunur.
		func(r WorkItemRef) bool { return JiraBrowseKey(r.URL) == value },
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
			return "", fmt.Errorf("%w: %q birden çok linke uyuyor, ref_id yaz (%s)", sentinel, value, what)
		}
	}
	return "", fmt.Errorf("%w: %q bu maddenin linkleri arasında yok (%s)", sentinel, value, what)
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

// Link stili: tür rozeti, renk ve simge. Renk ve simge sabit listelerdendir; hex ya da serbest ad yoktur.
var (
	// RefColors link renklerinin sabit palet adlarıdır (web/src/palette.tsx ile aynı).
	RefColors = []string{"blue", "green", "orange", "purple", "red", "grey", "teal", "amber", "pink", "indigo"}
	// RefIcons link simgelerinin sabit adlarıdır.
	RefIcons = []string{"db", "rocket", "test", "bug", "doc", "link", "flag", "lock", "clock"}
)

// RefTypeMax link türü rozetinin en çok karakteridir.
const RefTypeMax = 40

// RefStyleClear yazımda tür, renk ya da simgeyi kaldıran özel değerdir ("none").
const RefStyleClear = "none"

// ValidateRefStyle tür uzunluğunu, renk ve simge adlarını denetler ("none" kaldırmak için geçerlidir); hata Türkçedir ve izin verilen adları sayar.
func ValidateRefStyle(typ, color, icon string) error {
	if len([]rune(typ)) > RefTypeMax {
		return fmt.Errorf("type en çok %d karakter olabilir", RefTypeMax)
	}
	if color != "" && color != RefStyleClear && !slices.Contains(RefColors, color) {
		return fmt.Errorf("color %q geçersiz: %s adlarından biri olmalı (hex yok)", color, strings.Join(RefColors, ", "))
	}
	if icon != "" && icon != RefStyleClear && !slices.Contains(RefIcons, icon) {
		return fmt.Errorf("icon %q geçersiz: %s adlarından biri olmalı", icon, strings.Join(RefIcons, ", "))
	}
	return nil
}

// ErrWorkItemRefDependency geçersiz bağımlılık (bulunamadı, kendisi, döngü) hatasıdır; ErrWorkItemRef'e sarılır.
var ErrWorkItemRefDependency = errors.New("geçersiz bağımlılık")

// ValidateRefDeps linklerin DependsOn bağlarını doğrular: hedef aynı maddenin linki olmalı, link kendine bağlanamaz ve döngü olmamalı.
func ValidateRefDeps(refs []WorkItemRef) error {
	byID := make(map[string]WorkItemRef, len(refs))
	for _, ref := range refs {
		byID[ref.RefID] = ref
	}
	const (
		white = iota
		grey
		black
	)
	state := map[string]int{}
	var visit func(id string) error
	visit = func(id string) error {
		switch state[id] {
		case grey:
			return fmt.Errorf("%w: döngü (%s)", ErrWorkItemRefDependency, id)
		case black:
			return nil
		}
		state[id] = grey
		for _, dep := range byID[id].DependsOn {
			if dep == id {
				return fmt.Errorf("%w: link kendisine bağlanamaz (%s)", ErrWorkItemRefDependency, id)
			}
			if _, ok := byID[dep]; !ok {
				return fmt.Errorf("%w: %s için hedef bu maddede yok", ErrWorkItemRefDependency, id)
			}
			if err := visit(dep); err != nil {
				return err
			}
		}
		state[id] = black
		return nil
	}
	for _, ref := range refs {
		if err := visit(ref.RefID); err != nil {
			return err
		}
	}
	return nil
}
