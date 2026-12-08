package factory

import "testing"

// F8 (owner, 7 Dec 2026): a job whose PR merged after a crash read
// "interrupted" in WorkAF until something else read the queue. The merge
// changes no State, DoneHow or DoneAt when DoneAt is set already, so the
// task's own state is what tells readers.
func TestJobTaskStateChangedOnAMergeAfterACrash(t *testing.T) {
	crashed := Item{ID: 64, Failure: &Failure{Code: CodeCrash}, PullRequest: &PullRequest{Number: 2877, State: PROpen}}
	if got, _ := JobTaskState(crashed); got != TaskInterrupted {
		t.Fatalf("a crashed job's task reads %q, want %q", got, TaskInterrupted)
	}
	merged := crashed
	merged.PullRequest = &PullRequest{Number: 2877, State: PRMerged}
	if !JobTaskStateChanged(crashed, merged) {
		t.Fatal("a merge after a crash must say the task moved")
	}
	same := crashed
	same.PullRequest = &PullRequest{Number: 2877, State: PROpen}
	if JobTaskStateChanged(crashed, same) {
		t.Fatal("a write that leaves the task where it was says nothing")
	}
}
