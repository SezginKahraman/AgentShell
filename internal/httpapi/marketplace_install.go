package httpapi

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"

	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/events"
	"github.com/agentshell/agentshell/internal/marketplace"
)

// WithMarketplaceInstalls kurulum hizmetini gerçek platformla (launcher/yığın kayıtları, Docker) kurar ve /api/marketplace/installs ile /instances uçlarına bağlar; verilmezse bu
// uçlar 503 döner. instancesDir örnek klasörlerinin köküdür (mutlak), version AgentShell sürümüdür (requires.agentshell için).
func WithMarketplaceInstalls(registry *marketplace.Registry, instancesDir, version string) Option {
	return func(server *Server) {
		attachInstalls(server, marketplace.NewService(marketplace.ServiceConfig{Repo: server.store, Platform: livePlatform{s: server}, Registry: registry, InstancesDir: instancesDir, Version: version,
			Authoring: server.store, Prober: liveProber{s: server, version: version}}))
	}
}

// attachInstalls kurulum hizmetini sunucuya ve Manager'a bağlar: `package_env` çözümleyicisi, süreç çıktısı maskesi için gizli değer kaynağı, kapanışta arka plan işlerini iptal ve açılışta
// yarım kalanları "failed" yapma.
func attachInstalls(server *Server, service *marketplace.Service) {
	server.installs = service
	// run, save_command, HTTP istekleri ve check'ler `package_env` ile örneklerin bağlantı çıktılarını bu çözümleyiciyle alır (değer ajana dönmez).
	server.manager.SetPackageEnvResolver(service.Env)
	// Süreç çıktısında ve HTTP yanıtlarında gizli değerler (parolalar) kayda yazılmadan maskelenir.
	server.manager.SetSecretValuesProvider(service.SecretValues)
	server.manager.SetPackageSecretsResolver(service.SecretValuesFor)
	// Arka plan kurulumları kapanışta iptal edilir; yarım kalanlar açılışta "failed (sunucu yeniden başladı)" olur.
	server.manager.OnClose(service.Shutdown)
	_ = service.Reconcile(context.Background())
	// Nesne satırı olmayan (örneği silinmiş ya da satırı yazılamamış) bağlayıcı kayıtları temizlenir; kayıtlar bağlayıcı yöneticisi kurulmadan önce silinir (henüz çalışan süreç yoktur).
	if records, err := server.store.Connectors(context.Background()); err == nil {
		for _, id := range service.OrphanConnectors(context.Background(), records) {
			if err = server.store.DeleteConnector(context.Background(), id); err == nil {
				log.Printf("pazar yeri: açılış temizliği sahipsiz bağlayıcı kaydını sildi: %s", id)
			}
		}
	}
	// MCP bağlayıcıları: kurulum hizmetinin gizli değer okuyucusunu ve platformunu kullanır; açılışta hazır örneklerin bağlayıcıları yeniden bağlanır.
	attachConnectors(server, service)
	// Güncelleme sırasında yarıda kalan örnekler önceki sürüme döndürülür (bağlayıcı yöneticisi kurulduktan sonra: nesne geri yükleme bağlayıcı kayıtlarına dokunur).
	service.ResumeUpdates(context.Background())
	// Çöken ya da yarıda kalan deneme kurulumları (package_test) arka planda kaldırılır (compose indirme yavaş olabilir; açılış bekletilmez).
	go func() { service.SweepTestInstances(context.Background()) }()
	// Karara bağlanmış 7 günden eski yazım onayı kayıtları açılışta silinir.
	service.PruneAuthoring(context.Background())
	// Önceki bir çökmeden kalan salt okunur geçici kopyalar silinir (hiçbir yazım çağrısı henüz başlamadı).
	service.SweepAuthoringTemp()
}

// instanceView bir örnek ve bağlantı çıktılarıdır. Çıktılar HER ZAMAN maskelidir (gizli parçalar •••, secret: true); gerçek değer yalnız panelin reveal ucundadır.
type instanceView struct {
	domain.PackageInstance
	Connection []marketplace.Output `json:"connection"`
	// SourceRemoved ekip kayıt defteri kaldırıldıysa doğrudur: örnek kendi klasöründeki kopyasıyla çalışmaya devam eder, panel "kaynak kaldırıldı" gösterir.
	SourceRemoved bool `json:"source_removed,omitempty"`
	// UpdateAvailable kaynakta daha yeni bir sürüm (ya da aynı sürümün farklı içeriği) olduğunu söyler; güncellemeyi yalnız kullanıcı panelden uygular. SourceGone paket ya da kaynak artık yoksa
	// doğrudur ("Kaynakta artık yok", yalnız bilgi).
	UpdateAvailable *marketplace.UpdateInfo `json:"update_available,omitempty"`
	SourceGone      bool                    `json:"source_gone,omitempty"`
}

// viewOf örneği ve çıktılarını görünüme çevirir; durum nedeni okuma anında da süzülür (eski kayıtlar ya da başka yollarla yazılmış metinler yol taşımasın).
func (s *Server) viewOf(r *http.Request, instance domain.PackageInstance) instanceView {
	return s.viewWith(r, instance, s.installs.UpdateStatuses(context.Background(), []domain.PackageInstance{instance}))
}

// agentUpdateErrorText ajanların gördüğü sabit metindir: güncelleme hatasının serbest metni (sürücü ve sunucu çıktısı içerebilir) yalnız panele gider.
const agentUpdateErrorText = "Son güncelleme başarısız oldu; ayrıntı panelde"

// viewWith viewOf'tur; güncelleme durumları önceden (liste için tek taramayla) hesaplanmıştır. Panel dışı (ajan) isteklerde update_error sabit metne çevrilir.
func (s *Server) viewWith(r *http.Request, instance domain.PackageInstance, statuses map[string]marketplace.UpdateStatus) instanceView {
	instance.StatusReason = s.installs.Scrub(instance.StatusReason)
	instance.UpdateError = s.installs.Scrub(instance.UpdateError)
	if !s.dashboardRequest(r) {
		if instance.UpdateError != "" {
			instance.UpdateError = agentUpdateErrorText
		}
		// Doğrulanmamış kaynağın durum nedeni kapsayıcı günlüğü, sağlık denetimi çıktısı ya da sunucu hata metni taşıyabilir (üçüncü taraf): ajana sabit metin gider, ayrıntı panelde.
		instance.StatusReason = marketplace.AgentStatusReason(instance.Source, instance.StatusReason)
	}
	view := instanceView{PackageInstance: instance, Connection: marketplace.Outputs(instance)}
	if s.market != nil && !s.market.SourceExists(context.Background(), instance.Source) {
		view.SourceRemoved = true
	}
	if status, ok := statuses[instance.ID]; ok {
		view.UpdateAvailable, view.SourceGone = status.Available, status.SourceGone
	}
	return view
}

// requestedBy isteği kimin yaptığını SUNUCU tarafında çıkarır (istemci beyanına ve gövdeye güvenilmez): panel korumasından geçen istek "panel", MCP istemcisi başlığı taşıyan "ajan:<istemci>",
// ikisi de olmayan (ör. çıplak curl) "ajan". Onay ekranı bu etiketi gösterir; panel etiketi yalnız panel korumasını geçen isteğe verilir.
func (s *Server) requestedBy(r *http.Request) string {
	if s.dashboardRequest(r) {
		return "panel"
	}
	if client := strings.TrimSpace(r.Header.Get("X-AgentShell-MCP-Client")); client != "" {
		if len(client) > 60 {
			client = client[:60]
		}
		return "ajan:" + client
	}
	return "ajan"
}

// marketplaceInstallAPI /api/marketplace/installs ve /api/marketplace/instances altı. Okuma ve istek açma ajanlara da açıktır (istek yalnız "bekleyen" kayıt açar, hiçbir şey
// kurmaz); onay, red, kaldırma, parametre ve gizli değer uçları yalnız panelden çağrılır.
func (s *Server) marketplaceInstallAPI(w http.ResponseWriter, r *http.Request, rest []string) {
	if s.installs == nil {
		writeError(w, http.StatusServiceUnavailable, "pazar yeri kurulumu yapılandırılmadı")
		return
	}
	switch {
	case rest[0] == "installs" && len(rest) == 1:
		s.installsCollection(w, r)
	case rest[0] == "installs" && len(rest) == 2 && r.Method == http.MethodGet:
		install, err := s.installs.Install(r.Context(), rest[1])
		s.installResult(w, s.agentInstall(r, install), err)
	case rest[0] == "installs" && len(rest) == 3 && rest[2] == "approve":
		s.installApprove(w, r, rest[1])
	case rest[0] == "installs" && len(rest) == 3 && rest[2] == "reject":
		s.installReject(w, r, rest[1])
	case rest[0] == "instances" && len(rest) == 1 && r.Method == http.MethodGet:
		s.instancesList(w, r)
	case rest[0] == "instances" && len(rest) == 2:
		s.instanceItem(w, r, rest[1])
	case rest[0] == "instances" && len(rest) == 3 && rest[2] == "reveal":
		s.instanceReveal(w, r, rest[1])
	case rest[0] == "instances" && len(rest) == 3 && rest[2] == "parameters":
		s.instanceParameters(w, r, rest[1])
	case rest[0] == "instances" && len(rest) == 3 && rest[2] == "update":
		s.instanceUpdate(w, r, rest[1])
	case rest[0] == "instances" && len(rest) == 3 && rest[2] == "recipe":
		s.instanceRecipe(w, r, rest[1])
	case rest[0] == "instances" && len(rest) == 3 && rest[2] == "manifest":
		s.instanceManifest(w, r, rest[1])
	default:
		writeError(w, http.StatusNotFound, "not found")
	}
}

// agentInstall doğrulanmamış kaynağın başarısız kurulum nedenini panel dışı isteklerde sabit metne indirger (panel ayrıntıyı görür).
func (s *Server) agentInstall(r *http.Request, install domain.PackageInstall) domain.PackageInstall {
	if !s.dashboardRequest(r) {
		install.Reason = marketplace.AgentInstallReason(install.Source, install.Status, install.Reason)
	}
	return install
}

func (s *Server) installResult(w http.ResponseWriter, install domain.PackageInstall, err error) {
	if err != nil {
		s.marketplaceError(w, err)
		return
	}
	install.Reason = s.installs.Scrub(install.Reason)
	writeJSON(w, http.StatusOK, install)
}

// marketplaceError kurulum hatalarını durum koduna çevirir; ayrıntı alanları (sorunlar, eksik parametreler, karşılanmayan gereksinimler) yanıtta taşınır.
func (s *Server) marketplaceError(w http.ResponseWriter, err error) {
	var problems *marketplace.ProblemsError
	var unmet *marketplace.RequirementError
	var missing *marketplace.MissingParametersError
	var notFound marketplace.ErrNotFound
	msg := s.installs.Scrub(err.Error()) // ajanlara dönen iletide sunucu yolu olmaz
	if status, ok := authoringStatus(err); ok {
		writeError(w, status, msg)
		return
	}
	switch {
	case errors.As(err, &problems):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": msg, "problems": problems.Problems})
	case errors.As(err, &unmet):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": msg, "unmet": scrubAll(s.installs, unmet.Unmet)})
	case errors.As(err, &missing):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": msg, "missing": missing.Names})
	case errors.As(err, &notFound), errors.Is(err, marketplace.ErrUnknownInstall), errors.Is(err, marketplace.ErrUnknownInstance):
		writeError(w, http.StatusNotFound, msg)
	case errors.Is(err, marketplace.ErrPackageChanged), errors.Is(err, marketplace.ErrUpdateStale), errors.Is(err, marketplace.ErrNoUpdate), errors.Is(err, marketplace.ErrNotPending), errors.Is(err, marketplace.ErrBusy), errors.Is(err, marketplace.ErrRestoreFailed), errors.Is(err, marketplace.ErrInstanceNotReady), errors.Is(err, marketplace.ErrSourceDisabled), errors.Is(err, marketplace.ErrRecipeNotAllowed), errors.Is(err, marketplace.ErrRecipeExists), errors.Is(err, marketplace.ErrCatalogConflict):
		writeError(w, http.StatusConflict, msg)
	case errors.Is(err, marketplace.ErrRemoteUnresolved):
		writeError(w, http.StatusServiceUnavailable, msg)
	case errors.Is(err, marketplace.ErrTooManyPending):
		writeError(w, http.StatusTooManyRequests, msg)
	case errors.Is(err, marketplace.ErrNotInstallable), errors.Is(err, marketplace.ErrUnsupportedRemote):
		writeError(w, http.StatusUnprocessableEntity, msg)
	case errors.Is(err, marketplace.ErrSecretParameter), errors.Is(err, marketplace.ErrUnknownParameter), errors.Is(err, marketplace.ErrBadParameter):
		writeError(w, http.StatusBadRequest, msg)
	default:
		fail(w, scrubbedError{error: err, msg: msg})
	}
}

// scrubbedError hata türünü korur (fail durum kodunu errors.Is ile seçer) ama iletiyi yolsuz verir.
type scrubbedError struct {
	error
	msg string
}

func (e scrubbedError) Error() string { return e.msg }
func (e scrubbedError) Unwrap() error { return e.error }

func scrubAll(service *marketplace.Service, items []string) []string {
	out := make([]string, len(items))
	for i, item := range items {
		out[i] = service.Scrub(item)
	}
	return out
}

type installRequestBody struct {
	Name    string            `json:"name"`
	Source  string            `json:"source,omitempty"`
	Version string            `json:"version,omitempty"`
	Params  map[string]string `json:"params,omitempty"`
}

// installsCollection GET /installs?status= listeler, POST /installs bekleyen bir kurulum isteği açar (gizli parametre kabul edilmez).
func (s *Server) installsCollection(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		installs, err := s.installs.Installs(r.Context(), r.URL.Query().Get("status"))
		if err != nil {
			fail(w, err)
			return
		}
		if installs == nil {
			installs = []domain.PackageInstall{}
		}
		for i := range installs {
			installs[i] = s.agentInstall(r, installs[i])
		}
		writeJSON(w, http.StatusOK, map[string]any{"installs": installs})
	case http.MethodPost:
		var body installRequestBody
		if !decode(w, r, &body) {
			return
		}
		install, err := s.installs.RequestInstall(r.Context(), marketplace.InstallRequest{Name: body.Name, Source: body.Source, Version: body.Version, Params: body.Params, RequestedBy: s.requestedBy(r)})
		if err != nil {
			// Doğrulanmamış paketin 422 sorunları üçüncü taraf değerlerini yansıtabilir: panel dışı isteklere sabit metin gider.
			var problems *marketplace.ProblemsError
			if errors.As(err, &problems) && !s.dashboardRequest(r) {
				err = problems.AgentView()
			}
			s.marketplaceError(w, err)
			return
		}
		s.bus.Publish(marketplaceEvent("install.requested", install))
		writeJSON(w, http.StatusCreated, install)
	default:
		method(w)
	}
}

type approveBody struct {
	Params  map[string]string `json:"params,omitempty"`
	Secrets map[string]string `json:"secrets,omitempty"`
}

// installApprove POST /installs/{id}/approve (yalnız panel): doğrular, örneği oluşturur ve HEMEN 202 ile "installing" örneği döner; imaj çekme, başlatma ve hazır olma arka planda sürer,
// panel GET /instances/{id} ile durum ve nedeni yoklar.
func (s *Server) installApprove(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		method(w)
		return
	}
	if !s.dashboardOnly(w, r) {
		return
	}
	var body approveBody
	if !decode(w, r, &body) {
		return
	}
	instance, err := s.installs.Approve(r.Context(), id, marketplace.ApproveInput{Secrets: body.Secrets, Params: body.Params, DecidedBy: "panel"})
	if err != nil {
		s.marketplaceError(w, err)
		return
	}
	s.bus.Publish(marketplaceEvent("instance.installing", instance))
	writeJSON(w, http.StatusAccepted, s.viewOf(r, instance))
}

func (s *Server) installReject(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		method(w)
		return
	}
	if !s.dashboardOnly(w, r) {
		return
	}
	var body struct {
		Reason string `json:"reason,omitempty"`
	}
	if !decode(w, r, &body) {
		return
	}
	install, err := s.installs.Reject(r.Context(), id, body.Reason)
	s.installResult(w, install, err)
}

func (s *Server) instancesList(w http.ResponseWriter, r *http.Request) {
	instances, err := s.installs.Instances(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	statuses := s.installs.UpdateStatuses(r.Context(), instances)
	views := make([]instanceView, len(instances))
	for i, instance := range instances {
		views[i] = s.viewWith(r, instance, statuses)
	}
	writeJSON(w, http.StatusOK, map[string]any{"instances": views})
}

// instanceItem GET /instances/{id} (maskeli çıktılar, ajanlara açık) ve DELETE /instances/{id}?remove_volumes=true (yalnız panel).
func (s *Server) instanceItem(w http.ResponseWriter, r *http.Request, id string) {
	switch r.Method {
	case http.MethodGet:
		instance, err := s.installs.Instance(r.Context(), id)
		if err != nil {
			s.marketplaceError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, s.viewOf(r, instance))
	case http.MethodDelete:
		if !s.dashboardOnly(w, r) {
			return
		}
		result, err := s.installs.Uninstall(context.WithoutCancel(r.Context()), id, r.URL.Query().Get("remove_volumes") == "true")
		if err != nil {
			s.marketplaceError(w, err)
			return
		}
		s.bus.Publish(marketplaceEvent("instance.removed", map[string]string{"id": id}))
		if result.KeptVolumes == nil {
			result.KeptVolumes = []string{}
		}
		writeJSON(w, http.StatusOK, result)
	default:
		method(w)
	}
}

// instanceReveal POST /instances/{id}/reveal (yalnız panel): gizli parçalar dahil gerçek bağlantı çıktıları ("göster / kopyala").
func (s *Server) instanceReveal(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		method(w)
		return
	}
	if !s.dashboardOnly(w, r) {
		return
	}
	outputs, err := s.installs.RevealOutputs(r.Context(), id)
	if err != nil {
		s.marketplaceError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"connection": outputs})
}

// instanceParameters PUT /instances/{id}/parameters (yalnız panel): parametre ve gizli değer günceller, örneği yeniden oluşturur.
func (s *Server) instanceParameters(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPut {
		method(w)
		return
	}
	if !s.dashboardOnly(w, r) {
		return
	}
	var body approveBody
	if !decode(w, r, &body) {
		return
	}
	instance, err := s.installs.SetParameters(r.Context(), id, body.Params, body.Secrets)
	if err != nil {
		s.marketplaceError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, s.viewOf(r, instance))
}

// instanceManifest GET /instances/{id}/manifest (yalnız panel): örneğin kendi klasöründeki bildirim. Parametre formu bundan kurulur (kaynağa istek atılmaz; kaynak kapalı olsa da çalışır).
func (s *Server) instanceManifest(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodGet {
		method(w)
		return
	}
	if !s.dashboardOnly(w, r) {
		return
	}
	pkg, err := s.installs.InstanceManifest(r.Context(), id)
	if err != nil {
		s.marketplaceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"manifest": pkg})
}

// instanceRecipe POST /instances/{id}/recipe: gövde {name}. Hazır bir Docker Hub ham imaj örneğinden yerel bir tarif yazar (ajan aracı package_from_instance ve panelin "Tarife çevir" düğmesi aynı yolu
// kullanır). Yalnız yerel paket klasörüne yazar; hiçbir şey kurmaz. Var olan ad 409, uygun olmayan örnek 409.
func (s *Server) instanceRecipe(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		method(w)
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &body) {
		return
	}
	result, err := s.installs.RecipeFromInstance(r.Context(), id, strings.TrimSpace(body.Name))
	if err != nil {
		s.marketplaceError(w, err)
		return
	}
	s.bus.Publish(marketplaceEvent("recipe.created", map[string]string{"name": result.Name}))
	writeJSON(w, http.StatusCreated, result)
}

// instanceUpdate GET /instances/{id}/update (yalnız panel): güncelleme sayfası (yetki artışları, yapısal fark, metin farkı, dosya değişimi, parametreler); güncelleme yoksa 404.
// POST /instances/{id}/update (yalnız panel): gövde {target_digest, params, secrets}; kullanıcının gördüğü hedef özet kaynaktakiyle uyuşmazsa 409; başarıda 202 ve "installing" örnek (sonuç örnek
// durumundan okunur). Kayıt defterinin kendiliğinden onayı güncellemeye uygulanmaz ve ajanlar için uç yoktur.
func (s *Server) instanceUpdate(w http.ResponseWriter, r *http.Request, id string) {
	if !s.dashboardOnly(w, r) {
		return
	}
	switch r.Method {
	case http.MethodGet:
		plan, err := s.installs.PlanUpdate(r.Context(), id)
		if errors.Is(err, marketplace.ErrNoUpdate) {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		if err != nil {
			s.marketplaceError(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, plan)
	case http.MethodPost:
		var body struct {
			TargetDigest string            `json:"target_digest"`
			Params       map[string]string `json:"params,omitempty"`
			Secrets      map[string]string `json:"secrets,omitempty"`
		}
		if !decode(w, r, &body) {
			return
		}
		instance, err := s.installs.ApplyUpdate(r.Context(), id, marketplace.UpdateInput{TargetDigest: body.TargetDigest, Params: body.Params, Secrets: body.Secrets})
		if err != nil {
			s.marketplaceError(w, err)
			return
		}
		s.bus.Publish(marketplaceEvent("instance.updating", map[string]string{"id": instance.ID}))
		writeJSON(w, http.StatusAccepted, s.viewOf(r, instance))
	default:
		method(w)
	}
}

// marketplaceEvent panelin yenilenmesi için bir olay üretir (gizli değer taşımaz).
func marketplaceEvent(action string, entity any) events.Event {
	return events.Event{Type: "marketplace", Data: map[string]any{"action": action, "entity": entity}}
}
