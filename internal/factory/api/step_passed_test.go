package api

import (
	"reflect"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// Every step kind says what passed it (Design 2 F02): a step its own rule
// passed carries passed {by: rule, rule}, and a step taken as it stands
// carries who accepted it.
func TestStepPassedCoversEveryStepKind(t *testing.T) {
	it := factory.Item{ID: 1, State: factory.StateRunning,
		Stages: []factory.Stage{{Name: "review", Kind: factory.StageChat, Until: factory.UntilClean, On: true}, {Name: "test", Kind: factory.StageChat, On: true}},
		Stream: &factory.Stream{Phases: []factory.Phase{
			{Name: "review", State: factory.PhaseDone, Passed: &factory.Passed{By: factory.PassedByRule, Rule: factory.UntilClean}},
			{Name: "test", State: factory.PhaseDone, Accepted: &factory.StepAcceptance{By: factory.AcceptedByOwner, Handle: "abir", Why: "flaky on main"}},
		}}}
	steps := FromItem(it).Steps
	if got := steps[0].Passed; got == nil || !reflect.DeepEqual(*got, StepPassed{By: factory.PassedByRule, Rule: factory.UntilClean}) {
		t.Fatalf("review passed = %+v, want the rule clean", got)
	}
	if got := steps[1].Passed; got == nil || !reflect.DeepEqual(*got, StepPassed{By: factory.PassedByPerson, Handle: "abir", Why: "flaky on main", Accepted: true}) {
		t.Fatalf("test passed = %+v, want accepted by abir", got)
	}
}
