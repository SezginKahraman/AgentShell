package domain

import (
	"errors"
	"strings"
	"testing"
)

func TestResolveRefParentMatchesRefIDLabelURLTitleAndJiraKey(t *testing.T) {
	refs := []WorkItemRef{
		{RefID: "aaa111", Label: "HOT-41748 · Ana bilet: eşleme", Kind: RefKindJira, URL: "https://jira.example.com/browse/HOT-41748"},
		{RefID: "bbb222", Label: "HOT-36500", Kind: RefKindJira, URL: "https://jira.example.com/browse/HOT-36500", Title: "Aynı kod yolu"},
		{RefID: "ccc333", Label: "hotel !7840", Kind: RefKindMR, URL: "https://git.example.com/hotel/-/merge_requests/7840"},
		{RefID: "ddd444", Label: "Deploy", Kind: RefKindBuild},
		{RefID: "eee555", Label: "Deploy", Kind: RefKindBuild},
	}
	cases := map[string]string{
		"aaa111": "aaa111", "HOT-36500": "bbb222", "hot-36500": "bbb222", "HOT-41748": "aaa111",
		"https://git.example.com/hotel/-/merge_requests/7840": "ccc333", "Aynı kod yolu": "bbb222", "HOTEL !7840": "ccc333",
	}
	for raw, want := range cases {
		if got, err := ResolveRefParent(raw, "", refs); err != nil || got != want {
			t.Errorf("%q -> %q %v, beklenen %q", raw, got, err, want)
		}
	}
	if got, err := ResolveRefParent("", "bbb222", refs); err != nil || got != "" {
		t.Errorf("boş değer çözülmez: %q %v", got, err)
	}
	for name, tc := range map[string]struct{ raw, self string }{
		"bilinmeyen": {"HOT-1", ""}, "kendisi (ref_id)": {"bbb222", "bbb222"}, "kendisi (etiket)": {"HOT-36500", "bbb222"}, "belirsiz": {"deploy", ""},
	} {
		if _, err := ResolveRefParent(tc.raw, tc.self, refs); !errors.Is(err, ErrWorkItemRefParent) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := ResolveRefParent("deploy", "", refs); err == nil || !strings.Contains(err.Error(), "birden çok") {
		t.Errorf("belirsiz mesajı: %v", err)
	}
}

func TestValidateRefTreeRejectsMissingParentCyclesAndDepth(t *testing.T) {
	ref := func(id, parent string) WorkItemRef { return WorkItemRef{RefID: id, Parent: parent} }
	// Üç düzey serbest: a -> b -> c.
	if err := ValidateRefTree([]WorkItemRef{ref("a", ""), ref("b", "a"), ref("c", "b"), ref("d", "")}); err != nil {
		t.Errorf("üç düzey geçerli: %v", err)
	}
	for name, refs := range map[string][]WorkItemRef{
		"dördüncü düzey": {ref("a", ""), ref("b", "a"), ref("c", "b"), ref("d", "c")},
		"döngü":          {ref("a", "c"), ref("b", "a"), ref("c", "b")},
		"kendi kendine":  {ref("a", "a")},
		"üst yok":        {ref("a", "zzz")},
	} {
		if err := ValidateRefTree(refs); !errors.Is(err, ErrWorkItemRefParent) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestNormalizeStepInput(t *testing.T) {
	got, err := NormalizeStepInput(WorkItemStepInput{Title: "  Deployment ", URL: " https://jenkins.example.com/job/1 "})
	if err != nil || got.Title != "Deployment" || got.Status != StepTodo || got.URL != "https://jenkins.example.com/job/1" {
		t.Errorf("temiz: %+v %v", got, err)
	}
	for name, in := range map[string]WorkItemStepInput{
		"boş başlık": {}, "uzun başlık": {Title: strings.Repeat("x", 121)}, "durum": {Title: "A", Status: "bitti"},
		"adres": {Title: "A", URL: "javascript:alert(1)"}, "uzun not": {Title: "A", Note: strings.Repeat("x", 501)},
	} {
		if _, err := NormalizeStepInput(in); !errors.Is(err, ErrWorkItemStep) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestValidateRefStyleNamesTheAllowedPaletteAndIcons(t *testing.T) {
	if err := ValidateRefStyle("SQL Request", "amber", "db"); err != nil {
		t.Errorf("geçerli: %v", err)
	}
	for _, name := range RefColors {
		if err := ValidateRefStyle("", name, ""); err != nil {
			t.Errorf("renk %s: %v", name, err)
		}
	}
	for _, name := range RefIcons {
		if err := ValidateRefStyle("", "", name); err != nil {
			t.Errorf("simge %s: %v", name, err)
		}
	}
	// none kaldırır ve geçerlidir; hex, bilinmeyen renk ve simge ile uzun tür reddedilir ve izin verilen adlar mesajda sayılır.
	if err := ValidateRefStyle("none", "none", "none"); err != nil {
		t.Errorf("none: %v", err)
	}
	for _, bad := range []struct{ typ, color, icon, want string }{
		{"", "#ff0000", "", "blue, green, orange, purple, red, grey, teal, amber, pink, indigo"},
		{"", "magenta", "", "hex yok"},
		{"", "", "star", "db, rocket, test, bug, doc, link, flag, lock, clock"},
		{strings.Repeat("x", 41), "", "", "en çok 40"},
	} {
		err := ValidateRefStyle(bad.typ, bad.color, bad.icon)
		if err == nil || !strings.Contains(err.Error(), bad.want) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
	// NormalizeRef rengi ve simgeyi küçük harfe çevirir ve aynı denetimi uygular.
	got, err := NormalizeRef(WorkItemRef{Key: "HOT-1", URL: "https://x/1", Kind: RefKindJira, Type: " SQL Request ", Color: "AMBER", Icon: "DB"})
	if err != nil || got.Type != "SQL Request" || got.Color != "amber" || got.Icon != "db" {
		t.Errorf("normalize: %+v %v", got, err)
	}
	if _, err = NormalizeRef(WorkItemRef{Key: "HOT-1", URL: "https://x/1", Color: "#fff"}); err == nil {
		t.Error("hex renk reddedilmeli")
	}
}

func TestValidateRefDepsRejectsSelfMissingTargetsAndCycles(t *testing.T) {
	ref := func(id string, deps ...string) WorkItemRef { return WorkItemRef{RefID: id, DependsOn: deps} }
	if err := ValidateRefDeps([]WorkItemRef{ref("a"), ref("b", "a"), ref("c", "b"), ref("d", "a", "c")}); err != nil {
		t.Errorf("zincir ve elmas geçerli: %v", err)
	}
	for name, refs := range map[string][]WorkItemRef{
		"kendisi": {ref("a", "a")}, "iki halka": {ref("a", "b"), ref("b", "a")}, "üç halka": {ref("a", "c"), ref("b", "a"), ref("c", "b")}, "hedef yok": {ref("a", "zzz")},
	} {
		if err := ValidateRefDeps(refs); !errors.Is(err, ErrWorkItemRefDependency) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Çözüm parent ile aynı kurallarla yapılır; hata kendi sentinel'idir.
	refs := []WorkItemRef{{RefID: "x1", Label: "DEV-22072", Kind: RefKindJira, URL: "https://jira/DEV-22072"}, {RefID: "x2", Label: "Deployment"}}
	if got, err := ResolveRefDependency("DEV-22072", "x2", refs); err != nil || got != "x1" {
		t.Errorf("çözüm: %q %v", got, err)
	}
	if _, err := ResolveRefDependency("yok", "x2", refs); !errors.Is(err, ErrWorkItemRefDependency) || !strings.Contains(err.Error(), "bağımlılık") {
		t.Errorf("bilinmeyen: %v", err)
	}
	if got, err := ResolveStepRef("deployment", refs); err != nil || got != "x2" {
		t.Errorf("adım ref: %q %v", got, err)
	}
	if _, err := ResolveStepRef("yok", refs); !errors.Is(err, ErrWorkItemStep) {
		t.Errorf("adım ref bilinmeyen: %v", err)
	}
}
