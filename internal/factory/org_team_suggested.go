package factory

// OrgTeamSuggestedProjects is GET /v1/teams/{id}/suggested-projects: the
// projects a team's own people already work in that the team neither owns nor
// is shared, each with the facts that put it there. It is a read of what is
// kept, never a model's guess, and lists only projects the caller may see.
type OrgTeamSuggestedProjects struct {
	Team     string                    `json:"team"`
	Projects []OrgTeamSuggestedProject `json:"projects"`
}

// OrgTeamSuggestedProject is one suggestion; Evidence names each team member
// and how they are in it, and Members counts the distinct ones.
type OrgTeamSuggestedProject struct {
	ID       string                     `json:"id"`
	Name     string                     `json:"name"`
	Purpose  string                     `json:"purpose,omitempty"`
	Members  int                        `json:"members"`
	Evidence []OrgTeamSuggestedEvidence `json:"evidence"`
}

// OrgTeamSuggestedEvidence is one team member's place in a project: as
// owner, steward, creator, or shared (with the share's role).
type OrgTeamSuggestedEvidence struct {
	Handle string `json:"handle"`
	As     string `json:"as" jsonschema:"enum=owner,enum=steward,enum=creator,enum=shared"`
	Role   string `json:"role,omitempty"`
}

// OrgTeamSuggestedMost is how many suggestions one read answers.
const OrgTeamSuggestedMost = 10
