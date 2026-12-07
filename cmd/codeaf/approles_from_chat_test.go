package main

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/appwire"
)

// A role drafted from a chat carries that chat's own setup and no words the
// chat never had.
func TestRoleDraftCopiesTheChatsSetup(t *testing.T) {
	got := roleDraftOf(appwire.Agent{Title: " Release notes ", Model: "deepseek/deepseek-v4.1-flash", Effort: "high", Workspace: "/w/app",
		Approval: &appwire.AgentApproval{Posture: "ask"}}, nil)
	if got.Name != "Release notes" || got.Model != "deepseek/deepseek-v4.1-flash" || got.Effort != "high" || got.Posture != "ask" || got.Folder != "/w/app" || got.Instructions != "" {
		t.Fatalf("draft = %+v", got)
	}
}
