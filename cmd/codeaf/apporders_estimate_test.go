package main

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/automation"
)

// AN ORDER'S QUOTE READS THE WORKSTREAM'S OWN PAST RUNS: what finished orders
// there cost, never another workstream's.
func TestAnOrderQuoteReadsOnlyItsWorkstreamsPastRuns(t *testing.T) {
	_, _, store := ordersBackend(t)
	mine, err := store.Create(automation.Automation{Title: "mine", Schedule: automation.Schedule{Every: "1h", Zone: "UTC"},
		Action: automation.Action{Do: "x"}, Workspace: t.TempDir(), Workstream: "ws_a", Status: automation.StatusActive})
	if err != nil {
		t.Fatal(err)
	}
	other, err := store.Create(automation.Automation{Title: "other", Schedule: automation.Schedule{Every: "1h", Zone: "UTC"},
		Action: automation.Action{Do: "x"}, Workspace: t.TempDir(), Workstream: "ws_b", Status: automation.StatusActive})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		id  string
		usd float64
	}{{mine.ID, 0.25}, {mine.ID, 0.75}, {other.ID, 9}} {
		run, err := store.QueueNow(c.id)
		if err != nil {
			t.Fatal(err)
		}
		run.Phase, run.Outcome, run.USD, run.Finished = automation.PhaseOver, automation.OutcomeDone, c.usd, time.Now()
		if err := store.Finish(run); err != nil {
			t.Fatal(err)
		}
	}
	got := orderPastRunUSD(store, "ws_a")
	if len(got) != 2 || got[0]+got[1] != 1 {
		t.Fatalf("past runs of ws_a = %v", got)
	}
	if n := orderRunsWithin(automation.Schedule{Every: "1d", Zone: "UTC"}, time.Now(), 7*24*time.Hour); n != 7 {
		t.Fatalf("a daily order runs %d times a week", n)
	}
}
