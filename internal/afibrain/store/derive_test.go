package store

import (
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// Your next step on a trip or a meeting happens at its time (fly, give the
// talk): until then the thread is scheduled, and after it nothing waits on
// you either. A step you
// owe by a time (send the spec) waits on you from its day; before that it is
// scheduled. An undated step of yours is not due today: nothing typed says
// it needs you now (AFI-ARCHITECTURE §1).
func TestDeriveStateSchedulesYourAppointments(t *testing.T) {
	now := time.Date(2026, 11, 24, 9, 0, 0, 0, time.UTC)
	later := now.Add(5 * 24 * time.Hour)
	tonight := now.Add(8 * time.Hour)
	fly := ab.Next{Step: "Fly Sun 29 Nov", Owner: ab.OwnerMe, DueAt: &later}
	cases := []struct {
		name  string
		kind  ab.Kind
		needs bool
		next  ab.Next
		want  ab.TopicState
	}{
		{"your flight later", ab.KindTravel, false, fly, ab.StateScheduled},
		{"your talk later", ab.KindMeetingPrep, false, fly, ab.StateScheduled},
		{"your flight with an open ask", ab.KindTravel, true, fly, ab.StateWaitingYou},
		{"your flight, time unknown", ab.KindTravel, false, ab.Next{Step: "Fly", Owner: ab.OwnerMe}, ab.StateActive},
		{"a step you owe, undated", ab.KindCommitment, false, ab.Next{Step: "Send the spec", Owner: ab.OwnerMe}, ab.StateActive},
		{"a commitment you owe on a later day", ab.KindCommitment, false, fly, ab.StateScheduled},
		{"a commitment you owe today", ab.KindCommitment, false, ab.Next{Step: "Send the spec", Owner: ab.OwnerMe, DueAt: &tonight}, ab.StateWaitingYou},
		{"a commitment you owe later with an open ask", ab.KindCommitment, true, fly, ab.StateWaitingYou},
		{"your flight has flown", ab.KindTravel, false, ab.Next{Step: "Fly", Owner: ab.OwnerMe, DueAt: &now}, ab.StateActive},
		{"someone else's step", ab.KindTravel, false, ab.Next{Step: "Refund", Owner: "@aircanada"}, ab.StateWaitingOthers},
	}
	for _, c := range cases {
		if got := DeriveState(c.kind, c.needs, c.next, now); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
	if YourStep(ab.KindTravel, fly) || !YourStep(ab.KindCommitment, fly) {
		t.Error("YourStep must agree with DeriveState")
	}
}
