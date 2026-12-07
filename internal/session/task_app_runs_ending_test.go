package session

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/plandb"
)

// A FINISHED RUN SAYS NO WAIT REASON. A row published while the machine held
// it still says why it waited when its store has already recorded the run's
// ending; the saved read settles the ending from the store first and says
// why a run waits only while it has not ended.
func TestARunWhoseStoreEndedItSaysNoWaitReason(t *testing.T) {
	t.Setenv("CODEAF_TASK_BELT", "bash")
	store, err := OpenRunPlan(t.TempDir(), "the run", "the hand-off's own words")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.FailRoot("the run broke"); err != nil {
		t.Fatal(err)
	}
	agent, _ := newTestAgent(t, beltRunCompleter{text: "done"}, func(*Config) {})
	row := TaskNotice{ID: 1, Title: "the run", State: TaskQueued, PlanTask: store.RootID(), Waiting: waitingMachineBusy,
		WaitingWhy: "Waiting for free memory · 900 MiB is free and a task starts with 1536 MiB (task.min_free_mb)"}
	view := agent.appRunViewIn(row, 0, &planTaskRead{stores: []*plandb.Store{store}})
	if view.State != "failed" {
		t.Fatalf("view state = %q, want the store's ending, failed", view.State)
	}
	if view.Waiting != "" {
		t.Fatalf("a run that has ended still says it waits: %q", view.Waiting)
	}
}
