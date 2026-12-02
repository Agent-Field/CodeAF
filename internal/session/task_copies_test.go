package session

import (
	"reflect"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// THE COPIES READ IS THE TALLY'S OWN ROWS: the tasks the conversation itself
// handed out after the mark, each with its title, state and its worker's test
// receipts, in the order they were handed out. A sub-task, a task another
// agent owns and a deleted task are not copies of this step.
func TestTaskCopiesListsTheTallysTasksWithTheirTestReceipts(t *testing.T) {
	a := &Agent{}
	g := &TaskGraph{nodes: map[uint64]*TaskNode{}, deleted: map[uint64]bool{}}
	a.tasks = g
	other := &Agent{}
	add := func(id, parent uint64, title string, state TaskState, owner *Agent, tests []factory.TestCounts) {
		g.nodes[id] = &TaskNode{graph: g, id: id, parent: parent, owner: owner, spec: taskSpec{title: title}, state: state, tests: tests}
	}
	unit := []factory.TestCounts{{Command: "go test -v ./ledger", Passed: 162}}
	add(1, 0, "before the mark", TaskDone, a, nil)
	add(2, 0, "ledger copy", TaskDone, a, unit)
	add(3, 0, "export copy", TaskRunning, a, nil)
	add(4, 2, "a sub-task", TaskDone, a, unit)
	add(5, 0, "someone else's", TaskDone, other, unit)
	add(6, 0, "deleted", TaskDone, a, unit)
	g.deleted[6] = true

	got := a.TaskCopies(1)
	// The word is the one every task row says ([ProjectTask]); a running
	// copy's depends on which of its lives it is in, so only its presence is
	// asserted here.
	if len(got) == 2 && got[1].Word == "" {
		t.Fatalf("a running copy has no plain word: %+v", got[1])
	}
	if len(got) == 2 {
		got[1].Word = ""
	}
	want := []TaskCopy{
		{ID: 2, Title: "ledger copy", State: TaskDone, Word: "done", Tests: unit},
		{ID: 3, Title: "export copy", State: TaskRunning},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("copies = %+v, want %+v", got, want)
	}
	ended, total := a.TaskTally(1)
	if total != len(got) || ended != 1 {
		t.Fatalf("tally %d/%d disagrees with the copies read", ended, total)
	}
	if (&Agent{}).TaskCopies(0) != nil {
		t.Fatal("a conversation with no graph has copies")
	}
}
