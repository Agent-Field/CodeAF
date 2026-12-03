package main

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/competence"
)

// The planner's and checker's rows carry their checked results; a role with
// no checked task carries none.
func TestRoleResultsLandOnPlannerAndChecker(t *testing.T) {
	var roles appwire.TaskModelRoles
	withRoleResults(&roles, map[string]competence.Counts{"planner": {Passed: 3, Failed: 1}})
	if r := roles.Planner.CheckedResults; r == nil || r.Passed != 3 || r.Sample != 4 {
		t.Fatalf("planner = %+v", r)
	}
	if roles.Checker.CheckedResults != nil {
		t.Fatalf("a checker with no checked task must carry none: %+v", roles.Checker.CheckedResults)
	}
}
