package workitems

import (
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

func mrRef(label, status string) domain.WorkItemRef {
	return domain.WorkItemRef{Kind: domain.RefKindMR, Label: label, Status: status, AddedAt: time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)}
}

func TestHolderOf(t *testing.T) {
	changed := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	blocker := domain.WorkItemRef{Relation: domain.RelationBlockedBy, Owner: "DevOps", Since: "2026-12-18"}
	cases := []struct {
		name  string
		item  domain.WorkItem
		phase Phase
		refs  []domain.WorkItemRef
		side  string
		who   string
	}{
		{"yazılan ekip", domain.WorkItem{WaitingOn: "Güvenlik ekibi", Blocked: true}, PhaseDevelopment, nil, SideTeam, "Güvenlik ekibi"},
		{"yazılan kullanıcı", domain.WorkItem{WaitingOn: "Kullanıcı"}, PhaseTesting, nil, SideUser, "Sende"},
		{"bloklayanın sahibi", domain.WorkItem{Blocked: true, BlockedBy: "DEV-1"}, PhaseDevelopment, []domain.WorkItemRef{blocker}, SideTeam, "DevOps"},
		{"sahipsiz blokaj", domain.WorkItem{Blocked: true}, PhaseDevelopment, nil, SideTeam, "Başka ekip"},
		{"test", domain.WorkItem{Status: "Testing"}, PhaseTesting, nil, SideTest, "Test ekibi"},
		{"deploy", domain.WorkItem{Status: "Ready for Deployment"}, PhaseUAT, nil, SideRelease, "Canlıya çıkış"},
		{"uat", domain.WorkItem{Status: "UAT"}, PhaseUAT, nil, SideProduct, "Ürün"},
		{"açık MR", domain.WorkItem{Status: "In Development"}, PhaseDevelopment, []domain.WorkItemRef{mrRef("!12", "açık, 0/2 onay")}, SideReview, "Review"},
		{"geliştirme", domain.WorkItem{Status: "In Development"}, PhaseDevelopment, []domain.WorkItemRef{mrRef("!12", "merged")}, SideAgent, "Ajanda"},
	}
	for _, c := range cases {
		c.item.StatusChangedAt, c.item.WaitingSince = changed, changed
		if got := HolderOf(c.item, c.phase, c.refs); got.Side != c.side || got.Who != c.who {
			t.Errorf("%s = %+v", c.name, got)
		}
	}
	stale := domain.WorkItem{WaitingOn: "Review", WaitingSince: changed, Status: "Testing", StatusChangedAt: changed.Add(time.Hour)}
	if got := HolderOf(stale, PhaseTesting, nil); got.Side != SideTest {
		t.Errorf("eskimiş kayıt = %+v", got)
	}
	if got := HolderOf(domain.WorkItem{Blocked: true}, PhaseDevelopment, []domain.WorkItemRef{blocker}); got.Since.Format(time.DateOnly) != "2026-12-18" {
		t.Errorf("bekleme başlangıcı = %v", got.Since)
	}
}

func TestJiraGap(t *testing.T) {
	cases := []struct {
		name string
		item domain.WorkItem
		jira Phase
		refs []domain.WorkItemRef
		want string
	}{
		{"birleşmiş", domain.WorkItem{Status: "Code Review"}, PhaseReview, []domain.WorkItemRef{mrRef("!1", "merged, tag v1"), mrRef("!2", "closed")}, "MR'lar birleşmiş ama Jira hâlâ Code Review"},
		{"biri açık", domain.WorkItem{Status: "Code Review"}, PhaseReview, []domain.WorkItemRef{mrRef("!1", "merged"), mrRef("!2", "opened")}, ""},
		{"birinin durumu bilinmiyor", domain.WorkItem{Status: "Code Review"}, PhaseReview, []domain.WorkItemRef{mrRef("!1", "merged"), mrRef("!2", "")}, ""},
		{"epik", domain.WorkItem{Status: "In Development", IssueType: "Epic"}, PhaseDevelopment, []domain.WorkItemRef{mrRef("!1", "merged")}, ""},
		{"canlıda", domain.WorkItem{Status: "Backlog", LiveAtExplicit: "2026-12-18T00:00:00Z"}, PhaseTodo, nil, "Canlıda ama Jira hâlâ Backlog"},
		{"kapalı ama açık MR", domain.WorkItem{Status: "Done"}, PhaseLive, []domain.WorkItemRef{mrRef("!7", "açık")}, "Jira Done ama !7 hâlâ açık"},
		{"uyumlu", domain.WorkItem{Status: "UAT", LiveAtExplicit: "2026-12-18T00:00:00Z"}, PhaseUAT, []domain.WorkItemRef{mrRef("!1", "merged")}, ""},
		{"durum bilinmiyor", domain.WorkItem{}, PhaseUnknown, []domain.WorkItemRef{mrRef("!1", "merged")}, ""},
	}
	for _, c := range cases {
		if got := JiraGap(c.item, c.jira, c.refs); got != c.want {
			t.Errorf("%s = %q", c.name, got)
		}
	}
}
