package api_test

import (
	"reflect"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A WORKER REPORTS WHAT EACH MODEL COST IN EACH ROUND only to a factory that
// admitted it on the pulled job, so a strict older factory still reads the
// report; the factory reads the table back, and the pull carries the table
// the runner revives a step from.
func TestRoundModelCostsCrossOnlyWhereAdmitted(t *testing.T) {
	table := map[int]map[string]float64{1: {"deepseek/deepseek-v4.1-flash": .25}, 2: {"openai/gpt-x": .5}}
	report := factory.RunReport{Stages: []factory.StageReport{{Name: "build", RoundCosts: map[int]float64{1: .25, 2: .5}, RoundModelCosts: table}}}

	it := factory.Item{ID: 1, Repo: "acme/web", Num: 1, Stages: []factory.Stage{{Name: "build", Kind: factory.StageChat, On: true}},
		Stream: &factory.Stream{Phases: []factory.Phase{{Name: "build", Kind: factory.StageChat, RoundCosts: map[int]float64{1: .25}, RoundModelCosts: map[int]map[string]float64{1: {"deepseek/deepseek-v4.1-flash": .25}}}}}}
	pulled := api.WorkerJob(it)
	admits := pulled.ReportAdmits()
	if !admits.RoundModelCosts {
		t.Fatal("the pull does not admit round model costs")
	}
	if got := api.ToItem(pulled).Stream.Phases[0].RoundModelCosts; !reflect.DeepEqual(got, it.Stream.Phases[0].RoundModelCosts) {
		t.Fatalf("the runner revives %v", got)
	}

	sent := api.FromRunReport(report, admits)
	if !reflect.DeepEqual(sent.Steps[0].RoundModelCosts, table) {
		t.Fatalf("admitted report sends %v", sent.Steps[0].RoundModelCosts)
	}
	if back := api.ToWorkerReport(sent).Stages[0].RoundModelCosts; !reflect.DeepEqual(back, table) {
		t.Fatalf("the factory reads %v", back)
	}
	older := admits
	older.RoundModelCosts = false
	if got := api.FromRunReport(report, older).Steps[0].RoundModelCosts; got != nil {
		t.Fatalf("an older factory is sent %v", got)
	}
}
