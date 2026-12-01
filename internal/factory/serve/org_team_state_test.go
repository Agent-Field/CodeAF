package serve

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func TestOrganizationTeamFollowIsPersonalAndRevisionGuarded(t *testing.T) {
	o := newWSOrg(t)
	const endpoint = "/v1/teams/tm_growth/follow"
	var result struct {
		Following bool
		Revision  int
	}
	o.do(t, "mia", "GET", endpoint, -1, nil, 200, &result)
	if result.Following || result.Revision != 0 {
		t.Fatalf("initial state: %+v", result)
	}
	o.do(t, "mia", "PUT", endpoint, 0, map[string]bool{"following": true}, 200, &result)
	if !result.Following || result.Revision != 1 {
		t.Fatalf("saved state: %+v", result)
	}
	o.do(t, "mia", "PUT", endpoint, 0, map[string]bool{"following": false}, 409, nil)
	o.do(t, "abir", "GET", endpoint, -1, nil, 200, &result)
	if result.Following || result.Revision != 0 {
		t.Fatalf("another member's state: %+v", result)
	}
}

func TestOrganizationTeamSpendUsesOwnerAtPostingAndWeek(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Shared",
		Owner: &api.WorkstreamOwner{Kind: "team", ID: "tm_growth"}})
	o.do(t, "santosh", "PUT", "/v1/workstreams/"+ws.ID+"/shares", -1,
		sharesPut(factory.Share{Kind: "team", ID: "tm_platform", Role: factory.RoleView}), 200, nil)
	for _, item := range []store.Spend{
		{At: "2026-11-30T04:59:59Z", By: "santosh", USD: 3, Key: "before"},
		{At: "2026-11-30T05:00:00Z", By: "santosh", USD: 2, Key: "in"},
		{At: "2026-12-07T05:00:00Z", By: "santosh", USD: 4, Key: "after"},
	} {
		if _, err := o.st.AddSpend(ws.ID, item); err != nil {
			t.Fatal(err)
		}
	}
	var result struct{ USD float64 }
	query := "/spend?week=2026-11-30&tz=America%2FToronto"
	o.do(t, "mia", "GET", "/v1/teams/tm_growth"+query, -1, nil, 200, &result)
	if result.USD != 2 {
		t.Fatalf("attributed spend: %+v", result)
	}
	o.do(t, "abir", "GET", "/v1/teams/tm_growth"+query, -1, nil, 403, nil)
	o.do(t, "abir", "GET", "/v1/teams/tm_platform"+query, -1, nil, 200, &result)
	if result.USD != 0 {
		t.Fatalf("shared project spend was counted twice: %+v", result)
	}
}
