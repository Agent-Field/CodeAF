package factory

import (
	"reflect"
	"testing"
)

// A fanned-out step's copies are recorded on the step while it runs the
// round they belong to, and only then: a step that moved on, or another
// round, keeps what it had. A step that handed out no copy records none.
func TestStepCopiesAreRecordedOnTheRunningRound(t *testing.T) {
	it := Item{Stream: &Stream{Phases: []Phase{
		{Name: "write", State: PhaseDone, Round: 1},
		{Name: "test", State: PhaseRunning, Round: 2},
	}}}
	if SetStepCopies(&it, 1, 2, StepCopies{Done: 3, Total: 4}) != true {
		t.Fatal("the running round was not written")
	}
	if got := it.Stream.Phases[1].Copies; got == nil || !reflect.DeepEqual(*got, StepCopies{Done: 3, Total: 4}) {
		t.Fatalf("copies = %+v, want 3 of 4", got)
	}
	for _, c := range []struct {
		index, round int
	}{{0, 1}, {1, 1}, {5, 2}} {
		if SetStepCopies(&it, c.index, c.round, StepCopies{Done: 1, Total: 1}) {
			t.Fatalf("index %d round %d was written", c.index, c.round)
		}
	}
	if SetStepCopies(&it, 1, 2, StepCopies{}); it.Stream.Phases[1].Copies == nil {
		t.Fatal("a round that handed out nothing yet cleared the copies it had")
	}
	fresh := Item{Stream: &Stream{Phases: []Phase{{Name: "test", State: PhaseRunning, Round: 1}}}}
	if SetStepCopies(&fresh, 0, 1, StepCopies{}) || fresh.Stream.Phases[0].Copies != nil {
		t.Fatal("no copy handed out, yet copies were recorded")
	}
}

// EACH COPY'S ROW IS RECORDED WITH THE COUNT: a copy whose tests changed is
// written even when done and total did not move, and the same rows again
// write nothing.
func TestStepCopiesKeepEachCopysTests(t *testing.T) {
	it := Item{Stream: &Stream{Phases: []Phase{{Name: "test", State: PhaseRunning, Round: 1}}}}
	first := StepCopies{Done: 1, Total: 2, Each: []CopyTests{
		{Title: "ledger", State: "done", Tests: []TestCounts{{Command: "go test -v ./ledger", Passed: 162}}},
		{Title: "export", State: "working"},
	}}
	if !SetStepCopies(&it, 0, 1, first) {
		t.Fatal("the copies were not written")
	}
	same := first
	same.Each = append([]CopyTests(nil), first.Each...)
	if SetStepCopies(&it, 0, 1, same) {
		t.Fatal("the same copies were written again")
	}
	moved := StepCopies{Done: 1, Total: 2, Each: []CopyTests{first.Each[0],
		{Title: "export", State: "working", Tests: []TestCounts{{Command: "pytest", Passed: 38}}}}}
	if !SetStepCopies(&it, 0, 1, moved) || !reflect.DeepEqual(*it.Stream.Phases[0].Copies, moved) {
		t.Fatalf("a copy's new tests were not written: %+v", it.Stream.Phases[0].Copies)
	}
}
