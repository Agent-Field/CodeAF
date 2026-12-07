package serve

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func TestTeamWeeklyLimitIsOperatorSetMemberReadAndStopsTheTeamsProjects(t *testing.T) {
	o := newWSOrg(t)
	const endpoint = "/v1/teams/tm_growth/limit"
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Growth work",
		Owner: &api.WorkstreamOwner{Kind: "team", ID: "tm_growth"}})
	var got factory.OrgTeamLimit
	o.do(t, "mia", "GET", endpoint, -1, nil, 200, &got)
	if got.WeekUSD != nil || got.CanEdit {
		t.Fatalf("initial: %+v", got)
	}
	o.do(t, "mia", "PUT", endpoint, 0, map[string]float64{"week_usd": 5}, 403, nil)
	o.do(t, "owner", "PUT", endpoint, 0, map[string]float64{"week_usd": -1}, 422, nil)
	o.do(t, "owner", "PUT", endpoint, 0, map[string]float64{"week_usd": 5}, 200, &got)
	if got.WeekUSD == nil || *got.WeekUSD != 5 || got.Revision != 1 {
		t.Fatalf("set: %+v", got)
	}
	o.do(t, "owner", "PUT", endpoint, 0, map[string]float64{"week_usd": 6}, 409, nil)

	h := o.h
	if h.overBudget(ws.ID, 1) {
		t.Fatal("refused under the limit")
	}
	at := factory.OrgTeamWeekStart(o.h.clock()).Add(time.Hour).Format(time.RFC3339)
	if _, err := o.st.AddSpend(ws.ID, store.Spend{At: at, By: "santosh", USD: 4.5, Key: "k"}); err != nil {
		t.Fatal(err)
	}
	if !h.overBudget(ws.ID, 1) {
		t.Fatal("a run past the team's weekly limit was not stopped")
	}
}
