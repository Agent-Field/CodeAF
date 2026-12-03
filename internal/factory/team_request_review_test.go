package factory

import (
	"testing"
	"time"
)

// A TEAM THAT REVIEWS ITS REQUESTS HOLDS EACH ONE: it waits on the reviewer's
// Ask, taking it puts it back where it was, turning it down is won't do.
func TestATeamReviewHoldsARequestUntilItsReviewerAnswers(t *testing.T) {
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	n := 0
	newID := func() string { n++; return "x" + string(rune('a'+n)) }
	base := WorkstreamTask{ID: "tk_1", WS: "ws_q", Title: "Refund", State: TaskUpNext, Owner: TaskOwner{Kind: TaskOwnerPerson, ID: "priya"}}
	lead := PersonRef{ID: "abir", Name: "Abir"}

	held, ev := HoldTeamRequest(base, "Support", lead, newID, now)
	asks := OpenAsks(held)
	if held.State != TaskNeeds || len(asks) != 1 || !IsTeamReviewAsk(asks[0]) || asks[0].Decider == nil || asks[0].Decider.ID != "abir" || asks[0].Then != TaskUpNext {
		t.Fatalf("held = %+v", held)
	}
	if ev.Task != "tk_1" || ev.Kind != TaskEventState {
		t.Fatalf("event = %+v", ev)
	}
	by := TaskEventBy{Kind: TaskByPerson, ID: "abir", Name: "Abir"}
	// Only the reviewer answers.
	if _, err := AnswerTask(held, asks[0].ID, TeamReviewTake, "", TaskActor{Handle: "priya", Edit: true, Answer: true}, TaskEventBy{Kind: TaskByPerson, ID: "priya"}, Standin{}, newID, now); err == nil {
		t.Fatal("someone other than the reviewer took the request")
	}
	took, err := AnswerTask(held, asks[0].ID, TeamReviewTake, "", TaskActor{Handle: "abir", Edit: true, Answer: true}, by, Standin{}, newID, now)
	if err != nil || took.Task.State != TaskUpNext {
		t.Fatalf("taken = %+v, %v", took.Task, err)
	}
	declined, err := AnswerTask(held, asks[0].ID, TeamReviewDecline, "", TaskActor{Handle: "abir", Edit: true, Answer: true}, by, Standin{}, newID, now)
	if err != nil || declined.Task.State != TaskWontDo {
		t.Fatalf("declined = %+v, %v", declined.Task, err)
	}
}
