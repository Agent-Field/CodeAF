package api

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// The queue's job and the job's own read carry the finished plan's one line.
func TestAJobCarriesItsFinishedPlansOneLine(t *testing.T) {
	it := factory.Item{ID: 1, Repo: "o/r", Num: 7, Kind: factory.KindIssue, State: factory.StateRunning,
		Stream: &factory.Stream{Cur: 1, Phases: []factory.Phase{
			{Name: "plan", State: factory.PhaseDone, Round: 1, Result: &factory.StageResult{Output: "Stream in pages of 5k behind a cursor\nFiles: export.go"}},
			{Name: "build", State: factory.PhaseRunning, Round: 1},
		}}}
	if j := FromItem(it); j.PlanSummary != "Stream in pages of 5k behind a cursor" {
		t.Fatalf("plan_summary %q", j.PlanSummary)
	}
	it.Stream.Phases[0].State = factory.PhaseRunning
	if j := FromItem(it); j.PlanSummary != "" {
		t.Fatalf("an unfinished plan carried %q", j.PlanSummary)
	}
}
