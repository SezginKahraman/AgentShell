package domain

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestDiffJSONBodiesTable(t *testing.T) {
	cases := []struct {
		name  string
		left  string
		right string
		want  []HTTPDiffEntry
	}{
		{"identical objects", `{"a":1,"b":[1,2]}`, `{"b":[1,2],"a":1}`, []HTTPDiffEntry{}},
		{"changed scalar", `{"state":"ok"}`, `{"state":"fail"}`, []HTTPDiffEntry{{Path: "state", Kind: "changed", Left: `"ok"`, Right: `"fail"`}}},
		{"added and removed keys sorted", `{"gone":1,"keep":true}`, `{"keep":true,"new":{"x":1}}`, []HTTPDiffEntry{
			{Path: "gone", Kind: "removed", Left: "1"},
			{Path: "new", Kind: "added", Right: `{"x":1}`},
		}},
		{"nested path with array index", `{"hotels":[{"final_rate":100.50,"id":7}]}`, `{"hotels":[{"final_rate":120,"id":7}]}`, []HTTPDiffEntry{
			{Path: "hotels[0].final_rate", Kind: "changed", Left: "100.50", Right: "120"},
		}},
		{"array longer on the right", `{"ids":[1]}`, `{"ids":[1,2,3]}`, []HTTPDiffEntry{
			{Path: "ids[1]", Kind: "added", Right: "2"},
			{Path: "ids[2]", Kind: "added", Right: "3"},
		}},
		{"array shorter on the right", `[1,2,3]`, `[1]`, []HTTPDiffEntry{
			{Path: "[1]", Kind: "removed", Left: "2"},
			{Path: "[2]", Kind: "removed", Left: "3"},
		}},
		{"top level array of objects", `[{"id":"a"}]`, `[{"id":"b"}]`, []HTTPDiffEntry{{Path: "[0].id", Kind: "changed", Left: `"a"`, Right: `"b"`}}},
		{"type change reports one entry without recursing", `{"v":{"a":1}}`, `{"v":[1]}`, []HTTPDiffEntry{{Path: "v", Kind: "changed", Left: `{"a":1}`, Right: `[1]`}}},
		{"null versus value", `{"v":null}`, `{"v":0}`, []HTTPDiffEntry{{Path: "v", Kind: "changed", Left: "null", Right: "0"}}},
		{"number text is compared as written", `{"v":1.0}`, `{"v":1}`, []HTTPDiffEntry{{Path: "v", Kind: "changed", Left: "1.0", Right: "1"}}},
		{"root scalar change uses $", `1`, `2`, []HTTPDiffEntry{{Path: "$", Kind: "changed", Left: "1", Right: "2"}}},
		{"root type change uses $", `{"a":1}`, `"x"`, []HTTPDiffEntry{{Path: "$", Kind: "changed", Left: `{"a":1}`, Right: `"x"`}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			diff, err := DiffJSONBodies(tc.left, tc.right)
			if err != nil {
				t.Fatal(err)
			}
			if diff.Truncated {
				t.Fatal("unexpected truncation")
			}
			if !reflect.DeepEqual(diff.Entries, tc.want) {
				t.Fatalf("entries = %+v, want %+v", diff.Entries, tc.want)
			}
		})
	}
}

func TestDiffJSONBodiesRejectsNonJSONSide(t *testing.T) {
	if _, err := DiffJSONBodies("<html>", `{"a":1}`); err == nil || err.Error() != "left body is not JSON" {
		t.Fatalf("left err = %v", err)
	}
	if _, err := DiffJSONBodies(`{"a":1}`, ""); err == nil || err.Error() != "right body is not JSON" {
		t.Fatalf("right err = %v", err)
	}
	if _, err := DiffJSONBodies(`{"a":1} trailing`, `{"a":1}`); err == nil {
		t.Fatal("trailing data must not be valid JSON")
	}
}

func TestDiffJSONBodiesCapsEntries(t *testing.T) {
	var left, right strings.Builder
	left.WriteString("[")
	right.WriteString("[")
	for i := 0; i < MaxHTTPCompareDiffEntries+25; i++ {
		if i > 0 {
			left.WriteString(",")
			right.WriteString(",")
		}
		fmt.Fprintf(&left, "%d", i)
		fmt.Fprintf(&right, "%d", i+1000)
	}
	left.WriteString("]")
	right.WriteString("]")
	diff, err := DiffJSONBodies(left.String(), right.String())
	if err != nil {
		t.Fatal(err)
	}
	if len(diff.Entries) != MaxHTTPCompareDiffEntries || !diff.Truncated {
		t.Fatalf("entries=%d truncated=%v", len(diff.Entries), diff.Truncated)
	}
}

func TestDiffJSONBodiesTruncatesLongValues(t *testing.T) {
	diff, err := DiffJSONBodies(`{"v":"`+strings.Repeat("a", 5000)+`"}`, `{"v":"b"}`)
	if err != nil {
		t.Fatal(err)
	}
	if got := diff.Entries[0].Left; len(got) > maxHTTPCompareValueText+len("…") {
		t.Fatalf("left value not capped: %d", len(got))
	}
}

func TestValidateHTTPCompareEnvironments(t *testing.T) {
	library := []string{"local", "prod", "stage"}
	got, err := ValidateHTTPCompareEnvironments([]string{" Local ", "PROD"}, library)
	if err != nil || !reflect.DeepEqual(got, []string{"local", "prod"}) {
		t.Fatalf("got=%v err=%v", got, err)
	}
	for name, names := range map[string][]string{
		"none":      nil,
		"one":       {"local"},
		"three":     {"local", "prod", "stage"},
		"same":      {"local", "LOCAL"},
		"unknown":   {"local", "qa"},
		"empty":     {"local", " "},
		"_reserved": {"local", ReservedEnvironmentName},
	} {
		if _, err := ValidateHTTPCompareEnvironments(names, library); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestHTTPMethodReadOnly(t *testing.T) {
	for method, want := range map[string]bool{"GET": true, "get": true, "HEAD": true, "OPTIONS": true, "": true, "POST": false, "PUT": false, "PATCH": false, "DELETE": false} {
		if got := HTTPMethodReadOnly(method); got != want {
			t.Errorf("HTTPMethodReadOnly(%q) = %v, want %v", method, got, want)
		}
	}
}

func TestResolveHTTPRequestVarsInOverlaysStackExtras(t *testing.T) {
	lib := EnvironmentLibrary{Names: []string{"local", "prod"}, Values: map[string]map[string]string{"API_URL": {"local": "http://l", "prod": "https://p"}}}
	stack := &Stack{Environment: "local", Env: map[string]map[string]string{"EXTRA": {"prod": "x"}}}
	if got := ResolveHTTPRequestVarsIn(lib, "prod", stack); got["API_URL"] != "https://p" || got["EXTRA"] != "x" {
		t.Fatalf("prod vars = %v", got)
	}
	if got := ResolveHTTPRequestVarsIn(lib, "local", stack); got["API_URL"] != "http://l" || got["EXTRA"] != "" {
		t.Fatalf("local vars = %v", got)
	}
}
