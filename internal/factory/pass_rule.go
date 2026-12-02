package factory

import "strings"

// PassedByRule is [Passed.By] for a step its own until rule passed: the
// factory's judge read the step's last result and found the rule met
// ([Met]). No person and no manager decided it.
const PassedByRule = "rule"

// StampRulePass records on the done phase at i that st's until rule passed
// it, with the rule's word ([Passed.Rule]), when its kept result meets that
// rule. An approve step is passed by a person or the manager, never a rule,
// a phase that already says who passed it keeps that, and a step taken as it
// stands at the accept door ([Phase.Accepted]) was not passed by its rule.
func StampRulePass(it *Item, i int, st Stage) {
	if it == nil || it.Stream == nil || i < 0 || i >= len(it.Stream.Phases) || st.Kind == StageGate {
		return
	}
	ph := &it.Stream.Phases[i]
	if ph.Kind == StageGate || ph.State != PhaseDone || ph.Passed != nil || ph.Accepted != nil || ph.Result == nil || !Met(st, *ph.Result) {
		return
	}
	rule := strings.TrimSpace(st.Until)
	if rule == "" {
		rule = UntilDone
	}
	ph.Passed = &Passed{By: PassedByRule, Rule: rule}
}
