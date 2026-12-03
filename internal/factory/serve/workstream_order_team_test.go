package serve

import (
	"context"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A TEAM'S WEEKLY ORDER LIVES ON THE TEAM-OWNED WORKSTREAM (FL6a): the
// steward of a workstream the team owns adds it, every member of that team
// sees it, a member who does not look after it may not add one, and someone
// outside the team cannot find the workstream at all.
func TestATeamOwnedWorkstreamsStewardAddsTheWeeklyOrderAndTheTeamSeesIt(t *testing.T) {
	o := newWSOrg(t)
	o.serverMode(t, func(ctx context.Context, _ AgentTurn) (AgentTurnEnd, error) {
		<-ctx.Done()
		return AgentTurnEnd{}, nil
	})
	ws := o.create(t, "abir", api.WorkstreamNew{Name: "Webhook reliability", Owner: &api.WorkstreamOwner{Kind: "team", ID: "tm_platform"}})
	path := "/v1/workstreams/" + ws.ID + "/orders"
	body := api.WorkstreamOrderNew{When: "every 0 9 * * 1", Zone: "UTC", Does: "Write the team's weekly status from this workstream's projects."}

	// santosh is in tm_platform but does not look after it.
	o.do(t, "santosh", "POST", path, -1, body, 403, nil)
	var made api.WorkstreamOrder
	o.do(t, "abir", "POST", path, -1, body, 201, &made)
	if made.CreatedBy.ID != "abir" || made.When == "" {
		t.Fatalf("the team's weekly order = %+v", made)
	}

	for _, member := range []string{"abir", "santosh"} {
		var list api.WorkstreamOrders
		o.do(t, member, "GET", path, -1, nil, 200, &list)
		if len(list.Orders) != 1 || list.Orders[0].ID != made.ID {
			t.Fatalf("%s, in the owning team, lists %+v", member, list.Orders)
		}
	}
	// mia is in no team that owns or shares it.
	o.do(t, "mia", "GET", path, -1, nil, 404, nil)
	o.do(t, "mia", "POST", path, -1, body, 404, nil)
}
