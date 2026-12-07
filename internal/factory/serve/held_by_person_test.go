package serve_test

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// HOLD ON A QUEUED JOB NAMES THE PERSON WHO HELD IT, apart from any computer's
// lease, and Resume or Start now takes the name down with the hold.
func TestHoldingAQueuedJobNamesThePersonWhoHeldIt(t *testing.T) {
	f := newV2Jobs(t)
	queued := f.create(t, factory.Item{State: factory.StateNew, Assignee: "sam"})
	f.post(t, queued, "run", "", 200)
	if j := f.read(t, queued); j.HeldByPerson != nil {
		t.Fatalf("an unheld queued job names a holder %+v", j.HeldByPerson)
	}
	f.post(t, queued, "pause", "", 200)
	j := f.read(t, queued)
	if !j.Held || j.HeldByPerson == nil || j.HeldByPerson.Handle != "sam" || j.HeldByPerson.Since.IsZero() || j.HeldBy != nil {
		t.Fatalf("held job reads held=%v person=%+v lease=%+v", j.Held, j.HeldByPerson, j.HeldBy)
	}
	f.post(t, queued, "resume", "", 200)
	if j := f.read(t, queued); j.HeldByPerson != nil {
		t.Fatalf("a resumed job still names its holder %+v", j.HeldByPerson)
	}
	f.post(t, queued, "pause", "", 200)
	f.post(t, queued, "start_now", "", 200)
	if cur, _ := f.st.Get(queued.ID); cur.Stream == nil || cur.Stream.HeldBy != "" {
		t.Fatalf("start now kept the holder %+v", cur.Stream)
	}
}
