package api

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// A reader's job carries each run step's rounds summed; a worker's report,
// which a strict older factory reads, does not.
func TestAReadersJobCarriesEachStepsWholeAndAWorkersReportDoesNot(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	build := factory.Phase{Name: "build", State: factory.PhaseDone, Round: 2, RoundCosts: map[int]float64{1: 1.5, 2: 1.46},
		Rounds: []factory.RoundLine{
			{Round: 1, Started: t0, At: t0.Add(20 * time.Minute), SentBackBy: "test"},
			{Round: 2, Started: t0.Add(25 * time.Minute), At: t0.Add(43 * time.Minute)},
		}}
	it := factory.Item{ID: 1, Repo: "o/r", Num: 412, Kind: factory.KindIssue, State: factory.StateRunning,
		Stages: []factory.Stage{{Name: "build", On: true}, {Name: "test", On: true}},
		Stream: &factory.Stream{Cur: 1, Phases: []factory.Phase{build, {Name: "test", State: factory.PhaseRunning, Round: 1}}}}
	j := FromItem(it)
	var got, test *Step
	for i := range j.Steps {
		switch j.Steps[i].Name {
		case "build":
			got = &j.Steps[i]
		case "test":
			test = &j.Steps[i]
		}
	}
	if got == nil || got.Whole == nil || got.Whole.Rounds != 2 || got.Whole.Cost == nil || got.Whole.WallMS != (38*time.Minute).Milliseconds() {
		t.Fatalf("build's whole is %+v", got)
	}
	if test == nil || test.Whole != nil {
		t.Fatalf("a running step with no receipts carried a whole: %+v", test.Whole)
	}
	report := FromRunReport(factory.RunReport{Pipeline: &factory.PipelineChange{Stages: it.Stages, Phases: it.Stream.Phases}}, ReportAdmits{RoundCostTables: true, FailureSummaries: true, SentBackBy: true})
	for _, s := range report.Pipeline {
		if s.Whole != nil {
			t.Fatalf("a worker's report carried %s's whole", s.Name)
		}
	}
}
