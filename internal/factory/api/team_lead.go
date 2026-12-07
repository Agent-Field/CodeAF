package api

// FeatureTeamLead is in the factory's features when teams carry lead and
// created_by and PUT /v1/teams/{id}/lead names a team's lead.
const FeatureTeamLead = "team_lead"

// TeamLead is the body of PUT /v1/teams/{id}/lead: one of the team's members
// by handle, or "" for none.
type TeamLead struct {
	Lead string `json:"lead"`
}
