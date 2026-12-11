package main

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/automation"
)

func TestAppOrderFeedbackTargetsAFinishedRun(t *testing.T) {
	backend, _, store := ordersBackend(t)
	a := proposedOrder(t, store)
	if _, err := store.Ratify(a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetTrust(a.ID, automation.TrustTrusted); err != nil {
		t.Fatal(err)
	}
	first, err := store.QueueNow(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	first.Outcome, first.Line = automation.OutcomeDone, "Drafted the update"
	if err := store.Finish(first); err != nil {
		t.Fatal(err)
	}
	// A run is keyed by its order, due millisecond and reason, so the second Run now must come at a later
	// millisecond than the first; on a fast machine both can land in the same one.
	for start := time.Now().UnixMilli(); time.Now().UnixMilli() == start; {
		time.Sleep(time.Millisecond)
	}
	later, err := store.QueueNow(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	later.Outcome, later.Line = automation.OutcomeQuiet, "Nothing new"
	if err := store.Finish(later); err != nil {
		t.Fatal(err)
	}
	latest, err := store.QueueAsking(a.ID)
	if err != nil {
		t.Fatal(err)
	}

	wire := newActionWire(t, backend)
	if !slices.Contains(wire.hello, appwire.FeatureOrderRunFeedback) {
		t.Fatalf("hello omits %s", appwire.FeatureOrderRunFeedback)
	}
	edits := func(run int64) map[string]any {
		return map[string]any{"id": a.ID, "edits": map[string]any{"run": run, "trust": "asks_first"}}
	}
	if _, err := wire.call("orders.change", edits(latest.ID)); err == nil {
		t.Fatal("feedback accepted a run still waiting for an answer")
	}
	raw, rpcErr := wire.call("orders.change", edits(first.ID))
	if rpcErr != nil {
		t.Fatal(rpcErr)
	}
	var reply appwire.OrderResult
	if err := json.Unmarshal(raw, &reply); err != nil {
		t.Fatal(err)
	}
	o := reply.Order
	if o.Trust != appwire.TrustAsksFirst || o.ApprovedRuns != 0 || o.Asking == nil || o.Asking.ID != latest.ID ||
		o.LastRun == nil || o.LastRun.ID != later.ID || o.LastRun.Outcome != "quiet" {
		t.Fatalf("after feedback: %+v", o)
	}
	raw, rpcErr = wire.call("orders.runs", map[string]string{"id": a.ID})
	if rpcErr != nil {
		t.Fatal(rpcErr)
	}
	var history appwire.RunsResult
	if err := json.Unmarshal(raw, &history); err != nil {
		t.Fatal(err)
	}
	for _, run := range history.Runs {
		if run.ID == first.ID && run.Outcome == "done" && run.Line == "Drafted the update" {
			return
		}
	}
	t.Fatalf("the selected earlier run changed: %+v", history.Runs)
}

func TestAppOrdersRecordCreatorWithoutAttributingLegacyOrders(t *testing.T) {
	backend, _, store := ordersBackend(t)
	legacy := proposedOrder(t, store)
	wire := newActionWire(t, backend)
	if !slices.Contains(wire.hello, appwire.FeatureOrderCreator) {
		t.Fatalf("hello omits %s", appwire.FeatureOrderCreator)
	}
	raw, rpcErr := wire.call("orders.create", map[string]any{
		"when": "every 1h", "does": "Draft a summary", "workstream": "ws_pantry",
		"created_by": map[string]string{"id": "someone-else", "name": "Someone else"},
	})
	if rpcErr != nil {
		t.Fatal(rpcErr)
	}
	var made appwire.OrderResult
	if err := json.Unmarshal(raw, &made); err != nil {
		t.Fatal(err)
	}
	raw, rpcErr = wire.call("orders.list", nil)
	if rpcErr != nil {
		t.Fatal(rpcErr)
	}
	var list appwire.OrdersResult
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Orders) != 2 {
		t.Fatalf("orders = %+v", list.Orders)
	}
	for _, o := range list.Orders {
		switch o.ID {
		case legacy.ID:
			if o.CreatedBy != nil {
				t.Fatalf("legacy creator = %+v", o.CreatedBy)
			}
		case made.Order.ID:
			if o.CreatedBy == nil || o.CreatedBy.ID != "you" || o.CreatedBy.Name != "You" ||
				made.Order.CreatedBy == nil || *made.Order.CreatedBy != *o.CreatedBy {
				t.Fatalf("create creator = %+v; list creator = %+v", made.Order.CreatedBy, o.CreatedBy)
			}
		default:
			t.Fatalf("unrecognized order %s", o.ID)
		}
	}
}
