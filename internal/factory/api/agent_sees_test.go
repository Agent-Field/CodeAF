package api

import (
	"slices"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// A project's agent says it reads that project and never mail or other
// projects; a chosen read scope marks it limited.
func TestAProjectAgentSaysWhatItCannotSee(t *testing.T) {
	s := SeesOf(factory.OrgWorkstream{ID: "ws1"})
	if s.Workstream != "ws1" || s.Limited || !slices.Contains(s.Not, "other_projects") || !slices.Contains(s.Not, "your_mail") || !slices.Contains(s.Reads, "tasks") {
		t.Fatalf("sees = %+v", s)
	}
	if !SeesOf(factory.OrgWorkstream{ID: "ws1", AgentReadScope: &factory.AgentReadScope{}}).Limited {
		t.Fatal("a chosen read scope is not limited")
	}
}
