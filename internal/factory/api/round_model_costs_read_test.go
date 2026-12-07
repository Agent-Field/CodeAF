package api_test

import (
	"reflect"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A FINISHED TRY SAYS WHAT EACH ANSWERING MODEL COST IN IT, dearest first; a
// try with no kept model costs says nothing, and a worker's report never
// carries the lines' model costs (the table crosses on its own, admitted).
func TestAFinishedTryNamesWhatEachModelCost(t *testing.T) {
	it := factory.Item{ID: 1, Repo: "acme/web", Num: 1, Stages: []factory.Stage{{Name: "build", Kind: factory.StageChat, On: true}},
		Stream: &factory.Stream{Phases: []factory.Phase{{Name: "build", Kind: factory.StageChat, State: factory.PhaseDone, Round: 2,
			RoundCosts:      map[int]float64{1: .4, 2: .1},
			RoundModelCosts: map[int]map[string]float64{1: {"b/cheap": .1, "a/dear": .3}},
			Rounds:          []factory.RoundLine{{Round: 1, Summary: "sent back"}, {Round: 2, Summary: "done"}}}}}}
	var step api.Step
	for _, s := range api.FromItem(it).Steps {
		if s.Name == "build" {
			step = s
		}
	}
	if len(step.Rounds) != 2 {
		t.Fatalf("rounds %+v", step.Rounds)
	}
	want := []api.RoundModelCost{{Model: "a/dear", USD: .3}, {Model: "b/cheap", USD: .1}}
	if !reflect.DeepEqual(step.Rounds[0].ModelCosts, want) {
		t.Fatalf("round 1 model costs %+v", step.Rounds[0].ModelCosts)
	}
	if step.Rounds[1].ModelCosts != nil {
		t.Fatalf("round 2 names %+v with none kept", step.Rounds[1].ModelCosts)
	}

	report := api.FromRunReport(factory.RunReport{Pipeline: &factory.PipelineChange{Stages: it.Stages, Phases: it.Stream.Phases},
		Stages: []factory.StageReport{{Name: "build", Rounds: it.Stream.Phases[0].Rounds}}}, api.WorkerJob(it).ReportAdmits())
	for _, s := range report.Pipeline {
		for _, r := range s.Rounds {
			if r.ModelCosts != nil {
				t.Fatalf("a reported pipeline round carries %+v", r.ModelCosts)
			}
		}
	}
}
