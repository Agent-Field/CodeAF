package appwire

import "net/http"

// FeatureOrgTeamTeammates advertises directory suggestions for an empty team.
const FeatureOrgTeamTeammates = "org.teams.teammates"

func init() {
	methods[FeatureOrgTeamTeammates] = typed(func(e Engine, p OrgTeamParams) (*directoryCandidates, error) {
		o, err := factoryOrgOf(e, FeatureOrgTeamTeammates)
		if err != nil {
			return nil, err
		}
		conn, err := p.id()
		if err != nil {
			return nil, err
		}
		team, err := orgSegment("team", p.Team)
		if err != nil {
			return nil, err
		}
		ctx, cancel := factoryCall()
		defer cancel()
		var teams OrgTeams
		if err := o.FactoryOrgCall(ctx, conn, OrgRequest{Method: http.MethodGet, Path: "/v1/teams"}, &teams); err != nil {
			return nil, err
		}
		for _, row := range teams.Teams {
			if row.ID != team {
				continue
			}
			if len(row.Members) != 0 {
				return &directoryCandidates{People: []directoryCandidate{}}, nil
			}
			return readDirectoryCandidates(ctx, o, conn, "", "")
		}
		return nil, Errorf(CodeNotFound, "team not found")
	})
}
