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
