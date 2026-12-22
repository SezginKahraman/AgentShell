package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"slices"

	"github.com/agentshell/agentshell/internal/domain"
	runtimepkg "github.com/agentshell/agentshell/internal/runtime"
)

// worktreeView bir git worktree'si ile o worktree'de koşan etkin çalışmadır.
type worktreeView struct {
	runtimepkg.WorktreeInfo
	Run *domain.Run `json:"run,omitempty"`
}

// commandWorktrees launcher'ın deposundaki worktree'leri, launcher'ın oradaki etkin çalışmasıyla döner. Worktree bloğu
// olmayan launcher da listelenir: ret başlatırken verilir.
func (s *Server) commandWorktrees(ctx context.Context, commandID string) ([]worktreeView, error) {
	list, err := s.manager.Worktrees(ctx, commandID)
	if err != nil {
		return nil, err
	}
	runs, err := s.store.ActiveWorktreeRuns(ctx, commandID)
	if err != nil {
		return nil, err
	}
	out := make([]worktreeView, len(list))
	for i, info := range list {
		out[i].WorktreeInfo = info
		if j := slices.IndexFunc(runs, func(r domain.Run) bool { return r.Worktree.Path == info.Path }); j >= 0 {
			out[i].Run = &runs[j]
		}
	}
	return out, nil
}

// sameWorktreeSpec iki bloğun saklanan biçimlerini karşılaştırır: boş liste ile verilmemiş liste aynıdır.
func sameWorktreeSpec(a, b *domain.WorktreeSpec) bool {
	left, leftErr := json.Marshal(a)
	right, rightErr := json.Marshal(b)
	return leftErr == nil && rightErr == nil && string(left) == string(right)
}

// namesWorktree durdurma gövdesinde worktree alanı (boş ya da null olsa da) olup olmadığını söyler. Bu uç gövde okumaz;
// okunamayan ya da alanı taşımayan gövde eskisi gibi yok sayılır.
func namesWorktree(w http.ResponseWriter, r *http.Request) bool {
	var body struct {
		Worktree json.RawMessage `json:"worktree"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body)
	return body.Worktree != nil
}

// worktreeStartProblem worktree başlatmada eksik ya da uygulanamayan seçeneği açıklar; sorun yoksa boştur. Hiçbir
// seçenek sessizce yok sayılmaz, hatalı istek de bir şey başlatmaz.
func worktreeStartProblem(opts actionOptions) string {
	switch {
	case opts.Worktree == nil:
		return "upstreams yalnız worktree ile birlikte verilebilir"
	case !filepath.IsAbs(*opts.Worktree):
		return "worktree mutlak bir yol olmalı"
	case opts.GraceTimeoutMS != nil:
		return "grace_timeout_ms worktree başlatmada kullanılmaz"
	case !slices.Contains([]string{"", "spawn", "ready", "exit"}, opts.WaitFor):
		return "wait_for spawn, ready ya da exit olmalı"
	}
	return ""
}
