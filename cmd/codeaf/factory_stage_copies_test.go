package main

import (
	"reflect"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/session"
)

// A STEP'S COPIES ARE ITS CONVERSATION'S TASK COPIES: the count of those that
// ended, and each one's title, plain word and its worker's test receipts.
func TestStepCopiesAreReadFromTheConversationsTaskCopies(t *testing.T) {
	unit := []factory.TestCounts{{Command: "go test -v ./ledger", Passed: 162}}
	got := stepCopiesOf([]session.TaskCopy{
		{ID: 2, Title: "ledger", State: session.TaskDone, Word: "done", Tests: unit},
		{ID: 3, Title: "export", State: session.TaskRunning, Word: "working"},
		{ID: 4, Title: "audit", State: session.TaskFailed, Word: "incomplete"},
	})
	want := factory.StepCopies{Done: 2, Total: 3, Each: []factory.CopyTests{
		{Title: "ledger", State: "done", Tests: unit},
		{Title: "export", State: "working"},
		{Title: "audit", State: "incomplete"},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("copies = %+v, want %+v", got, want)
	}
	if empty := stepCopiesOf(nil); empty.Total != 0 || empty.Each != nil {
		t.Fatalf("no copies = %+v", empty)
	}
}
