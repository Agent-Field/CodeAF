package factory

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// ── WHO PASSES REVIEW, TEST AND PROOF ───────────────────────────────────────
//
// A review, test or proof step is passed by its own until rule ([Met],
// [PassedByRule]). The factory's rules may say a person passes one kind of
// them instead ([HouseRules.StepPass]): then the job holds right after each
// such step at an approve step with that pass word, waiting on the factory's
// approver, so the existing approval decides it (person only, or the manager
// when its condition holds). It only ever adds a hold: an approve step
// already standing there is made at least as strict.

// The step kinds the factory's rules may name a pass for.
const (
	PassStepReview = "review"
	PassStepTest   = "test"
	PassStepProof  = "proof"
)

// PassStepKinds are the kinds [HouseRules.StepPass] may name, in the order a
// pipeline runs them.
var PassStepKinds = []string{PassStepTest, PassStepReview, PassStepProof}

// PassStepKind is the kind of conversation step st is for the factory's step
// pass rule: proof for a proof step ([IsProofStage]), test for the Test
// conversation ([IsTestConversation]), review for a step named review or
// starting review; "" for every other step, and for checks, posts and
// approve steps.
func PassStepKind(st Stage) string {
	if st.Kind != StageChat && st.Kind != "" {
		return ""
	}
	name := strings.ToLower(strings.TrimSpace(st.Name))
	switch {
	case IsProofStage(st):
		return PassStepProof
	case IsTestConversation(st):
		return PassStepTest
	case strings.HasPrefix(name, "review"):
		return PassStepReview
	}
	return ""
}

// cleanStepPass keys each pass by its kind in lower case and keeps each word
// as [PassWord] spells it. Manager, which every step already allows, and ""
// are kept as nothing; a kind not in [PassStepKinds] or a word that is not a
// pass word is refused.
func cleanStepPass(in map[string]string) (map[string]string, error) {
	out := map[string]string{}
	for _, k := range slices.Sorted(maps.Keys(in)) {
		kind := strings.ToLower(strings.TrimSpace(k))
		if !slices.Contains(PassStepKinds, kind) {
			return nil, fmt.Errorf("step_pass names review, test or proof, not %q", k)
		}
		w, ok := PassWord(in[k])
		if !ok {
			return nil, fmt.Errorf("step_pass %s is person or manager when <condition>", kind)
		}
		if w == "" || w == PassManager {
			continue
		}
		out[kind] = StricterPass(out[kind], w)
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// withStepPass places the factory's step pass after every step whose kind it
// names: the approve step standing straight after it, when one does and it
// holds whenever the step runs, is made at least as strict and switched on
// with it; otherwise a new approve step is put there with the step's own
// condition, so it holds exactly when the step runs. stages is not changed.
func withStepPass(stages []Stage, pass map[string]string) []Stage {
	if len(pass) == 0 {
		return stages
	}
	out := make([]Stage, 0, len(stages)+len(pass))
	for i, st := range stages {
		out = append(out, st)
		word := pass[PassStepKind(st)]
		if word == "" {
			continue
		}
		if i+1 < len(stages) && IsApprove(stages[i+1]) && (stages[i+1].When == "" || stages[i+1].When == st.When) {
			continue // tightened below, when it is appended
		}
		a := Approve(append(slices.Clone(out), stages[i+1:]...))
		a.When, a.On, a.Pass = st.When, st.On, word
		a.By, a.Why = ByRecipe, "the factory's rules: "+word+" passes "+st.Name
		out = append(out, a)
	}
	for i := 1; i < len(out); i++ {
		word := pass[PassStepKind(out[i-1])]
		if word == "" || !IsApprove(out[i]) {
			continue
		}
		out[i].Pass = StricterPass(out[i].Pass, word)
		if out[i-1].On {
			out[i].On = true
		}
	}
	return out
}
