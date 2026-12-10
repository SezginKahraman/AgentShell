package mcpserver

import (
	"strings"
	"testing"
)

func TestCompareHTTPRequestInputAndSummary(t *testing.T) {
	if err := (CompareHTTPRequestInput{RequestID: "req-1", Environments: []string{"local", "prod"}}).validate(); err != nil {
		t.Fatal(err)
	}
	for name, in := range map[string]CompareHTTPRequestInput{
		"no request":   {Environments: []string{"local", "prod"}},
		"one env":      {RequestID: "req-1", Environments: []string{"local"}},
		"three envs":   {RequestID: "req-1", Environments: []string{"a", "b", "c"}},
		"blank env":    {RequestID: "req-1", Environments: []string{"local", " "}},
		"missing envs": {RequestID: "req-1"},
	} {
		if err := in.validate(); err == nil {
			t.Errorf("%s: expected a validation error", name)
		}
	}
	full := map[string]any{
		"request_id": "req-1", "method": "GET",
		"left":  map[string]any{"environment": "local", "host": "a", "status": float64(200), "duration_ms": float64(12), "body": "SECRET BODY", "headers": map[string]any{"x": "y"}},
		"right": map[string]any{"environment": "prod", "host": "b", "status": float64(500), "error": "boom", "body": "OTHER"},
		"diff": map[string]any{"entries": []any{
			map[string]any{"path": "a", "kind": "changed"}, map[string]any{"path": "b", "kind": "added"}, map[string]any{"path": "c", "kind": "changed"},
		}},
	}
	summary := summarizeHTTPCompare(full)
	left := summary["left"].(map[string]any)
	if _, hasBody := left["body"]; hasBody || left["status"] != float64(200) || left["host"] != "a" {
		t.Fatalf("left summary = %v", left)
	}
	if _, hasBody := summary["right"].(map[string]any)["body"]; hasBody {
		t.Fatal("bodies must not be part of the MCP summary")
	}
	diff := summary["diff_summary"].(map[string]any)
	if diff["total"] != 3 || diff["changed"] != 2 || diff["added"] != 1 || diff["removed"] != 0 {
		t.Fatalf("diff summary = %v", diff)
	}
	noDiff := summarizeHTTPCompare(map[string]any{"left": map[string]any{}, "right": map[string]any{}, "diff_note": "left body is not JSON"})
	if noDiff["diff_note"] != "left body is not JSON" || noDiff["diff_summary"] != nil {
		t.Fatalf("non-JSON summary = %v", noDiff)
	}
}

func TestRevision3InputValidation(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{"negative collection order", (SaveCollectionInput{Name: "Services", SortOrder: -1}).validate(), "sort_order"},
		{"empty collection update", (UpdateCollectionInput{ID: "col-1"}).validate(), "at least one"},
		{"self collection parent", (UpdateCollectionInput{ID: "col-1", ParentID: stringPointer("col-1")}).validate(), "cannot equal"},
		{"invalid promote kind", (PromoteRunInput{RunID: "run-1", Kind: "job"}).validate(), "kind"},
		{"duplicate promote tags", (PromoteRunInput{RunID: "run-1", Tags: []string{"api", "api"}}).validate(), "duplicate"},
		{"invalid direct run kind", (RunInput{Command: "go test ./...", CWD: "/tmp/p", Kind: "job"}).validate(), "kind"},
		{"invalid direct run project", (RunInput{Command: "go test ./...", CWD: "/tmp/p", ProjectID: "bad id"}).validate(), "project_id"},
		{"external service without stop", (SaveCommandInput{Name: "Infra", Command: "docker compose up -d", CWD: "/tmp/p", Kind: "service", LifecycleMode: "external"}).validate(), "stop_command"},
		{"external task", (SaveCommandInput{Name: "Task", Command: "true", StopCommand: "true", CWD: "/tmp/p", Kind: "task", LifecycleMode: "external"}).validate(), "kind=service"},
		{"invalid command collection", (SaveCommandInput{Name: "Task", Command: "true", CWD: "/tmp/p", Kind: "task", CollectionID: "bad id"}).validate(), "collection_id"},
		{"secret parameter default", (SaveCommandInput{Name: "Vault", Command: "vault operator unseal -", CWD: "/tmp/p", Kind: "task", Parameters: []CommandParameter{{Key: "unseal_key", Label: "Vault key", Type: "secret", Required: true, Default: "do-not-save", Binding: "stdin"}}}).validate(), "forbidden"},
		{"duplicate stack subset", (StartStackInput{ID: "stack-1", CommandIDs: []string{"command-1", "command-1"}}).validate(), "duplicate"},
		{"cyclic stack dependencies", (SaveStackInput{Name: "App", Members: []StackMemberInput{{CommandID: "db", DependsOn: []string{"api"}}, {CommandID: "api", DependsOn: []string{"db"}}}}).validate(), "cycle"},
		{"unknown stack dependency", (SaveStackInput{Name: "App", Members: []StackMemberInput{{CommandID: "api", DependsOn: []string{"db"}}}}).validate(), "unknown"},
		{"invalid stack wait policy", (SaveStackInput{Name: "App", Members: []StackMemberInput{{CommandID: "api", WaitFor: "healthy"}}}).validate(), "wait_for"},
		{"mixed stack membership shapes", (SaveStackInput{Name: "App", CommandIDs: []string{"api"}, Members: []StackMemberInput{{CommandID: "api"}}}).validate(), "not both"},
		{"duplicate stack prerequisite", (SaveStackInput{Name: "App", CommandIDs: []string{"api"}, DependsOnStacks: []StackPrerequisiteInput{{StackID: "stack-a"}, {StackID: "stack-a"}}}).validate(), "duplicate"},
		{"invalid stack prerequisite timeout", (SaveStackInput{Name: "App", CommandIDs: []string{"api"}, DependsOnStacks: []StackPrerequisiteInput{{StackID: "stack-a", WaitTimeoutMS: 10}}}).validate(), "wait_timeout_ms"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if test.err == nil || !strings.Contains(test.err.Error(), test.want) {
				t.Fatalf("error = %v, want containing %q", test.err, test.want)
			}
		})
	}
}

func TestExternalLifecycleInputIsAccepted(t *testing.T) {
	in := SaveCommandInput{Name: "Infra", Command: "docker compose up -d", StopCommand: "docker compose down", CWD: "/tmp/p", Kind: "service", LifecycleMode: "external"}
	if err := in.validate(); err != nil {
		t.Fatal(err)
	}
}

func TestApplyCatalogRejectsCyclesDuplicatesAndUnknownKeys(t *testing.T) {
	base := ApplyCatalogInput{Project: ApplyCatalogProject{Name: "Workspace", RootPath: "/tmp/workspace"}}
	tests := []struct {
		name   string
		mutate func(*ApplyCatalogInput)
		want   string
	}{
		{"collection cycle", func(in *ApplyCatalogInput) {
			in.Collections = []ApplyCatalogCollection{{Key: "a", Name: "A", ParentKey: "b"}, {Key: "b", Name: "B", ParentKey: "a"}}
		}, "cycle"},
		{"duplicate command key", func(in *ApplyCatalogInput) {
			in.Commands = []ApplyCatalogCommand{
				{Key: "api", Name: "A", Command: "true", CWD: "/tmp/workspace", Kind: "task"},
				{Key: "api", Name: "B", Command: "true", CWD: "/tmp/workspace", Kind: "task"},
			}
		}, "duplicated"},
		{"unknown stack command", func(in *ApplyCatalogInput) {
			in.Stacks = []ApplyCatalogStack{{Name: "All", CommandKeys: []string{"missing"}}}
		}, "unknown"},
		{"catalog stack dependency cycle", func(in *ApplyCatalogInput) {
			in.Commands = []ApplyCatalogCommand{{Key: "db", Name: "DB", Command: "true", CWD: "/tmp/workspace", Kind: "task"}, {Key: "api", Name: "API", Command: "true", CWD: "/tmp/workspace", Kind: "task"}}
			in.Stacks = []ApplyCatalogStack{{Name: "All", Members: []ApplyCatalogStackMember{{CommandKey: "db", DependsOnKeys: []string{"api"}}, {CommandKey: "api", DependsOnKeys: []string{"db"}}}}}
		}, "cycle"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			input := base
			test.mutate(&input)
			err := input.validate()
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want containing %q", err, test.want)
			}
		})
	}
}

func stringPointer(value string) *string { return &value }

func TestUpdateWorkItemInputValidatesRelationFields(t *testing.T) {
	ok := UpdateWorkItemInput{Key: "HOT-41274", AddRefs: []WorkItemRefInput{
		{Label: "WhatsApp şablonları", Kind: "external", Relation: "blocked_by", Owner: "Meta onay ekibi", Since: "2026-12-02", Note: "Slack'ten soruldu"},
		{URL: "https://jira/AIHOT-912", Kind: "analysis", Relation: "related", Status: "in_review", Title: "AIDLC analiz kartı"},
		{URL: "/Users/x/sms.tr.yaml", Kind: "doc", Relation: "source"},
	}, RemoveRefs: []string{"3f2a9c1b7d44"}}
	if err := ok.validate(); err != nil {
		t.Fatal(err)
	}
	payload := ok.payload()
	refs, _ := payload["add_refs"].([]WorkItemRefInput)
	if len(refs) != 3 || refs[0].Relation != "blocked_by" || refs[0].Owner != "Meta onay ekibi" || refs[1].Status != "in_review" {
		t.Errorf("payload = %+v", payload)
	}
	for name, ref := range map[string]WorkItemRefInput{
		"geçersiz ilişki":    {URL: "https://a", Relation: "parent"},
		"geçersiz tür":       {URL: "https://a", Kind: "person"},
		"adressiz jira":      {Label: "x", Kind: "jira"},
		"etiketsiz external": {Kind: "external"},
		"uzun owner":         {URL: "https://a", Owner: strings.Repeat("o", 81)},
		"geçersiz since":     {URL: "https://a", Since: "02.12.2026"},
		"uzun status":        {URL: "https://a", Status: strings.Repeat("s", 61)},
	} {
		if err := (UpdateWorkItemInput{Key: "HOT-1", AddRefs: []WorkItemRefInput{ref}}).validate(); err == nil {
			t.Errorf("%s: doğrulama hatası beklenirdi", name)
		}
	}
}
