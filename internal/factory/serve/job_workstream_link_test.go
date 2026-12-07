package serve_test

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// A JOB'S OWN READ NAMES THE WORKSTREAM IT BELONGS TO and its task there; a
// job outside every workstream names none.
func TestAJobsReadNamesItsWorkstreamAndTask(t *testing.T) {
	f := newV2Jobs(t)
	in := f.create(t, factory.Item{State: factory.StateNew, Assignee: "sam", Title: "Fix #412"})
	out := f.create(t, factory.Item{State: factory.StateNew, Assignee: "sam", Title: "other"})
	if _, err := f.st.EditWorkstreams(func(all factory.OrgWorkstreams) ([]string, error) {
		const id = "ws_billing_v2"
		all[id] = factory.OrgWorkstream{ID: id, Name: "Billing v2", Owner: factory.WorkstreamOwner{Kind: "person", ID: "sam"}, Jobs: []int{in.ID}}
		return []string{id}, nil
	}); err != nil {
		t.Fatal(err)
	}
	j := f.read(t, in)
	if j.Workstream == nil || j.Workstream.ID != "ws_billing_v2" || j.Workstream.Name != "Billing v2" || j.Workstream.Task != factory.JobTaskID(in.ID) {
		t.Fatalf("workstream %+v", j.Workstream)
	}
	if j := f.read(t, out); j.Workstream != nil {
		t.Fatalf("a job outside every workstream names %+v", j.Workstream)
	}
}
