package marketplace

import (
	"strings"
	"testing"

	"github.com/agentshell/agentshell/internal/domain"
)

// Doğrulanmamış paketin 422 sorun iletisi paket değerini yansıtır; ajan görünümü sabit metindir, doğrulanmış paket değişmez.
func TestProblemsErrorAgentViewFixesUnverifiedMessagesOnly(t *testing.T) {
	const marker = "ZZINJECT"
	problems := []Problem{{Path: "parameters[0].default", Message: "varsayılan \"" + marker + "\" seçenekler arasında değil"}, {Path: "provides[0]", Message: "Desteklenmeyen uzak adres"}}
	view := (&ProblemsError{Name: "x", Problems: problems, Unverified: true}).AgentView()
	if strings.Contains(view.Error(), marker) || !strings.Contains(view.Error(), UntrustedProblem) || !strings.Contains(view.Error(), "Desteklenmeyen uzak adres") || view.Problems[0].Path != "parameters[0].default" {
		t.Errorf("%v", view)
	}
	verified := &ProblemsError{Name: "x", Problems: problems}
	if verified.AgentView() != verified || !strings.Contains(verified.Error(), marker) {
		t.Error("doğrulanmış paketin hatası değişmemeli")
	}
}

func TestAgentInstallReasonKeepsOnlyFixedReasonsForUnverifiedFailures(t *testing.T) {
	const marker = "ZZINJECT"
	cases := []struct{ source, status, reason, want string }{
		{SourceMCPRegistry, domain.InstallFailed, "geçersiz paket: " + marker, UntrustedReason},
		{SourceDockerHub, domain.InstallFailed, "docker: " + marker, UntrustedReason},
		{SourceMCPRegistry, domain.InstallFailed, "Desteklenmeyen uzak adres", "Desteklenmeyen uzak adres"},
		{SourceMCPRegistry, domain.InstallFailed, ErrNotInstallable.Error() + ": mcp memstore: Desteklenmeyen paket kimliği", "Desteklenmeyen paket kimliği"},
		{SourceMCPRegistry, domain.InstallFailed, ErrNotInstallable.Error() + ": mcp memstore: " + marker, UntrustedReason},
		{SourceMCPRegistry, domain.InstallPending, SourceDisabledReason, SourceDisabledReason},
		{SourceDockerHub, domain.InstallRejected, "kullanıcı reddetti: " + marker, "kullanıcı reddetti: " + marker},
		{SourceBuiltin, domain.InstallFailed, "iç ayrıntı " + marker, "iç ayrıntı " + marker},
		{SourceDockerHub, domain.InstallFailed, "", ""},
	}
	for _, c := range cases {
		if got := AgentInstallReason(c.source, c.status, c.reason); got != c.want {
			t.Errorf("%+v: %q", c, got)
		}
	}
}
