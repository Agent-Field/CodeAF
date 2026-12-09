package serve_test

import (
	"encoding/json"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/live"
)

// A JOB'S TASK THAT MOVES IS HEARD BY ITS WORKSTREAM. A crash, a merge or a
// new question changes the task read from the job, and no task write tells
// anyone; the job's write does. A write that moves nothing, a job outside
// every workstream, and an archived workstream tell nobody.
func TestAJobsTaskThatMovesIsHeardByItsWorkstream(t *testing.T) {
	f := newV2Jobs(t)
	in := f.create(t, factory.Item{State: factory.StateNew, Assignee: "sam", Title: "Fix #412"})
	out := f.create(t, factory.Item{State: factory.StateNew, Assignee: "sam", Title: "other"})
	old := f.create(t, factory.Item{State: factory.StateNew, Assignee: "sam", Title: "old"})
	if _, err := f.st.EditWorkstreams(func(all factory.OrgWorkstreams) ([]string, error) {
		all["ws_billing_v2"] = factory.OrgWorkstream{ID: "ws_billing_v2", Name: "Billing v2", Owner: factory.WorkstreamOwner{Kind: "person", ID: "sam"}, Jobs: []int{in.ID}}
		archived := factory.OrgWorkstream{ID: "ws_old", Name: "Old", Owner: factory.WorkstreamOwner{Kind: "person", ID: "sam"}, Jobs: []int{old.ID}}
		at := now
		archived.ArchivedAt = &at
		all["ws_old"] = archived
		return []string{"ws_billing_v2", "ws_old"}, nil
	}); err != nil {
		t.Fatal(err)
	}
	heard := func() []api.WorkstreamEvent {
		t.Helper()
		events, _, err := live.Read(f.st.Root())
		if err != nil {
			t.Fatal(err)
		}
		var got []api.WorkstreamEvent
		for _, event := range events {
			var e api.WorkstreamEvent
			if event.Kind == api.EventWorkstreamChanged && json.Unmarshal(event.Data, &e) == nil && e.Part == api.PartTasks {
				got = append(got, e)
			}
		}
		return got
	}
	crashed := in
	crashed.Failure = &factory.Failure{Code: factory.CodeCrash}
	f.h.JobWritten(in, in)
	if got := heard(); len(got) != 0 {
		t.Fatalf("a write that moved nothing was heard: %+v", got)
	}
	f.h.JobWritten(in, crashed)
	got := heard()
	if len(got) != 1 || got[0].ID != "ws_billing_v2" || got[0].PartID != factory.JobTaskID(in.ID) {
		t.Fatalf("the crash was heard as %+v", got)
	}
	asked := in
	asked.Question = "Merge it?"
	f.h.JobWritten(in, asked)
	if got := heard(); len(got) != 2 {
		t.Fatalf("a new question was not heard: %+v", got)
	}
	movedOut, movedOld := out, old
	movedOut.Failure = &factory.Failure{Code: factory.CodeCrash}
	movedOld.Failure = &factory.Failure{Code: factory.CodeCrash}
	f.h.JobWritten(out, movedOut)
	f.h.JobWritten(old, movedOld)
	if got := heard(); len(got) != 2 {
		t.Fatalf("a job outside every open workstream was heard: %+v", got)
	}
}
