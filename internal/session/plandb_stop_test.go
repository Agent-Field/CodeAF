package session

import (
	"testing"
	"time"
)

// THE GRAPH'S STOP JOINS THE PLAN'S SPEND WRITES. A model call banked by a
// plan-driven worker writes its spend row from a goroutine the graph counts in
// planSpend. Nothing joined that count on the way out of a session, so the
// fixture's temporary home could be removed while the row was still being
// written, and the removal failed with "directory not empty" (#2814).
func TestGraphStopJoinsThePlanSpendWrites(t *testing.T) {
	g := &TaskGraph{}
	release := make(chan struct{})
	g.planSpend.Add(1)
	go func() {
		<-release
		g.planSpend.Done()
	}()

	stopped := make(chan struct{})
	go func() {
		g.stopAll(time.Minute)
		close(stopped)
	}()
	select {
	case <-stopped:
		t.Fatal("stopAll returned while a plan spend write was still pending")
	case <-time.After(200 * time.Millisecond):
	}
	close(release)
	select {
	case <-stopped:
	case <-time.After(10 * time.Second):
		t.Fatal("stopAll did not return after the plan spend write finished")
	}
}
