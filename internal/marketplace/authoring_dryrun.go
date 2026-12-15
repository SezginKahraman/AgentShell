package marketplace

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

// package_validate deneme çalıştırması (dry_run): compose için `docker compose config` (hiçbir şey çekilmez ya da başlatılmaz), MCP için sunucuyu başlat ya da bağlan, initialize, tools/list, durdur.
// Süreç başlatan ya da bir adrese bağlanan adımlar paket özeti başına bir kez kullanıcının panelden onayını ister; onay yoksa hiçbir süreç başlatılmaz ve hiçbir yere bağlanılmaz.

// authoringStepTimeout her deneme adımının üst süresidir (testler kısaltır).
var authoringStepTimeout = 30 * time.Second

// MCPProbeTool deneme bağlantısında bulunan bir araçtır.
type MCPProbeTool struct {
	Name        string
	Description string
}

// MCPProbeResult deneme bağlantısının sonucudur.
type MCPProbeResult struct {
	Tools []MCPProbeTool
	Notes []string
}

// MCPProber bir bağlayıcı kaydını tek seferlik dener: bağlanır, initialize ve tools/list yapar, bağlantıyı (ve süreci) kapatır. Gerçeği internal/connectors.Probe'dur.
type MCPProber interface {
	Probe(ctx context.Context, rec domain.Connector, values map[string]string) (MCPProbeResult, error)
}

// composeConfigurer Platform'un isteğe bağlı yeteneğidir: bir klasördeki compose dosyalarını `docker compose config` ile çözer (hiçbir şey çekilmez ya da başlatılmaz).
type composeConfigurer interface {
	ComposeConfig(ctx context.Context, dir string, files []string) error
}

// Adım durumları.
const (
	StepOK              = "ok"
	StepFailed          = "failed"
	StepSkipped         = "skipped"
	StepPendingApproval = "pending_approval"
)

// DryRunStep deneme çalıştırmasının tek adımıdır.
type DryRunStep struct {
	Kind       string `json:"kind"` // compose_config, mcp_stdio, mcp_http
	Capability string `json:"capability"`
	Status     string `json:"status"`
	Message    string `json:"message,omitempty"`
}

// DryRunTool deneme bağlantısında bulunan bir araçtır.
type DryRunTool struct {
	Name       string `json:"name"`
	Capability string `json:"capability"`
	// Writes araç adının yazan bir araca benzediğini söyler (add, create, delete...); WriteDeclared tools.writes içinde olup olmadığıdır.
	Writes        bool `json:"writes,omitempty"`
	WriteDeclared bool `json:"write_declared,omitempty"`
}

// DryRunResult package_validate dry_run sonucudur. Status passed, failed ya da pending_approval; bekleyen onayın kimliği ve panel bağlantısı verilir (ajan beklemek için aynı çağrıyı tekrarlar).
type DryRunResult struct {
	Status     string       `json:"status"`
	ApprovalID string       `json:"approval_id,omitempty"`
	Link       string       `json:"link,omitempty"`
	Steps      []DryRunStep `json:"steps"`
	Tools      []DryRunTool `json:"tools,omitempty"`
	Warnings   []string     `json:"warnings,omitempty"`
}

var writeWords = map[string]bool{"add": true, "create": true, "delete": true, "update": true, "set": true, "send": true, "post": true, "put": true, "remove": true, "write": true}

var camelBoundary = regexp.MustCompile(`([a-z0-9])([A-Z])`)

// looksLikeWrite bir araç adının yazan bir araca benzeyip benzemediğini söyler: ad, alt çizgi/tire/camelCase sınırlarında sözcüklere ayrılır ve sözcüklerden biri yazma fiillerindendir.
func looksLikeWrite(tool string) bool {
	spaced := camelBoundary.ReplaceAllString(tool, "$1 $2")
	for _, word := range strings.FieldsFunc(strings.ToLower(spaced), func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') }) {
		if writeWords[word] {
			return true
		}
	}
	return false
}

// placeholderParams deneme için parametre değerleri üretir: varsayılanı olmayan zorunlu parametreye yer tutucu verilir; gizli parametrelere (zorunlu olanlar hariç, onlar requiredSecret olarak bildirilir) yer tutucu
// gizli değer verilir. Dönen secrets haritası resolveParams'ın gizli değer girdisidir.
func placeholderParams(pkg *Package, secretsToo bool) (given, secrets map[string]string, requiredSecret bool) {
	given, secrets = map[string]string{}, map[string]string{}
	for _, p := range pkg.Parameters {
		switch {
		case p.Type == ParamSecret:
			if p.IsRequired() && !secretsToo {
				requiredSecret = true
				continue
			}
			if p.Default == nil && !p.Generate {
				secrets[p.Name] = "deneme-gizli-degeri"
			}
		case p.Default != nil || !p.IsRequired():
		case p.Type == ParamInt:
			given[p.Name] = "1"
		case p.Type == ParamBool:
			given[p.Name] = "false"
		case p.Type == ParamChoice && len(p.Choices) > 0:
			given[p.Name] = p.Choices[0]
		default:
			given[p.Name] = "ornek"
		}
	}
	return given, secrets, requiredSecret
}

// capabilitySummary onay ekranında gösterilen "ne çalışacak" satırıdır (gizli değer yok: bildirimdeki ${AD} başvuruları olduğu gibi).
func capabilitySummary(capability Capability) string {
	mcp := capability.MCP
	if mcp.Transport == "stdio" {
		return fmt.Sprintf("Süreç başlatılır (%s): %s", capability.ID, strings.Join(append([]string{mcp.Command}, mcp.Args...), " "))
	}
	return fmt.Sprintf("Adrese bağlanılır (%s): %s", capability.ID, mcp.URL)
}

// DryRun paketin deneme çalıştırmasını yapar (bkz. dosya başı). Yalnız özel kopyaya (st) bakar: onay kopyanın özetine verilir ve çalıştırmadan önce kopyanın özeti onaylananla yeniden karşılaştırılır; fark
// varsa hiçbir şey çalışmaz (ErrChangedAfterApproval). Adımlar kopyanın bir çalışma kopyasında koşar (süreçler ve .env kopyanın özetini bozmaz).
func (s *Service) DryRun(ctx context.Context, st *stagedPackage, requestedBy string) DryRunResult {
	result := DryRunResult{Status: "passed", Steps: []DryRunStep{}}
	pkg := st.pkg
	var mcpCaps []Capability
	for _, capability := range pkg.Provides {
		if capability.Type == CapMCP && capability.MCP != nil {
			mcpCaps = append(mcpCaps, capability)
		}
	}
	approved, approval, approvalErr := true, domain.AuthoringApproval{}, error(nil)
	if len(mcpCaps) > 0 {
		approved, approval, approvalErr = s.dryRunApproval(ctx, pkg, st.digest, mcpCaps, requestedBy)
	}
	if s.authoringHook != nil {
		s.authoringHook("approved", st.source, st.dir)
	}
	if err := st.verify(st.digest); err != nil {
		result.Status = "failed"
		result.Steps = append(result.Steps, DryRunStep{Kind: "doğrulama", Status: StepFailed, Message: err.Error()})
		return result
	}
	work, err := os.MkdirTemp("", "agentshell-dryrun-*")
	if err != nil {
		result.Status = "failed"
		result.Steps = append(result.Steps, DryRunStep{Kind: "hazırlık", Status: StepFailed, Message: "geçici klasör oluşturulamadı"})
		return result
	}
	defer os.RemoveAll(work)
	if _, err = copyPackage(st.dir, work); err != nil {
		result.Status = "failed"
		result.Steps = append(result.Steps, DryRunStep{Kind: "hazırlık", Status: StepFailed, Message: "paket kopyalanamadı: " + s.Scrub(err.Error())})
		return result
	}
	if s.authoringHook != nil {
		s.authoringHook("work", st.source, work)
	}
	// Çalışma kopyasının özeti de onaylananla karşılaştırılır: başlamadan önce hiçbir fark yoktur.
	if got, digestErr := Digest(work); digestErr != nil || got != st.digest {
		result.Status = "failed"
		result.Steps = append(result.Steps, DryRunStep{Kind: "doğrulama", Status: StepFailed, Message: ErrChangedAfterApproval.Error()})
		return result
	}
	result.Steps = append(result.Steps, s.composeDryRun(ctx, work, pkg)...)
	if len(mcpCaps) > 0 {
		switch {
		case approvalErr != nil:
			for _, capability := range mcpCaps {
				result.Steps = append(result.Steps, DryRunStep{Kind: mcpStepKind(capability), Capability: capability.ID, Status: StepSkipped, Message: s.Scrub(approvalErr.Error())})
			}
		case !approved:
			for _, capability := range mcpCaps {
				result.Steps = append(result.Steps, DryRunStep{Kind: mcpStepKind(capability), Capability: capability.ID, Status: StepPendingApproval, Message: "Kullanıcı onayı bekleniyor: süreç başlatılır ya da bir adrese bağlanılır"})
			}
			result.Status, result.ApprovalID, result.Link = StepPendingApproval, approval.ID, "/marketplace/"+AuthoringLink(approval.ID)
			return result
		default:
			for _, capability := range mcpCaps {
				step, tools, warnings := s.mcpDryRun(ctx, work, pkg, capability)
				result.Steps = append(result.Steps, step)
				result.Tools = append(result.Tools, tools...)
				result.Warnings = append(result.Warnings, warnings...)
			}
		}
	}
	for _, step := range result.Steps {
		if step.Status == StepFailed {
			result.Status = "failed"
		}
	}
	return result
}

func mcpStepKind(capability Capability) string {
	if capability.MCP.Transport == "stdio" {
		return "mcp_stdio"
	}
	return "mcp_http"
}

func (s *Service) dryRunApproval(ctx context.Context, pkg *Package, digest string, caps []Capability, requestedBy string) (bool, domain.AuthoringApproval, error) {
	summary := make([]string, 0, len(caps))
	for _, capability := range caps {
		summary = append(summary, capabilitySummary(capability))
	}
	return s.ensureApproval(ctx, approvalNeed{Kind: domain.AuthoringDryRun, Name: pkg.Name, Version: pkg.Version, Digest: digest, Summary: summary, RequestedBy: requestedBy})
}

// composeDryRun app yetenekleri için `docker compose config` adımlarını koşar (onay istemez: hiçbir şey çekilmez, başlatılmaz; compose ilkesi paketin statik denetiminden geçmiştir).
func (s *Service) composeDryRun(ctx context.Context, stage string, pkg *Package) []DryRunStep {
	var steps []DryRunStep
	targets := s.appTargets(stage, pkg)
	if len(targets) == 0 {
		return nil
	}
	given, secrets, _ := placeholderParams(pkg, true)
	params, err := resolveParams(pkg, given, secrets, nil)
	configurer, hasConfigurer := s.cfg.Platform.(composeConfigurer)
	for _, target := range targets {
		step := DryRunStep{Kind: "compose_config", Capability: target.capability.ID}
		switch {
		case err != nil:
			step.Status, step.Message = StepFailed, "parametreler için örnek değer üretilemedi: "+s.Scrub(err.Error())+" (parametreye varsayılan ver)"
		case !hasConfigurer:
			step.Status, step.Message = StepSkipped, "compose config bu ortamda kullanılamıyor"
		default:
			if dockerErr := s.cfg.Platform.DockerAvailable(ctx); dockerErr != nil {
				step.Status, step.Message = StepSkipped, "Docker kullanılamıyor: compose config atlandı"
				break
			}
			if writeErr := writeEnvFile(target.dir, "as-dryrun", &params); writeErr != nil {
				step.Status, step.Message = StepFailed, ".env yazılamadı"
				break
			}
			stepCtx, cancel := context.WithTimeout(ctx, authoringStepTimeout)
			cfgErr := configurer.ComposeConfig(stepCtx, target.dir, []string{target.file})
			cancel()
			if cfgErr != nil {
				step.Status, step.Message = StepFailed, "docker compose config başarısız: "+s.maskAuthoring(cfgErr.Error(), &params)
			} else {
				step.Status, step.Message = StepOK, "compose dosyası çözüldü (hiçbir şey çekilmedi ya da başlatılmadı)"
			}
		}
		steps = append(steps, step)
	}
	return steps
}

// maskAuthoring bir metinden gizli değerleri (parametre ve örnek parolaları) ve sunucu yollarını siler.
func (s *Service) maskAuthoring(text string, params *ResolvedParams) string {
	if params != nil {
		text = redactor(params)(text)
	}
	for _, secret := range s.SecretValues() {
		if len(secret) >= 4 {
			text = strings.ReplaceAll(text, secret, MaskedValue)
		}
	}
	return s.Scrub(text)
}

// mcpDryRun bir MCP yeteneği için başlat/bağlan, initialize, tools/list, durdur adımını koşar. Gizli parametre gerekiyorsa başlatılmaz.
func (s *Service) mcpDryRun(ctx context.Context, stage string, pkg *Package, capability Capability) (DryRunStep, []DryRunTool, []string) {
	step := DryRunStep{Kind: mcpStepKind(capability), Capability: capability.ID}
	given, secrets, requiredSecret := placeholderParams(pkg, false)
	if requiredSecret {
		step.Status, step.Message = StepSkipped, "Gizli parametre gerekiyor; package_test ile deneyin"
		return step, nil, nil
	}
	if s.cfg.Prober == nil {
		step.Status, step.Message = StepSkipped, "MCP deneme bağlantısı bu ortamda yapılandırılmadı"
		return step, nil, nil
	}
	params, err := resolveParams(pkg, given, secrets, nil)
	if err != nil {
		step.Status, step.Message = StepFailed, "parametreler için örnek değer üretilemedi: "+s.Scrub(err.Error())+" (parametreye varsayılan ver)"
		return step, nil, nil
	}
	rec, err := renderConnector(domain.PackageInstance{ID: "dry-run"}, stage, capability, &params)
	if err != nil {
		step.Status, step.Message = StepFailed, "bağlayıcı yapılandırması üretilemedi: "+s.maskAuthoring(err.Error(), &params)
		return step, nil, nil
	}
	rec.Dir, rec.Test = stage, true // deneme çalıştırmasının süreci Run listelerinde varsayılan olarak görünmez
	stepCtx, cancel := context.WithTimeout(ctx, authoringStepTimeout)
	defer cancel()
	probed, err := s.cfg.Prober.Probe(stepCtx, rec, params.Values)
	if err != nil {
		message := err.Error()
		if stepCtx.Err() != nil {
			message = fmt.Sprintf("%d sn içinde tamamlanamadı", int(authoringStepTimeout.Seconds()))
		}
		step.Status, step.Message = StepFailed, s.maskAuthoring(message, &params)
		return step, nil, nil
	}
	step.Status, step.Message = StepOK, fmt.Sprintf("initialize ve tools/list tamam: %d araç", len(probed.Tools))
	var tools []DryRunTool
	var warnings []string
	for _, tool := range probed.Tools {
		item := DryRunTool{Name: tool.Name, Capability: capability.ID}
		if looksLikeWrite(tool.Name) {
			item.Writes, item.WriteDeclared = true, writesTool(capability.MCP.Tools.Writes, tool.Name)
			if !item.WriteDeclared {
				warnings = append(warnings, fmt.Sprintf("%s aracı yazan bir araca benziyor ama tools.writes içinde yok: kullanıcı onayı istemeden çalışır", tool.Name))
			}
		}
		tools = append(tools, item)
	}
	for _, note := range probed.Notes {
		warnings = append(warnings, s.Scrub(note))
	}
	return step, tools, warnings
}

// ValidateWithDryRun statik denetimi ve (istenirse) deneme çalıştırmasını birlikte yapar. Deneme yalnız statik denetim sorunsuzsa koşulur.
func (s *Service) ValidateWithDryRun(ctx context.Context, path string, dryRun bool, requestedBy string) (ValidateResult, error) {
	st, err := s.stagePackage(ctx, path)
	if err != nil {
		return ValidateResult{}, err
	}
	defer st.release()
	result := staticResult(st)
	if dryRun && result.Valid && st.pkg != nil {
		run := s.DryRun(ctx, st, requestedBy)
		result.DryRun = &run
	}
	return result, nil
}
