package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/automation"
)

func TestAppOrderRunsReportRecordedElapsed(t *testing.T) {
	backend, _, store := ordersBackend(t)
	now := time.Date(2026, 11, 30, 17, 0, 0, 0, time.UTC)
	store.SetClock(func() time.Time { return now })
	order := proposedOrder(t, store)
	run, err := store.QueueNow(order.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Start(run.ID); err != nil {
		t.Fatal(err)
	}
	now = now.Add(2500 * time.Millisecond)
	run.Outcome = automation.OutcomeDone
	if err := store.Finish(run); err != nil {
		t.Fatal(err)
	}
	if _, err := store.QueueAsking(order.ID); err != nil {
		t.Fatal(err)
	}
	wire := newActionWire(t, backend)
	raw, rpcErr := wire.call("orders.runs", map[string]string{"id": order.ID})
	if rpcErr != nil {
		t.Fatal(rpcErr)
	}
	var got struct {
		Runs []struct {
			ID      int64  `json:"id"`
			Elapsed *int64 `json:"elapsed_ms"`
		} `json:"runs"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Runs) != 2 || got.Runs[0].Elapsed != nil || got.Runs[1].ID != run.ID ||
		got.Runs[1].Elapsed == nil || *got.Runs[1].Elapsed != 2500 {
		t.Fatalf("unexpected order history: %s", raw)
	}
}
