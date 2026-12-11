package marketplace

import "testing"

func TestVersionParseAndCompare(t *testing.T) {
	for _, bad := range []string{"", "1", "1.2", "01.2.3", "1.2.3.4", "a.b.c", "1.2.3-"} {
		if _, err := ParseVersion(bad); err == nil {
			t.Errorf("%q reddedilmeli", bad)
		}
	}
	for _, tc := range []struct {
		a, b string
		want int
	}{
		{"1.2.3", "1.2.3", 0}, {"1.2.3", "1.2.4", -1}, {"1.10.0", "1.9.0", 1}, {"2.0.0", "1.99.99", 1},
		{"1.0.0-rc.1", "1.0.0", -1}, {"1.0.0", "1.0.0-rc.1", 1}, {"1.0.0-a", "1.0.0-b", -1}, {"v1.0.0", "1.0.0", 0}, {"1.0.0+build5", "1.0.0", 0},
	} {
		a, err := ParseVersion(tc.a)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := ParseVersion(tc.b)
		if got := a.Compare(b); got != tc.want {
			t.Errorf("%s ? %s: %d, beklenen %d", tc.a, tc.b, got, tc.want)
		}
	}
	if v, _ := ParseVersion("1.2.3-rc.1"); v.String() != "1.2.3-rc.1" {
		t.Error(v.String())
	}
}

func TestRangeSatisfies(t *testing.T) {
	for _, tc := range []struct {
		rng, version string
		want         bool
	}{
		{"", "9.9.9", true}, {">=0.3.0", "0.3.0", true}, {">=0.3.0", "0.2.9", false}, {">0.3.0", "0.3.0", false}, {"<2.0.0", "1.9.9", true}, {"<=1.0.0", "1.0.1", false},
		{">=1.0.0 <2.0.0", "1.5.0", true}, {">=1.0.0, <2.0.0", "2.0.0", false}, {"=1.0.0", "1.0.0", true}, {"1.0.0", "1.0.1", false},
		{"^1.2.0", "1.9.0", true}, {"^1.2.0", "2.0.0", false}, {"^0.2.0", "0.2.9", true}, {"^0.2.0", "0.3.0", false}, {"~1.2.0", "1.2.9", true}, {"~1.2.0", "1.3.0", false},
	} {
		r, err := ParseRange(tc.rng)
		if err != nil {
			t.Fatalf("%q: %v", tc.rng, err)
		}
		v, _ := ParseVersion(tc.version)
		if got := r.Satisfies(v); got != tc.want {
			t.Errorf("%q ? %s: %v, beklenen %v", tc.rng, tc.version, got, tc.want)
		}
	}
	for _, bad := range []string{">= 1.0.0", ">=x", "~", "^a.b.c"} {
		if _, err := ParseRange(bad); err == nil {
			t.Errorf("%q reddedilmeli", bad)
		}
	}
}

func TestSemverPrereleasePrecedenceAndCaretExcludesNextMajorPrereleases(t *testing.T) {
	// semver 2.0: sayısal kimlikler sayı olarak karşılaştırılır (rc.2 < rc.10), sayısal kimlik sayısal olmayandan küçüktür, kısa küme küçüktür.
	order := []string{"1.0.0-alpha", "1.0.0-alpha.1", "1.0.0-alpha.beta", "1.0.0-beta", "1.0.0-beta.2", "1.0.0-beta.11", "1.0.0-rc.1", "1.0.0"}
	for i := 0; i+1 < len(order); i++ {
		a, _ := ParseVersion(order[i])
		b, _ := ParseVersion(order[i+1])
		if a.Compare(b) != -1 || b.Compare(a) != 1 {
			t.Errorf("%s < %s olmalı", order[i], order[i+1])
		}
	}
	a, _ := ParseVersion("1.0.0-rc.2")
	b, _ := ParseVersion("1.0.0-rc.10")
	if a.Compare(b) != -1 {
		t.Error("rc.2 < rc.10 olmalı (sayısal)")
	}
	for _, bad := range []string{"1.0.0-rc..1", "1.0.0-01"} {
		if _, err := ParseVersion(bad); err == nil {
			t.Errorf("%q reddedilmeli", bad)
		}
	}
	for _, tc := range []struct {
		rng, version string
		want         bool
	}{
		{"^1.2.0", "2.0.0-rc.1", false}, {"^1.2.0", "1.9.0-rc.1", true}, {"^0.2.0", "0.3.0-rc.1", false}, {"~1.2.0", "1.3.0-rc.1", false}, {"^1.2.0", "2.0.0", false},
	} {
		r, _ := ParseRange(tc.rng)
		v, _ := ParseVersion(tc.version)
		if got := r.Satisfies(v); got != tc.want {
			t.Errorf("%q ? %s: %v, beklenen %v", tc.rng, tc.version, got, tc.want)
		}
	}
}
