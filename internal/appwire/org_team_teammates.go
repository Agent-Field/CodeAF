package appwire

import (
	"context"
	"net/url"
	"slices"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// FeatureOrgTeamTeammates advertises directory suggestions for a team.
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
			found, err := readDirectoryCandidates(ctx, o, conn, "", "")
			if err == nil {
				found.People = slices.DeleteFunc(found.People, func(person directoryCandidate) bool {
					return slices.Contains(row.Members, person.Handle)
				})
				withCallerEvidence(ctx, o, conn, found.People)
			}
			return found, err
		}
		return nil, Errorf(CodeNotFound, "team not found")
	})
}

// withCallerEvidence gives each candidate the factory's collaboration
// evidence with the caller, read on the caller's own scope. A factory that
// cannot say leaves the candidates as they are.
func withCallerEvidence(ctx context.Context, o FactoryOrg, conn string, people []directoryCandidate) {
	if len(people) == 0 || len(people) > factory.CollaborationMaxPeople {
		return
	}
	handles := make([]string, 0, len(people))
	for _, person := range people {
		handles = append(handles, person.Handle)
	}
	slices.Sort(handles)
	params := url.Values{"people": handles, "with_me": {"1"}}
	var found factory.Collaborations
	if err := searchRefRead(ctx, o, conn, "/v1/collaboration?"+params.Encode(), false, &found); err != nil || found.Me == "" {
		return
	}
	for _, pair := range found.Pairs {
		if len(pair.People) != 2 {
			continue
		}
		other := pair.People[0]
		if other == found.Me {
			other = pair.People[1]
		}
		for i := range people {
			if people[i].Handle == other {
				people[i].Evidence = &orgCollaborationEvidence{SharedThreads: pair.SharedThreads, SharedTickets: pair.SharedTickets, LastAt: pair.LastAt}
			}
		}
	}
}
