package serve

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// At 100% (D2-P11): a project's monthly limit says what happens when it is
// reached. Stop new paid work stays the default; Ask the owner first pauses
// until someone who can change the project says Keep going, which lets paid
// work past the limit for the rest of that month; Keep going and tell me
// never stops, and the receipt says the limit was passed.
func TestProjectAtCapChoiceStopsAsksOrKeepsGoing(t *testing.T) {
	o, path := taskOrg(t, "edit")
	afi := factory.TaskDoneBy{Kind: factory.TaskByAfi}
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		if turn.Task == nil {
			return AgentTurnEnd{}, nil
		}
		if err := turn.CheckSpend(0.01); err != nil {
			<-ctx.Done()
			return AgentTurnEnd{}, ctx.Err()
		}
		_, err := turn.Door.(workDoor).Work(ctx, "ws_task_update", json.RawMessage(`{"task":"`+turn.Task.ID+`","state":"done","handoff":"Did it."}`))
		return AgentTurnEnd{}, err
	})
	var limit api.ScopeLimit
	o.do(t, "santosh", "GET", path+"/limits", -1, nil, 200, &limit)
	if limit.AtCapBehavior != factory.AtCapPause {
		t.Fatalf("default at 100%% = %q", limit.AtCapBehavior)
	}
	o.do(t, "santosh", "POST", path+"/spend", -1, map[string]any{"usd": 0.12}, 200, nil)
	set := func(behavior string, status int) {
		t.Helper()
		o.do(t, "santosh", "GET", path+"/limits", -1, nil, 200, &limit)
		body := map[string]any{"month": limit.Month, "limit_usd": 0.10, "at_cap_behavior": behavior}
		o.do(t, "santosh", "PUT", path+"/limits", limit.Rev, body, status, &limit)
	}
	set("shrug", 422)
	set(factory.AtCapPause, 200)
	canTalk := func() (bool, string) {
		var agent api.WorkstreamAgent
		o.do(t, "santosh", "GET", path+"/agent", -1, nil, 200, &agent)
		return agent.CanTalk, agent.Cannot
	}
	pausedAtCap := func(tk api.WorkstreamTask) api.WorkstreamTask {
		t.Helper()
		var got api.WorkstreamTask
		waitFor(t, func() bool { got = o.one(t, path, tk.ID); return got.State == factory.TaskNeeds && got.Ask != nil })
		if got.Ask.Title != "Project monthly spending limit · keep going?" {
			t.Fatalf("paused with %+v", got.Ask)
		}
		return got
	}
	keepGoing := func(tk api.WorkstreamTask) {
		t.Helper()
		o.do(t, "santosh", "POST", path+"/tasks/"+tk.ID+"/answer", -1, map[string]any{"ask": tk.Ask.ID, "option": limitKeepGoing}, 200, nil)
	}

	// Stop new paid work: Keep going only checks the limit again.
	stopped := o.task(t, "santosh", path, api.TaskCreate{Title: "Stopped", DoneBy: afi})
	o.do(t, "santosh", "PATCH", path+"/tasks/"+stopped.ID, stopped.Rev, map[string]any{"state": "running"}, 200, nil)
	paused := pausedAtCap(stopped)
	// The paused run ends after its task says so; let it finish before the
	// clock moves, since its run record reads the clock as it closes.
	o.settle()
	o.now = o.now.Add(time.Second)
	keepGoing(paused)
	waitFor(t, func() bool {
		got := o.one(t, path, stopped.ID)
		return got.State == factory.TaskNeeds && got.Ask.ID != paused.Ask.ID
	})

	// Keep going and tell me: never stops; the receipt says it is past.
	set(factory.AtCapContinue, 200)
	if ok, _ := canTalk(); !ok || !limit.AtLimit || limit.AtCapBehavior != factory.AtCapContinue {
		t.Fatalf("keep-going mode = %+v", limit)
	}

	// Ask the owner first: refused until the owner says Keep going.
	set(factory.AtCapAsk, 200)
	if limit.AtCapBehavior != factory.AtCapAsk {
		t.Fatalf("saved at 100%% = %q", limit.AtCapBehavior)
	}
	if ok, cannot := canTalk(); ok || cannot != errProjectMonthlyCapAsk.Error() {
		t.Fatalf("ask mode talks: %v %q", ok, cannot)
	}
	asked := o.task(t, "santosh", path, api.TaskCreate{Title: "Asked", DoneBy: afi})
	o.do(t, "santosh", "PATCH", path+"/tasks/"+asked.ID, asked.Rev, map[string]any{"state": "running"}, 200, nil)
	keepGoing(pausedAtCap(asked))
	waitFor(t, func() bool { return o.one(t, path, asked.ID).State == factory.TaskDone })
	if ok, _ := canTalk(); !ok {
		t.Fatal("the owner's Keep going did not let this month's paid work go on")
	}
	o.do(t, "santosh", "GET", path+"/limits", -1, nil, 200, &limit)
	if !limit.PastLimitApproved {
		t.Fatalf("receipt does not say the owner let it go on: %+v", limit)
	}

	// Next month asks again; the owner may say Keep going from the limit
	// itself, for a chat or a job that has no task to ask on.
	reset, err := time.Parse(time.RFC3339, limit.ResetAt)
	if err != nil {
		t.Fatal(err)
	}
	o.now = reset
	o.do(t, "santosh", "POST", path+"/spend", -1, map[string]any{"usd": 0.12}, 200, nil)
	if ok, _ := canTalk(); ok {
		t.Fatal("last month's Keep going carried into this month")
	}
	o.do(t, "santosh", "GET", path+"/limits", -1, nil, 200, &limit)
	approve := map[string]any{"month": limit.Month, "limit_usd": 0.10, "approve_past_limit": true}
	o.do(t, "abir", "PUT", path+"/limits", limit.Rev, approve, 200, &limit)
	if ok, _ := canTalk(); !ok || !limit.PastLimitApproved {
		t.Fatalf("the owner's Keep going on the limit = %+v", limit)
	}

}
