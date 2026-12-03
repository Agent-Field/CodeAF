package run

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// A TRY THAT GOES BACK SAYS WHICH STEP SENT IT: when an approve step answers
// no, or a failing check sends the work back, the earlier step's try that
// went back keeps the sender's name, and its next round starts clean.
func TestATrySentBackNamesTheStepThatSentIt(t *testing.T) {
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	it := &factory.Item{
		Stages: []factory.Stage{{Name: "build", Kind: factory.StageChat, Max: 3}, {Name: "test", Kind: factory.StageCheck}},
		Stream: &factory.Stream{Cur: 1, Phases: []factory.Phase{
			{Name: "build", Kind: factory.StageChat, State: factory.PhaseDone, Round: 1,
				Rounds: []factory.RoundLine{{Round: 1, Chat: "c1", Summary: "built it", At: now}}},
			{Name: "test", Kind: factory.StageCheck, State: factory.PhaseFailed, Round: 1},
		}},
	}
	if got := rewindToStep(it, 1, 0, "2 failing", now); got != "build" {
		t.Fatalf("rewound to %q, want build", got)
	}
	build := it.Stream.Phases[0]
	if build.Round != 2 {
		t.Fatalf("build is on round %d, want 2", build.Round)
	}
	if len(build.Rounds) != 1 || build.Rounds[0].SentBackBy != "test" {
		t.Fatalf("build's round lines = %+v; want round 1 sent back by test", build.Rounds)
	}
	// A later copy of the same try that does not say who sent it back (a
	// worker's report) does not unsay it.
	factory.NoteRound(&it.Stream.Phases[0], factory.RoundLinesMost, factory.RoundLine{Round: 1, Chat: "c1", Summary: "built it", At: now})
	if got := it.Stream.Phases[0].Rounds[0].SentBackBy; got != "test" {
		t.Fatalf("a later copy of the try unsaid its sender: %q", got)
	}
}
