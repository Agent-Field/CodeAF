package serve

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// AN ORGANIZATION'S STANDING ORDER IS KEPT AND RUN BY ITS SERVER (E4 F0, F6).
// santosh looks after Pantry and adds an hourly order; abir, who only edits
// it, sees the order but may not add or switch one. When it comes due, the
// server makes the run ONE task owned by the owner of incoming work (abir),
// asking "Run … now?"; abir's Go starts the workstream's agent ON THE SERVER
// in the task's own seat, as abir, and Stop ends it. Skip this one stops the
// next run's task with why, and nothing runs.
func TestAnOrganizationsOrderIsKeptAndRunByItsServer(t *testing.T) {
	o, path := taskOrg(t, "edit")
	body := api.WorkstreamOrderNew{When: "every 1h", Zone: "UTC", Does: "Check Pantry for tasks due today or late, and write a three-line note."}

	// A server that cannot run Afi keeps no order that runs: a default (on) order is refused and turns on later.
	var list api.WorkstreamOrders
	o.do(t, "santosh", "GET", path+"/orders", -1, nil, 200, &list)
	if list.Runs || len(list.Orders) != 0 {
		t.Fatalf("a server with no runner lists %+v", list)
	}
	o.do(t, "santosh", "POST", path+"/orders", -1, body, 409, nil)

	// A draft spends nothing, so it is kept even here (t-jy5l); switching it on is what still needs the key.
	draftOff := false
	var draft api.WorkstreamOrder
	o.do(t, "santosh", "POST", path+"/orders", -1, api.WorkstreamOrderNew{When: "every 1h", Zone: "UTC", Does: "Summarise the day.", On: &draftOff}, 201, &draft)
	if draft.On || draft.Next != "" {
		t.Fatalf("a server with no runner kept an order that runs: %+v", draft)
	}
	o.do(t, "santosh", "GET", path+"/orders", -1, nil, 200, &list)
	if list.Runs || len(list.Orders) != 1 || list.Orders[0].ID != draft.ID {
		t.Fatalf("the draft is not listed where no run can happen: %+v", list)
	}
	on := true
	o.do(t, "santosh", "PATCH", path+"/orders/"+draft.ID, draft.Rev, api.WorkstreamOrderPatch{On: &on}, 409, nil)
	o.do(t, "santosh", "DELETE", path+"/orders/"+draft.ID, -1, nil, 204, nil)

	var mu sync.Mutex
	var turns []AgentTurn
	release := make(chan struct{})
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		mu.Lock()
		turns = append(turns, turn)
		mu.Unlock()
		select {
		case <-release:
		case <-ctx.Done():
		}
		return AgentTurnEnd{}, nil
	})
	defer close(release)

	var ws api.Workstream
	o.do(t, "santosh", "GET", path, -1, nil, 200, &ws)
	rules := ws.Rules
	rules.DefaultOwner = factory.RulesOwner{Kind: "person", ID: "abir", Name: "abir"}
	o.do(t, "santosh", "PATCH", path, ws.Rev, api.WorkstreamPatch{Rules: &rules}, 200, nil)

	// Only the person who looks after it adds one; everyone who sees it sees it.
	o.do(t, "abir", "POST", path+"/orders", -1, body, 403, nil)
	var made api.WorkstreamOrder
	o.do(t, "santosh", "POST", path+"/orders", -1, body, 201, &made)
	if !made.On || made.Next == "" || made.When == "" || made.CreatedBy.ID != "santosh" || made.Title == "" {
		t.Fatalf("the new order = %+v", made)
	}
	o.do(t, "abir", "GET", path+"/orders", -1, nil, 200, &list)
	if !list.Runs || len(list.Orders) != 1 || list.Orders[0].ID != made.ID {
		t.Fatalf("abir sees %+v", list)
	}
	off := false
	o.do(t, "abir", "PATCH", path+"/orders/"+made.ID, made.Rev, api.WorkstreamOrderPatch{On: &off}, 403, nil)

	// It comes due: one task, asking its owner first, and nothing runs yet.
	o.h.runDueOrders(time.Now().Add(2 * time.Hour))
	tasks := o.tasks(t, "abir", path)
	if len(tasks) != 1 {
		t.Fatalf("one run made %d tasks", len(tasks))
	}
	run := tasks[0]
	if run.State != factory.TaskNeeds || run.Ask == nil || run.Ask.ID != "order:1" || run.Owner.ID != "abir" ||
		run.CameFrom.Kind != factory.TaskByOrder || run.CameFrom.OrderID != made.ID || run.DoneBy.Kind != factory.TaskByAfi ||
		run.Group == nil || run.Group.Kind != factory.TaskByOrder {
		t.Fatalf("the run's task = %+v", run)
	}
	if len(turns) != 0 {
		t.Fatal("a run that asks first started before anyone said go")
	}
	// The same slot is not taken twice.
	o.h.runDueOrders(time.Now().Add(2 * time.Hour))
	if n := len(o.tasks(t, "abir", path)); n != 1 {
		t.Fatalf("a second look made %d tasks", n)
	}

	// abir says Go: the workstream's agent runs on the server, in the task's seat, as abir.
	o.do(t, "santosh", "POST", path+"/tasks/"+run.ID+"/answer", -1, api.TaskAnswer{Option: "go"}, 403, nil)
	o.do(t, "abir", "POST", path+"/tasks/"+run.ID+"/answer", -1, api.TaskAnswer{Option: "go"}, 200, nil)
	waitFor(t, func() bool { mu.Lock(); defer mu.Unlock(); return len(turns) == 1 })
	mu.Lock()
	turn := turns[0]
	mu.Unlock()
	if turn.Task == nil || turn.Task.ID != run.ID || turn.Asker != "abir" || !strings.Contains(turn.Text, "three-line note") {
		t.Fatalf("the run = %+v", turn)
	}
	if !o.h.taskTurnRunning(ws.ID, run.ID) {
		t.Fatal("the run is not going on the server")
	}
	// Stop on the task ends it.
	var cur api.WorkstreamTask
	o.do(t, "abir", "GET", path+"/tasks/"+run.ID, -1, nil, 200, &cur)
	stopped := factory.TaskStopped
	o.do(t, "abir", "PATCH", path+"/tasks/"+run.ID, cur.Rev, map[string]any{"state": stopped}, 200, nil)
	waitFor(t, func() bool { return !o.h.taskTurnRunning(ws.ID, run.ID) })

	// The next slot: Skip this one stops its task with why, and runs nothing.
	o.h.runDueOrders(time.Now().Add(4 * time.Hour))
	var next api.WorkstreamTask
	for _, x := range o.tasks(t, "abir", path) {
		if x.CameFrom.Run == 2 {
			next = x
		}
	}
	if next.Ask == nil || next.Ask.ID != "order:2" {
		t.Fatalf("the second run's task = %+v", next)
	}
	var skipped api.WorkstreamTask
	o.do(t, "abir", "POST", path+"/tasks/"+next.ID+"/answer", -1, api.TaskAnswer{Option: "skip"}, 200, &skipped)
	if skipped.State != factory.TaskStopped || skipped.StateReason == "" {
		t.Fatalf("a skipped run's task = %+v", skipped)
	}
	mu.Lock()
	n := len(turns)
	mu.Unlock()
	if n != 1 {
		t.Fatalf("a skipped run ran: %d runs", n)
	}

	// Switched off, nothing comes due; removed, nobody sees it.
	o.do(t, "santosh", "GET", path+"/orders", -1, nil, 200, &list)
	o.do(t, "santosh", "PATCH", path+"/orders/"+made.ID, list.Orders[0].Rev, api.WorkstreamOrderPatch{On: &off}, 200, nil)
	o.h.runDueOrders(time.Now().Add(48 * time.Hour))
	if got := len(o.tasks(t, "abir", path)); got != 2 {
		t.Fatalf("an order switched off ran: %d tasks", got)
	}
	o.do(t, "santosh", "DELETE", path+"/orders/"+made.ID, -1, nil, 204, nil)
	o.do(t, "abir", "GET", path+"/orders", -1, nil, 200, &list)
	if len(list.Orders) != 0 {
		t.Fatalf("a removed order is still listed: %+v", list)
	}
}

// A RUN "START WITHOUT ASKING" COVERS STARTS ALONE: an order whose run may
// spend at most $1 in a workstream that lets agents start up to $2 runs on the
// server as soon as it comes due, with no question asked.
func TestAnOrdersRunStartsAloneWithinStartWithoutAsking(t *testing.T) {
	o, path := taskOrg(t, "edit")
	started := make(chan AgentTurn, 1)
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		started <- turn
		<-ctx.Done()
		return AgentTurnEnd{}, nil
	})
	var ws api.Workstream
	o.do(t, "santosh", "GET", path, -1, nil, 200, &ws)
	rules := ws.Rules
	rules.StartWithoutAskingUSD = 2
	o.do(t, "santosh", "PATCH", path, ws.Rev, api.WorkstreamPatch{Rules: &rules}, 200, nil)
	o.do(t, "santosh", "POST", path+"/orders", -1, api.WorkstreamOrderNew{When: "every 0 9 * * 1", Does: "Draft This week in Pantry.", BudgetPerRunUSD: 1}, 201, nil)

	o.h.runDueOrders(time.Now().Add(8 * 24 * time.Hour))
	select {
	case turn := <-started:
		if turn.Task == nil || turn.Asker != "santosh" {
			t.Fatalf("the run = %+v", turn)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a run Start without asking covers did not start")
	}
	tasks := o.tasks(t, "santosh", path)
	if len(tasks) != 1 || tasks[0].State != factory.TaskRunning || tasks[0].Ask != nil {
		t.Fatalf("the run's task = %+v", tasks)
	}
	o.h.stopTaskTurn(ws.ID, tasks[0].ID)
}

// AN AUTOMATION'S RUN IS NOT REVIEWED (review of PR 3170): in a project of
// more than one person, Afi's done on a run an order made stands, as the
// person who set the automation up already said what each run does; every
// scheduled run used to wait on an Accept.
func TestAnOrdersRunIsDoneWithoutAReview(t *testing.T) {
	o, path := taskOrg(t, "edit")
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		<-ctx.Done()
		return AgentTurnEnd{}, nil
	})
	var ws api.Workstream
	o.do(t, "santosh", "GET", path, -1, nil, 200, &ws)
	rules := ws.Rules
	rules.StartWithoutAskingUSD = 2
	o.do(t, "santosh", "PATCH", path, ws.Rev, api.WorkstreamPatch{Rules: &rules}, 200, nil)
	o.do(t, "santosh", "POST", path+"/orders", -1, api.WorkstreamOrderNew{When: "every 0 9 * * 1", Does: "Draft This week in Pantry.", BudgetPerRunUSD: 1}, 201, nil)
	o.h.runDueOrders(time.Now().Add(8 * 24 * time.Hour))
	tasks := o.tasks(t, "santosh", path)
	if len(tasks) != 1 || tasks[0].CameFrom.Kind != factory.TaskByOrder {
		t.Fatalf("the run's task = %+v", tasks)
	}
	run := tasks[0]
	defer o.h.stopTaskTurn(ws.ID, run.ID)
	door := &agentDoor{h: o.h, id: ws.ID, asker: "santosh", runTask: run.ID}
	agentWork(t, door, "ws_task_update", `{"task":"`+run.ID+`","state":"done","handoff":"This week is drafted."}`)
	if got := taskIn(t, o, path, run.ID); got.State != factory.TaskDone || got.Ask != nil {
		t.Fatalf("Afi's done on an automation's run is %s with %+v", got.State, got.Ask)
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("waited too long")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestArchivePreviewNamesAgentAndEnabledOrdersWithoutStoppingThem(t *testing.T) {
	o, path := taskOrg(t, "edit")
	o.serverMode(t, func(context.Context, AgentTurn) (AgentTurnEnd, error) { return AgentTurnEnd{}, nil })
	var ws api.Workstream
	o.do(t, "santosh", "GET", path, -1, nil, 200, &ws)
	var on, off api.WorkstreamOrder
	o.do(t, "santosh", "POST", path+"/orders", -1, api.WorkstreamOrderNew{
		When: "every 1h", Zone: "UTC", Does: "Review the project.", Title: "Review",
	}, 201, &on)
	o.do(t, "santosh", "POST", path+"/orders", -1, api.WorkstreamOrderNew{
		When: "every 1h", Zone: "UTC", Does: "Summarize the project.", Title: "Summary",
	}, 201, &off)
	disabled := false
	o.do(t, "santosh", "PATCH", path+"/orders/"+off.ID, off.Rev, api.WorkstreamOrderPatch{On: &disabled}, 200, nil)
	var preview struct {
		Stops struct {
			Agent  *struct{ ID, Runner string }
			Orders []struct{ ID, Title string }
		}
	}
	o.do(t, "santosh", "GET", path+"/archive/keep", -1, nil, 200, &preview)
	if preview.Stops.Agent == nil || preview.Stops.Agent.ID != ws.ID || preview.Stops.Agent.Runner != factory.AgentRunnerServer ||
		len(preview.Stops.Orders) != 1 || preview.Stops.Orders[0].ID != on.ID || preview.Stops.Orders[0].Title != on.Title {
		t.Fatalf("archive preview = %+v", preview)
	}
	var read api.Workstream
	o.do(t, "santosh", "GET", path, -1, nil, 200, &read)
	var orders api.WorkstreamOrders
	o.do(t, "santosh", "GET", path+"/orders", -1, nil, 200, &orders)
	if read.ArchivedAt != "" || read.Rev != ws.Rev || len(orders.Orders) != 2 || !orders.Orders[0].On {
		t.Fatalf("preview wrote: archived %q, rev %d, orders %+v", read.ArchivedAt, read.Rev, orders)
	}
}

func TestOrganizationOrderTrustOverrideKeepsSpendAndOwnerChecks(t *testing.T) {
	o, path := taskOrg(t, "edit")
	o.serverMode(t, func(context.Context, AgentTurn) (AgentTurnEnd, error) {
		return AgentTurnEnd{}, nil
	})
	var made api.WorkstreamOrder
	o.do(t, "santosh", "POST", path+"/orders", -1,
		api.WorkstreamOrderNew{When: "every 1h", Does: "Read the task list.", BudgetPerRunUSD: 1}, 201, &made)
	orderPath := path + "/orders/" + made.ID
	change := map[string]string{"trust": "trusted"}
	o.do(t, "abir", "PATCH", orderPath, made.Rev, change, 403, nil)
	o.do(t, "santosh", "PATCH", orderPath, made.Rev, map[string]string{"trust": "unrecognized"}, 422, nil)

	var changed struct {
		TrustOverride string `json:"trust_override"`
		Trust         string `json:"trust"`
		Rev           int    `json:"rev"`
	}
	o.do(t, "santosh", "PATCH", orderPath, made.Rev, change, 200, &changed)
	if changed.TrustOverride != "trusted" || changed.Trust != "asks_first" || changed.Rev != made.Rev+1 {
		t.Fatalf("changed order = %+v", changed)
	}
	o.do(t, "santosh", "PATCH", orderPath, made.Rev, change, 412, nil)
	o.do(t, "santosh", "PATCH", orderPath, changed.Rev, change, 200, nil)

	var audit struct {
		Events []struct {
			Kind          string
			OrderID       string `json:"order_id"`
			Actor         string
			At            string
			PreviousTrust string `json:"previous_trust"`
			NewTrust      string `json:"new_trust"`
		}
	}
	o.do(t, "abir", "GET", orderPath+"/events", -1, nil, 200, &audit)
	if len(audit.Events) != 1 {
		t.Fatalf("audit = %+v", audit)
	}
	event := audit.Events[0]
	if event.Kind != "trust_changed" || event.OrderID != made.ID || event.Actor != "santosh" ||
		event.At == "" || event.PreviousTrust != "asks_first" || event.NewTrust != "trusted" {
		t.Fatalf("event = %+v", event)
	}
	o.h.runDueOrders(time.Now().Add(2 * time.Hour))
	tasks := o.tasks(t, "abir", path)
	if len(tasks) != 1 || tasks[0].State != factory.TaskNeeds || tasks[0].Ask == nil || tasks[0].Owner.ID == "" {
		t.Fatalf("trusted order outside spend policy made %+v", tasks)
	}

	var ws api.Workstream
	o.do(t, "santosh", "GET", path, -1, nil, 200, &ws)
	rules := ws.Rules
	rules.StartWithoutAskingUSD = 2
	o.do(t, "santosh", "PATCH", path, ws.Rev, api.WorkstreamPatch{Rules: &rules}, 200, nil)

	var list api.WorkstreamOrders
	o.do(t, "abir", "GET", path+"/orders", -1, nil, 200, &list)
	if !list.TrustOverrides || len(list.Orders) != 1 || list.Orders[0].Trust != factory.OrderTrustTrusted {
		t.Fatalf("listed orders = %+v", list)
	}
	o.do(t, "santosh", "PATCH", orderPath, list.Orders[0].Rev, map[string]string{"trust": "asks_first"}, 200, &changed)
	if changed.Trust != "asks_first" {
		t.Fatalf("changed order = %+v", changed)
	}
	o.h.runDueOrders(time.Now().Add(4 * time.Hour))
	tasks = o.tasks(t, "abir", path)
	if len(tasks) != 2 {
		t.Fatalf("expected two order tasks, got %+v", tasks)
	}
	for _, task := range tasks {
		if task.State != factory.TaskNeeds || task.Ask == nil || task.Owner.ID == "" {
			t.Fatalf("override should leave each run with its task owner: %+v", task)
		}
	}
}
