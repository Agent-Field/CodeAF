package factory

import "time"

// StepWhole is one step's whole run summed across its rounds, for the one
// line a job page draws per step ("Build · 2 rounds · $2.96 · 38m"). Each sum
// is set only when every round behind it is known; a reader never adds the
// rounds up itself.
type StepWhole struct {
	// Rounds is how many rounds the step ran.
	Rounds int `json:"rounds"`
	// Cost is every round's spend in this run, from the step's complete
	// receipt table ([Phase.RoundCosts]); absent on a step recorded before
	// the table, whose cost is its last result's alone.
	Cost *float64 `json:"cost,omitempty"`
	// WallMS is the time the step's rounds took, start to finish, summed in
	// milliseconds: absent while the step runs, and when any round's start
	// or finish was not kept or a round fell out of the kept lines.
	WallMS int64 `json:"wall_ms,omitempty"`
}

// WholeOf sums a step's rounds ([StepWhole]); nil for a step that never ran a
// round, or one whose sums are both unknown.
func WholeOf(p Phase) *StepWhole {
	if p.Round < 1 || p.State == PhaseSkipped {
		return nil
	}
	w := StepWhole{Rounds: p.Round}
	if p.RoundCosts != nil {
		cost := p.StepCost()
		w.Cost = &cost
	}
	w.WallMS = roundsWall(p).Milliseconds()
	if w.Cost == nil && w.WallMS <= 0 {
		return nil
	}
	return &w
}

// roundsWall is the time a finished step's rounds took, or zero when it
// cannot be known exactly: every round 1..p.Round must be among the kept
// lines with its start and its finish, and the step must have finished.
func roundsWall(p Phase) time.Duration {
	if p.State != PhaseDone && p.State != PhaseFailed {
		return 0
	}
	byRound := make(map[int]RoundLine, len(p.Rounds))
	for _, l := range p.Rounds {
		if l.Round >= 1 {
			byRound[l.Round] = l
		}
	}
	var total time.Duration
	for n := 1; n <= p.Round; n++ {
		l, ok := byRound[n]
		if !ok || l.Started.IsZero() || l.At.IsZero() || l.At.Before(l.Started) {
			return 0
		}
		total += l.At.Sub(l.Started)
	}
	return total
}
