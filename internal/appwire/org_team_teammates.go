package appwire

import "net/url"

// FeatureOrgTeamTeammates advertises directory suggestions for an empty team.
const FeatureOrgTeamTeammates = "org.teams.teammates"

func init() {
	methods[FeatureOrgTeamTeammates] = typed(func(e Engine, p OrgTeamParams) (result *directoryCandidates, err error) {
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
		ctx, check, err := orgSearchScope(ctx, o, conn)
		if err != nil {
			return nil, err
		}
		defer checkOrgSearchReply(&result, &err, check)
		var teams OrgTeams
		if err := searchRefRead(ctx, o, conn, "/v1/teams?ref="+url.QueryEscape(team), false, &teams); err != nil {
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
