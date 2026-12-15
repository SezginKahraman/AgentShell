package marketplace

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agentshell/agentshell/internal/domain"
)

// readyDockerInstance ham imaj örneğini kurar ve hazır olmasını bekler.
func (eh *extHarness) readyDockerInstance(params map[string]string) domain.PackageInstance {
	eh.t.Helper()
	eh.hub.setTags("library/redis", hubTagsJSON("7.4.1-alpine", digestRedis))
	// Gizli görünen ENV değerleri istekle gönderilemez (ajan yolu); kullanıcı onayda panelden girer.
	requested := map[string]string{}
	approvedParams := map[string]string{}
	for k, v := range params {
		if k == "ENV" {
			approvedParams[k] = v
		} else {
			requested[k] = v
		}
	}
	install, err := eh.svc.RequestInstall(eh.ctx, InstallRequest{Name: "dockerhub/library/redis", Params: requested, RequestedBy: "agent-1"})
	if err != nil {
		eh.t.Fatal(err)
	}
	approved, err := eh.svc.Approve(eh.ctx, install.ID, ApproveInput{Params: approvedParams})
	if err != nil {
		eh.t.Fatal(err)
	}
	instance := eh.waitDone(approved.ID)
	if instance.Status != domain.PackageReady {
		eh.t.Fatalf("%+v", instance)
	}
	return instance
}

func TestRecipeFromARawImageInstanceWritesAValidLocalRecipeWithoutSecretValues(t *testing.T) {
	eh := newExtHarness(t, SourceDockerHub)
	const secretValue = "cok-gizli-parola-98765"
	instance := eh.readyDockerInstance(map[string]string{"PORTS": "6379:6379\n127.0.0.1:5353:53/udp", "ENV": "LOG_LEVEL=debug\nREDIS_PASSWORD=" + secretValue + "\nCLIENT_SECRET=" + secretValue, "VOLUME_PATH": "/data"})
	instancesBefore, _ := eh.repo.PackageInstances(eh.ctx)
	result, err := eh.svc.RecipeFromInstance(eh.ctx, instance.ID, "acme/redis-dev")
	if err != nil {
		t.Fatal(err)
	}
	if result.Name != "acme/redis-dev" || result.Source != SourceLocal || result.Message != "Tarif Yerel kaynağa yazıldı; kurmak için kullanıcı onayı gerekir." {
		t.Fatalf("%+v", result)
	}
	dir := filepath.Join(eh.local, "acme-redis-dev")
	for _, file := range []string{"agentshell-package.yaml", "compose.yaml", "README.md"} {
		if _, statErr := os.Stat(filepath.Join(dir, file)); statErr != nil {
			t.Errorf("%s yazılmalı: %v", file, statErr)
		}
	}
	if problems := Validate(dir); len(problems) != 0 {
		t.Fatalf("yazılan bildirim doğrulayıcıdan geçmeli: %v", problems)
	}
	// Gizli değer hiçbir dosyada yok.
	_ = filepath.Walk(dir, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr == nil && !info.IsDir() {
			if data, _ := os.ReadFile(path); strings.Contains(string(data), secretValue) {
				t.Errorf("gizli değer %s içinde", path)
			}
		}
		return nil
	})
	detail, err := eh.registry.Describe(eh.ctx, "acme/redis-dev", SourceLocal, "")
	if err != nil || !detail.Valid || !detail.Verified || detail.Source != SourceLocal {
		t.Fatalf("Yerel'de görünmeli: %+v %v", detail.Result, err)
	}
	pkg := detail.Manifest
	level, _ := paramByName(pkg, "LOG_LEVEL")
	password, _ := paramByName(pkg, "ENV_REDIS_PASSWORD")
	client, _ := paramByName(pkg, "ENV_CLIENT_SECRET")
	if level.Type != ParamString || level.Default != "debug" || level.IsRequired() {
		t.Errorf("ENV değeri varsayılan olmalı: %+v", level)
	}
	for _, secret := range []Parameter{password, client} {
		if secret.Type != ParamSecret || secret.Default != nil || secret.Generate {
			t.Errorf("gizli görünen anahtar varsayılansız gizli parametre olmalı: %+v", secret)
		}
	}
	app := pkg.Provides[0].App
	if len(app.Ready) != 1 || app.Ready[0].Kind != ReadyTCP || app.Ready[0].Port != 6379 || app.Connection["PORT_6379"] != "${port:app:6379}" || len(app.Connection) != 1 {
		t.Errorf("ilk eşlenen tcp portunda hazır olma denetimi: %+v", app)
	}
	compose, _ := os.ReadFile(filepath.Join(dir, "compose.yaml"))
	for _, want := range []string{"image: library/redis@" + digestRedis, "127.0.0.1:6379:6379", "127.0.0.1:5353:53/udp", "data:/data", "LOG_LEVEL: ${LOG_LEVEL}", "REDIS_PASSWORD: ${ENV_REDIS_PASSWORD}"} {
		if !strings.Contains(string(compose), want) {
			t.Errorf("%s yok: %s", want, compose)
		}
	}
	// Hiçbir şey kurulmaz, yayınlanmaz: örnek sayısı aynı.
	if after, _ := eh.repo.PackageInstances(eh.ctx); len(after) != len(instancesBefore) {
		t.Errorf("tarife çevirmek kurulum yapmamalı: %d -> %d", len(instancesBefore), len(after))
	}
	// Yerel tariften kurulur (gizli değerleri kullanıcı panelde girer).
	install, err := eh.svc.RequestInstall(eh.ctx, InstallRequest{Name: "acme/redis-dev", Source: SourceLocal})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = eh.svc.Approve(eh.ctx, install.ID, ApproveInput{}); err == nil {
		t.Error("gizli parametre girilmeden kurulamaz")
	}
	approved, err := eh.svc.Approve(eh.ctx, install.ID, ApproveInput{Secrets: map[string]string{"ENV_REDIS_PASSWORD": "yeni-parola-12345", "ENV_CLIENT_SECRET": "yeni-sir-12345"}})
	if err != nil {
		t.Fatal(err)
	}
	installed := eh.waitDone(approved.ID)
	if installed.Status != domain.PackageReady || installed.Source != SourceLocal || installed.Version != "1.0.0" {
		t.Errorf("%+v", installed)
	}
}

func TestRecipeNeverOverwritesAnExistingNameOrDirectory(t *testing.T) {
	eh := newExtHarness(t, SourceDockerHub)
	instance := eh.readyDockerInstance(nil)
	if _, err := eh.svc.RecipeFromInstance(eh.ctx, instance.ID, "acme/redis-dev"); err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(eh.local, "acme-redis-dev", "agentshell-package.yaml")
	before, _ := os.ReadFile(manifest)
	if _, err := eh.svc.RecipeFromInstance(eh.ctx, instance.ID, "acme/redis-dev"); !errors.Is(err, ErrRecipeExists) {
		t.Fatalf("%v", err)
	}
	if after, _ := os.ReadFile(manifest); string(after) != string(before) {
		t.Error("var olan tarif değişmemeli")
	}
	// Başka bir kaynaktaki (yerleşik) ad da kullanılamaz; klasör adı çakışması da.
	if _, err := eh.svc.RecipeFromInstance(eh.ctx, instance.ID, "agentshell/redis"); err == nil {
		t.Error("agentshell/ ayrılmıştır")
	}
	if err := os.MkdirAll(filepath.Join(eh.local, "acme-baska"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := eh.svc.RecipeFromInstance(eh.ctx, instance.ID, "acme/baska"); !errors.Is(err, ErrRecipeExists) {
		t.Errorf("%v", err)
	}
	for _, bad := range []string{"", "yalin", "Acme/Redis", "acme/redis/dev", "dockerhub/x", "mcpregistry/x", "../etc/passwd", "acme/../x"} {
		if _, err := eh.svc.RecipeFromInstance(eh.ctx, instance.ID, bad); err == nil {
			t.Errorf("%q reddedilmeli", bad)
		}
	}
	entries, _ := os.ReadDir(eh.local)
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".tarif-") {
			t.Errorf("geçici klasör kalmamalı: %s", entry.Name())
		}
	}
}

func TestRecipeIsRefusedForNonRawImageOrNotReadyInstances(t *testing.T) {
	eh := newExtHarness(t, SourceDockerHub)
	builtin := eh.approve(eh.request("agentshell/postgres", nil).ID, ApproveInput{})
	if _, err := eh.svc.RecipeFromInstance(eh.ctx, builtin.ID, "acme/pg"); !errors.Is(err, ErrRecipeNotAllowed) {
		t.Errorf("dockerhub olmayan örnek: %v", err)
	}
	instance := eh.readyDockerInstance(nil)
	instance.Status = domain.PackageNotReady
	if err := eh.repo.SavePackageInstance(eh.ctx, &instance); err != nil {
		t.Fatal(err)
	}
	if _, err := eh.svc.RecipeFromInstance(eh.ctx, instance.ID, "acme/redis-dev"); !errors.Is(err, ErrRecipeNotAllowed) {
		t.Errorf("hazır olmayan örnek: %v", err)
	}
	if _, err := eh.svc.RecipeFromInstance(eh.ctx, "pk_yok", "acme/redis-dev"); !errors.Is(err, ErrUnknownInstance) {
		t.Errorf("%v", err)
	}
	if _, err := os.Stat(filepath.Join(eh.local, "acme-redis-dev")); !os.IsNotExist(err) {
		t.Errorf("reddedilen istek dosya yazmamalı: %v", err)
	}
}
