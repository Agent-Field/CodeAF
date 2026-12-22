package factory

import "testing"

// Usability walkthrough 2026-12-19, #50: Bob, who asked for Ann's task, rewrote
// its brief and nothing said so: no line on the task and its last activity
// stayed put. A person who is not the task's owner now leaves an edited line
// naming what changed; the owner's own edits and Afi's drafts leave none.
func TestAnEditByWhoeverIsNotTheOwnerIsOnTheRecord(t *testing.T) {
	ann := personTask("t1", "ann")
	ann.CreatedBy = PersonRef{ID: "priya", Name: "priya"}
	brief := TaskBrief{Deliverable: "A one-page summary"}
	title := "Run six user interviews"
	ch, err := ApplyPatch(ann, TaskPatch{Brief: &brief, Title: &title}, TaskActor{Handle: "priya", Edit: true, Answer: true}, byPriya, nil, taskIDs(), taskNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(ch.Events) != 1 || ch.Events[0].Kind != TaskEventEdited || ch.Events[0].Text != "the title and the brief" || ch.Events[0].By != byPriya {
		t.Fatalf("the asker's edit left %+v", ch.Events)
	}
	if ch.Task.UpdatedAt == ann.UpdatedAt {
		t.Fatal("the task's Updated did not move")
	}
	same := ch.Task.Brief
	if ch, err := ApplyPatch(ch.Task, TaskPatch{Brief: same}, TaskActor{Handle: "priya", Edit: true, Answer: true}, byPriya, nil, taskIDs(), taskNow); err != nil || len(ch.Events) != 0 {
		t.Fatalf("saving the same brief again left %+v %v", ch.Events, err)
	}
	byAnn := TaskEventBy{Kind: TaskByPerson, ID: "ann", Name: "ann"}
	other := TaskBrief{Deliverable: "Two pages"}
	if ch, err := ApplyPatch(ann, TaskPatch{Brief: &other}, TaskActor{Handle: "ann", Edit: true, Answer: true}, byAnn, nil, taskIDs(), taskNow); err != nil || len(ch.Events) != 0 {
		t.Fatalf("the owner's own edit left %+v %v", ch.Events, err)
	}
	everyone := ann
	everyone.Owner = TaskOwner{Kind: TaskOwnerEveryone}
	if ch, err := ApplyPatch(everyone, TaskPatch{Brief: &other}, TaskActor{Handle: "ann", Edit: true, Answer: true}, byAnn, nil, taskIDs(), taskNow); err != nil || len(ch.Events) != 1 || ch.Events[0].Text != "the brief" {
		t.Fatalf("an edit to Everyone's task left %+v %v", ch.Events, err)
	}
}
