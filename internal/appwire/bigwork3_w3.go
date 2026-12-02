package appwire

// FeatureOrgTeamIntakeLead says a team's lead may call
// factory.team_intake_set for the team they lead; the operator still sets
// any team's.
const FeatureOrgTeamIntakeLead = "org_team_intake_lead"

// FeatureFactoryRulesStoppedJobs says factory.rules_set answers stopped_jobs
// when the save turned at_budget to stop: the jobs already waiting on the cap
// question that the factory stopped in the same request.
const FeatureFactoryRulesStoppedJobs = "factory.rules_set_stopped_jobs"

// Hello words of big-work3 lane w3. Add a line to the hook below for each
// new word, keyed on the interface the engine must implement.
func init() {
	bigWork3Hooks = append(bigWork3Hooks, func(hello Hello, e Engine) Hello {
		if _, ok := e.(FactoryOrg); ok {
			hello = withFeature(hello, FeatureOrgTeamIntakeLead)
		}
		if _, ok := e.(FactoryRulesKeeper); ok {
			if _, isFactory := e.(Factory); isFactory {
				hello = withFeature(hello, FeatureFactoryRulesStoppedJobs)
			}
		}
		return hello
	})
}
