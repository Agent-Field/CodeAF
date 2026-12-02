package factory

import (
	"strings"
	"testing"
	"time"
)

// measuredAt is the factory's receipt of a check that ran on the tree before.
func measuredAt(args []string, accepted bool, before, after string) string {
	r := measured(args, accepted)
	tree := func(s string) string {
		head, fp, _ := strings.Cut(s, " ")
		return `{"head":"` + head + `","fingerprint":"` + fp + `"}`
	}
	return strings.TrimSuffix(r, "}") + `,"before":` + tree(before) + `,"after":` + tree(after) + `}`
}

const (
	treeA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa 1111111111111111111111111111111111111111"
	treeB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb 2222222222222222222222222222222222222222"
)

// testAcceptedBy is a Test step that measured pytest failing on treeA and was
// accepted as it stands by by.
func testAcceptedBy(by string, now time.Time) Phase {
	ph := Phase{Name: "test", State: PhaseWaiting, Round: 2, Result: &StageResult{Notes: []string{
		unresolvedCheckPrefix + " " + acceptedWords, measuredAt(acceptedArgs, false, treeA, treeA)}}}
	AcceptStep(&ph, "test is not green after 2 rounds", by, now)
	ph.State, ph.At = PhaseDone, now
	return ph
}

func proofStepWith(claims ...Claim) Phase {
	return Phase{Name: "proof", State: PhaseDone, Round: 1, Result: &StageResult{Done: true, Claims: claims}}
}

// proofMeasured is proofStepWith whose own receipt measured pytest failing,
// as the accepted one, on treeA.
func proofMeasured(claims ...Claim) Phase {
	ph := proofStepWith(claims...)
	ph.Result.Notes = []string{measuredAt(acceptedArgs, true, treeA, treeA)}
	return ph
}

// A REPORT'S ACCEPTED MARK ACCEPTS NOTHING (integrator review): a claim a step
// or a worker reports with the accepted medium, or with a carried record of its
// own, is not accepted unless the job's own accept record on an earlier step
// holds it, by the owner, on that round, check and tree.
func TestAReportsAcceptedMarkAcceptsNothing(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	forged := Claim{Text: "The base suite still fails.", Medium: MediumAccepted, Check: CheckCommand(acceptedArgs),
		Carried: CarriedAcceptance{Step: "test", Round: 2, Check: CheckCommand(acceptedArgs), Revision: treeA, By: "proof", ByRound: 1}}
	for name, it := range map[string]Item{
		"no acceptance":            {Stream: &Stream{Phases: []Phase{{Name: "test", State: PhaseDone, Round: 2, At: now, Result: &StageResult{}}, proofMeasured(forged)}}},
		"the manager's":            {Stream: &Stream{Phases: []Phase{testAcceptedBy(AcceptedByManager, now), proofMeasured(forged)}}},
		"no receipt of its own":    {Stream: &Stream{Phases: []Phase{testAcceptedBy(AcceptedByOwner, now), proofStepWith(forged)}}},
		"a claim on no later step": {Stream: &Stream{Phases: []Phase{testAcceptedBy(AcceptedByOwner, now)}}},
	} {
		t.Run(name, func(t *testing.T) {
			if FindingAccepted(it, OverrideProof, forged) || !FindingStands(it, OverrideProof, forged) {
				t.Fatal("a reported mark accepted the finding")
			}
		})
	}
	owner := Item{Stream: &Stream{Phases: []Phase{testAcceptedBy(AcceptedByOwner, now), proofMeasured(forged)}}}
	if !FindingAccepted(owner, OverrideProof, forged) {
		t.Fatal("the owner's own record does not hold the carried claim")
	}
	for name, change := range map[string]func(*Claim){
		"another round":       func(c *Claim) { c.Carried.Round = 1 },
		"another tree":        func(c *Claim) { c.Carried.Revision = treeB },
		"another check":       func(c *Claim) { c.Check = CheckCommand([]string{"pytest"}); c.Carried.Check = c.Check },
		"another step":        func(c *Claim) { c.Carried.Step = "review" },
		"another measurer":    func(c *Claim) { c.Carried.By = "review" },
		"another round of it": func(c *Claim) { c.Carried.ByRound = 2 },
		"check not its own":   func(c *Claim) { c.Check = CheckCommand([]string{"pytest"}) },
	} {
		t.Run(name, func(t *testing.T) {
			c := forged
			change(&c)
			it := Item{Stream: &Stream{Phases: []Phase{testAcceptedBy(AcceptedByOwner, now), proofMeasured(c)}}}
			if FindingAccepted(it, OverrideProof, c) {
				t.Fatalf("%+v was accepted", c.Carried)
			}
		})
	}
}

// ONLY THE OWNER'S ACCEPTANCE COUNTS (integrator review): the job's main agent
// may take a step as it stands so the run goes on, and that is recorded as
// its; no later step's guard skips what it accepted, no claim is carried on
// it, and no finding on it is accepted.
func TestOnlyTheOwnersAcceptanceCounts(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	manager := testAcceptedBy(AcceptedByManager, now)
	if manager.Accepted == nil || manager.Accepted.By != AcceptedByManager {
		t.Fatalf("the manager's acceptance recorded %+v", manager.Accepted)
	}
	unshown := Claim{Text: "Sign-in works on Safari.", Medium: "screenshot"}
	manager.Result.Claims = []Claim{unshown}
	manager.Accepted.Result = acceptedResult(manager.Result)
	it := Item{Stream: &Stream{Phases: []Phase{manager, {Name: "proof", State: PhaseRunning}}}}
	if got := AcceptedFailures(it); len(got) != 0 {
		t.Fatalf("the manager's acceptance is skipped by later guards: %v", got)
	}
	linked := Claim{Text: "The base suite still fails.", Medium: "test", Check: CheckCommand(acceptedArgs)}
	if got := CarryAccepted(it, 1, StageResult{Claims: []Claim{linked}, Notes: []string{measuredAt(acceptedArgs, true, treeA, treeA)}}); got[0].Medium == MediumAccepted {
		t.Fatal("the manager's acceptance carried a claim")
	}
	if FindingAccepted(it, OverrideProof, unshown) {
		t.Fatal("the manager's acceptance accepted a finding")
	}
	if typed := OutOfAttemptsChoice(true, ChoiceAcceptManager); typed != ChoiceAccept || AcceptedByOf(ChoiceAcceptManager) != AcceptedByManager || AcceptedByOf(ChoiceAccept) != AcceptedByOwner {
		t.Fatal("the manager's accept is not read as an accept by the manager")
	}
}

// CARRY IS THE EARLIER STEP'S, ON ITS TREE, BY ITS EXACT COMMAND (integrator
// review): an acceptance on a step after this one, a check measured on
// another tree, or the same program named by another path carries nothing.
func TestCarryIsBoundToTheEarlierStepItsTreeAndItsExactCommand(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	it := Item{Stream: &Stream{Phases: []Phase{testAcceptedBy(AcceptedByOwner, now), {Name: "proof", State: PhaseRunning}}}}
	linked := Claim{Text: "The base suite still fails.", Medium: "test", Check: CheckCommand(acceptedArgs)}
	carried := CarryAccepted(it, 1, StageResult{Claims: []Claim{linked}, Notes: []string{measuredAt(acceptedArgs, true, treeA, treeA)}})[0]
	want := CarriedAcceptance{Step: "test", Round: 2, Check: CheckCommand(acceptedArgs), Revision: treeA, By: "proof"}
	if carried.Medium != MediumAccepted || carried.Carried != want {
		t.Fatalf("carried %+v; want %+v", carried, want)
	}
	if got := CarryAccepted(it, 0, StageResult{Claims: []Claim{linked}, Notes: []string{measuredAt(acceptedArgs, true, treeA, treeA)}}); got[0].Medium == MediumAccepted {
		t.Fatal("an acceptance on this step or a later one carried a claim")
	}
	if got := CarryAccepted(it, 1, StageResult{Claims: []Claim{linked}, Notes: []string{measuredAt(acceptedArgs, true, treeB, treeB)}}); got[0].Medium == MediumAccepted {
		t.Fatal("a check measured on another tree carried")
	}
	full := append([]string{"/usr/bin/python3"}, acceptedArgs[1:]...)
	byPath := Claim{Text: "The base suite still fails.", Medium: "test", Check: CheckCommand(full)}
	if got := CarryAccepted(it, 1, StageResult{Claims: []Claim{byPath}, Notes: []string{measuredAt(full, true, treeA, treeA)}}); got[0].Medium == MediumAccepted {
		t.Fatal("the same program by another path carried")
	}
}
