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
	// Flagged prep three days out is not due today: it waits, scheduled,
	// and the sweep brings it back when the lookahead reaches it.
	if b.Topic.State == ab.StateWaitingYou {
		t.Fatalf("flagged prep due in three days needs you today")
	}
	sig, _, err := r.st.InsertSignal(ctx, ab.Signal{Scope: me, Source: ab.SourceGmail, ExternalID: "m-board", Version: "1", OccurredAt: r.now, Subject: "Board pack"})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.st.SetSignalTriage(ctx, me, sig.ID, []byte(`{"NeedsYou":true}`), b.Topic.ID); err != nil {
		t.Fatal(err)
	}
	r.now = time.Date(2026, 12, 17, 8, 0, 0, 0, toronto) // the day before
	if _, err := r.svc.Sweep(ctx, me, r.now); err != nil {
		t.Fatal(err)
	}
	if got, _ := r.st.GetTopic(ctx, me, b.Topic.ID); got.State != ab.StateWaitingYou {
		t.Fatalf("flagged prep the day before is %s, want waiting_you (never lost)", got.State)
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

// A quiet day stays quiet: Today shows what needs you or moved today. An
// fyi thread and a thread in flight (waiting on others) are both Moving only
// while their news is fresh.
func TestOldFyiNewsLeavesMoving(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	me := ab.ScopePersonal
	r.now = time.Date(2026, 12, 10, 9, 0, 0, 0, toronto)
	fyi := r.apply(me, Update{Key: "cand:lena", Kind: ab.KindGeneric, Title: "Lena K.", At: r.now})
	flight := r.apply(me, Update{Key: "rfp:northwind", Kind: ab.KindGeneric, Title: "Northwind RFP", At: r.now,
		Next: ab.Next{Step: "Rhea answers", Owner: "@rhea"}})
	later := r.now.Add(10 * 24 * time.Hour)
	booked := r.apply(me, Update{Key: "visit:boiler", Kind: ab.KindGeneric, Title: "Boiler visit", At: r.now,
		Next: ab.Next{Step: "Visit", Owner: ab.OwnerAfi, DueAt: &later}})
	for _, id := range []string{fyi.Topic.ID, flight.Topic.ID, booked.Topic.ID} {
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
	if has(ids(today.Moving), flight.Topic.ID) || has(ids(today.Moving), booked.Topic.ID) {
		t.Fatal("two-day-old news on a thread in flight or scheduled is still Moving on a quiet day")
	}
}

// Across the fall-back (Sun 1 Nov 2026 in Toronto), an offer asked on the
// Friday before (EDT) and ending the Friday after (EST) is still open on the
// DST Monday, with the right expiry; its unanswered Ask has aged into Still
// open, the way every Ask does after a day.
func TestAnOfferAcrossTheDSTChangeKeepsItsExpiry(t *testing.T) {
	ctx := context.Background()
	tz, err := time.LoadLocation("America/Toronto")
	if err != nil {
		t.Skip("no zone data")
	}
	r := newRig(t)
	me := ab.ScopePersonal
	r.now = time.Date(2026, 10, 30, 11, 0, 0, 0, tz)
	ends := time.Date(2026, 11, 6, 23, 59, 0, 0, tz)
	a := r.apply(me, Update{Key: "offer:kestrel", Kind: ab.KindMoneyOffer, Title: "Kestrel annual plan", At: r.now,
		Question: "Take the annual plan?", Deadline: &ends, Expires: &ends})
	r.now = time.Date(2026, 11, 2, 8, 0, 0, 0, tz)
	if _, err := r.svc.Sweep(ctx, me, r.now); err != nil {
		t.Fatal(err)
	}
	got, _ := r.st.GetTopic(ctx, me, a.Topic.ID)
	if got.State != ab.StateWaitingYou || got.ExpiresAt == nil || !got.ExpiresAt.Equal(ends) {
		t.Fatalf("on the DST Monday the offer is %s, expires %v; want waiting_you until %v", got.State, got.ExpiresAt, ends)
	}
	if _, off := got.ExpiresAt.In(tz).Zone(); off != -5*3600 {
		t.Fatalf("expiry offset %d, want EST", off)
	}
	today, _ := r.svc.Today(ctx, me, r.now)
	if len(today.StillOpen) != 1 || today.StillOpen[0].Ask.TopicID != a.Topic.ID {
		t.Fatalf("the 69-hour-old Ask is not in Still open: %+v", today.StillOpen)
	}
}

// A thread whose only open business is an aged Ask is folded in Still open,
// not listed again in Moving because it has an unread post.
func TestAnAgedAskFoldsIntoStillOpenNotMoving(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	me := ab.ScopePersonal
	r.now = time.Date(2026, 10, 30, 11, 0, 0, 0, toronto)
	a := r.apply(me, Update{Key: "offer:kestrel", Kind: ab.KindMoneyOffer, Title: "Kestrel annual plan", At: r.now,
		Question: "Take the annual plan?"})
	if _, err := r.st.AppendPost(ctx, me, ab.Post{TopicID: a.Topic.ID, Author: ab.AuthorAfi, Kind: ab.PostNew}); err != nil {
		t.Fatal(err)
	}
	r.now = r.now.Add(70 * time.Hour)
	today, _ := r.svc.Today(ctx, me, r.now)
	if has(ids(today.Moving), a.Topic.ID) || has(ids(today.NeedsYou), a.Topic.ID) {
		t.Fatalf("an aged Ask's thread is listed again: needs you %v moving %v", ids(today.NeedsYou), ids(today.Moving))
	}
	if len(today.StillOpen) != 1 || today.StillOpen[0].Ask.TopicID != a.Topic.ID {
		t.Fatalf("not in Still open: %+v", today.StillOpen)
	}
}
