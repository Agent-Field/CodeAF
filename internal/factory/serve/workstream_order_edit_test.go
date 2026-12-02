package serve

import (
	"context"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A STEWARD COPIES AN ORDER SWITCHED OFF, EDITS IT AND RUNS IT ONCE NOW.
// The copy is made off in one write; an edit changes its brief, schedule and
// per-run budget at the rev read, never alongside on; Run now makes one run
// at the rev whose budget was shown, waits on "Run … now?", and does not move
// the next scheduled run. abir, who only edits the workstream, may do none
// of it, and a stale rev is refused.
func TestAStewardCopiesOffEditsAndRunsAnOrderNow(t *testing.T) {
	o, path := taskOrg(t, "edit")
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) { return AgentTurnEnd{}, nil })

	off := false
	var made api.WorkstreamOrder
	o.do(t, "santosh", "POST", path+"/orders", -1, api.WorkstreamOrderNew{When: "every 1h", Does: "Write the weekly note.", On: &off}, 201, &made)
	if made.On || made.Next != "" {
		t.Fatalf("a copy made off = %+v", made)
	}

	does, when, budget := "Write the weekly note, with links.", "every 0 9 * * 1", 0.5
	o.do(t, "abir", "PATCH", path+"/orders/"+made.ID, made.Rev, api.WorkstreamOrderPatch{Does: &does}, 403, nil)
	on := true
	o.do(t, "santosh", "PATCH", path+"/orders/"+made.ID, made.Rev, api.WorkstreamOrderPatch{On: &on, Does: &does}, 422, nil)
	var edited api.WorkstreamOrder
	o.do(t, "santosh", "PATCH", path+"/orders/"+made.ID, made.Rev, api.WorkstreamOrderPatch{Does: &does, When: &when, BudgetPerRunUSD: &budget}, 200, &edited)
	if edited.Does != does || edited.Every != "0 9 * * 1" || edited.BudgetPerRunUSD != budget || edited.Rev != made.Rev+1 || edited.On {
		t.Fatalf("the edited order = %+v", edited)
	}
	o.do(t, "santosh", "PATCH", path+"/orders/"+made.ID, made.Rev, api.WorkstreamOrderPatch{Does: &does}, 412, nil)

	o.do(t, "abir", "POST", path+"/orders/"+made.ID+"/run", edited.Rev, nil, 403, nil)
	o.do(t, "santosh", "POST", path+"/orders/"+made.ID+"/run", made.Rev, nil, 412, nil)
	var run api.WorkstreamTask
	o.do(t, "santosh", "POST", path+"/orders/"+made.ID+"/run", edited.Rev, nil, 201, &run)
	if run.State != factory.TaskNeeds || run.Ask == nil || run.Ask.ID != "order:1" || run.CameFrom.OrderID != made.ID {
		t.Fatalf("the run now = %+v", run)
	}
	var list api.WorkstreamOrders
	o.do(t, "santosh", "GET", path+"/orders", -1, nil, 200, &list)
	if got := list.Orders[0]; got.Runs != 1 || got.Next != "" || got.On {
		t.Fatalf("after run now the order = %+v", got)
	}
	o.h.runDueOrders(time.Now().Add(48 * time.Hour))
	if n := len(o.tasks(t, "santosh", path)); n != 1 {
		t.Fatalf("an order still off ran on its schedule: %d tasks", n)
	}
}
