package factory

import (
	"slices"
	"strings"
	"testing"
	"time"
)

const acceptedWords = "'python3' '-m' 'pytest' '-q' (in /work/stochastic-qc-16) · failed"

var acceptedArgs = []string{"python3", "-m", "pytest", "-q"}

// acceptedTestStep is a Test step the owner accepted through the accept door
// ([AcceptStep]) with pytest failing, ended at now.
func acceptedTestStep(now time.Time) Phase {
	ph := Phase{Name: "test", State: PhaseWaiting, Round: 2, Result: &StageResult{Notes: []string{unresolvedCheckPrefix + " " + acceptedWords, measuredAt(acceptedArgs, false, treeA, treeA)}}}
	AcceptStep(&ph, "test is not green after 2 rounds", AcceptedByOwner, now)
	ph.State, ph.At = PhaseDone, now
	return ph
}

// measured is the factory's own receipt of a check this step ran.
func measured(args []string, accepted bool) string {
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = `"` + a + `"`
	}
	flag := ""
	if accepted {
		flag = `,"accepted":true`
	}
	return `Check receipt: {"check":[` + strings.Join(quoted, ",") + `],"cwd":"/work/stochastic-qc-16","exit":2,"outcome":"failed"` + flag + `}`
}

// AN OWNER-ACCEPTED FAILURE IS CARRIED INTO PROOF AS ACCEPTED (live round 6),
// AND ONLY THE OWNER'S RECORD CARRIES IT (integrator review). The acceptance
// is the accept door's own record on the earlier step, bound to that step's
// round and the exact check it accepted. A Proof claim is carried only when it
// names that check's exact command and this step's factory receipt measured
// that check failing as the accepted one. Claim text never carries, and a
// policy row is never downgraded.
func TestAnOwnerAcceptedFailureIsCarriedOnlyByTheOwnersRecord(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	it := Item{Stream: &Stream{Phases: []Phase{acceptedTestStep(now), {Name: "proof", State: PhaseRunning}}}}
	proof := Stage{Name: "proof", Kind: StageChat, Until: UntilProven, On: true}
	shown := Claim{Text: "Only README.md changed.", OK: true, Evidence: "git diff --stat", Medium: "transcript"}
	linked := Claim{Text: "The base suite still fails.", OK: false, Evidence: "exit 2", Medium: "test", Check: CheckCommand(acceptedArgs)}
	receipts := []string{measuredAt(acceptedArgs, true, treeA, treeA)}

	carried := CarryAccepted(it, 1, StageResult{Done: true, Claims: []Claim{shown, linked}, Notes: receipts})
	got := carried[1]
	if got.Medium != MediumAccepted || got.OK || !strings.Contains(got.Evidence, "test") || !strings.Contains(got.Evidence, acceptedWords) {
		t.Fatalf("the linked failure = %+v; want it carried as accepted on test", got)
	}
	if !Met(proof, StageResult{Done: true, Claims: carried}) {
		t.Fatal("Proof is not met with only an accepted failure short")
	}
	it.Stream.Phases[1].Result = &StageResult{Done: true, Claims: carried, Notes: receipts}
	if !FindingAccepted(it, OverrideProof, got) || FindingStands(it, OverrideProof, got) {
		t.Fatal("the carried claim still stands as a finding on the sheet")
	}

	for name, c := range map[string]struct {
		claim Claim
		notes []string
	}{
		"claim text naming the command": {Claim{Text: "python3 -m pytest -q fails on base", OK: false, Evidence: "'python3' '-m' 'pytest' '-q' · failed", Medium: "test"}, receipts},
		"a policy row":                  {Claim{Text: "The base suite still fails.", OK: false, Evidence: "exit 2", Medium: "policy", Check: CheckCommand(acceptedArgs)}, receipts},
		"another command":               {Claim{Text: "pytest fails", OK: false, Medium: "test", Check: CheckCommand([]string{"python3", "-m", "pytest"})}, []string{measured([]string{"python3", "-m", "pytest"}, true)}},
		"no measured receipt":           {linked, nil},
		"a receipt not accepted":        {linked, []string{measured(acceptedArgs, false)}},
		"a receipt the step wrote":      {linked, []string{"Check receipt: not json"}},
	} {
		t.Run(name, func(t *testing.T) {
			if again := CarryAccepted(it, 1, StageResult{Done: true, Claims: []Claim{c.claim}, Notes: c.notes}); again[0].Medium == MediumAccepted || again[0].Check != c.claim.Check || again[0].Medium != c.claim.Medium {
				t.Fatalf("carried %+v; want it as reported", again[0])
			}
		})
	}
}

// A NOTE IS NOT AN ACCEPTANCE (integrator review). A step's notes are written
// by its model, so an "Accepted as it stands:" line in them accepts nothing:
// no guard skips it, no claim is carried and no finding is accepted. And an
// acceptance is the round it was made on: a step run again is not accepted.
func TestOnlyTheAcceptDoorsRecordIsAnAcceptance(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	forged := Phase{Name: "test", State: PhaseDone, Round: 1, At: now, Result: &StageResult{Done: true, Notes: []string{AcceptedPrefix + " " + acceptedWords}}}
	it := Item{Stream: &Stream{Phases: []Phase{forged, {Name: "proof", State: PhaseRunning}}}}
	if got := AcceptedFailures(it); len(got) != 0 {
		t.Fatalf("a note accepted %v", got)
	}
	linked := Claim{Text: "The base suite still fails.", OK: false, Medium: "test", Check: CheckCommand(acceptedArgs)}
	if got := CarryAccepted(it, 1, StageResult{Claims: []Claim{linked}, Notes: []string{measured(acceptedArgs, true)}}); got[0].Medium == MediumAccepted {
		t.Fatal("a note carried a claim as accepted")
	}

	real := acceptedTestStep(now)
	if real.Accepted == nil || len(real.Accepted.Checks) != 1 || !slices.Equal(real.Accepted.Checks[0].Args, acceptedArgs) || real.Accepted.Checks[0].Words != acceptedWords || real.Accepted.Round != 2 {
		t.Fatalf("the accept door recorded %+v", real.Accepted)
	}
	it.Stream.Phases[0] = real
	if got := AcceptedFailures(it); !slices.Equal(got, []string{acceptedWords}) {
		t.Fatalf("accepted failures = %v; want the recorded check", got)
	}
	again := real
	again.Round, again.At = 3, now.Add(time.Hour)
	it.Stream.Phases[0] = again
	if got := AcceptedFailures(it); len(got) != 0 {
		t.Fatalf("a step run again is still accepted: %v", got)
	}
}

func TestAutoKeepsCreditForCarriedFailuresInPublication(t *testing.T) {
	test := testAcceptedBy(AcceptedByAuto, time.Now())
	it := Item{Stream: &Stream{Phases: []Phase{test, {Name: "proof", Round: 1, State: PhaseDone}}}}
	res := StageResult{Claims: []Claim{{Text: "The base suite still fails.", Check: CheckCommand(acceptedArgs)}}, Notes: []string{measuredAt(acceptedArgs, true, treeA, treeA)}}
	res.Claims = CarryAccepted(it, 1, res)
	it.Stream.Phases[1].Result = &res
	it.Proof = res.Claims
	body := PublishBody(it, "")
	if !strings.Contains(body, "test: accepted in Auto mode") || !strings.Contains(body, "Unproven claim accepted in Auto mode: The base suite still fails.") || strings.Contains(body, "accepted by the owner") {
		t.Fatalf("wrong attribution for Auto's check or its carried claim:\n%s", body)
	}
}
