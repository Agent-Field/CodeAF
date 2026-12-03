package topics

import (
	"context"
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

var toronto = time.FixedZone("EST", -5*3600)

// A step of yours due on a later day doesn't need you yet: the thread is
// scheduled (blue) and stays off Needs you until the day it is due.
func TestYourStepDueLaterIsScheduledUntilItsDay(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	me := ab.ScopePersonal
	r.now = time.Date(2026, 12, 7, 8, 30, 0, 0, toronto) // Mon
	due := time.Date(2026, 12, 11, 17, 0, 0, 0, toronto) // Fri
	a := r.apply(me, Update{Key: "commit:update", Kind: ab.KindCommitment, Title: "Investor update", At: r.now,
		Next: ab.Next{Step: "Send the update", Owner: ab.OwnerMe, DueAt: &due}})
	if a.Topic.State != ab.StateScheduled {
		t.Fatalf("a step due Friday made Monday's thread %s, want scheduled", a.Topic.State)
	}
	today, err := r.svc.Today(ctx, me, r.now)
	if err != nil || has(ids(today.NeedsYou), a.Topic.ID) {
		t.Fatalf("a step due Friday is in Monday's Needs you: %v %v", ids(today.NeedsYou), err)
	}

	r.now = time.Date(2026, 12, 11, 7, 0, 0, 0, toronto) // Friday morning
	if _, err := r.svc.Sweep(ctx, me, r.now); err != nil {
		t.Fatal(err)
	}
	got, _ := r.st.GetTopic(ctx, me, a.Topic.ID)
	if got.State != ab.StateWaitingYou {
		t.Fatalf("on the day it is due the thread is %s, want waiting_you", got.State)
	}
	today, _ = r.svc.Today(ctx, me, r.now)
	if !has(ids(today.NeedsYou), a.Topic.ID) {
		t.Fatalf("the step due today is not in Needs you: %v", ids(today.NeedsYou))
	}
}

// Prep for a meeting tomorrow morning needs you today.
func TestPrepDueTomorrowMorningNeedsYouToday(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	me := ab.ScopePersonal
	r.now = time.Date(2026, 12, 15, 16, 0, 0, 0, toronto)
	due := time.Date(2026, 12, 16, 9, 30, 0, 0, toronto)
	a := r.apply(me, Update{Key: "prep:review", Kind: ab.KindMeetingPrep, Title: "Vendor review", At: r.now, NeedsYou: true,
		Next: ab.Next{Step: "Review the redlines", Owner: ab.OwnerMe, DueAt: &due}})
	today, err := r.svc.Today(ctx, me, r.now)
	if err != nil || a.Topic.State != ab.StateWaitingYou || !has(ids(today.NeedsYou), a.Topic.ID) {
		t.Fatalf("prep due tomorrow 9:30 is %s and not in Needs you: %v %v", a.Topic.State, ids(today.NeedsYou), err)
	}
	later := time.Date(2026, 12, 18, 9, 30, 0, 0, toronto)
	b := r.apply(me, Update{Key: "prep:board", Kind: ab.KindMeetingPrep, Title: "Board prep", At: r.now, NeedsYou: true,
		Next: ab.Next{Step: "Read the board pack", Owner: ab.OwnerMe, DueAt: &later}})
	if b.Topic.State != ab.StateScheduled {
		t.Fatalf("prep due in three days is %s, want scheduled", b.Topic.State)
	}
}

// An overdue step whose Ask has aged sits in Still open, never back in
// Needs you: the Ask already asked once.
func TestOverdueStepWithAnAgedAskStaysInStillOpen(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	me := ab.ScopePersonal
	r.now = time.Date(2026, 12, 14, 9, 10, 0, 0, toronto)
	due := time.Date(2026, 12, 4, 17, 0, 0, 0, toronto)
	a := r.apply(me, Update{Key: "commit:deck", Kind: ab.KindCommitment, Title: "Partner deck", At: r.now,
		Next: ab.Next{Step: "Send the deck", Owner: ab.OwnerMe, DueAt: &due}, Question: "Send the deck today?"})
	today, _ := r.svc.Today(ctx, me, r.now)
	if !has(ids(today.NeedsYou), a.Topic.ID) {
		t.Fatal("a fresh Ask is not in Needs you")
	}
	r.now = time.Date(2026, 12, 16, 9, 0, 0, 0, toronto)
	today, _ = r.svc.Today(ctx, me, r.now)
	if has(ids(today.NeedsYou), a.Topic.ID) || len(today.StillOpen) != 1 {
		t.Fatalf("an overdue step with an aged Ask: needs you %v, still open %d", ids(today.NeedsYou), len(today.StillOpen))
	}
}

// A quiet day stays quiet: an fyi thread (active, nobody owes anything) is
// Moving only while its news is fresh; a thread in flight (waiting on
// others) stays Moving while it is unread.
func TestOldFyiNewsLeavesMoving(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	me := ab.ScopePersonal
	r.now = time.Date(2026, 12, 10, 9, 0, 0, 0, toronto)
	fyi := r.apply(me, Update{Key: "cand:lena", Kind: ab.KindGeneric, Title: "Lena K.", At: r.now})
	flight := r.apply(me, Update{Key: "rfp:northwind", Kind: ab.KindGeneric, Title: "Northwind RFP", At: r.now,
		Next: ab.Next{Step: "Rhea answers", Owner: "@rhea"}})
	for _, id := range []string{fyi.Topic.ID, flight.Topic.ID} {
		if _, err := r.st.AppendPost(ctx, me, ab.Post{TopicID: id, Author: ab.AuthorAfi, Kind: ab.PostNew}); err != nil {
			t.Fatal(err)
		}
	}
	today, _ := r.svc.Today(ctx, me, r.now)
	if !has(ids(today.Moving), fyi.Topic.ID) || !has(ids(today.Moving), flight.Topic.ID) {
		t.Fatalf("fresh news is not Moving: %v", ids(today.Moving))
	}
	r.now = r.now.Add(2 * 24 * time.Hour)
	today, _ = r.svc.Today(ctx, me, r.now)
	if has(ids(today.Moving), fyi.Topic.ID) {
		t.Fatal("two-day-old fyi news is still Moving on a quiet day")
	}
	if !has(ids(today.Moving), flight.Topic.ID) {
		t.Fatal("a thread waiting on others left Moving while unread")
	}
}
