package serve

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// A team is offered the projects its people are in, most of them first; a
// project it owns or is shared, one nobody of it is in, and one the caller
// cannot see are not.
func TestATeamIsOfferedTheProjectsItsPeopleAreIn(t *testing.T) {
	team := store.Team{ID: "tm_web", Members: []string{"ann", "bo"}}
	all := factory.OrgWorkstreams{
		"both":    {ID: "both", Name: "Both", Owner: factory.WorkstreamOwner{Kind: "person", ID: "ann"}, Shares: []factory.Share{{Kind: "person", ID: "bo", Role: "edit"}}},
		"one":     {ID: "one", Name: "One", Owner: factory.WorkstreamOwner{Kind: "person", ID: "cy"}, Steward: "bo"},
		"owned":   {ID: "owned", Owner: factory.WorkstreamOwner{Kind: "team", ID: "tm_web"}, CreatedBy: "ann"},
		"shared":  {ID: "shared", Owner: factory.WorkstreamOwner{Kind: "person", ID: "ann"}, Shares: []factory.Share{{Kind: "team", ID: "tm_web", Role: "view"}}},
		"nobody":  {ID: "nobody", Owner: factory.WorkstreamOwner{Kind: "person", ID: "cy"}},
		"private": {ID: "private", Owner: factory.WorkstreamOwner{Kind: "person", ID: "bo"}},
	}
	got := teamSuggestedProjects(team, all, func(ws factory.OrgWorkstream) bool { return ws.ID != "private" })
	if len(got.Projects) != 2 || got.Projects[0].ID != "both" || got.Projects[0].Members != 2 || got.Projects[1].ID != "one" {
		t.Fatalf("suggested = %+v", got.Projects)
	}
	if ev := got.Projects[1].Evidence; len(ev) != 1 || ev[0].Handle != "bo" || ev[0].As != "steward" {
		t.Fatalf("evidence for One = %+v", ev)
	}
}
