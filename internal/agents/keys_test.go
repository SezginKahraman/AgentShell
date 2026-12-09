package agents

import "testing"

func TestExtractKey(t *testing.T) {
	cases := map[string]string{
		"feature/HOT-38017-yatak-tipi": "HOT-38017",
		"main":                         "",
		"hotel-wt-38017":               "",
		"HOT-1 ve FLY-22":              "HOT-1",
		"":                             "",
	}
	for in, want := range cases {
		if got := ExtractKey(in, DefaultKeyPattern); got != want {
			t.Errorf("ExtractKey(%q) = %q, want %q", in, got, want)
		}
	}
	if got := ExtractKey("fix HOT-5", nil); got != "HOT-5" {
		t.Errorf("nil pattern varsayılanı kullanmalı: %q", got)
	}
}
