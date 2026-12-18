package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

func TestAdditiveMigrationFromRevisionTwoDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE commands (id TEXT PRIMARY KEY,project_id TEXT NOT NULL DEFAULT '',name TEXT NOT NULL,command TEXT NOT NULL,cwd TEXT NOT NULL,shell TEXT NOT NULL DEFAULT '',kind TEXT NOT NULL,concurrency_policy TEXT NOT NULL,env TEXT NOT NULL DEFAULT '{}',expected_ports TEXT NOT NULL DEFAULT '[]',tags TEXT NOT NULL DEFAULT '[]',favorite INTEGER NOT NULL DEFAULT 0,created_at TEXT NOT NULL,updated_at TEXT NOT NULL);
INSERT INTO commands VALUES('old','','Old','true','/tmp','','task','allow','{}','[]','[]',0,'2026-01-01T00:00:00Z','2026-01-01T00:00:00Z');
CREATE TABLE checks (id TEXT PRIMARY KEY,owner_type TEXT NOT NULL,owner_id TEXT NOT NULL,name TEXT NOT NULL,description TEXT NOT NULL DEFAULT '',kind TEXT NOT NULL,command_id TEXT NOT NULL DEFAULT '',http_method TEXT NOT NULL DEFAULT '',http_url TEXT NOT NULL DEFAULT '',http_headers TEXT NOT NULL DEFAULT '{}',http_body TEXT NOT NULL DEFAULT '',expected_status TEXT NOT NULL DEFAULT '[]',body_contains TEXT NOT NULL DEFAULT '',timeout_ms INTEGER NOT NULL DEFAULT 10000,trigger TEXT NOT NULL DEFAULT 'manual',tags TEXT NOT NULL DEFAULT '[]',created_by TEXT NOT NULL DEFAULT '',created_at TEXT NOT NULL,updated_at TEXT NOT NULL);
INSERT INTO checks VALUES('old-check','command','old','Local health','','http','','GET','http://127.0.0.1:8080/health','{}','','[200]','',10000,'manual','[]','user','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	c, err := s.Command(context.Background(), "old")
	if err != nil {
		t.Fatal(err)
	}
	if c.CollectionID != "" || c.Fingerprint != "" || c.Description != "" || c.LifecycleMode != "managed" || c.StopCommand != "" {
		t.Fatalf("unexpected migrated values: %+v", c)
	}
	check, err := s.Check(context.Background(), "old-check")
	if err != nil || check.HTTPScope != "local" {
		t.Fatalf("migrated check=%+v err=%v", check, err)
	}
	now := time.Now().UTC()
	c.CollectionID = "global"
	c.Description = "migrated"
	c.CreatedBy = "user"
	c.UpdatedAt = now
	if err = s.SaveCommand(context.Background(), &c); err != nil {
		t.Fatal(err)
	}
	got, err := s.Command(context.Background(), c.ID)
	if err != nil || got.Fingerprint == "" || got.Description != "migrated" {
		t.Fatalf("got=%+v err=%v", got, err)
	}
}

func TestEmptyListsAreNonNil(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "empty.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	runs, err := s.Runs(ctx, 10)
	if err != nil || runs == nil {
		t.Fatalf("runs=%#v err=%v", runs, err)
	}
	projects, err := s.Projects(ctx)
	if err != nil || projects == nil {
		t.Fatalf("projects=%#v err=%v", projects, err)
	}
	commands, err := s.Commands(ctx)
	if err != nil || commands == nil {
		t.Fatalf("commands=%#v err=%v", commands, err)
	}
	stacks, err := s.Stacks(ctx)
	if err != nil || stacks == nil {
		t.Fatalf("stacks=%#v err=%v", stacks, err)
	}
	collections, err := s.Collections(ctx, nil)
	if err != nil || collections == nil {
		t.Fatalf("collections=%#v err=%v", collections, err)
	}
	checks, err := s.Checks(ctx, nil, nil)
	if err != nil || checks == nil {
		t.Fatalf("checks=%#v err=%v", checks, err)
	}
	httpCollections, err := s.HTTPCollections(ctx)
	if err != nil || httpCollections == nil {
		t.Fatalf("http collections=%#v err=%v", httpCollections, err)
	}
}

func TestDeleteCommandRejectsStackMember(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "delete.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	now := time.Now().UTC()
	command := domain.CommandDefinition{ID: "command-delete", Name: "API", Command: "true", Cwd: t.TempDir(), Kind: "task", ConcurrencyPolicy: "forbid", CreatedAt: now, UpdatedAt: now}
	if err = s.SaveCommand(ctx, &command); err != nil {
		t.Fatal(err)
	}
	stack := domain.Stack{ID: "stack-delete", Name: "Development", StartStrategy: "parallel", FailurePolicy: "continue", Members: []domain.StackMember{{CommandID: command.ID}}, CreatedAt: now, UpdatedAt: now}
	if err = s.SaveStack(ctx, &stack); err != nil {
		t.Fatal(err)
	}
	if err = s.DeleteCommand(ctx, command.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("delete referenced command err=%v", err)
	}
	if err = s.DeleteStack(ctx, stack.ID); err != nil {
		t.Fatal(err)
	}
	if err = s.DeleteCommand(ctx, command.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Command(ctx, command.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted command lookup err=%v", err)
	}
}

func TestSaveStackPersistsPrerequisites(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "prereq.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Microsecond)
	infra := domain.Stack{ID: "stack-infra", Name: "Infra", StartStrategy: "parallel", FailurePolicy: "continue", CreatedAt: now, UpdatedAt: now}
	if err = s.SaveStack(ctx, &infra); err != nil {
		t.Fatal(err)
	}
	app := domain.Stack{ID: "stack-app", Name: "App", StartStrategy: "parallel", FailurePolicy: "stop", DependsOnStacks: []domain.StackPrerequisite{{StackID: infra.ID, WaitTimeoutMS: 90000}}, CreatedAt: now, UpdatedAt: now}
	if err = s.SaveStack(ctx, &app); err != nil {
		t.Fatal(err)
	}
	got, err := s.Stack(ctx, app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.DependsOnStacks) != 1 || got.DependsOnStacks[0].StackID != infra.ID || got.DependsOnStacks[0].WaitTimeoutMS != 90000 {
		t.Fatalf("prereqs=%+v", got.DependsOnStacks)
	}
}

func TestSaveCommandDockerRoundTrip(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "docker.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	now := time.Date(2026, 12, 8, 10, 0, 0, 123456000, time.UTC)
	spec := domain.DockerSpec{
		ComposeFiles:    []string{"compose.yaml", "compose.dev.yaml"},
		ComposeProfiles: []string{"dev"},
		ComposeProject:  "hotel-docker",
		ComposeServices: []string{"redis-master", "redis-slave1"},
		StopPolicy:      domain.DockerStopPolicyKeep,
	}
	command := domain.CommandDefinition{ID: "dock", Name: "Redis", Command: "docker: redis-master, redis-slave1", Cwd: t.TempDir(), Kind: "service", ConcurrencyPolicy: "forbid", Driver: domain.DriverDocker, Docker: &spec, CreatedAt: now, UpdatedAt: now}
	if err = s.SaveCommand(ctx, &command); err != nil {
		t.Fatal(err)
	}
	plain := domain.CommandDefinition{ID: "plain", Name: "Serve", Command: "sleep 1", Cwd: command.Cwd, Kind: "service", ConcurrencyPolicy: "forbid", CreatedAt: now, UpdatedAt: now}
	if err = s.SaveCommand(ctx, &plain); err != nil {
		t.Fatal(err)
	}
	gotCommand, err := s.Command(ctx, command.ID)
	if err != nil {
		t.Fatal(err)
	}
	if gotCommand.Driver != domain.DriverDocker || !reflect.DeepEqual(gotCommand.Docker, &spec) {
		t.Fatalf("docker command = %+v, docker=%+v", gotCommand, gotCommand.Docker)
	}
	gotPlain, err := s.Command(ctx, plain.ID)
	if err != nil || gotPlain.Driver != "" || gotPlain.Docker != nil {
		t.Fatalf("a process launcher must not gain a docker block: %+v err=%v", gotPlain, err)
	}
	// Docker bloğunu kaldırmak (nil kaydetmek) boş değere döner.
	spec2 := gotCommand
	spec2.Driver, spec2.Docker = "", nil
	if err = s.SaveCommand(ctx, &spec2); err != nil {
		t.Fatal(err)
	}
	if cleared, loadErr := s.Command(ctx, command.ID); loadErr != nil || cleared.Driver != "" || cleared.Docker != nil {
		t.Fatalf("cleared = %+v err=%v", cleared, loadErr)
	}

	died := now.Add(-5 * time.Second)
	containers := []domain.ContainerState{
		{ID: "c1", Name: "redis-master", Service: "redis-master", State: "running", Health: "healthy", RestartPolicy: "always", Ports: []int{6379}},
		{ID: "c2", Name: "redis-slave1", Service: "redis-slave1", State: "exited", Health: "none", ExitCode: 1, RestartCount: 2, HealthLog: "last probe output", DiedAt: &died},
	}
	run := domain.Run{ID: "run-docker", Label: "Redis", Command: command.Command, Cwd: command.Cwd, Shell: "native/docker", Kind: "service", Source: "test", Status: domain.RunRunning, Readiness: domain.ReadinessWaiting, CreatedAt: now, CommandDefinitionID: command.ID, Containers: containers, DockerNote: "degraded: redis-slave1 exited (code 1)"}
	if err = s.SaveRun(ctx, &run); err != nil {
		t.Fatal(err)
	}
	gotRun, err := s.Run(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gotRun.Containers, containers) || gotRun.DockerNote != run.DockerNote {
		t.Fatalf("run containers = %+v note=%q", gotRun.Containers, gotRun.DockerNote)
	}

	// Gözlem güncellemesi container'ları ve notu da taşır.
	updated := *gotRun
	updated.Containers = []domain.ContainerState{{ID: "c1", Name: "redis-master", State: "running", Health: "healthy"}}
	updated.DockerNote = "started outside AgentShell"
	updated.Readiness = domain.ReadinessReady
	if err = s.UpdateRunObservation(ctx, &updated); err != nil {
		t.Fatal(err)
	}
	observed, err := s.Run(ctx, run.ID)
	if err != nil || observed.DockerNote != "started outside AgentShell" || len(observed.Containers) != 1 || observed.Readiness != domain.ReadinessReady {
		t.Fatalf("observed = %+v err=%v", observed, err)
	}

	// Docker olmayan bir Run boş liste ve boş not döner.
	process := domain.Run{ID: "run-plain", Label: "Serve", Command: "sleep 1", Cwd: command.Cwd, Shell: "/bin/sh", Kind: "service", Status: domain.RunRunning, CreatedAt: now, CommandDefinitionID: plain.ID}
	if err = s.SaveRun(ctx, &process); err != nil {
		t.Fatal(err)
	}
	if gotProcess, loadErr := s.Run(ctx, process.ID); loadErr != nil || len(gotProcess.Containers) != 0 || gotProcess.DockerNote != "" {
		t.Fatalf("process run = %+v err=%v", gotProcess, loadErr)
	}
}

func TestStoreCatalogAndRunRoundTrip(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "state", "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Microsecond)
	p := domain.Project{ID: "p1", Name: "API", RootPath: t.TempDir(), CreatedAt: now, UpdatedAt: now}
	if err = s.SaveProject(ctx, &p); err != nil {
		t.Fatal(err)
	}
	collection := domain.Collection{ID: "col1", ProjectID: p.ID, Name: "Services", SortOrder: 1, CreatedAt: now, UpdatedAt: now}
	if err = s.SaveCollection(ctx, &collection); err != nil {
		t.Fatal(err)
	}
	c := domain.CommandDefinition{ID: "c1", ProjectID: p.ID, CollectionID: collection.ID, Description: "API service", CreatedBy: "test", DiscoverySource: "unit", Name: "serve", Command: "sleep 1", Cwd: p.RootPath, Kind: "service", ConcurrencyPolicy: "forbid", ExpectedPorts: []domain.ExpectedPort{{Port: 8080}}, CreatedAt: now, UpdatedAt: now}
	if err = s.SaveCommand(ctx, &c); err != nil {
		t.Fatal(err)
	}
	stack := domain.Stack{ID: "s1", ProjectID: p.ID, CollectionID: collection.ID, StableKey: "dev", Name: "dev", StartStrategy: "parallel", FailurePolicy: "continue", Members: []domain.StackMember{{CommandID: c.ID}}, CreatedAt: now, UpdatedAt: now}
	if err = s.SaveStack(ctx, &stack); err != nil {
		t.Fatal(err)
	}
	check := domain.CheckDefinition{ID: "check1", OwnerType: "stack", OwnerID: stack.ID, Name: "Remote health", Kind: "http", HTTPMethod: "GET", HTTPURL: "https://staging.example.com/health", HTTPScope: "remote", ExpectedStatus: []int{200}, TimeoutMS: 10000, Trigger: "manual", CreatedAt: now, UpdatedAt: now}
	if err = s.SaveCheck(ctx, &check); err != nil {
		t.Fatal(err)
	}
	storedCheck, err := s.Check(ctx, check.ID)
	if err != nil || storedCheck.HTTPScope != "remote" || storedCheck.HTTPURL != check.HTTPURL {
		t.Fatalf("stored check=%+v err=%v", storedCheck, err)
	}
	r := domain.Run{ID: "r1", ProjectID: p.ID, Label: "serve", Command: c.Command, Cwd: c.Cwd, Shell: "/bin/sh", Kind: "service", Source: "test", Status: domain.RunRunning, Readiness: domain.ReadinessWaiting, CreatedAt: now, ExpectedPorts: c.ExpectedPorts, PortVerifications: []domain.PortVerification{{Port: 8080, Before: "closed", After: "listening", Status: "verified", Confidence: "high", CheckedAt: now}}, Env: map[string]string{"HELLO": "world"}, CommandDefinitionID: c.ID}
	if err = s.SaveRun(ctx, &r); err != nil {
		t.Fatal(err)
	}
	got, err := s.Run(ctx, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.CommandDefinitionID != c.ID || got.ProjectID != p.ID || got.Env["HELLO"] != "world" || len(got.ExpectedPorts) != 1 || len(got.PortVerifications) != 1 || got.PortVerifications[0].Status != "verified" {
		t.Fatalf("unexpected run: %#v", got)
	}
	active, err := s.ActiveRunsForCommand(ctx, c.ID)
	if err != nil || len(active) != 1 {
		t.Fatalf("active=%v err=%v", active, err)
	}
	commands, err := s.Commands(ctx)
	if err != nil || len(commands) != 1 {
		t.Fatalf("commands=%v err=%v", commands, err)
	}
	filtered, err := s.CommandsFiltered(ctx, nil, &collection.ID)
	if err != nil || len(filtered) != 1 || filtered[0].Description != "API service" {
		t.Fatalf("filtered=%v err=%v", filtered, err)
	}
	global := ""
	filtered, err = s.CommandsFiltered(ctx, &global, nil)
	if err != nil || len(filtered) != 0 {
		t.Fatalf("global filter=%v err=%v", filtered, err)
	}
	collections, err := s.Collections(ctx, &p.ID)
	if err != nil || len(collections) != 1 {
		t.Fatalf("collections=%v err=%v", collections, err)
	}
	stacks, err := s.Stacks(ctx)
	if err != nil || len(stacks) != 1 || len(stacks[0].Members) != 1 {
		t.Fatalf("stacks=%v err=%v", stacks, err)
	}
}

func TestApplyCatalogDryRunIdempotencyAndRollback(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "apply.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	root := t.TempDir()
	bundle := CatalogBundle{
		Project:     domain.Project{Name: "Workspace", RootPath: root},
		Collections: []CatalogCollection{{Key: "services", Name: "Services"}},
		Commands:    []CatalogCommand{{Key: "api", CollectionKey: "services", Definition: domain.CommandDefinition{Name: "API", Command: "go run .", Cwd: root, Kind: "service", ConcurrencyPolicy: "forbid", Env: map[string]string{}}}},
		Stacks:      []CatalogStack{{Key: "internal", CollectionKey: "services", CommandKeys: []string{"api"}, Definition: domain.Stack{Name: "Internal", StartStrategy: "parallel", FailurePolicy: "continue"}}},
	}
	dry, err := s.ApplyCatalog(ctx, bundle, true)
	if err != nil || !dry.DryRun || len(dry.Created) != 4 {
		t.Fatalf("dry=%+v err=%v", dry, err)
	}
	projects, _ := s.Projects(ctx)
	if len(projects) != 0 {
		t.Fatalf("dry run mutated projects: %v", projects)
	}
	first, err := s.ApplyCatalog(ctx, bundle, false)
	if err != nil || len(first.Created) != 4 {
		t.Fatalf("first=%+v err=%v", first, err)
	}
	second, err := s.ApplyCatalog(ctx, bundle, false)
	if err != nil || len(second.Reused) != 4 || len(second.Created) != 0 {
		t.Fatalf("second=%+v err=%v", second, err)
	}
	projects, _ = s.Projects(ctx)
	if len(projects) != 1 {
		t.Fatalf("projects=%v", projects)
	}
	badRoot := t.TempDir()
	bad := CatalogBundle{Project: domain.Project{Name: "Bad", RootPath: badRoot}, Stacks: []CatalogStack{{Key: "broken", CommandKeys: []string{"missing"}, Definition: domain.Stack{Name: "Broken", StartStrategy: "parallel", FailurePolicy: "continue"}}}}
	result, err := s.ApplyCatalog(ctx, bad, false)
	var conflict *CatalogConflictError
	if !errors.As(err, &conflict) || len(result.Conflicts) != 1 {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	projects, _ = s.Projects(ctx)
	for _, p := range projects {
		if p.RootPath == badRoot {
			t.Fatal("conflicting transaction persisted project")
		}
	}
	if _, err = os.Stat(badRoot); err != nil {
		t.Fatal(err)
	}
}

func TestApplyCatalogResolvesStackDependencyKeys(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "dependency-apply.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	root := t.TempDir()
	bundle := CatalogBundle{
		Project: domain.Project{Name: "Workspace", RootPath: root},
		Commands: []CatalogCommand{
			{Key: "db", Definition: domain.CommandDefinition{Name: "DB", Command: "true", Cwd: root, Kind: "task", ConcurrencyPolicy: "allow"}},
			{Key: "api", Definition: domain.CommandDefinition{Name: "API", Command: "true", Cwd: root, Kind: "task", ConcurrencyPolicy: "allow"}},
		},
		Stacks: []CatalogStack{{Key: "app", Members: []CatalogStackMember{
			{CommandKey: "db", WaitFor: "exit", WaitTimeoutMS: 12000},
			{CommandKey: "api", DependsOnKeys: []string{"db"}, WaitFor: "ready", WaitTimeoutMS: 45000},
		}, Definition: domain.Stack{Name: "Application", StartStrategy: "parallel", FailurePolicy: "stop"}}},
	}
	if _, err = s.ApplyCatalog(ctx, bundle, false); err != nil {
		t.Fatal(err)
	}
	stacks, err := s.Stacks(ctx)
	if err != nil || len(stacks) != 1 || len(stacks[0].Members) != 2 {
		t.Fatalf("stacks=%+v err=%v", stacks, err)
	}
	if stacks[0].Members[1].DependsOn[0] != stacks[0].Members[0].CommandID || stacks[0].Members[1].WaitFor != "ready" || stacks[0].Members[1].WaitTimeoutMS != 45000 {
		t.Fatalf("resolved members=%+v", stacks[0].Members)
	}
}

func TestHTTPCollectionsCRUDAndStackUnbind(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "http-collections.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	now := time.Now().UTC()
	command := domain.CommandDefinition{ID: "cmd-http", Name: "API", Command: "true", Cwd: t.TempDir(), Kind: "task", ConcurrencyPolicy: "allow", CreatedAt: now, UpdatedAt: now}
	if err = s.SaveCommand(ctx, &command); err != nil {
		t.Fatal(err)
	}
	stack := domain.Stack{ID: "stack-http", Name: "API", StartStrategy: "parallel", FailurePolicy: "continue", Members: []domain.StackMember{{CommandID: command.ID}}, CreatedAt: now, UpdatedAt: now}
	if err = s.SaveStack(ctx, &stack); err != nil {
		t.Fatal(err)
	}
	project := domain.Project{ID: "project-http", Name: "Hotel", RootPath: t.TempDir(), CreatedAt: now, UpdatedAt: now}
	if err = s.SaveProject(ctx, &project); err != nil {
		t.Fatal(err)
	}
	stack.ProjectID = project.ID
	if err = s.SaveStack(ctx, &stack); err != nil {
		t.Fatal(err)
	}
	collection := domain.HTTPCollection{ID: "http-col", Name: "Hotel Meta API", ProjectID: project.ID, StackID: stack.ID, SortOrder: 0, CreatedAt: now, UpdatedAt: now}
	if err = s.SaveHTTPCollection(ctx, &collection); err != nil {
		t.Fatal(err)
	}
	request := domain.HTTPRequest{ID: "http-req", CollectionID: collection.ID, Name: "Health", Method: "GET", URL: "{{API_URL}}/health", TimeoutMS: 5000, CreatedAt: now, UpdatedAt: now}
	if err = s.SaveHTTPRequest(ctx, &request); err != nil {
		t.Fatal(err)
	}
	request.Body = `{"q":"ist"}`
	request.BodyTemplates = []domain.HTTPBodyTemplate{
		{ID: "search", Name: "Search", Body: `{"q":"ist"}`},
		{ID: "detail", Name: "Detail", Body: `{"id":1}`},
	}
	request.ActiveBodyID = "search"
	if err = s.SaveHTTPRequest(ctx, &request); err != nil {
		t.Fatal(err)
	}
	stored, err := s.HTTPRequest(ctx, request.ID)
	if err != nil || stored.ActiveBodyID != "search" || len(stored.BodyTemplates) != 2 || stored.BodyTemplates[1].Body != `{"id":1}` {
		t.Fatalf("body templates: %+v err=%v", stored, err)
	}
	request.PreScript = "package hook\nfunc Pre(req *Request) error { return nil }\n"
	request.PostScript = "package hook\nfunc Post(req *Request, res *Response) error { return nil }\n"
	if err = s.SaveHTTPRequest(ctx, &request); err != nil {
		t.Fatal(err)
	}
	stored, err = s.HTTPRequest(ctx, request.ID)
	if err != nil || stored.PreScript != request.PreScript || stored.PostScript != request.PostScript {
		t.Fatalf("scripts: %+v err=%v", stored, err)
	}
	legacy := domain.HTTPRequest{ID: "http-req-legacy", CollectionID: collection.ID, Name: "Legacy", Method: "POST", URL: "{{API_URL}}/search", Body: `{"legacy":true}`, TimeoutMS: 5000, CreatedAt: now, UpdatedAt: now}
	if err = s.SaveHTTPRequest(ctx, &legacy); err != nil {
		t.Fatal(err)
	}
	stored, err = s.HTTPRequest(ctx, legacy.ID)
	if err != nil || stored.ActiveBodyID != domain.DefaultHTTPBodyTemplateID || len(stored.BodyTemplates) != 1 || stored.BodyTemplates[0].Body != `{"legacy":true}` {
		t.Fatalf("legacy body hydrates default template: %+v err=%v", stored, err)
	}
	got, err := s.HTTPCollection(ctx, collection.ID)
	if err != nil || got.StackID != stack.ID || got.ProjectID != project.ID || len(got.Requests) != 2 {
		t.Fatalf("collection=%+v err=%v", got, err)
	}
	if got.Requests[0].URL != request.URL && got.Requests[1].URL != request.URL {
		t.Fatalf("collection requests=%+v", got.Requests)
	}
	if err = s.DeleteStack(ctx, stack.ID); err != nil {
		t.Fatal(err)
	}
	got, err = s.HTTPCollection(ctx, collection.ID)
	if err != nil || got.StackID != "" {
		t.Fatalf("unbind after stack delete: %+v err=%v", got, err)
	}
	if err = s.DeleteHTTPCollection(ctx, collection.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.HTTPRequest(ctx, request.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cascade delete request: %v", err)
	}
}

// Sürücü, iptal edilen bir sorgudan sonra bağlantıyı atıp yenisini açar.
// Yeni bağlantı da busy_timeout ve foreign_keys ile gelmeli.
func TestReplacementConnectionKeepsPragmas(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "pragmas.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.db.SetMaxIdleConns(0) // her sorgu yeni bağlantıyla koşsun
	var busy, fk int
	if err := s.db.QueryRow(`PRAGMA busy_timeout`).Scan(&busy); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow(`PRAGMA foreign_keys`).Scan(&fk); err != nil {
		t.Fatal(err)
	}
	if busy != 5000 || fk != 1 {
		t.Fatalf("busy_timeout=%d foreign_keys=%d", busy, fk)
	}
}

// Liste penceresi yalnız bitmiş çalışmalara uygulanır: eski ama hâlâ çalışan Run'lar
// limitin dışında kalsa da listede görünmeli, yoksa arayüz çalışan sayısını eksik gösterir.
func TestRunsFilteredKeepsActiveRunsOutsideTheLimit(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "w.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	ctx := context.Background()
	now := time.Now().UTC()
	runs := []domain.Run{
		{ID: "run_old_active", Status: domain.RunRunning, CreatedAt: now.Add(-3 * time.Hour)},
		{ID: "run_old_done", Status: domain.RunCompleted, CreatedAt: now.Add(-2 * time.Hour)},
		{ID: "run_new_done", Status: domain.RunCompleted, CreatedAt: now.Add(-time.Hour)},
		{ID: "run_old_test", Status: domain.RunRunning, CreatedAt: now.Add(-4 * time.Hour), Test: true},
	}
	for i := range runs {
		runs[i].Label, runs[i].Command, runs[i].Cwd, runs[i].Kind = "x", "x", "/tmp", "task"
		if err = s.SaveRun(ctx, &runs[i]); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.RunsFiltered(ctx, 1, false)
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 0, len(got))
	for _, r := range got {
		ids = append(ids, r.ID)
	}
	if strings.Join(ids, ",") != "run_new_done,run_old_active" {
		t.Errorf("en yeni 1 kayıt + test dışı aktif Run beklenir, en yeni önce: %v", ids)
	}
	all, _ := s.RunsFiltered(ctx, 1, true)
	if len(all) != 3 {
		t.Errorf("include_test ile test işaretli aktif Run da gelmeli: %d", len(all))
	}
}
