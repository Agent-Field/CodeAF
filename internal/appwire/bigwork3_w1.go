package appwire

// FeatureOrgChatModel says factory.org_workstream_chat_new takes model and
// the chat answers on it.
const FeatureOrgChatModel = "org_chat_model"

// FeatureFactoryRulesAtBudgetLeased says the factory's rule at_budget stop
// also stops jobs on leased runners, not only on the factory's own runner.
const FeatureFactoryRulesAtBudgetLeased = "factory.rules_at_budget_leased"

// Hello words of big-work3 lane w1. Add a line to the hook below for each
// new word, keyed on the interface the engine must implement.
func init() {
	bigWork3Hooks = append(bigWork3Hooks, func(hello Hello, e Engine) Hello {
		if _, ok := e.(FactoryOrg); ok {
			hello = withFeature(hello, FeatureOrgChatModel)
		}
		if _, ok := e.(FactoryRulesKeeper); ok {
			hello = withFeature(hello, FeatureFactoryRulesAtBudgetLeased)
		}
		return hello
	})
}
