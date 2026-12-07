package competence

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

// Checked results split by task role: the worker counts every checked task,
// the planner and checker only the tasks whose row named a model for them.
func TestCheckedRoleResultsCountsEachRolesTasks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ledger.jsonl")
	write := func(task, planner, checker string, outcome Outcome) {
		t.Helper()
		if err := Append(path, Record{
			Kind: KindResult, ID: TaskID("conv1", task), At: testNow.Add(-time.Hour),
			Model: "m/work", Place: "/repo", PlaceKind: PlaceRepo, Work: WorkOf("fix"), Title: "fix",
			Source:  Source{Kind: SourceTask, Agent: "conv1", Task: task, Transcript: "/t/conv1/transcript.jsonl"},
			Checks:  []CheckRun{{Command: "go test ./...", Outcome: outcome}},
			Planner: planner, Checker: checker,
		}); err != nil {
			t.Fatal(err)
		}
	}
	write("1", "m/plan", "m/check", Passed)
	write("2", "m/plan", "", Failed)
	write("3", "", "", Passed)
	got, err := reader(path).CheckedRoleResults(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got["worker"].All != 3 || got["worker"].Passed != 2 {
		t.Fatalf("worker = %+v", got["worker"])
	}
	if got["planner"].All != 2 || got["planner"].Passed != 1 {
		t.Fatalf("planner = %+v", got["planner"])
	}
	if got["checker"].All != 1 || got["checker"].Passed != 1 {
		t.Fatalf("checker = %+v", got["checker"])
	}
}
