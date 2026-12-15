package marketplace

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

func (eh *extHarness) mcpDescribe(name string) Detail {
	eh.t.Helper()
	detail, err := eh.registry.Describe(eh.ctx, name, SourceMCPRegistry, "")
	if err != nil {
		eh.t.Fatal(err)
	}
	return detail
}

func paramByName(pkg *Package, name string) (Parameter, bool) {
	for _, p := range pkg.Parameters {
		if p.Name == name {
			return p, true
		}
	}
	return Parameter{}, false
}

func TestAnNPMServerMapsToNpxWithArgumentsEnvAndParametersAndIsGatedOnDemand(t *testing.T) {
	eh := newExtHarness(t, SourceMCPRegistry)
	eh.mcp.setBody(registryList(serverNPM))
	detail := eh.mcpDescribe("mcpregistry/io.example.tools/notes-server")
	if !detail.Valid || !detail.Installable || detail.Verified || detail.Version != "1.4.2" || detail.Source != SourceMCPRegistry || detail.SourceLabel != "Topluluk (doğrulanmamış)" {
		t.Fatalf("%+v problems=%v", detail.Result, detail.Problems)
	}
	capability := detail.Manifest.Provides[0]
	mcp := capability.MCP
	if capability.Type != CapMCP || capability.ID != "notes-server" || mcp.Transport != "stdio" || mcp.Command != "npx" {
		t.Fatalf("%+v %+v", capability, mcp)
	}
	wantArgs := []string{"-y", "@example/notes-mcp@1.4.2", "--mode", "safe", "${FOLDER}"}
	if strings.Join(mcp.Args, "|") != strings.Join(wantArgs, "|") {
		t.Errorf("argümanlar: %v", mcp.Args)
	}
	// Doğrulanmamış MCP güvenliği: on_demand ve her araç onaylı.
	if mcp.Expose != "on_demand" || len(mcp.Tools.Writes) != 1 || mcp.Tools.Writes[0] != "*" {
		t.Errorf("%+v", mcp)
	}
	for _, tool := range []string{"read_note", "delete_everything", "x"} {
		if !writesTool(mcp.Tools.Writes, tool) {
			t.Errorf("writes: [\"*\"] her aracı kapsamalı: %s", tool)
		}
	}
	token, ok := paramByName(detail.Manifest, "NOTES_API_TOKEN")
	if !ok || token.Type != ParamSecret || !token.IsRequired() || token.Default != nil || mcp.Env["NOTES_API_TOKEN"] != "${NOTES_API_TOKEN}" {
		t.Errorf("gizli ortam değişkeni gizli parametre olmalı: %+v env=%v", token, mcp.Env)
	}
	region, _ := paramByName(detail.Manifest, "NOTES_REGION")
	if region.Type != ParamString || region.Default != "eu" || region.IsRequired() {
		t.Errorf("%+v", region)
	}
	folder, _ := paramByName(detail.Manifest, "FOLDER")
	if folder.Default != "notes" || folder.Description != "Notların klasörü" {
		t.Errorf("değişken parametreye eşlenmeli: %+v", folder)
	}
	// Gereksinim ve izin: npx PATH'te olmalı, yalnız npx çalıştırılır.
	if strings.Join(detail.Manifest.Requires.Binaries, ",") != "npx" || strings.Join(detail.Manifest.Permissions.Exec, ",") != "npx" {
		t.Errorf("%+v %+v", detail.Manifest.Requires, detail.Manifest.Permissions)
	}
	if problems := Validate(detail.Dir); len(problems) != 0 {
		t.Errorf("üretilen paket doğrulayıcıdan geçmeli: %v", problems)
	}
	// Gizli değer argümanda/adreste yok; kayıtta yalnız başvuru var.
	record, err := renderConnector(domain.PackageInstance{ID: "pk_x"}, detail.Dir, capability, &ResolvedParams{Values: map[string]string{"NOTES_API_TOKEN": "gizli-deger-12345", "NOTES_REGION": "eu", "FOLDER": "notes"}, SecretNames: []string{"NOTES_API_TOKEN"}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(record.Args, " "), "gizli-deger") || record.Env["NOTES_API_TOKEN"] != "${NOTES_API_TOKEN}" || record.Expose != "on_demand" || len(record.Writes) != 1 || record.Writes[0] != "*" {
		t.Errorf("%+v", record)
	}
}

func TestPyPIAndOCIAndRemoteServersMapToTheirTransports(t *testing.T) {
	eh := newExtHarness(t, SourceMCPRegistry)
	eh.mcp.setBody(registryList(serverPyPI, serverOCI, serverRemote))
	py := eh.mcpDescribe("mcpregistry/io.example.tools/pdf-server").Manifest.Provides[0].MCP
	if py.Command != "uvx" || strings.Join(py.Args, "|") != "pdf-mcp==0.3.0" || py.Transport != "stdio" {
		t.Errorf("%+v", py)
	}
	oci := eh.mcpDescribe("mcpregistry/io.example.tools/db-server")
	ociMCP := oci.Manifest.Provides[0].MCP
	if ociMCP.Command != "docker" || strings.Join(ociMCP.Args, " ") != "run -i --rm -e DB_PASSWORD -e DB_NAME ghcr.io/example/db-mcp:2.0.1" {
		t.Errorf("oci: %+v", ociMCP)
	}
	if strings.Join(oci.Manifest.Requires.Binaries, ",") != "docker" {
		t.Errorf("%+v", oci.Manifest.Requires)
	}
	if p, _ := paramByName(oci.Manifest, "DB_PASSWORD"); p.Type != ParamSecret || ociMCP.Env["DB_PASSWORD"] != "${DB_PASSWORD}" {
		t.Errorf("oci gizli değer ortamdan aktarılır, argv'de olmaz: %+v %v", p, ociMCP.Env)
	}
	remote := eh.mcpDescribe("mcpregistry/io.example.cloud/search-server")
	http := remote.Manifest.Provides[0].MCP
	if http.Transport != "http" || http.URL != "https://mcp.example.test/v1/mcp" || http.Command != "" || http.Headers["X-Tenant"] != "genel" {
		t.Fatalf("%+v", http)
	}
	if p, ok := paramByName(remote.Manifest, "HEADER_X_API_KEY"); !ok || p.Type != ParamSecret || http.Headers["X-API-Key"] != "${HEADER_X_API_KEY}" {
		t.Errorf("gizli başlık gizli parametre olmalı (http-mcp gibi): %+v %v", p, http.Headers)
	}
	if strings.Join(remote.Manifest.Permissions.Network, ",") != "mcp.example.test" || len(remote.Manifest.Requires.Binaries) != 0 {
		t.Errorf("%+v %+v", remote.Manifest.Permissions, remote.Manifest.Requires)
	}
	for _, name := range []string{"mcpregistry/io.example.tools/pdf-server", "mcpregistry/io.example.tools/db-server", "mcpregistry/io.example.cloud/search-server"} {
		detail := eh.mcpDescribe(name)
		if problems := Validate(detail.Dir); len(problems) != 0 {
			t.Errorf("%s: %v", name, problems)
		}
	}
}

func TestSSEOnlyUnknownRegistryAndUnsupportedArgumentsAreListedButNotInstallable(t *testing.T) {
	eh := newExtHarness(t, SourceMCPRegistry)
	eh.mcp.setBody(registryList(serverSSE, serverUnknown, serverBadArg, serverNPM))
	out, err := eh.registry.SearchAll(eh.ctx, "sunucu", Filters{Source: SourceMCPRegistry})
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]Result{}
	for _, r := range out.Results {
		byName[r.Name] = r
	}
	want := map[string]string{
		"mcpregistry/io.example.cloud/legacy-server": "Desteklenmeyen sunucu türü",
		"mcpregistry/io.example.tools/nuget-server":  "Desteklenmeyen sunucu türü",
		"mcpregistry/io.example.tools/args-server":   "Desteklenmeyen argüman biçimi",
	}
	for name, reason := range want {
		r, ok := byName[name]
		if !ok {
			t.Fatalf("%s listelenmeli: %v", name, resultNames(out.Results))
		}
		if r.Installable || !r.Valid || len(r.Capabilities) != 1 || r.Capabilities[0].Installable || r.Capabilities[0].Note != reason {
			t.Errorf("%s: %+v", name, r)
		}
		// Kurulum isteği reddedilir ve nedeni söyler.
		if _, err := eh.svc.RequestInstall(eh.ctx, InstallRequest{Name: name, Source: SourceMCPRegistry}); !errors.Is(err, ErrNotInstallable) || !strings.Contains(err.Error(), reason) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if r := byName["mcpregistry/io.example.tools/notes-server"]; !r.Installable || !r.Valid || r.Digest == "" {
		t.Errorf("%+v", r)
	}
	for _, r := range out.Results {
		if r.Source != SourceMCPRegistry || r.Verified {
			t.Errorf("%+v", r)
		}
	}
}

func TestAnUnsupportedArgumentFormatFallsThroughToTheNextTransport(t *testing.T) {
	eh := newExtHarness(t, SourceMCPRegistry)
	server := `{"name":"io.example.tools/both","description":"İkisi de","version":"1.0.0","packages":[
{"registryType":"npm","identifier":"both-mcp","version":"1.0.0","transport":{"type":"stdio"},"packageArguments":[{"type":"positional","valueHint":"x"}]},
{"registryType":"pypi","identifier":"both-mcp","version":"1.0.0","transport":{"type":"stdio"}}]}`
	eh.mcp.setBody(registryList(server))
	detail := eh.mcpDescribe("mcpregistry/io.example.tools/both")
	if !detail.Installable || detail.Manifest.Provides[0].MCP.Command != "uvx" {
		t.Fatalf("%+v", detail.Result)
	}
}

func TestOnlySearchAndNameMatchingServersAreFetchedAndOldSnakeCaseSchemaIsAccepted(t *testing.T) {
	eh := newExtHarness(t, SourceMCPRegistry)
	old := `{"name":"io.example.tools/legacy-schema","description":"Eski şema","version":"0.9.0","packages":[{"registry_name":"npm","name":"legacy-mcp","version":"0.9.0","runtime_hint":"npx",
"environment_variables":[{"name":"LEGACY_KEY","description":"Anahtar","is_required":true,"is_secret":true}]}]}`
	eh.mcp.setBody(`{"servers":[` + old + `]}`) // sarmalayıcısız, eski biçim
	detail := eh.mcpDescribe("mcpregistry/io.example.tools/legacy-schema")
	if !detail.Installable || detail.Manifest.Provides[0].MCP.Command != "npx" {
		t.Fatalf("%+v", detail.Result)
	}
	if p, _ := paramByName(detail.Manifest, "LEGACY_KEY"); p.Type != ParamSecret || !p.IsRequired() {
		t.Errorf("%+v", p)
	}
	if _, err := eh.registry.Describe(eh.ctx, "mcpregistry/io.example.tools/yok", SourceMCPRegistry, ""); err == nil {
		t.Error("registry'de olmayan sunucu bulunamadı dönmeli")
	}
}

func TestCommunityAndRawImagePackagesNeverInstallWithoutTheUser(t *testing.T) {
	eh := newExtHarness(t, SourceMCPRegistry, SourceDockerHub)
	// Yerel süreç başlatmayan, parametresiz uzak MCP: doğrulanmış kaynakta kendiliğinden onay adayı olurdu.
	open := `{"name":"io.example.cloud/open-server","description":"Açık","version":"1.0.0","remotes":[{"type":"streamable-http","url":"https://mcp.example.test/open"}]}`
	eh.mcp.setBody(registryList(open))
	eh.hub.setTags("library/redis", hubTagsJSON("7.4.1", digestRedis))
	for _, name := range []string{"mcpregistry/io.example.cloud/open-server", "dockerhub/library/redis"} {
		install, err := eh.svc.RequestInstall(eh.ctx, InstallRequest{Name: name, RequestedBy: "agent-1"})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if install.Status != domain.InstallPending || install.DecidedBy != "" || install.InstanceID != "" {
			t.Errorf("%s: onay beklemeli: %+v", name, install)
		}
		detail, _ := eh.registry.Describe(eh.ctx, name, "", "")
		if _, ok := eh.svc.autoApprovable(eh.ctx, detail, nil); ok {
			t.Errorf("%s kendiliğinden onaylanabilir sayılmamalı", name)
		}
	}
	instances, _ := eh.repo.PackageInstances(eh.ctx)
	if len(instances) != 0 || len(eh.platform.launchers) != 0 {
		t.Fatalf("hiçbir şey kurulmamalıydı: %v", instances)
	}
	if _, ok := eh.registry.AutoApproveFor(eh.ctx, SourceDockerHub); ok {
		t.Error("kayıt defteri kendiliğinden onayı bu kaynaklar için yoktur")
	}
	if err := eh.registry.SetExternalEnabled(eh.ctx, "team:tr_abcdef012345", true); err == nil {
		t.Error("yalnız dış kaynaklar açılıp kapatılır")
	}
}

func TestDockerHubInstallRendersThePortsAndBindsApprovalToTheImageNotTheParameters(t *testing.T) {
	eh := newExtHarness(t, SourceDockerHub)
	eh.hub.setTags("library/redis", hubTagsJSON("7.4.1-alpine", digestRedis))
	install, err := eh.svc.RequestInstall(eh.ctx, InstallRequest{Name: "dockerhub/library/redis", Params: map[string]string{"PORTS": "6379:6379"}, RequestedBy: "agent-1"})
	if err != nil {
		t.Fatal(err)
	}
	if install.Source != SourceDockerHub || install.Version != "7.4.1-alpine" || install.Status != domain.InstallPending {
		t.Fatalf("%+v", install)
	}
	// Kullanıcı onayda portu değiştirir: aynı imaj olduğu için paket "değişti" sayılmaz.
	approved, err := eh.svc.Approve(eh.ctx, install.ID, ApproveInput{Params: map[string]string{"PORTS": "6380:6379", "ENV": "REDIS_ARGS=--save \"\"", "VOLUME_PATH": "/data"}})
	if err != nil {
		t.Fatal(err)
	}
	instance := eh.waitDone(approved.ID)
	if instance.Name != "dockerhub/library/redis" || instance.Version != "7.4.1-alpine" || instance.Source != SourceDockerHub || instance.Status != domain.PackageReady {
		t.Fatalf("%+v", instance)
	}
	if instance.Params["PORTS"] != "6380:6379" || instance.Params["VOLUME_PATH"] != "/data" || !strings.Contains(instance.Params["ENV"], "REDIS_ARGS") {
		t.Errorf("%+v", instance.Params)
	}
	dir := filepath.Join(eh.instances, instance.ShortID)
	compose, _ := os.ReadFile(filepath.Join(dir, "compose.yaml"))
	for _, want := range []string{"image: library/redis@" + digestRedis, "127.0.0.1:6380:6379", "data:/data", `REDIS_ARGS: --save ""`} {
		if !strings.Contains(string(compose), want) {
			t.Errorf("%s yok: %s", want, compose)
		}
	}
	if got := eh.envFile(instance.ShortID)["ENV"]; !strings.Contains(got, "REDIS_ARGS=") {
		t.Errorf("çok satırlı parametre .env dosyasında korunmalı: %q", got)
	}
	if digest, _ := DigestFiles(dir, instance.Files); digest != instance.Digest {
		t.Errorf("örnek özeti klasörle eşleşmeli: %s %s", digest, instance.Digest)
	}
	if err = eh.svc.VerifyInstance(eh.ctx, instance.ID); err != nil {
		t.Error(err)
	}
	// Kurulumdan sonra bu parametreler değiştirilemez (compose'a yazılıdır).
	if _, err = eh.svc.SetParameters(eh.ctx, instance.ID, map[string]string{"PORTS": "1:1"}, nil); !errors.Is(err, ErrBadParameter) {
		t.Errorf("%v", err)
	}
}

func TestADockerHubApprovalWithInvalidParametersStaysPendingAndAChangedImageIsRefused(t *testing.T) {
	eh := newExtHarness(t, SourceDockerHub)
	eh.hub.setTags("library/redis", hubTagsJSON("7.4.1", digestRedis))
	install, err := eh.svc.RequestInstall(eh.ctx, InstallRequest{Name: "dockerhub/library/redis"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = eh.svc.Approve(eh.ctx, install.ID, ApproveInput{Params: map[string]string{"PORTS": "0.0.0.0:80:80"}}); !errors.Is(err, ErrBadParameter) {
		t.Fatalf("%v", err)
	}
	if current, _ := eh.svc.Install(eh.ctx, install.ID); current.Status != domain.InstallPending {
		t.Fatalf("geçersiz parametre isteği düşürmemeli: %+v", current)
	}
	// Etiketin özeti istekle onay arasında değişti (önbellek süresi dolduktan sonra görülür): onay reddedilir.
	eh.hub.setTags("library/redis", hubTagsJSON("7.4.1", digestRedis2))
	eh.advance(11 * time.Minute)
	if _, err = eh.svc.Approve(eh.ctx, install.ID, ApproveInput{}); !errors.Is(err, ErrPackageChanged) {
		t.Fatalf("%v", err)
	}
	if current, _ := eh.svc.Install(eh.ctx, install.ID); current.Status != domain.InstallFailed {
		t.Errorf("%+v", current)
	}
	// Kaynak kapatılırsa bekleyen istek onaylanamaz ve hiçbir istek atılmaz.
	again, _ := eh.svc.RequestInstall(eh.ctx, InstallRequest{Name: "dockerhub/library/redis"})
	before := eh.hub.count()
	_ = eh.settings.SetExternalSource(eh.ctx, SourceDockerHub, false)
	if _, err = eh.svc.Approve(eh.ctx, again.ID, ApproveInput{}); !errors.Is(err, ErrSourceDisabled) || eh.hub.count() != before {
		t.Errorf("%v istek=%d/%d", err, eh.hub.count(), before)
	}
}

func TestUpdatesFollowTheSameTagNewDigestAndANewerRegistryVersion(t *testing.T) {
	eh := newExtHarness(t, SourceDockerHub, SourceMCPRegistry)
	eh.hub.setTags("library/redis", hubTagsJSON("7.4.1", digestRedis))
	install, err := eh.svc.RequestInstall(eh.ctx, InstallRequest{Name: "dockerhub/library/redis", Params: map[string]string{"PORTS": "6379:6379"}})
	if err != nil {
		t.Fatal(err)
	}
	approvedDocker, err := eh.svc.Approve(eh.ctx, install.ID, ApproveInput{})
	if err != nil {
		t.Fatal(err)
	}
	docker := eh.waitDone(approvedDocker.ID)
	eh.mcp.setBody(registryList(serverPyPI))
	mcpInstall, err := eh.svc.RequestInstall(eh.ctx, InstallRequest{Name: "mcpregistry/io.example.tools/pdf-server"})
	if err != nil {
		t.Fatal(err)
	}
	approvedMCP, err := eh.svc.Approve(eh.ctx, mcpInstall.ID, ApproveInput{})
	if err != nil {
		t.Fatal(err)
	}
	mcp := eh.waitDone(approvedMCP.ID)
	status := eh.svc.UpdateStatuses(eh.ctx, []domain.PackageInstance{docker, mcp})
	if status[docker.ID].Available != nil || status[mcp.ID].Available != nil {
		t.Fatalf("değişiklik yokken güncelleme olmamalı: %+v", status)
	}
	// Aynı etiket, yeni özet: "Aynı sürüm, içerik değişmiş". MCP Registry'de daha yeni bir sürüm.
	eh.hub.setTags("library/redis", hubTagsJSON("7.4.1", digestRedis2))
	newer := strings.ReplaceAll(strings.ReplaceAll(serverPyPI, "0.3.0", "0.4.0"), "1.0.0", "1.0.0")
	eh.mcp.setBody(registryList(newer))
	eh.advance(11 * time.Minute)
	status = eh.svc.UpdateStatuses(eh.ctx, []domain.PackageInstance{docker, mcp})
	d := status[docker.ID].Available
	if d == nil || !d.SameVersion || d.Version != "7.4.1" || d.Digest == docker.Digest {
		t.Fatalf("%+v", status[docker.ID])
	}
	m := status[mcp.ID].Available
	if m == nil || m.SameVersion || m.Version != "0.4.0" {
		t.Fatalf("%+v", status[mcp.ID])
	}
	// Güncelleme planı: imaj özeti değişir; PORTS gibi parametreler korunur.
	plan, err := eh.svc.PlanUpdate(eh.ctx, docker.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !plan.SameVersion || !hasWhy(plan.Permissions, "yeni ya da değişen imaj") {
		t.Errorf("%+v", plan)
	}
	if len(plan.FileDiffs) != 1 || !strings.Contains(plan.FileDiffs[0].Text, digestRedis2) || !strings.Contains(plan.FileDiffs[0].Text, "127.0.0.1:6379:6379") {
		t.Errorf("%+v", plan.FileDiffs)
	}
	// Kaynak kapatılırsa güncelleme bilgisi uydurulmaz ve istek atılmaz.
	_ = eh.settings.SetExternalSource(eh.ctx, SourceDockerHub, false)
	_ = eh.settings.SetExternalSource(eh.ctx, SourceMCPRegistry, false)
	hubBefore, regBefore := eh.hub.count(), eh.mcp.count()
	eh.advance(11 * time.Minute)
	status = eh.svc.UpdateStatuses(eh.ctx, []domain.PackageInstance{docker, mcp})
	if status[docker.ID].Available != nil || status[docker.ID].SourceGone || eh.hub.count() != hubBefore || eh.mcp.count() != regBefore {
		t.Errorf("%+v", status[docker.ID])
	}
}
