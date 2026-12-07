package session

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/plandb"
)

func TestTaskChecksReadEachCheckUnderTheRun(t *testing.T) {
	start := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	root := &plandb.Task{TaskSpec: plandb.TaskSpec{ID: "r", Title: "Ship"}, Status: plandb.StatusRunning}
	tests := &plandb.Task{TaskSpec: plandb.TaskSpec{ID: "c1", ParentID: "r", Title: "Tests", Role: plandb.RoleCheck}, Status: plandb.StatusDone,
		VerdictBasis: plandb.VerdictBasis{Kind: "run", Runs: []plandb.VerdictRun{{Command: "go test ./...", ExitCode: 1}}},
		CreatedAt:    start, CompletedAt: start.Add(41 * time.Second)}
	review := &plandb.Task{TaskSpec: plandb.TaskSpec{ID: "c2", ParentID: "r", Title: "Checker agrees", Role: plandb.RoleCheck}, Status: plandb.StatusDone,
		Result: "1 note", CreatedAt: start, CompletedAt: start.Add(12 * time.Second)}
	other := &plandb.Task{TaskSpec: plandb.TaskSpec{ID: "x", ParentID: "elsewhere", Title: "Not this run", Role: plandb.RoleCheck}, Status: plandb.StatusDone}
	checks := appTaskChecks([]*plandb.Task{root, tests, review, other}, "r")
	if len(checks) != 2 {
		t.Fatalf("checks = %+v", checks)
	}
	if checks[0].Outcome != "failed" || checks[0].Basis != "run" || checks[0].Seconds != 41 || checks[0].Runs[0].Exit != 1 {
		t.Fatalf("tests check = %+v", checks[0])
	}
	if checks[1].Outcome != "passed" || checks[1].Basis != "reading" || checks[1].Notes != "1 note" {
		t.Fatalf("review check = %+v", checks[1])
	}
}
