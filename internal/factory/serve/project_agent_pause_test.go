package serve

import (
	"context"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A PAUSED PROJECT AGENT STARTS NOTHING NEW. Only its steward pauses it, at
// the rev read; while paused an order that would start alone waits on its
// owner's Go instead; resuming lets work start again.
func TestAPausedProjectAgentStartsNoNewWork(t *testing.T) {
	o, path := taskOrg(t, "edit")
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) { return AgentTurnEnd{}, nil })

	var state api.ProjectAgentPause
	o.do(t, "abir", "GET", path+"/agent-pause", -1, nil, 200, &state)
	if state.Paused {
		t.Fatalf("a new project's agent reads paused: %+v", state)
	}
	paused, resumed := map[string]bool{"paused": true}, map[string]bool{"paused": false}
	o.do(t, "abir", "PUT", path+"/agent-pause", state.Rev, paused, 403, nil)
	o.do(t, "santosh", "PUT", path+"/agent-pause", state.Rev, paused, 200, &state)
	if !state.Paused || state.Pause == nil || state.Pause.By.ID != "santosh" {
		t.Fatalf("after pause: %+v", state)
	}

	var ws api.Workstream
	o.do(t, "santosh", "GET", path, -1, nil, 200, &ws)
	rules := ws.Rules
	rules.StartWithoutAskingUSD = 5
	o.do(t, "santosh", "PATCH", path, ws.Rev, api.WorkstreamPatch{Rules: &rules}, 200, &ws)
	var made api.WorkstreamOrder
	o.do(t, "santosh", "POST", path+"/orders", -1, api.WorkstreamOrderNew{When: "every 1h", Does: "Tidy the board.", BudgetPerRunUSD: 1}, 201, &made)
	// Running an order answers 202 with the task it made (a73cbd09af).
	var ran api.WorkstreamOrderRun
	o.do(t, "santosh", "POST", path+"/orders/"+made.ID+"/run", made.Rev, nil, 202, &ran)
	var run api.WorkstreamTask
	for _, task := range o.tasks(t, "santosh", path) {
		if task.ID == ran.Task {
			run = task
		}
	}
	if run.ID == "" || run.State != factory.TaskNeeds {
		t.Fatalf("a paused agent's order run started alone: %+v", run)
	}

	o.do(t, "santosh", "GET", path+"/agent-pause", -1, nil, 200, &state)
	rev := state.Rev
	state = api.ProjectAgentPause{} // a fresh value: a cleared pause is left out of the reply
	o.do(t, "santosh", "PUT", path+"/agent-pause", rev, resumed, 200, &state)
	if state.Paused || state.Pause != nil {
		t.Fatalf("after resume: %+v", state)
	}
}
