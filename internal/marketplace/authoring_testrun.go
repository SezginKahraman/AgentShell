package marketplace

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/agentshell/agentshell/internal/domain"
)

// package_test: paketi GEÇİCİ bir örneğe kurar, hazır olmayı ve paket denetimlerini çalıştırır, sonucu bildirir ve HER ZAMAN kaldırır (testin birimleri dahil). Kullanıcı deneme kurulumunu paket
// özeti başına bir kez panelden onaylar; otomatik onay ve atlatma yoktur. Deneme örneği compose projesi as-test-<kısa kimlik> altında çalışır (gerçek örneklerin proje ve birimleriyle çakışmaz), yayınlanan
// her port boş bir 127.0.0.1 portuna yeniden eşlenir, Kurulu'da görünmez ve güncelleme önerilmez. Çökme ya da yeniden başlatmada açılış süpürmesi (SweepTestInstances) test bayrağıyla bulup kaldırır.

// authoringTestTimeout deneme kurulumunun toplam üst süresidir (testler kısaltır).
var authoringTestTimeout = 5 * time.Minute

// logsTailBytes sonuçtaki günlük kuyruğunun üst sınırıdır.
const logsTailBytes = 4096

// TestInput package_test girdisidir. Parameters yalnız gizli olmayan değerlerdir.
type TestInput struct {
	Path        string
	Parameters  map[string]string
	RequestedBy string
}

// TestCheck bir denetimin sonucudur.
type TestCheck struct {
	Name    string `json:"name"`
	OK      bool   `json:"ok"`
	Message string `json:"message,omitempty"`
}

// TestResult package_test sonucudur. Status passed, failed, invalid (statik sorun) ya da pending_approval.
type TestResult struct {
	Status     string             `json:"status"`
	Readiness  string             `json:"readiness,omitempty"`
	Reason     string             `json:"reason,omitempty"`
	Checks     []TestCheck        `json:"checks"`
	LogsTail   string             `json:"logs_tail,omitempty"`
	Project    string             `json:"project,omitempty"`
	Ports      map[string]int     `json:"remapped_ports,omitempty"`
	ApprovalID string             `json:"approval_id,omitempty"`
	Link       string             `json:"link,omitempty"`
	Problems   []AuthoringProblem `json:"problems,omitempty"`
	// TestID başlatılmış denemenin kimliğidir (GetTest ile sorgulanır).
	TestID string `json:"test_id,omitempty"`
}

// freeLoopbackPort işletim sisteminden boş bir 127.0.0.1 portu ister.
func freeLoopbackPort() (int, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port, nil
}

// paramPortPattern ana makine portunun bir parametre başvurusu olduğu durumu yakalar: ${AD} ya da ${AD:-varsayılan}.
var paramPortPattern = regexp.MustCompile(`^\$\{([A-Za-z_][A-Za-z0-9_]*)(?::-[^}]*)?\}$`)

// portFitsParameter eşlenen boş portun parametrenin desenine uyup uymadığını söyler (desen yoksa uyar).
func portFitsParameter(parameter Parameter, port int) bool {
	if parameter.Pattern == "" {
		return true
	}
	re, err := regexp.Compile("^(?:" + parameter.Pattern + ")$")
	return err == nil && re.MatchString(fmt.Sprint(port))
}

// remapComposePorts bir klasördeki app yeteneklerinin compose dosyalarında açık ana makine portu olan her girdiyi (${...} dahil) boş bir 127.0.0.1 portuna çevirir ve "servis:konteyner portu" -> ana makine
// portu haritasını döner. Ana makine portu boş olan girdiyi Docker zaten boş bir porta bağlar. Ana makine portu bir parametre başvurusuysa (`${AD}` ya da `${AD:-varsayılan}`; AD paketin gizli olmayan bir
// parametresi) yeni portu o parametrenin değeri olarak da döner: MCP `env`i gibi aynı parametreye başvuran yerler eşlenen portu görür. Parametreye bağlanmayan sabit portlar (ör. katalog komutlarındaki
// yazı) eşlenmez.
func (s *Service) remapComposePorts(dir string, pkg *Package) (map[string]int, map[string]string, error) {
	remapped := map[string]int{}
	paramPorts := map[string]string{}
	// Yalnız gizli olmayan ve serbest port değerini kabul edebilen parametreler (seçenekli parametre ve düzenli ifadeyle sınırlı parametre atlanır: boş port onlara uymaz).
	plain := map[string]Parameter{}
	for _, parameter := range pkg.Parameters {
		if parameter.Type != "secret" && len(parameter.Choices) == 0 {
			plain[parameter.Name] = parameter
		}
	}
	used := map[int]bool{}
	for _, target := range s.appTargets(dir, pkg) {
		path := filepath.Join(target.dir, target.file)
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, nil, fmt.Errorf("compose dosyası okunamadı")
		}
		var doc map[string]any
		if err = yaml.Unmarshal(data, &doc); err != nil {
			return nil, nil, fmt.Errorf("compose dosyası ayrıştırılamadı")
		}
		var allocErr error
		rewriteComposePorts(doc, func(service string, port composePort) string {
			if port.host == "" {
				return ""
			}
			for attempt := 0; attempt < 20; attempt++ {
				free, portErr := s.cfg.FreePort()
				if portErr != nil {
					allocErr = portErr
					return ""
				}
				if used[free] {
					continue
				}
				used[free] = true
				remapped[fmt.Sprintf("%s:%d", service, firstContainerPort(port.container))] = free
				if match := paramPortPattern.FindStringSubmatch(port.host); match != nil {
					if parameter, ok := plain[match[1]]; ok && portFitsParameter(parameter, free) {
						paramPorts[match[1]] = fmt.Sprint(free)
					}
				}
				return fmt.Sprint(free)
			}
			allocErr = errors.New("boş port bulunamadı")
			return ""
		})
		if allocErr != nil {
			return nil, nil, fmt.Errorf("boş yerel port alınamadı: %v", allocErr)
		}
		out, err := yaml.Marshal(doc)
		if err != nil {
			return nil, nil, err
		}
		if err = os.WriteFile(path, out, 0o644); err != nil {
			return nil, nil, fmt.Errorf("compose dosyası yazılamadı")
		}
	}
	return remapped, paramPorts, nil
}

// testSummary deneme kurulumu onay ekranında gösterilen "ne çalışacak" satırlarıdır (gizli değer yok).
func (s *Service) testSummary(dir string, pkg *Package) []string {
	var out []string
	for _, capability := range pkg.Provides {
		switch capability.Type {
		case CapApp:
			images := composeImages(dir, capability.App.Compose, capability.App.Services)
			for _, service := range capability.App.Services {
				line := "Konteyner: " + service
				if image := images[service]; image != "" {
					line += " (imaj: " + image + ")"
				}
				out = append(out, line)
			}
			out = append(out, "Yayınlanan portlar rastgele boş 127.0.0.1 portlarına eşlenir")
		case CapMCP:
			if capability.MCP != nil {
				out = append(out, capabilitySummary(capability))
			}
		case CapCatalog:
			for _, command := range catalogCommands(dir, capability) {
				out = append(out, "Katalog komutu: "+command.Name+": "+command.Command)
			}
		}
	}
	return out
}

// composeImages bir compose dosyasındaki servislerin imajlarını okur (okunamazsa boş).
func composeImages(dir, file string, services []string) map[string]string {
	out := map[string]string{}
	data, err := readInside(dir, file)
	if err != nil {
		return out
	}
	var doc struct {
		Services map[string]struct {
			Image string `yaml:"image"`
		} `yaml:"services"`
	}
	if yaml.NewDecoder(bytes.NewReader(data)).Decode(&doc) != nil {
		return out
	}
	for _, service := range services {
		out[service] = doc.Services[service].Image
	}
	return out
}

// requiredSecretNames paketin kullanıcıdan girilmesi gereken (varsayılansız, üretilmeyen) gizli parametrelerinin adlarıdır.
func requiredSecretNames(pkg *Package) []string {
	var names []string
	for _, p := range pkg.Parameters {
		if p.Type == ParamSecret && p.IsRequired() {
			names = append(names, p.Name)
		}
	}
	return names
}

// testRun başlatılmış bir deneme kurulumudur (bellekte; yeniden başlatmada kaybolur, geçici örneği açılış süpürmesi kaldırır).
type testRun struct {
	id       string
	key      string
	created  time.Time
	finished time.Time
	result   TestResult
	done     chan struct{}
}

// testRunTTL biten bir denemenin durum sorgusunda ne kadar tutulduğudur; maxTestRuns bellekte tutulan en çok kayıttır.
const (
	testRunTTL  = time.Hour
	maxTestRuns = 50
)

// StartTest deneme kurulumunu BAŞLATIR ve hemen döner: onay yoksa pending_approval (hiçbir şey kurulmaz), onaylıysa test_id ile running. Özgün paket klasörü çağrının başında bir kez özel bir kopyaya alınır;
// statik denetim, özet, onay ve çalıştırma yalnız bu kopyaya bakar. Sonuç GetTest ile okunur.
func (s *Service) StartTest(ctx context.Context, in TestInput) (TestResult, error) {
	result := TestResult{Checks: []TestCheck{}}
	st, err := s.stagePackage(ctx, in.Path)
	if err != nil {
		return result, err
	}
	pkg := st.pkg
	if len(st.problems) > 0 || pkg == nil {
		st.release()
		result.Status, result.Problems = "invalid", st.problems
		return result, nil
	}
	if s.cfg.Authoring == nil {
		st.release()
		return result, ErrAuthoringUnavailable
	}
	declared := map[string]Parameter{}
	for _, p := range pkg.Parameters {
		declared[p.Name] = p
	}
	for _, name := range sortedMapKeys(in.Parameters) {
		p, ok := declared[name]
		switch {
		case !ok:
			st.release()
			return result, fmt.Errorf("%w: %q", ErrUnknownParameter, name)
		case p.Type == ParamSecret:
			st.release()
			return result, fmt.Errorf("%w (%s): onay ekranında kullanıcı girer", ErrAuthoringSecret, name)
		}
	}
	approved, approval, err := s.ensureApproval(ctx, approvalNeed{
		Kind: domain.AuthoringTestInstall, Name: pkg.Name, Version: pkg.Version, Digest: st.digest, Params: in.Parameters, Summary: s.testSummary(st.dir, pkg), SecretNames: requiredSecretNames(pkg), RequestedBy: in.RequestedBy,
	})
	if err != nil {
		st.release()
		return result, err
	}
	if !approved {
		st.release()
		result.Status, result.ApprovalID, result.Link = StepPendingApproval, approval.ID, "/marketplace/"+AuthoringLink(approval.ID)
		return result, nil
	}
	key := approvalKey(domain.AuthoringTestInstall, st.digest, paramsHash(in.Parameters))
	secrets := s.testSecretsFor(key)
	run := &testRun{id: randomID("pt_", 8), key: key, created: s.cfg.Now(), done: make(chan struct{}), result: TestResult{Status: "running", Checks: []TestCheck{}}}
	run.result.TestID = run.id
	// Aynı paket özeti ve parametrelerle sürmekte olan bir deneme varsa yenisi açılmaz (ajan beklerken aynı çağrıyı tekrarlayabilir); denetim ve kayıt tek kilit altında yapılır.
	if existing := s.registerTest(run); existing != "" {
		st.release()
		return TestResult{Status: "running", TestID: existing, Checks: []TestCheck{}}, nil
	}
	if !s.startJob("authoring-test:"+run.id, func(jobCtx context.Context) {
		defer st.release()
		// Gizli değerler koşu bitince bellekten silinir: yeniden deneme onay ekranında yeniden sorulur.
		defer s.dropTestSecrets(key)
		finished := s.executeTest(jobCtx, st, in.Parameters, secrets)
		finished.TestID = run.id
		s.finishTest(run, finished)
	}) {
		st.release()
		s.dropTestSecrets(key)
		s.finishTest(run, TestResult{Status: "failed", Reason: "sunucu kapanıyor", Checks: []TestCheck{}, TestID: run.id})
	}
	return TestResult{Status: "running", TestID: run.id, Checks: []TestCheck{}}, nil
}

// registerTest denemeyi kaydeder; aynı anahtarla sürmekte olan bir deneme varsa kayıt YAPMAZ ve onun kimliğini döner (denetim ve kayıt tek kilit altındadır).
func (s *Service) registerTest(run *testRun) (existing string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, other := range s.tests {
		if other.key != run.key {
			continue
		}
		select {
		case <-other.done:
		default:
			return id
		}
	}
	cutoff := s.cfg.Now().Add(-testRunTTL)
	for id, old := range s.tests {
		select {
		case <-old.done:
			if old.finished.Before(cutoff) {
				delete(s.tests, id)
			}
		default:
		}
	}
	for len(s.tests) >= maxTestRuns {
		var oldest *testRun
		for _, candidate := range s.tests {
			select {
			case <-candidate.done:
				if oldest == nil || candidate.finished.Before(oldest.finished) {
					oldest = candidate
				}
			default:
			}
		}
		if oldest == nil {
			break
		}
		delete(s.tests, oldest.id)
	}
	s.tests[run.id] = run
	return ""
}

func (s *Service) finishTest(run *testRun, result TestResult) {
	s.mu.Lock()
	run.result = result
	run.finished = s.cfg.Now()
	s.mu.Unlock()
	close(run.done)
}

func (s *Service) dropTestSecrets(key string) {
	s.mu.Lock()
	delete(s.testSecrets, key)
	delete(s.testSecretsAt, key)
	s.mu.Unlock()
	s.invalidateSecrets()
}

// GetTest bir deneme kurulumunun anlık durumunu verir (running ya da son sonuç).
func (s *Service) GetTest(id string) (TestResult, error) {
	s.dropExpiredTestSecrets() // süresi dolan onayın gizli değerleri her sorguda da temizlenir (yalnız onay yollarına bağlı kalmaz)
	s.mu.Lock()
	defer s.mu.Unlock()
	run, ok := s.tests[id]
	if !ok {
		return TestResult{}, ErrUnknownTest
	}
	// Biten sonuç 1 saat sonra sorgulanamaz (TTL).
	select {
	case <-run.done:
		if run.finished.Before(s.cfg.Now().Add(-testRunTTL)) {
			delete(s.tests, id)
			return TestResult{}, ErrUnknownTest
		}
	default:
	}
	return run.result, nil
}

// WaitTest bir denemenin bitmesini en çok d kadar bekler (en çok 120 sn) ve anlık durumu verir.
func (s *Service) WaitTest(ctx context.Context, id string, d time.Duration) (TestResult, error) {
	if d > 120*time.Second {
		d = 120 * time.Second
	}
	s.mu.Lock()
	run, ok := s.tests[id]
	s.mu.Unlock()
	if !ok {
		return TestResult{}, ErrUnknownTest
	}
	if d > 0 {
		timer := time.NewTimer(d)
		defer timer.Stop()
		select {
		case <-run.done:
		case <-timer.C:
		case <-ctx.Done():
		}
	}
	return s.GetTest(id)
}

// TestPackage deneme kurulumunu başlatır ve bitmesini bekler (eşzamanlı kullanım: komut satırı ve testler); onay yoksa pending_approval hemen döner.
func (s *Service) TestPackage(ctx context.Context, in TestInput) (TestResult, error) {
	started, err := s.StartTest(ctx, in)
	if err != nil || started.TestID == "" {
		return started, err
	}
	s.mu.Lock()
	run := s.tests[started.TestID]
	s.mu.Unlock()
	select {
	case <-run.done:
	case <-ctx.Done():
	}
	return s.GetTest(started.TestID)
}

// executeTest onaylanmış bir deneme kurulumunu özel kopya üzerinde çalıştırır; her durumda geçici örneği kaldırır. Sıra: sırada bekle (kopya zaten alınmış ve onaylanmıştır), özeti yeniden doğrula, portları
// yeniden eşle, kopyayı eşleme SONRASI gerçek doğrulayıcıyla (compose ilkesi ve exec izinleri dahil) yeniden denetle, kur, çalıştır, kaldır.
func (s *Service) executeTest(ctx context.Context, st *stagedPackage, given, secrets map[string]string) (result TestResult) {
	result.Checks = []TestCheck{}
	select {
	case s.testSem <- struct{}{}:
		defer func() { <-s.testSem }()
	case <-ctx.Done():
		result.Status, result.Reason = "failed", "iptal edildi"
		return result
	}
	if s.authoringHook != nil {
		s.authoringHook("approved", st.source, st.dir)
	}
	if err := st.verify(st.digest); err != nil {
		result.Status, result.Reason = "failed", err.Error()
		return result
	}
	// Onaylanan kopya salt okunurdur ve değişmez; eşleme ve doğrulama onun YAZILABİLİR bir çalışma kopyasında yapılır (kopyanın özeti de onaylananla karşılaştırılır).
	runDir, err := s.makeTemp("testrun-")
	if err != nil {
		result.Status, result.Reason = "failed", "geçici klasör oluşturulamadı"
		return result
	}
	defer os.RemoveAll(runDir)
	if _, err = copyPackage(st.dir, runDir); err != nil {
		result.Status, result.Reason = "failed", "paket kopyalanamadı: "+s.Scrub(err.Error())
		return result
	}
	if s.authoringHook != nil {
		s.authoringHook("work", st.source, runDir)
	}
	if got, digestErr := Digest(runDir); digestErr != nil || got != st.digest {
		result.Status, result.Reason = "failed", ErrChangedAfterApproval.Error()
		return result
	}
	ports, paramPorts, err := s.remapComposePorts(runDir, st.pkg)
	if err != nil {
		result.Status, result.Reason = "failed", s.Scrub(err.Error())
		return result
	}
	result.Ports = ports
	// Eşlenen portu taşıyan parametre değeri, kullanıcının verdiğini ezer (kopya: çağıranın haritası değişmez).
	if len(paramPorts) > 0 {
		merged := make(map[string]string, len(given)+len(paramPorts))
		for key, value := range given {
			merged[key] = value
		}
		for key, value := range paramPorts {
			merged[key] = value
		}
		given = merged
	}
	if s.authoringHook != nil {
		s.authoringHook("remapped", st.source, runDir)
	}
	detail := resolve(entry{source: localSource, dir: runDir, name: st.pkg.Name})
	if !detail.Valid || detail.Manifest == nil {
		result.Status, result.Reason, result.Problems = "failed", "Port eşlemesinden sonra paket doğrulamadan geçmedi", withFixes(detail.Problems)
		return result
	}
	stagePkg := detail.Manifest
	if err = s.checkRequirements(ctx, stagePkg); err != nil {
		result.Status, result.Reason = "failed", s.Scrub(err.Error())
		return result
	}
	params, err := resolveParams(stagePkg, given, secrets, nil)
	if err != nil {
		result.Status, result.Reason = "failed", s.Scrub(err.Error())
		return result
	}
	instanceID := randomID("pk_", 8)
	// "Çalışan deneme" işareti örnek kaydı yazılmadan ÖNCE konur: açılış süpürmesi bu kimliğe dokunamaz (kayıt ile işaret arasında dar bir pencere kalmaz).
	s.setTesting(instanceID, true)
	unlockInstance := s.lock("instance:" + instanceID)
	prepared, err := s.materialise(context.WithoutCancel(ctx), instanceID, detail, detail.Digest, params, true)
	unlockInstance() // kilit yalnız kayıt ve nesne oluşturma sırasında tutulur (Approve gibi); çalıştırma ve kaldırma kendi kilidini alır
	if err != nil {
		s.setTesting(instanceID, false)
		result.Status, result.Reason = "failed", s.maskAuthoring(err.Error(), &params)
		return result
	}
	result.Project = projectName(prepared.instance)
	defer func() {
		// Deneme örneği HER durumda kaldırılır (birimleri dahil); başarısız olursa kayıt test bayrağıyla kalır ve açılış süpürmesi yeniden dener.
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		if _, cleanupErr := s.Uninstall(cleanupCtx, instanceID, true); cleanupErr != nil {
			result.Reason = strings.TrimSpace(result.Reason + " Temizlik tamamlanamadı (açılışta yeniden denenir): " + s.maskAuthoring(cleanupErr.Error(), &params))
		}
		s.setTesting(instanceID, false)
	}()
	runCtx, cancel := context.WithTimeout(ctx, authoringTestTimeout)
	defer cancel()
	final := s.run(runCtx, prepared.instance, prepared.pkg, &prepared.params, prepared.targets, prepared.launchers, prepared.connectors, false)
	timedOut := runCtx.Err() != nil
	result.LogsTail = s.logsTail(context.WithoutCancel(ctx), projectName(prepared.instance), prepared.pkg, &params)
	switch {
	case timedOut:
		result.Status, result.Readiness, result.Reason = "failed", domain.PackageFailed, fmt.Sprintf("Deneme %d dakikada tamamlanmadı ya da iptal edildi", int(authoringTestTimeout.Minutes()))
	case final.Status == domain.PackageReady:
		result.Status, result.Readiness = "passed", domain.PackageReady
	default:
		result.Status, result.Readiness, result.Reason = "failed", final.Status, s.maskAuthoring(final.StatusReason, &params)
	}
	result.Checks = testChecks(stagePkg, final.Status, result.Reason, timedOut)
	return result
}

var checkFailure = regexp.MustCompile(`^denetim başarısız: ([^:]+): `)

// testChecks hazır olma ve paket denetimlerinin sonucunu listeler: app için hazır olma denetimi, mcp için bağlantı ve her bildirimdeki denetim (başarısız olanın adı nedenden okunur, sonrakiler koşulmaz).
func testChecks(pkg *Package, status, reason string, timedOut bool) []TestCheck {
	checks := []TestCheck{}
	ok := status == domain.PackageReady && !timedOut
	for _, capability := range pkg.Provides {
		switch capability.Type {
		case CapApp:
			message := ""
			if !ok {
				message = reason
			}
			checks = append(checks, TestCheck{Name: "ready:" + capability.ID, OK: ok, Message: message})
		case CapMCP:
			if capability.MCP == nil {
				continue
			}
			connected := ok || (status == domain.PackageNotReady && strings.HasPrefix(reason, "denetim başarısız"))
			if connected {
				checks = append(checks, TestCheck{Name: "connect:" + capability.ID, OK: true})
			} else {
				checks = append(checks, TestCheck{Name: "connect:" + capability.ID, OK: false, Message: reason})
				continue
			}
			failedTool := ""
			if match := checkFailure.FindStringSubmatch(reason); match != nil {
				failedTool = strings.TrimSpace(match[1])
			}
			failed := false
			for _, check := range capability.MCP.Checks {
				name := "check:" + check.Tool
				switch {
				case failed:
					checks = append(checks, TestCheck{Name: name, OK: false, Message: "önceki denetim başarısız: koşulmadı"})
				case failedTool == check.Tool:
					failed = true
					checks = append(checks, TestCheck{Name: name, OK: false, Message: reason})
				default:
					checks = append(checks, TestCheck{Name: name, OK: true})
				}
			}
		}
	}
	return checks
}

// logsTail uygulama servislerinin son günlük satırlarını birleştirir; gizli değerler ve sunucu yolları silinir, en çok 4 KiB'ın SONU kalır.
func (s *Service) logsTail(ctx context.Context, project string, pkg *Package, params *ResolvedParams) string {
	var parts []string
	for _, capability := range pkg.Provides {
		if capability.Type != CapApp {
			continue
		}
		for _, service := range capability.App.Services {
			logs, err := s.cfg.Platform.ServiceLogs(ctx, project, service, 40)
			if err != nil || strings.TrimSpace(logs) == "" {
				continue
			}
			parts = append(parts, "== "+service+" ==\n"+strings.TrimRight(logs, "\n"))
		}
	}
	return tailBytes(s.maskAuthoring(strings.Join(parts, "\n"), params), logsTailBytes)
}

// tailBytes metnin son max baytını verir (karakter ortasında kesmez).
func tailBytes(text string, max int) string {
	if len(text) <= max {
		return text
	}
	cut := text[len(text)-max:]
	for len(cut) > 0 && !utf8.RuneStart(cut[0]) {
		cut = cut[1:]
	}
	return cut
}

func (s *Service) setTesting(id string, on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if on {
		s.testing[id] = true
	} else {
		delete(s.testing, id)
	}
}

func (s *Service) isTesting(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.testing[id]
}

// SweepTestInstances açılışta test bayraklı örnekleri (çöken ya da yarıda kalan deneme kurulumları) kaldırır (birimleriyle). Hata günlüğe yazılır, sonraki açılışta yeniden denenir.
func (s *Service) SweepTestInstances(ctx context.Context) int {
	instances, err := s.cfg.Repo.PackageInstances(ctx)
	if err != nil {
		return 0
	}
	removed := 0
	for _, instance := range instances {
		if !instance.Test || s.isTesting(instance.ID) {
			continue
		}
		if _, err = s.Uninstall(ctx, instance.ID, true); err != nil {
			s.cfg.Logf("pazar yeri: açılış temizliği deneme örneğini kaldıramadı: %s: %v", instance.ShortID, err)
			continue
		}
		s.cfg.Logf("pazar yeri: açılış temizliği deneme örneğini kaldırdı: %s", instance.ShortID)
		removed++
	}
	return removed
}

// tempRoot bu sunucuya (veri klasörüne) ait geçici klasör kökünü verir: $TMPDIR/agentshell-<uid>-<veri klasörü özeti kısaltması>. Tüm özel kopyalar, çalışma kopyaları ve yazım iskeleleri yalnız burada
// oluşur; ortak sistem geçici klasöründeki başka klasörlere (ve aynı makinede çalışan başka bir sunucunun köküne) dokunulmaz.
func (s *Service) tempRoot() string {
	sum := sha256.Sum256([]byte(s.cfg.InstancesDir))
	return filepath.Join(os.TempDir(), fmt.Sprintf("agentshell-%d-%s", os.Getuid(), hex.EncodeToString(sum[:])[:10]))
}

// makeTemp kök altında yeni bir geçici klasör açar (kök yoksa 0700 oluşturulur).
func (s *Service) makeTemp(prefix string) (string, error) {
	root := s.tempRoot()
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", err
	}
	if err := checkTempRoot(root); err != nil {
		return "", err
	}
	return os.MkdirTemp(root, prefix)
}

// checkTempRoot kök klasörün gerçek bir klasör (sembolik bağ değil), bu kullanıcıya ait ve yalnız ona açık (0700) olduğunu doğrular: ortak bir /tmp'te başkası aynı adı önceden sembolik bağ olarak
// açıp süpürmenin onun hedefini silmesini ya da kopyaların okunmasını sağlayamaz.
func checkTempRoot(root string) error {
	info, err := os.Lstat(root)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("geçici klasör kökü gerçek bir klasör değil")
	}
	if stat, ok := info.Sys().(*syscall.Stat_t); ok && int(stat.Uid) != os.Getuid() {
		return errors.New("geçici klasör kökü başka bir kullanıcıya ait")
	}
	if info.Mode().Perm()&0o077 != 0 {
		return errors.New("geçici klasör kökü yalnız sahibine açık (0700) olmalı")
	}
	return nil
}

// SweepAuthoringTemp açılışta önceki bir çökme ya da kill -9 sonrası kalan geçici klasörleri siler: onaylanan kopya salt okunurdur (0500), bu yüzden önce yazılabilir kılınır. YALNIZ bu sunucunun kendi
// geçici kökünün içine bakar (başka bir sunucunun kökü ya da ortak geçici klasördeki öteki klasörler dokunulmaz); açılışta (hiçbir çağrı başlamadan) çağrılır. Silinen sayıyı döner.
func (s *Service) SweepAuthoringTemp() int {
	root := s.tempRoot()
	if checkTempRoot(root) != nil {
		return 0 // yok, sembolik bağ, başkasının ya da gevşek izinli: hiçbir şeye dokunulmaz
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return 0
	}
	removed := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		path := filepath.Join(root, entry.Name())
		makeTreeWritable(path)
		if os.RemoveAll(path) == nil {
			removed++
		}
	}
	return removed
}
