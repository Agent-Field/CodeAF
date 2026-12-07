package factory

import (
	"testing"
	"time"
)

// A CARRY HOLDS ONLY ON THE MEASURING STEP'S OWN STORED RECEIPT (integrator
// review of live8). The check used to be that some later step reported the
// claim; on a worker's report the claim was put on the reporting step first,
// so the report vouched for itself. A carried claim now names the step and
// round that measured it, and holds only while that step's stored notes keep
// the factory's receipt of the exact check failing, as accepted, on the tree
// the owner accepted it on.
func TestACarryHoldsOnlyOnTheMeasuringStepsStoredReceipt(t *testing.T) {
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	check := CheckCommand(acceptedArgs)
	forged := Claim{Text: "pytest still fails.", Medium: MediumAccepted, Check: check,
		Carried: CarriedAcceptance{Step: "test", Round: 2, Check: check, Revision: treeA}}
	it := Item{Stream: &Stream{Phases: []Phase{testAcceptedBy(AcceptedByOwner, now), proofStepWith(forged)}}}
	if CarriedHolds(it, forged) || FindingAccepted(it, OverrideProof, forged) {
		t.Fatal("a claim the proof step reported with no receipt of its own is held as carried")
	}

	proof := proofStepWith(Claim{Text: "pytest still fails.", Check: check})
	proof.Result.Notes = []string{measuredAt(acceptedArgs, true, treeA, treeA)}
	it.Stream.Phases[1] = proof
	carried := CarryAccepted(it, 1, *proof.Result)[0]
	if !carriedBy(carried.Carried, "proof", 1) {
		t.Fatalf("the carry does not name the step that measured it: %+v", carried.Carried)
	}
	it.Stream.Phases[1].Result.Claims = []Claim{carried}
	if !CarriedHolds(it, carried) {
		t.Fatal("a carry on the measuring step's own receipt does not hold")
	}
	it.Stream.Phases[1].Result.Notes = nil
	if CarriedHolds(it, carried) {
		t.Fatal("a carry holds after the measuring step's receipt is gone")
	}
	it.Stream.Phases[1].Result.Notes = []string{measuredAt(acceptedArgs, true, treeA, treeA)}
	it.Stream.Phases[1].Round = 2
	if CarriedHolds(it, carried) {
		t.Fatal("a carry holds on a later round of the step than the one that measured it")
	}
}

func carriedBy(c CarriedAcceptance, step string, round int) bool {
	return c.By == step && c.ByRound == round
}
