package domain

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func ptr[T any](v T) *T { return &v }

func slackFlow(t *testing.T) Flow {
	t.Helper()
	f, err := NewBuiltinFlow(Flow{Name: "slack", Title: "Slack", Private: true, Steps: []FlowStep{
		{ID: "look", Title: "Mesajlara bakar", Model: "haiku", Effort: "low"},
		{ID: "draft", Title: "Taslağı yazar", Model: "opus", Effort: "high", Open: true},
		{ID: "news", Title: "Haber yeni mi", Model: "sonnet", Effort: "low"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func stepIDs(f Flow) string {
	var ids []string
	for _, step := range f.Steps {
		ids = append(ids, step.ID)
	}
	return strings.Join(ids, " ")
}

func TestModelNamesMeanTheSameModel(t *testing.T) {
	for _, raw := range []string{"sonnet", "Sonnet 5.6", "claude-sonnet-5-6", " SONNET "} {
		if id, ok := FlowModelID(raw); !ok || id != "claude-sonnet-5-6" {
			t.Errorf("%q = %q %v", raw, id, ok)
		}
	}
	if _, ok := FlowModelID("gpt"); ok {
		t.Error("bilinmeyen model kabul edildi")
	}
}

func TestBuiltinFlowKeepsItsOwnSteps(t *testing.T) {
	f := slackFlow(t)
	check := FlowStep{Title: "Kontrol", Model: "sonnet", Effort: "medium", Instruction: "Denetle."}
	// Yazılmayan yerleşik adım silinmiş olmaz, eklenen adım arkasına konduğu adımda kalır.
	next, err := f.Apply(FlowPatch{Steps: &[]FlowStep{{ID: "draft", Model: "haiku"}, check}})
	if err != nil {
		t.Fatal(err)
	}
	if got := stepIDs(next); got != "look draft adim-1 news" {
		t.Fatalf("adımlar = %s", got)
	}
	if draft := next.Steps[1]; draft.Model != "claude-haiku-5-5" || draft.Effort != "high" || draft.Title != "Taslağı yazar" || !draft.Fixed || !draft.Open {
		t.Fatalf("taslak = %+v", draft)
	}
	if next.Steps[2].Fixed {
		t.Fatal("eklenen adım yerleşik sayıldı")
	}
	for name, steps := range map[string][]FlowStep{
		"kapalı yere ekleme": {{ID: "look"}, check},
		"başa ekleme":        {check, {ID: "look"}},
		"sıra değişikliği":   {{ID: "news"}, {ID: "draft"}},
		"yönergesiz ek":      {{ID: "draft"}, {Title: "Kontrol", Model: "sonnet"}},
		"bilinmeyen model":   {{ID: "draft", Model: "gpt"}},
		"iki kez aynı adım":  {{ID: "draft"}, {ID: "draft"}},
	} {
		if _, err := f.Apply(FlowPatch{Steps: &steps}); !errors.Is(err, ErrFlow) {
			t.Errorf("%s kabul edildi: %v", name, err)
		}
	}
	if _, err := f.Apply(FlowPatch{Output: ptr(FlowToNotify), Steps: &[]FlowStep{}}); !errors.Is(err, ErrFlow) {
		t.Error("yerleşik akışın çıktısı değişti")
	}
}

func TestSavedStepsSurviveAChangedScript(t *testing.T) {
	f := slackFlow(t)
	saved := []FlowStep{{ID: "look", Fixed: true, Model: "claude-sonnet-5-6", Effort: "low"}, {ID: "gone", Fixed: true, Title: "Kalkan", Model: "claude-opus-5-6"},
		{ID: "a", Title: "Kalkanın eki", Model: "claude-haiku-5-5", Instruction: "x"}, {ID: "draft", Fixed: true, Model: "claude-haiku-5-5", Effort: "low"},
		{ID: "b", Title: "Kontrol", Model: "claude-sonnet-5-6", Effort: "low", Instruction: "x"}}
	got := f.WithSavedSteps(saved)
	if ids := stepIDs(got); ids != "look draft b news" {
		t.Fatalf("adımlar = %s", ids)
	}
	if got.Steps[0].Model != "claude-sonnet-5-6" || got.Steps[1].Model != "claude-haiku-5-5" || got.Steps[3].Model != "claude-sonnet-5-6" {
		t.Fatalf("modeller = %+v", got.Steps)
	}
}

func TestOwnFlowIsCheckedAndStartsInShadow(t *testing.T) {
	steps := []FlowStep{{Title: "Bak", Model: "haiku", Instruction: "MR'lara bak"}, {Title: "Yaz", Model: "sonnet", Instruction: "Özetle"}}
	base := Flow{Name: "mr-ozeti"}
	good := FlowPatch{Title: ptr("MR özeti"), EveryMinutes: ptr(30), Steps: &steps}
	f, err := base.Apply(good)
	if err != nil {
		t.Fatal(err)
	}
	if f.Mode != FlowShadow || f.Output != FlowToLounge || stepIDs(f) != "adim-1 adim-2" || f.Steps[0].Effort != "medium" {
		t.Fatalf("akış = %+v", f)
	}
	// Saat vermek aralığın yerine geçer.
	timed, err := f.Apply(FlowPatch{At: &[]string{"17:30", "09:00", "09:00"}})
	if err != nil || timed.EveryMinutes != 0 || !slices.Equal(timed.At, []string{"09:00", "17:30"}) {
		t.Fatalf("saatli = %+v %v", timed, err)
	}
	for name, patch := range map[string]FlowPatch{
		"iki zaman birden": {EveryMinutes: ptr(10), At: &[]string{"09:00"}},
		"zamansız":         {EveryMinutes: ptr(0)},
		"çok sık":          {EveryMinutes: ptr(1)},
		"bozuk saat":       {At: &[]string{"9:00"}},
		"tek uçlu aralık":  {From: ptr("09:00")},
		"ters aralık":      {From: ptr("18:00"), To: ptr("09:00")},
		"tek adımla cevap": {Output: ptr(FlowToReply), Steps: &[]FlowStep{steps[0]}},
		"adımsız":          {Steps: &[]FlowStep{}},
		"bilinmeyen çıktı": {Output: ptr("slack")},
		"bilinmeyen kip":   {Mode: ptr("açık")},
		"başlıksız":        {Title: ptr(" ")},
	} {
		if _, err := f.Apply(patch); !errors.Is(err, ErrFlow) {
			t.Errorf("%s kabul edildi: %v", name, err)
		}
	}
}

func TestAReorderedScriptAndNewDefaultsKeepTheUsersChoice(t *testing.T) {
	f := slackFlow(t)
	next, err := f.Apply(FlowPatch{Steps: &[]FlowStep{{ID: "look", Model: "sonnet"}, {ID: "news", Model: "haiku"}}})
	if err != nil {
		t.Fatal(err)
	}
	saved := f.ChangedSteps(next.Steps)
	slices.Reverse(f.Steps)
	f.Steps[1].Model = "claude-fable-5-2" // betik taslağın varsayılanını değiştirdi
	got := f.WithSavedSteps(saved)
	if stepIDs(got) != "news draft look" || got.Steps[0].Model != "claude-haiku-5-5" || got.Steps[1].Model != "claude-fable-5-2" || got.Steps[2].Model != "claude-sonnet-5-6" {
		t.Fatalf("adımlar = %+v", got.Steps)
	}
}

func TestAFlowThatOpensAChatNeedsATaskAndAFolder(t *testing.T) {
	title, minutes, output := "Düzelt", 30, FlowToChat
	patch := FlowPatch{Title: &title, EveryMinutes: &minutes, Output: &output, Steps: &[]FlowStep{{Title: "Bak", Model: "haiku", Instruction: "bak"}}}
	for name, chat := range map[string]*FlowChat{"yok": nil, "iş boş": {Folder: "/tmp"}, "klasör göreli": {Task: "düzelt", Folder: "projects"}, "model": {Task: "düzelt", Folder: "/tmp", Model: "gpt"}} {
		patch.Chat = chat
		if _, err := (Flow{Name: "duzelt"}).Apply(patch); !errors.Is(err, ErrFlow) {
			t.Errorf("%s: kabul edildi: %v", name, err)
		}
	}
	patch.Chat = &FlowChat{Task: " düzelt ", Folder: "/tmp", Model: "sonnet"}
	f, err := (Flow{Name: "duzelt"}).Apply(patch)
	if err != nil || *f.Chat != (FlowChat{Task: "düzelt", Folder: "/tmp", Model: "claude-sonnet-5-6"}) {
		t.Fatalf("akış = %+v %v", f.Chat, err)
	}
	other := f
	other.Chat = &FlowChat{Task: "sil", Folder: "/tmp"}
	if f.SameTask(other) {
		t.Fatal("sohbetin işi değişti, görev aynı sayıldı")
	}
	lounge := FlowToLounge
	if f, err = f.Apply(FlowPatch{Output: &lounge}); err != nil || f.Chat != nil {
		t.Fatalf("sohbet açmayan akışta iş kaldı: %+v %v", f.Chat, err)
	}
}

func TestABuiltinFlowCanBePausedAndSlowedDown(t *testing.T) {
	f, err := NewBuiltinFlow(Flow{Name: "parny", Title: "Parny", Steps: []FlowStep{{ID: "look", Title: "Bakar", Model: "haiku"}}})
	if err != nil {
		t.Fatal(err)
	}
	off, live, shadow, ten, one := FlowOff, FlowLive, FlowShadow, 10, 1
	if f, err = f.Apply(FlowPatch{Mode: &off, EveryMinutes: &ten}); err != nil || f.Mode != FlowOff || f.EveryMinutes != 10 || len(f.Steps) != 1 {
		t.Fatalf("akış = %+v %v", f, err)
	}
	if f, err = f.Apply(FlowPatch{Mode: &live}); err != nil || f.Mode != "" || f.EveryMinutes != 10 {
		t.Fatalf("akış = %+v %v", f, err)
	}
	for name, patch := range map[string]FlowPatch{"gölge": {Mode: &shadow}, "sık": {EveryMinutes: &one}, "boş": {}} {
		if _, err = f.Apply(patch); !errors.Is(err, ErrFlow) {
			t.Errorf("%s: kabul edildi: %v", name, err)
		}
	}
	f.Name = FlowCheckName
	if _, err = f.Apply(FlowPatch{Mode: &off}); !errors.Is(err, ErrFlow) {
		t.Fatalf("takip saati kapatıldı: %v", err)
	}
}
