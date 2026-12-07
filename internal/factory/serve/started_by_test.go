package serve_test

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A JOB SAYS WHO STARTED IT: a person's start by hand is kept on the job as
// theirs, by hand, at the moment they pressed it, and the job's desk carries
// it to every reader of the job.
func TestStartByHandRecordsWhoStartedTheJob(t *testing.T) {
	f := newV2Jobs(t)
	it := f.create(t, factory.Item{Num: 64, Origin: factory.OriginForge, State: factory.StateNew, Assignee: "sam"})
	if it.StartedBy != nil {
		t.Fatalf("a job nobody started says %+v", it.StartedBy)
	}
	f.post(t, it, "run", "", 200)
	got, err := f.st.Get(it.ID)
	if err != nil {
		t.Fatal(err)
	}
	s := got.StartedBy
	if s == nil || s.By != "sam" || s.How != factory.StartByHand || !s.At.Equal(now) {
		t.Fatalf("started by = %+v, want sam by hand at %s", s, now)
	}
	job := api.FromItem(got)
	if job.Desk == nil || job.Desk.StartedBy == nil || *job.Desk.StartedBy != *s {
		t.Fatalf("desk started_by = %+v", job.Desk)
	}
	if back := api.ToItem(job); back.StartedBy == nil || *back.StartedBy != *s {
		t.Fatalf("round trip lost who started the job: %+v", back.StartedBy)
	}
}
