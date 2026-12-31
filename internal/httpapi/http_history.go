package httpapi

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/store"
)

type httpHistoryCompareInput struct {
	Left  string `json:"left"`
	Right string `json:"right"`
}

// httpHistoryAPI /api/http-requests/{id}/history yollarını sunar: özet liste, tek giriş ve iki girişin karşılaştırması.
// Karşılaştırma hiçbir istek göndermez; girişler yalnız bu isteğe aitse bulunur.
func (s *Server) httpHistoryAPI(w http.ResponseWriter, r *http.Request, request domain.HTTPRequest, rest []string) {
	ctx := r.Context()
	switch {
	case len(rest) == 0:
		if r.Method != http.MethodGet {
			method(w)
			return
		}
		entries, err := s.store.HTTPHistory(ctx, request.ID)
		respond(w, entries, err)
	case len(rest) == 1 && rest[0] == "compare":
		if r.Method != http.MethodPost {
			method(w)
			return
		}
		var input httpHistoryCompareInput
		if !decode(w, r, &input) {
			return
		}
		if strings.TrimSpace(input.Left) == "" || strings.TrimSpace(input.Right) == "" {
			writeError(w, http.StatusBadRequest, "left and right history entry ids are required")
			return
		}
		result, err := s.manager.CompareHTTPHistory(ctx, request.ID, input.Left, input.Right)
		respond(w, result, err)
	case len(rest) == 1:
		if r.Method != http.MethodGet {
			method(w)
			return
		}
		entry, err := s.store.HTTPHistoryEntry(ctx, request.ID, rest[0])
		respond(w, entry, err)
	default:
		writeError(w, http.StatusNotFound, "not found")
	}
}

type settingsPatch struct {
	HTTPHistoryLimit *int `json:"http_history_limit"`
	// RunRetentionDays yalnız panelden yazılabilir: kısaltmak kayıt siler.
	RunRetentionDays    *int    `json:"run_retention_days"`
	WorkItemURLTemplate *string `json:"work_item_url_template"`
	ClaudeCLIPath       *string `json:"claude_cli_path"`
	ClaudeApp           *string `json:"claude_app"`
	// WorkItemPhaseMap Jira durum adı -> faz eşlemesini tümüyle değiştirir; yalnız panelden yazılabilir (konuşmalar tahtanın fazlarını kendiliğinden değiştirmesin).
	WorkItemPhaseMap *map[string]string `json:"work_item_phase_map"`
	// WorkSprints sprint değişikliklerini tümüyle değiştirir (boş nesne hepsini varsayılana döndürür); yalnız panelden yazılabilir.
	WorkSprints *map[string]domain.SprintOverride `json:"work_sprints"`
}

// settingsAPI GET/PUT /api/settings: çalışma alanı ayarlarını okur ve (verilen alanları) yazar.
func (s *Server) settingsAPI(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	switch r.Method {
	case http.MethodGet:
	case http.MethodPut:
		var patch settingsPatch
		if !decode(w, r, &patch) {
			return
		}
		if patch.HTTPHistoryLimit != nil {
			if err := s.store.SetHTTPHistoryLimit(ctx, *patch.HTTPHistoryLimit); err != nil {
				if errors.Is(err, domain.ErrHTTPHistoryLimit) {
					writeError(w, http.StatusBadRequest, err.Error())
					return
				}
				fail(w, err)
				return
			}
			s.catalog("settings.updated", map[string]int{"http_history_limit": *patch.HTTPHistoryLimit})
		}
		if patch.WorkItemURLTemplate != nil {
			if err := s.store.SetWorkItemURLTemplate(ctx, *patch.WorkItemURLTemplate); err != nil {
				if errors.Is(err, domain.ErrWorkItemURLTemplate) {
					writeError(w, http.StatusBadRequest, err.Error())
					return
				}
				fail(w, err)
				return
			}
			s.catalog("settings.updated", map[string]string{"work_item_url_template": *patch.WorkItemURLTemplate})
		}
		if patch.RunRetentionDays != nil {
			if !s.dashboardOnly(w, r) {
				return
			}
			if err := s.store.SetRunRetentionDays(ctx, *patch.RunRetentionDays); err != nil {
				if errors.Is(err, store.ErrRunRetention) {
					writeError(w, http.StatusBadRequest, err.Error())
					return
				}
				fail(w, err)
				return
			}
			s.catalog("settings.updated", map[string]int{"run_retention_days": *patch.RunRetentionDays})
			go s.manager.PruneRuns(context.WithoutCancel(ctx), time.Now())
		}
		if patch.WorkItemPhaseMap != nil {
			if !s.dashboardOnly(w, r) {
				return
			}
			if err := s.store.SetWorkItemPhaseMap(ctx, *patch.WorkItemPhaseMap); err != nil {
				if errors.Is(err, domain.ErrWorkItemPhaseMap) {
					writeError(w, http.StatusBadRequest, err.Error())
					return
				}
				fail(w, err)
				return
			}
			s.catalog("settings.updated", map[string]string{"work_item_phase_map": "updated"})
		}
		if patch.WorkSprints != nil {
			if !s.dashboardOnly(w, r) {
				return
			}
			if err := s.store.SetWorkSprintOverrides(ctx, *patch.WorkSprints); err != nil {
				if errors.Is(err, domain.ErrWorkSprints) {
					writeError(w, http.StatusBadRequest, err.Error())
					return
				}
				fail(w, err)
				return
			}
			s.catalog("settings.updated", map[string]string{"work_sprints": "updated"})
		}
		if patch.ClaudeCLIPath != nil {
			// Bu ayar sohbet çalıştırıcısının yürüteceği ikiliyi seçer: sohbet uçları gibi yalnız panelden değiştirilebilir.
			if !s.dashboardOnly(w, r) {
				return
			}
			path := strings.TrimSpace(*patch.ClaudeCLIPath)
			// Boş değer ayarı kaldırır; dolu değer mutlak yolda çalıştırılabilir bir dosya olmalı (web sohbetleri bunu çalıştırır).
			if path != "" && !executableFile(path) {
				writeError(w, http.StatusBadRequest, domain.ErrClaudeCLIPath.Error())
				return
			}
			if err := s.store.SetClaudeCLIPath(ctx, path); err != nil {
				if errors.Is(err, domain.ErrClaudeCLIPath) {
					writeError(w, http.StatusBadRequest, err.Error())
					return
				}
				fail(w, err)
				return
			}
			s.catalog("settings.updated", map[string]string{"claude_cli_path": path})
		}
		if patch.ClaudeApp != nil {
			if !s.dashboardOnly(w, r) {
				return
			}
			if err := s.store.SetClaudeApp(ctx, *patch.ClaudeApp); err != nil {
				if errors.Is(err, domain.ErrClaudeApp) {
					writeError(w, http.StatusBadRequest, err.Error())
					return
				}
				fail(w, err)
				return
			}
			s.catalog("settings.updated", map[string]string{"claude_app": *patch.ClaudeApp})
		}
	default:
		method(w)
		return
	}
	settings, err := s.store.Settings(ctx)
	respond(w, settings, err)
}

// executableFile yolun mutlak, düz ve çalıştırılabilir bir dosya olup olmadığını söyler.
func executableFile(path string) bool {
	if !filepath.IsAbs(path) {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0
}
