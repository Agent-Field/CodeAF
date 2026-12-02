package appwire

// FeatureOrgTeamIntakeLead says a team's lead may call
// factory.team_intake_set for the team they lead; the operator still sets
// any team's.
const FeatureOrgTeamIntakeLead = "org_team_intake_lead"

// Hello words of big-work3 lane w3. Add a line to the hook below for each
// new word, keyed on the interface the engine must implement.
func init() {
	bigWork3Hooks = append(bigWork3Hooks, func(hello Hello, e Engine) Hello {
		if _, ok := e.(FactoryOrg); ok {
			hello = withFeature(hello, FeatureOrgTeamIntakeLead)
		}
		return hello
	})
}
