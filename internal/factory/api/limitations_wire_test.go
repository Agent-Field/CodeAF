package api

import (
	"slices"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// A step's limitations reach a factory that admits them, and are left off for
// one that does not: an older factory decodes reports strictly and would
// refuse the whole report.
func TestAWorkerSendsLimitationsOnlyWhereAdmitted(t *testing.T) {
	said := []string{"No iPhone here to measure frame rate."}
	report := factory.RunReport{Stages: []factory.StageReport{{Name: "proof", Result: &factory.StageResult{Done: true, Limitations: said}}}}
	if older := FromRunReport(report, ReportAdmits{}); older.Steps[0].Result.Limitations != nil {
		t.Fatal("limitations were sent to a factory that does not admit them")
	}
	admits := WorkerJob(factory.Item{ID: 1, Num: 1}).ReportAdmits()
	if !admits.Limitations {
		t.Fatal("a worker's pull does not admit limitations")
	}
	newer := ToWorkerReport(FromRunReport(report, admits))
	if got := newer.Stages[0].Result.Limitations; !slices.Equal(got, said) {
		t.Fatalf("limitations crossed as %q", got)
	}
	if !slices.Equal(report.Stages[0].Result.Limitations, said) {
		t.Fatal("stripping an older factory's report wrote through to the run's own result")
	}
}

// An out_of_rounds wait whose step cannot get further by another round names
// Accept as the answer that works; one that may get further names none.
func TestAStuckStepThatARetryCannotHelpPicksAccept(t *testing.T) {
	write, _ := factory.ShippedStage("write")
	it := factory.Item{ID: 1, Num: 1, Kind: factory.KindIssue, State: factory.StateNeedsYou, QKind: factory.QKindOutOfAttempts, Question: "write is out of rounds",
		ChangeBase: "base", Stages: []factory.Stage{write},
		Stream: &factory.Stream{Cur: 0, Phases: []factory.Phase{{Name: "write", State: factory.PhaseWaiting, Result: &factory.StageResult{Output: factory.WriteUnchanged, UnchangedWriteBase: "base"}}}}}
	if ny := FromItem(it).NeedsYou; ny == nil || ny.Kind != "out_of_rounds" || ny.Pick != PickAccept {
		t.Fatalf("needs_you = %+v, want out_of_rounds picking accept", ny)
	}
	it.Stream.Phases[0].Result = &factory.StageResult{Output: factory.WriteUnchanged}
	if ny := FromItem(it).NeedsYou; ny == nil || ny.Pick != "" {
		t.Fatalf("needs_you = %+v, want no pick", ny)
	}
}
