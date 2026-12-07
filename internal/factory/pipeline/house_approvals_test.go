package pipeline_test

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/pipeline"
)

// THE FACTORY'S APPROVER AND PASS RULE REACH EVERY APPROVE STEP a job runs:
// an approve step that names nobody waits on the factory's approver, and no
// step passes more loosely than the factory's pass word. A step that names
// its own approver keeps it, and a stricter step stays stricter.
func TestTheFactorysApproverAndPassRuleReachEveryApproveStep(t *testing.T) {
	house := factory.HouseRules{Approver: "@lead", Pass: factory.PassPerson}
	clean, err := house.Clean()
	if err != nil {
		t.Fatal(err)
	}
	f := pipeline.WithHouseRules(pipeline.Defaults(), clean)
	approves := 0
	for _, st := range f.Named(string(factory.KindIssue)) {
		if !factory.IsApprove(st) {
			continue
		}
		approves++
		if st.Who != "@lead" || !factory.PersonOnly(st) {
			t.Fatalf("approve step %q: who %q pass %q", st.Name, st.Who, st.Pass)
		}
	}
	if approves == 0 {
		t.Fatal("the default pipeline has no approve step to test")
	}
	if got := factory.StricterPass("manager when tests pass", ""); got != "manager when tests pass" {
		t.Fatalf("no house word loosened a step: %q", got)
	}
	if got := factory.StricterPass("", "manager when small"); got != "manager when small" {
		t.Fatalf("house manager-when did not tighten manager: %q", got)
	}
	if _, err := (factory.HouseRules{Approver: "everyone"}).Clean(); err == nil {
		t.Fatal("an approver that is not a handle or operator was kept")
	}
}
