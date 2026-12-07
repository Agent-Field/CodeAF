package run

import (
	"errors"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

func rerunFromJob(clock time.Time) *factory.Item {
	return &factory.Item{
		State:  factory.StateNeedsYou,
		Stages: []factory.Stage{{Name: "build", Kind: factory.StageChat, Max: 3}, {Name: "test", Kind: factory.StageCheck}},
		Stream: &factory.Stream{Cur: 1, Spent: 2, Started: clock, Phases: []factory.Phase{
			{Name: "build", Kind: factory.StageChat, State: factory.PhaseDone, Round: 2, RoundCosts: map[int]float64{1: 1, 2: 1},
				Result: &factory.StageResult{Done: true, Output: "round two's build"},
				Rounds: []factory.RoundLine{{Round: 1, Chat: "c1", SentBackBy: "test"}, {Round: 2, Chat: "c2"}}},
			{Name: "test", Kind: factory.StageCheck, State: factory.PhaseFailed, Round: 2},
		}},
	}
}

// THIS ROUND AND FROM ROUND 1 BOTH KEEP THE EARLIER STEPS, THEIR SPEND AND
// THE STEP'S HISTORY. This round carries the step's last result into its
// next try; from round 1 the next try carries nothing its earlier tries left
// for it. Neither numbers the try 1 again.
func TestARerunFromRoundOneCarriesNothingTheEarlierTriesLeft(t *testing.T) {
	clock := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		from       string
		keepResult bool
	}{{"", true}, {factory.RerunFromRound, true}, {factory.RerunFromStart, false}} {
		t.Run("from="+tc.from, func(t *testing.T) {
			it := rerunFromJob(clock)
			if err := StepRerunFrom(it, "build", "", "", tc.from, clock); err != nil {
				t.Fatal(err)
			}
			build := it.Stream.Phases[0]
			if build.Round != 3 {
				t.Fatalf("the rerun is round %d, want 3 (never round 1 again)", build.Round)
			}
			if len(build.Rounds) < 2 || build.Rounds[0].SentBackBy != "test" {
				t.Fatalf("the step's earlier tries were not kept: %+v", build.Rounds)
			}
			if build.RoundCosts[1] != 1 || build.RoundCosts[2] != 1 || it.Stream.Spent != 2 {
				t.Fatalf("the earlier spend was not kept: %v, %v", build.RoundCosts, it.Stream.Spent)
			}
			if got := build.Result != nil; got != tc.keepResult {
				t.Fatalf("from %q: the next try carries the last result = %v, want %v", tc.from, got, tc.keepResult)
			}
		})
	}
}

func TestARerunRefusesAScopeItDoesNotKnow(t *testing.T) {
	clock := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	it := rerunFromJob(clock)
	err := StepRerunFrom(it, "build", "", "", "sideways", clock)
	if err == nil {
		t.Fatal("a rerun from \"sideways\" was taken")
	}
	var refusal interface{ Error() string }
	if !errors.As(err, &refusal) || it.Stream.Phases[0].Round != 2 {
		t.Fatalf("the refusal changed the job: round %d, %v", it.Stream.Phases[0].Round, err)
	}
}
