package run

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// Under the factory's rule at_budget stop, a job whose spend reaches its
// budget stops instead of asking: no cap question, the next step never runs,
// and the job is back in Backlog for a person to start again.
func TestTheFactorysAtBudgetStopRuleStopsAJobInsteadOfAsking(t *testing.T) {
	var polished atomic.Bool
	g := newRig(t, map[factory.StageKind]Executor{
		factory.StageChat: ExecutorFunc(func(ctx context.Context, job Job) (factory.StageResult, error) {
			if job.Stage.Name == "polish" {
				polished.Store(true)
			}
			res := done("")
			res.Spent = 1.5
			return res, nil
		}),
	}, nil)
	if _, err := g.st.ChangeHouseRules(factory.RulesChange{}, func(h *factory.HouseRules) error {
		h.AtBudget = factory.AtBudgetStop
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	id, err := g.st.Add(context.Background(), factory.Item{Title: "pricey", Cap: 1, Stages: []factory.Stage{chat("write"), chat("polish")}})
	if err != nil {
		t.Fatal(err)
	}
	if err := g.st.Update(id, func(it *factory.Item) error {
		for i := range it.Stages {
			it.Stages[i].On = true
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := g.r.Launch(id); err != nil {
		t.Fatal(err)
	}
	it := g.waitState(id, factory.StateNew)
	if it.QKind == "cap" || !factory.StoppedByPerson(it) || polished.Load() {
		t.Fatalf("kind %q stopped %v polished %v", it.QKind, factory.StoppedByPerson(it), polished.Load())
	}
	if !logHas(it, "budget of $1 reached · job total $1.50 · stopped by the factory's rule") {
		t.Fatalf("log %+v", it.Stream.Log)
	}
}
