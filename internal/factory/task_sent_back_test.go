package factory

import "testing"

// Send back keeps who and why as fields, and they go once the task moves on.
func TestSendBackKeepsTheSenderAsAPerson(t *testing.T) {
	memo := personTask("t1", "marco")
	memo.State, memo.DoneAt = TaskDone, "2026-11-15T10:00:00Z"
	upNext, why := TaskUpNext, "the totals are wrong"
	ch, err := ApplyPatch(memo, TaskPatch{State: &upNext, StateReason: &why}, TaskActor{Handle: "priya", Edit: true}, byPriya, []WorkstreamTask{memo}, taskIDs(), taskNow)
	if err != nil {
		t.Fatal(err)
	}
	got := ch.Task.SentBack
	if got == nil || got.By.ID != byPriya.ID || got.Why != why {
		t.Fatalf("sent_back = %+v", got)
	}
	running := TaskRunning
	again, err := ApplyPatch(ch.Task, TaskPatch{State: &running}, TaskActor{Handle: "marco", Edit: true}, byPriya, []WorkstreamTask{ch.Task}, taskIDs(), taskNow)
	if err == nil && again.Task.SentBack != nil {
		t.Fatalf("a task under way still says it was sent back: %+v", again.Task.SentBack)
	}
}
