package intake_test

import (
	"context"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// A scheduled start is kept on the job as the setter's, by schedule, at the
// moment it fired.
func TestAScheduledStartRecordsWhoStartedTheJob(t *testing.T) {
	f := newGoAheadFloor(t)
	at := f.now.Add(time.Hour)
	id := f.job(func(it *factory.Item) {
		it.ScheduledStart = &factory.ScheduledStart{At: at, By: "alice", SetAt: f.now}
	})
	f.now = at
	if err := f.in.GoAheads(context.Background()); err != nil {
		t.Fatal(err)
	}
	got, _ := f.st.Get(id)
	s := got.StartedBy
	if s == nil || s.By != "alice" || s.How != factory.StartBySchedule || !s.At.Equal(at) {
		t.Fatalf("started by = %+v, want alice by schedule at %s", s, at)
	}
}
