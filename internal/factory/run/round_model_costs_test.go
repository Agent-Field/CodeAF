package run_test

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/run"
)

// A WORKER'S ROUND MODEL COSTS LAND ON THE FACTORY'S STEP as cumulative
// receipts: a repeated report never books a model twice, and a model cost
// that is not a finite, nonnegative amount in a positive round refuses the
// report.
func TestReportedRoundModelCostsLandOnceOnTheStep(t *testing.T) {
	it := factory.Item{State: factory.StateRunning, Cap: 10,
		Stages: []factory.Stage{{Name: "build", Kind: factory.StageChat, On: true}},
		Stream: &factory.Stream{Phases: []factory.Phase{{Name: "build", Kind: factory.StageChat, State: factory.PhaseRunning, Round: 1}}}}
	report := func(usd float64) factory.RunReport {
		return factory.RunReport{Stages: []factory.StageReport{{Name: "build", Round: 1, RoundCosts: map[int]float64{1: usd},
			RoundModelCosts: map[int]map[string]float64{1: {"deepseek/deepseek-v4.1-flash": usd}}}}}
	}
	for _, usd := range []float64{.2, .2, .3} {
		if err := run.ApplyReport(&it, report(usd), time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if got := it.Stream.Phases[0].RoundModelCosts[1]["deepseek/deepseek-v4.1-flash"]; got != .3 {
		t.Fatalf("model cost = %v, want .3", got)
	}
	bad := factory.RunReport{Stages: []factory.StageReport{{Name: "build", Round: 1, RoundModelCosts: map[int]map[string]float64{0: {"m": .1}}}}}
	if err := run.ApplyReport(&it, bad, time.Now()); err == nil {
		t.Fatal("a round 0 model cost was accepted")
	}
}
