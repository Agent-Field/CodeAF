package serve_test

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// A BACKLOG JOB TAKES A SCHEDULED START from whoever may start it: the read
// carries it as {at, label, by}, an empty body takes it off, a time that is
// not ahead is refused, and a job someone else owns is not theirs to schedule.
func TestABacklogJobCarriesTheScheduledStartItsPersonSet(t *testing.T) {
	f := newV2Jobs(t)
	it := f.create(t, factory.Item{State: factory.StateNew, Assignee: "sam"})
	at := now.Add(48 * time.Hour).Format(time.RFC3339)
	f.post(t, it, "schedule_start", `{"at":"`+at+`","label":"weekly tidy"}`, 200)
	j := f.read(t, it)
	if j.ScheduledStart == nil || j.ScheduledStart.At.Format(time.RFC3339) != at || j.ScheduledStart.Label != "weekly tidy" || j.ScheduledStart.By != "@sam" {
		t.Fatalf("scheduled start %+v", j.ScheduledStart)
	}
	f.post(t, it, "schedule_start", `{"at":"`+now.Add(-time.Hour).Format(time.RFC3339)+`"}`, 422)
	f.post(t, it, "schedule_start", `{}`, 200)
	if j := f.read(t, it); j.ScheduledStart != nil {
		t.Fatalf("cleared schedule still read %+v", j.ScheduledStart)
	}
	theirs := f.create(t, factory.Item{State: factory.StateNew, Assignee: "mei"})
	f.post(t, theirs, "schedule_start", `{"at":"`+at+`"}`, 403)
	ran := f.create(t, factory.Item{State: factory.StateNew, Assignee: "sam"})
	f.post(t, ran, "run", "", 200)
	f.post(t, ran, "schedule_start", `{"at":"`+at+`"}`, 409)
}
