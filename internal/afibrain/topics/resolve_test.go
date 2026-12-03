package topics

import (
	"context"
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
)

// A signal may resolve its thread, but never one that still waits on you:
// an open Ask or a next step of yours keeps it open, and the refusal says why.
func TestApplyResolvesOnlyAThreadThatNoLongerWaitsOnYou(t *testing.T) {
	r := newRig(t)
	me := ab.ScopePersonal
	spec := r.apply(me, Update{Key: "commit:spec", Kind: ab.KindCommitment, Title: "Pricing spec",
		Next: ab.Next{Step: "Send the spec", Owner: ab.OwnerMe}})

	kept := r.apply(me, Update{Key: "commit:spec", Kind: ab.KindCommitment, Resolve: true,
		Facts: []store.FactInput{{Slot: "status", Value: "drafted"}}})
	if !kept.Topic.State.Open() || kept.Resolved || kept.CloseRefused == "" {
		t.Fatalf("your own next step was closed: %+v", kept)
	}

	done := r.apply(me, Update{Key: "commit:spec", Kind: ab.KindCommitment, Resolve: true,
		Next: ab.Next{Step: "Raj reads the spec", Owner: "@raj"}, Facts: []store.FactInput{{Slot: "status", Value: "done"}}})
	if done.Topic.ID != spec.Topic.ID || done.Topic.State != ab.StateResolved || !done.Resolved || done.Topic.ClosedAt == nil {
		t.Fatalf("the done mail did not resolve the thread: %+v", done)
	}

	uber := r.apply(me, Update{Key: "expense:uber", Kind: ab.KindExpense, Title: "Uber C$23.40",
		Question: "Business or personal?", Options: []string{"Business", "Personal"}})
	asked := r.apply(me, Update{Key: "expense:uber", Kind: ab.KindExpense, Resolve: true})
	if asked.Topic.ID != uber.Topic.ID || !asked.Topic.State.Open() || asked.Resolved || asked.CloseRefused == "" {
		t.Fatalf("a thread with an open Ask was closed: %+v", asked)
	}

	trip := r.apply(me, Update{Key: "booking:B1", Kind: ab.KindTravel, Title: "Boston trip", Resolve: true,
		Next: ab.Next{Step: "Fly", Owner: ab.OwnerMe, DueAt: &r.now}})
	if trip.Topic.State != ab.StateResolved {
		t.Fatalf("a trip whose flight is an appointment stayed %s", trip.Topic.State)
	}

	receipt := r.apply(me, Update{Key: "expense:stripe", Kind: ab.KindExpense, Title: "Stripe receipt", Resolve: true,
		Facts: []store.FactInput{{Slot: "amount", Value: "US$49.00"}}})
	if !receipt.Created || receipt.Topic.State != ab.StateResolved {
		t.Fatalf("a filed receipt stayed open: %+v", receipt.Topic)
	}
}

// An open Ask is settled by events when what it recommended comes true on
// the thread: "Take AC2422?" and then the rebooking onto AC2422. Nothing
// waits on you any more, so the thread leaves Needs you. A fact that doesn't
// carry the recommended choice leaves the question open.
func TestAnAskIsSettledWhenItsRecommendedChoiceComesTrue(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	me := ab.ScopePersonal
	trip := r.apply(me, Update{Key: "trip:lis", Kind: ab.KindTravel, Title: "Lisbon trip",
		Facts: []store.FactInput{{Slot: "outbound", Value: "QX140 YYZ→LIS Fri 6 Mar 9:05 AM"}}})
	r.apply(me, Update{Key: "trip:lis", Kind: ab.KindTravel, NeedsYou: true, Question: "Take QX902 at 12:30 PM instead?",
		Options: []string{"Take QX902", "Call the airline"}, Recommended: "Take QX902",
		Facts: []store.FactInput{{Slot: "status", Value: "outbound cancelled"}}})
	r.advance(10 * time.Minute)
	other := r.apply(me, Update{Key: "trip:lis", Kind: ab.KindTravel, Facts: []store.FactInput{{Slot: "return", Value: "QX141 LIS→YYZ Mon 9 Mar 5:05 PM"}}})
	if other.Topic.NeedsYou != 1 {
		t.Fatalf("an unrelated fact settled the question: %+v", other.Topic)
	}
	r.advance(40 * time.Minute)
	got := r.apply(me, Update{Key: "trip:lis", Kind: ab.KindTravel,
		Facts: []store.FactInput{{Slot: "outbound", Value: "QX902 YYZ→LIS Fri 6 Mar 12:30 PM"}, {Slot: "status", Value: "rebooked"}}})
	if got.Topic.ID != trip.Topic.ID || got.Topic.NeedsYou != 0 || got.Topic.State == ab.StateWaitingYou {
		t.Fatalf("the rebooking onto the recommended flight left the question open: %+v", got.Topic)
	}
	today, err := r.svc.Today(ctx, me, r.now)
	if err != nil || has(ids(today.NeedsYou), trip.Topic.ID) {
		t.Fatalf("a settled trip is in Needs you: %v %v", ids(today.NeedsYou), err)
	}
}

// A resolving signal that moves the facts on settles the open Ask with the
// thread: the incident resolved after the rollback the Ask proposed. Without
// new facts the close stays refused (the test above).
func TestAResolvingSignalWithNewFactsSettlesTheOpenAsk(t *testing.T) {
	r := newRig(t)
	me := ab.ScopePersonal
	r.apply(me, Update{Key: "inc:api", Kind: ab.KindIncident, Title: "api 5xx", NeedsYou: true, Importance: 3,
		Question: "Roll back deploy 7f3a?", Options: []string{"Roll back", "Keep investigating"}, Recommended: "Roll back",
		Facts: []store.FactInput{{Slot: "status", Value: "5xx at 40%"}}})
	r.advance(30 * time.Minute)
	done := r.apply(me, Update{Key: "inc:api", Kind: ab.KindIncident, Resolve: true,
		Facts: []store.FactInput{{Slot: "status", Value: "resolved after rollback, 5xx 0.2%"}}})
	if done.Topic.State != ab.StateResolved || !done.Resolved {
		t.Fatalf("the resolved incident stayed %s (%s)", done.Topic.State, done.CloseRefused)
	}
}

// Later news on a resolved case joins it and leaves it resolved (§1: only a
// contradicting signal reopens it; only expired and dismissed cases are
// followed by a new one). Nothing changes that the person would see.
func TestLaterNewsOnAResolvedCaseJoinsIt(t *testing.T) {
	r := newRig(t)
	me := ab.ScopePersonal
	first := r.apply(me, Update{Key: "offer:quill-2", Kind: ab.KindMoneyOffer, Title: "Quill plan offer", Resolve: true,
		Facts: []store.FactInput{{Slot: "offer", Value: "annual at US$120"}}})
	if first.Topic.State != ab.StateResolved {
		t.Fatalf("setup: %s", first.Topic.State)
	}
	r.advance(72 * time.Hour)
	later := r.apply(me, Update{Key: "offer:quill-2", Kind: ab.KindMoneyOffer, Question: "Take it now?",
		Facts: []store.FactInput{{Slot: "ends_at", Value: "Tue 10 Mar"}}})
	if later.Topic.ID != first.Topic.ID || later.Created || later.Topic.State != ab.StateResolved ||
		len(later.Changes) != 0 || later.AskOpened != nil {
		t.Fatalf("later news on a resolved case: %+v", later)
	}
	back := r.apply(me, Update{Key: "offer:quill-2", Kind: ab.KindMoneyOffer, Reopen: true,
		Facts: []store.FactInput{{Slot: "offer", Value: "annual at US$140"}}})
	if back.Topic.ID != first.Topic.ID || !back.Reopened || !back.Topic.State.Open() {
		t.Fatalf("a contradicting signal did not reopen it: %+v", back)
	}
}

// A new question with its answers on a finished case is new work: it opens
// a follow-up thread instead of vanishing into the resolved one.
func TestANewAskOnAResolvedCaseOpensAFollowUp(t *testing.T) {
	r := newRig(t)
	me := ab.ScopePersonal
	first := r.apply(me, Update{Key: "offer:quill-2", Kind: ab.KindMoneyOffer, Title: "Quill plan offer", Resolve: true,
		Facts: []store.FactInput{{Slot: "offer", Value: "annual at US$120"}}})
	r.advance(72 * time.Hour)
	ask := r.apply(me, Update{Key: "offer:quill-2", Kind: ab.KindMoneyOffer, NeedsYou: true,
		Question: "Renew at US$120 for another year?", Options: []string{"Renew", "Let it lapse"}})
	if !ask.Created || ask.Topic.ID == first.Topic.ID || ask.AskOpened == nil || ask.Topic.Follows != first.Topic.ID {
		t.Fatalf("a new question on a resolved case was swallowed: %+v", ask)
	}
}
