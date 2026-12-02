package serve

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// The operator binds a monthly limit and a Library collection to a team;
// members read them, others cannot, and once the team's projects together
// reach the limit no new paid work starts in any of them.
func TestTeamRulesAreOperatorSetAndTheLimitHoldsEveryProject(t *testing.T) {
	o := newWSOrg(t)
	const endpoint = "/v1/teams/tm_growth/rules"
	limit := 5.0
	o.do(t, "mia", "PUT", endpoint, 0, map[string]any{"monthly_limit_usd": limit}, 403, nil)
	o.do(t, "owner", "PUT", endpoint, 0, map[string]any{"monthly_limit_usd": -1}, 422, nil)
	o.do(t, "owner", "PUT", endpoint, 0, map[string]any{"library_collection": "Nowhere"}, 422, nil)
	var saved orgTeamRulesReply
	o.do(t, "owner", "PUT", endpoint, 0, map[string]any{"monthly_limit_usd": limit}, 200, &saved)
	if saved.MonthlyLimitUSD == nil || *saved.MonthlyLimitUSD != limit || saved.Revision != 1 || !saved.CanEdit {
		t.Fatalf("saved = %+v", saved)
	}
	o.do(t, "owner", "PUT", endpoint, 0, map[string]any{"monthly_limit_usd": limit}, 409, nil)
	var read orgTeamRulesReply
	o.do(t, "mia", "GET", endpoint, -1, nil, 200, &read)
	if read.CanEdit || read.MonthlyLimitUSD == nil {
		t.Fatalf("member read = %+v", read)
	}
	o.do(t, "abir", "GET", endpoint, -1, nil, 403, nil)

	a := o.create(t, "santosh", api.WorkstreamNew{Name: "A", Owner: &api.WorkstreamOwner{Kind: "team", ID: "tm_growth"}})
	b := o.create(t, "santosh", api.WorkstreamNew{Name: "B", Owner: &api.WorkstreamOwner{Kind: "team", ID: "tm_growth"}})
	now := o.h.clock().UTC().Format(time.RFC3339)
	for _, ws := range []string{a.ID, b.ID} {
		if _, err := o.st.AddSpend(ws, store.Spend{At: now, By: "santosh", USD: 3, Key: ws}); err != nil {
			t.Fatal(err)
		}
	}
	wsA, _, _ := o.st.Workstream(a.ID)
	if err := o.h.checkProjectMonthlyCap(wsA.ID, 0); err != errTeamMonthlyCap {
		t.Fatalf("a team over its limit must refuse new paid work, got %v", err)
	}
	o.do(t, "mia", "GET", endpoint, -1, nil, 200, &read)
	if read.MonthSpentUSD != 6 {
		t.Fatalf("team month spend = %v", read.MonthSpentUSD)
	}
	_ = factory.ShareToTeam
}
