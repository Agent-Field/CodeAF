package run

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// t-c14c: proof re-runs only when they can get further, and each is priced
// before it starts; one that would pass the job's budget asks first.
func TestProofRerunsAreBoundedAndPricedUpFront(t *testing.T) {
	run := func(t *testing.T, res factory.StageResult, cap float64) (*rig, factory.Item, int32) {
		t.Helper()
		var rounds atomic.Int32
		g := newRig(t, map[factory.StageKind]Executor{
			factory.StageChat: ExecutorFunc(func(context.Context, Job) (factory.StageResult, error) {
				rounds.Add(1)
				return res, nil
			}),
		}, nil)
		id := g.add("M1 scaffold", proofStep(3))
		if cap > 0 {
			if err := g.st.Update(id, func(it *factory.Item) error { it.Cap = cap; return nil }); err != nil {
				t.Fatal(err)
			}
		}
		if err := g.r.Launch(id); err != nil {
			t.Fatal(err)
		}
		it := g.waitState(id, factory.StateNeedsYou)
		return g, it, rounds.Load()
	}

	t.Run("a round that got no further on an unchanged checkout asks at once", func(t *testing.T) {
		_, it, rounds := run(t, sixOfSeven(), 0)
		if rounds != 2 || !strings.HasPrefix(it.Question, "proof is not proven after 2 rounds: 6 of 7 claims shown. Not shown: “renders a spinning lit scene”; no further than the last round") {
			t.Fatalf("after %d rounds asked %q; want the second round, the same as the first, to ask", rounds, it.Question)
		}
		if !logHas(it, "proof 1/3: 6 of 7 claims shown · going again ≈ $0.05, up to 2 more") {
			t.Fatalf("the re-run was not priced before it ran: %+v", it.Stream.Log)
		}
		step := api.FromItem(it).Steps[0]
		if step.Rerun == nil || step.Rerun.USD != 0.05 || step.Rerun.Round != 3 || step.Rerun.Left != 1 {
			t.Fatalf("step rerun %+v: want round 3 priced at $0.05, the last the bound allows", step.Rerun)
		}
	})
	t.Run("claims this environment cannot show ask after the first round", func(t *testing.T) {
		_, it, rounds := run(t, cannotShowHere(), 0)
		if rounds != 1 || !strings.Contains(it.Question, "Not shown: “renders a spinning lit scene”; it cannot be shown here") {
			t.Fatalf("after %d rounds asked %q; want one round, then the person", rounds, it.Question)
		}
	})
	t.Run("a re-run that would pass the budget asks first", func(t *testing.T) {
		_, it, rounds := run(t, sixOfSeven(), 0.08)
		if rounds != 1 || !strings.Contains(it.Question, "another round ≈ $0.05 would pass the $0.08 budget") {
			t.Fatalf("after %d rounds asked %q; want the over-budget re-run asked first", rounds, it.Question)
		}
	})
}

// cannotShowHere is [sixOfSeven] with the visual claim marked as one this
// environment cannot show at all.
func cannotShowHere() factory.StageResult {
	res := sixOfSeven()
	res.Claims[len(res.Claims)-1].CannotShow = "no browser or display here"
	return res
}
