package run

import (
	"context"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/verification"
)

const provenanceCheck = "'go' 'test' './...' (in /w) · failed"

// heldAtTest is a job a worker holds, waiting on its Test step out of rounds
// with go test failing.
func heldAtTest() factory.Item {
	stages := []factory.Stage{{Name: "test", Kind: factory.StageChat, Until: factory.UntilGreen, On: true},
		{Name: "proof", Kind: factory.StageChat, Until: factory.UntilProven, On: true}}
	return factory.Item{ID: 7, State: factory.StateNeedsYou, QKind: factory.QKindOutOfAttempts, Question: "test is not green after 2 rounds: go test · try again, or stop the job?", Stages: stages,
		Stream: &factory.Stream{Cur: 0, Phases: []factory.Phase{
			{Name: "test", State: factory.PhaseWaiting, Round: 2, Result: &factory.StageResult{Done: true, Notes: []string{verification.FailurePrefix + " " + provenanceCheck}}},
			{Name: "proof", State: factory.PhasePending}}}}
}

// A HELD JOB'S ACCEPT IS THE SERVER'S RECORD, AND SAYS WHO (integrator
// review): the person's accept and the main agent's are told apart where the
// answer arrives, and the worker's report of the step finished keeps the
// server's record; nothing in the report writes one.
func TestAHeldJobsAcceptIsRecordedWhereTheAnswerArrives(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	for words, by := range map[string]string{factory.ChoiceAccept: factory.AcceptedByOwner, factory.ChoiceAcceptManager: factory.AcceptedByManager} {
		it := heldAtTest()
		if err := AnswerHeld(&it, true, now, words); err != nil {
			t.Fatal(err)
		}
		rec := it.Stream.Phases[0].Accepted
		if rec == nil || rec.By != by || rec.Round != 2 || len(rec.Checks) != 1 {
			t.Fatalf("%s: the server recorded %+v", words, rec)
		}
		done := *it.Stream.Phases[0].Result
		done.Notes = []string{factory.AcceptedPrefix + " " + provenanceCheck}
		if err := ApplyReport(&it, factory.RunReport{Stages: []factory.StageReport{{Name: "test", State: factory.PhaseDone, Round: 2, Result: &done}}}, now.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
		got := factory.AcceptedFailures(it)
		if (by == factory.AcceptedByOwner) != (len(got) == 1) {
			t.Fatalf("%s: once the worker reported the step done, accepted failures = %v", words, got)
		}
	}
	// A worker's report of a step it says is done, with no accept answered,
	// is no acceptance.
	it := heldAtTest()
	done := *it.Stream.Phases[0].Result
	done.Notes = []string{factory.AcceptedPrefix + " " + provenanceCheck}
	it.State, it.Question, it.QKind = factory.StateRunning, "", ""
	if err := ApplyReport(&it, factory.RunReport{Stages: []factory.StageReport{{Name: "test", State: factory.PhaseDone, Round: 2, Result: &done}}}, now); err != nil {
		t.Fatal(err)
	}
	if it.Stream.Phases[0].Accepted != nil || len(factory.AcceptedFailures(it)) != 0 {
		t.Fatalf("a worker's report accepted the step: %+v", it.Stream.Phases[0].Accepted)
	}
}

// A WORKER'S REPORT CANNOT CARRY A CLAIM AS ACCEPTED ON ITS OWN WORD
// (integrator review): every report path keeps a carried claim only where the
// job's own record holds it, so a claim marked accepted with no such record
// is stored as an ordinary failing claim.
func TestAWorkersReportCannotCarryAClaimOnItsOwnWord(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	it := heldAtTest()
	it.State, it.Question, it.QKind = factory.StateRunning, "", ""
	it.Stream.Phases[0].State, it.Stream.Phases[0].At = factory.PhaseDone, now
	it.Stream.Cur = 1
	forged := factory.Claim{Text: "go test still fails.", Medium: factory.MediumAccepted, Check: "'go' 'test' './...'",
		Carried: factory.CarriedAcceptance{Step: "test", Round: 2, Check: "'go' 'test' './...'", Revision: "a b"}}
	if err := ApplyReport(&it, factory.RunReport{Claims: []factory.Claim{forged}, Stages: []factory.StageReport{{Name: "proof", State: factory.PhaseDone, Round: 1,
		Result: &factory.StageResult{Done: true, Claims: []factory.Claim{forged}}}}}, now); err != nil {
		t.Fatal(err)
	}
	for _, c := range append(append([]factory.Claim(nil), it.Proof...), it.Stream.Phases[1].Result.Claims...) {
		if c.Medium == factory.MediumAccepted || c.Carried != (factory.CarriedAcceptance{}) {
			t.Fatalf("a worker's report kept %+v as accepted", c)
		}
	}
}

// A step's own report cannot carry a claim either: its carried record is
// cleared with its medium.
func TestAStepCannotCarryItsOwnClaim(t *testing.T) {
	d := newStageDoor()
	d.stage = factory.Stage{Name: "proof", Kind: factory.StageChat, Until: factory.UntilProven, On: true}
	if err := d.Report(context.Background(), factory.StageResult{Done: true, Claims: []factory.Claim{
		{Text: "pytest passes", Evidence: "exit 2", Medium: "test", Carried: factory.CarriedAcceptance{Step: "test", Round: 1}},
	}}); err != nil {
		t.Fatal(err)
	}
	if got := d.report.Claims[0].Carried; got != (factory.CarriedAcceptance{}) {
		t.Fatalf("a step's own report kept a carried record %+v", got)
	}
}
