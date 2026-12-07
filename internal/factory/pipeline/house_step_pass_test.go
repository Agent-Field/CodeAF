package pipeline_test

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/pipeline"
)

// THE FACTORY'S RULES SAY WHO PASSES REVIEW, TEST AND PROOF. A step of that
// kind whose own until rule is met is not passed by the rule alone: the job
// holds right after it at an approve step that only a person passes (or the
// manager when its condition holds), waiting on the factory's approver. An
// approve step already standing there is made at least as strict; a step of
// another kind gains nothing. A word that is not a pass word, or a step kind
// the rules do not know, is refused.
func TestTheFactorysRulesSayWhoPassesReviewTestAndProof(t *testing.T) {
	house, err := factory.HouseRules{Approver: "@lead", StepPass: map[string]string{"Review": "person", "proof": "manager when the claims are all shown"}}.Clean()
	if err != nil {
		t.Fatal(err)
	}
	if house.StepPass["review"] != factory.PassPerson {
		t.Fatalf("step pass kept as %v", house.StepPass)
	}
	stages := pipeline.WithHouseRules(pipeline.Defaults(), house).Named(string(factory.KindIssue))
	after := func(kind string) (factory.Stage, bool) {
		for i, st := range stages {
			if factory.PassStepKind(st) == kind {
				if i+1 >= len(stages) || !factory.IsApprove(stages[i+1]) {
					return factory.Stage{}, false
				}
				return stages[i+1], true
			}
		}
		t.Fatalf("the default issue pipeline has no %s step", kind)
		return factory.Stage{}, false
	}
	review, ok := after("review")
	if !ok || !factory.PersonOnly(review) || review.Who != "@lead" {
		t.Fatalf("after review: %+v (held %v)", review, ok)
	}
	proof, ok := after("proof")
	if kind, cond := factory.PassOf(proof); !ok || kind == factory.PassManager || (kind == factory.PassManagerWhen && cond != "the claims are all shown") {
		t.Fatalf("after proof: %+v", proof)
	}
	names := map[string]bool{}
	for _, st := range stages {
		if names[st.Name] {
			t.Fatalf("two steps are named %q", st.Name)
		}
		names[st.Name] = true
	}

	for _, bad := range []map[string]string{{"write": "person"}, {"review": "anyone"}} {
		if _, err := (factory.HouseRules{StepPass: bad}).Clean(); err == nil {
			t.Fatalf("step pass %v was kept", bad)
		}
	}
	if clean, err := (factory.HouseRules{StepPass: map[string]string{"test": "manager"}}).Clean(); err != nil || len(clean.StepPass) != 0 {
		t.Fatalf("manager adds nothing and is kept as nothing: %v %v", clean.StepPass, err)
	}
}
