package domain

import (
	"cmp"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Akışın kipleri: off çalışmaz, shadow bakar ve not alır ama kimseye bir şey göndermez, live sonucu gönderir.
const (
	FlowOff    = "off"
	FlowShadow = "shadow"
	FlowLive   = "live"
)

// Sonucun gideceği yer: Meydan'da bir satır, bildirim (Meydan'a da yazılır), onay bekleyen Slack cevap kartı ya da işi yapan yeni bir sohbet.
const (
	FlowToLounge = "lounge"
	FlowToNotify = "notify"
	FlowToReply  = "reply"
	FlowToChat   = "chat"
)

const (
	FlowsMax           = 40
	flowStepsMax       = 12
	flowInstructionMax = 4000
	flowMinMinutes     = 3
	flowMaxMinutes     = 24 * 60
	flowTimesMax       = 12
	flowTrialItemsMax  = 10
)

// FlowCheckName takip saatinin adıdır: onu betik değil AgentShell çalıştırır, kipi ve zamanı yoktur.
const FlowCheckName = "takip"

// builtinFlowNames nöbetçilerin adlarıdır: henüz kaydolmamış bir nöbetçinin adını başka akış alamasın.
var builtinFlowNames = []string{"slack", "parny", "review", FlowCheckName}

var (
	// ErrFlow akış kaydının geçersiz olduğunu söyler.
	ErrFlow = errors.New("geçersiz akış")
	// ErrFlowChanged kullanıcı düzenlerken akışın başka yerden değiştiğini söyler.
	ErrFlowChanged = errors.New("akış bu arada başka yerden değişti")

	flowClock  = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)
	flowStepID = regexp.MustCompile(`^[a-z0-9-]{1,30}$`)
)

// FlowModel seçilebilen bir modeldir.
type FlowModel struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// FlowModels ucuzdan pahalıya sıralıdır. Kısa ad (haiku) da kabul edilir ve kimliğe çevrilir.
var FlowModels = []FlowModel{{"claude-haiku-5-5", "Haiku 5.5"}, {"claude-sonnet-5-6", "Sonnet 5.6"}, {"claude-opus-5-6", "Opus 5.6"}, {"claude-fable-5-2", "Fable 5.2"}}

// FlowEfforts düşünme düzeyleridir.
var FlowEfforts = []string{"low", "medium", "high", "xhigh", "max"}

// FlowModelID yazılan adı model kimliğine çevirir: haiku, "Haiku 5.5" ve claude-haiku-5-5 aynı modeldir.
func FlowModelID(raw string) (string, bool) {
	text := strings.ToLower(strings.TrimSpace(raw))
	for _, model := range FlowModels {
		name := strings.ToLower(model.Name)
		family, _, _ := strings.Cut(name, " ")
		if text == model.ID || text == name || text == family {
			return model.ID, true
		}
	}
	return "", false
}

// FlowStep akışın bir adımıdır: yalnız okuyan bir ajan. Her adım öncekinin sonucunu görür, son adımın sonucu geçerlidir.
type FlowStep struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Model string `json:"model"`
	// Effort düşünme düzeyidir.
	Effort string `json:"effort"`
	// Instruction adımın ne yapacağıdır; yerleşik adımda kendi görevine eklenen nottur.
	Instruction string `json:"instruction,omitempty"`
	// Fixed adımı betik koyar: silinemez ve yeri değişmez. Open ise arkasına adım eklenebilir.
	Fixed bool `json:"fixed,omitempty"`
	Open  bool `json:"open,omitempty"`
}

// FlowTrialItem denemenin bulduğu bir şey ve canlı olsaydı gönderilecek olandır.
type FlowTrialItem struct {
	Title string `json:"title"`
	Text  string `json:"text,omitempty"`
	URL   string `json:"url,omitempty"`
	// Send son adımın "gönderilsin" deyip demediği, Why sebebidir.
	Send bool   `json:"send"`
	Why  string `json:"why,omitempty"`
}

// FlowTrial bir denemenin sonucudur. RequestedAt doluyken ve At boşken deneme sürüyordur.
type FlowTrial struct {
	RequestedAt time.Time       `json:"requested_at"`
	At          *time.Time      `json:"at,omitempty"`
	Items       []FlowTrialItem `json:"items,omitempty"`
	Error       string          `json:"error,omitempty"`
}

// Flow bir nöbetçinin ya da kullanıcının kurduğu akışın tanımıdır. Çalıştıran betiktir (skills/nobet); AgentShell tanımı saklar.
type Flow struct {
	Name  string `json:"name"`
	Title string `json:"title"`
	// Builtin adımlarını kendi betiği koyan nöbetçidir; çıktısı da o betiktedir. Mode'u off ya da boştur, EveryMinutes betiğin kendi aralığının yerine geçer.
	Builtin bool `json:"builtin,omitempty"`
	// When ve Result yerleşik nöbetçinin ne zaman baktığını ve sonucun nereye gittiğini anlatan kısa metinlerdir; betik bildirir.
	When   string `json:"when,omitempty"`
	Result string `json:"result,omitempty"`
	Mode   string `json:"mode,omitempty"`
	// EveryMinutes kaç dakikada bir bakılacağı, At günün hangi saatlerinde bakılacağıdır; biri verilir. Aralıklı akış bir şeyi bir kez bildirir, saatli akış her seferinde.
	EveryMinutes int      `json:"every_minutes,omitempty"`
	At           []string `json:"at,omitempty"`
	// Weekdays yalnız hafta içi çalıştırır. From ve To aralıklı akışın çalıştığı saatlerdir; boşsa bütün gün.
	Weekdays bool   `json:"weekdays,omitempty"`
	From     string `json:"from,omitempty"`
	To       string `json:"to,omitempty"`
	// Private kullanıcının özel Slack yazışmalarını da okutur; yalnız kullanıcı panelden açar. Yerleşik nöbetçide betik bildirir.
	Private bool   `json:"private,omitempty"`
	Output  string `json:"output,omitempty"`
	// Chat sonucu işe çeviren sohbettir (output=chat).
	Chat      *FlowChat  `json:"chat,omitempty"`
	Steps     []FlowStep `json:"steps"`
	UpdatedAt time.Time  `json:"updated_at"`
	// UpdatedBy son değiştirendir: user ya da agent.
	UpdatedBy string     `json:"updated_by,omitempty"`
	Trial     *FlowTrial `json:"trial,omitempty"`
	// Proposal ajanın istediği, kullanıcının onayını bekleyen değişikliktir.
	Proposal *FlowProposal `json:"proposal,omitempty"`
}

// FlowChat her sonuç için açılan sohbettir. Adımların tersine her aracı kullanabilir; değiştiren adımlarda izni kullanıcıya sorar.
type FlowChat struct {
	// Task sohbete verilen iştir, Folder çalışacağı klasör.
	Task   string `json:"task"`
	Folder string `json:"folder"`
	Model  string `json:"model,omitempty"`
}

// FlowProposal özel yazışma okuyan akışın görevinde bir ajanın istediği değişikliktir: kullanıcı panelde uygulamadan geçerli olmaz.
type FlowProposal struct {
	At     time.Time  `json:"at"`
	Title  string     `json:"title"`
	Output string     `json:"output,omitempty"`
	Chat   *FlowChat  `json:"chat,omitempty"`
	Steps  []FlowStep `json:"steps"`
}

// SameTask iki kaydın ajanlara aynı işi yaptırıp yaptırmadığıdır; model, düşünme düzeyi, zaman ve kip görevi değiştirmez.
func (f Flow) SameTask(other Flow) bool {
	sameChat := f.Chat == other.Chat || (f.Chat != nil && other.Chat != nil && f.Chat.Task == other.Chat.Task && f.Chat.Folder == other.Chat.Folder)
	return f.Title == other.Title && f.Output == other.Output && sameChat && slices.EqualFunc(f.Steps, other.Steps, func(a, b FlowStep) bool {
		return a.ID == b.ID && a.Title == b.Title && a.Instruction == b.Instruction
	})
}

// FlowPatch akıştaki değişikliktir: verilmeyen alan olduğu gibi kalır.
type FlowPatch struct {
	Title        *string     `json:"title"`
	Mode         *string     `json:"mode"`
	EveryMinutes *int        `json:"every_minutes"`
	At           *[]string   `json:"at"`
	Weekdays     *bool       `json:"weekdays"`
	From         *string     `json:"from"`
	To           *string     `json:"to"`
	Private      *bool       `json:"private"`
	Output       *string     `json:"output"`
	Chat         *FlowChat   `json:"chat"`
	Steps        *[]FlowStep `json:"steps"`
	// Seen düzenleyenin gördüğü kaydın updated_at değeridir; kayıt o arada değiştiyse yazılmaz.
	Seen *time.Time `json:"seen"`
}

// ValidFlowName adın adreste ve dosya adında kullanılabildiğini söyler.
func ValidFlowName(name string) bool { return watcherName.MatchString(name) }

// FlowError kullanıcının okuyacağı sebeptir; errors.Is ile ErrFlow sayılır.
type FlowError string

func (e FlowError) Error() string        { return string(e) }
func (e FlowError) Is(target error) bool { return target == ErrFlow }

func flowError(format string, args ...any) error { return FlowError(fmt.Sprintf(format, args...)) }

// Apply değişikliği işler ve sonucu denetler. Yerleşik akışta yalnız adımlar, kip ve aralık değişir.
func (f Flow) Apply(p FlowPatch) (Flow, error) {
	if f.Builtin {
		if p.Title != nil || p.At != nil || p.Weekdays != nil || p.From != nil || p.To != nil || p.Private != nil || p.Output != nil || p.Chat != nil {
			return f, flowError("%s yerleşik bir nöbetçi: adımları (steps), kipi (mode: off ya da live) ve aralığı (every_minutes) değişir", f.Title)
		}
		if p.Mode != nil || p.EveryMinutes != nil {
			mode, every := f.Mode, f.EveryMinutes
			set(&mode, p.Mode)
			set(&every, p.EveryMinutes)
			switch {
			case f.Name == FlowCheckName:
				return f, flowError("%s kendi zamanında çalışır, yalnız adımları (steps) değişir", f.Title)
			case !slices.Contains([]string{"", FlowOff, FlowLive}, mode):
				return f, flowError("yerleşik nöbetçinin kipi off ya da live olabilir")
			case every != 0 && (every < flowMinMinutes || every > flowMaxMinutes):
				return f, flowError("every_minutes %d ile %d arasında olmalı, 0 nöbetçinin kendi aralığıdır", flowMinMinutes, flowMaxMinutes)
			}
			f.Mode, f.EveryMinutes = strings.TrimPrefix(mode, FlowLive), every
			if p.Steps == nil {
				return f, nil
			}
		}
		if p.Steps == nil {
			return f, flowError("steps, mode ya da every_minutes gerekli")
		}
		steps, err := normalizeFlowSteps(*p.Steps, f.Steps)
		if err != nil {
			return f, err
		}
		last := -1
		for _, step := range steps {
			if i := slices.IndexFunc(f.Steps, func(b FlowStep) bool { return b.Fixed && b.ID == step.ID }); i >= 0 {
				if i < last {
					return f, flowError("yerleşik adımların sırası değişmez")
				}
				last = i
			}
		}
		f.Steps, err = arrangeFlowSteps(f.Steps, steps)
		return f, err
	}
	set(&f.Title, p.Title)
	set(&f.Mode, p.Mode)
	set(&f.EveryMinutes, p.EveryMinutes)
	set(&f.At, p.At)
	// Yalnız biri verildiyse ötekinin yerine geçer.
	if p.EveryMinutes != nil && *p.EveryMinutes > 0 && p.At == nil {
		f.At = nil
	}
	if p.At != nil && len(*p.At) > 0 && p.EveryMinutes == nil {
		f.EveryMinutes = 0
	}
	set(&f.Weekdays, p.Weekdays)
	set(&f.From, p.From)
	set(&f.To, p.To)
	set(&f.Private, p.Private)
	set(&f.Output, p.Output)
	if p.Chat != nil {
		chat := *p.Chat
		f.Chat = &chat
	}
	if p.Steps != nil {
		steps, err := normalizeFlowSteps(*p.Steps, nil)
		if err != nil {
			return f, err
		}
		f.Steps = steps
	}
	return f.normalize()
}

func set[T any](target *T, value *T) {
	if value != nil {
		*target = *value
	}
}

func (f Flow) normalize() (Flow, error) {
	f.Title = shorten(f.Title, 40)
	f.Mode, f.Output = cmp.Or(f.Mode, FlowShadow), cmp.Or(f.Output, FlowToLounge)
	f.At = slices.Compact(slices.Sorted(slices.Values(f.At)))
	switch {
	case !ValidFlowName(f.Name):
		return f, flowError("ad yalnız a-z, 0-9 ve - içerebilir, en çok 30 karakter")
	case slices.Contains(builtinFlowNames, f.Name):
		return f, flowError("%s bir nöbetçinin adı, başka ad seç", f.Name)
	case f.Title == "":
		return f, flowError("title gerekli")
	case !slices.Contains([]string{FlowOff, FlowShadow, FlowLive}, f.Mode):
		return f, flowError("mode off, shadow ya da live olmalı")
	case !slices.Contains([]string{FlowToLounge, FlowToNotify, FlowToReply, FlowToChat}, f.Output):
		return f, flowError("output lounge, notify, reply ya da chat olmalı")
	case (f.EveryMinutes == 0) == (len(f.At) == 0):
		return f, flowError("every_minutes ya da at, ikisinden biri verilmeli")
	case f.EveryMinutes != 0 && (f.EveryMinutes < flowMinMinutes || f.EveryMinutes > flowMaxMinutes):
		return f, flowError("every_minutes %d ile %d arasında olmalı", flowMinMinutes, flowMaxMinutes)
	case len(f.At) > flowTimesMax:
		return f, flowError("en çok %d saat verilebilir", flowTimesMax)
	case (f.From == "") != (f.To == ""):
		return f, flowError("from ve to birlikte verilir")
	case f.From != "" && (len(f.At) > 0 || f.From >= f.To):
		return f, flowError("from ve to yalnız every_minutes ile kullanılır ve from to'dan önce olmalı")
	case len(f.Steps) == 0:
		return f, flowError("en az bir adım gerekli: ilk adım bakar ve bulduklarını listeler")
	case f.Output == FlowToReply && len(f.Steps) < 2:
		return f, flowError("Slack cevabı için en az iki adım gerekli: ilki mesajı bulur, sonraki cevabı yazar")
	}
	if err := f.checkChat(); err != nil {
		return f, err
	}
	for _, at := range slices.Concat(f.At, []string{f.From, f.To}) {
		if at != "" && !flowClock.MatchString(at) {
			return f, flowError("saat 09:30 biçiminde olmalı: %s", shorten(at, 20))
		}
	}
	return f, nil
}

func (f *Flow) checkChat() error {
	if f.Output != FlowToChat {
		f.Chat = nil
		return nil
	}
	if f.Chat == nil {
		return flowError("output=chat için chat gerekli: task (sohbetin yapacağı iş) ve folder (çalışacağı klasör)")
	}
	chat := FlowChat{Task: strings.TrimSpace(f.Chat.Task), Folder: strings.TrimSpace(f.Chat.Folder)}
	switch {
	case chat.Task == "":
		return flowError("chat.task boş: sohbetin ne yapacağını yaz")
	case utf8.RuneCountInString(chat.Task) > flowInstructionMax:
		return flowError("chat.task en çok %d karakter olabilir", flowInstructionMax)
	case !filepath.IsAbs(chat.Folder):
		return flowError("chat.folder mutlak bir yol olmalı, ör. /Users/ad/projects")
	}
	if f.Chat.Model != "" {
		model, known := FlowModelID(f.Chat.Model)
		if !known {
			return flowError("chat.model haiku, sonnet, opus ya da fable olmalı")
		}
		chat.Model = model
	}
	f.Chat = &chat
	return nil
}

// normalizeFlowSteps adımları denetler, boş kimlikleri doldurur. base yerleşik akışın kendi adımlarıdır: onların görevi betikte yazılıdır, yönerge istenmez.
func normalizeFlowSteps(steps, base []FlowStep) ([]FlowStep, error) {
	if len(steps) > flowStepsMax {
		return nil, flowError("en çok %d adım olabilir", flowStepsMax)
	}
	used := map[string]bool{}
	for _, step := range steps {
		if step.ID != "" && (!flowStepID.MatchString(step.ID) || used[step.ID]) {
			return nil, flowError("adım kimliği geçersiz ya da iki kez yazılmış: %s", shorten(step.ID, 40))
		}
		used[step.ID] = true
	}
	out := make([]FlowStep, 0, len(steps))
	next := 1
	for i, step := range steps {
		fixed := slices.IndexFunc(base, func(b FlowStep) bool { return b.Fixed && b.ID == step.ID })
		if fixed >= 0 {
			step.Title = base[fixed].Title
			step.Model, step.Effort = cmp.Or(step.Model, base[fixed].Model), cmp.Or(step.Effort, base[fixed].Effort)
		}
		step.Title, step.Instruction = shorten(step.Title, 60), strings.TrimSpace(step.Instruction)
		model, known := FlowModelID(step.Model)
		step.Effort = cmp.Or(step.Effort, "medium")
		switch {
		case step.Title == "":
			return nil, flowError("%d. adımın başlığı (title) boş", i+1)
		case !known:
			return nil, flowError("%s: model haiku, sonnet, opus ya da fable olmalı", step.Title)
		case !slices.Contains(FlowEfforts, step.Effort):
			return nil, flowError("%s: effort %s olabilir", step.Title, strings.Join(FlowEfforts, ", "))
		case fixed < 0 && step.Instruction == "":
			return nil, flowError("%s: ne yapacağı (instruction) boş", step.Title)
		case utf8.RuneCountInString(step.Instruction) > flowInstructionMax:
			return nil, flowError("%s: instruction en çok %d karakter olabilir", step.Title, flowInstructionMax)
		}
		step.Model, step.Fixed, step.Open = model, false, false
		for step.ID == "" {
			if id := fmt.Sprintf("adim-%d", next); !used[id] {
				step.ID, used[id] = id, true
			}
			next++
		}
		out = append(out, step)
	}
	return out, nil
}

// arrangeFlowSteps yerleşik adımların kayıtlı ayarını ve kullanıcının araya eklediği adımları betiğin koyduğu sıraya oturtur.
func arrangeFlowSteps(base, steps []FlowStep) ([]FlowStep, error) {
	at := ""
	added := map[string][]FlowStep{}
	saved := map[string]FlowStep{}
	fixed := func(id string) int {
		return slices.IndexFunc(base, func(b FlowStep) bool { return b.Fixed && b.ID == id })
	}
	for _, step := range steps {
		if fixed(step.ID) >= 0 {
			at = step.ID
			saved[at] = step
			continue
		}
		if i := fixed(at); i < 0 || !base[i].Open {
			return nil, flowError("%s buraya eklenemez; eklenebilen yerler: %s", step.Title, strings.Join(openFlowSteps(base), ", "))
		}
		added[at] = append(added[at], step)
	}
	var out []FlowStep
	for _, own := range base {
		if !own.Fixed {
			continue
		}
		if step, ok := saved[own.ID]; ok {
			own.Model, own.Effort, own.Instruction = cmp.Or(step.Model, own.Model), cmp.Or(step.Effort, own.Effort), step.Instruction
		}
		out = append(append(out, own), added[own.ID]...)
	}
	return out, nil
}

func openFlowSteps(base []FlowStep) []string {
	var out []string
	for _, step := range base {
		if step.Open {
			out = append(out, step.Title+" ("+step.ID+") adımından sonra")
		}
	}
	return out
}

// ChangedSteps saklanacak ayardır: varsayılanla aynı kalan model ve düzey yazılmaz, betiğin varsayılanı değişince yenisi geçerli olur.
func (f Flow) ChangedSteps(steps []FlowStep) []FlowStep {
	out := slices.Clone(steps)
	for i := range out {
		if at := slices.IndexFunc(f.Steps, func(b FlowStep) bool { return b.Fixed && b.ID == out[i].ID }); at >= 0 {
			if out[i].Model == f.Steps[at].Model {
				out[i].Model = ""
			}
			if out[i].Effort == f.Steps[at].Effort {
				out[i].Effort = ""
			}
		}
	}
	return out
}

// WithSavedSteps betiğin bildirdiği adımlara kayıtlı ayarı uygular. Betikten kalkmış bir adımın arkasındaki ekler düşer; geri kalan ayar korunur.
func (f Flow) WithSavedSteps(saved []FlowStep) Flow {
	kept, open := []FlowStep{}, false
	for _, step := range saved {
		i := slices.IndexFunc(f.Steps, func(b FlowStep) bool { return b.ID == step.ID })
		if i >= 0 {
			open = f.Steps[i].Open
		} else if step.Fixed || !open {
			open = open && !step.Fixed
			continue
		}
		kept = append(kept, step)
	}
	if steps, err := arrangeFlowSteps(f.Steps, kept); err == nil {
		f.Steps = steps
	}
	return f
}

// NewBuiltinFlow betiğin bildirdiği nöbetçidir: adı, başlığı, adımları ve isteğe bağlı When, Result, Private.
func NewBuiltinFlow(f Flow) (Flow, error) {
	name, steps := f.Name, f.Steps
	f = Flow{Name: name, Title: shorten(f.Title, 40), When: shorten(f.When, 80), Result: shorten(f.Result, 80), Private: f.Private, Builtin: true}
	if !ValidFlowName(name) || f.Title == "" || len(steps) == 0 {
		return f, flowError("yerleşik akışın adı, başlığı ve adımları gerekli")
	}
	open := map[string]bool{}
	base := slices.Clone(steps)
	for i := range base {
		open[base[i].ID] = base[i].Open
		base[i].Fixed = true
	}
	out, err := normalizeFlowSteps(steps, base)
	for i := range out {
		out[i].Fixed, out[i].Open = true, open[out[i].ID]
	}
	f.Steps = out
	return f, err
}

// NormalizeFlowTrial denemenin sonucunu kısaltır.
func NormalizeFlowTrial(t FlowTrial) FlowTrial {
	t.Error = shorten(t.Error, 500)
	t.Items = slices.Clone(t.Items[:min(len(t.Items), flowTrialItemsMax)])
	for i := range t.Items {
		item := &t.Items[i]
		item.Title, item.Text, item.Why = shorten(item.Title, 200), cut(strings.TrimSpace(item.Text), 4000), shorten(item.Why, 400)
		if !httpsLink(item.URL) {
			item.URL = ""
		}
	}
	return t
}
