package intake_test

import (
	"context"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/intake"
)

// A SCHEDULED START IS A PERSON'S START MADE IN ADVANCE: the pass leaves the
// job in Backlog until its time, then starts it once, as theirs, and the
// schedule is spent. A job someone else has taken since is not started on
// the setter's word: its schedule is dropped instead.
func TestAScheduledStartStartsTheJobWhenDueAndOnlyThen(t *testing.T) {
	f := newGoAheadFloor(t)
	at := f.now.Add(time.Hour)
	mine := f.job(func(it *factory.Item) {
		it.ScheduledStart = &factory.ScheduledStart{At: at, Label: "weekly tidy", By: "alice", SetAt: f.now}
	})
	taken := f.job(func(it *factory.Item) {
		it.ScheduledStart = &factory.ScheduledStart{At: at, By: "alice", SetAt: f.now}
		it.Assignee = "bob"
	})
	ctx := context.Background()
	if err := f.in.GoAheads(ctx); err != nil || len(f.started) != 0 {
		t.Fatalf("started before its time: %v %v", f.started, err)
	}
	f.now = at
	if err := f.in.GoAheads(ctx); err != nil {
		t.Fatal(err)
	}
	if len(f.started) != 1 || f.started[0] != mine {
		t.Fatalf("started %v", f.started)
	}
	got, _ := f.st.Get(mine)
	if got.ScheduledStart != nil || got.Person() != "alice" {
		t.Fatalf("after its start: schedule %+v, person %q", got.ScheduledStart, got.Person())
	}
	other, _ := f.st.Get(taken)
	if other.ScheduledStart != nil || other.State != factory.StateNew {
		t.Fatalf("someone else's job: schedule %+v, state %s", other.ScheduledStart, other.State)
	}
	events, _ := f.history.Since(ctx, time.Time{})
	found := false
	for _, e := range events {
		if e.Job == mine && e.Detail == intake.ScheduledStartDetail {
			found = true
		}
	}
	if !found {
		t.Fatal("the scheduled start was not recorded")
	}
	if err := f.in.GoAheads(ctx); err != nil || len(f.started) != 1 {
		t.Fatalf("a spent schedule started again: %v %v", f.started, err)
	}
}
