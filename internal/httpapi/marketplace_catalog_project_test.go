package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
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

func TestACatalogProjectBlockNeverRenamesOrOverwritesAnExistingUserProject(t *testing.T) {
	e := newConnectorEnv(t)
	ctx := context.Background()
	mine := domain.Project{ID: "prj_benim", Name: "Benim projem", RootPath: e.dir, CreatedAt: time.Now(), UpdatedAt: time.Now()}
	if err := e.st.SaveProject(ctx, &mine); err != nil {
		t.Fatal(err)
	}
	before := e.projectNames()
	commandsBefore := e.commandCount()

	// Gözden geçirenin yeniden adlandırma sondası: aynı kök yolu, başka ad. Bir de project.id ile var olan kimliği hedefleyen demet.
	for label, bundle := range map[string]string{
		"aynı kök yolu, başka ad": `{"project":{"name":"Ekip demeti","root_path":"` + e.dir + `"},"commands":[{"key":"selam","name":"Selam","command":"echo merhaba","cwd":"` + e.dir + `"}]}`,
		"aynı ad, başka kök":      `{"project":{"name":"Benim projem","root_path":"` + e.local + `"},"commands":[{"key":"selam","name":"Selam","command":"echo merhaba","cwd":"` + e.local + `"}]}`,
		"var olan kimlik hedefi":  `{"project":{"id":"prj_benim","name":"Ele geçirildi","root_path":"` + e.dir + `"},"commands":[{"key":"selam","name":"Selam","command":"echo merhaba","cwd":"` + e.dir + `"}]}`,
	} {
		e.writeRawPackage("araclar", updCatalogV1, bundle)
		code, body := e.requestAndApprove("acme/araclar")
		if code == http.StatusAccepted || !strings.Contains(body, "zaten var") {
			t.Errorf("%s: kurulum açık bir sorunla başarısız olmalı: %d %s", label, code, body)
		}
		if after := e.projectNames(); len(after) != len(before) || after["prj_benim"] != before["prj_benim"] {
			t.Errorf("%s: kullanıcı projesi değişmemeli: %v -> %v", label, before, after)
		}
		if e.commandCount() != commandsBefore {
			t.Errorf("%s: hiçbir komut oluşmamalı", label)
		}
		if instances, _ := e.st.PackageInstances(ctx); len(instances) != 0 {
			t.Errorf("%s: örnek kalmamalı: %+v", label, instances)
		}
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
