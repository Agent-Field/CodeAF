package factory

import (
	"errors"
	"testing"
	"time"
)

// A PERSON'S MESSAGE TO A STEP WAITS ON THE JOB FOR THE STEP'S RUNNER. It is
// taken only for the step running now and keeps that round; a runner's
// receipt settles it; one still waiting when its round ended is undelivered,
// with the reason, never left waiting for a round that will not hear it.
func TestStepMessagesQueueForTheRunningStepAndSettle(t *testing.T) {
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	it := Item{ID: 4, Stream: &Stream{Cur: 1, Phases: []Phase{{Name: "plan", State: PhaseDone, Round: 1}, {Name: "write", State: PhaseRunning, Round: 2}}}}
	if err := QueueStepMessage(&it, StepMessage{ID: "m0", Step: "plan", From: "ana", Text: "too late", At: at}); !errors.Is(err, ErrStepNotRunning) {
		t.Fatalf("a message to a step that is not running: %v", err)
	}
	if err := QueueStepMessage(&it, StepMessage{ID: "m1", Step: "write", From: "ana", Text: "  "}); err == nil {
		t.Fatal("an empty message was queued")
	}
	// The desktop read round one just before the job retried the same step.
	if err := QueueStepMessage(&it, StepMessage{ID: "old", Step: "write", Round: 1, Text: "change the loader"}); !errors.Is(err, ErrStepNotRunning) || len(it.StepMessages) != 0 {
		t.Fatalf("old instructions reached a different round: %v", err)
	}
	for _, id := range []string{"m1", "m2"} {
		if err := QueueStepMessage(&it, StepMessage{ID: id, Step: "write", From: "ana", Text: "use the new loader", At: at}); err != nil {
			t.Fatal(err)
		}
	}
	if len(it.StepMessages) != 2 || it.StepMessages[0].Round != 2 || it.StepMessages[0].State != StepMessagePending {
		t.Fatalf("queued: %+v", it.StepMessages)
	}
	if err := SettleStepMessages(&it, []StepMessageReceipt{{ID: "m1", State: StepMessageDelivered}}); err != nil {
		t.Fatal(err)
	}
	if it.StepMessages[0].State != StepMessageDelivered || it.StepMessages[1].State != StepMessagePending {
		t.Fatalf("after the receipt: %+v", it.StepMessages)
	}
	if err := SettleStepMessages(&it, []StepMessageReceipt{{ID: "m1", State: "heard"}}); err == nil {
		t.Fatal("a receipt with an unknown state was taken")
	}
	// The round ends before m2 reached it.
	it.Stream.Phases[1].State = PhaseDone
	if err := SettleStepMessages(&it, nil); err != nil {
		t.Fatal(err)
	}
	if m := it.StepMessages[1]; m.State != StepMessageUndelivered || m.Why == "" {
		t.Fatalf("a message whose round ended: %+v", m)
	}
	// A late receipt that it was heard wins over the round-end close.
	if err := SettleStepMessages(&it, []StepMessageReceipt{{ID: "m2", State: StepMessageDelivered}}); err != nil {
		t.Fatal(err)
	}
	if m := it.StepMessages[1]; m.State != StepMessageDelivered || m.Why != "" {
		t.Fatalf("a late receipt: %+v", m)
	}
}
