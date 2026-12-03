package serve

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// RUNNING AN ORDER NOW COUNTS THE RUN AND LEAVES ITS SCHEDULE: the next
// scheduled run is where it was. (The route refuses an order without a
// budget per run; that budget bounds the run before it starts.)
func TestRunningAnOrderNowLeavesItsSchedule(t *testing.T) {
	o := factory.WorkstreamOrder{ID: "or_1", WS: "ws", On: true, Next: "2026-12-07T09:00:00Z", Runs: 2, Rev: 5, BudgetPerRunUSD: 0.5}
	ran := o.RanNow(time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC))
	if ran.Runs != 3 || ran.Next != o.Next || ran.Rev != 6 {
		t.Fatalf("ran = %+v", ran)
	}
}
