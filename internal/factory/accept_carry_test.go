package factory

import (
	"strings"
	"testing"
)

// AN OWNER-ACCEPTED FAILURE IS CARRIED INTO PROOF AS ACCEPTED (live round 6).
// The owner accepted Test as it stands with pytest failing on base too. Proof
// then restated that failure as a failing claim, filed as a policy row, which
// no acceptance reaches, so Proof could never pass. A failing claim that
// restates a check accepted on an earlier step is carried as accepted: it
// does not count against Proof, is never a policy row, and says where it was
// accepted. Any other failing claim still fails Proof.
func TestAnOwnerAcceptedFailureIsCarriedIntoProofAsAccepted(t *testing.T) {
	accepted := "'python3' '-m' 'pytest' '-q' (in /work/stochastic-qc-16) · failed"
	it := Item{Stream: &Stream{Phases: []Phase{
		{Name: "test", State: PhaseDone, Result: &StageResult{Done: true, Notes: []string{AcceptedPrefix + " " + accepted}}},
		{Name: "proof", State: PhaseRunning},
	}}}
	proof := Stage{Name: "proof", Kind: StageChat, Until: UntilProven, On: true}
	restated := Claim{Text: "The failing check python3 -m pytest -q is a pre-existing, unrelated base failure (missing qiskit).", OK: false,
		Evidence: "base-confirmed on an earlier step; left unresolved per policy", Medium: "policy"}
	shown := Claim{Text: "Only README.md changed.", OK: true, Evidence: "git diff --stat", Medium: "transcript"}

	carried := CarryAccepted(it, []Claim{shown, restated})
	got := carried[1]
	if got.Medium != MediumAccepted || got.OK || !strings.Contains(got.Evidence, "test") || !strings.Contains(got.Evidence, accepted) {
		t.Fatalf("the restated failure = %+v; want it carried as accepted on test", got)
	}
	if carried[0] != shown {
		t.Fatalf("a shown claim changed: %+v", carried[0])
	}
	if !Met(proof, StageResult{Done: true, Claims: carried}) {
		t.Fatal("Proof is not met with only an accepted failure short")
	}
	if !FindingAccepted(it, OverrideProof, got) || FindingStands(it, OverrideProof, got) {
		t.Fatal("the carried claim still stands as a finding on the sheet")
	}

	other := Claim{Text: "README.md has one added line.", OK: false, Evidence: "two lines added", Medium: "transcript"}
	if again := CarryAccepted(it, []Claim{shown, other, restated}); again[1] != other || Met(proof, StageResult{Done: true, Claims: again}) {
		t.Fatalf("a failure nobody accepted was carried or passed: %+v", again)
	}
	// Nothing accepted earlier carries nothing.
	bare := Item{Stream: &Stream{Phases: []Phase{{Name: "proof", State: PhaseRunning}}}}
	if again := CarryAccepted(bare, []Claim{restated}); again[0] != restated {
		t.Fatalf("a failure was carried with no acceptance: %+v", again[0])
	}
}
