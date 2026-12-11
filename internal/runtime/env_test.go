package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

func TestStackStartInjectsNamedEnvironment(t *testing.T) {
	m, s := testManager(t, 100*time.Millisecond)
	ctx := context.Background()
	if err := s.SaveEnvironmentLibrary(ctx, domain.EnvironmentLibrary{
		Names:  []string{"local", "prod"},
		Keys:   []string{"API_URL"},
		Values: map[string]map[string]string{"API_URL": {"local": "http://lib-local", "prod": "http://lib-prod"}},
	}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	command := domain.CommandDefinition{ID: "env-api", Name: "API", Command: "true", Cwd: t.TempDir(), Kind: "task", ConcurrencyPolicy: "allow", Env: map[string]string{"API_URL": "http://command", "PATH_MARK": "cmd"}, CreatedAt: now, UpdatedAt: now}
	if err := s.SaveCommand(ctx, &command); err != nil {
		t.Fatal(err)
	}
	stack := domain.Stack{
		ID:            "env-stack",
		Name:          "Hotel meta",
		StartStrategy: "parallel",
		FailurePolicy: "continue",
		Environment:   "local",
		Env:           map[string]map[string]string{"API_URL": {"prod": "http://stack-prod"}, "FEATURE": {"prod": "1"}},
		VisibleIn:     []string{"focus-workspace"},
		Members:       []domain.StackMember{{CommandID: command.ID, Env: map[string]string{"DEBUG": "1"}}},
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := s.SaveStack(ctx, &stack); err != nil {
		t.Fatal(err)
	}
	solo, err := m.StartCommandWithParameters(ctx, command.ID, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if solo.Env["API_URL"] != "http://command" {
		t.Fatalf("solo start must keep command env: %#v", solo.Env)
	}
	if _, ok := solo.Env["FEATURE"]; ok {
		t.Fatalf("solo start injected stack extra: %#v", solo.Env)
	}
	_ = waitInactive(t, s, solo.ID)

	runs, err := m.StartStackMembersWithPrerequisites(ctx, stack.ID, nil, nil, false, "prod")
	if err != nil || len(runs) != 1 {
		t.Fatalf("stack start runs=%+v err=%v", runs, err)
	}
	got := runs[0]
	if got.Env["API_URL"] != "http://stack-prod" {
		t.Fatalf("named env merge=%#v", got.Env)
	}
	if got.Env["FEATURE"] != "1" || got.Env["DEBUG"] != "1" || got.Env["PATH_MARK"] != "cmd" {
		t.Fatalf("overlay missing: %#v", got.Env)
	}
	saved, err := s.Stack(ctx, stack.ID)
	if err != nil || saved.Environment != "prod" || saved.Members[0].Environment != "" {
		t.Fatalf("persisted switch=%+v err=%v", saved, err)
	}
	_ = waitInactive(t, s, got.ID)
}

func TestStackMemberPinSelectsLibraryColumn(t *testing.T) {
	m, s := testManager(t, 100*time.Millisecond)
	ctx := context.Background()
	if err := s.SaveEnvironmentLibrary(ctx, domain.EnvironmentLibrary{
		Names:  []string{"local", "prod"},
		Keys:   []string{"API_URL"},
		Values: map[string]map[string]string{"API_URL": {"local": "http://lib-local", "prod": "http://lib-prod"}},
	}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	command := domain.CommandDefinition{ID: "pin-api", Name: "API", Command: "true", Cwd: t.TempDir(), Kind: "task", ConcurrencyPolicy: "allow", CreatedAt: now, UpdatedAt: now}
	if err := s.SaveCommand(ctx, &command); err != nil {
		t.Fatal(err)
	}
	stack := domain.Stack{
		ID:            "pin-stack",
		Name:          "Pinned",
		StartStrategy: "parallel",
		FailurePolicy: "continue",
		Environment:   "prod",
		Members:       []domain.StackMember{{CommandID: command.ID, Environment: "local"}},
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := s.SaveStack(ctx, &stack); err != nil {
		t.Fatal(err)
	}
	runs, err := m.StartStack(ctx, stack.ID)
	if err != nil || len(runs) != 1 || runs[0].Env["API_URL"] != "http://lib-local" {
		t.Fatalf("pin column runs=%+v err=%v", runs, err)
	}
	_ = waitInactive(t, s, runs[0].ID)
}

func TestCleanEnvRunSeesOnlyAllowedHostVariables(t *testing.T) {
	m, s := testManager(t, 100*time.Millisecond)
	t.Setenv("ANTHROPIC_API_KEY", "must-not-leak")
	t.Setenv("DB_NAME", "from-host")
	t.Setenv("DOCKER_CONTEXT", "orbstack")
	ctx := context.Background()
	run, err := m.Start(ctx, domain.StartSpec{Command: "env", Cwd: t.TempDir(), Kind: "task", CleanEnv: true, Env: map[string]string{"DOCKER_HOST": "unix:///x.sock"}})
	if err != nil {
		t.Fatal(err)
	}
	_ = waitInactive(t, s, run.ID)
	out, err := m.Log(ctx, run.ID, "combined", 200)
	if err != nil {
		t.Fatal(err)
	}
	for _, leaked := range []string{"ANTHROPIC_API_KEY", "must-not-leak", "DB_NAME", "from-host"} {
		if strings.Contains(out, leaked) {
			t.Errorf("temiz ortam ana makine değişkenini sızdırdı (%s): %s", leaked, out)
		}
	}
	for _, want := range []string{"PATH=", "HOME=", "DOCKER_HOST=unix:///x.sock", "DOCKER_CONTEXT=orbstack"} {
		if !strings.Contains(out, want) {
			t.Errorf("%s bekleniyordu: %s", want, out)
		}
	}
	// Sıradan çalıştırma ana makine ortamını görmeye devam eder.
	plain, err := m.Start(ctx, domain.StartSpec{Command: "env", Cwd: t.TempDir(), Kind: "task"})
	if err != nil {
		t.Fatal(err)
	}
	_ = waitInactive(t, s, plain.ID)
	if out, _ = m.Log(ctx, plain.ID, "combined", 500); !strings.Contains(out, "ANTHROPIC_API_KEY=must-not-leak") {
		t.Errorf("sıradan çalıştırma etkilenmemeli: %s", out)
	}
}

func TestPackageEnvReachesTheProcessButNeverTheRunRecord(t *testing.T) {
	m, s := testManager(t, 100*time.Millisecond)
	ctx := context.Background()
	m.SetPackageEnvResolver(func(_ context.Context, ids []string) (map[string]string, error) {
		if len(ids) != 1 || ids[0] != "abc123" {
			return nil, fmt.Errorf("bilinmeyen örnek %v", ids)
		}
		return map[string]string{"DATABASE_URL": "postgres://app:s3cr3tpw@127.0.0.1:5432/app", "PGPORT": "5432"}, nil
	})
	now := time.Now().UTC()
	command := domain.CommandDefinition{ID: "pkg-env", Name: "Çevre", Command: "env", Cwd: t.TempDir(), Kind: "task", ConcurrencyPolicy: "allow", PackageEnv: []string{"abc123"}, CreatedAt: now, UpdatedAt: now}
	if err := s.SaveCommand(ctx, &command); err != nil {
		t.Fatal(err)
	}
	run, err := m.StartCommand(ctx, command.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	done := waitInactive(t, s, run.ID)
	out, _ := m.Log(ctx, run.ID, "combined", 500)
	if !strings.Contains(out, "DATABASE_URL=postgres://app:s3cr3tpw@127.0.0.1:5432/app") || !strings.Contains(out, "PGPORT=5432") {
		t.Fatalf("süreç package_env'i görmeli: %s", out)
	}
	// Run kaydında ve komut tanımında değer yok; yalnız örnek kimliği saklanır.
	encoded, _ := json.Marshal(done)
	stored, _ := s.Command(ctx, command.ID)
	storedJSON, _ := json.Marshal(stored)
	if strings.Contains(string(encoded), "s3cr3tpw") || strings.Contains(string(storedJSON), "s3cr3tpw") || len(done.Env) != 0 || len(stored.PackageEnv) != 1 {
		t.Errorf("değer kaydedilmemeli: %s %s", encoded, storedJSON)
	}
	// Çözümlenemeyen kimlik başlatmayı durdurur; çözümleyici yoksa da.
	command.PackageEnv = []string{"yok"}
	_ = s.SaveCommand(ctx, &command)
	if _, err = m.StartCommand(ctx, command.ID, ""); err == nil || !strings.Contains(err.Error(), "bilinmeyen örnek") {
		t.Errorf("bilinmeyen örnek: %v", err)
	}
	m.SetPackageEnvResolver(nil)
	if _, err = m.StartCommand(ctx, command.ID, ""); err == nil || !strings.Contains(err.Error(), "yapılandırılmadı") {
		t.Errorf("çözümleyici yok: %v", err)
	}
}

func TestInjectedSecretsAreMaskedInTheRunLogs(t *testing.T) {
	m, s := testManager(t, 100*time.Millisecond)
	ctx := context.Background()
	const secret = "s3cr3tpw/with space"
	m.SetPackageEnvResolver(func(_ context.Context, _ []string) (map[string]string, error) {
		return map[string]string{"DATABASE_URL": "postgres://app:s3cr3tpw%2Fwith+space@127.0.0.1:5432/app", "PGPASSWORD": secret}, nil
	})
	m.SetSecretValuesProvider(func() []string { return []string{secret} })
	now := time.Now().UTC()
	// printenv, stderr, iki parçaya bölünmüş yazma ve URL kodlu biçim: hiçbirinde değer kalmamalı.
	script := `printenv DATABASE_URL PGPASSWORD; printenv PGPASSWORD >&2; printf 's3cr3tpw/with'; sleep 0.3; printf ' space\n'; printf 'url=%s\n' 's3cr3tpw%2Fwith%20space'`
	command := domain.CommandDefinition{ID: "mask-env", Name: "Maske", Command: script, Cwd: t.TempDir(), Kind: "task", ConcurrencyPolicy: "allow", PackageEnv: []string{"pk_1"}, CreatedAt: now, UpdatedAt: now}
	if err := s.SaveCommand(ctx, &command); err != nil {
		t.Fatal(err)
	}
	run, err := m.StartCommand(ctx, command.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	_ = waitInactive(t, s, run.ID)
	for _, stream := range []string{"combined", "stdout", "stderr"} {
		out, _ := m.Log(ctx, run.ID, stream, 500)
		for _, leaked := range []string{secret, "s3cr3tpw%2Fwith", "s3cr3tpw/with", "with+space"} {
			if strings.Contains(out, leaked) {
				t.Errorf("%s akışında gizli değer var (%q): %s", stream, leaked, out)
			}
		}
		if stream == "combined" && strings.Count(out, maskText) < 4 {
			t.Errorf("maske işareti beklenir: %s", out)
		}
	}
	// Bağlı değilken ya da gizli değer yokken çıktı olduğu gibi kalır.
	m.SetSecretValuesProvider(nil)
	plain, err := m.Start(ctx, domain.StartSpec{Command: "echo s3cr3tpw/with space", Cwd: t.TempDir(), Kind: "task"})
	if err != nil {
		t.Fatal(err)
	}
	_ = waitInactive(t, s, plain.ID)
	if out, _ := m.Log(ctx, plain.ID, "combined", 50); !strings.Contains(out, "s3cr3tpw/with space") {
		t.Errorf("sağlayıcı yokken çıktı değişmemeli: %s", out)
	}
}

func TestPathWithBinaryDirPrependsOnce(t *testing.T) {
	if got := pathWithBinaryDir("/opt/orb/bin/docker", "/usr/bin:/bin"); got != "/opt/orb/bin:/usr/bin:/bin" {
		t.Errorf("%s", got)
	}
	if got := pathWithBinaryDir("/usr/bin/docker", "/usr/bin:/bin"); got != "/usr/bin:/bin" {
		t.Errorf("zaten varsa değişmemeli: %s", got)
	}
	if got := pathWithBinaryDir("/opt/orb/bin/docker", ""); got != "/opt/orb/bin" {
		t.Errorf("%s", got)
	}
}
