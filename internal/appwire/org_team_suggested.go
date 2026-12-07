package appwire

import (
	"net/http"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// FeatureOrgTeamSuggestedProjects advertises
// factory.org_team_suggested_projects {connection, team}: the projects a
// team's people already work in that the team is not in, with each member's
// place named (GET /v1/teams/{id}/suggested-projects). Only projects the
// caller may see are listed.
const FeatureOrgTeamSuggestedProjects = "org.teams.suggested_projects"

func init() {
	const name = "factory.org_team_suggested_projects"
	methods[name] = orgMethod[OrgTeamParams, factory.OrgTeamSuggestedProjects](name, func(p OrgTeamParams) (OrgRequest, error) {
		path, err := orgTeamStatePath(p.Team)
		return OrgRequest{Method: http.MethodGet, Path: path + "/suggested-projects"}, err
	})
}
