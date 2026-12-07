package api

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// THE PAIRED WORKER'S WIRE CARRIES THE ACCEPT RECORD AND THE CHECK (integrator
// review): the runner that holds a job rebuilds every earlier step from its
// pull, and a step's acceptance and a claim's check were dropped there, so a
// worker's Proof could never carry an accepted failure and a report lost the
// check its claim named.
func TestTheWorkersWireCarriesTheAcceptRecordAndTheCheck(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	claim := factory.Claim{Text: "go test still fails.", Medium: factory.MediumAccepted, Check: "'go' 'test' './...'",
		Carried: factory.CarriedAcceptance{Step: "test", Round: 2, Check: "'go' 'test' './...'", Revision: "a b"}}
	if back := toClaim(fromClaim(claim)); !back.Same(claim) {
		t.Fatalf("a claim crossed the wire as %+v", back)
	}
	rec := &factory.StepAcceptance{By: factory.AcceptedByOwner, Round: 2, At: now, Checks: []factory.AcceptedCheck{{Args: []string{"go", "test", "./..."}, Words: "x", ID: "'go' 'test' './...'", Revision: "a b"}}, Result: "d"}
	it := factory.Item{ID: 7, Stages: []factory.Stage{{Name: "test", Kind: factory.StageChat, On: true}},
		Stream: &factory.Stream{Phases: []factory.Phase{{Name: "test", State: factory.PhaseDone, Round: 2, At: now, Result: &factory.StageResult{Done: true, Claims: []factory.Claim{claim}}, Accepted: rec}}}}
	j := WorkerJob(it)
	var step *Step
	for i := range j.Steps {
		if j.Steps[i].Name == "test" {
			step = &j.Steps[i]
		}
	}
	if step == nil || step.Accepted == nil {
		t.Fatalf("the pull lost the accept record: %+v", step)
	}
	ph := toPhase(*step)
	if ph.Accepted == nil || ph.Accepted.By != factory.AcceptedByOwner || ph.Accepted.Checks[0].ID != rec.Checks[0].ID || !ph.Result.Claims[0].Same(claim) {
		t.Fatalf("the runner rebuilt %+v with %+v", ph.Accepted, ph.Result)
	}
	if reader := FromItem(it); reader.Steps[0].Accepted != nil {
		t.Fatal("a reader's job carries the accept record; only the pull does")
	}
}
