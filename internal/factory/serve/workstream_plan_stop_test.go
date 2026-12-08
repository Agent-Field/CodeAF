package serve

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/record"
)

// heldRunner serves the organization's agents with runs that wait until the
// test lets their task finish (done) or the run is stopped.
func heldRunner(o *wsOrg, t *testing.T) (finish func(title string)) {
	t.Helper()
	var mu sync.Mutex
	gates := map[string]chan struct{}{}
	gate := func(title string) chan struct{} {
		mu.Lock()
		defer mu.Unlock()
		if gates[title] == nil {
			gates[title] = make(chan struct{})
		}
		return gates[title]
	}
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		if turn.Progress != nil {
			turn.Progress(0.25, 3)
		}
		if turn.Step != nil {
			turn.Step(api.AgentEntryStep, "read the workstream", "", false)
		}
		select {
		case <-gate(turn.Task.Title):
		case <-ctx.Done():
			return AgentTurnEnd{USD: 0.25}, ctx.Err()
		}
		_, err := turn.Door.(workDoor).Work(ctx, "ws_task_update", json.RawMessage(`{"task":"`+turn.Task.ID+`","state":"done","handoff":"Did the task."}`))
		return AgentTurnEnd{USD: 0.62}, err
	})
	return func(title string) { close(gate(title)) }
}

// planOf makes a plan (a batch group) of Afi tasks in path, each waiting on
// the one before it.
func planOf(o *wsOrg, t *testing.T, path string, titles ...string) []api.WorkstreamTask {
	t.Helper()
	afi := factory.TaskDoneBy{Kind: factory.TaskByAfi}
	g := &factory.TaskGroup{Name: "Launch", Kind: "batch"}
	var out []api.WorkstreamTask
	for i, title := range titles {
		c := api.TaskCreate{Title: title, DoneBy: afi, Group: g}
		if i > 0 {
			c.WaitingOn = []string{out[i-1].ID}
		}
		made := o.task(t, "santosh", path, c)
		g = made.Group
		out = append(out, made)
	}
	return out
}

// STOP THE PLAN IS ONE WRITE (E2). The running task stops, its run ends, and
// the rest of the plan stays up next and waits for the plan's Start: a task
// the stopped work releases later does not start by itself. A second stop
// changes nothing. Starting the plan again lifts the hold.
func TestStoppingAPlanStopsItsRunningTaskAndHoldsTheRest(t *testing.T) {
	o, path := taskOrg(t, "edit")
	finish := heldRunner(o, t)
	plan := planOf(o, t, path, "Outline", "Draft", "Publish")
	group := plan[0].Group.ID

	o.do(t, "santosh", "POST", path+"/tasks/start_all", -1, api.TasksStartAll{Group: group}, 200, nil)
	if got := o.one(t, path, plan[0].ID); got.State != factory.TaskRunning {
		t.Fatalf("Outline is %q after Start all", got.State)
	}

	// abir edits but neither owns the tasks nor looks after the workstream.
	o.do(t, "abir", "POST", path+"/tasks/stop_plan", -1, api.TasksStopPlan{Group: group}, 403, nil)

	var stopped api.PlanStop
	o.do(t, "santosh", "POST", path+"/tasks/stop_plan", -1, api.TasksStopPlan{Group: group}, 200, &stopped)
	if len(stopped.Stopped) != 1 || stopped.Stopped[0].ID != plan[0].ID || stopped.Stopped[0].State != factory.TaskStopped {
		t.Fatalf("stopped %+v", stopped.Stopped)
	}
	if !slices.Equal(stopped.Held, []string{plan[1].ID, plan[2].ID}) || stopped.StoppedBy.ID != "santosh" || stopped.At == "" {
		t.Fatalf("held %v by %+v at %q", stopped.Held, stopped.StoppedBy, stopped.At)
	}
	o.settle()
	if o.h.taskTurnRunning(path[len("/v1/workstreams/"):], plan[0].ID) {
		t.Fatal("the stopped task's run is still going")
	}
	for _, id := range []string{plan[1].ID, plan[2].ID} {
		got := o.one(t, path, id)
		if got.State != factory.TaskUpNext || got.PlanStopped == nil || got.PlanStopped.By.ID != "santosh" {
			t.Fatalf("a held task reads %q, plan_stopped %+v", got.State, got.PlanStopped)
		}
		if got.StartsWhenReady == nil || *got.StartsWhenReady {
			t.Fatalf("a held task says it starts by itself: %v", got.StartsWhenReady)
		}
	}

	// Idempotent: nothing more stops, and the thread gains no second line.
	before := len(o.thread(t, path, plan[0].ID))
	var again api.PlanStop
	o.do(t, "santosh", "POST", path+"/tasks/stop_plan", -1, api.TasksStopPlan{Group: group}, 200, &again)
	if len(again.Stopped) != 0 || len(again.Held) != 2 || again.At != stopped.At {
		t.Fatalf("a second stop answered %+v", again)
	}
	if after := len(o.thread(t, path, plan[0].ID)); after != before {
		t.Fatalf("a second stop wrote %d thread lines", after-before)
	}

	// The stopped work finished by hand releases Draft, which stays held.
	cur := o.one(t, path, plan[0].ID)
	o.do(t, "santosh", "PATCH", path+"/tasks/"+plan[0].ID, cur.Rev, map[string]any{"state": "done"}, 200, nil)
	o.settle()
	if got := o.one(t, path, plan[1].ID); got.State != factory.TaskUpNext {
		t.Fatalf("a held task started by itself: %q", got.State)
	}

	// Starting the plan again lifts the hold and starts what is ready.
	o.do(t, "santosh", "POST", path+"/tasks/start_all", -1, api.TasksStartAll{Group: group}, 200, nil)
	if got := o.one(t, path, plan[1].ID); got.State != factory.TaskRunning || got.PlanStopped != nil {
		t.Fatalf("after the plan's Start Draft is %q, plan_stopped %+v", got.State, got.PlanStopped)
	}
	finish("Publish")
	finish("Draft")
	o.settle()
	if got := o.one(t, path, plan[2].ID); got.State != factory.TaskDone {
		t.Fatalf("once the plan was started again, Publish is %q, want started by itself and done", got.State)
	}

	events, err := o.h.config.Record.Since(context.Background(), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(events, func(e record.Event) bool { return e.Verb == "stopped plan" && e.Detail == group }) {
		t.Fatal("the plan's stop is not on the organization's record")
	}
	if n := countVerb(events, "stopped plan"); n != 1 {
		t.Fatalf("the record has %d plan stops, want the one that changed something", n)
	}
}

func (o *wsOrg) thread(t *testing.T, path, id string) []api.WorkstreamTaskEvent {
	t.Helper()
	var out api.WorkstreamTaskEvents
	o.do(t, "santosh", "GET", path+"/tasks/"+id+"/events", -1, nil, 200, &out)
	return out.Events
}

func countVerb(events []record.Event, verb string) int {
	n := 0
	for _, e := range events {
		if e.Verb == verb {
			n++
		}
	}
	return n
}

// A START THAT STARTS NOTHING LEAVES THE PLAN STOPPED. With no way to run
// agents, the plan's Start is refused, and the stop a person made stands.
func TestARefusedPlanStartKeepsThePlanStopped(t *testing.T) {
	o, path := taskOrg(t, "edit")
	plan := planOf(o, t, path, "Outline", "Draft")
	group := plan[0].Group.ID
	o.do(t, "santosh", "POST", path+"/tasks/stop_plan", -1, api.TasksStopPlan{Group: group}, 200, nil)
	o.do(t, "santosh", "POST", path+"/tasks/start_all", -1, api.TasksStartAll{Group: group}, 409, nil)
	if got := o.one(t, path, plan[1].ID); got.PlanStopped == nil || got.PlanStopped.By.ID != "santosh" {
		t.Fatalf("a refused Start lifted the stop: %+v", got.PlanStopped)
	}
}
