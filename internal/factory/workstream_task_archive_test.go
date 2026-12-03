package factory

import "testing"

// W02: a finished task is archived by its owner and restored the same way;
// an open one is not, and nobody else archives it.
func TestAFinishedTaskIsArchivedAndRestoredByItsOwner(t *testing.T) {
	owner := TaskActor{Handle: "lena", Edit: true}
	by := TaskEventBy{Kind: TaskByPerson, ID: "lena", Name: "Lena"}
	task := WorkstreamTask{
		ID: "tk_1", Title: "Ship it", State: TaskDone,
		Owner:  TaskOwner{Kind: TaskOwnerPerson, ID: "lena"},
		DoneBy: TaskDoneBy{Kind: TaskByPerson, ID: "lena"},
	}
	yes, no := true, false

	ch, err := ApplyPatch(task, TaskPatch{Archived: &yes}, owner, by, nil, taskIDs(), taskNow)
	if err != nil || ch.Task.ArchivedAt == "" {
		t.Fatalf("archive = %+v, %v", ch.Task, err)
	}
	back, err := ApplyPatch(ch.Task, TaskPatch{Archived: &no}, owner, by, nil, taskIDs(), taskNow)
	if err != nil || back.Task.ArchivedAt != "" || back.Task.State != TaskDone {
		t.Fatalf("restore = %+v, %v", back.Task, err)
	}
	if _, err := ApplyPatch(task, TaskPatch{Archived: &yes}, TaskActor{Handle: "priya", Edit: true}, by, nil, taskIDs(), taskNow); err == nil {
		t.Fatal("someone who does not own the task archived it")
	}
	open := task
	open.State = TaskUpNext
	if _, err := ApplyPatch(open, TaskPatch{Archived: &yes}, owner, by, nil, taskIDs(), taskNow); err == nil {
		t.Fatal("an open task was archived")
	}
}
