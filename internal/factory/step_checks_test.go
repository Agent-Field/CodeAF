package factory

import (
	"testing"
	"time"
)

// A step keeps the checks it ran this round with how each ended, written
// only while it runs that round, and a new reading replaces the old.
func TestSetStepChecksKeepsTheRoundsEndedChecks(t *testing.T) {
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	it := &Item{Stream: &Stream{Phases: []Phase{{Name: "test", State: PhaseRunning, Round: 2}}}}
	c := StepChecks{Passed: 2, Failed: 1, Checks: []CheckEnd{
		{ID: "c1", Purpose: "go test", Outcome: CheckEndedPassed, EndedAt: at},
		{ID: "c2", Purpose: "go vet", Outcome: CheckEndedPassed, EndedAt: at},
		{ID: "c3", Purpose: "golangci-lint run", Outcome: CheckEndedFailed, EndedAt: at},
	}}
	if SetStepChecks(it, 0, 1, c) {
		t.Fatal("a reading of an earlier round was written")
	}
	if !SetStepChecks(it, 0, 2, c) {
		t.Fatal("the round's reading was not written")
	}
	got := it.Stream.Phases[0].Checks
	if got == nil || got.Passed != 2 || got.Failed != 1 || len(got.Checks) != 3 || got.Checks[2].Outcome != CheckEndedFailed {
		t.Fatalf("checks = %+v", got)
	}
	if SetStepChecks(it, 0, 2, c) {
		t.Fatal("the same reading was written twice")
	}
	if SetStepChecks(it, 0, 2, StepChecks{}) {
		t.Fatal("a reading of no ended checks was written")
	}
	it.Stream.Phases[0].State = PhaseDone
	if SetStepChecks(it, 0, 2, StepChecks{Passed: 3}) {
		t.Fatal("a step that moved on took a new reading")
	}
}
