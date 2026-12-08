package domain

import (
	"strings"
	"testing"
)

const assertionSampleBody = `{
  "state": "ok",
  "hotels": [
    {"id": 7, "final_rate": 1250.50, "name": "Grand Hotel", "tags": [], "extra": {}, "note": ""},
    {"id": 8, "final_rate": null}
  ],
  "data": {"slug": "grand-hotel", "active": true},
  "matrix": [[1, 2], [3, 4]],
  "a.b": "dotted"
}`

func TestEvaluateCheckAssertionsTable(t *testing.T) {
	cases := []struct {
		name      string
		assertion CheckAssertion
		passed    bool
		detail    string
	}{
		{"exists on string", CheckAssertion{Path: "state", Op: "exists"}, true, ""},
		{"exists on null counts as present", CheckAssertion{Path: "hotels[1].final_rate", Op: "exists"}, true, ""},
		{"exists on missing key", CheckAssertion{Path: "missing", Op: "exists"}, false, "path not found"},
		{"exists past array end", CheckAssertion{Path: "hotels[5]", Op: "exists"}, false, "path not found"},
		{"exists key through array without index", CheckAssertion{Path: "hotels.id", Op: "exists"}, false, "path not found"},
		{"not_empty number", CheckAssertion{Path: "hotels[0].final_rate", Op: "not_empty"}, true, ""},
		{"not_empty null", CheckAssertion{Path: "hotels[1].final_rate", Op: "not_empty"}, false, "got null"},
		{"not_empty empty string", CheckAssertion{Path: "hotels[0].note", Op: "not_empty"}, false, `got ""`},
		{"not_empty empty array", CheckAssertion{Path: "hotels[0].tags", Op: "not_empty"}, false, "got []"},
		{"not_empty empty object", CheckAssertion{Path: "hotels[0].extra", Op: "not_empty"}, false, "got {}"},
		{"not_empty array with items", CheckAssertion{Path: "hotels", Op: "not_empty"}, true, ""},
		{"not_empty false boolean is not empty", CheckAssertion{Path: "data.active", Op: "not_empty"}, true, ""},
		{"not_empty missing", CheckAssertion{Path: "nope", Op: "not_empty"}, false, "path not found"},
		{"equals string raw", CheckAssertion{Path: "state", Op: "equals", Value: "ok"}, true, ""},
		{"equals string mismatch", CheckAssertion{Path: "state", Op: "equals", Value: "fail"}, false, `got "ok"`},
		{"equals number keeps text", CheckAssertion{Path: "hotels[0].final_rate", Op: "equals", Value: "1250.50"}, true, ""},
		{"equals integer", CheckAssertion{Path: "hotels[0].id", Op: "equals", Value: "7"}, true, ""},
		{"equals boolean", CheckAssertion{Path: "data.active", Op: "equals", Value: "true"}, true, ""},
		{"equals null text", CheckAssertion{Path: "hotels[1].final_rate", Op: "equals", Value: "null"}, true, ""},
		{"equals object compact json", CheckAssertion{Path: "data", Op: "equals", Value: `{"active":true,"slug":"grand-hotel"}`}, true, ""},
		{"equals empty string value", CheckAssertion{Path: "hotels[0].note", Op: "equals", Value: ""}, true, ""},
		{"contains substring", CheckAssertion{Path: "hotels[0].name", Op: "contains", Value: "Grand"}, true, ""},
		{"contains miss", CheckAssertion{Path: "hotels[0].name", Op: "contains", Value: "Palace"}, false, `got "Grand Hotel"`},
		{"contains on number text", CheckAssertion{Path: "hotels[0].final_rate", Op: "contains", Value: "250"}, true, ""},
		{"nested arrays", CheckAssertion{Path: "matrix[1][0]", Op: "equals", Value: "3"}, true, ""},
		{"top level key containing dot is unreachable", CheckAssertion{Path: "a.b", Op: "exists"}, false, "path not found"},
		{"invalid path reports error", CheckAssertion{Path: "hotels[x]", Op: "exists"}, false, "invalid path"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			results := EvaluateCheckAssertions(assertionSampleBody, []CheckAssertion{tc.assertion})
			if len(results) != 1 {
				t.Fatalf("want 1 result, got %d", len(results))
			}
			if results[0].Passed != tc.passed {
				t.Fatalf("passed = %v, want %v (detail %q)", results[0].Passed, tc.passed, results[0].Detail)
			}
			if !strings.Contains(results[0].Detail, tc.detail) {
				t.Fatalf("detail = %q, want it to contain %q", results[0].Detail, tc.detail)
			}
		})
	}
}

func TestEvaluateCheckAssertionsTopLevelArray(t *testing.T) {
	body := `[{"id": "x"}, {"id": "y"}]`
	results := EvaluateCheckAssertions(body, []CheckAssertion{
		{Path: "[1].id", Op: "equals", Value: "y"},
		{Path: "[0]", Op: "not_empty"},
	})
	for _, result := range results {
		if !result.Passed {
			t.Fatalf("%s failed: %s", result.Line(), result.Detail)
		}
	}
}

func TestEvaluateCheckAssertionsNotJSON(t *testing.T) {
	for _, body := range []string{"", "<html>hi</html>", `{"a":1} trailing`, `{"a":`} {
		results := EvaluateCheckAssertions(body, []CheckAssertion{{Path: "a", Op: "exists"}, {Path: "b", Op: "not_empty"}})
		if len(results) != 2 {
			t.Fatalf("body %q: want 2 results, got %d", body, len(results))
		}
		for _, result := range results {
			if result.Passed || result.Detail != "response body is not JSON" {
				t.Fatalf("body %q: result = %+v", body, result)
			}
		}
	}
	if got := EvaluateCheckAssertions("not json", nil); len(got) != 0 {
		t.Fatalf("no assertions must yield no results, got %d", len(got))
	}
}

func TestCheckAssertionResultLine(t *testing.T) {
	pass := CheckAssertionResult{Assertion: CheckAssertion{Path: "hotels[0].final_rate", Op: "not_empty"}, Passed: true}
	if got := pass.Line(); got != "✓ hotels[0].final_rate not_empty" {
		t.Fatalf("pass line = %q", got)
	}
	fail := CheckAssertionResult{Assertion: CheckAssertion{Path: "state", Op: "equals", Value: "ok"}, Detail: `got "bad"`}
	if got := fail.Line(); got != `✗ state equals ok: got "bad"` {
		t.Fatalf("fail line = %q", got)
	}
}

func TestParseAssertionPath(t *testing.T) {
	valid := []string{"a", "a.b", "a[0]", "a[0].b", "[0]", "[0].a", "a[1][2]", "data.slug", "hotels[0].final_rate"}
	for _, path := range valid {
		if _, err := parseAssertionPath(path); err != nil {
			t.Errorf("%q should be valid: %v", path, err)
		}
	}
	invalid := []string{"", ".", ".a", "a.", "a..b", "a[", "a]", "a[]", "a[-1]", "a[01]", "a[x]", "a[0]b", "[", "a[*]"}
	for _, path := range invalid {
		if _, err := parseAssertionPath(path); err == nil {
			t.Errorf("%q should be invalid", path)
		}
	}
}

func TestValidateCheckAssertions(t *testing.T) {
	if err := ValidateCheckAssertions(nil); err != nil {
		t.Fatalf("nil list must be valid: %v", err)
	}
	ok := []CheckAssertion{{Path: "a", Op: "exists"}, {Path: "a", Op: "not_empty"}, {Path: "a", Op: "equals", Value: ""}, {Path: "a", Op: "contains", Value: "x"}}
	if err := ValidateCheckAssertions(ok); err != nil {
		t.Fatalf("valid list rejected: %v", err)
	}
	tooMany := make([]CheckAssertion, MaxCheckAssertions+1)
	for i := range tooMany {
		tooMany[i] = CheckAssertion{Path: "a", Op: "exists"}
	}
	bad := map[string][]CheckAssertion{
		"too many":       tooMany,
		"empty path":     {{Path: "", Op: "exists"}},
		"long path":      {{Path: strings.Repeat("a", MaxCheckAssertionPath+1), Op: "exists"}},
		"unknown op":     {{Path: "a", Op: "matches"}},
		"empty op":       {{Path: "a", Op: ""}},
		"contains empty": {{Path: "a", Op: "contains"}},
		"bad path":       {{Path: "a[", Op: "exists"}},
		"long value":     {{Path: "a", Op: "equals", Value: strings.Repeat("v", MaxCheckAssertionValue+1)}},
	}
	for name, list := range bad {
		if err := ValidateCheckAssertions(list); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	if err := ValidateCheckAssertions(tooMany[:MaxCheckAssertions]); err != nil {
		t.Fatalf("exactly %d assertions must be allowed: %v", MaxCheckAssertions, err)
	}
}

func TestNormalizeCheckAssertions(t *testing.T) {
	got := NormalizeCheckAssertions([]CheckAssertion{{Path: " a.b ", Op: " Not_Empty ", Value: " keep "}})
	if got[0].Path != "a.b" || got[0].Op != "not_empty" || got[0].Value != " keep " {
		t.Fatalf("normalize = %+v", got[0])
	}
	if NormalizeCheckAssertions(nil) != nil {
		t.Fatal("nil in, nil out")
	}
}
