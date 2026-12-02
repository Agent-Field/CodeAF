package appwire

// Hello words of big-work3 lane w2. Add a line to the hook below for each
// new word, keyed on the interface the engine must implement.
func init() {
	bigWork3Hooks = append(bigWork3Hooks, func(hello Hello, e Engine) Hello {
		if _, ok := e.(FactoryOrg); ok {
			// A standing order's run in a team project reads the team's
			// projects the maker may see (serve/team_work.go).
			hello = withFeature(hello, "order_team_work")
			// A planning quote in a chat made on a model prices and runs
			// on that model (serve/afi_planning.go afiPlanningModel).
			hello = withFeature(hello, "afi_planning_chat_model")
		}
		return hello
	})
}
