package appwire

// FeatureOrgTeamLead says teams carry lead and factory.team_lead_set exists.
const FeatureOrgTeamLead = "org_team_lead"

// FeatureOrgTeamIntake: teams carry intake, factory.team_intake_set names
// it, and factory.team_request sends a request to a team.
const FeatureOrgTeamIntake = "org_team_intake"

// FeatureOrgTeamIntakeReview: a team's intake carries review, and a team
// that reviews holds each request on an Ask to its lead (else receiver).
const FeatureOrgTeamIntakeReview = "org_team_intake_review"

func init() {
	work2Features = append(work2Features, FeatureOrgTeamLead, FeatureOrgTeamIntake, FeatureOrgTeamIntakeReview)
}
