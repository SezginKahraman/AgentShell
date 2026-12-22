package workitems

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// fixtureShapes fixture'daki tool_response'u üç biçimde döner: içerik blokları dizisi (gerçekte gözlenen), JSON metni (string)
// ve doğrudan nesne. Üçü de aynı sonucu vermelidir (gerçek biçim canlı doğrulanana kadar varsayımdır).
func fixtureShapes(t *testing.T, name string) map[string]json.RawMessage {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "agents", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	var hook struct {
		ToolResponse []struct {
			Text string `json:"text"`
		} `json:"tool_response"`
	}
	if err = json.Unmarshal(raw, &hook); err != nil || len(hook.ToolResponse) != 1 {
		t.Fatalf("fixture çözülemedi: %v", err)
	}
	text := hook.ToolResponse[0].Text
	blocks, _ := json.Marshal([]map[string]string{{"type": "text", "text": text}})
	asString, _ := json.Marshal(text)
	wrapped, _ := json.Marshal(map[string]any{"content": []map[string]string{{"type": "text", "text": text}}, "isError": false})
	return map[string]json.RawMessage{"blocks": blocks, "string": asString, "object": json.RawMessage(text), "content-wrapper": wrapped}
}

func TestParseJiraIssueAndParent(t *testing.T) {
	for shape, resp := range fixtureShapes(t, "post_tool_use_jira_get_issue.json") {
		issue, ok := ParseJiraIssue(resp)
		if !ok {
			t.Errorf("%s: ayrıştırılamadı", shape)
			continue
		}
		if issue.Key != "HOT-40968" || issue.Summary != "BE · Yatak tipi ve adedi · Wegsuite yatak verisinin modele alınması ve rezervasyona iletilmesi" ||
			issue.Status != "Done" || issue.IssueType != "BE Technical Task" {
			t.Errorf("%s: issue = %+v", shape, issue)
		}
		p := issue.Parent
		if p == nil || p.Key != "HOT-38017" || p.Summary != "Otelde Yatak Tipi ve Adedi Seçimi- wegsuite" || p.Status != "UAT" || p.StatusCategory != "in_progress" || p.IssueType != "Epic" {
			t.Errorf("%s: parent = %+v", shape, p)
		}
	}
}

func TestParseJiraIssueAcceptsObjectStatusAndTypeAndMapsCategories(t *testing.T) {
	resp := json.RawMessage(`{"key":"HOT-1","fields":{"summary":"S","status":{"name":"Testing","statusCategory":{"key":"indeterminate"}},"issuetype":{"name":"Story"},"parent":{"key":"HOT-2","fields":{"status":{"name":"Backlog","statusCategory":{"key":"new"}}}}}}`)
	issue, ok := ParseJiraIssue(resp)
	if !ok || issue.Status != "Testing" || issue.StatusCategory != "in_progress" || issue.IssueType != "Story" || issue.Parent == nil || issue.Parent.StatusCategory != "todo" {
		t.Fatalf("issue = %+v ok=%v", issue, ok)
	}
	for key, want := range map[string]string{"new": "todo", "indeterminate": "in_progress", "done": "done", "garip": "", "": ""} {
		if got := categoryOf(key); got != want {
			t.Errorf("categoryOf(%q) = %q, want %q", key, got, want)
		}
	}
	// Üst madde yoksa ya da anahtarsızsa Parent nildir.
	noParent, _ := ParseJiraIssue(json.RawMessage(`{"key":"HOT-1","fields":{"summary":"S","parent":{"fields":{"summary":"x"}}}}`))
	if noParent.Parent != nil {
		t.Fatalf("anahtarsız üst madde: %+v", noParent.Parent)
	}
}

func TestParseJiraTransitions(t *testing.T) {
	for shape, resp := range fixtureShapes(t, "post_tool_use_jira_get_transitions.json") {
		got := ParseJiraTransitions(resp)
		if len(got) != 2 || got["241"] != (JiraStatus{Name: "Done", Category: "done"}) || got["141"] != (JiraStatus{Name: "To Do", Category: "todo"}) {
			t.Errorf("%s: map = %+v", shape, got)
		}
	}
	// Sayısal id de kabul edilir.
	got := ParseJiraTransitions(json.RawMessage(`{"transitions":[{"id":71,"to":{"name":"Testing"}}]}`))
	if got["71"].Name != "Testing" || got["71"].Category != "" {
		t.Fatalf("sayısal id: %+v", got)
	}
}

func TestJiraGarbageParsesToNothingWithoutPanicking(t *testing.T) {
	garbage := []string{
		``, `null`, `[]`, `[1,2,3]`, `"düz metin"`, `"{kesik"`, `{kesik json`, `{"error": "issue not found"}`, `"{\"error\": \"nope\"}"`,
		`[{"type":"text","text":"Error: 404 issue does not exist"}]`, `[{"type":"text","text":"{\"key\": \"HOT-1\", \"fields\": {\"summ"}]`,
		`{"content":[{"type":"image","data":"x"}]}`, `{"key": 5}`, `{"transitions": "x"}`, `[{"type":"text"}]`, `12`, `true`,
	}
	for _, g := range garbage {
		resp := json.RawMessage(g)
		if issue, ok := ParseJiraIssue(resp); ok {
			t.Errorf("%q issue sayılmamalı: %+v", g, issue)
		}
		if m := ParseJiraTransitions(resp); len(m) != 0 {
			t.Errorf("%q geçiş sayılmamalı: %+v", g, m)
		}
	}
	// Anahtarı olmayan ama hata taşıyan nesne de issue değildir.
	if _, ok := ParseJiraIssue(json.RawMessage(`{"key":"HOT-1","error":"yetki yok"}`)); ok {
		t.Error("error alanlı yanıt issue sayılmamalı")
	}
}

func TestParseJiraSearchTypesReadsOnlyKeysAndTypes(t *testing.T) {
	// weg-jira'nın düz biçimi, ham REST biçimi, türü istenmemiş iş ve anahtarsız kayıt bir arada.
	resp := json.RawMessage(`[{"type":"text","text":"{\"total\":4,\"issues\":[{\"key\":\"HOT-1\",\"issuetype\":\"Epic\"},{\"key\":\"HOT-2\",\"fields\":{\"issuetype\":{\"name\":\"Task\"}}},{\"key\":\"HOT-3\",\"summary\":\"S\"},{\"issuetype\":\"Bug\"}]}"}]`)
	got := ParseJiraSearchTypes(resp)
	if len(got) != 2 || got["HOT-1"] != "Epic" || got["HOT-2"] != "Task" {
		t.Fatalf("got = %v", got)
	}
	for _, bad := range []string{``, `"düz metin"`, `{"issues":"x"}`, `{"error":"no"}`, `{"issues":[1,null]}`} {
		if got := ParseJiraSearchTypes(json.RawMessage(bad)); len(got) != 0 {
			t.Errorf("%q: %v", bad, got)
		}
	}
}
