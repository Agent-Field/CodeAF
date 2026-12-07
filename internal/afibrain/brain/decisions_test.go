package brain_test

import (
	"testing"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/topics"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

// Owner decision (AFI-ARCHITECTURE §14.3): an answer resolves a topic only
// when triage marked it as closing. With no mark, no answer resolves it, not
// even the recommended one on a topic with no next step left.
func TestAnAnswerWithNoClosingMarkNeverResolves(t *testing.T) {
	w := newWorld(t)
	for _, answer := range []string{"Expense it", "Personal"} {
		exp := w.apply(t, topics.Update{Key: "expense:ride-" + answer, Kind: ab.KindExpense, Title: "Ride receipt", NeedsYou: true,
			Question: "Expense the US$18.40 ride?", Options: []string{"Expense it", "Personal"}, Recommended: "Expense it"})
		v, err := w.b.Thread(ctx, personal, exp.ID)
		if err != nil || len(v.Asks) != 1 {
			t.Fatalf("asks %+v %v", v.Asks, err)
		}
		got, err := w.b.AskAnswer(ctx, personal, wire.AskAnswerParams{AskID: v.Asks[0].ID, Answer: answer})
		if err != nil || !ab.TopicState(got.Thread.State).Open() {
			t.Fatalf("%q with no closing mark left the topic %q: %v", answer, got.Thread.State, err)
		}
	}
}
