package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/agentshell/agentshell/internal/connectors"
	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/marketplace"
)

// Yazım kiti uçları (M4a): /api/marketplace/authoring/... Ajanlara açıktır (MCP araçları buradan geçer); her uç yalnız yerel kaynak klasörlerindeki paketlere dokunur. Bir süreç başlatan ya da bir
// adrese bağlanan deneme çalıştırması ve deneme kurulumu paket özeti başına bir kez panelden onay ister: onay uçları yalnız panelden çağrılır.

// liveProber marketplace.MCPProber'ın gerçek uygulamasıdır: connectors.Probe ile bağlanır; stdio süreci görünür bir Run olarak başlar (liveLauncher).
type liveProber struct {
	s       *Server
	version string
}

func (p liveProber) Probe(ctx context.Context, rec domain.Connector, values map[string]string) (marketplace.MCPProbeResult, error) {
	result, err := connectors.Probe(ctx, liveLauncher{s: p.s}, rec, values, connectors.Limits{}, p.version)
	if err != nil {
		return marketplace.MCPProbeResult{}, err
	}
	out := marketplace.MCPProbeResult{Notes: result.Notes}
	for _, tool := range result.Tools {
		out.Tools = append(out.Tools, marketplace.MCPProbeTool{Name: tool.Name, Description: tool.Description})
	}
	return out, nil
}

// ComposeConfig marketplace'in isteğe bağlı compose config yeteneğidir: hiçbir şey çekilmez ya da başlatılmaz.
func (p livePlatform) ComposeConfig(ctx context.Context, dir string, files []string) error {
	compose, err := p.s.manager.DockerCompose(ctx, true)
	if err != nil {
		return dockerConfigError(err)
	}
	_, err = compose.Config(ctx, dir, files, nil)
	return err
}

type authoringInitBody struct {
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Description string `json:"description,omitempty"`
	From        string `json:"from,omitempty"`
}

type authoringPathBody struct {
	Path       string            `json:"path"`
	DryRun     bool              `json:"dry_run,omitempty"`
	Parameters map[string]string `json:"parameters,omitempty"`
	// Wait deneme kurulumunun bitmesi için en çok beklenecek saniyedir (en çok 120); 0 ise hemen döner.
	Wait int `json:"wait,omitempty"`
}

type authoringApproveBody struct {
	Secrets map[string]string `json:"secrets,omitempty"`
}

// marketplaceAuthoringAPI /api/marketplace/authoring/{init,validate,test,pack,approvals...}.
func (s *Server) marketplaceAuthoringAPI(w http.ResponseWriter, r *http.Request, rest []string) {
	if s.installs == nil {
		writeError(w, http.StatusServiceUnavailable, "pazar yeri kurulumu yapılandırılmadı")
		return
	}
	switch {
	case len(rest) == 1 && rest[0] == "init":
		s.authoringInit(w, r)
	case len(rest) == 1 && rest[0] == "validate":
		s.authoringValidate(w, r)
	case len(rest) == 1 && rest[0] == "test":
		s.authoringTest(w, r)
	case len(rest) == 2 && rest[0] == "tests":
		s.authoringTestStatus(w, r, rest[1])
	case len(rest) == 1 && rest[0] == "pack":
		s.authoringPack(w, r)
	case len(rest) == 1 && rest[0] == "approvals":
		s.authoringApprovals(w, r)
	case len(rest) == 2 && rest[0] == "approvals":
		s.authoringApproval(w, r, rest[1])
	case len(rest) == 3 && rest[0] == "approvals" && rest[2] == "approve":
		s.authoringDecide(w, r, rest[1], true)
	case len(rest) == 3 && rest[0] == "approvals" && rest[2] == "reject":
		s.authoringDecide(w, r, rest[1], false)
	default:
		writeError(w, http.StatusNotFound, "not found")
	}
}

func (s *Server) authoringInit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		method(w)
		return
	}
	var body authoringInitBody
	if !decode(w, r, &body) {
		return
	}
	result, err := s.installs.Init(r.Context(), marketplace.InitInput{Name: body.Name, Kind: body.Kind, Description: body.Description, From: body.From})
	if err != nil {
		s.marketplaceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (s *Server) authoringValidate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		method(w)
		return
	}
	var body authoringPathBody
	if !decode(w, r, &body) {
		return
	}
	result, err := s.installs.ValidateWithDryRun(r.Context(), body.Path, body.DryRun, s.requestedBy(r))
	if err != nil {
		s.marketplaceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// authoringTest POST /test: deneme kurulumunu BAŞLATIR ve hemen döner ({test_id, status: running} ya da pending_approval); wait (sn, en çok 120) verilirse bitmesi o kadar beklenir.
func (s *Server) authoringTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		method(w)
		return
	}
	var body authoringPathBody
	if !decode(w, r, &body) {
		return
	}
	result, err := s.installs.StartTest(r.Context(), marketplace.TestInput{Path: body.Path, Parameters: body.Parameters, RequestedBy: s.requestedBy(r)})
	if err != nil {
		s.marketplaceError(w, err)
		return
	}
	if result.TestID != "" && body.Wait > 0 {
		if result, err = s.installs.WaitTest(r.Context(), result.TestID, time.Duration(body.Wait)*time.Second); err != nil {
			s.marketplaceError(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, result)
}

// authoringTestStatus GET /tests/{id}[?wait=sn]: bir deneme kurulumunun anlık durumu (running ya da son sonuç).
func (s *Server) authoringTestStatus(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodGet {
		method(w)
		return
	}
	wait, _ := strconv.Atoi(r.URL.Query().Get("wait"))
	result, err := s.installs.WaitTest(r.Context(), id, time.Duration(wait)*time.Second)
	if err != nil {
		s.marketplaceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) authoringPack(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		method(w)
		return
	}
	var body authoringPathBody
	if !decode(w, r, &body) {
		return
	}
	result, problems, err := s.installs.Pack(r.Context(), body.Path)
	if err != nil {
		s.marketplaceError(w, err)
		return
	}
	if len(problems) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": "paket geçersiz: önce package_validate sorunlarını düzelt", "problems": problems})
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) authoringApprovals(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		method(w)
		return
	}
	items, err := s.installs.AuthoringApprovals(r.Context(), r.URL.Query().Get("status"))
	if err != nil {
		s.marketplaceError(w, err)
		return
	}
	if items == nil {
		items = []domain.AuthoringApproval{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"approvals": items})
}

func (s *Server) authoringApproval(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodGet {
		method(w)
		return
	}
	item, err := s.installs.AuthoringApproval(r.Context(), id)
	if err != nil {
		s.marketplaceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

// authoringDecide POST /approvals/{id}/approve|reject (yalnız panel).
func (s *Server) authoringDecide(w http.ResponseWriter, r *http.Request, id string, approve bool) {
	if r.Method != http.MethodPost {
		method(w)
		return
	}
	if !s.dashboardOnly(w, r) {
		return
	}
	var item domain.AuthoringApproval
	var err error
	if approve {
		var body authoringApproveBody
		if !decode(w, r, &body) {
			return
		}
		item, err = s.installs.ApproveAuthoring(r.Context(), id, body.Secrets)
	} else {
		item, err = s.installs.RejectAuthoring(r.Context(), id)
	}
	if err != nil {
		s.marketplaceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

// authoringStatus yazım hatalarının durum kodlarıdır; eşleşme yoksa false döner.
func authoringStatus(err error) (int, bool) {
	switch {
	case errors.Is(err, marketplace.ErrOutsideLocalRoots):
		return http.StatusForbidden, true
	case errors.Is(err, marketplace.ErrAuthoringPendingFull):
		return http.StatusTooManyRequests, true
	case errors.Is(err, marketplace.ErrAuthoringNotFound), errors.Is(err, marketplace.ErrUnknownApproval), errors.Is(err, marketplace.ErrUnknownTest):
		return http.StatusNotFound, true
	case errors.Is(err, marketplace.ErrAuthoringExists):
		return http.StatusConflict, true
	case errors.Is(err, marketplace.ErrAuthoringSecret):
		return http.StatusBadRequest, true
	case errors.Is(err, marketplace.ErrAuthoringUnavailable):
		return http.StatusServiceUnavailable, true
	}
	return 0, false
}
