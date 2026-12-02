package serve

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A TEAM NAMES ITS LEAD. The operator names one of the team's members as its
// lead (PUT /v1/teams/{id}/lead), and every member reads it on the team. Only
// a member can lead; nobody but the operator names one; a lead who leaves the
// team stops leading it; "" names none.
func TestATeamNamesItsLead(t *testing.T) {
	f, priya, raj := teamsFixture(t)
	const op = "operator-secret"
	var team api.Team
	f.request(t, "POST", "/v1/teams", op, api.TeamName{Name: "Platform"}, 200, &team)
	f.request(t, "PUT", "/v1/teams/"+team.ID+"/members/priya", op, nil, 200, nil)
	f.request(t, "PUT", "/v1/teams/"+team.ID+"/members/raj", op, nil, 200, nil)

	var got api.Team
	f.request(t, "PUT", "/v1/teams/"+team.ID+"/lead", op, api.TeamLead{Lead: "@Priya"}, 200, &got)
	if got.Lead != "priya" {
		t.Fatalf("lead %q", got.Lead)
	}
	var list api.Teams
	f.request(t, "GET", "/v1/teams", raj, nil, 200, &list)
	if len(list.Teams) != 1 || list.Teams[0].Lead != "priya" {
		t.Fatalf("a member reads %+v", list.Teams)
	}

	f.request(t, "PUT", "/v1/teams/"+team.ID+"/lead", priya, api.TeamLead{Lead: "raj"}, 403, nil)
	f.request(t, "PUT", "/v1/teams/"+team.ID+"/lead", op, api.TeamLead{Lead: "stranger"}, 422, nil)
	f.request(t, "PUT", "/v1/teams/tm_nope/lead", op, api.TeamLead{Lead: "raj"}, 404, nil)

	var afterLeave api.Team
	f.request(t, "DELETE", "/v1/teams/"+team.ID+"/members/priya", op, nil, 200, &afterLeave)
	if afterLeave.Lead != "" {
		t.Fatalf("a lead who left still leads: %+v", afterLeave)
	}
	f.request(t, "PUT", "/v1/teams/"+team.ID+"/lead", op, api.TeamLead{Lead: "raj"}, 200, &got)
	var afterClear api.Team
	f.request(t, "PUT", "/v1/teams/"+team.ID+"/lead", op, api.TeamLead{Lead: ""}, 200, &afterClear)
	if afterClear.Lead != "" {
		t.Fatalf("cleared lead reads %q", afterClear.Lead)
	}
}
