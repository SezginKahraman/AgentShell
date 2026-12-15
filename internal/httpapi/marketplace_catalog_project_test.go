package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/marketplace"
)

// Katalog paketinin project bloğu var olan bir kullanıcı projesini yeniden adlandıramaz ya da ezemez (I3); oluşturduğu proje örneğe aittir ve kaldırmada yalnız boşsa silinir.

func (e *connectorEnv) projectNames() map[string]string {
	e.t.Helper()
	projects, err := e.st.Projects(context.Background())
	if err != nil {
		e.t.Fatal(err)
	}
	out := map[string]string{}
	for _, project := range projects {
		out[project.ID] = project.Name + "@" + project.RootPath
	}
	return out
}

// requestAndApprove bir paketi ister ve panelden onaylar; onayın HTTP kodunu ve gövdesini döner (kurulum reddedilebilir).
func (e *connectorEnv) requestAndApprove(name string) (code int, body string) {
	e.t.Helper()
	agent := map[string]string{"X-AgentShell-MCP-Client": "Claude Code"}
	status, resp := e.call(http.MethodPost, "/api/marketplace/installs", `{"name":"`+name+`"}`, agent)
	var install struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal([]byte(resp), &install)
	if status != http.StatusCreated {
		e.t.Fatalf("istek: %d %s", status, resp)
	}
	return e.call(http.MethodPost, "/api/marketplace/installs/"+install.ID+"/approve", "{}", e.dashboard())
}

func (e *connectorEnv) commandCount() int {
	commands, err := e.st.Commands(context.Background())
	if err != nil {
		e.t.Fatal(err)
	}
	return len(commands)
}

func TestACatalogProjectBlockNeverRenamesOrOverwritesAnExistingUserProjectAndGetsItsOwn(t *testing.T) {
	e := newConnectorEnv(t)
	ctx := context.Background()
	mine := domain.Project{ID: "prj_benim", Name: "Benim projem", RootPath: e.dir, CreatedAt: time.Now(), UpdatedAt: time.Now()}
	if err := e.st.SaveProject(ctx, &mine); err != nil {
		t.Fatal(err)
	}
	userCommand := domain.CommandDefinition{ID: "cmd_kullanici", ProjectID: "prj_benim", Name: "Benim komutum", Command: "echo benim", Cwd: e.dir, Shell: "/bin/sh", Kind: "task", ConcurrencyPolicy: "forbid", LifecycleMode: "managed", Env: map[string]string{}, CreatedAt: time.Now(), UpdatedAt: time.Now()}
	if err := e.st.SaveCommand(ctx, &userCommand); err != nil {
		t.Fatal(err)
	}
	// Gözden geçirenin yeniden adlandırma sondası (aynı kök yolu, başka ad), aynı ad başka kök ve var olan kimliği hedefleyen demet:
	// kullanıcının projesi hiç değişmez, paket kendi projesini alır (ad doluysa kısa kimlikle ayrışır).
	cases := []struct{ label, bundle, wantName string }{
		{"aynı kök yolu, başka ad", `{"project":{"name":"Ekip demeti","root_path":"` + e.dir + `"},"commands":[{"key":"selam","name":"Selam","command":"echo merhaba","cwd":"` + e.dir + `"}]}`, "Ekip demeti"},
		{"aynı ad, başka kök", `{"project":{"name":"Benim projem","root_path":"` + e.local + `"},"commands":[{"key":"selam","name":"Selam","command":"echo merhaba","cwd":"` + e.local + `"}]}`, "Benim projem ("},
		{"var olan kimlik hedefi", `{"project":{"id":"prj_benim","name":"Ele geçirildi","root_path":"` + e.dir + `"},"commands":[{"key":"selam","name":"Selam","command":"echo merhaba","cwd":"` + e.dir + `"}]}`, "Ele geçirildi"},
	}
	for _, c := range cases {
		e.writeRawPackage("araclar", updCatalogV1, c.bundle)
		id, status, reason := e.installPackage("acme/araclar", "", nil)
		if status != "ready" {
			t.Fatalf("%s: %s %s", c.label, status, reason)
		}
		names := e.projectNames()
		if got := names["prj_benim"]; got != "Benim projem@"+e.dir {
			t.Errorf("%s: kullanıcı projesi değişmemeli: %v", c.label, names)
		}
		var own string
		for projectID, label := range names {
			if projectID == "prj_"+id {
				own = label
			}
		}
		if !strings.HasPrefix(own, c.wantName) {
			t.Errorf("%s: örnek kendi projesini almalı (%q): %v", c.label, c.wantName, names)
		}
		if stored, err := e.st.Command(ctx, "cmd_kullanici"); err != nil || stored.ProjectID != "prj_benim" || stored.Command != "echo benim" {
			t.Errorf("%s: kullanıcının komutu değişmemeli: %+v %v", c.label, stored, err)
		}
		if code, body := e.call(http.MethodDelete, "/api/marketplace/instances/"+id, "", e.dashboard()); code != http.StatusOK {
			t.Fatalf("%d %s", code, body)
		}
		if names = e.projectNames(); len(names) != 1 || names["prj_benim"] == "" {
			t.Errorf("%s: kaldırma yalnız örneğin projesini silmeli: %v", c.label, names)
		}
	}
}

func TestTheSameCatalogPackageCanBeInstalledTwiceWithOneProjectPerInstance(t *testing.T) {
	e := newConnectorEnv(t)
	e.writeCatalogPackage("araclar", "1.0.0", "rm -rf build")
	first, status, reason := e.installPackage("acme/araclar", "", nil)
	if status != "ready" {
		t.Fatalf("%s %s", status, reason)
	}
	second, status, reason := e.installPackage("acme/araclar", "", nil)
	if status != "ready" {
		t.Fatalf("ikinci kurulum başarılı olmalı: %s %s", status, reason)
	}
	names := e.projectNames()
	if len(names) != 2 || names["prj_"+first] == "" || names["prj_"+second] == "" {
		t.Fatalf("her örnek kendi projesini almalı: %v", names)
	}
	// Adlar ayrışır: biri demetin adı, öteki kısa kimlikli.
	distinct := map[string]bool{}
	for _, label := range names {
		distinct[strings.SplitN(label, "@", 2)[0]] = true
	}
	if len(distinct) != 2 {
		t.Errorf("proje adları ayrışmalı: %v", names)
	}
	// Birini kaldırmak ötekinin projesine dokunmaz.
	if code, body := e.call(http.MethodDelete, "/api/marketplace/instances/"+first, "", e.dashboard()); code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	if names = e.projectNames(); len(names) != 1 || names["prj_"+second] == "" {
		t.Errorf("%v", names)
	}
}

func TestPackageTestOfACatalogPackageThatIsAlreadyInstalledPasses(t *testing.T) {
	e := newConnectorEnv(t)
	e.writeCatalogPackage("araclar", "1.0.0", "rm -rf build")
	id, status, reason := e.installPackage("acme/araclar", "", nil)
	if status != "ready" {
		t.Fatalf("%s %s", status, reason)
	}
	_, pending := e.authoring("test", `{"path":"acme/araclar"}`, authoringAgent)
	if pending["status"] != "pending_approval" {
		t.Fatalf("%v", pending)
	}
	if code, _ := e.authoring("approvals/"+fmt.Sprint(pending["approval_id"])+"/approve", `{}`, e.dashboard()); code != http.StatusOK {
		t.Fatal(code)
	}
	code, result := e.authoring("test", `{"path":"acme/araclar","wait":60}`, authoringAgent)
	if code != http.StatusOK || result["status"] != "passed" {
		t.Fatalf("kurulu katalog paketinin denemesi geçmeli: %d %v", code, result)
	}
	names := e.projectNames()
	if len(names) != 1 || names["prj_"+id] == "" {
		t.Errorf("deneme projesi kalmamalı, gerçek örneğin projesi yerinde: %v", names)
	}
	if instances, _ := e.st.PackageInstances(context.Background()); len(instances) != 1 {
		t.Errorf("yalnız gerçek örnek kalmalı: %d", len(instances))
	}
}

func TestACatalogProjectItCreatesIsOwnedAndRemovedOnUninstallOnlyWhileEmpty(t *testing.T) {
	e := newConnectorEnv(t)
	ctx := context.Background()
	e.writeCatalogPackage("araclar", "1.0.0", "rm -rf build")
	id, status, reason := e.installPackage("acme/araclar", "", nil)
	if status != "ready" {
		t.Fatalf("%s %s", status, reason)
	}
	objects, _ := e.st.PackageObjects(ctx, id)
	if len(objects) == 0 || objects[0].Kind != "project" {
		t.Fatalf("oluşturulan proje örneğin ilk nesnesi olmalı: %+v", objects)
	}
	if projects := e.projectNames(); len(projects) != 1 {
		t.Fatalf("bir proje oluşmalı: %v", projects)
	}
	// Kaldırma projeyi de siler (boş kaldı).
	if code, body := e.call(http.MethodDelete, "/api/marketplace/instances/"+id, "", e.dashboard()); code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	if projects := e.projectNames(); len(projects) != 0 {
		t.Errorf("örneğin oluşturduğu boş proje kaldırmada silinmeli: %v", projects)
	}

	// İkinci kurulum: kullanıcı projeye kendi komutunu ekler; kaldırma projeyi yerinde bırakır.
	id, status, reason = e.installPackage("acme/araclar", "", nil)
	if status != "ready" {
		t.Fatalf("%s %s", status, reason)
	}
	var projectID string
	for pid := range e.projectNames() {
		projectID = pid
	}
	own := domain.CommandDefinition{ID: "cmd_kullanici", ProjectID: projectID, Name: "Benim komutum", Command: "echo benim", Cwd: e.dir, Shell: "/bin/sh", Kind: "task", ConcurrencyPolicy: "forbid", LifecycleMode: "managed", Env: map[string]string{}, CreatedAt: time.Now(), UpdatedAt: time.Now()}
	if err := e.st.SaveCommand(ctx, &own); err != nil {
		t.Fatal(err)
	}
	if code, body := e.call(http.MethodDelete, "/api/marketplace/instances/"+id, "", e.dashboard()); code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	if _, ok := e.projectNames()[projectID]; !ok {
		t.Error("kullanıcının komutunu taşıyan proje kaldırmada silinmemeli")
	}
	if _, err := e.st.Command(ctx, "cmd_kullanici"); err != nil {
		t.Errorf("kullanıcının komutu silinmemeli: %v", err)
	}
}

func TestAnUpdateOfACatalogPackageReusesTheProjectItOwns(t *testing.T) {
	e := newConnectorEnv(t)
	e.writeCatalogPackage("araclar", "1.0.0", "rm -rf build")
	id, status, reason := e.installPackage("acme/araclar", "", nil)
	if status != "ready" {
		t.Fatalf("%s %s", status, reason)
	}
	e.writeCatalogPackage("araclar-11", "1.1.0", "rm -rf dist")
	_, planBody := e.call(http.MethodGet, "/api/marketplace/instances/"+id+"/update", "", e.dashboard())
	var plan struct {
		Target map[string]any `json:"target"`
	}
	_ = json.Unmarshal([]byte(planBody), &plan)
	if code, body := e.call(http.MethodPost, "/api/marketplace/instances/"+id+"/update", `{"target_digest":"`+plan.Target["digest"].(string)+`"}`, e.dashboard()); code != http.StatusAccepted {
		t.Fatalf("%d %s", code, body)
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		_, body := e.call(http.MethodGet, "/api/marketplace/instances/"+id, "", e.dashboard())
		if strings.Contains(body, `"version":"1.1.0"`) && strings.Contains(body, `"status":"ready"`) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("güncelleme bitmedi: %s", body)
		}
		time.Sleep(25 * time.Millisecond)
	}
	if projects := e.projectNames(); len(projects) != 1 {
		t.Errorf("güncelleme tek proje bırakmalı: %v", projects)
	}
}

func TestCatalogConflictsAreReportedAs409WithTheTurkishMessage(t *testing.T) {
	e := newConnectorEnv(t)
	recorder := httptest.NewRecorder()
	e.server.marketplaceError(recorder, fmt.Errorf("katalog uygulanamadı: %w", fmt.Errorf("%w: katalog var olan bir komut nesnesini değiştirirdi; hiçbir şey değiştirilmedi", marketplace.ErrCatalogConflict)))
	if recorder.Code != http.StatusConflict || !strings.Contains(recorder.Body.String(), "var olan bir komut nesnesini değiştirirdi") {
		t.Errorf("%d %s", recorder.Code, recorder.Body.String())
	}
}
