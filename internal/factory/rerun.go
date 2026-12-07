package factory

import "strings"

// ProofLoops says a step's rounds are a proof's: it runs until proven, and is
// not Follow PR (which has its own repair loop and readiness gate).
func ProofLoops(s Stage) bool {
	return strings.TrimSpace(s.Until) == UntilProven && !IsCIRepairStage(s)
}

// ProofStall is why another automatic round of a proof step would not get
// further than the one that just ended, in a few words for the person's
// question, or "" when it could. ANOTHER ROUND IS SPENT ONLY WHERE IT CAN
// MAKE PROGRESS (t-c14c: three proof rounds of a $0.31 job showed the same 6
// of 7 claims, then asked anyway):
//
//   - `it cannot be shown here`: every claim the round did not show carries
//     the step's reason this environment cannot show it at all
//     ([Claim.CannotShow]);
//   - `no further than the last round`: the round showed no more claims than
//     prev, the round before it, and changed nothing in the checkout.
//
// IT NEVER PASSES THE STEP. The person is asked the same question the end of
// the step's rounds asks, only sooner; the claims stay unshown until they are
// shown or the person accepts them.
func ProofStall(s Stage, prev *StageResult, cur StageResult, unchanged bool) string {
	if !ProofLoops(s) || len(cur.Claims) == 0 || Met(s, cur) {
		return ""
	}
	unshown, cannot := 0, 0
	for _, cl := range cur.Claims {
		if ClaimShown(cl) {
			continue
		}
		unshown++
		if strings.TrimSpace(cl.CannotShow) != "" {
			cannot++
		}
	}
	switch {
	case unshown > 0 && cannot == unshown && unshown == 1:
		return "it cannot be shown here"
	case unshown > 0 && cannot == unshown:
		return "they cannot be shown here"
	case unchanged && prev != nil && len(prev.Claims) > 0 && ClaimsShownCount(cur.Claims) <= ClaimsShownCount(prev.Claims):
		return "no further than the last round"
	}
	return ""
}

// RerunQuote prices a step's next round from its last finished one, before it
// runs: usd is what that round cost ([Phase.RoundCosts]), round the round it
// prices, and left how many more rounds the step's bound ([Phase.RoundLimit])
// allows, the priced one included: `re-run ≈ $0.05, up to 2 more` after the
// first of three. Zero left is a round past the bound, which only a person's
// try again runs. ok is false for a step that is done or skipped, has not
// finished a round, or whose last round was not priced.
func RerunQuote(p Phase) (usd float64, round, left int, ok bool) {
	if p.State == PhaseDone || p.State == PhaseSkipped {
		return 0, 0, 0, false
	}
	last := p.Round
	if p.State == PhaseRunning {
		last--
	}
	if last < 1 {
		return 0, 0, 0, false
	}
	usd, ok = p.RoundCosts[last]
	if !ok || usd <= 0 {
		return 0, 0, 0, false
	}
	return usd, last + 1, max(0, p.RoundLimit-last), true
}
