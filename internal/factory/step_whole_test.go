package factory

import (
	"testing"
	"time"
)

// A finished step's whole is its rounds summed: every round's spend from the
// receipt table and every round's start-to-finish time. A gap in what was kept
// leaves that sum out rather than undercounting it.
func TestAStepsWholeSumsEveryRoundOnlyWhenEachIsKnown(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	done := Phase{Name: "build", State: PhaseDone, Round: 2, RoundCosts: map[int]float64{1: 1.5, 2: 1.46},
		Rounds: []RoundLine{
			{Round: 1, Started: t0, At: t0.Add(20 * time.Minute)},
			{Round: 2, Started: t0.Add(25 * time.Minute), At: t0.Add(43 * time.Minute)},
		}}
	w := WholeOf(done)
	if w == nil || w.Rounds != 2 || w.Cost == nil || *w.Cost < 2.959 || *w.Cost > 2.961 || w.WallMS != (38*time.Minute).Milliseconds() {
		t.Fatalf("whole %+v", w)
	}

	gap := done
	gap.Rounds = gap.Rounds[1:]
	if w := WholeOf(gap); w == nil || w.WallMS != 0 || w.Cost == nil {
		t.Fatalf("a round missing from the kept lines still summed a wall time: %+v", w)
	}

	running := done
	running.State = PhaseRunning
	if w := WholeOf(running); w == nil || w.WallMS != 0 {
		t.Fatalf("a running step carried a wall time: %+v", w)
	}

	legacy := Phase{Name: "build", State: PhaseDone, Round: 1, Result: &StageResult{Spent: 0.4}}
	if w := WholeOf(legacy); w != nil {
		t.Fatalf("a step with no receipt table and no round times carried a whole: %+v", w)
	}
}
