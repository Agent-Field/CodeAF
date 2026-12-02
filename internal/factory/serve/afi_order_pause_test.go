package serve

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// An Afi order whose author set "Pause after 2 runs" is switched off, and not
// run, once its two newest finished runs failed or were turned down as Not
// right; a skipped or finished run breaks the streak.
func TestAfiOrderPausesAfterFailedOrRejectedRunsInARow(t *testing.T) {
	o := newWSOrg(t)
	_, ws, _, _ := o.orgScene(t)
	created := make(chan string, 1)
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		args, _ := json.Marshal(map[string]any{"rev": ws.Rev, "name": "Review launch", "when": "every 1h", "does": "Review launch notes"})
		raw, err := turn.Door.(workDoor).Work(ctx, "ws_order_create", args)
		created <- raw
		return AgentTurnEnd{}, err
	})
	base := "/v1/workstreams/" + ws.ID
	o.do(t, "santosh", "PUT", base+"/agent/preferences", 0, api.AfiPreferencesSet{PauseAfterRuns: 2}, 200, nil)
	var prefs api.AfiPreferences
	o.do(t, "santosh", "GET", base+"/agent/preferences", -1, nil, 200, &prefs)
	if prefs.PauseAfterRuns != 2 {
		t.Fatalf("pause_after_runs was not kept: %+v", prefs)
	}
	o.do(t, "santosh", "PUT", base+"/agent/preferences", 1, api.AfiPreferencesSet{PauseAfterRuns: 101}, 422, nil)
	o.do(t, "santosh", "POST", base+"/agent/messages", -1, api.AgentMessageNew{Text: "Draft the order."}, 202, nil)
	o.settle()
	var order api.WorkstreamOrder
	if err := json.Unmarshal([]byte(<-created), &order); err != nil {
		t.Fatal(err)
	}
	o.do(t, "santosh", "PATCH", base+"/orders/"+order.ID, order.Rev, map[string]bool{"on": true}, 200, &order)

	run := func(n int64, state, reason string) factory.WorkstreamTask {
		return factory.WorkstreamTask{ID: "tk_run" + string(rune('0'+n)), WS: ws.ID, Title: "Review launch", State: state, StateReason: reason,
			DoneBy:   factory.TaskDoneBy{Kind: factory.TaskByAfi},
			CameFrom: factory.TaskCameFrom{Kind: factory.TaskByOrder, OrderID: order.ID, Run: n}}
	}
	if err := o.st.EditWorkstreamTasks(func(tw store.TaskWrite) error {
		for _, task := range []factory.WorkstreamTask{
			run(1, factory.TaskDone, ""), run(2, factory.TaskFailed, ""), run(3, factory.TaskStopped, orderSkipped),
		} {
			if err := tw.Put(task, 0); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if tasks, _ := o.st.WorkstreamTasks(ws.ID); afiOrderFailedStreak(tasks, order.ID) != 0 {
		t.Fatal("a skipped run did not break the streak")
	}
	if err := o.st.EditWorkstreamTasks(func(tw store.TaskWrite) error {
		if err := tw.Put(run(4, factory.TaskFailed, ""), 0); err != nil {
			return err
		}
		return tw.Put(run(5, factory.TaskStopped, orderNotRight), 0)
	}); err != nil {
		t.Fatal(err)
	}
	orders, _ := o.st.WorkstreamOrders(ws.ID)
	o.h.runOrder(orders[0], o.now.Add(3*time.Hour))
	orders, _ = o.st.WorkstreamOrders(ws.ID)
	if orders[0].On || orders[0].Runs != order.Runs {
		t.Fatalf("an order past its streak still ran: on=%v runs=%d (was %d)", orders[0].On, orders[0].Runs, order.Runs)
	}
}
