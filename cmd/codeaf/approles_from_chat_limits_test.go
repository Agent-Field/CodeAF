package main

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/appwire"
)

// A role drafted from a chat carries the chat's own setup, its attached
// skills and its own set spend limit, and nothing the chat never had.
func TestRoleDraftCarriesTheChatsSkillsAndLimit(t *testing.T) {
	base, raised := 2.5, 4.0
	view := appwire.Agent{Title: " Release notes ", Model: "deepseek/deepseek-v4.1-flash", Effort: "high", Workspace: "/w/app",
		Approval: &appwire.AgentApproval{Posture: "ask"},
		Budget:   &appwire.AgentBudget{Source: appwire.BudgetSet, BaseUSD: &base, USD: &raised}}
	got := roleDraftOf(view, []string{"changelog", " ", "changelog", "pdf"})
	if got.Name != "Release notes" || got.Model != "deepseek/deepseek-v4.1-flash" || got.Effort != "high" || got.Posture != "ask" || got.Folder != "/w/app" || got.Instructions != "" {
		t.Fatalf("draft = %+v", got)
	}
	if got.BudgetUSD == nil || *got.BudgetUSD != base {
		t.Fatalf("budget = %v, want the chat's own base limit %v (not today's raise)", got.BudgetUSD, base)
	}
	if len(got.Skills) != 2 || got.Skills[0] != "changelog" || got.Skills[1] != "pdf" {
		t.Fatalf("skills = %v", got.Skills)
	}

	inherited := roleDraftOf(appwire.Agent{Title: "x", Budget: &appwire.AgentBudget{Source: appwire.BudgetInherited}}, nil)
	if inherited.BudgetUSD != nil || inherited.Skills != nil {
		t.Fatalf("a chat with no own limit or skills drafts none: %+v", inherited)
	}
}
