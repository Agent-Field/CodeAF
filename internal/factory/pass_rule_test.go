package factory

import "testing"

// A STEP THAT PASSES BY ITS OWN RULE SAYS SO (Design 2 F02): a step whose
// until is met when it finishes records that its rule passed it, with the
// rule's word. An approve step, a step already passed, and a result the rule
// does not meet record nothing.
func TestRulePassIsStampedWhenTheUntilIsMet(t *testing.T) {
	review := Stage{Name: "review", Kind: StageChat, Until: UntilClean, On: true}
	item := func(res StageResult) Item {
		return Item{Stream: &Stream{Phases: []Phase{{Name: "review", Kind: StageChat, State: PhaseDone, Result: &res}}}}
	}
	it := item(StageResult{Done: true})
	StampRulePass(&it, 0, review)
	if got := it.Stream.Phases[0].Passed; got == nil || *got != (Passed{By: PassedByRule, Rule: UntilClean}) {
		t.Fatalf("passed = %+v, want the rule clean", got)
	}
	open := item(StageResult{Done: true, Findings: 2})
	StampRulePass(&open, 0, review)
	if open.Stream.Phases[0].Passed != nil {
		t.Fatalf("a review with open findings was passed by its rule: %+v", open.Stream.Phases[0].Passed)
	}
	plain := item(StageResult{Done: true})
	StampRulePass(&plain, 0, Stage{Name: "write", Kind: StageChat, On: true})
	if got := plain.Stream.Phases[0].Passed; got == nil || got.Rule != UntilDone {
		t.Fatalf("a step with no until passed as %+v, want the rule done", got)
	}
	person := item(StageResult{Done: true})
	person.Stream.Phases[0].Passed = &Passed{By: PassedByPerson, Handle: "abir"}
	StampRulePass(&person, 0, review)
	if got := person.Stream.Phases[0].Passed; got.By != PassedByPerson {
		t.Fatalf("a person's pass was overwritten: %+v", got)
	}
	gate := Item{Stream: &Stream{Phases: []Phase{{Name: ApproveName, Kind: StageGate, State: PhaseDone, Result: &StageResult{Done: true}}}}}
	StampRulePass(&gate, 0, Stage{Name: ApproveName, Kind: StageGate, On: true})
	if gate.Stream.Phases[0].Passed != nil {
		t.Fatal("an approve step was passed by a rule")
	}
}
